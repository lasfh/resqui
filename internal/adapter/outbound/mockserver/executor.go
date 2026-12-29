package mockserver

import (
	"context"
	"errors"
	"io"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
)

// Mock com código: casado por método e caminho, mas a resposta vem de um
// manipulador JavaScript executado em subprocesso (internal/adapter/outbound/mockjs).
// Sem Executor configurado, responde 503 em vez de rodar código neste processo.

// Executor roda o código dos mocks com código de uma coleção. A interface é
// deste pacote; a implementação fica em internal/adapter/outbound/mockjs,
// ligada em cmd/resqui.
type Executor interface {
	// Handle roda o manipulador do mock mockID, do programa prog, para o
	// pedido req. prog é o programa atual da coleção, relido a cada pedido:
	// é por ele que o executor percebe que o código ou o estado inicial
	// mudou e recarrega o trabalhador. Nunca entra em pânico nem devolve
	// erro solto — o que deu errado vem em Result.Error.
	Handle(ctx context.Context, prog Program, mockID string, req dommock.MockHTTPRequest) Result
	// Stop encerra o trabalhador da coleção, se houver, e esquece o estado
	// dela. Vale para desligar o mock e para apagar a coleção.
	Stop(collectionID string)
}

// Program é o código de uma coleção como o executor o carrega: os
// manipuladores dos mocks com código ligados, o estado inicial que todos
// dividem e se a coleção é confiável.
type Program struct {
	CollectionID string
	// Trusted é collection.Collection.Trusted(): numa coleção criada por um
	// agente o código não roda até a pessoa confiar nela.
	Trusted bool
	// Sources são os mocks com código ligados da coleção, na ordem dela.
	Sources []Source
	// Seed é o estado inicial (mock.MockConfig.Seed); vazio vale {}.
	Seed string
}

// Source é o código de um mock, com o caminho de onde saem os req.params.
type Source struct {
	MockID string
	Method string
	// Path é o do mock, com os segmentos {{nome}} e :nome.
	Path string
	Code string
}

// Result é o que o executor devolve de um pedido: a resposta montada pelo
// manipulador, o fluxo que ele abriu ou o erro, com o registro de ctx.log.
type Result struct {
	Response *dommock.MockHTTPResponse
	// Stream, quando não é nil, diz que o manipulador abriu uma resposta em
	// fluxo (SSE) ou aceitou um WebSocket em vez de responder: o servidor o
	// serve até ele acabar. É campo, e não método novo em Executor, para um
	// executor sem fluxos continuar valendo sem mudar.
	Stream Stream
	// Error diz o que deu errado (mock.MockError*); o servidor de mock
	// escolhe o status a partir do tipo.
	Error *dommock.MockCodeError
	Logs  []string
	// RetryAfter, quando não é zero, vai no Retry-After de um 503 (fila
	// cheia, disjuntor aberto).
	RetryAfter time.Duration
}

// LoadProgram devolve o programa atual de uma coleção. Fica como função,
// injetada por quem conhece o banco (internal/application/mock), pelo
// mesmo motivo de Loader: o código salvo vale no pedido seguinte, sem
// religar o mock.
type LoadProgram func(ctx context.Context, collectionID string) (Program, error)

// UseExecutor liga o executor dos mocks com código e a leitura do programa
// de cada coleção. Chame antes de ligar o primeiro mock: os pedidos leem os
// dois sem trava. Sem chamada, todo mock com código responde 503.
func (m *Manager) UseExecutor(e Executor, load LoadProgram) {
	m.executor, m.program = e, load
}

// maxHeaderBytes é o teto dos headers de um pedido ao mock: 64 KiB.
const maxHeaderBytes = 64 << 10

// defaultRetryAfter é o Retry-After de um 503 cujo executor não disse
// quando tentar.
const defaultRetryAfter = time.Second

// serveCode responde um pedido casado com um mock com código. locale é o
// do Accept-Language do pedido, como nos outros erros do mock.
//
// A ordem importa:
//   - o corpo é lido primeiro, com teto, antes de qualquer coisa ir ao
//     trabalhador — um JSON de 8 MiB vira mais de 100 MiB dentro do
//     interpretador;
//   - o programa é lido depois do corpo, e não antes: um cliente que manda os
//     headers e segura o corpo atravessa o desligar do mock ou a remoção da
//     coleção (o Shutdown desiste em 3 s e a conexão segue). Com o programa
//     lido antes, o código antigo rodaria num trabalhador novo, que ninguém
//     mais encerraria. Lido depois, a coleção apagada já não tem programa, e
//     o mock desligado tem o contexto de base cancelado, que o executor
//     recusa (ver Manager.stopLocked);
//   - a confiança é conferida antes de o código rodar;
//   - um fluxo aberto pelo manipulador (Result.Stream: ctx.sse ou
//     ctx.websocket) desvia para serveStream (flow.go) depois de tudo isso:
//     o corpo com teto, o programa e a confiança valem igual para ele.
//
// O que volta do executor é conferido de novo aqui (status, headers), porque
// é o último ponto antes do net/http: um status fora da faixa faz o
// WriteHeader entrar em pânico e a conexão fechar sem resposta.
func (m *Manager) serveCode(w http.ResponseWriter, r *http.Request, collectionID string, mk dommock.Mock, locale i18n.Locale, s *server) {
	w.Header().Set(MockHeader, mk.Name)
	if m.executor == nil || m.program == nil {
		m.writeError(w, http.StatusServiceUnavailable,
			i18n.T(locale, "o executor de mocks com código não está disponível"), nil)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, dommock.MaxMockRequestBodyBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			m.writeError(w, http.StatusRequestEntityTooLarge,
				i18n.T(locale, "o corpo do pedido passou de 1 MiB"), nil)
			return
		}
		// O cliente desistiu no meio do envio: não há a quem responder.
		return
	}
	prog, err := m.program(r.Context(), collectionID)
	if err != nil && r.Context().Err() != nil {
		// O mock foi desligado (ou a coleção apagada) enquanto o corpo
		// chegava: o contexto de base foi cancelado, e nada roda.
		m.writeCodeError(w, Result{Error: &dommock.MockCodeError{Kind: dommock.MockErrorUnavailable,
			Message: i18n.T(locale, "o pedido foi cancelado: o mock foi desligado ou o cliente desistiu")}}, locale)
		return
	}
	if err != nil {
		m.writeError(w, http.StatusInternalServerError,
			i18n.T(locale, "não foi possível ler a coleção servida pelo mock: %v", err), nil)
		return
	}
	if !prog.Trusted {
		m.writeError(w, http.StatusForbidden,
			i18n.T(locale, "o código deste mock não roda até você confiar na coleção"), nil)
		return
	}

	req := dommock.MockHTTPRequest{
		Method:  r.Method,
		Path:    r.URL.Path,
		Query:   r.URL.RawQuery,
		Headers: headerList(r.Header, r.Host),
		Body:    string(body),
	}
	res := m.executor.Handle(i18n.WithLocale(r.Context(), locale), prog, mk.ID, req)
	if res.Stream != nil {
		if res.Error == nil {
			m.serveStream(w, r, mk, res.Stream, locale, s)
			return
		}
		// Um executor que devolve fluxo e erro juntos se contradiz: vale o
		// erro, e o fluxo é encerrado para o executor soltar a conexão.
		res.Stream.Shutdown(1011, "")
	}
	if res.Error != nil || res.Response == nil {
		m.writeCodeError(w, res, locale)
		return
	}
	resp := res.Response
	if resp.Status < 100 || resp.Status > 599 {
		m.writeError(w, http.StatusInternalServerError,
			i18n.T(locale, "o código do mock devolveu uma resposta inválida: %s",
				i18n.T(locale, "status %d fora da faixa de 100 a 599", resp.Status)), nil)
		return
	}
	// O atraso é do pai, fora do prazo de CPU do manipulador, e cai junto
	// com o cliente que desistiu.
	if resp.DelayMS > 0 && resp.DelayMS <= 60_000 {
		select {
		case <-time.After(time.Duration(resp.DelayMS) * time.Millisecond):
		case <-r.Context().Done():
			return
		}
	}
	for _, h := range resp.Headers {
		if AllowedHeader(h[0]) {
			w.Header().Add(h[0], h[1])
		}
	}
	w.Header().Set(MockHeader, mk.Name)
	w.WriteHeader(resp.Status)
	if r.Method != http.MethodHead {
		_, _ = io.WriteString(w, resp.Body)
	}
}

// writeCodeError escreve o erro de um mock com código para quem o
// consome, com o status que o tipo do erro pede: 500 quando a culpa é do
// código (exceção, sintaxe, resposta inválida), 504 quando ele passou do
// prazo e 503 quando o executor não pôde rodá-lo (trabalhador fora do ar,
// morto por memória, fila cheia, disjuntor aberto) — este com Retry-After.
func (m *Manager) writeCodeError(w http.ResponseWriter, res Result, locale i18n.Locale) {
	e := res.Error
	if e == nil {
		e = &dommock.MockCodeError{Kind: dommock.MockErrorUnavailable,
			Message: i18n.T(locale, "o executor de mocks com código não está disponível")}
	}
	status, message := http.StatusInternalServerError, e.Message
	switch e.Kind {
	case dommock.MockErrorSyntax, dommock.MockErrorRuntime:
		if e.Line > 0 {
			message = i18n.T(locale, "o código do mock falhou: %s (linha %d, coluna %d)", e.Message, e.Line, e.Column)
		} else {
			message = i18n.T(locale, "o código do mock falhou: %s", e.Message)
		}
	case dommock.MockErrorInvalidResponse:
		message = i18n.T(locale, "o código do mock devolveu uma resposta inválida: %s", e.Message)
	case dommock.MockErrorTimeout:
		status = http.StatusGatewayTimeout
	default: // memória, indisponível e o que vier de novo
		status = http.StatusServiceUnavailable
		after := res.RetryAfter
		if after <= 0 {
			after = defaultRetryAfter
		}
		w.Header().Set("Retry-After", strconv.Itoa(int((after+time.Second-1)/time.Second)))
	}
	m.writeError(w, status, message, nil)
}

// headerList passa os headers do pedido para a lista de pares do
// executor, em ordem de nome, para o mesmo pedido montar sempre o mesmo
// req.headers. O Host volta para a lista (o net/http o tira do mapa e o põe
// em r.Host): um manipulador que monta um Location ou um link absoluto com
// req.headers.host, como se faz no Express, não pode receber undefined.
func headerList(h http.Header, host string) [][2]string {
	names := make([]string, 0, len(h)+1)
	for name := range h {
		names = append(names, name)
	}
	_, hasHost := h["Host"]
	if host != "" && !hasHost {
		names = append(names, "Host")
	}
	sort.Strings(names)
	out := make([][2]string, 0, len(names))
	for _, name := range names {
		if name == "Host" && !hasHost {
			out = append(out, [2]string{name, host})
			continue
		}
		for _, v := range h[name] {
			out = append(out, [2]string{name, v})
		}
	}
	return out
}
