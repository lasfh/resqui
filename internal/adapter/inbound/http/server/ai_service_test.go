package server

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/middleware"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/application/mockgen"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/service"
)

// Testes da geração de serviço em contêiner com AI (campo service nas rotas
// de prévia e geração), com dublês dos provedores e gerente falso.

func aiServiceScenario(t *testing.T) (*providersScenario, *fakeServiceManager) {
	t.Helper()
	g := newFakeServiceManager()
	c := newProvidersScenarioWith(t, func(deps *Deps, _ *tempos) { deps.Services = g })
	return c, g
}

const sampleServiceOutput = `{"runtime":"node","name":"Loja","files":[{"path":"server.js","content":"const http = require('node:http');\n"}],"remove":[],"notes":"Implementei POST /eco."}`

// nodeService cria pela API um serviço de predefinição Node.js na coleção,
// com uma variável secreta cujo valor também foi colado no código.
func nodeService(t *testing.T, c *providersScenario, col string) service.MockService {
	t.Helper()
	return createService(t, c.harness, col, map[string]any{
		"name": "loja-1", "mode": "preset", "preset": "node", "image": "node:lts-alpine", "port": 8080, "pathPrefix": "/loja", "stripPrefix": true,
		"env": []map[string]any{{"name": "API_TOKEN", "value": "VAZOU-segredo-do-servico", "secret": true}, {"name": "NODE_ENV", "value": "development"}},
		"files": []map[string]any{
			{"path": "server.js", "content": "const token = 'VAZOU-segredo-do-servico';\nrequire('expresss');\n"},
			{"path": "package.json", "content": `{"dependencies":{"expresss":"^4"}}`},
		},
	})
}

func lastGenerationResult(t *testing.T, code int, raw string) ai.MockGenerationResult {
	t.Helper()
	events := readSSEStream(t, raw)
	if code != http.StatusOK || len(events) == 0 || events[len(events)-1].name != ai.MockGenerationEventResult {
		t.Fatalf("geração = %d %.2000s", code, raw)
	}
	var res ai.MockGenerationResult
	if err := json.Unmarshal([]byte(events[len(events)-1].data), &res); err != nil {
		t.Fatal(err)
	}
	return res
}

func generationCalls(c *providersScenario) []providerCall {
	var out []providerCall
	for _, p := range c.providers {
		for _, ch := range p.seenCalls() {
			if ch.method == "Generate" {
				out = append(out, ch)
			}
		}
	}
	return out
}

// Sem o gerente dos serviços, o destino serviço é 503 nas duas rotas, antes
// de montar o contexto e sem chamar provedor; sem service, tudo segue.
func TestAIServiceWithoutManagerReturns503(t *testing.T) {
	c := newProvidersScenario(t)
	col, req := c.collection("")
	payload := map[string]any{"prompt": "um servidor", "requestIds": []string{req}, "service": map[string]any{}}
	for _, route := range []string{"/mocks/generate/preview", "/mocks/generate"} {
		if code, raw := c.request(http.MethodPost, "/api/collections/"+col+route, payload); code != http.StatusServiceUnavailable || !strings.Contains(raw, "serviços em contêiner") {
			t.Errorf("%s = %d %s", route, code, raw)
		}
	}
	if g := generationCalls(c); len(g) != 0 {
		t.Errorf("o provedor foi chamado: %v", g)
	}
	delete(payload, "service")
	if code, raw := c.request(http.MethodPost, "/api/collections/"+col+"/mocks/generate/preview", payload); code != http.StatusOK {
		t.Errorf("prévia dos mocks = %d %s", code, raw)
	}
}

// As recusas de entrada do destino serviço são 400, sem chamar o provedor.
func TestAIServiceRejectsInvalidInputsWith400(t *testing.T) {
	c, _ := aiServiceScenario(t)
	col, req := c.collection("")
	otherCol, _ := c.collection("")
	fromOther := nodeService(t, c, otherCol)
	image := createService(t, c.harness, col, testService("imagem", "/img"))
	mock := c.mustCreate("/api/collections/"+col+"/mocks", map[string]any{"name": "Código", "method": "GET", "path": "/x", "kind": "code",
		"code": "function handle(req, ctx) { return {}; }"})
	cases := map[string]map[string]any{
		"mocks entre os alvos":      {"prompt": "x", "requestIds": []string{req}, "mockIds": []string{mock}, "service": map[string]any{}},
		"serviço de outra coleção":  {"prompt": "x", "service": map[string]any{"serviceId": fromOther.ID}},
		"serviço no modo imagem":    {"prompt": "x", "service": map[string]any{"serviceId": image.ID}},
		"predefinição desconhecida": {"prompt": "x", "requestIds": []string{req}, "service": map[string]any{"preset": "ruby"}},
		"campo desconhecido":        {"prompt": "x", "requestIds": []string{req}, "service": map[string]any{"linguagem": "node"}},
	}
	for name, body := range cases {
		for _, route := range []string{"/mocks/generate/preview", "/mocks/generate"} {
			if code, raw := c.request(http.MethodPost, "/api/collections/"+col+route, body); code != http.StatusBadRequest {
				t.Errorf("%s %s = %d %s", name, route, code, raw)
			}
		}
	}
	if g := generationCalls(c); len(g) != 0 {
		t.Errorf("o provedor foi chamado: %d", len(g))
	}
}

// Serviço novo num modelo local: o pedido ao provedor leva o prompt e o
// esquema do serviço (enum com as cinco linguagens), o contexto com a seção
// # Service, e o resultado traz service com os arquivos, sem mocks, com o
// aviso do modelo local do serviço.
func TestAIServiceNewGeneratesFiles(t *testing.T) {
	c, _ := aiServiceScenario(t)
	col, req := c.collection("")
	c.do(http.MethodPut, "/api/ai", map[string]any{"provider": "lmstudio", "model": "google/gemma-4-e2b@4bit"}, nil)
	lm := c.providers["lmstudio"]
	lm.generate = func(_ context.Context, _ ai.AIProviderSettings, _ llm.GenerateRequest, p func(llm.Progress)) (llm.GenerateResult, error) {
		p(llm.Progress{Stage: ai.MockGenerationSending})
		return llm.GenerateResult{Text: sampleServiceOutput, Model: "google/gemma-4-e2b@4bit"}, nil
	}
	payload := map[string]any{"prompt": "um servidor que simule esta API", "requestIds": []string{req}, "service": map[string]any{"preset": ""}}

	code, raw := c.request(http.MethodPost, "/api/collections/"+col+"/mocks/generate/preview", payload)
	var prev ai.MockGenerationPreview
	if code != http.StatusOK || json.Unmarshal([]byte(raw), &prev) != nil || !strings.Contains(prev.Context, "# Service\nkind: new service\n") ||
		len(prev.Targets) != 1 || prev.Targets[0].RequestID != req {
		t.Fatalf("prévia = %d %.1000s", code, raw)
	}

	code, raw = c.request(http.MethodPost, "/api/collections/"+col+"/mocks/generate", payload)
	res := lastGenerationResult(t, code, raw)
	s := res.Service
	if s == nil || s.ServiceID != "" || s.Preset != "node" || s.Name != "loja" || len(s.Files) != 1 || s.Files[0].Path != "server.js" ||
		len(res.Mocks) != 0 || res.Notes != "Implementei POST /eco." {
		t.Fatalf("resultado = %+v", res)
	}
	if !slices.Contains(res.Warnings, "modelo local: confira os arquivos e o console do serviço") || slices.Contains(res.Warnings, "modelo local: confira e teste cada mock") {
		t.Errorf("avisos = %v", res.Warnings)
	}
	g := generationCalls(c)
	if len(g) != 1 {
		t.Fatalf("gerações = %d", len(g))
	}
	if g[0].req.System != mockgen.ServiceSystemPrompt() || !strings.Contains(g[0].req.Context, "# Service") {
		t.Errorf("o pedido não é o do serviço: %.300s", g[0].req.System)
	}
	schema := string(g[0].req.Schema)
	if !json.Valid(g[0].req.Schema) || !strings.HasPrefix(schema, `{"type":"object","properties":{"runtime":{"type":"string","enum":["node","python","bun","php","go"]`) {
		t.Errorf("esquema = %s", schema)
	}
}

// A revisão: o contexto (na prévia e no pedido ao provedor) leva os arquivos
// atuais, o estado lido do gerente e o console que a tela mandou, sem o
// valor da variável secreta; zero alvos é aceito; o resultado traz o
// serviceId e só o que mudou.
func TestAIServiceRevisionIncludesFilesStatusAndConsole(t *testing.T) {
	c, g := aiServiceScenario(t)
	col, _ := c.collection("")
	svc := nodeService(t, c, col)
	exitCode := 1
	g.mu.Lock()
	g.estados[svc.ID] = service.ServiceStatus{ServiceID: svc.ID, State: service.ServiceStateFailed, Reason: service.ServiceReasonBuild,
		Detail: `RUN ["npm","install","--omit=dev"] exited with 1`, ExitCode: &exitCode}
	g.mu.Unlock()
	c.do(http.MethodPut, "/api/ai/key", map[string]any{"apiKey": "sk-ant-api03-INVENTADA-servico-0001"}, nil)
	anthropic := c.providers["anthropic"]
	anthropic.generate = func(_ context.Context, cfg ai.AIProviderSettings, _ llm.GenerateRequest, p func(llm.Progress)) (llm.GenerateResult, error) {
		p(llm.Progress{Stage: ai.MockGenerationSending})
		output := `{"runtime":"node","name":"","files":[{"path":"package.json","content":"{\"dependencies\":{\"express\":\"^4\"}}"}],"remove":["nao-existe.js"],"notes":"Corrigi o nome do pacote."}`
		return llm.GenerateResult{Text: output, Model: cfg.Model}, nil
	}
	payload := map[string]any{"prompt": "O serviço falhou; corrija o erro do console.", "service": map[string]any{
		"serviceId": svc.ID,
		"console":   "[resqui] Construindo as dependências…\n[stderr] npm error 404 Not Found - GET https://registry.npmjs.org/expresss\n[stderr] token VAZOU-segredo-do-servico",
	}}
	expected := []string{
		"kind: revise the existing service \"loja-1\"",
		"path prefix: /loja, removed before forwarding",
		"environment variable names: API_TOKEN, NODE_ENV",
		"### server.js\n```js\n",
		"### package.json\n```json\n{\"dependencies\":{\"expresss\":\"^4\"}}",
		"status of the last run: failed (reason: build)\nexit code: 1\ndetail: RUN [\"npm\",\"install\",\"--omit=dev\"] exited with 1",
		"console (last lines, oldest first):\n```text\n[resqui] Construindo as dependências…\n[stderr] npm error 404 Not Found",
	}
	code, raw := c.request(http.MethodPost, "/api/collections/"+col+"/mocks/generate/preview", payload)
	var prev ai.MockGenerationPreview
	if code != http.StatusOK || json.Unmarshal([]byte(raw), &prev) != nil {
		t.Fatalf("prévia = %d %s", code, raw)
	}
	for _, s := range expected {
		if !strings.Contains(prev.Context, s) {
			t.Errorf("a prévia não tem %q:\n%s", s, prev.Context)
		}
	}
	if strings.Contains(prev.Context, "VAZOU") || len(prev.Targets) != 0 {
		t.Errorf("prévia: segredo ou alvos: %v\n%s", prev.Targets, prev.Context)
	}

	code, raw = c.request(http.MethodPost, "/api/collections/"+col+"/mocks/generate", payload)
	res := lastGenerationResult(t, code, raw)
	if s := res.Service; s == nil || s.ServiceID != svc.ID || s.Preset != "node" || s.Name != "" || len(s.Files) != 1 || s.Files[0].Path != "package.json" ||
		len(s.Remove) != 0 {
		t.Fatalf("resultado = %+v", res.Service)
	}
	if slices.ContainsFunc(res.Warnings, func(a string) bool { return strings.Contains(a, "modelo local") }) {
		t.Errorf("aviso do modelo local na nuvem: %v", res.Warnings)
	}
	gen := generationCalls(c)
	if len(gen) != 1 {
		t.Fatalf("gerações = %d", len(gen))
	}
	if gen[0].req.Context != prev.Context || gen[0].req.System != mockgen.ServiceSystemPrompt() ||
		!strings.Contains(string(gen[0].req.Schema), `"enum":["node"]`) {
		t.Errorf("o pedido ao provedor não é o da prévia: %.300s", gen[0].req.Schema)
	}
	_, raw = c.request(http.MethodPost, "/api/collections/"+col+"/mocks/generate", payload)
	if !strings.Contains(raw, `"service":{"serviceId":"`+svc.ID+`","preset":"node","name":"","files":[{"path":"package.json","content":`) {
		t.Errorf("result = %.1500s", raw)
	}
}

// O cliente MCP continua com 403 nas duas rotas no destino serviço, sem
// chegar ao gerente nem ao provedor.
func TestAIServiceRejectsMCPClient(t *testing.T) {
	c, g := aiServiceScenario(t)
	col, req := c.collection("")
	svc := nodeService(t, c, col)
	for _, body := range []map[string]any{
		{"prompt": "x", "requestIds": []string{req}, "service": map[string]any{}},
		{"prompt": "x", "service": map[string]any{"serviceId": svc.ID, "console": "linha"}},
	} {
		for _, route := range []string{"/mocks/generate/preview", "/mocks/generate"} {
			code, raw := c.rawSyncRequest(http.MethodPost, "/api/collections/"+col+route, body, map[string]string{middleware.TokenHeader: c.token, handler.ClientHeader: handler.ClientMCP})
			if code != http.StatusForbidden {
				t.Errorf("%s = %d %s", route, code, raw)
			}
		}
	}
	if len(generationCalls(c)) != 0 {
		t.Error("o cliente MCP chegou ao provedor")
	}
	if calls := g.todas(); len(calls) != 0 {
		t.Errorf("o cliente MCP chegou ao gerente: %v", calls)
	}
}
