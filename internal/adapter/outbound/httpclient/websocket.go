package httpclient

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"

	"github.com/lasfh/resqui/internal/adapter/outbound/auth"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// maxWSFrameBytes limita uma mensagem lida do servidor (10 MiB), pelo mesmo motivo
// do corpo de uma resposta comum: caber na memória.
const maxWSFrameBytes = 10 << 20

// EhWebSocket diz se a URL pede uma sessão de socket em vez de uma execução
// HTTP. É o esquema que decide: `ws://` e `wss://` só existem para isso, e
// pedir um modo à parte na interface seria pedir a mesma informação duas vezes.
func EhWebSocket(rawURL string) bool {
	u := strings.ToLower(strings.TrimSpace(rawURL))
	return strings.HasPrefix(u, "ws://") || strings.HasPrefix(u, "wss://")
}

// Socket é uma sessão de WebSocket aberta. Cada lado da conversa é lido por
// quem chamou: um socket não tem pergunta e resposta, tem duas pontas falando
// quando querem.
type Socket struct {
	conn    *websocket.Conn
	started time.Time
	// seq conta as mensagens dos dois lados. É atômico porque quem lê do
	// destino e quem envia para ele são goroutines diferentes, e as duas
	// numeram pela mesma sequência.
	seq atomic.Int64
}

// OpenSocket faz o aperto de mão e devolve a sessão junto do retrato da
// resposta 101 — status, headers e conexão, como em qualquer execução.
//
// O tempo limite das opções vale só até o aperto de mão: depois dele a sessão
// fica aberta enquanto os dois lados quiserem, que é o ponto de um socket. O
// Error da resposta sai no idioma do contexto, como no Run.
func (r *Runner) OpenSocket(ctx context.Context, spec Spec) (*Socket, *execution.Response, error) {
	started := time.Now()
	locale := i18n.FromContext(ctx)
	e := specExpander(spec)

	u, expanded, authCfg, err := resolveSpecURL(spec, e, "ws")
	if err != nil {
		return nil, &execution.Response{
			WebSocket: true, Error: i18n.Localize(err, locale), DurationMS: millis(time.Since(started)),
			Request: execution.ExecutedRequest{Method: "GET", URL: expanded},
		}, err
	}
	// Uma URL http(s) num socket é engano de quem colou o endereço, não pedido
	// de outro protocolo: o aperto de mão é HTTP de qualquer jeito.
	switch u.Scheme {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	}

	header := headersFromSpec(spec, e, "").toHTTP()
	// Estes o próprio aperto de mão escreve; deixá-los passar faria a
	// biblioteca recusar a conexão por header repetido.
	for _, forbidden := range handshakeHeaders {
		header.Del(forbidden)
	}
	subprotocols := headerListValues(header, "Sec-WebSocket-Protocol")
	header.Del("Sec-WebSocket-Protocol")
	snapshot := execution.ExecutedRequest{Method: "GET", URL: u.String(), Headers: header.Clone()}

	signer, err := handshakeAuthSigner(authCfg, spec.AuthOptions)
	if err != nil {
		return nil, &execution.Response{
			WebSocket: true, Error: i18n.Localize(err, locale), Request: snapshot, DurationMS: millis(time.Since(started)),
		}, err
	}

	conn := &connInfo{}
	ctxTrace := httptrace.WithClientTrace(ctx, conn.trace())
	dialCtx, cancelTimeout := ctxTrace, context.CancelFunc(func() {})
	if limit, ok := requestTimeout(spec.Options); ok {
		dialCtx, cancelTimeout = context.WithTimeout(ctxTrace, limit)
	}
	defer cancelTimeout()

	// O aperto de mão é uma requisição HTTP como outra qualquer, e o esquema
	// a assina pelo mesmo transporte de uma execução comum: a credencial vai
	// só para a origem do socket, e o retrato é o que de fato saiu.
	jar := clientJar(spec.Jar, header, u.Host)
	tracker := &requestTracker{}
	tracker.base = signer.Wrap(r.transport(Options{HTTPVersion: HTTP11, SkipTLSVerify: spec.Options.SkipTLSVerify}),
		auth.WrapOptions{Jar: jar, OnRequest: tracker.onRequest})
	client := &http.Client{Transport: tracker, Jar: jar}
	ws, resp, err := websocket.Dial(dialCtx, u.String(), &websocket.DialOptions{
		HTTPClient:   client,
		HTTPHeader:   header,
		Subprotocols: subprotocols,
	})
	if outReq := tracker.snapshot(); outReq != nil {
		h := http.Header(outReq.toExecuted(payload{}, true, false, locale).Headers)
		for _, name := range handshakeHeaders {
			h.Del(name)
		}
		h.Del("Sec-WebSocket-Protocol")
		h.Del("Sec-WebSocket-Extensions")
		snapshot.Headers = h
	}
	if err != nil {
		return nil, &execution.Response{
			WebSocket:  true,
			Error:      handshakeError(err, locale),
			Request:    snapshot,
			Network:    conn.network(nil),
			DurationMS: millis(time.Since(started)),
		}, err
	}
	ws.SetReadLimit(maxWSFrameBytes)

	out := &execution.Response{
		WebSocket:  true,
		Status:     resp.StatusCode,
		StatusText: strings.TrimSpace(strings.TrimPrefix(resp.Status, fmt.Sprint(resp.StatusCode))),
		Headers:    resp.Header,
		Cookies:    parseResponseCookies(resp.Header),
		Network:    conn.network(resp),
		DurationMS: millis(time.Since(started)),
		Request:    snapshot,
	}
	return &Socket{conn: ws, started: started}, out, nil
}

// handshakeHeaders são os headers que a biblioteca de WebSocket escreve no
// aperto de mão. Não podem vir da requisição (ela recusaria a conexão por
// header repetido) e não entram no retrato, que mostra o que a pessoa montou
// mais a credencial.
var handshakeHeaders = []string{"Sec-WebSocket-Key", "Sec-WebSocket-Version", "Connection", "Upgrade"}

// handshakeAuthSigner é newAuthSigner para o aperto de mão de um socket. O NTLM fica
// de fora: ele faz o handshake num transporte particular e devolve a resposta
// embrulhada num corpo que só lê, e a resposta 101 de um socket precisa do
// corpo de leitura e escrita — é por ele que a conversa segue. Recusar com a
// explicação é melhor do que um aperto de mão que falha sem dizer por quê.
func handshakeAuthSigner(a collection.Auth, o auth.Options) (*auth.Signer, error) {
	signer, err := newAuthSigner(a, o)
	if err != nil {
		return nil, err
	}
	if signer.Kind() == auth.KindNTLM {
		return nil, i18n.New("autenticar o WebSocket: NTLM não é suportado no aperto de mão; use outro tipo de autenticação")
	}
	return signer, nil
}

// Receive espera a próxima mensagem do servidor. Devolve io.EOF embrulhado num
// WSClose quando a sessão termina — ver EndOfSession.
func (s *Socket) Receive(ctx context.Context) (execution.WSMessage, error) {
	msgType, data, err := s.conn.Read(ctx)
	if err != nil {
		return execution.WSMessage{}, err
	}
	return s.buildMessage(execution.WSReceived, msgType, data), nil
}

// Send manda texto para o servidor e devolve a mensagem já numerada, para
// quem chamou mostrar exatamente o que saiu.
func (s *Socket) Send(ctx context.Context, text string) (execution.WSMessage, error) {
	if err := s.conn.Write(ctx, websocket.MessageText, []byte(text)); err != nil {
		return execution.WSMessage{}, err
	}
	return s.buildMessage(execution.WSSent, websocket.MessageText, []byte(text)), nil
}

// SendBinary manda bytes crus, para quem precisa exercitar um protocolo
// binário sem sair da mesma tela.
func (s *Socket) SendBinary(ctx context.Context, data []byte) (execution.WSMessage, error) {
	if err := s.conn.Write(ctx, websocket.MessageBinary, data); err != nil {
		return execution.WSMessage{}, err
	}
	return s.buildMessage(execution.WSSent, websocket.MessageBinary, data), nil
}

// Close encerra a sessão com o código e o motivo dados, como manda o RFC.
func (s *Socket) Close(code int, reason string) error {
	return s.conn.Close(websocket.StatusCode(code), reason)
}

// Shutdown derruba a conexão sem despedida, para quando não há mais o que
// combinar — o processo está saindo, ou o outro lado já sumiu.
func (s *Socket) Shutdown() { _ = s.conn.CloseNow() }

// Duration é quanto tempo a sessão está de pé.
func (s *Socket) Duration() float64 { return millis(time.Since(s.started)) }

func (s *Socket) buildMessage(direction string, msgType websocket.MessageType, data []byte) execution.WSMessage {
	m := execution.WSMessage{
		Index: int(s.seq.Add(1)), Direction: direction, Size: len(data),
		ElapsedMS: millis(time.Since(s.started)),
	}
	// Texto que não é UTF-8 válido não sobrevive a um JSON; nesse caso ele vai
	// em base64, marcado como binário, em vez de virar losangos na tela.
	if msgType == websocket.MessageBinary || !utf8.Valid(data) {
		m.Binary, m.Data = true, base64.StdEncoding.EncodeToString(data)
		return m
	}
	m.Data = string(data)
	return m
}

// EndOfSession traduz o erro que encerrou a leitura no fim que ele representa.
// Um socket sempre termina em erro para quem lê: o normal é que esse erro seja
// justamente a despedida combinada. O motivo escrito por nós sai em pt-BR;
// quem sabe o idioma de quem lê usa EndOfSessionIn.
func EndOfSession(err error) execution.WSClose {
	return EndOfSessionIn(err, i18n.PtBR)
}

// EndOfSessionIn é EndOfSession com o motivo no idioma l. O motivo que veio do
// servidor, no quadro de fechamento, é dele e fica como chegou.
func EndOfSessionIn(err error, l i18n.Locale) execution.WSClose {
	var ce websocket.CloseError
	if errors.As(err, &ce) {
		return execution.WSClose{Code: int(ce.Code), Reason: ce.Reason}
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return execution.WSClose{Code: int(websocket.StatusNormalClosure), Reason: i18n.T(l, "encerrado por aqui")}
	}
	// 1006 é o código que o RFC reserva para a conexão que caiu sem despedida.
	return execution.WSClose{Code: int(websocket.StatusAbnormalClosure), Reason: i18n.Localize(err, l)}
}

// handshakeError deixa legível, no idioma l, a falha do aperto de mão. O texto
// da biblioteca de WebSocket fica em inglês, como chegou.
func handshakeError(err error, l i18n.Locale) string {
	if se, ok := errors.AsType[*selfConnectionError](err); ok {
		return i18n.Localize(se, l)
	}
	msg := i18n.Localize(err, l)
	// A biblioteca prefixa tudo com o nome da operação; aqui a tela já diz que
	// se trata de uma conexão de socket.
	msg = strings.TrimPrefix(msg, "failed to WebSocket dial: ")
	if strings.Contains(msg, "expected handshake response status code 101") {
		return i18n.T(l, "o servidor não aceitou o upgrade para WebSocket: %s", msg)
	}
	return msg
}

// headerListValues reparte um header de lista (`a, b`) nos seus itens.
func headerListValues(h http.Header, name string) []string {
	var out []string
	for _, raw := range h.Values(name) {
		for _, item := range strings.Split(raw, ",") {
			if item = strings.TrimSpace(item); item != "" {
				out = append(out, item)
			}
		}
	}
	return out
}
