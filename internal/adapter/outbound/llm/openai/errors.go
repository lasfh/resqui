package openai

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/url"
	"strings"

	sdk "github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/packages/ssestream"

	"github.com/lasfh/resqui/internal/adapter/outbound/llm/aihttp"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// errCanceled é o fim de uma chamada que quem pediu desistiu de esperar
// (fechou a conexão). Ninguém a lê na tela — a conexão já se foi —, mas ela
// tem tipo, como toda falha daqui.
var errCanceled = i18n.New("a chamada à OpenAI foi cancelada")

// apiFailure é o que se aproveita de um erro da OpenAI, venha ele de uma
// resposta HTTP (o *sdk.Error) ou do meio do fluxo (o evento error, o
// response.failed ou um "data:" com "error" no topo). Os campos já vêm limpos:
// nada do erro do SDK — que guarda a requisição, com o Authorization — sai
// daqui.
type apiFailure struct {
	// status é o HTTP; zero no erro do meio do fluxo, que chega num 200.
	status int
	// errType, code e param são os do objeto de erro, por aihttp.CleanID.
	errType, code, param string
	// message é a da OpenAI, por aihttp.CleanMessage; vazia quando não se
	// pode usá-la (o 401, que repete parte da chave; a que ecoa o contexto).
	message string
	// requestID é o x-request-id, limpo.
	requestID string
}

// failureFromSDK tira de um *sdk.Error só o que se aproveita. A mensagem já
// passou pelo middleware (errorBody), e passa de novo pela limpeza: o erro
// pode ter sido montado por outro caminho.
func failureFromSDK(e *sdk.Error, key string) apiFailure {
	f := apiFailure{
		status:  e.StatusCode,
		errType: aihttp.CleanID(e.Type),
		code:    aihttp.CleanID(e.Code),
		param:   aihttp.CleanID(e.Param),
		message: externalMessage(e.Message, key),
	}
	if e.Response != nil {
		f.requestID = aihttp.CleanID(e.Response.Header.Get("X-Request-Id"))
	}
	return f
}

// failureFromStream é a falha de um erro do meio do fluxo, já lido por
// aihttp.ParseError ou ParseErrorObject.
func failureFromStream(e aihttp.APIError) apiFailure {
	return apiFailure{errType: e.Type, code: e.Code, param: e.Param, message: externalMessage(e.Message, "")}
}

// externalMessage é a mensagem de erro da OpenAI pronta para a tela: sem a
// chave, sem trecho mascarado, sem controle e cortada (aihttp.CleanMessage).
// Uma mensagem que cita o bloco de contexto está ecoando o corpo do pedido;
// o corpo não volta em erro, e dela não fica nada.
func externalMessage(msg, key string) string {
	if strings.Contains(strings.ToLower(msg), "collection_context") {
		return ""
	}
	return aihttp.CleanMessage(msg, key)
}

// classify traduz falhas em *llm.Error (ai.AIError*) sem expor o erro bruto
// do SDK nem credenciais. watchdog pode ser nil; model é vazio fora da geração.
func (c *Client) classify(ctx context.Context, err error, watchdog *aihttp.Watchdog, key, model string) *llm.Error {
	var already *llm.Error
	if errors.As(err, &already) {
		return already
	}
	if watchdog != nil {
		var te *aihttp.TimeoutError
		if errors.As(watchdog.Cause(), &te) {
			c.cfg.Log.Warn("a OpenAI não respondeu no prazo", "timeout", te.After.String(), "total", te.Total, "before_first_byte", te.FirstByte)
			switch {
			case te.Total:
				return &llm.Error{Kind: ai.AIErrorNetwork, Err: i18n.Errorf("a geração na OpenAI passou do prazo total de %s: peça menos mocks de uma vez", te.After)}
			case te.FirstByte:
				return &llm.Error{Kind: ai.AIErrorNetwork, Err: i18n.Errorf("a OpenAI não começou a responder em %s: tente de novo", te.After)}
			default:
				return &llm.Error{Kind: ai.AIErrorNetwork, Err: i18n.Errorf("a OpenAI ficou %s sem mandar nada no meio da resposta: tente de novo", te.After)}
			}
		}
	}
	if ctx.Err() != nil {
		return &llm.Error{Kind: ai.AIErrorUpstream, Err: errCanceled}
	}
	if errors.Is(err, aihttp.ErrRedirect) {
		// Antes do url.Error: é um, mas não é falta de conexão.
		c.cfg.Log.Warn("a chamada à OpenAI foi redirecionada; o redirecionamento não é seguido")
		return &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.New("o destino da chamada à OpenAI respondeu com um redirecionamento, que o Resqui não segue")}
	}
	var apierr *sdk.Error
	if errors.As(err, &apierr) {
		return c.fromFailure(failureFromSDK(apierr, key), model)
	}
	var sse *ssestream.StreamError
	if errors.As(err, &sse) {
		e, ok := aihttp.ParseError(sse.Event.Data, key)
		if !ok {
			e = aihttp.APIError{}
		}
		return c.fromFailure(failureFromStream(e), model)
	}
	if errors.Is(err, aihttp.ErrTooLarge) || errors.Is(err, bufio.ErrTooLong) {
		c.cfg.Log.Warn("resposta da OpenAI grande demais; descartada")
		return &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.New("a resposta da OpenAI passou do tamanho esperado e foi descartada")}
	}
	var syntaxErr *json.SyntaxError
	var typeErr *json.UnmarshalTypeError
	if errors.As(err, &syntaxErr) || errors.As(err, &typeErr) {
		c.cfg.Log.Warn("resposta da OpenAI num formato inesperado")
		return &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.New("a resposta da OpenAI veio num formato inesperado")}
	}
	if errors.Is(err, io.ErrUnexpectedEOF) && strings.Contains(err.Error(), "parsing response json") {
		// O SDK lê o corpo inteiro e só depois decodifica: o fim inesperado
		// do JSON de um corpo que chegou completo é formato, não rede.
		c.cfg.Log.Warn("resposta da OpenAI num formato inesperado")
		return &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.New("a resposta da OpenAI veio num formato inesperado")}
	}
	if errors.Is(err, io.ErrUnexpectedEOF) {
		c.cfg.Log.Warn("a conexão com a OpenAI caiu no meio da resposta")
		return &llm.Error{Kind: ai.AIErrorNetwork, Err: i18n.New("a conexão com a OpenAI caiu no meio da resposta: tente de novo")}
	}
	if strings.Contains(err.Error(), "timeout awaiting response headers") {
		// O prazo de cabeçalho do transporte (aihttp): a conexão abriu e o
		// pedido saiu, mas a OpenAI não respondeu. Não é falta de internet.
		// O texto é o do erro de net/http, que não exporta o tipo.
		c.cfg.Log.Warn("a OpenAI não mandou o cabeçalho da resposta no prazo", "timeout", aihttp.DefaultRemoteHeaderTimeout.String())
		return &llm.Error{Kind: ai.AIErrorNetwork, Err: i18n.Errorf("a OpenAI não começou a responder em %s: tente de novo", aihttp.DefaultRemoteHeaderTimeout)}
	}
	var uerr *url.Error
	var nerr net.Error
	if errors.As(err, &uerr) || errors.As(err, &nerr) {
		c.cfg.Log.Warn("sem conexão com a OpenAI", "error", aihttp.CleanMessage(err.Error(), key))
		return &llm.Error{Kind: ai.AIErrorNetwork, Err: i18n.New("não foi possível falar com a OpenAI: confira a conexão com a internet")}
	}
	c.cfg.Log.Warn("falha na chamada à OpenAI", "error", aihttp.CleanMessage(err.Error(), key))
	return &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.New("a chamada à OpenAI falhou")}
}

// O 429 mistura limite de taxa com falta de crédito: os códigos abaixo separam
// os casos de cobrança e recusa (em que repetir não ajuda).
var (
	billingCodes = map[string]bool{
		"insufficient_quota":                true,
		"credit_balance_exhausted":          true,
		"organization_spend_limit_exceeded": true,
		"project_spend_limit_exceeded":      true,
		"api_key_spend_limit_exceeded":      true,
		"organization_usage_limit_exceeded": true,
		"billing_hard_limit_reached":        true,
	}
	rateLimitCodes = map[string]bool{"rate_limit_exceeded": true, "slow_down": true}
	// refusalCodes são os da política de uso: o pedido foi recusado, não
	// falhou, e repetir não adianta.
	refusalCodes = map[string]bool{
		"misalignment_policy_violation": true,
		"invalid_prompt":                true,
		"bio_policy":                    true,
		"cyber_policy":                  true,
	}
	overloadCodes = map[string]bool{"server_is_overloaded": true, "service_unavailable": true}
)

// fromFailure escolhe o tipo pelo status e depois pelo code (o type só ajuda:
// o 401 vem como invalid_request_error), e escreve a mensagem do catálogo. A
// mensagem da OpenAI entra só onde ajuda e nunca no 401.
func (c *Client) fromFailure(f apiFailure, model string) *llm.Error {
	kind, cause := c.failureKind(f, model)
	c.cfg.Log.Warn("falha na chamada à OpenAI",
		"type", kind, "status", f.status, "api_error", f.errType, "code", f.code, "param", f.param, "request_id", f.requestID)
	if f.requestID != "" {
		cause = i18n.Errorf("%w (request-id %s)", cause, f.requestID)
	}
	return &llm.Error{Kind: kind, Err: cause}
}

// failureKind é a tabela de fromFailure.
func (c *Client) failureKind(f apiFailure, model string) (string, error) {
	switch {
	case f.status == 401 || f.code == "invalid_api_key":
		// A mensagem do 401 repete 12 caracteres da chave (medido): não
		// entra, nem limpa.
		return ai.AIErrorAuth, i18n.New("a OpenAI recusou a chave de API: confira a chave salva no Resqui ou OPENAI_API_KEY (ela tem de ser de uma organização com acesso à API)")
	case refusalCodes[f.code]:
		return ai.AIErrorRefusal, i18n.Errorf("a OpenAI recusou o pedido pela política de uso (%s)", f.code)
	case f.status == 403 && lacksListPermission(f):
		return ai.AIErrorPermission, errListForbidden
	case f.status == 403:
		return ai.AIErrorPermission, i18n.New("a chave de API não tem permissão para usar este recurso da OpenAI (ou a OpenAI não atende o seu país ou região)")
	case f.code == "model_not_found" || f.status == 404 && model != "":
		return ai.AIErrorModel, i18n.Errorf("o modelo %q não existe na OpenAI ou a sua chave não tem acesso a ele: escolha outro na aba da IA", model)
	case billingCodes[f.code] || f.errType == "insufficient_quota":
		return ai.AIErrorBilling, i18n.New("a conta da OpenAI está sem crédito ou atingiu um teto de gasto: confira o faturamento em platform.openai.com")
	case f.status == 429 || rateLimitCodes[f.code]:
		return ai.AIErrorRate, i18n.New("a OpenAI limitou a taxa de pedidos: espere um pouco e tente de novo")
	case isContextError(f):
		return ai.AIErrorContext, i18n.Errorf("o pedido não cabe na janela de contexto do modelo %q da OpenAI: escolha menos alvos ou desligue os corpos dos exemplos", model)
	case f.status == 413:
		return ai.AIErrorUpstream, i18n.New("o pedido passou do tamanho que a OpenAI aceita: escolha menos alvos ou desligue os corpos dos exemplos")
	case f.status == 400 && isReasoningError(f):
		return ai.AIErrorModel, i18n.Errorf("o modelo %q da OpenAI não aceita o raciocínio que o Resqui pede: escolha outro modelo ou outro esforço na aba da IA", model)
	case f.status == 400 && (strings.HasPrefix(f.param, "text") || f.code == "invalid_json_schema"):
		return ai.AIErrorUpstream, i18n.Errorf("a OpenAI recusou o formato da resposta que o Resqui pede: %s", firstNonEmpty(f.message, f.code))
	case f.status == 400 && f.param == "service_tier":
		return ai.AIErrorPermission, i18n.New("a conta da OpenAI não tem acesso ao nível de serviço pedido")
	case f.status == 503 || f.status == 529 || f.status == 502 || f.status == 504 ||
		overloadCodes[f.code] || f.errType == "service_unavailable_error":
		return ai.AIErrorOverloaded, i18n.New("a OpenAI está sobrecarregada: tente de novo em instantes")
	case f.status == 0:
		return ai.AIErrorUpstream, i18n.Errorf("a OpenAI interrompeu a resposta: %s", firstNonEmpty(f.message, f.code))
	}
	return ai.AIErrorUpstream, i18n.Errorf("a OpenAI respondeu com erro %d: %s", f.status, firstNonEmpty(f.message, f.code))
}

// errListForbidden é o 403 de uma chave restrita sem api.model.read: a chave
// vale, e pode gerar, mas não pode listar os modelos.
var errListForbidden = i18n.New("a chave de API da OpenAI não tem permissão para listar os modelos (api.model.read): escreva o id do modelo ou use um da lista fixa")

// lacksListPermission diz se o 403 é o da permissão api.model.read, que a
// OpenAI só distingue pela mensagem.
func lacksListPermission(f apiFailure) bool {
	return strings.Contains(strings.ToLower(f.message), "api.model.read")
}

// isContextError diz se o erro é o do pedido maior que a janela. O code não
// está na documentação de hoje (context_length_exceeded é o de sempre), e a
// mensagem completa a conferência.
func isContextError(f apiFailure) bool {
	if f.code == "context_length_exceeded" {
		return true
	}
	m := strings.ToLower(f.message)
	return f.status == 400 && (strings.Contains(m, "context length") || strings.Contains(m, "context window") ||
		strings.Contains(m, "maximum context"))
}

// isReasoningError diz se o 400 culpa o parâmetro reasoning (o modelo não
// raciocina, ou não aceita o esforço pedido).
func isReasoningError(f apiFailure) bool {
	return f.param == "reasoning" || strings.HasPrefix(f.param, "reasoning.") || f.param == "reasoning_effort"
}

// isSummaryError diz se o erro culpa o resumo do raciocínio
// (reasoning.summary): a organização sem verificação, para os modelos mais
// novos. A documentação não diz a forma desse erro; o param e a mensagem
// cobrem as duas leituras.
func isSummaryError(f apiFailure) bool {
	if f.param == "reasoning.summary" {
		return true
	}
	m := strings.ToLower(f.message)
	return (f.status == 400 || f.status == 403) && strings.Contains(m, "summar") &&
		(strings.Contains(m, "verif") || strings.HasPrefix(f.param, "reasoning"))
}

// firstNonEmpty devolve o primeiro texto não vazio, ou "?".
func firstNonEmpty(texts ...string) string {
	for _, t := range texts {
		if t != "" {
			return t
		}
	}
	return "?"
}
