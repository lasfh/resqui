package gemini

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/lasfh/resqui/internal/adapter/outbound/llm/aihttp"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

type apiFailure struct {
	httpStatus int
	code       string
	status     string
	reason     string
	message    string
}

type googleErrorEnvelope struct {
	Error *struct {
		Code    json.RawMessage `json:"code"`
		Message string          `json:"message"`
		Status  string          `json:"status"`
		Details []struct {
			Reason string `json:"reason"`
		} `json:"details"`
	} `json:"error"`
}

func readAPIError(resp *http.Response, key string) apiFailure {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, aihttp.MaxErrorBody))
	f, ok := parseAPIError(body, key)
	if !ok {
		f = apiFailure{}
	}
	f.httpStatus = resp.StatusCode
	return f
}

func parseAPIError(data []byte, key string) (apiFailure, bool) {
	if !bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) {
		return apiFailure{}, false
	}
	var env googleErrorEnvelope
	if json.Unmarshal(data, &env) != nil || env.Error == nil {
		return apiFailure{}, false
	}
	f := apiFailure{
		status:  cleanSecretID(env.Error.Status, key),
		message: aihttp.CleanMessage(env.Error.Message, key),
	}
	var codeNum json.Number
	if len(env.Error.Code) > 0 && json.Unmarshal(env.Error.Code, &codeNum) == nil {
		f.code = cleanSecretID(codeNum.String(), key)
		if n, err := codeNum.Int64(); err == nil && n >= 100 && n <= 599 {
			f.httpStatus = int(n)
		}
	}
	for _, d := range env.Error.Details {
		if d.Reason != "" {
			f.reason = cleanSecretID(d.Reason, key)
			break
		}
	}
	return f, true
}

func cleanSecretID(id, key string) string {
	if key != "" && len(key) >= 6 {
		id = strings.ReplaceAll(id, key, "")
	}
	id = aihttp.CleanID(id)
	if key != "" && len(key) >= 6 {
		id = strings.ReplaceAll(id, key, "")
	}
	return id
}

func (c *Client) classify(ctx context.Context, err error, watchdog *aihttp.Watchdog, _ string, _ string) *llm.Error {
	if watchdog != nil && watchdog.Cause() != nil {
		var te *aihttp.TimeoutError
		if errors.As(watchdog.Cause(), &te) {
			c.cfg.Log.Warn("o Gemini não respondeu no prazo", "timeout", te.After.String(), "total", te.Total, "before_first_byte", te.FirstByte)
			switch {
			case te.Total:
				return &llm.Error{Kind: ai.AIErrorNetwork, Err: i18n.Errorf("a geração no Gemini passou do prazo total de %s: peça menos mocks de uma vez", te.After)}
			case te.FirstByte:
				return &llm.Error{Kind: ai.AIErrorNetwork, Err: i18n.Errorf("o Gemini não começou a responder em %s: tente de novo", te.After)}
			default:
				return &llm.Error{Kind: ai.AIErrorNetwork, Err: i18n.Errorf("o Gemini ficou %s sem mandar nada no meio da resposta: tente de novo", te.After)}
			}
		}
	}
	if ctx.Err() != nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(context.Cause(ctx), context.Canceled)) {
		return &llm.Error{Kind: ai.AIErrorNetwork, Err: i18n.New("a chamada ao Gemini foi cancelada")}
	}
	if errors.Is(err, aihttp.ErrRedirect) {
		c.cfg.Log.Warn("a chamada ao Gemini foi redirecionada; o redirecionamento não é seguido")
		return &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.New("o destino da chamada ao Gemini respondeu com um redirecionamento, que o Resqui não segue")}
	}
	if errors.Is(err, aihttp.ErrTooLarge) {
		c.cfg.Log.Warn("resposta do Gemini grande demais; descartada")
		return &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.New("a resposta do Gemini passou do tamanho esperado e foi descartada")}
	}
	var nerr net.Error
	if errors.As(err, &nerr) && nerr.Timeout() && strings.Contains(err.Error(), "timeout awaiting response headers") {
		c.cfg.Log.Warn("o Gemini não mandou o cabeçalho da resposta no prazo", "timeout", aihttp.DefaultRemoteHeaderTimeout.String())
		return &llm.Error{Kind: ai.AIErrorNetwork, Err: i18n.Errorf("o Gemini não começou a responder em %s: tente de novo", aihttp.DefaultRemoteHeaderTimeout)}
	}
	var uerr *url.Error
	if aihttp.IsDialError(err) || errors.As(err, &uerr) || errors.As(err, &nerr) {
		c.cfg.Log.Warn("sem conexão com o Gemini", "error", aihttp.CleanMessage(err.Error()))
		return &llm.Error{Kind: ai.AIErrorNetwork, Err: i18n.New("não foi possível falar com o Gemini: confira a conexão com a internet")}
	}
	c.cfg.Log.Warn("falha na chamada ao Gemini", "error", aihttp.CleanMessage(err.Error()))
	return &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.New("a chamada ao Gemini falhou")}
}

func (c *Client) fromFailure(f apiFailure, model string) *llm.Error {
	kind, cause := failureKind(f, model)
	c.cfg.Log.Warn("falha na chamada ao Gemini",
		"type", kind, "status", f.httpStatus, "api_error", f.status, "code", f.code, "reason", f.reason)
	return &llm.Error{Kind: kind, Err: cause}
}

func failureKind(f apiFailure, model string) (string, error) {
	lower := strings.ToLower(f.message)
	switch {
	case f.httpStatus == http.StatusUnauthorized || f.reason == "API_KEY_INVALID" || f.status == "UNAUTHENTICATED" ||
		strings.Contains(lower, "api key not valid") || strings.Contains(lower, "api_key_invalid"):
		return ai.AIErrorAuth, i18n.New("o Gemini recusou a chave de API: confira a chave salva no Resqui ou GEMINI_API_KEY")
	case f.httpStatus == http.StatusPaymentRequired || strings.Contains(lower, "billing") || strings.Contains(lower, "payment"):
		return ai.AIErrorBilling, i18n.New("a conta do Gemini está sem crédito ou com faturamento desativado: confira em aistudio.google.com")
	case f.httpStatus == http.StatusForbidden || f.status == "PERMISSION_DENIED":
		return ai.AIErrorPermission, i18n.New("a chave de API não tem permissão para usar este recurso do Gemini (ou o Gemini não atende o seu país ou região)")
	case f.httpStatus == http.StatusNotFound || f.status == "NOT_FOUND":
		if model != "" {
			return ai.AIErrorModel, i18n.Errorf("o modelo %q não existe no Gemini ou a sua chave não tem acesso a ele: escolha outro na aba da IA", model)
		}
		return ai.AIErrorUpstream, i18n.Errorf("o Gemini respondeu com erro %d: %s", f.httpStatus, firstNonEmpty(f.message))
	case f.httpStatus == http.StatusTooManyRequests || f.status == "RESOURCE_EXHAUSTED":
		if strings.Contains(lower, "quota") && strings.Contains(lower, "billing") {
			return ai.AIErrorBilling, i18n.New("a conta do Gemini está sem crédito ou com faturamento desativado: confira em aistudio.google.com")
		}
		return ai.AIErrorRate, i18n.New("o Gemini limitou a taxa de pedidos: espere um pouco e tente de novo")
	case f.httpStatus == http.StatusRequestEntityTooLarge || isContextError(lower):
		if model != "" {
			return ai.AIErrorContext, i18n.Errorf("o pedido não cabe na janela de contexto do modelo %q do Gemini: escolha menos alvos ou desligue os corpos dos exemplos", model)
		}
		return ai.AIErrorContext, i18n.New("o pedido passou do tamanho que o Gemini aceita: escolha menos alvos ou desligue os corpos dos exemplos")
	case f.httpStatus == http.StatusServiceUnavailable || f.status == "UNAVAILABLE":
		return ai.AIErrorOverloaded, i18n.New("o Gemini está sobrecarregado: tente de novo em instantes")
	case f.httpStatus == http.StatusBadRequest && isThinkingError(f):
		return ai.AIErrorModel, i18n.Errorf("o modelo %q do Gemini não aceita o raciocínio que o Resqui pede: escolha outro modelo ou outro esforço na aba da IA", model)
	case f.httpStatus == http.StatusBadRequest && isSchemaError(lower):
		return ai.AIErrorUpstream, i18n.Errorf("o Gemini recusou o formato da resposta que o Resqui pede: %s", firstNonEmpty(f.message))
	case f.httpStatus >= 500:
		return ai.AIErrorOverloaded, i18n.New("o Gemini está sobrecarregado: tente de novo em instantes")
	default:
		return ai.AIErrorUpstream, i18n.Errorf("o Gemini respondeu com erro %d: %s", f.httpStatus, firstNonEmpty(f.message))
	}
}

func isContextError(lower string) bool {
	return strings.Contains(lower, "token count exceeds") ||
		strings.Contains(lower, "exceeds the maximum number of tokens") ||
		strings.Contains(lower, "input token limit") ||
		strings.Contains(lower, "context length") ||
		strings.Contains(lower, "context window")
}

func isThoughtsError(f apiFailure) bool {
	if f.httpStatus != http.StatusBadRequest {
		return false
	}
	lower := strings.ToLower(f.message)
	return strings.Contains(lower, "includethoughts") || strings.Contains(lower, "include_thoughts")
}

func isThinkingError(f apiFailure) bool {
	if f.httpStatus != http.StatusBadRequest {
		return false
	}
	lower := strings.ToLower(f.message)
	for _, kw := range []string{
		"thinkingconfig", "thinking_config",
		"thinkinglevel", "thinking_level",
		"thinkingbudget", "thinking_budget",
		"thinking",
	} {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

func isSchemaError(lower string) bool {
	return strings.Contains(lower, "responsejsonschema") ||
		strings.Contains(lower, "response_json_schema") ||
		strings.Contains(lower, "responseschema") ||
		strings.Contains(lower, "response_schema") ||
		strings.Contains(lower, "schema")
}

func firstNonEmpty(s string) string {
	if strings.TrimSpace(s) != "" {
		return s
	}
	return "unknown"
}
