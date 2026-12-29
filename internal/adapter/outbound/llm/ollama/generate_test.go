package ollama

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/llm/aihttp"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// sampleOutputJSON é a resposta do modelo, no formato do esquema da geração.
const sampleOutputJSON = `{"mocks":[{"target":"T1","name":"Buscar","code":"function handle(req, ctx) { return {status: 200}; }"}],"state":"","notes":"ok"}`

// sampleSchema é um esquema pequeno, com as chaves numa ordem que não é a
// alfabética: o teste confere que ele chega ao Ollama byte a byte.
const sampleSchema = `{"type":"object","properties":{"mocks":{"type":"array"},"state":{"type":"string"},"notes":{"type":"string"}},"required":["mocks","state","notes"],"additionalProperties":false}`

// sampleThinkingText é o pensamento do modelo: o teste confere que ele nunca
// sai em progresso, log ou resultado.
const sampleThinkingText = "Okay, o usuario quer um mock SEGREDO-DO-PENSAMENTO"

func sampleGenerateRequest(model string) llm.GenerateRequest {
	return llm.GenerateRequest{
		Model:   model,
		System:  "You write mock handlers.",
		Context: "<collection_context>\nCONTEXTO-DA-COLECAO GET /users/{id}\n</collection_context>",
		Prompt:  "gere um mock para T1",
		Schema:  json.RawMessage(sampleSchema),
	}
}

// chunkLine é uma linha do fluxo nativo, na forma medida.
func chunkLine(model, content, thinking string) string {
	c, _ := json.Marshal(content)
	if thinking == "" {
		return fmt.Sprintf(`{"model":%q,"created_at":"2026-12-16T20:16:57.617540751Z","message":{"role":"assistant","content":%s},"done":false}`, model, c)
	}
	th, _ := json.Marshal(thinking)
	return fmt.Sprintf(`{"model":%q,"created_at":"2026-12-16T20:16:44.873727093Z","message":{"role":"assistant","content":%s,"thinking":%s},"done":false}`, model, c, th)
}

// finalLine é a última linha, medida: done, o motivo e as contagens.
func finalLine(model, reason string) string {
	return fmt.Sprintf(`{"model":%q,"created_at":"2026-12-16T20:17:04.543007713Z","message":{"role":"assistant","content":""},"done":true,"done_reason":%q,"total_duration":19735501551,"load_duration":548417,"prompt_eval_count":130,"prompt_eval_cached_count":124,"prompt_eval_duration":24021000,"eval_count":1179,"eval_duration":19697073000}`, model, reason)
}

// thinkingResponse é a sequência do qwen3:0.6b: raciocínio em pedaços,
// depois o JSON em pedaços, depois a linha final.
func thinkingResponse(model string) []string {
	var lines []string
	for _, p := range strings.SplitAfter(sampleThinkingText, " ") {
		lines = append(lines, chunkLine(model, "", p))
	}
	for _, p := range []string{sampleOutputJSON[:20], sampleOutputJSON[20:70], sampleOutputJSON[70:]} {
		lines = append(lines, chunkLine(model, p, ""))
	}
	return append(lines, finalLine(model, "stop"))
}

// plainResponse é a do qwen2.5:0.5b.
func plainResponse(model string) []string {
	return []string{chunkLine(model, sampleOutputJSON[:50], ""), chunkLine(model, sampleOutputJSON[50:], ""), finalLine(model, "stop")}
}

// ndjsonHandler responde o fluxo nativo, linha a linha, com uma pausa opcional
// entre as linhas; para quando o cliente fecha a conexão.
func ndjsonHandler(lines []string, delay time.Duration) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.WriteHeader(http.StatusOK)
		fl, _ := w.(http.Flusher)
		for _, l := range lines {
			if r.Context().Err() != nil {
				return
			}
			io.WriteString(w, l+"\n")
			if fl != nil {
				fl.Flush()
			}
			if delay > 0 {
				select {
				case <-r.Context().Done():
					return
				case <-time.After(delay):
				}
			}
		}
	}
}

// progressLog guarda os passos, seguro para goroutines (o batimento chama de
// outra).
type progressLog struct {
	mu    sync.Mutex
	items []llm.Progress
}

func (p *progressLog) record(x llm.Progress) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.items = append(p.items, x)
}

func (p *progressLog) list() []llm.Progress {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]llm.Progress(nil), p.items...)
}

// stages resume a sequência, sem repetir etapas seguidas.
func (p *progressLog) stages() string {
	var out []string
	for _, x := range p.list() {
		if len(out) == 0 || out[len(out)-1] != x.Stage {
			out = append(out, x.Stage)
		}
	}
	return strings.Join(out, ",")
}

func TestGenerateStreamWithThinking(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	f.route("POST /api/chat", ndjsonHandler(thinkingResponse("qwen3:0.6b"), 0))
	log := &logBuffer{}
	c := newTestClient(log)
	var p progressLog
	res, err := c.Generate(context.Background(), configFor(f, "qwen3:0.6b"), sampleGenerateRequest("qwen3:0.6b"), p.record)
	if err != nil {
		t.Fatalf("Generate = %v", err)
	}
	if res.Text != sampleOutputJSON || res.Model != "qwen3:0.6b" {
		t.Errorf("resultado = %+v", res)
	}
	if res.Usage != (ai.MockGenerationUsage{InputTokens: 130, OutputTokens: 1179}) {
		t.Errorf("uso = %+v", res.Usage)
	}
	if got := p.stages(); got != "sending,waiting,thinking,writing" {
		t.Errorf("etapas = %s", got)
	}
	var thought, written int
	for _, x := range p.list() {
		switch x.Stage {
		case ai.MockGenerationThinking:
			thought = x.Chars
		case ai.MockGenerationWriting:
			written = x.Chars
		case ai.MockGenerationWaiting, ai.MockGenerationSending:
			if x.Chars != 0 {
				t.Errorf("%s com Chars %d", x.Stage, x.Chars)
			}
		}
	}
	if thought != len([]rune(sampleThinkingText)) || written != len(sampleOutputJSON) {
		t.Errorf("contagens: raciocínio %d, texto %d", thought, written)
	}
	if strings.Contains(log.String(), "SEGREDO-DO-PENSAMENTO") || strings.Contains(log.String(), "CONTEXTO-DA-COLECAO") ||
		strings.Contains(res.Text, "SEGREDO-DO-PENSAMENTO") {
		t.Errorf("o raciocínio ou o contexto vazou: %s", log.String())
	}

	// A conferência antes, a geração depois; nada mais, e nenhuma rota com
	// o id do modelo.
	var routes []string
	for _, v := range f.seen("") {
		routes = append(routes, v.method+" "+v.path)
		if v.query != "" || strings.Contains(v.path, "qwen") {
			t.Errorf("o id foi na URL: %s?%s", v.path, v.query)
		}
	}
	if got := strings.Join(routes, ";"); got != "GET /api/tags;POST /api/chat" {
		t.Errorf("rotas = %s", got)
	}
}

// O pedido de /api/chat é travado campo a campo: truncate e shift SEMPRE
// presentes e falsos (os nomes errados seriam ignorados em silêncio pelo
// Ollama), sem think, sem keep_alive, o esquema byte a byte e a janela em
// degraus.
func TestChatRequestLocked(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	f.route("POST /api/chat", ndjsonHandler(plainResponse("qwen2.5:0.5b"), 0))
	c := newTestClient(&logBuffer{})
	req := sampleGenerateRequest("qwen2.5:0.5b")
	req.Turns = []llm.Turn{{Prompt: "primeiro pedido", Output: `{"mocks":[],"state":"","notes":"antes"}`}}
	if _, err := c.Generate(context.Background(), configFor(f, "qwen2.5:0.5b"), req, nil); err != nil {
		t.Fatalf("Generate = %v", err)
	}
	v := f.seen("/api/chat")
	if len(v) != 1 {
		t.Fatalf("%d pedidos ao chat", len(v))
	}
	p := v[0]
	if p.method != http.MethodPost || p.header.Get("Content-Type") != "application/json" || p.header.Get("Authorization") != "" {
		t.Errorf("cabeçalho = %v", p.header)
	}
	var keys []string
	for k := range p.body {
		keys = append(keys, k)
	}
	if len(keys) != 7 {
		t.Errorf("chaves do corpo = %v", keys)
	}
	if p.body["model"] != "qwen2.5:0.5b" || p.body["stream"] != true {
		t.Errorf("model/stream = %v %v", p.body["model"], p.body["stream"])
	}
	for _, k := range []string{"truncate", "shift"} {
		if b, ok := p.body[k].(bool); !ok || b {
			t.Errorf("%s = %v (presente e falso, sempre)", k, p.body[k])
		}
	}
	for _, k := range []string{"think", "keep_alive", "max_tokens", "temperature"} {
		if _, ok := p.body[k]; ok {
			t.Errorf("o corpo leva %s", k)
		}
	}
	if !strings.Contains(p.raw, `"format":`+sampleSchema+`,`) {
		t.Errorf("o esquema não foi como veio: %s", p.raw)
	}
	if got := fmt.Sprint(p.body["options"]); got != "map[num_ctx:16384 num_predict:8192]" {
		t.Errorf("options = %s", got)
	}
	var body struct{ Messages []chatMessage }
	_ = json.Unmarshal([]byte(p.raw), &body)
	want := []chatMessage{
		{"system", req.System},
		{"user", req.Context + "\n\nprimeiro pedido"},
		{"assistant", `{"mocks":[],"state":"","notes":"antes"}`},
		{"user", req.Prompt},
	}
	if fmt.Sprint(body.Messages) != fmt.Sprint(want) {
		t.Errorf("mensagens = %+v", body.Messages)
	}
}

func TestGenerateWithoutThinkingAndDifferentServerModel(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	// O servidor diz que respondeu outro modelo: o resultado diz o pedido.
	f.route("POST /api/chat", ndjsonHandler(plainResponse("outro-modelo:70b"), 0))
	c := newTestClient(&logBuffer{})
	var p progressLog
	res, err := c.Generate(context.Background(), configFor(f, "qwen2.5:0.5b"), sampleGenerateRequest("qwen2.5:0.5b"), p.record)
	if err != nil {
		t.Fatalf("Generate = %v", err)
	}
	if res.Model != "qwen2.5:0.5b" || res.Text != sampleOutputJSON {
		t.Errorf("resultado = %+v", res)
	}
	if got := p.stages(); got != "sending,waiting,writing" {
		t.Errorf("etapas = %s", got)
	}
}

// "qwen3" é "qwen3:latest" no Ollama: a conferência casa os dois.
func TestUntaggedModelMatchesLatest(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	f.route("GET /api/tags", fixedJSON(http.StatusOK, `{"models":[{"name":"qwen3:latest","model":"qwen3:latest","details":{"context_length":40960},"capabilities":["completion"]}]}`))
	f.route("POST /api/chat", ndjsonHandler(plainResponse("qwen3:latest"), 0))
	c := newTestClient(&logBuffer{})
	if _, err := c.Generate(context.Background(), configFor(f, "qwen3"), sampleGenerateRequest("qwen3"), nil); err != nil {
		t.Fatalf("Generate = %v", err)
	}
}

func TestBuildPlanWindow(t *testing.T) {
	cases := []struct {
		name        string
		bytes       int
		window      int
		maxTokens   int64
		ctx, output int
		reject      bool
	}{
		// O pedido pequeno cai no degrau de 16384, e não no de 32768: é o que
		// o teto padrão de 8192 compra (memória num Mac de 16 GB).
		{"pequeno, janela grande", 300, 40960, 0, 16384, 8192, false},
		{"pequeno, janela de 32768", 300, 32768, 0, 16384, 8192, false},
		{"pequeno, janela desconhecida", 300, 0, 0, 16384, 8192, false},
		{"pequeno de verdade (o prompt de sistema e um alvo)", 10542, 40960, 0, 16384, 8192, false},
		{"maior que cabe em 16384", 23100, 40960, 0, 32768, 8192, false},
		{"janela de 8192 corta a saída", 300, 8192, 0, 8192, 7580, false},
		{"saída cortada pela entrada", 75000, 32768, 0, 32768, 7256, false},
		{"saída no mínimo", 93000, 32768, 0, 32768, 2048, false},
		{"teto pedido menor", 300, 40960, 4096, 8192, 4096, false},
		{"teto pedido maior que o padrão", 300, 40960, 30000, 16384, 8192, false},
		{"contexto cheio, janela de 128 mil", 200 << 10, 131072, 0, 131072, 8192, false},
		{"contexto cheio, janela de 100 mil", 200 << 10, 100000, 0, 100000, 8192, false},
		{"contexto cheio, janela de 40960", 200 << 10, 40960, 0, 0, 0, true},
		{"além do maior degrau, janela desconhecida", 500000, 0, 0, 180224, 8192, false},
		{"otimista no limite", 4.5 * (8192 - 2048), 8192, 0, 8192, 2048, false},
		{"otimista um token além", 4.5*(8192-2048) + 5, 8192, 0, 0, 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := sampleGenerateRequest("qwen3:0.6b")
			req.System, req.Context, req.Prompt = strings.Repeat("x", tc.bytes), "", ""
			req.MaxTokens = tc.maxTokens
			p, err := buildPlan(req, tc.window)
			if tc.reject {
				if err == nil {
					t.Fatalf("passou: %+v", p)
				}
				return
			}
			if err != nil || p.numCtx != tc.ctx || p.numPredict != tc.output {
				t.Errorf("plano = %+v, %v; quer ctx %d, saída %d", p, err, tc.ctx, tc.output)
			}
			if p.numPredict > p.numCtx {
				t.Errorf("saída maior que a janela: %+v", p)
			}
		})
	}
}

// Quando nem a estimativa otimista cabe, o erro é context ANTES de mandar,
// com os números e o que fazer.
func TestOversizedContextNotSent(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	f.route("GET /api/tags", fixedJSON(http.StatusOK, `{"models":[{"name":"pequeno:1b","details":{"context_length":8192},"capabilities":["completion"]}]}`))
	c := newTestClient(&logBuffer{})
	req := sampleGenerateRequest("pequeno:1b")
	req.Context = strings.Repeat("dado ", 9000)
	var p progressLog
	_, err := c.Generate(context.Background(), configFor(f, "pequeno:1b"), req, p.record)
	if llm.KindOf(err) != ai.AIErrorContext {
		t.Fatalf("err = %v (%s)", err, llm.KindOf(err))
	}
	// Nenhuma etapa antes da recusa: sem progresso, a rota ainda responde o
	// 422 em JSON, e não um evento num fluxo aberto (o mesmo do LM Studio).
	if got := p.stages(); got != "" {
		t.Errorf("etapas antes da recusa = %q", got)
	}
	cons, _ := llm.EstimateTokens(llm.RequestBytes(req))
	if msg := err.Error(); !strings.Contains(msg, fmt.Sprintf("cerca de %d tokens", cons)) || !strings.Contains(msg, "aceita até 8192") ||
		!strings.Contains(msg, "escolha menos alvos") {
		t.Errorf("mensagem = %q", msg)
	}
	if n := len(f.seen("/api/chat")); n != 0 {
		t.Errorf("%d pedidos ao chat", n)
	}
}

func TestUnsuitableModelNotSent(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	f.route("GET /api/tags", fixedJSON(http.StatusOK, `{"models":[`+qwen3+`,`+
		`{"name":"gpt-oss:20b-cloud","remote_model":"gpt-oss:20b","remote_host":"https://ollama.com:443","capabilities":["completion"]},`+
		`{"name":"meu-proxy:1b","remote_host":"https://outro.exemplo","capabilities":["completion"]},`+
		`{"name":"gemma4:cloud","capabilities":["completion"]},`+
		`{"name":"nomic-embed-text:latest","capabilities":["embedding"]},`+
		`{"name":"misto:1b","capabilities":["completion","embedding"]}]}`))
	c := newTestClient(&logBuffer{})
	cases := []struct{ model, substr string }{
		{"nao-instalado:1b", "o modelo nao-instalado:1b não está instalado no Ollama: rode ollama pull nao-instalado:1b"},
		{"gpt-oss:20b-cloud", "modelos de nuvem do Ollama não são usados"},
		{"meu-proxy:1b", "modelos de nuvem do Ollama não são usados"},
		{"gemma4:cloud", "modelos de nuvem do Ollama não são usados"},
		{"nomic-embed-text:latest", "não gera texto"},
		{"misto:1b", "não gera texto"},
	}
	for _, tc := range cases {
		var p progressLog
		_, err := c.Generate(context.Background(), configFor(f, tc.model), sampleGenerateRequest(tc.model), p.record)
		if llm.KindOf(err) != ai.AIErrorModel || !strings.Contains(err.Error(), tc.substr) {
			t.Errorf("%s: %v (%s)", tc.model, err, llm.KindOf(err))
		}
		if got := p.stages(); got != "" {
			t.Errorf("%s: etapas antes da recusa = %q", tc.model, got)
		}
	}
	if n := len(f.seen("/api/chat")); n != 0 {
		t.Errorf("%d pedidos ao chat", n)
	}
}

func TestIncompleteRequestNotSent(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	c := newTestClient(&logBuffer{})
	// Sem modelo ou com ID inválido deve retornar AIErrorModel (Ollama não tem padrão).
	for _, id := range []string{"", "../api/pull", "a b"} {
		req := sampleGenerateRequest(id)
		var p progressLog
		_, err := c.Generate(context.Background(), configFor(f, "qwen3:0.6b"), req, p.record)
		if llm.KindOf(err) != ai.AIErrorModel || !errors.Is(err, errNoModel) || p.stages() != "" {
			t.Errorf("modelo %q: %v (%s), etapas %q", id, err, llm.KindOf(err), p.stages())
		}
	}
	mutators := []func(*llm.GenerateRequest){
		func(r *llm.GenerateRequest) { r.System = "" },
		func(r *llm.GenerateRequest) { r.Context = "" },
		func(r *llm.GenerateRequest) { r.Prompt = "" },
		func(r *llm.GenerateRequest) { r.Schema = nil },
		func(r *llm.GenerateRequest) { r.Schema = json.RawMessage(`{quebrado`) },
		func(r *llm.GenerateRequest) { r.Turns = []llm.Turn{{Prompt: "a"}} },
	}
	for i, mutate := range mutators {
		req := sampleGenerateRequest("qwen3:0.6b")
		mutate(&req)
		if _, err := c.Generate(context.Background(), configFor(f, req.Model), req, nil); llm.KindOf(err) != ai.AIErrorUpstream {
			t.Errorf("caso %d: %v", i, err)
		}
	}
	if n := len(f.seen("")); n != 0 {
		t.Errorf("%d pedidos saíram", n)
	}
}

// Os erros HTTP medidos (e os documentados) viram os tipos do Resqui, com
// mensagem do Ollama que diz o que fazer.
func TestHTTPErrorsMapToKinds(t *testing.T) {
	cases := []struct {
		name, body string
		status     int
		kind       string
		substr     string
	}{
		{"janela", `{"error":"request (4543 tokens) exceeds the available context size (32768 tokens), try increasing it"}`, 400, ai.AIErrorContext,
			"o pedido tem 4543 tokens e não cabe na janela de 32768 tokens que o Ollama abriu para o modelo qwen3:0.6b"},
		{"janela, com shift false", `{"error":"the prompt is longer than the context length currently available to the model; shorten the prompt, adjust the context length in settings, or use a model with a longer context length"}`, 400, ai.AIErrorContext,
			"o pedido não cabe na janela de 16384 tokens que o Ollama abriu para o modelo qwen3:0.6b"},
		{"modelo ausente", `{"error":"model 'qwen3:0.6b' not found"}`, 404, ai.AIErrorModel, "rode ollama pull qwen3:0.6b"},
		{"raciocínio", `{"error":"\"qwen3:0.6b\" does not support thinking"}`, 400, ai.AIErrorModel, "não aceita o raciocínio"},
		{"memória", `{"error":"llama-server process has terminated: signal: killed"}`, 500, ai.AIErrorUpstream,
			"não conseguiu carregar o modelo qwen3:0.6b com uma janela de 16384 tokens (faltou memória)"},
		{"formato", `{"error":"invalid format: \"\\\"yaml\\\"\"; expected \"json\" or a valid JSON Schema object"}`, 500, ai.AIErrorUpstream, "erro 500: invalid format"},
		{"esquema", `{"error":"Field 'json_schema': JSON schema conversion failed"}`, 400, ai.AIErrorUpstream, "erro 400: Field"},
		{"fila cheia", `{"error":"server busy, please try again.  maximum pending requests exceeded"}`, 503, ai.AIErrorOverloaded, "ocupado"},
		{"nuvem inalcançável", `{"error":"bad gateway"}`, 502, ai.AIErrorOverloaded, "ocupado"},
		{"taxa", `{"error":"too many requests"}`, 429, ai.AIErrorRate, "taxa"},
		{"credencial", `{"error":"Unauthorized"}`, 401, ai.AIErrorAuth, "pediu credencial"},
		{"origem", ``, 403, ai.AIErrorPermission, "recusou o pedido"},
		{"forma do /v1", `{"error":{"message":"falha estranha","type":"api_error","param":null,"code":null}}`, 500, ai.AIErrorUpstream, "erro 500: falha estranha"},
		{"corpo que não é JSON", `<html>oops</html>`, 500, ai.AIErrorUpstream, "erro 500"},
		{"eco do contexto", `{"error":"bad input near <collection_context> CONTEXTO-DA-COLECAO"}`, 400, ai.AIErrorUpstream, "erro 400"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearEnv(t)
			f := newFakeServer(t)
			f.route("POST /api/chat", fixedJSON(tc.status, tc.body))
			log := &logBuffer{}
			c := newTestClient(log)
			_, err := c.Generate(context.Background(), configFor(f, "qwen3:0.6b"), sampleGenerateRequest("qwen3:0.6b"), nil)
			if llm.KindOf(err) != tc.kind || !strings.Contains(err.Error(), tc.substr) {
				t.Errorf("err = %v (%s)", err, llm.KindOf(err))
			}
			if strings.Contains(err.Error(), "CONTEXTO-DA-COLECAO") || strings.Contains(log.String(), "CONTEXTO-DA-COLECAO") {
				t.Error("o contexto ecoado saiu no erro ou no log")
			}
			for _, l := range []i18n.Locale{i18n.En, i18n.Es} {
				if got := i18n.Localize(err, l); strings.Contains(got, "Ollama não") || strings.Contains(got, " pedido") {
					t.Errorf("%s sem tradução: %q", l, got)
				}
			}
		})
	}
}

// Um redirecionamento não é seguido: o corpo (o contexto) não vai ao
// Location.
func TestRedirectNotFollowed(t *testing.T) {
	clearEnv(t)
	target := newFakeServer(t)
	f := newFakeServer(t)
	f.route("POST /api/chat", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/api/chat", http.StatusTemporaryRedirect)
	})
	c := newTestClient(&logBuffer{})
	_, err := c.Generate(context.Background(), configFor(f, "qwen3:0.6b"), sampleGenerateRequest("qwen3:0.6b"), nil)
	if llm.KindOf(err) != ai.AIErrorUpstream || !errors.Is(err, aihttp.ErrRedirect) {
		t.Errorf("err = %v", err)
	}
	if n := len(target.seen("")); n != 0 {
		t.Errorf("o destino do redirecionamento recebeu %d pedidos", n)
	}
}

func TestMidStreamError(t *testing.T) {
	cases := []struct {
		name, line, kind, substr string
	}{
		{"processo do modelo morreu", `{"error":"an error was encountered while running the model: unexpected EOF"}`, ai.AIErrorUpstream,
			"o Ollama interrompeu a resposta: an error was encountered while running the model: unexpected EOF"},
		{"memória", `{"error":"llama-server process has terminated: signal: killed"}`, ai.AIErrorUpstream, "faltou memória"},
		{"janela", `{"error":"request (50000 tokens) exceeds the available context size (32768 tokens), try increasing it"}`, ai.AIErrorContext, "50000 tokens"},
		{"forma do /v1", `{"error":{"message":"falhou no meio","type":"api_error"}}`, ai.AIErrorUpstream, "falhou no meio"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearEnv(t)
			f := newFakeServer(t)
			lines := thinkingResponse("qwen3:0.6b")
			f.route("POST /api/chat", ndjsonHandler(append(lines[:len(lines)-2:len(lines)-2], tc.line), 0))
			c := newTestClient(&logBuffer{})
			_, err := c.Generate(context.Background(), configFor(f, "qwen3:0.6b"), sampleGenerateRequest("qwen3:0.6b"), nil)
			if llm.KindOf(err) != tc.kind || !strings.Contains(err.Error(), tc.substr) {
				t.Errorf("err = %v (%s)", err, llm.KindOf(err))
			}
		})
	}
}

func TestBadStreamEnding(t *testing.T) {
	truncatedInThinking := []string{chunkLine("qwen3:0.6b", "", "pensando "), chunkLine("qwen3:0.6b", "", "mais"), finalLine("qwen3:0.6b", "length")}
	emptyText := []string{chunkLine("qwen3:0.6b", "", "pensando"), chunkLine("qwen3:0.6b", "  \n", ""), finalLine("qwen3:0.6b", "stop")}
	cases := []struct {
		name   string
		lines  []string
		kind   string
		substr string
	}{
		{"cortada pelo teto", []string{chunkLine("qwen3:0.6b", `{"mocks":[{"target":"T1","code":"fun`, ""), finalLine("qwen3:0.6b", "length")},
			ai.AIErrorTruncated, "passou do limite de 8192 tokens (numa janela de 16384) e veio cortada"},
		{"cortada no raciocínio", truncatedInThinking, ai.AIErrorTruncated, "veio cortada"},
		{"sem a linha final", []string{chunkLine("qwen3:0.6b", sampleOutputJSON, "")}, ai.AIErrorUpstream, "terminou antes do fim"},
		{"motivo load", []string{`{"model":"qwen3:0.6b","message":{"role":"assistant","content":""},"done":true,"done_reason":"load"}`},
			ai.AIErrorUpstream, `com o motivo "load"`},
		{"motivo hostil", []string{chunkLine("qwen3:0.6b", sampleOutputJSON, ""), `{"done":true,"done_reason":"x\u001b[2Jy‮"}`},
			ai.AIErrorUpstream, `com o motivo "x[2Jy"`},
		{"sem motivo", []string{chunkLine("qwen3:0.6b", sampleOutputJSON, ""), `{"done":true}`}, ai.AIErrorUpstream, `com o motivo ""`},
		{"texto vazio", emptyText, ai.AIErrorUpstream, "não devolveu texto"},
		{"JSON quebrado", []string{chunkLine("qwen3:0.6b", "{", ""), `{"model":"qwen3:0.6b","message":`}, ai.AIErrorUpstream, "formato inesperado"},
		{"linha que não é objeto", []string{`[1,2,3]`}, ai.AIErrorUpstream, "formato inesperado"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearEnv(t)
			f := newFakeServer(t)
			f.route("POST /api/chat", ndjsonHandler(tc.lines, 0))
			c := newTestClient(&logBuffer{})
			_, err := c.Generate(context.Background(), configFor(f, "qwen3:0.6b"), sampleGenerateRequest("qwen3:0.6b"), nil)
			if llm.KindOf(err) != tc.kind || !strings.Contains(err.Error(), tc.substr) {
				t.Errorf("err = %v (%s)", err, llm.KindOf(err))
			}
		})
	}
}

// Resposta hostil: uma linha gigante, um texto que não para, contagens
// absurdas. Nada derruba o processo, e as contagens são limitadas.
func TestHostileResponse(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	c := newTestClient(&logBuffer{})
	cfg, req := configFor(f, "qwen3:0.6b"), sampleGenerateRequest("qwen3:0.6b")

	f.route("POST /api/chat", ndjsonHandler([]string{chunkLine("qwen3:0.6b", strings.Repeat("a", 2<<20), "")}, 0))
	if _, err := c.Generate(context.Background(), cfg, req, nil); llm.KindOf(err) != ai.AIErrorUpstream || !errors.Is(err, aihttp.ErrTooLarge) {
		t.Errorf("linha gigante: %v", err)
	}

	piece := chunkLine("qwen3:0.6b", strings.Repeat("b", 900<<10), "")
	var many []string
	for range 10 {
		many = append(many, piece)
	}
	f.route("POST /api/chat", ndjsonHandler(many, 0))
	if _, err := c.Generate(context.Background(), cfg, req, nil); llm.KindOf(err) != ai.AIErrorUpstream || !errors.Is(err, aihttp.ErrTooLarge) {
		t.Errorf("texto sem fim: %v", err)
	}

	f.route("POST /api/chat", ndjsonHandler([]string{chunkLine("qwen3:0.6b", sampleOutputJSON, ""),
		`{"done":true,"done_reason":"stop","prompt_eval_count":-7,"eval_count":99999999999999999}`}, 0))
	res, err := c.Generate(context.Background(), cfg, req, nil)
	if err != nil || res.Usage.InputTokens != 0 || res.Usage.OutputTokens != 1_000_000_000 {
		t.Errorf("contagens hostis: %+v, %v", res.Usage, err)
	}
}

// A etapa de espera sai logo antes de o pedido sair e de novo a cada batida
// de silêncio, enquanto o Ollama carrega o modelo e lê o prompt (sem mandar
// nem o cabeçalho).
func TestWaitingWithHeartbeat(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	f.route("POST /api/chat", func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(250 * time.Millisecond)
		ndjsonHandler(plainResponse("qwen3:0.6b"), 0)(w, r)
	})
	c := newTestClient(&logBuffer{})
	c.heartbeat = 40 * time.Millisecond
	var p progressLog
	if _, err := c.Generate(context.Background(), configFor(f, "qwen3:0.6b"), sampleGenerateRequest("qwen3:0.6b"), p.record); err != nil {
		t.Fatalf("Generate = %v", err)
	}
	items := p.list()
	waits := 0
	for _, x := range items {
		if x.Stage == ai.MockGenerationWaiting {
			waits++
			if x.Chars != 0 {
				t.Errorf("espera com Chars %d", x.Chars)
			}
		}
	}
	if waits < 3 || len(items) < 2 || items[0].Stage != ai.MockGenerationSending || items[1].Stage != ai.MockGenerationWaiting {
		t.Errorf("progresso = %+v", items)
	}
	if got := p.stages(); got != "sending,waiting,writing" {
		t.Errorf("etapas = %s", got)
	}
	// Depois de Generate voltar, o batimento parou: nada mais chega.
	n := len(p.list())
	time.Sleep(150 * time.Millisecond)
	if len(p.list()) != n {
		t.Error("o batimento continuou depois do fim")
	}
}

// O fluxo que para no meio, o servidor que nem começa e o que goteja sem
// fim são cortados pelos prazos da vigia (encurtados aqui), com o tipo
// network e o que fazer.
func TestGenerationTimeouts(t *testing.T) {
	cases := []struct {
		name     string
		timeouts aihttp.Timeouts
		h        func(w http.ResponseWriter, r *http.Request)
		substr   string
	}{
		{"silêncio no meio", aihttp.Timeouts{FirstByte: 5 * time.Second, Idle: 150 * time.Millisecond, Total: 10 * time.Second},
			func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/x-ndjson")
				io.WriteString(w, chunkLine("qwen3:0.6b", "", "pensando")+"\n")
				w.(http.Flusher).Flush()
				<-r.Context().Done()
			}, "parou de responder no meio da geração"},
		{"nem começou", aihttp.Timeouts{FirstByte: 150 * time.Millisecond, Idle: 5 * time.Second, Total: 10 * time.Second},
			func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }, "não começou a responder em"},
		{"goteja sem fim", aihttp.Timeouts{FirstByte: 5 * time.Second, Idle: 5 * time.Second, Total: 300 * time.Millisecond},
			func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/x-ndjson")
				for r.Context().Err() == nil {
					io.WriteString(w, chunkLine("qwen3:0.6b", "", ".")+"\n")
					w.(http.Flusher).Flush()
					time.Sleep(20 * time.Millisecond)
				}
			}, "passou do prazo de"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearEnv(t)
			f := newFakeServer(t)
			f.route("POST /api/chat", tc.h)
			c := newTestClient(&logBuffer{})
			c.timeouts = tc.timeouts
			start := time.Now()
			_, err := c.Generate(context.Background(), configFor(f, "qwen3:0.6b"), sampleGenerateRequest("qwen3:0.6b"), nil)
			if llm.KindOf(err) != ai.AIErrorNetwork || !strings.Contains(err.Error(), tc.substr) {
				t.Errorf("err = %v (%s)", err, llm.KindOf(err))
			}
			if d := time.Since(start); d > 3*time.Second {
				t.Errorf("levou %v", d)
			}
		})
	}
}

// Cancelar o contexto solta tudo: a chamada volta logo, a conexão fecha (o
// servidor vê o pedido cancelado) e não fica goroutine do cliente.
func TestCancelReleasesEverything(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	serverSawEnd := make(chan struct{})
	f.route("POST /api/chat", func(w http.ResponseWriter, r *http.Request) {
		defer close(serverSawEnd)
		ndjsonHandler(append(thinkingResponse("qwen3:0.6b"), strings.Split(strings.Repeat(chunkLine("qwen3:0.6b", "x", "")+"\n", 1000), "\n")...), 30*time.Millisecond)(w, r)
	})
	c := newTestClient(&logBuffer{})
	c.heartbeat = 10 * time.Millisecond
	before := runtime.NumGoroutine()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	start := time.Now()
	_, err := c.Generate(ctx, configFor(f, "qwen3:0.6b"), sampleGenerateRequest("qwen3:0.6b"), func(p llm.Progress) {
		if p.Stage == ai.MockGenerationThinking {
			cancel()
		}
	})
	if !errors.Is(err, errCanceled) || llm.KindOf(err) != ai.AIErrorUpstream {
		t.Fatalf("err = %v", err)
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("o cancelamento levou %v", d)
	}
	select {
	case <-serverSawEnd:
	case <-time.After(2 * time.Second):
		t.Fatal("o servidor não viu a conexão fechar")
	}
	c.http.CloseIdleConnections()
	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if after := runtime.NumGoroutine(); after > before {
		t.Errorf("goroutines: %d antes, %d depois", before, after)
	}
}

// Cancelar antes de o servidor responder (o modelo ainda carregando)
// também volta logo.
func TestCancelDuringWaiting(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	f.route("POST /api/chat", func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	c := newTestClient(&logBuffer{})
	ctx, cancel := context.WithCancel(context.Background())
	_, err := c.Generate(ctx, configFor(f, "qwen3:0.6b"), sampleGenerateRequest("qwen3:0.6b"), func(p llm.Progress) {
		if p.Stage == ai.MockGenerationWaiting {
			go func() { time.Sleep(50 * time.Millisecond); cancel() }()
		}
	})
	if !errors.Is(err, errCanceled) {
		t.Errorf("err = %v", err)
	}
}

func TestOllamaOfflineDuringGeneration(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	addr := f.URL
	f.Close()
	c := newTestClient(&logBuffer{})
	var p progressLog
	_, err := c.Generate(context.Background(), ai.AIProviderSettings{Provider: ai.AIProviderOllama, Model: "qwen3:0.6b", BaseURL: addr},
		sampleGenerateRequest("qwen3:0.6b"), p.record)
	if llm.KindOf(err) != ai.AIErrorNetwork || err.Error() != "o Ollama não respondeu em "+addr+": abra o Ollama (ou rode ollama serve)" {
		t.Errorf("err = %v (%s)", err, llm.KindOf(err))
	}
	// Fora do ar já na conferência do modelo: nada saiu, e a rota responde
	// em JSON.
	if got := p.stages(); got != "" {
		t.Errorf("etapas = %s", got)
	}
}
