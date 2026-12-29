package ollama

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/llm/aihttp"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// errCanceled é o fim de uma chamada que quem pediu desistiu de esperar
// (fechou a conexão). Ninguém a lê na tela — a conexão já se foi —, mas ela
// tem tipo, como toda falha daqui.
var errCanceled = i18n.New("a chamada ao Ollama foi cancelada")

// fail monta o *llm.Error e registra no log o que o operador precisa para
// entender a falha: o tipo, o status e a mensagem do servidor, já limpa.
// Nunca o corpo mandado nem o raciocínio.
func (c *Client) fail(kind string, cause error, status int, msg string) *llm.Error {
	c.cfg.Log.Warn("falha na chamada ao Ollama", "type", kind, "status", status, "server_error", msg)
	return &llm.Error{Kind: kind, Err: cause}
}

// noConnection classifica a falha de uma chamada que não chegou a ter
// resposta (ou cuja leitura caiu): prazo da vigia, cancelamento de quem
// pediu, destino recusado, servidor fora do ar. ctx é o contexto da chamada
// (o que a vigia devolveu): a causa do cancelamento mora nele, e não no erro
// do transporte, que só diz "context canceled". isGeneration diz se a chamada
// é a da geração (prazos longos) ou uma consulta curta (listar, testar,
// conferir o modelo), para a mensagem do prazo dizer o que fazer.
func (c *Client) noConnection(ctx context.Context, err error, addr string, isGeneration bool) *llm.Error {
	var cause *aihttp.TimeoutError
	if !errors.As(context.Cause(ctx), &cause) {
		errors.As(err, &cause)
	}
	switch {
	case cause != nil:
		return c.byTimeout(cause, addr, isGeneration)
	case ctx.Err() != nil || errors.Is(err, context.Canceled):
		return &llm.Error{Kind: ai.AIErrorUpstream, Err: errCanceled}
	case errors.Is(err, aihttp.ErrNotLoopback):
		// Antes de IsDialError: a recusa do discador também é erro de
		// discagem, e quer dizer outra coisa — o endereço leva para fora.
		c.cfg.Log.Warn("o endereço do Ollama leva para fora desta máquina; a conexão foi recusada")
		return &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.Errorf("chamar o Ollama em %s: %w", addr, aihttp.ErrNotLoopback)}
	case errors.Is(err, aihttp.ErrRedirect):
		c.cfg.Log.Warn("o Ollama respondeu com um redirecionamento; o redirecionamento não é seguido")
		return &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.Errorf("chamar o Ollama em %s: %w", addr, aihttp.ErrRedirect)}
	case errors.Is(err, aihttp.ErrTooLarge):
		c.cfg.Log.Warn("resposta do Ollama grande demais; descartada", "error", err)
		return &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.Errorf("ler a resposta do Ollama: %w", err)}
	case aihttp.IsDialError(err):
		c.cfg.Log.Warn("o Ollama não respondeu", "address", addr)
		return &llm.Error{Kind: ai.AIErrorNetwork, Err: noResponse(addr)}
	}
	// O erro do transporte pode trazer a URL e detalhes da conexão: vai ao
	// log, e a mensagem da tela é a nossa.
	c.cfg.Log.Warn("a conexão com o Ollama caiu", "error", err)
	return &llm.Error{Kind: ai.AIErrorNetwork, Err: i18n.Errorf("a conexão com o Ollama em %s caiu: tente de novo", addr)}
}

// noResponse indica Ollama inacessível e sugere como iniciá-lo.
func noResponse(addr string) error {
	return i18n.Errorf("o Ollama não respondeu em %s: abra o Ollama (ou rode ollama serve)", addr)
}

// byTimeout traduz a causa da vigia. O silêncio antes do primeiro byte é a
// carga do modelo e a leitura do prompt, que num computador sem GPU dedicada
// levam minutos: a saída é um modelo menor ou menos contexto, não insistir.
func (c *Client) byTimeout(cause *aihttp.TimeoutError, addr string, isGeneration bool) *llm.Error {
	c.cfg.Log.Warn("prazo vencido na chamada ao Ollama", "total", cause.Total, "before_first_byte", cause.FirstByte, "timeout", cause.After)
	timeout := formatDuration(cause.After)
	switch {
	case !isGeneration:
		// O prazo curto de listar, testar e conferir o modelo: o Ollama não
		// está ouvindo ali, ou está travado.
		return &llm.Error{Kind: ai.AIErrorNetwork, Err: noResponse(addr)}
	case cause.Total:
		return &llm.Error{Kind: ai.AIErrorNetwork, Err: i18n.Errorf("a geração no Ollama passou do prazo de %s: escolha menos alvos ou um modelo menor", timeout)}
	case cause.FirstByte:
		return &llm.Error{Kind: ai.AIErrorNetwork, Err: i18n.Errorf("o Ollama não começou a responder em %s: o modelo pode ser pesado demais para esta máquina; escolha um modelo menor ou menos alvos", timeout)}
	}
	return &llm.Error{Kind: ai.AIErrorNetwork, Err: i18n.Errorf("o Ollama parou de responder no meio da geração por %s: tente de novo", timeout)}
}

// formatDuration escreve um prazo para a mensagem: "10 min", "3 s". As unidades
// valem nos três idiomas.
func formatDuration(d time.Duration) string {
	switch {
	case d >= time.Minute && d%time.Minute == 0:
		return fmt.Sprintf("%d min", d/time.Minute)
	case d >= time.Second && d%time.Second == 0:
		return fmt.Sprintf("%d s", d/time.Second)
	}
	return d.String()
}

// contextSizePattern lê o 400 do Ollama para o pedido maior que a janela
// (truncate: false) sem shift: "request (4543 tokens) exceeds the available
// context size (4096 tokens), try increasing it" (medido na 0.40.22). Os
// números entram na nossa mensagem; o resto não.
var contextSizePattern = regexp.MustCompile(`request \((\d{1,10}) tokens\) exceeds the available context size \((\d{1,10}) tokens\)`)

// contextExceeded diz se a mensagem do servidor é a do pedido maior que a
// janela. São duas na 0.40.22, medidas: a de contextSizePattern, e — com
// shift: false, que o Resqui manda sempre — "the prompt is longer than the
// context length currently available to the model; …", sem os números.
func contextExceeded(msg string) bool {
	m := strings.ToLower(msg)
	return strings.Contains(m, "exceeds the available context size") ||
		strings.Contains(m, "prompt is longer than the context length")
}

// contextError é o erro context com os números que o servidor deu ou, sem
// eles, com a janela que o Resqui pediu (numCtx; zero quando não se sabe).
func contextError(msg, model string, numCtx int) error {
	if m := contextSizePattern.FindStringSubmatch(msg); m != nil {
		promptTokens, _ := strconv.Atoi(m[1])
		windowTokens, _ := strconv.Atoi(m[2])
		return i18n.Errorf("o pedido tem %d tokens e não cabe na janela de %d tokens que o Ollama abriu para o modelo %s: escolha menos alvos, desligue os corpos dos exemplos ou use um modelo com janela maior", promptTokens, windowTokens, model)
	}
	if numCtx > 0 {
		return i18n.Errorf("o pedido não cabe na janela de %d tokens que o Ollama abriu para o modelo %s: escolha menos alvos, desligue os corpos dos exemplos ou use um modelo com janela maior", numCtx, model)
	}
	return i18n.Errorf("o pedido não cabe na janela de contexto do modelo %s no Ollama: escolha menos alvos, desligue os corpos dos exemplos ou use um modelo com janela maior", model)
}

// outOfMemory diz se a mensagem do servidor é a do processo do modelo morto ao
// carregar (500 "llama-server process has terminated: signal: killed", medido
// com uma janela que não cabia na memória) ou outra forma de falta de memória.
func outOfMemory(msg string) bool {
	m := strings.ToLower(msg)
	return strings.Contains(m, "signal: killed") || strings.Contains(m, "out of memory") ||
		strings.Contains(m, "requires more system memory") || strings.Contains(m, "insufficient memory")
}

// serverMessage é a mensagem do Ollama pronta para entrar na nossa: já limpa
// por aihttp (sem controle, cortada), e vazia quando cita o bloco de contexto
// — aí ela está ecoando o corpo do pedido, que não volta em erro.
func serverMessage(e aihttp.APIError) string {
	if strings.Contains(strings.ToLower(e.Message), "collection_context") {
		return ""
	}
	return e.Message
}

// byStatus classifica a resposta de erro do Ollama pelo status e, nos que o
// pedem, pela mensagem (o Ollama manda só {"error": "texto"}). numCtx é a
// janela pedida, para a mensagem da falta de memória; zero fora da geração.
func (c *Client) byStatus(e aihttp.APIError, addr, model string, numCtx int) *llm.Error {
	msg := serverMessage(e)
	lower := strings.ToLower(msg)
	switch {
	case contextExceeded(msg):
		return c.fail(ai.AIErrorContext, contextError(msg, model, numCtx), e.Status, msg)
	case e.Status == http.StatusNotFound && model != "":
		return c.fail(ai.AIErrorModel, missingModel(model), e.Status, msg)
	case strings.Contains(lower, "does not support thinking"):
		// Não acontece: o Resqui não manda think. Se um dia mandar, é o
		// modelo que não serve assim.
		return c.fail(ai.AIErrorModel, i18n.Errorf("o modelo %s do Ollama não aceita o raciocínio pedido: escolha outro na aba IA", model), e.Status, msg)
	case outOfMemory(msg) && numCtx > 0:
		return c.fail(ai.AIErrorUpstream, i18n.Errorf("o Ollama não conseguiu carregar o modelo %s com uma janela de %d tokens (faltou memória): escolha um modelo menor ou menos alvos", model, numCtx), e.Status, msg)
	case outOfMemory(msg):
		return c.fail(ai.AIErrorUpstream, i18n.Errorf("o Ollama não conseguiu carregar o modelo %s (faltou memória): escolha um modelo menor", model), e.Status, msg)
	case e.Status == http.StatusUnauthorized:
		// O Ollama local não pede credencial; quem pede é a nuvem dele (que
		// o Resqui não usa) ou outro servidor no endereço.
		return c.fail(ai.AIErrorAuth, i18n.Errorf("o servidor em %s pediu credencial, e o Resqui fala com o Ollama local sem chave: confira o endereço na aba IA", addr), e.Status, msg)
	case e.Status == http.StatusForbidden:
		return c.fail(ai.AIErrorPermission, i18n.Errorf("o Ollama em %s recusou o pedido: confira o endereço na aba IA e se OLLAMA_ORIGINS não foi mudado", addr), e.Status, msg)
	case e.Status == http.StatusTooManyRequests:
		return c.fail(ai.AIErrorRate, i18n.New("o Ollama limitou a taxa de pedidos: espere um pouco e tente de novo"), e.Status, msg)
	case e.Status == http.StatusServiceUnavailable || e.Status == http.StatusBadGateway:
		// 503 é a fila cheia do Ollama (OLLAMA_MAX_QUEUE): ele atende uma
		// geração por vez por padrão.
		return c.fail(ai.AIErrorOverloaded, i18n.New("o Ollama está ocupado com outros pedidos: espere a geração em curso terminar e tente de novo"), e.Status, msg)
	case msg == "":
		return c.fail(ai.AIErrorUpstream, i18n.Errorf("o Ollama respondeu com erro %d", e.Status), e.Status, msg)
	}
	return c.fail(ai.AIErrorUpstream, i18n.Errorf("o Ollama respondeu com erro %d: %s", e.Status, msg), e.Status, msg)
}

// midStreamError classifica o erro que chega numa linha {"error": …} no meio do
// fluxo, com o status 200 que já tinha saído (medido: "an error was
// encountered while running the model: unexpected EOF" quando o processo do
// modelo morre).
func (c *Client) midStreamError(e aihttp.APIError, model string, numCtx int) *llm.Error {
	msg := serverMessage(e)
	switch {
	case contextExceeded(msg):
		return c.fail(ai.AIErrorContext, contextError(msg, model, numCtx), 0, msg)
	case outOfMemory(msg):
		return c.fail(ai.AIErrorUpstream, i18n.Errorf("o Ollama não conseguiu carregar o modelo %s com uma janela de %d tokens (faltou memória): escolha um modelo menor ou menos alvos", model, numCtx), 0, msg)
	case msg == "":
		return c.fail(ai.AIErrorUpstream, i18n.New("o Ollama interrompeu a resposta"), 0, msg)
	}
	return c.fail(ai.AIErrorUpstream, i18n.Errorf("o Ollama interrompeu a resposta: %s", msg), 0, msg)
}

// missingModel é o modelo que não está instalado: o comando que resolve.
func missingModel(model string) error {
	return i18n.Errorf("o modelo %s não está instalado no Ollama: rode ollama pull %s", model, model)
}
