package claude

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strings"
	"unicode"

	"github.com/anthropics/anthropic-sdk-go/v2"

	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/redact"
)

// errCanceled é o fim de uma chamada que quem pediu desistiu de esperar
// (fechou a conexão). Ninguém a lê na tela — a conexão já se foi —, mas ela
// tem tipo, como toda falha daqui.
var errCanceled = i18n.New("a chamada à Anthropic foi cancelada")

// maxAPIMessage é quanto da mensagem de erro da Anthropic entra na nossa.
// Ela ajuda a entender um 400 ("prompt is too long…"), mas é texto de fora e
// não tem por que ocupar a tela.
const maxAPIMessage = 300

// classify traduz falhas do SDK em *Error sem expor o erro bruto, o corpo
// enviado nem a credencial.
func (c *Client) classify(ctx context.Context, err error, cred credential, model string) *Error {
	if errors.Is(err, context.Canceled) || ctx.Err() != nil && !errors.Is(err, context.DeadlineExceeded) {
		return &Error{Kind: ai.AIErrorUpstream, Err: errCanceled}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		// O fluxo ocioso por minutos também chega aqui.
		c.cfg.Log.Warn("a Anthropic parou de responder")
		return &Error{Kind: ai.AIErrorNetwork, Err: i18n.New("a Anthropic parou de responder: tente de novo")}
	}
	if errors.Is(err, errRedirect) {
		// Antes do url.Error: é um, mas não é falta de conexão.
		c.cfg.Log.Warn("a chamada à Anthropic foi redirecionada; o redirecionamento não é seguido")
		return &Error{Kind: ai.AIErrorUpstream, Err: i18n.New("o destino da chamada respondeu com um redirecionamento, que o Resqui não segue")}
	}
	var apierr *anthropic.Error
	if errors.As(err, &apierr) {
		kind, cause := c.byStatus(apierr, cred, model)
		c.cfg.Log.Warn("falha na chamada à Anthropic",
			"type", kind, "status", apierr.StatusCode, "api_error", string(apierr.Type()), "request_id", cleanID(apierr.RequestID))
		if id := cleanID(apierr.RequestID); id != "" {
			cause = i18n.Errorf("%w (request-id %s)", cause, id)
		}
		return &Error{Kind: kind, Err: cause}
	}
	var uerr *url.Error
	var nerr net.Error
	if errors.As(err, &uerr) || errors.As(err, &nerr) {
		c.cfg.Log.Warn("sem conexão com a Anthropic", "error", redactSecret(cred, err.Error()))
		return &Error{Kind: ai.AIErrorNetwork, Err: i18n.New("não foi possível falar com a Anthropic: confira a conexão com a internet")}
	}
	c.cfg.Log.Warn("falha na chamada à Anthropic", "error", redactSecret(cred, err.Error()))
	if cred.source == sourceProfile {
		// O token do perfil é lido (e renovado) pelo SDK na hora da chamada;
		// o que falha ali — token vencido sem renovação, arquivo com
		// permissão aberta — chega aqui, sem status.
		return &Error{Kind: ai.AIErrorAuth, Err: i18n.Errorf("a credencial do perfil %q do ant não pôde ser usada: entre de novo com ant auth login", cred.profileName)}
	}
	return &Error{Kind: ai.AIErrorUpstream, Err: i18n.New("a chamada à Anthropic falhou")}
}

// byStatus escolhe o tipo pelo status HTTP. O erro no meio de um fluxo chega
// com o status 200 da resposta que já tinha começado: ali, quem diz o que
// houve é o tipo do erro (overloaded_error, rate_limit_error…).
func (c *Client) byStatus(apierr *anthropic.Error, cred credential, model string) (string, error) {
	errType := string(apierr.Type())
	status := apierr.StatusCode
	if status < 400 {
		status = statusByType[errType]
	}
	switch {
	case status == 401:
		return ai.AIErrorAuth, i18n.New("a Anthropic recusou a credencial: confira a chave de API ou entre de novo com ant auth login")
	case status == 402:
		return ai.AIErrorBilling, i18n.New("a conta da Anthropic está sem crédito: confira o faturamento no Console")
	case status == 403:
		return ai.AIErrorPermission, i18n.New("a credencial não tem permissão para usar este recurso da Anthropic")
	case status == 404 && model != "":
		return ai.AIErrorModel, i18n.Errorf("o modelo %q não existe ou a sua organização não tem acesso a ele: escolha outro na aba da IA", model)
	case status == 429 && apierr.ErrorCode() == anthropic.ErrorCodeEnforcedSpendLimitReached:
		return ai.AIErrorBilling, i18n.New("a organização atingiu o teto de gasto definido no Console da Anthropic")
	case status == 429:
		return ai.AIErrorRate, i18n.New("a Anthropic limitou a taxa de pedidos: espere um pouco e tente de novo")
	case status == 529:
		return ai.AIErrorOverloaded, i18n.New("a Anthropic está sobrecarregada: tente de novo em instantes")
	case status == 413:
		return ai.AIErrorUpstream, i18n.New("o pedido passou do tamanho que a Anthropic aceita: escolha menos alvos ou desligue os corpos dos exemplos")
	}
	msg := c.apiMessage(apierr, cred)
	if apierr.StatusCode < 400 {
		return ai.AIErrorUpstream, i18n.Errorf("a Anthropic interrompeu a resposta: %s", msg)
	}
	return ai.AIErrorUpstream, i18n.Errorf("a Anthropic respondeu com erro %d: %s", apierr.StatusCode, msg)
}

// statusByType é o status equivalente a cada tipo de erro, para o erro que
// chega no meio de um fluxo (com status 200).
var statusByType = map[string]int{
	"authentication_error": 401,
	"billing_error":        402,
	"permission_error":     403,
	"not_found_error":      404,
	"request_too_large":    413,
	"rate_limit_error":     429,
	"overloaded_error":     529,
}

// apiMessage é a mensagem de erro da Anthropic, pronta para a tela: sem a
// credencial (passada pelo redator, caso a API um dia a ecoe), sem caractere
// de controle e cortada.
func (c *Client) apiMessage(apierr *anthropic.Error, cred credential) string {
	msg := apierr.Message
	if msg == "" {
		msg = string(apierr.Type())
	}
	if strings.Contains(strings.ToLower(msg), "collection_context") {
		// Evita ecoar o corpo do pedido quando a API cita o bloco de contexto.
		msg = string(apierr.Type())
	}
	msg = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, redactSecret(cred, msg))
	if r := []rune(msg); len(r) > maxAPIMessage {
		msg = string(r[:maxAPIMessage]) + "…"
	}
	if msg == "" {
		msg = "?"
	}
	return msg
}

// redactSecret tira a credencial de um texto que vai para log ou tela. O texto
// não deveria tê-la — o SDK manda a chave só no header —, e esta é a segunda
// trava, para o dia em que um erro de transporte citar o que não devia.
func redactSecret(cred credential, text string) string {
	r := redact.New("•••")
	r.Add(cred.value)
	return r.Clean(text)
}

// cleanID deixa no id da requisição só o que um id tem (letras, dígitos, _
// e -), e no máximo 100 caracteres: ele vem num header da resposta.
func cleanID(id string) string {
	id = strings.Map(func(r rune) rune {
		if r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-') {
			return r
		}
		return -1
	}, id)
	if len(id) > 100 {
		id = id[:100]
	}
	return id
}
