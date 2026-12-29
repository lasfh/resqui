package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/packages/ssestream"

	"github.com/lasfh/resqui/internal/adapter/outbound/llm/aihttp"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// recordingTransport é um RoundTripper que nem abre conexão: guarda cada
// pedido e responde pelo roteiro. Com ele o cliente fica na base de PRODUÇÃO
// (https://api.openai.com/v1/), sem TestBaseURL — o caminho que a pessoa
// usa —, e nada sai da máquina.
type recordingTransport struct {
	mu       sync.Mutex
	requests []*http.Request
	bodies   []string
	serve    func(r *http.Request) *http.Response
}

func (g *recordingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	var body []byte
	if r.Body != nil {
		body, _ = io.ReadAll(r.Body)
		r.Body.Close()
	}
	g.mu.Lock()
	g.requests = append(g.requests, r.Clone(context.Background()))
	g.bodies = append(g.bodies, string(body))
	g.mu.Unlock()
	res := g.serve(r)
	res.Request = r
	return res, nil
}

func fakeHTTPResponse(status int, contentType, body string) *http.Response {
	h := http.Header{}
	h.Set("Content-Type", contentType)
	h.Set("X-Request-Id", "req_gravado")
	return &http.Response{StatusCode: status, Status: http.StatusText(status), Header: h,
		Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body)), ProtoMajor: 1, ProtoMinor: 1}
}

// No caminho de produção (sem base de teste), TODAS as variáveis que o SDK
// lê em DefaultClientOptions estão no ambiente REAL do processo, apontando
// para um servidor contador — e nenhuma vale: nenhum pedido vai à base do
// ambiente, nenhum cabeçalho OpenAI-Organization/OpenAI-Project ou dos
// OPENAI_CUSTOM_HEADERS sai, e o Authorization é a chave do Getenv injetado
// (não OPENAI_API_KEY nem OPENAI_ADMIN_KEY do processo, que a lista de
// modelos usaria se as defaults de ambiente valessem: ela aceita as duas).
func TestEnvIgnoredOnProductionPath(t *testing.T) {
	clearEnv(t)
	var diverted atomic.Int32
	counter := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		diverted.Add(1)
		http.NotFound(w, r)
	}))
	t.Cleanup(counter.Close)
	t.Setenv("OPENAI_BASE_URL", counter.URL+"/v1/")
	t.Setenv("OPENAI_API_KEY", "sk-do-processo-inventada-0123456789")
	t.Setenv("OPENAI_ADMIN_KEY", "sk-admin-do-processo-inventada-0123")
	t.Setenv("OPENAI_ORG_ID", "org-do-processo")
	t.Setenv("OPENAI_PROJECT_ID", "proj-do-processo")
	t.Setenv("OPENAI_WEBHOOK_SECRET", "whsec-do-processo")
	t.Setenv("OPENAI_CUSTOM_HEADERS", "X-Vazou: sim\nOpenAI-Organization: org-pelo-cabecalho")

	g := &recordingTransport{serve: func(r *http.Request) *http.Response {
		if r.URL.Path == "/v1/models" {
			return fakeHTTPResponse(200, "application/json", `{"object":"list","data":[{"id":"gpt-6.2-sol","object":"model","created":1,"owned_by":"system"}]}`)
		}
		return fakeHTTPResponse(200, "text/event-stream", strings.Join(happyStream(true), ""))
	}}
	const envKey = "sk-do-getenv-inventada-0123456789"
	var log logBuffer
	c := New(Config{HTTPClient: &http.Client{Transport: g}, Log: slog.New(slog.NewTextHandler(&log, nil)),
		Getenv: mapEnv(map[string]string{"OPENAI_API_KEY": envKey})})
	ctx := context.Background()
	if err := c.Test(ctx, testSettings()); err != nil {
		t.Fatalf("Test: %v", err)
	}
	if l := c.Models(ctx, testSettings()); !l.Live {
		t.Fatalf("Models = %+v", l)
	}
	if _, err := c.Generate(ctx, testSettings(), testGenerateRequest(), nil); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if n := diverted.Load(); n != 0 {
		t.Errorf("%d pedidos foram à base de OPENAI_BASE_URL", n)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.requests) != 3 {
		t.Fatalf("%d pedidos", len(g.requests))
	}
	for _, p := range g.requests {
		if p.URL.Scheme != "https" || p.URL.Host != "api.openai.com" || !strings.HasPrefix(p.URL.Path, "/v1/") {
			t.Errorf("destino %s", p.URL.Redacted())
		}
		if p.Header.Get("Authorization") != "Bearer "+envKey {
			t.Errorf("%s: o Authorization não é a chave do Getenv", p.URL.Path)
		}
		for _, h := range []string{"OpenAI-Organization", "OpenAI-Project", "X-Vazou", "OpenAI-Beta"} {
			if v, ok := p.Header[http.CanonicalHeaderKey(h)]; ok {
				t.Errorf("%s: cabeçalho %s = %q", p.URL.Path, h, v)
			}
		}
		for k, v := range p.Header {
			if strings.Contains(strings.Join(v, " "), "do-processo") {
				t.Errorf("%s: o cabeçalho %s traz um valor do ambiente", p.URL.Path, k)
			}
		}
	}
}

// Confere o corpo enviado no fio nas três formas (com resumo, sem resumo, sem
// raciocínio), garantindo store/stream/strict explícitos e ordem do esquema.
func TestWireBodyInAllThreeModes(t *testing.T) {
	clearEnv(t)
	summaryErr := httpErrorHandler(400, `{"error":{"message":"Your organization must be verified to generate reasoning summaries.","type":"invalid_request_error","param":"reasoning.summary","code":"unsupported_value"}}`)
	effortErr := httpErrorHandler(400, `{"error":{"message":"Unsupported parameter: 'reasoning.effort' is not supported with this model.","type":"invalid_request_error","param":"reasoning.effort","code":"unsupported_parameter"}}`)
	f := newFakeServer(t)
	f.responses = []http.HandlerFunc{summaryErr, effortErr, sseHandler(happyStream(false)...)}
	var log logBuffer
	req := testGenerateRequest()
	req.Turns = []llm.Turn{{Prompt: "primeiro", Output: `{"mocks":[],"state":"","notes":""}`}}
	if _, err := f.client(&log).Generate(context.Background(), testSettings(), req, nil); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	seen := f.seen("/v1/responses")
	if len(seen) != 3 {
		t.Fatalf("%d pedidos", len(seen))
	}
	expectedKeys := [][]string{
		{"input", "max_output_tokens", "model", "reasoning", "store", "stream", "text"},
		{"input", "max_output_tokens", "model", "reasoning", "store", "stream", "text"},
		{"input", "max_output_tokens", "model", "store", "stream", "text"},
	}
	reasonings := []string{`{"effort":"medium","summary":"auto"}`, `{"effort":"medium"}`, ``}
	var compactedSchema bytes.Buffer
	if err := json.Compact(&compactedSchema, req.Schema); err != nil {
		t.Fatal(err)
	}
	for i, p := range seen {
		var top map[string]json.RawMessage
		if err := json.Unmarshal([]byte(p.raw), &top); err != nil {
			t.Fatalf("corpo %d: %v", i, err)
		}
		keys := make([]string, 0, len(top))
		for k := range top {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		if !slices.Equal(keys, expectedKeys[i]) {
			t.Errorf("tentativa %d: chaves %q, quer %q", i+1, keys, expectedKeys[i])
		}
		if string(top["store"]) != "false" || string(top["stream"]) != "true" || string(top["max_output_tokens"]) != "64000" ||
			string(top["model"]) != `"gpt-6.2-sol"` || string(top["reasoning"]) != reasonings[i] {
			t.Errorf("tentativa %d: store %s, stream %s, max %s, model %s, reasoning %s", i+1, top["store"], top["stream"],
				top["max_output_tokens"], top["model"], top["reasoning"])
		}
		var text struct {
			Format map[string]json.RawMessage `json:"format"`
		}
		if err := json.Unmarshal(top["text"], &text); err != nil || len(text.Format) != 4 ||
			string(text.Format["type"]) != `"json_schema"` || string(text.Format["strict"]) != "true" ||
			string(text.Format["name"]) != `"resqui_mocks"` {
			t.Errorf("tentativa %d: text = %s", i+1, top["text"])
		}
		// O esquema chega inteiro: o mesmo objeto, com as propriedades na
		// ordem de mockgen (o primeiro nível sai em ordem alfabética, o que
		// não muda a saída).
		var a, b any
		_ = json.Unmarshal(text.Format["schema"], &a)
		_ = json.Unmarshal(req.Schema, &b)
		if ja, _ := json.Marshal(a); string(ja) != func() string { jb, _ := json.Marshal(b); return string(jb) }() {
			t.Errorf("tentativa %d: o esquema mudou: %s", i+1, text.Format["schema"])
		}
		props := string(text.Format["schema"])
		if !(strings.Index(props, `"mocks"`) < strings.Index(props, `"state"`) && strings.Index(props, `"state"`) < strings.Index(props, `"notes":{`) &&
			strings.Index(props, `"target"`) < strings.Index(props, `"name":{`) && strings.Index(props, `"name":{`) < strings.Index(props, `"code":{`)) {
			t.Errorf("tentativa %d: ordem das propriedades perdida: %s", i+1, props)
		}
		var input []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		}
		if err := json.Unmarshal(top["input"], &input); err != nil {
			t.Fatalf("input: %v", err)
		}
		var roles []string
		for _, m := range input {
			roles = append(roles, m.Role)
		}
		if !slices.Equal(roles, []string{"developer", "user", "assistant", "user"}) {
			t.Errorf("tentativa %d: papéis %q", i+1, roles)
		}
		if string(input[0].Content) != `[{"text":"prompt de sistema inventado","type":"input_text"}]` ||
			string(input[2].Content) != `"{\"mocks\":[],\"state\":\"\",\"notes\":\"\"}"` ||
			string(input[3].Content) != `[{"text":"gere um mock para T1","type":"input_text"}]` {
			t.Errorf("tentativa %d: input = %s", i+1, top["input"])
		}
	}
}

// Pior caso de POSTs: 3 tentativas (resumo/raciocínio) × 3 (repetições do SDK) = 9.
func TestWorstCaseCallCount(t *testing.T) {
	clearEnv(t)
	fail := httpErrorHandler(500, `{"error":{"message":"oops","type":"server_error","param":null,"code":null}}`)
	summaryErr := httpErrorHandler(400, `{"error":{"message":"verify","type":"invalid_request_error","param":"reasoning.summary","code":"unsupported_value"}}`)
	effortErr := httpErrorHandler(400, `{"error":{"message":"no","type":"invalid_request_error","param":"reasoning.effort","code":"unsupported_parameter"}}`)
	f := newFakeServer(t)
	f.responses = []http.HandlerFunc{fail, fail, summaryErr, fail, fail, effortErr, fail, fail, fail, sseHandler(happyStream(false)...)}
	var log logBuffer
	_, err := f.client(&log).Generate(context.Background(), testSettings(), testGenerateRequest(), nil)
	if llm.KindOf(err) != ai.AIErrorUpstream {
		t.Errorf("err = %v (%s)", err, llm.KindOf(err))
	}
	if n := len(f.seen("/v1/responses")); n != 9 {
		t.Errorf("%d POSTs no pior caso, quer 9", n)
	}
}

// Um fluxo que já começou (HTTP 200) nunca é repetido, nem quando a resposta
// pede (x-should-retry: true faz o SDK repetir QUALQUER status, inclusive um
// 200 cujo corpo ele fecha sem ler): repetir mandaria de novo um pedido que a
// OpenAI já está gerando, e cobrando.
func TestStartedStreamNeverRetries(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	f.responses = []http.HandlerFunc{func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Should-Retry", "true")
		sseHandler(happyStream(true)...)(w, r)
	}}
	var log logBuffer
	res, err := f.client(&log).Generate(context.Background(), testSettings(), testGenerateRequest(), nil)
	if err != nil || res.Text != validOutputJSON {
		t.Errorf("Generate: %v, %q", err, res.Text)
	}
	if n := len(f.seen("/v1/responses")); n != 1 {
		t.Errorf("%d POSTs para um fluxo que começou", n)
	}
}

// Erros 429 de cobrança não devem ser repetidos pelo SDK; os de taxa continuam repetindo.
func TestBillingErrorsDoNotRetry(t *testing.T) {
	clearEnv(t)
	cases := []struct {
		name     string
		body     string
		kind     string
		requests int
	}{
		{"crédito", `{"error":{"message":"credit","type":"insufficient_quota","param":null,"code":"credit_balance_exhausted"}}`, ai.AIErrorBilling, 1},
		{"só o type", `{"error":{"message":"You exceeded your current quota","type":"insufficient_quota","param":null,"code":null}}`, ai.AIErrorBilling, 1},
		{"gasto da chave", `{"error":{"message":"x","type":"insufficient_quota","param":null,"code":"api_key_spend_limit_exceeded"}}`, ai.AIErrorBilling, 1},
		{"taxa", `{"error":{"message":"Rate limit reached","type":"rate_limit_error","param":null,"code":"rate_limit_exceeded"}}`, ai.AIErrorRate, 3},
		{"slow_down", `{"error":{"message":"slow","type":"rate_limit_error","param":null,"code":"slow_down"}}`, ai.AIErrorRate, 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeServer(t)
			f.responses = []http.HandlerFunc{httpErrorHandler(429, tc.body)}
			var log logBuffer
			_, err := f.client(&log).Generate(context.Background(), testSettings(), testGenerateRequest(), nil)
			if llm.KindOf(err) != tc.kind {
				t.Errorf("err = %v (%s), quer %s", err, llm.KindOf(err), tc.kind)
			}
			if n := len(f.seen("/v1/responses")); n != tc.requests {
				t.Errorf("%d pedidos, quer %d", n, tc.requests)
			}
		})
	}
}

// O erro do SDK nunca sai do pacote, em nenhum caminho: nem *openai.Error
// (que guarda a requisição, com o Authorization) nem *ssestream.StreamError
// aparecem para errors.As de fora; nenhuma mensagem nem o log em nível de
// depuração trazem a chave, o Authorization ou o corpo mandado.
func TestSDKErrorDoesNotLeak(t *testing.T) {
	clearEnv(t)
	cases := map[string]http.HandlerFunc{
		"401":                     httpErrorHandler(401, `{"error":{"message":"Incorrect API key provided: sk-proj-********cdef.","type":"invalid_request_error","param":null,"code":"invalid_api_key"}}`),
		"400 com chave":           httpErrorHandler(400, `{"error":{"message":"bad Bearer `+testAPIKey+` here","type":"invalid_request_error","param":null,"code":null}}`),
		"500":                     httpErrorHandler(500, `{"error":{"message":"x","type":"server_error","param":null,"code":null}}`),
		"fluxo com error no topo": sseHandler(happyStream(true)[0], "data: {\"error\":{\"message\":\"Authorization: Bearer "+testAPIKey+"\",\"code\":\"server_error\"}}\n\n"),
		"evento error":            sseHandler(happyStream(true)[0], sseEvent("error", `"sequence_number":1,"code":"server_error","message":"echo `+testAPIKey+`","param":null`)),
	}
	for name, h := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFakeServer(t)
			f.responses = []http.HandlerFunc{h}
			f.models = h
			var log logBuffer
			c := New(Config{
				ReadKey:     func(context.Context) (string, error) { return testAPIKey, nil },
				TestBaseURL: f.URL + "/v1/", Getenv: mapEnv(nil), HTTPClient: f.Client(),
				Log: slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug})),
			})
			_, errG := c.Generate(context.Background(), testSettings(), testGenerateRequest(), nil)
			errT := c.Test(context.Background(), testSettings())
			list := c.Models(context.Background(), testSettings())
			for _, err := range []error{errG, errT} {
				if err == nil {
					continue
				}
				var le *llm.Error
				if !errors.As(err, &le) {
					t.Errorf("erro sem *llm.Error: %T", err)
				}
				var sdkErr *sdk.Error
				var sseErr *ssestream.StreamError
				if errors.As(err, &sdkErr) || errors.As(err, &sseErr) {
					t.Errorf("o erro do SDK saiu do pacote: %v", err)
				}
				for e := error(le); e != nil; e = errors.Unwrap(e) {
					if typeName := fmt.Sprintf("%T", e); strings.Contains(typeName, "apierror") || strings.Contains(typeName, "ssestream") || strings.Contains(typeName, "url.Error") {
						t.Errorf("tipo de fora na cadeia: %s", typeName)
					}
				}
				for _, l := range []i18n.Locale{i18n.PtBR, i18n.En, i18n.Es} {
					msg := i18n.Localize(err, l)
					assertNoLeak(t, "mensagem", msg)
					if strings.Contains(msg, "collection_context") || strings.Contains(msg, "coleção inventada") || strings.Contains(msg, "prompt de sistema") {
						t.Errorf("a mensagem traz o pedido: %q", msg)
					}
				}
			}
			assertNoLeak(t, "detalhe da lista", list.Detail)
			assertNoLeak(t, "log de depuração", log.String())
			if strings.Contains(log.String(), "Bearer") || strings.Contains(log.String(), "coleção inventada") {
				t.Errorf("o log traz o pedido: %s", log.String())
			}
		})
	}
}

// Evento que o pacote não conhece, mesmo com campos de nome igual aos dos
// eventos conhecidos e forma diferente (a OpenAI acrescenta eventos sem
// aviso), é ignorado sem quebrar a geração; um fluxo cujo último evento não
// fecha com linha em branco termina sem evento final, e isso é erro de rede,
// nunca sucesso com o JSON pela metade.
func TestUnexpectedEvents(t *testing.T) {
	clearEnv(t)
	happy := happyStream(true)
	unexpected := []string{
		"event: response.coisa_nova\ndata: {\"type\":\"response.coisa_nova\",\"delta\":{\"a\":1},\"item\":\"texto\",\"part\":5,\"response\":\"x\",\"code\":7}\n\n",
		": comentário de SSE\n\n",
		"event: response.output_text.delta\ndata: {\"delta\":\"sem type\"}\n\n",
		"data: {\"type\":\"keepalive\"}\n\n",
	}
	t.Run("ignorados", func(t *testing.T) {
		ev := append(slices.Clone(happy[:9]), unexpected...)
		ev = append(ev, happy[9:]...)
		f := newFakeServer(t)
		f.responses = []http.HandlerFunc{sseHandler(ev...)}
		var log logBuffer
		res, err := f.client(&log).Generate(context.Background(), testSettings(), testGenerateRequest(), nil)
		if err != nil || res.Text != validOutputJSON {
			t.Fatalf("Generate: %v, %q", err, res.Text)
		}
	})
	t.Run("completed sem a linha em branco final", func(t *testing.T) {
		ev := slices.Clone(happy)
		ev[len(ev)-1] = strings.TrimSuffix(ev[len(ev)-1], "\n\n")
		f := newFakeServer(t)
		f.responses = []http.HandlerFunc{sseHandler(ev...)}
		var log logBuffer
		_, err := f.client(&log).Generate(context.Background(), testSettings(), testGenerateRequest(), nil)
		if llm.KindOf(err) != ai.AIErrorNetwork {
			t.Errorf("err = %v (%s)", err, llm.KindOf(err))
		}
	})
	t.Run("DONE no lugar do evento final", func(t *testing.T) {
		ev := append(slices.Clone(happy[:len(happy)-1]), "data: [DONE]\n\n")
		f := newFakeServer(t)
		f.responses = []http.HandlerFunc{sseHandler(ev...)}
		var log logBuffer
		_, err := f.client(&log).Generate(context.Background(), testSettings(), testGenerateRequest(), nil)
		if llm.KindOf(err) != ai.AIErrorNetwork {
			t.Errorf("err = %v (%s)", err, llm.KindOf(err))
		}
	})
	t.Run("o texto final é o do evento final", func(t *testing.T) {
		// Os deltas são provisórios ("keep streamed text provisional until
		// you receive response.completed"): se divergirem, vale o final.
		ev := slices.Clone(happy)
		ev[11] = sseEvent("response.output_text.delta", `"sequence_number":11,"item_id":"msg_1","output_index":1,"content_index":0,"delta":"LIXO","logprobs":[]`)
		f := newFakeServer(t)
		f.responses = []http.HandlerFunc{sseHandler(ev...)}
		var log logBuffer
		res, err := f.client(&log).Generate(context.Background(), testSettings(), testGenerateRequest(), nil)
		if err != nil || res.Text != validOutputJSON {
			t.Fatalf("Generate: %v, %q", err, res.Text)
		}
	})
}

// endlessHandler é um corpo de resposta que nunca acaba: repete o pedaço até
// o cliente fechar, e conta quanto mandou.
func endlessHandler(prefix, chunk string, sent *atomic.Int64) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, prefix)
		b := []byte(strings.Repeat(chunk, max(1, (64<<10)/len(chunk))))
		for r.Context().Err() == nil {
			n, err := w.Write(b)
			sent.Add(int64(n))
			if err != nil || sent.Load() > 200<<20 {
				return
			}
		}
	}
}

// Servidor hostil, com os tetos de produção (32 MiB no fio, 8 MiB de texto):
// uma linha sem fim, linhas data: sem a linha em branco que fecha o evento
// (o SDK as junta sem limite) e deltas sem fim. Todos param no teto, sem
// ler os 200 MiB que o servidor tentaria mandar, e viram upstream.
func TestHostileServerWithProductionLimits(t *testing.T) {
	clearEnv(t)
	prefix := happyStream(true)[0]
	cases := []struct {
		name, chunk string
	}{
		{"linha sem fim", "a"},
		{"data sem linha em branco", "data: {\"x\":1}\n"},
		{"deltas sem fim", sseEvent("response.output_text.delta", `"sequence_number":1,"item_id":"m","output_index":0,"content_index":0,"delta":"`+strings.Repeat("b", 1000)+`","logprobs":[]`)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var sent atomic.Int64
			f := newFakeServer(t)
			f.responses = []http.HandlerFunc{endlessHandler(prefix, tc.chunk, &sent)}
			var log logBuffer
			_, err := f.client(&log).Generate(context.Background(), testSettings(), testGenerateRequest(), nil)
			if llm.KindOf(err) != ai.AIErrorUpstream || !strings.Contains(i18n.Localize(err, i18n.PtBR), "tamanho") {
				t.Errorf("err = %v (%s)", err, llm.KindOf(err))
			}
			if n := sent.Load(); n > 100<<20 {
				t.Errorf("o cliente leu %d MiB", n>>20)
			}
			if n := len(f.seen("/v1/responses")); n != 1 {
				t.Errorf("%d pedidos", n)
			}
		})
	}
}

// O filtro deve aceitar modelos de conversa/raciocínio e fine-tunes,
// excluindo embeddings, áudio, imagem, moderação, tempo real, cyber e "pro".
func TestFilterAgainstCurrentCatalog(t *testing.T) {
	included := []string{
		"gpt-6.3-astra", "gpt-6.2-sol", "gpt-6.2-astra", "gpt-6.1-terra", "gpt-6.1-sol", "gpt-6-luna", "gpt-6-sol",
		"gpt-6-astra", "gpt-5.6-sol", "gpt-5.6-terra", "gpt-5.6-luna", "gpt-5.5", "gpt-5.4", "gpt-5.4-mini",
		"gpt-5.4-nano", "gpt-5.2", "chat-latest", "gpt-5.3-chat-latest", "gpt-5.3-codex", "gpt-oss-120b",
		"gpt-oss-20b", "gpt-4.1", "gpt-4.1-mini", "gpt-4o-mini", "o4-mini", "o3",
		"gpt-6.2-sol-2026-11-04", "ft:gpt-4.1-2025-04-14:acme:meu-pro-bot:abc123",
	}
	excluded := []string{
		"text-embedding-3-large", "text-embedding-3-small", "text-embedding-ada-002", "omni-moderation-latest",
		"text-moderation-latest", "gpt-image-2.6-sunburst", "gpt-image-1-mini", "chatgpt-image-latest", "dall-e-3",
		"gpt-audio-1.5", "gpt-audio-mini", "gpt-4o-audio-preview", "gpt-realtime-2.1", "gpt-realtime-2.1-mini",
		"gpt-realtime-translate", "gpt-realtime-whisper", "gpt-4o-mini-realtime-preview", "gpt-live-1.1",
		"gpt-live-transcribe", "gpt-transcribe", "gpt-4o-transcribe-diarize", "gpt-4o-mini-tts", "tts-1-hd",
		"whisper-1", "gpt-5.6-cyber", "gpt-6-cyber", "gpt-rosalind-research", "gpt-4o-search-preview",
		"gpt-3.5-turbo-instruct", "babbage-002", "davinci-002", "codex-mini-latest", "computer-use-preview",
		"chatgpt-4o-latest", "gpt-5.5-pro", "gpt-5.4-pro", "gpt-5.2-pro", "o3-pro", "o1-pro", "gpt-5.5-pro-2026-04-23",
	}
	for _, id := range included {
		if !isChatModel(id) {
			t.Errorf("%q ficou fora", id)
		}
	}
	for _, id := range excluded {
		if isChatModel(id) {
			t.Errorf("%q entrou", id)
		}
	}
	// A janela de chat-latest é a da página dele (400 mil), não "desconhecida".
	c := New(Config{Getenv: mapEnv(nil)})
	if w := c.Window(context.Background(), ai.AIProviderSettings{Provider: ai.AIProviderOpenAI, Model: "chat-latest"}); w.ContextTokens != 400_000 || w.MaxOutputTokens != 128_000 {
		t.Errorf("janela de chat-latest = %+v", w)
	}
}

// Fallbacks sem resumo/raciocínio só ocorrem em erro HTTP antes do fluxo começar.
func TestReasoningRetryNeverMidStream(t *testing.T) {
	clearEnv(t)
	for _, param := range []string{"reasoning.summary", "reasoning.effort"} {
		t.Run(param, func(t *testing.T) {
			f := newFakeServer(t)
			f.responses = []http.HandlerFunc{
				sseHandler(append(slices.Clone(happyStream(true)[:5]), sseEvent("error", `"sequence_number":6,"code":"invalid_request_error","message":"summary requires verification","param":"`+param+`"`))...),
				sseHandler(happyStream(false)...),
			}
			var log logBuffer
			_, err := f.client(&log).Generate(context.Background(), testSettings(), testGenerateRequest(), nil)
			if err == nil {
				t.Error("o erro do meio do fluxo virou sucesso por uma repetição")
			}
			if n := len(f.seen("/v1/responses")); n != 1 {
				t.Errorf("%d POSTs", n)
			}
		})
	}
}

// A OpenAI é nuvem: o proxy do ambiente (HTTPS_PROXY) vale, como na
// Anthropic — o túnel CONNECT vê o host, não a chave nem o corpo. Quem
// recusa proxy são os clientes locais.
func TestEnvProxyRespectedByOpenAI(t *testing.T) {
	c := New(Config{Getenv: mapEnv(nil)})
	tr, ok := c.http.Transport.(*http.Transport)
	if !ok || tr.Proxy == nil || reflect.ValueOf(tr.Proxy).Pointer() != reflect.ValueOf(http.ProxyFromEnvironment).Pointer() {
		t.Errorf("o transporte da OpenAI não usa o proxy do ambiente: %#v", c.http.Transport)
	}
	if c.http.CheckRedirect == nil || c.http.Jar != nil || c.http.Timeout != 0 {
		t.Errorf("cliente sem as travas do aihttp: %+v", c.http)
	}
}

// O x-request-id vai na mensagem só limpo: sem controle, sem direção, sem
// espaço, cortado.
func TestCleanRequestIDInMessage(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	f.responses = []http.HandlerFunc{func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Request-Id", "req_ok\u202e<b>"+strings.Repeat("z", 500))
		w.Header().Set("Retry-After-Ms", "1")
		w.WriteHeader(500)
		io.WriteString(w, `{"error":{"message":"x","type":"server_error","param":null,"code":null}}`)
	}}
	var log logBuffer
	c := f.client(&log)
	_, err := c.Generate(context.Background(), testSettings(), testGenerateRequest(), nil)
	msg := i18n.Localize(err, i18n.PtBR)
	if !strings.Contains(msg, "request-id req_okb") || strings.ContainsAny(msg, "\u202e<>") || len(msg) > 400 {
		t.Errorf("mensagem = %q", msg)
	}
	if strings.ContainsAny(log.String(), "\u202e<") {
		t.Errorf("log = %q", log.String())
	}
}

// O prazo de cabeçalho do transporte (2 min em produção) vence: o SDK repete
// duas vezes (falha de conexão), e a mensagem diz que a OpenAI não começou a
// responder — não "confira a conexão com a internet", que não é o caso.
func TestHeaderTimeout(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	f.responses = []http.HandlerFunc{func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}}
	var log logBuffer
	c := f.client(&log)
	c.http = aihttp.NewRemoteClient(aihttp.Options{Transport: f.Client().Transport, HeaderTimeout: 100 * time.Millisecond})
	c.timeouts = aihttp.Timeouts{FirstByte: 4 * time.Second, Idle: 4 * time.Second, Total: 8 * time.Second}
	_, err := c.Generate(context.Background(), testSettings(), testGenerateRequest(), nil)
	if llm.KindOf(err) != ai.AIErrorNetwork || !strings.Contains(i18n.Localize(err, i18n.PtBR), "não começou a responder") {
		t.Errorf("err = %v (%s)", err, llm.KindOf(err))
	}
	if n := len(f.seen("/v1/responses")); n != 3 {
		t.Errorf("%d POSTs, quer 3 (o pedido e as duas repetições do SDK)", n)
	}
}
