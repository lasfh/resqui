package ai

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	svcai "github.com/lasfh/resqui/internal/application/ai"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

const (
	previewJSON = `{"context":"o contexto","bytes":10,"targets":[{"id":"T1","method":"GET","path":"/produtos","requestId":"r1","mockId":""},` +
		`{"id":"T2","method":"POST","path":"/p","requestId":"","mockId":"m1"}],"warnings":["sem exemplo"],"provider":"anthropic",` +
		`"model":"claude-opus-5-5","endpoint":"api.anthropic.com","destination":"internet","estimatedTokens":1200,"contextWindow":200000,"fit":"ok"}`
	emptyPreviewJSON = `{"context":"","bytes":0,"targets":null,"warnings":null,"provider":"","model":"","endpoint":"","destination":"",` +
		`"estimatedTokens":0,"contextWindow":0,"fit":""}`
	resultJSON = `{"mocks":[{"target":"T1","method":"GET","path":"/produtos","name":"Eco","code":"function handle() {}","replaces":"m9",` +
		`"error":{"message":"SyntaxError","line":1,"column":2}},{"target":"","method":"","path":"","name":"","code":"","replaces":"","error":null}],` +
		`"state":"{}","notes":"n","warnings":["a"],"output":"a saída","model":"m","usage":{"inputTokens":1,"outputTokens":2,"cacheReadTokens":3,` +
		`"cacheCreationTokens":4},"durationMs":5,"service":{"serviceId":"s1","preset":"node","name":"api","files":[{"path":"server.js","content":"x"}],` +
		`"remove":["velho.js"]}}`
	emptyResultJSON = `{"mocks":null,"state":"","notes":"","warnings":null,"output":"","model":"","usage":{"inputTokens":0,"outputTokens":0,` +
		`"cacheReadTokens":0,"cacheCreationTokens":0},"durationMs":0}`
	genRequestJSON  = `{"prompt":"CRUD","requestIds":["r1"]}`
	previewCallText = `PreviewMockGeneration c1 prompt="CRUD" targets=[r1] fromMCP=false`
	genCallText     = `GenerateMocks c1 prompt="CRUD" targets=[r1] fromMCP=false`
)

func sseEvent(name, data string) string {
	return "event: " + name + "\ndata: " + data + "\n\n"
}

type fakeGeneration struct {
	*recorder
	empty    bool
	progress []llm.Progress
	before   func(i int)
	after    error
	canceled bool
}

func samplePreview() ai.MockGenerationPreview {
	return ai.MockGenerationPreview{
		Context: "o contexto", Bytes: 10,
		Targets: []ai.MockGenerationTarget{
			{ID: "T1", Method: "GET", Path: "/produtos", RequestID: "r1"},
			{ID: "T2", Method: "POST", Path: "/p", MockID: "m1"},
		},
		Warnings: []string{"sem exemplo"}, Provider: "anthropic", Model: "claude-opus-5-5",
		Endpoint: "api.anthropic.com", Destination: "internet", EstimatedTokens: 1200, ContextWindow: 200000, Fit: "ok",
	}
}

func sampleResult() ai.MockGenerationResult {
	return ai.MockGenerationResult{
		Mocks: []ai.GeneratedMock{
			{Target: "T1", Method: "GET", Path: "/produtos", Name: "Eco", Code: "function handle() {}", Replaces: "m9",
				Error: &ai.MockSyntaxError{Message: "SyntaxError", Line: 1, Column: 2}},
			{},
		},
		State: "{}", Notes: "n", Warnings: []string{"a"}, Output: "a saída", Model: "m",
		Usage:      ai.MockGenerationUsage{InputTokens: 1, OutputTokens: 2, CacheReadTokens: 3, CacheCreationTokens: 4},
		DurationMS: 5,
		Service: &ai.GeneratedService{ServiceID: "s1", Preset: "node", Name: "api",
			Files: []ai.GeneratedServiceFile{{Path: "server.js", Content: "x"}}, Remove: []string{"velho.js"}},
	}
}

func (g *fakeGeneration) CheckClient(ctx context.Context, fromMCP bool) error {
	return g.record(ctx, "CheckClient fromMCP=%t", fromMCP)
}

func (g *fakeGeneration) PreviewMockGeneration(ctx context.Context, collectionID string, req ai.MockGenerationRequest, fromMCP bool) (ai.MockGenerationPreview, error) {
	if err := g.record(ctx, "PreviewMockGeneration %s prompt=%q targets=%v fromMCP=%t", collectionID, req.Prompt, req.RequestIDs, fromMCP); err != nil || g.empty {
		return ai.MockGenerationPreview{}, err
	}
	return samplePreview(), nil
}

func (g *fakeGeneration) GenerateMocks(ctx context.Context, collectionID string, req ai.MockGenerationRequest, fromMCP bool, onProgress func(llm.Progress)) (ai.MockGenerationResult, error) {
	if err := g.record(ctx, "GenerateMocks %s prompt=%q targets=%v fromMCP=%t", collectionID, req.Prompt, req.RequestIDs, fromMCP); err != nil {
		return ai.MockGenerationResult{}, err
	}
	for i, p := range g.progress {
		if g.before != nil {
			g.before(i)
		}
		onProgress(p)
	}
	g.canceled = ctx.Err() != nil
	if g.after != nil || g.empty {
		return ai.MockGenerationResult{}, g.after
	}
	return sampleResult(), nil
}

func (g *fakeGeneration) GenerateBody(ctx context.Context, requestID string, req ai.BodyGenerationRequest, fromMCP bool) (ai.BodyGenerationResult, error) {
	if err := g.record(ctx, "GenerateBody %s mediaType=%q prompt=%q fromMCP=%t", requestID, req.MediaType, req.Prompt, fromMCP); err != nil {
		return ai.BodyGenerationResult{}, err
	}
	if g.after != nil || g.empty {
		return ai.BodyGenerationResult{}, g.after
	}
	return ai.BodyGenerationResult{
		MediaType: "application/json",
		Notes:     "ok",
		Model:     "m",
	}, nil
}

func TestGenerationRoutes(t *testing.T) {
	const checked = "CheckClient fromMCP=false"
	type route struct {
		name         string
		handle       func(*Handler, http.ResponseWriter, *http.Request)
		method, call string
	}
	routes := []route{
		{"a prévia", (*Handler).PreviewMockGeneration, "PreviewMockGeneration", previewCallText},
		{"a geração", (*Handler).GenerateMocks, "GenerateMocks", genCallText},
	}
	cases := []testCase{
		{
			name: "a prévia", handle: (*Handler).PreviewMockGeneration, method: http.MethodPost, id: "c1", body: genRequestJSON,
			status: http.StatusOK, wantBody: previewJSON, wantCalls: []string{checked, previewCallText},
		},
		{
			name: "a prévia vazia", handle: (*Handler).PreviewMockGeneration, method: http.MethodPost, id: "c1", body: genRequestJSON, empty: true,
			status: http.StatusOK, wantBody: emptyPreviewJSON, wantCalls: []string{checked, previewCallText},
		},
		{
			name: "a prévia com lixo depois do corpo", handle: (*Handler).PreviewMockGeneration, method: http.MethodPost, id: "c1", body: genRequestJSON + " lixo",
			status: http.StatusOK, wantBody: previewJSON, wantCalls: []string{checked, previewCallText},
		},
		{
			name: "a prévia pelo MCP: o header chega à operação", handle: (*Handler).PreviewMockGeneration, method: http.MethodPost, id: "c1", body: genRequestJSON, fromMCP: true,
			status: http.StatusOK, wantBody: previewJSON,
			wantCalls: []string{"CheckClient fromMCP=true", `PreviewMockGeneration c1 prompt="CRUD" targets=[r1] fromMCP=true`},
		},
	}
	for _, r := range routes {
		cases = append(cases,
			testCase{
				name: r.name + " pelo MCP, com corpo malformado", handle: r.handle, method: http.MethodPost, id: "c1", body: malformedJSON, fromMCP: true,
				errs:   map[string]error{"CheckClient": mcpForbidden()},
				status: http.StatusForbidden, wantBody: mcpErrJSON, wantCalls: []string{"CheckClient fromMCP=true"},
			},
			testCase{
				name: r.name + ": a conferência de antes do corpo com falha do servidor", handle: r.handle, method: http.MethodPost, id: "c1", body: genRequestJSON,
				errs:   map[string]error{"CheckClient": errors.New("erro que ninguém classificou")},
				status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{checked},
			},

			testCase{
				name: r.name + " com corpo malformado", handle: r.handle, method: http.MethodPost, id: "c1", body: `{"prompt":`,
				status: http.StatusBadRequest, wantBody: eofErrJSON, wantCalls: []string{checked},
			},
			testCase{
				name: r.name + " com corpo vazio", handle: r.handle, method: http.MethodPost, id: "c1",
				status: http.StatusBadRequest, wantBody: emptyErrJSON, wantCalls: []string{checked},
			},
			testCase{
				name: r.name + " com campo desconhecido", handle: r.handle, method: http.MethodPost, id: "c1", body: unknownFieldJSON,
				status: http.StatusBadRequest, wantBody: unknownFieldErrJSON, wantCalls: []string{checked},
			},
			testCase{
				name: r.name + " com campo de tipo errado", handle: r.handle, method: http.MethodPost, id: "c1", body: `{"prompt":7}`,
				status:    http.StatusBadRequest,
				wantBody:  `{"error":"corpo inválido: json: cannot unmarshal number into Go struct field MockGenerationRequest.prompt of type string"}`,
				wantCalls: []string{checked},
			},
			testCase{
				name: r.name + " com corpo que não é objeto", handle: r.handle, method: http.MethodPost, id: "c1", body: `[1]`,
				status:    http.StatusBadRequest,
				wantBody:  `{"error":"corpo inválido: json: cannot unmarshal array into Go value of type dto.MockGenerationRequest"}`,
				wantCalls: []string{checked},
			},
			testCase{
				name: r.name + " com corpo grande demais", handle: r.handle, method: http.MethodPost, id: "c1",
				body:   `{"prompt":"` + strings.Repeat("a", handler.MaxRequestBody) + `"}`,
				status: http.StatusRequestEntityTooLarge, wantBody: tooLargeErrJSON, wantCalls: []string{checked},
			},
			// Lê o corpo inteiro até o fim para o net/http detectar desconexão.
			testCase{
				name: r.name + " com enchimento além do teto", handle: r.handle, method: http.MethodPost, id: "c1",
				body:   withPadding(genRequestJSON, handler.MaxRequestBody),
				status: http.StatusRequestEntityTooLarge, wantBody: tooLargeErrJSON, wantCalls: []string{checked},
			},

			testCase{
				name: r.name + " de um serviço sem o gerente", handle: r.handle, method: http.MethodPost, id: "c1", body: genRequestJSON,
				errs:   map[string]error{r.method: failErr(apperr.Unavailable, "os serviços em contêiner não estão disponíveis nesta compilação")},
				status: http.StatusServiceUnavailable, wantBody: `{"error":"os serviços em contêiner não estão disponíveis nesta compilação"}`,
				wantCalls: []string{checked, r.call},
			},
			testCase{
				name: r.name + " numa coleção que não existe", handle: r.handle, method: http.MethodPost, id: "c1", body: genRequestJSON,
				errs:   map[string]error{r.method: failErr(apperr.NotFound, "buscar coleção: não encontrado")},
				status: http.StatusNotFound, wantBody: `{"error":"buscar coleção: não encontrado"}`, wantCalls: []string{checked, r.call},
			},
			testCase{
				name: r.name + " de um pedido que a regra recusa", handle: r.handle, method: http.MethodPost, id: "c1", body: genRequestJSON,
				errs:   map[string]error{r.method: failErr(apperr.InvalidInput, "escreva o pedido para a IA")},
				status: http.StatusBadRequest, wantBody: `{"error":"escreva o pedido para a IA"}`, wantCalls: []string{checked, r.call},
			},
			testCase{
				name: r.name + " com falha do servidor", handle: r.handle, method: http.MethodPost, id: "c1", body: genRequestJSON,
				errs:   map[string]error{r.method: errors.New("erro que ninguém classificou")},
				status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{checked, r.call},
			},
			testCase{
				name: r.name + " com a configuração trocada, em espanhol", handle: r.handle, method: http.MethodPost, id: "c1", body: genRequestJSON, locale: i18n.Es,
				errs:   map[string]error{r.method: aiFailErr(ai.AIErrorChanged, apperr.Conflict)},
				status: http.StatusConflict, wantBody: `{"error":"` + reasonEs + `","kind":"changed"}`, wantCalls: []string{checked, r.call},
			},
		)
	}
	cases = append(cases,
		testCase{
			name: "a geração num servidor sem o cliente da IA", handle: (*Handler).GenerateMocks, method: http.MethodPost, id: "c1", body: genRequestJSON,
			errs:   map[string]error{"GenerateMocks": aiFailErr(ai.AIErrorUpstream, apperr.ExternalFailure)},
			status: http.StatusBadGateway, wantBody: `{"error":"` + reasonPt + `","kind":"upstream"}`, wantCalls: []string{checked, genCallText},
		},
		testCase{
			name: "a geração com gerações demais, em inglês", handle: (*Handler).GenerateMocks, method: http.MethodPost, id: "c1", body: genRequestJSON, locale: i18n.En,
			errs:   map[string]error{"GenerateMocks": aiFailErr(ai.AIErrorBusy, apperr.TooManyRequests)},
			status: http.StatusTooManyRequests, wantBody: `{"error":"` + reasonEn + `","kind":"busy"}`, wantCalls: []string{checked, genCallText},
		},
		testCase{
			name: "a geração sem credencial", handle: (*Handler).GenerateMocks, method: http.MethodPost, id: "c1", body: genRequestJSON,
			errs:   map[string]error{"GenerateMocks": aiFailErr(ai.AIErrorNoCredential, apperr.Conflict)},
			status: http.StatusConflict, wantBody: `{"error":"` + reasonPt + `","kind":"no-credential"}`, wantCalls: []string{checked, genCallText},
		},
		testCase{
			name: "a geração com o contexto que não cabe", handle: (*Handler).GenerateMocks, method: http.MethodPost, id: "c1", body: genRequestJSON,
			errs:   map[string]error{"GenerateMocks": aiFailErr(ai.AIErrorContext, apperr.Unprocessable)},
			status: http.StatusUnprocessableEntity, wantBody: `{"error":"` + reasonPt + `","kind":"context"}`, wantCalls: []string{checked, genCallText},
		},
	)
	runCases(t, cases)
}

type testStream struct {
	rr  *httptest.ResponseRecorder
	w   *singleResponse
	g   *fakeGeneration
	log bytes.Buffer
}

func runGenerate(t *testing.T, g *fakeGeneration, body string, locale i18n.Locale) *testStream {
	t.Helper()
	return runGenerateAs(t, g, body, locale, false)
}

func runGenerateAs(t *testing.T, g *fakeGeneration, body string, locale i18n.Locale, fromMCP bool) *testStream {
	t.Helper()
	if g.recorder == nil {
		g.recorder = &recorder{}
	}
	f := &testStream{rr: httptest.NewRecorder(), g: g}
	f.w = &singleResponse{ResponseWriter: f.rr}
	h := buildHandler(g.recorder, false, &f.log)
	h.gen = g
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	r.SetPathValue("id", "c1")
	if fromMCP {
		r.Header.Set(handler.ClientHeader, handler.ClientMCP)
	}
	if locale != "" {
		r = r.WithContext(i18n.WithLocale(r.Context(), locale))
	}
	h.GenerateMocks(f.w, r)
	return f
}

func (f *testStream) assertStream(t *testing.T, body string) {
	t.Helper()
	if f.rr.Code != http.StatusOK || f.w.count != 1 {
		t.Errorf("status = %d, escrito %d vez(es); quer 200, uma vez", f.rr.Code, f.w.count)
	}
	if got := f.rr.Body.String(); got != body {
		t.Errorf("fluxo =\n%s\nquer\n%s", got, body)
	}
	headers := f.rr.Result().Header
	for name, want := range map[string]string{
		"Content-Type": "text/event-stream", "Cache-Control": "no-cache", "X-Accel-Buffering": "no",
		// Com o fluxo SSE aberto, o idioma vai no texto do evento error.
		"Content-Language": "", "Vary": "",
	} {
		if got := headers.Get(name); got != want {
			t.Errorf("%s = %q, quer %q", name, got, want)
		}
	}
	if !f.rr.Flushed {
		t.Error("os eventos não foram entregues na hora")
	}
}

func TestGenerationStreamsEvents(t *testing.T) {
	f := runGenerate(t, &fakeGeneration{progress: []llm.Progress{
		{Stage: ai.MockGenerationSending}, {Stage: ai.MockGenerationWriting, Chars: 42},
	}}, genRequestJSON, "")
	f.assertStream(t, sseEvent("status", `{"stage":"sending","chars":0}`)+sseEvent("status", `{"stage":"writing","chars":42}`)+sseEvent("result", resultJSON))
	if want := []string{"CheckClient fromMCP=false", genCallText}; !slices.Equal(f.g.calls, want) {
		t.Errorf("o serviço recebeu %q, quer %q", f.g.calls, want)
	}
	if f.g.canceled {
		t.Error("o contexto da geração caiu com as escritas dando certo")
	}
	if f.log.Len() != 0 {
		t.Errorf("a geração que deu certo foi ao log:\n%s", f.log.String())
	}

	f = runGenerate(t, &fakeGeneration{empty: true}, genRequestJSON+" lixo", "")
	f.assertStream(t, sseEvent("result", emptyResultJSON))

	// O header MCP também deve chegar à operação principal, não só à conferência prévia.
	f = runGenerateAs(t, &fakeGeneration{}, genRequestJSON, "", true)
	f.assertStream(t, sseEvent("result", resultJSON))
	if want := []string{"CheckClient fromMCP=true", `GenerateMocks c1 prompt="CRUD" targets=[r1] fromMCP=true`}; !slices.Equal(f.g.calls, want) {
		t.Errorf("pelo MCP, o serviço recebeu %q, quer %q", f.g.calls, want)
	}
}

func TestFailureAfterStreamOpenSendsErrorEvent(t *testing.T) {
	for locale, reason := range map[i18n.Locale]string{"": reasonPt, i18n.En: reasonEn, i18n.Es: reasonEs} {
		f := runGenerate(t, &fakeGeneration{
			progress: []llm.Progress{{Stage: ai.MockGenerationWaiting}},
			after:    aiFailErr(ai.AIErrorOverloaded, apperr.ExternalFailure),
		}, genRequestJSON, locale)
		f.assertStream(t, sseEvent("status", `{"stage":"waiting","chars":0}`)+sseEvent("error", `{"error":"`+reason+`","kind":"overloaded"}`))
		if f.log.Len() != 0 {
			t.Errorf("%s: a falha do provedor foi ao log do handler:\n%s", locale, f.log.String())
		}
	}
}

func TestInvalidOutputAlwaysStreams(t *testing.T) {
	invalid := func() error {
		return &svcai.InvalidOutput{Reason: aiFailErr(ai.AIErrorUpstream, apperr.ExternalFailure)}
	}
	f := runGenerate(t, &fakeGeneration{after: invalid()}, genRequestJSON, i18n.En)
	f.assertStream(t, sseEvent("error", `{"error":"`+reasonEn+`","kind":"upstream"}`))

	f = runGenerate(t, &fakeGeneration{progress: []llm.Progress{{Stage: ai.MockGenerationSending}}, after: invalid()}, genRequestJSON, "")
	f.assertStream(t, sseEvent("status", `{"stage":"sending","chars":0}`)+sseEvent("error", `{"error":"`+reasonPt+`","kind":"upstream"}`))
}

func TestAbortedGenerationWritesNothing(t *testing.T) {
	aborted := &svcai.AbortedError{Err: context.Canceled}
	f := runGenerate(t, &fakeGeneration{after: aborted}, genRequestJSON, "")
	if f.w.count != 0 || f.rr.Body.Len() != 0 || len(f.rr.Header()) != 0 {
		t.Errorf("sem fluxo: status escrito %d vez(es), corpo %q, cabeçalhos %v; quer nada", f.w.count, f.rr.Body.String(), f.rr.Header())
	}
	if f.log.Len() != 0 {
		t.Errorf("a desistência foi ao log:\n%s", f.log.String())
	}

	f = runGenerate(t, &fakeGeneration{progress: []llm.Progress{{Stage: ai.MockGenerationSending}}, after: aborted}, genRequestJSON, "")
	f.assertStream(t, sseEvent("status", `{"stage":"sending","chars":0}`))
	if f.log.Len() != 0 {
		t.Errorf("a desistência foi ao log:\n%s", f.log.String())
	}
}

func TestPlainErrorAfterStreamOpenDoesNotRewriteStatus(t *testing.T) {
	f := runGenerate(t, &fakeGeneration{
		progress: []llm.Progress{{Stage: ai.MockGenerationSending}},
		after:    errors.New("erro que ninguém classificou"),
	}, genRequestJSON, "")
	f.assertStream(t, sseEvent("status", `{"stage":"sending","chars":0}`))
}

func TestProgressEventsAreThrottled(t *testing.T) {
	if progressInterval != 250*time.Millisecond {
		t.Errorf("progressInterval = %v, quer 250ms: no máximo quatro eventos por segundo", progressInterval)
	}
	synctest.Test(t, func(t *testing.T) {
		g := &fakeGeneration{progress: []llm.Progress{
			{Stage: ai.MockGenerationSending},
			{Stage: ai.MockGenerationSending, Chars: 1},  // ignorado (throttle)
			{Stage: ai.MockGenerationWaiting},            // etapa nova: passa
			{Stage: ai.MockGenerationWriting, Chars: 10}, // etapa nova: passa
			{Stage: ai.MockGenerationWriting, Chars: 20}, // ignorado
			{Stage: ai.MockGenerationWaiting, Chars: 5},  // etapa já vista: ignorado
			{Stage: ai.MockGenerationWriting, Chars: 30}, // após intervalo: passa
			{Stage: ai.MockGenerationWriting, Chars: 40}, // ignorado
		}}
		g.before = func(i int) {
			if i == 6 {
				time.Sleep(progressInterval + 20*time.Millisecond)
			}
		}
		f := runGenerate(t, g, genRequestJSON, "")
		f.assertStream(t, sseEvent("status", `{"stage":"sending","chars":0}`)+sseEvent("status", `{"stage":"waiting","chars":0}`)+
			sseEvent("status", `{"stage":"writing","chars":10}`)+sseEvent("status", `{"stage":"writing","chars":30}`)+sseEvent("result", resultJSON))
	})
}

type streamWriter struct {
	mu        sync.Mutex
	header    http.Header
	body      bytes.Buffer
	deadline  time.Time
	deadlines []time.Time
	setCalls  int
	failFn    func(p []byte) error
}

func (e *streamWriter) Header() http.Header { return e.header }
func (e *streamWriter) WriteHeader(int)     {}
func (e *streamWriter) Flush()              {}

func (e *streamWriter) SetWriteDeadline(t time.Time) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.deadline = t
	e.setCalls++
	return nil
}

func (e *streamWriter) Write(p []byte) (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.deadlines = append(e.deadlines, e.deadline)
	if e.failFn != nil {
		if err := e.failFn(p); err != nil {
			return 0, err
		}
	}
	return e.body.Write(p)
}

func runGenerateOn(t *testing.T, w http.ResponseWriter, g *fakeGeneration, timeout time.Duration) *bytes.Buffer {
	t.Helper()
	if g.recorder == nil {
		g.recorder = &recorder{}
	}
	var log bytes.Buffer
	h := buildHandler(g.recorder, false, &log)
	h.gen, h.writeTimeout = g, timeout
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(genRequestJSON))
	r.SetPathValue("id", "c1")
	h.GenerateMocks(w, r)
	return &log
}

func TestEachStreamWriteSetsDeadline(t *testing.T) {
	const timeout = 2 * time.Second
	w := &streamWriter{header: http.Header{}}
	before := time.Now()
	runGenerateOn(t, w, &fakeGeneration{progress: []llm.Progress{
		{Stage: ai.MockGenerationSending}, {Stage: ai.MockGenerationWriting, Chars: 1},
	}}, timeout)
	after := time.Now()

	if !strings.Contains(w.body.String(), "event: result") {
		t.Fatalf("a geração não chegou ao resultado:\n%s", w.body.String())
	}
	if len(w.deadlines) != 3 {
		t.Fatalf("%d escritas, quer 3 (dois status e o resultado)", len(w.deadlines))
	}
	for i, dl := range w.deadlines {
		if dl.Before(before.Add(timeout)) || dl.After(after.Add(timeout)) {
			t.Errorf("a escrita %d tinha o prazo %v, quer entre %v e %v", i+1, dl, before.Add(timeout), after.Add(timeout))
		}
	}
	// Quarto pedido de prazo ao sair cobre o flush final do chunked body no net/http.
	if w.setCalls != 4 {
		t.Errorf("o prazo foi pedido %d vezes, quer 4 (um por evento e um ao sair)", w.setCalls)
	}
	if !w.deadline.After(after) || w.deadline.After(time.Now().Add(timeout)) {
		t.Errorf("prazo de escrita ao sair do handler = %v: a escrita final do servidor fica sem prazo", w.deadline)
	}
}

func TestExitDeadlineAppliesOnEveryStreamEnd(t *testing.T) {
	signal := []llm.Progress{{Stage: ai.MockGenerationSending}}
	for name, afterErr := range map[string]error{
		"a falha do provedor": aiFailErr(ai.AIErrorOverloaded, apperr.ExternalFailure),
		"a saída inválida":    &svcai.InvalidOutput{Reason: aiFailErr(ai.AIErrorUpstream, apperr.ExternalFailure)},
		"a desistência":       &svcai.AbortedError{Err: context.Canceled},
	} {
		w := &streamWriter{header: http.Header{}}
		runGenerateOn(t, w, &fakeGeneration{progress: signal, after: afterErr}, time.Second)
		if done := time.Now(); !w.deadline.After(done) {
			t.Errorf("%s: prazo de escrita ao sair = %v, quer depois de %v", name, w.deadline, done)
		}
	}
}

func TestErrorEventRefreshesWriteDeadline(t *testing.T) {
	const timeout = 2 * time.Second
	signal := []llm.Progress{{Stage: ai.MockGenerationSending}}
	invalid := func() error {
		return &svcai.InvalidOutput{Reason: aiFailErr(ai.AIErrorUpstream, apperr.ExternalFailure)}
	}
	cases := []struct {
		name     string
		progress []llm.Progress
		after    error
		writes   int
	}{
		{"a falha do provedor, com o fluxo aberto", signal, aiFailErr(ai.AIErrorOverloaded, apperr.ExternalFailure), 2},
		{"a saída que não se lê, com o fluxo aberto", signal, invalid(), 2},
		{"a saída que não se lê, sem sinal de progresso", nil, invalid(), 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := &streamWriter{header: http.Header{}}
			before := time.Now()
			runGenerateOn(t, w, &fakeGeneration{progress: c.progress, after: c.after}, timeout)
			done := time.Now()

			if !strings.HasSuffix(w.body.String(), sseEvent("error", `{"error":"`+reasonPt+`","kind":"`+aiErrorFrom(c.after).Kind+`"}`)) {
				t.Fatalf("a geração não acabou no evento error:\n%s", w.body.String())
			}
			if len(w.deadlines) != c.writes {
				t.Fatalf("%d escritas, quer %d", len(w.deadlines), c.writes)
			}
			for i, dl := range w.deadlines {
				if dl.Before(before.Add(timeout)) || dl.After(done.Add(timeout)) {
					t.Errorf("a escrita %d tinha o prazo %v, quer entre %v e %v", i+1, dl, before.Add(timeout), done.Add(timeout))
				}
			}
			if w.setCalls != c.writes+1 {
				t.Errorf("o prazo foi pedido %d vezes, quer %d (um por evento e um ao sair)", w.setCalls, c.writes+1)
			}
		})
	}
}

func aiErrorFrom(err error) *svcai.Error {
	aiErr, _ := errors.AsType[*svcai.Error](err)
	return aiErr
}

func TestWriteFailureCancelsGeneration(t *testing.T) {
	w := &streamWriter{header: http.Header{}, failFn: func([]byte) error { return os.ErrDeadlineExceeded }}
	g := &fakeGeneration{
		progress: []llm.Progress{{Stage: ai.MockGenerationSending}, {Stage: ai.MockGenerationWriting, Chars: 1}},
		after:    &svcai.AbortedError{Err: context.Canceled},
	}
	log := runGenerateOn(t, w, g, time.Second)
	if !g.canceled {
		t.Error("a escrita falhou e o contexto da geração continuou de pé")
	}
	if w.body.Len() != 0 || log.Len() != 0 {
		t.Errorf("depois da escrita que falhou: corpo %q, log %q; quer nada", w.body.String(), log.String())
	}
	if ctx := g.contexts[len(g.contexts)-1]; ctx.Err() == nil {
		t.Error("o contexto entregue ao serviço não caiu")
	}
}

func TestUndeliverableResultLogsAtDebug(t *testing.T) {
	onlyResult := func(err error) func([]byte) error {
		return func(p []byte) error {
			if bytes.Contains(p, []byte("event: result")) {
				return err
			}
			return nil
		}
	}
	w := &streamWriter{header: http.Header{}, failFn: onlyResult(os.ErrDeadlineExceeded)}
	log := runGenerateOn(t, w, &fakeGeneration{progress: []llm.Progress{{Stage: ai.MockGenerationSending}}}, time.Second)
	if got := strings.Count(log.String(), "\n"); got != 1 || !strings.Contains(log.String(), "level=DEBUG") ||
		!strings.Contains(log.String(), "não foi possível entregar o resultado da geração") || !strings.Contains(log.String(), "error=") {
		t.Errorf("log = %q, quer um registro de depuração da entrega que falhou", log.String())
	}

	for _, cause := range []error{context.Canceled, io.ErrClosedPipe} {
		w = &streamWriter{header: http.Header{}, failFn: onlyResult(cause)}
		log = runGenerateOn(t, w, &fakeGeneration{}, time.Second)
		want := 1
		if errors.Is(cause, context.Canceled) {
			want = 0
		}
		if got := strings.Count(log.String(), "\n"); got != want {
			t.Errorf("escrita que falha com %v: %d registro(s) no log, quer %d:\n%s", cause, got, want, log.String())
		}
	}
}
