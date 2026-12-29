package lmstudio

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/llm/aihttp"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Mensagens compartilhadas; todas identificam o LM Studio para indicar onde agir.
var (
	errCanceled     = i18n.New("a chamada ao LM Studio foi cancelada")
	errNoModel      = i18n.New("nenhum modelo do LM Studio escolhido: escolha um na aba da IA")
	errNoText       = i18n.New("o LM Studio não devolveu texto")
	errIncomplete   = i18n.New("a resposta do LM Studio terminou antes do fim")
	errBadFormat    = i18n.New("a resposta do LM Studio não veio no formato esperado")
	errRefusal      = i18n.New("o modelo do LM Studio recusou o pedido")
	errContext      = i18n.New("o pedido não cabe na janela de contexto do modelo carregado no LM Studio: carregue o modelo com uma janela maior no LM Studio, ou escolha menos alvos ou desligue os corpos dos exemplos")
	errIncompleteRq = i18n.New("pedido de geração ao LM Studio incompleto: faltam o prompt de sistema, o contexto, o pedido ou o esquema")
	errNoPermission = i18n.New("o token salvo não tem permissão para isto no LM Studio: confira as permissões dele no aplicativo")
)

// contextMarker identifica o bloco de contexto (internal/application/mockgen)
// para evitar ecoar o pedido em mensagens de erro.
const contextMarker = "collection_context"

// connectionError classifica a falha de http.Client.Do (nenhuma resposta).
// O erro do transporte fica aqui: ele traz a URL e, num dia ruim, mais do que
// devia; dele só vão ao log o texto limpo, e à tela a mensagem do catálogo.
func (c *Client) connectionError(ctx context.Context, watchdog *aihttp.Watchdog, err error, base, token string) *llm.Error {
	if watchdog != nil {
		if cause := watchdog.Cause(); cause != nil {
			return c.timeoutError(cause, base, false)
		}
	}
	if ctx.Err() != nil {
		return &llm.Error{Kind: ai.AIErrorUpstream, Err: errCanceled}
	}
	switch {
	case errors.Is(err, aihttp.ErrRedirect):
		c.cfg.Log.Warn("o LM Studio respondeu com um redirecionamento; não seguido", "address", base)
		return &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.Errorf("chamar o LM Studio em %s: %w", base, aihttp.ErrRedirect)}
	case errors.Is(err, aihttp.ErrNotLoopback):
		// Antes de IsDialError: também é erro de discagem, mas não é o
		// servidor fora do ar — é um nome que resolveu para fora da máquina.
		c.cfg.Log.Warn("o endereço do LM Studio levou para fora desta máquina; nada foi mandado", "address", base)
		return &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.Errorf("chamar o LM Studio em %s: %w", base, aihttp.ErrNotLoopback)}
	case aihttp.IsDialError(err):
		return &llm.Error{Kind: ai.AIErrorNetwork,
			Err: i18n.Errorf("o LM Studio não respondeu em %s: abra o aplicativo e ligue o servidor local (ou rode lms server start)", base)}
	}
	c.cfg.Log.Warn("sem conexão com o LM Studio", "address", base, "error", aihttp.CleanMessage(err.Error(), token))
	return &llm.Error{Kind: ai.AIErrorNetwork,
		Err: i18n.Errorf("não foi possível falar com o LM Studio em %s: confira se o aplicativo está aberto e tente de novo", base)}
}

// timeoutError é a vigia que cortou a chamada. quick marca as chamadas de
// listar e testar, cujo prazo é de segundos: ali o servidor não está carregando
// nada, e o silêncio é aplicativo travado.
func (c *Client) timeoutError(cause error, base string, quick bool) *llm.Error {
	var te *aihttp.TimeoutError
	errors.As(cause, &te)
	if te == nil {
		te = &aihttp.TimeoutError{}
	}
	c.cfg.Log.Warn("o LM Studio passou do prazo", "address", base, "total", te.Total, "before_first_byte", te.FirstByte, "timeout", te.After)
	switch {
	case quick:
		return &llm.Error{Kind: ai.AIErrorNetwork,
			Err: i18n.Errorf("o LM Studio em %s demorou demais para responder: confira se o aplicativo não está travado e tente de novo", base)}
	case te.Total:
		return &llm.Error{Kind: ai.AIErrorNetwork,
			Err: i18n.Errorf("a geração no LM Studio passou do prazo total de %d minutos: peça menos mocks de uma vez ou use um modelo menor", minutes(te.After))}
	}
	return &llm.Error{Kind: ai.AIErrorNetwork,
		Err: i18n.Errorf("o LM Studio em %s ficou mais de %d s sem responder: o modelo pode estar carregando ou lendo um pedido grande; tente de novo com menos alvos ou com um modelo menor", base, seconds(te.After))}
}

func minutes(d time.Duration) int { return max(int(d.Round(time.Minute)/time.Minute), 1) }
func seconds(d time.Duration) int { return max(int(d.Round(time.Second)/time.Second), 1) }

// statusError classifica uma resposta HTTP de erro (ou o 200 que não é o que
// devia ser), já lida por aihttp.ReadError com o token como segredo. Os dois
// formatos de corpo do LM Studio ({"error": "texto"} e {"error": {message,
// type, param, code}}) chegam iguais aqui. model é o id pedido ("" na
// lista); hasToken diz se havia token salvo, para o 401 dizer o que fazer.
func (c *Client) statusError(e aihttp.APIError, base, model string, hasToken bool) *llm.Error {
	msg := serverMessage(e)
	c.cfg.Log.Warn("o LM Studio respondeu com erro", "address", base, "status", e.Status, "type", e.Type, "code", e.Code, "param", e.Param)
	lower := strings.ToLower(msg)
	switch {
	case e.Status == http.StatusUnauthorized && hasToken:
		return &llm.Error{Kind: ai.AIErrorAuth,
			Err: i18n.Errorf("o LM Studio em %s recusou o token salvo: confira o token na aba da IA ou crie outro no aplicativo", base)}
	case e.Status == http.StatusUnauthorized:
		return &llm.Error{Kind: ai.AIErrorAuth,
			Err: i18n.Errorf("o LM Studio em %s pede um token: crie um no aplicativo (Developer, Manage Tokens) e salve-o na aba da IA", base)}
	case e.Status == http.StatusForbidden:
		return &llm.Error{Kind: ai.AIErrorPermission, Err: errNoPermission}
	case isContextError(lower):
		return &llm.Error{Kind: ai.AIErrorContext, Err: errContext}
	case model != "" && strings.Contains(lower, "no models loaded"):
		// Como a lista já foi conferida, "No models loaded" indica JIT
		// desligado com o modelo fora da memória, não modelo inexistente.
		return &llm.Error{Kind: ai.AIErrorModel,
			Err: i18n.Errorf("o modelo %q não está carregado no LM Studio e a carga automática está desligada: carregue-o no aplicativo (ou rode lms load %s)", model, model)}
	case model != "" && (e.Code == "model_not_found" || e.Param == "model"):
		return &llm.Error{Kind: ai.AIErrorModel,
			Err: i18n.Errorf("o modelo %q não está no LM Studio em %s: baixe-o no aplicativo ou escolha outro na aba da IA", model, base)}
	case e.Status == http.StatusTooManyRequests:
		// O LM Studio põe na fila o que passa do parallel (medido) e não
		// mandou 429 nem 503; um proxy ou uma versão que mande têm o mesmo
		// tipo que no Ollama.
		return &llm.Error{Kind: ai.AIErrorRate, Err: i18n.New("o LM Studio limitou a taxa de pedidos: espere um pouco e tente de novo")}
	case e.Status == http.StatusServiceUnavailable:
		return &llm.Error{Kind: ai.AIErrorOverloaded, Err: i18n.New("o LM Studio está ocupado com outros pedidos: espere a geração em curso terminar e tente de novo")}
	case e.Status == http.StatusOK || e.Status == http.StatusNotFound || e.Status == http.StatusMethodNotAllowed:
		// O 200 com {"error": "Unexpected endpoint…"} é o LM Studio de antes
		// do 0.4.0 (sem /api/v1); o 404 e o 405, outro programa na porta.
		return &llm.Error{Kind: ai.AIErrorUpstream, Err: errVersion(base)}
	case msg == "":
		return &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.Errorf("o LM Studio respondeu com erro %d", e.Status)}
	}
	return &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.Errorf("o LM Studio respondeu com erro %d: %s", e.Status, msg)}
}

// errVersion é o servidor que não fala a API de lista do LM Studio 0.4.0: um
// LM Studio antigo, ou outro programa no endereço.
func errVersion(base string) error {
	return i18n.Errorf("o servidor em %s não respondeu como o LM Studio 0.4.0 ou mais novo: atualize o LM Studio ou confira o endereço na aba da IA", base)
}

// streamError classifica o erro que chega dentro de um fluxo que começou com
// 200 — o "event: error" e o "data: {"error": …}" —, como o de janela
// estourada, que o LM Studio só manda assim quando o pedido é em fluxo.
func (c *Client) streamError(e aihttp.APIError, base string) *llm.Error {
	msg := serverMessage(e)
	c.cfg.Log.Warn("o LM Studio interrompeu a resposta", "address", base, "type", e.Type, "code", e.Code)
	if isContextError(strings.ToLower(msg)) {
		return &llm.Error{Kind: ai.AIErrorContext, Err: errContext}
	}
	if msg == "" {
		return &llm.Error{Kind: ai.AIErrorUpstream, Err: errIncomplete}
	}
	return &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.Errorf("o LM Studio interrompeu a resposta: %s", msg)}
}

// serverMessage devolve a mensagem já higienizada por aihttp, ou vazio se
// citar o bloco de contexto (evitando ecoar o corpo do pedido).
func serverMessage(e aihttp.APIError) string {
	if strings.Contains(strings.ToLower(e.Message), contextMarker) {
		return ""
	}
	return e.Message
}

// isContextError reconhece, na mensagem em minúsculas, o pedido maior que a
// janela carregada: "The number of tokens to keep from the initial prompt is
// greater than the context length" (medido, com e sem fluxo), e as variações
// que citam a janela.
func isContextError(lower string) bool {
	return strings.Contains(lower, "context length") || strings.Contains(lower, "context window") ||
		strings.Contains(lower, "context size")
}
