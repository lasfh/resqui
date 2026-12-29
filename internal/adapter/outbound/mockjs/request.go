package mockjs

import (
	"mime"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/adapter/outbound/mockserver"
	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
)

// Tradução entre os tipos de domínio (mock.MockHTTPRequest,
// mock.MockHTTPResponse, mock.MockCodeError) e o protocolo do trabalhador,
// com revalidação no processo do Resqui.

// buildRequest serializa req em JSON usando o padrão do mock para req.params.
// Headers vão em minúsculas sem Cookie (cookies não separam portas em
// 127.0.0.1 e vazariam de outros programas locais). JSON é analisado no
// trabalhador; form-urlencoded aqui via url.ParseQuery.
func buildRequest(pattern string, req dommock.MockHTTPRequest) (string, error) {
	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = http.MethodGet
	}
	path := req.Path
	if path == "" {
		path = "/"
	}
	if pattern == "" {
		pattern = path
	}
	p := handlerRequest{
		Method:  method,
		Path:    path,
		Params:  mockserver.Params(pattern, path),
		Query:   formValues(req.Query),
		Headers: map[string]string{},
		RawBody: strings.ToValidUTF8(req.Body, "�"),
	}
	kind := ""
	for _, h := range req.Headers {
		name := strings.ToLower(strings.TrimSpace(h[0]))
		if name == "" || name == "cookie" {
			continue
		}
		if name == "content-type" && kind == "" {
			kind = h[1]
		}
		if cur, ok := p.Headers[name]; ok {
			p.Headers[name] = cur + ", " + h[1]
		} else {
			p.Headers[name] = h[1]
		}
	}
	mediaType, _, _ := mime.ParseMediaType(kind)
	switch {
	case p.RawBody == "":
	case strings.Contains(strings.ToLower(kind), "json"):
		p.BodyKind = "json"
	case mediaType == "application/x-www-form-urlencoded":
		p.Body = formValues(p.RawBody)
	}
	text, err := jsonLine(p)
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(string(text), "\n"), nil
}

// formValues lê uma query ou um corpo urlencoded como o Express:
// uma chave com um valor vira texto; repetida, lista. O que não se decodifica
// é ignorado, como faria um servidor de verdade.
func formValues(text string) map[string]any {
	out := map[string]any{}
	vals, _ := url.ParseQuery(text)
	for k, vs := range vals {
		if len(vs) == 1 {
			out[k] = vs[0]
		} else {
			out[k] = vs
		}
	}
	return out
}

// validateResponse revalida o que o trabalhador devolveu e o passa para o
// tipo do modelo: status na faixa, headers proibidos e de nome inválido
// fora, no máximo maxOutputHeaders e com valor sem quebra de linha,
// corpo no teto (em bytes) e atraso na faixa. O Content-Type padrão é o do
// tipo do corpo, quando o manipulador não pôs um. O erro é o motivo, no
// idioma l.
func validateResponse(s *handlerOutput, l i18n.Locale) (*dommock.MockHTTPResponse, string) {
	if s.Status < 100 || s.Status > 599 {
		return nil, i18n.T(l, "status %d fora da faixa de 100 a 599", s.Status)
	}
	if len(s.Body) > maxOutputBody {
		return nil, i18n.T(l, "o corpo passa do limite de %d MiB", maxOutputBody>>20)
	}
	if s.DelayMs < 0 || s.DelayMs > maxDelayMS {
		return nil, i18n.T(l, "delayMs fora da faixa de 0 a %d", maxDelayMS)
	}
	if len(s.Headers) > maxOutputHeaders {
		return nil, i18n.T(l, "mais de %d headers", maxOutputHeaders)
	}
	out := &dommock.MockHTTPResponse{Status: s.Status, Headers: [][2]string{}, DelayMS: s.DelayMs}
	if s.Corpo {
		out.Body = s.Body
	}
	hasType := false
	for _, h := range s.Headers {
		name, val := h[0], h[1]
		if !mockserver.AllowedHeader(name) || len(val) > maxHeaderValue || strings.ContainsAny(val, "\r\n\x00") {
			continue
		}
		if strings.EqualFold(name, "Content-Type") {
			hasType = true
		}
		out.Headers = append(out.Headers, [2]string{name, val})
	}
	if !hasType && s.Corpo {
		kind := "text/plain; charset=utf-8"
		if s.JSON {
			kind = "application/json; charset=utf-8"
		}
		out.Headers = append(out.Headers, [2]string{"Content-Type", kind})
	}
	return out, ""
}

// sanitizeLogs corta o registro de ctx.log nos tetos, de novo aqui.
func sanitizeLogs(logs []string) []string {
	out := make([]string, 0, min(len(logs), maxLogs))
	for _, line := range logs {
		if len(out) == maxLogs {
			break
		}
		out = append(out, truncateUTF8(strings.ToValidUTF8(line, "�"), maxLogBytes))
	}
	return out
}

// codeError traduz o erro do trabalhador para o modelo, com a mensagem no
// idioma l. A de uma exceção é a do JavaScript, que não se traduz (é a do
// V8 que a pessoa conhece); as do sandbox, sim.
func codeError(e *workerError, l i18n.Locale) *dommock.MockCodeError {
	out := &dommock.MockCodeError{Kind: dommock.MockErrorRuntime}
	if e.Linha > 0 && e.Linha < 1<<20 && e.Coluna >= 0 && e.Coluna < 1<<20 {
		out.Line, out.Column = e.Linha, e.Coluna
	}
	msgText := truncateUTF8(strings.ToValidUTF8(e.Mensagem, "�"), maxMessage)
	switch e.Kind {
	case errKindJS:
		out.Message = msgText
	case errKindSyntax:
		out.Kind, out.Message = dommock.MockErrorSyntax, msgText
		if e.Code == syntaxCodeEOF {
			out.Message = "SyntaxError: " + i18n.T(l, "o código termina antes de fechar uma função, um bloco ou uma expressão")
		}
	case errKindTimeout:
		out.Kind = dommock.MockErrorTimeout
		out.Message = i18n.T(l, "o código do mock passou de 1 s e foi interrompido")
	case errKindPending:
		out.Message = i18n.T(l, "a promessa devolvida por handle não se resolveu, e nenhum temporizador foi armado")
	case errKindNoHandle:
		out.Message = i18n.T(l, "o código não define a função handle(req, ctx)")
	case errKindNoMock:
		out.Kind = dommock.MockErrorUnavailable
		out.Message = i18n.T(l, "o mock não está no programa carregado; tente de novo")
	case errKindState:
		switch e.Code {
		case stateCodeTooLarge:
			out.Message = i18n.T(l, "o estado atual passa do limite de %d MiB ou de %d níveis de aninhamento", maxStateBytes>>20, maxDepth)
		case stateCodeUnserializable:
			out.Message = i18n.T(l, "o estado atual não pôde ser escrito em JSON: %s", msgText)
		default:
			out.Message = i18n.T(l, "o estado inicial não pôde ser carregado: %s", msgText)
		}
	case errKindResponse:
		out.Kind = dommock.MockErrorInvalidResponse
		out.Message = rejectionReason(e.Code, truncateUTF8(e.Valor, 256), l)
	default:
		out.Kind = dommock.MockErrorUnavailable
		out.Message = i18n.T(l, "o interpretador do mock falhou e vai ser reiniciado; o estado voltou ao inicial")
	}
	return out
}

// rejectionReason escreve por que o prelúdio recusou a resposta.
func rejectionReason(code, val string, l i18n.Locale) string {
	switch code {
	case rejectStatus:
		return i18n.T(l, "status %s fora da faixa de 100 a 599", val)
	case rejectHeader:
		return i18n.T(l, "headers inválidos (até %d nomes, %d KiB por valor): %s", maxOutputHeaders, maxHeaderValue>>10, val)
	case rejectBody:
		return i18n.T(l, "o corpo não pôde ser escrito ou passa do limite de %d MiB ou de %d níveis de aninhamento", maxOutputBody>>20, maxDepth)
	case rejectDelay:
		return i18n.T(l, "delayMs fora da faixa de 0 a %d", maxDelayMS)
	case rejectLateStream:
		// Após await, o pai já trata o pedido como resposta comum.
		return i18n.T(l, "devolva ctx.sse(...) ou ctx.websocket(...) antes do primeiro await do handle")
	}
	return i18n.T(l, "handle tem de devolver um objeto {status, headers, body, delayMs}")
}

// deathError é o erro de quem estava no meio de um pedido quando o
// trabalhador morreu.
func deathError(reason string, l i18n.Locale) *dommock.MockCodeError {
	switch reason {
	case deathTimeout:
		return &dommock.MockCodeError{Kind: dommock.MockErrorTimeout,
			Message: i18n.T(l, "o código do mock passou de 1 s e foi interrompido; o estado voltou ao inicial")}
	case deathMemory:
		return &dommock.MockCodeError{Kind: dommock.MockErrorMemory,
			Message: i18n.T(l, "o mock passou do limite de memória e foi reiniciado; o estado voltou ao inicial")}
	}
	return &dommock.MockCodeError{Kind: dommock.MockErrorUnavailable,
		Message: i18n.T(l, "o trabalhador do mock parou e vai ser reiniciado; o estado voltou ao inicial")}
}

// truncateDisplayBody corta o corpo do teste avulso para a interface, sem partir
// um caractere.
func truncateDisplayBody(r *dommock.MockHTTPResponse) {
	if len(r.Body) > maxDisplayBody {
		r.Body = truncateUTF8(r.Body, maxDisplayBody)
		r.BodyTruncated = true
	}
	if !utf8.ValidString(r.Body) {
		r.Body = strings.ToValidUTF8(r.Body, "�")
	}
}
