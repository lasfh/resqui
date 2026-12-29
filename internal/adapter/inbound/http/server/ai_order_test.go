package server

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/middleware"
	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
)

// Testes de ordem das recusas, vagas e falha de histórico nas rotas da AI
// (routes/ai.go) usando corpo segurado e gerações paradas no provedor.

// A recusa ao cliente MCP vem antes do corpo nas seis rotas da AI que têm
// corpo: o servidor responde o 403 sem chegar a pedir o corpo do pedido —
// malformado ou grande demais, ele nem é lido —, no idioma do pedido. Pela
// tela, o mesmo pedido chega à leitura do corpo, e o malformado é o 400 dela:
// antes de a coleção, o serviço ou o mock que não existem serem procurados.
func TestAIMCPRejectionOccursWithoutReadingBody(t *testing.T) {
	h := newHarness(t)
	routes := []struct{ method, path string }{
		{http.MethodPut, "/api/ai"},
		{http.MethodPut, "/api/ai/key"},
		{http.MethodPost, "/api/collections/nao-existe/mocks/generate/preview"},
		{http.MethodPost, "/api/collections/nao-existe/mocks/generate"},
		{http.MethodPut, "/api/services/nao-existe/ai-chat"},
		{http.MethodPut, "/api/mocks/nao-existe/ai-chat"},
	}
	rejections := map[string]string{
		"":   "o cliente MCP não pode usar a integração com a IA",
		"en": "the MCP client cannot use the AI integration",
		"es": "el cliente MCP no puede usar la integración con la IA",
	}
	for _, route := range routes {
		for locale, want := range rejections {
			headers := map[string]string{handler.ClientHeader: handler.ClientMCP}
			if locale != "" {
				headers["Accept-Language"] = locale
			}
			code, errMsg := h.holdSyncBody(route.method, route.path, headers).withoutReadingBody(t)
			if code != http.StatusForbidden || errMsg != want {
				t.Errorf("%s %s pelo MCP (%q) = %d %q, quer 403 %q", route.method, route.path, locale, code, errMsg, want)
			}
		}

		req := h.holdSyncBody(route.method, route.path, nil)
		req.waitBodyRead(t)
		code, raw := req.terminar(t, `{"x":`)
		var failure map[string]string
		_ = json.Unmarshal(raw, &failure)
		if want := "corpo inválido: unexpected EOF"; code != http.StatusBadRequest || failure["error"] != want {
			t.Errorf("%s %s malformado, pela tela = %d %s, quer 400 %q", route.method, route.path, code, raw, want)
		}
	}
}

// O teto de gerações simultâneas visto só por HTTP, sem pôr a mão nas vagas
// do servidor: duas gerações de verdade, paradas no provedor, ocupam as duas
// vagas; a terceira é recusada com o 429 sem chegar ao provedor, e a prévia —
// que não gasta vaga — continua respondendo. A geração que termina devolve a
// vaga dela, tenha dado certo ou falhado, e a seguinte passa.
func TestAIGenerationSlotsObservedOverHTTP(t *testing.T) {
	c := newProvidersScenario(t)
	col, req := c.collection("")
	path := "/api/collections/" + col + "/mocks/generate"
	payload := map[string]any{"prompt": "CRUD", "requestIds": []string{req}}
	headers := map[string]string{middleware.TokenHeader: c.token, "Accept-Language": "pt-BR"}

	// Cada geração avisa que chegou ao provedor e fica parada lá até o teste
	// soltar uma: com nil ela dá certo; com um erro, falha com ele. O fim do
	// teste solta as que sobrarem, para o servidor poder fechar.
	arrived, release, done := make(chan struct{}, 8), make(chan error), make(chan struct{})
	t.Cleanup(func() { close(done) })
	provider := c.providers[ai.AIProviderAnthropic]
	provider.mu.Lock()
	provider.generate = func(ctx context.Context, cfg ai.AIProviderSettings, _ llm.GenerateRequest, _ func(llm.Progress)) (llm.GenerateResult, error) {
		arrived <- struct{}{}
		select {
		case err := <-release:
			if err != nil {
				return llm.GenerateResult{}, err
			}
			output := `{"mocks":[{"target":"T1","name":"Eco","code":"function handle(req, ctx) { return {status: 200}; }"}],"state":"","notes":"ok"}`
			return llm.GenerateResult{Text: output, Model: cfg.Model}, nil
		case <-ctx.Done():
			return llm.GenerateResult{}, ctx.Err()
		case <-done:
			return llm.GenerateResult{}, errors.New("o teste acabou")
		}
	}
	provider.mu.Unlock()

	// send manda uma geração e devolve a resposta dela, ou o erro do
	// pedido — o prazo de ctx, se ela ficar parada no provedor.
	send := func(ctx context.Context) putResponse {
		b, err := json.Marshal(payload)
		if err != nil {
			return putResponse{err: err}
		}
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, c.srv.URL+path, bytes.NewReader(b))
		if err != nil {
			return putResponse{err: err}
		}
		r.Header.Set("Content-Type", "application/json")
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		resp, err := c.srv.Client().Do(r)
		if err != nil {
			return putResponse{err: err}
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		return putResponse{status: resp.StatusCode, corpo: body, err: err}
	}
	// startGeneration manda uma geração sem esperar por ela: a resposta chega por fim.
	finished := make(chan putResponse, 8)
	startGeneration := func() {
		go func() { finished <- send(t.Context()) }()
	}
	// waitAtProvider espera que mais n gerações cheguem ao provedor.
	waitAtProvider := func(n int) {
		t.Helper()
		for range n {
			select {
			case <-arrived:
			case r := <-finished:
				t.Fatalf("uma geração terminou sem chegar ao provedor: %d %s (%v)", r.status, r.corpo, r.err)
			case <-time.After(10 * time.Second):
				t.Fatal("a geração não chegou ao provedor")
			}
		}
	}
	// finishOne solta uma das gerações paradas e devolve a resposta dela.
	finishOne := func(with error) (int, string) {
		t.Helper()
		select {
		case release <- with:
		case <-time.After(10 * time.Second):
			t.Fatal("não há geração parada no provedor para soltar")
		}
		select {
		case r := <-finished:
			if r.err != nil {
				t.Fatalf("o pedido da geração falhou: %v", r.err)
			}
			return r.status, string(r.corpo)
		case <-time.After(10 * time.Second):
			t.Fatal("a geração solta não respondeu")
		}
		return 0, ""
	}
	// assertRejected confere que, com as duas vagas tomadas, mais uma geração é
	// recusada, e sem chegar ao provedor: a que passasse ficaria parada lá, e
	// o teste, esperando por ela.
	assertRejected := func(when string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		reply := make(chan putResponse, 1)
		go func() { reply <- send(ctx) }()
		select {
		case r := <-reply:
			const want = `{"error":"já há 2 gerações de mocks em andamento; espere uma terminar","kind":"busy"}`
			if r.err != nil || r.status != http.StatusTooManyRequests || strings.TrimSpace(string(r.corpo)) != want {
				t.Errorf("%s, mais uma geração = %d %s (%v), quer 429 %s", when, r.status, r.corpo, r.err, want)
			}
		case <-arrived:
			t.Fatalf("%s, mais uma geração passou e chegou ao provedor", when)
		}
	}

	startGeneration()
	startGeneration()
	waitAtProvider(2)
	assertRejected("com duas gerações paradas no provedor")
	if code, body := c.rawSyncRequest(http.MethodPost, path+"/preview", payload, headers); code != http.StatusOK {
		t.Errorf("com as vagas tomadas, a prévia = %d %s, quer 200: ela não gasta vaga", code, body)
	}

	// Uma dá certo: a vaga dela já voltou quando a resposta chega, e a
	// geração seguinte passa — e toma a vaga de novo.
	if code, body := finishOne(nil); code != http.StatusOK || !strings.Contains(body, "event: result\n") {
		t.Errorf("a geração que deu certo = %d %s", code, body)
	}
	startGeneration()
	waitAtProvider(1)
	assertRejected("com a vaga devolvida já tomada por outra")

	// Uma falha no provedor, antes de o fluxo abrir: a vaga volta do mesmo
	// jeito.
	code, body := finishOne(&llm.Error{Kind: ai.AIErrorOverloaded, Err: errors.New("o provedor está sobrecarregado")})
	if want := `{"error":"o provedor está sobrecarregado","kind":"overloaded"}`; code != http.StatusBadGateway || strings.TrimSpace(body) != want {
		t.Errorf("a geração que falhou = %d %s, quer 502 %s", code, body, want)
	}
	startGeneration()
	waitAtProvider(1)
	assertRejected("depois de uma geração falhar")

	// As duas que sobraram terminam, e as duas vagas ficam livres: mais duas
	// passam juntas.
	finishOne(nil)
	finishOne(nil)
	startGeneration()
	startGeneration()
	waitAtProvider(2)
	finishOne(nil)
	finishOne(nil)

	// As três recusadas não chegaram ao provedor: ele só viu as seis que
	// tiveram vaga.
	if n := len(slices.DeleteFunc(provider.methods(), func(m string) bool { return m != "Generate" })); n != 6 {
		t.Errorf("o provedor recebeu %d gerações, quer 6", n)
	}
}

// Uma falha ao ler o histórico não derruba a prévia nem a geração: as duas
// seguem sem ele, com o aviso de sempre da requisição sem exemplo — e não com
// o "envie a requisição" de quando o histórico foi lido e está vazio, que
// mandaria a pessoa refazer o que não resolve —, e a falha vai ao log do
// servidor, um aviso por leitura, com a coleção e o erro.
//
// A falha é provocada de fora, como em
// TestApagarColecaoAvisaNoLogDoServidorQuandoOsTokensFicam: a tabela do
// histórico sai do banco por outra conexão, depois de a coleção ser criada.
func TestAIHistoryFailureDoesNotBreakPreviewOrGeneration(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "api.db")
	st, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("abrir store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	var log safeBuffer
	provider := &testProvider{id: ai.AIProviderAnthropic}
	srv := New(Config{}, Deps{Repository: st, AI: llm.NewRouter(map[string]llm.Provider{ai.AIProviderAnthropic: provider})},
		slog.New(slog.NewTextHandler(&log, nil)))
	h := harnessDe(t, srv)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "Listar produtos", "method": "GET", "url": "/produtos"})

	payload := map[string]any{"prompt": "CRUD de produtos", "requestIds": []string{req}, "includeLastResponses": true}
	headers := map[string]string{"Accept-Language": "pt-BR"}
	const (
		noExample  = `a requisição "Listar produtos" não tem exemplo de resposta salvo: o modelo vai deduzir a forma da resposta`
		noResponse = `a requisição "Listar produtos" não tem exemplo de resposta salvo nem resposta recebida no histórico: ` +
			`envie a requisição ou salve um exemplo; o modelo vai deduzir a forma da resposta`
	)
	preview := func() ai.MockGenerationPreview {
		t.Helper()
		code, raw := h.rawSyncRequest(http.MethodPost, "/api/collections/"+col+"/mocks/generate/preview", payload, headers)
		var p ai.MockGenerationPreview
		_ = json.Unmarshal(raw, &p)
		if code != http.StatusOK || strings.Contains(p.Context, "from history") {
			t.Fatalf("a prévia = %d %s", code, raw)
		}
		return p
	}

	// Com o histórico no lugar, e vazio, a leitura acontece e o aviso é o de
	// quem nunca enviou a requisição; e nada vai ao log.
	if p := preview(); !slices.Equal(p.Warnings, []string{noResponse}) {
		t.Fatalf("com o histórico vazio, os avisos da prévia = %q, quer %q", p.Warnings, noResponse)
	}
	if strings.Contains(log.String(), "do histórico para a geração de mocks") {
		t.Fatalf("o histórico vazio foi ao log como falha:\n%s", log.String())
	}

	other, err := sql.Open("sqlite", "file:"+dbPath+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("abrir a outra conexão: %v", err)
	}
	if _, err := other.Exec(`DROP TABLE history`); err != nil {
		t.Fatalf("tirar a tabela do histórico: %v", err)
	}
	if err := other.Close(); err != nil {
		t.Fatal(err)
	}

	if p := preview(); !slices.Equal(p.Warnings, []string{noExample}) {
		t.Errorf("com o histórico falhando, os avisos da prévia = %q, quer %q", p.Warnings, noExample)
	}
	code, raw := h.rawSyncRequest(http.MethodPost, "/api/collections/"+col+"/mocks/generate", payload, headers)
	events := readSSEStream(t, string(raw))
	if code != http.StatusOK || len(events) == 0 || events[len(events)-1].name != ai.MockGenerationEventResult {
		t.Fatalf("a geração com o histórico falhando = %d %s", code, raw)
	}
	var result ai.MockGenerationResult
	_ = json.Unmarshal([]byte(events[len(events)-1].data), &result)
	if len(result.Mocks) != 1 || !slices.Contains(result.Warnings, noExample) || slices.Contains(result.Warnings, noResponse) {
		t.Errorf("o rascunho com o histórico falhando = %+v", result)
	}
	// O que foi ao provedor não leva nada do histórico.
	for _, call := range provider.seenCalls() {
		if call.method == "Generate" && strings.Contains(call.req.Context, "from history") {
			t.Errorf("o contexto mandado ao provedor leva o histórico:\n%s", call.req.Context)
		}
	}

	// Duas leituras por pedido — as últimas respostas e as últimas sessões
	// em fluxo —, e dois pedidos.
	for _, warning := range []string{
		`msg="não foi possível ler as últimas respostas do histórico para a geração de mocks"`,
		`msg="não foi possível ler as últimas sessões em fluxo do histórico para a geração de mocks"`,
	} {
		var warnings []string
		for line := range strings.SplitSeq(log.String(), "\n") {
			if strings.Contains(line, warning) {
				warnings = append(warnings, line)
			}
		}
		if len(warnings) != 2 {
			t.Fatalf("%d aviso(s) %s no log do servidor, quer 2:\n%s", len(warnings), warning, log.String())
		}
		for _, line := range warnings {
			for _, want := range []string{"level=WARN", "collection=" + col, "error=", "history"} {
				if !strings.Contains(line, want) {
					t.Errorf("o aviso não traz %q: %s", want, line)
				}
			}
		}
	}
}

// A ordem das recusas da prévia e da geração, vista pelos pedidos em que duas
// recusas valem ao mesmo tempo: o cliente MCP vem antes de tudo; o destino
// serviço sem o gerente dos serviços é o 503 antes de a coleção ser
// procurada; a coleção que não existe e o pedido que não monta um contexto
// vêm antes do servidor sem o cliente da AI; e este, na geração, antes da
// configuração que mudou — a prévia, que não precisa do cliente, responde a
// configuração que mudou.
func TestAIGenerationRejectionOrder(t *testing.T) {
	// O servidor de todo teste comum: sem o cliente da AI, sem o executor e
	// sem o gerente dos serviços.
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "Eco", "method": "GET", "url": "/eco"})
	const (
		fromMCP       = "o cliente MCP não pode usar a integração com a IA"
		noManager     = "os serviços em contêiner não estão disponíveis nesta compilação"
		noCollection  = "buscar coleção: não encontrado"
		noPrompt      = "escreva o pedido para a IA"
		noClient      = "a integração com a IA não está disponível neste servidor"
		configChanged = "a configuração da IA mudou desde que esta janela a leu: confira o destino e tente de novo"
	)
	preview, generate := "/api/collections/"+col+"/mocks/generate/preview", "/api/collections/"+col+"/mocks/generate"
	missingPreview, missingGenerate := "/api/collections/nao-existe/mocks/generate/preview", "/api/collections/nao-existe/mocks/generate"
	fromUI := map[string]string{"Accept-Language": "pt-BR"}
	fromMCPHeaders := map[string]string{"Accept-Language": "pt-BR", handler.ClientHeader: handler.ClientMCP}
	targets := []string{req}
	forService := map[string]any{"prompt": "um servidor", "requestIds": targets, "service": map[string]any{}}
	otherProvider := map[string]any{"prompt": "CRUD", "requestIds": targets, "provider": "ollama"}
	emptyOtherProvider := map[string]any{"prompt": "", "requestIds": targets, "provider": "ollama"}
	cases := []struct {
		name, path   string
		body         any
		headers      map[string]string
		status       int
		errMsg, kind string
	}{
		{"prévia de serviço pelo MCP, sem gerente e sem coleção", missingPreview, forService, fromMCPHeaders, http.StatusForbidden, fromMCP, ""},
		{"geração de serviço pelo MCP, sem gerente e sem coleção", missingGenerate, forService, fromMCPHeaders, http.StatusForbidden, fromMCP, ""},
		{"prévia de serviço sem gerente, numa coleção que não existe", missingPreview, forService, fromUI, http.StatusServiceUnavailable, noManager, ""},
		{"geração de serviço sem gerente, numa coleção que não existe", missingGenerate, forService, fromUI, http.StatusServiceUnavailable, noManager, ""},
		{"prévia de serviço sem gerente", preview, forService, fromUI, http.StatusServiceUnavailable, noManager, ""},
		{"geração de serviço sem gerente", generate, forService, fromUI, http.StatusServiceUnavailable, noManager, ""},
		{"prévia numa coleção que não existe, com a tela esperando outro provedor", missingPreview, otherProvider, fromUI, http.StatusNotFound, noCollection, ""},
		{"geração numa coleção que não existe, sem o cliente da IA", missingGenerate, otherProvider, fromUI, http.StatusNotFound, noCollection, ""},
		{"prévia sem pedido, com a tela esperando outro provedor", preview, emptyOtherProvider, fromUI, http.StatusBadRequest, noPrompt, ""},
		{"geração sem pedido, sem o cliente da IA", generate, emptyOtherProvider, fromUI, http.StatusBadRequest, noPrompt, ""},
		{"prévia com a tela esperando outro provedor", preview, otherProvider, fromUI, http.StatusConflict, configChanged, ai.AIErrorChanged},
		{"geração sem o cliente da IA, com a tela esperando outro provedor", generate, otherProvider, fromUI, http.StatusBadGateway, noClient, ai.AIErrorUpstream},
	}
	for _, c := range cases {
		code, raw := h.rawSyncRequest(http.MethodPost, c.path, c.body, c.headers)
		var failure ai.AIError
		_ = json.Unmarshal(raw, &failure)
		if code != c.status || failure.Error != c.errMsg || failure.Kind != c.kind {
			t.Errorf("%s = %d %s, quer %d %q (tipo %q)", c.name, code, raw, c.status, c.errMsg, c.kind)
		}
	}
}

// A ordem das recusas das rotas da configuração, vista pelos pedidos em que
// duas recusas valem ao mesmo tempo, num servidor sem o cliente da AI: o
// provedor que não existe é recusado (400) antes de o servidor dizer que não
// tem o cliente (502), no teste e na lista de modelos; ao gravar a chave, o
// provedor é conferido antes dela — o Ollama não tem chave, ainda que ela
// venha vazia —; e, ao mudar a configuração, antes dos campos. Nenhuma das
// recusas grava nada.
func TestAIConfigurationRejectionOrder(t *testing.T) {
	// O servidor de todo teste comum: sem o cliente da AI.
	h := newHarness(t)
	const (
		unknown     = `provedor de IA desconhecido: "mistral" (use anthropic, openai, gemini, lmstudio ou ollama)`
		noOllamaKey = "o Ollama local não usa chave de API"
		noClient    = "a integração com a IA não está disponível neste servidor"
	)
	cases := []struct {
		name, method, path string
		body               any
		status             int
		errMsg, kind       string
	}{
		{"testar um provedor desconhecido, sem o cliente da IA", http.MethodPost, "/api/ai/test?provider=mistral", nil, http.StatusBadRequest, unknown, ""},
		{"testar o provedor ativo, sem o cliente da IA", http.MethodPost, "/api/ai/test", nil, http.StatusBadGateway, noClient, ai.AIErrorUpstream},
		{"testar um provedor que existe, sem o cliente da IA", http.MethodPost, "/api/ai/test?provider=ollama", nil, http.StatusBadGateway, noClient, ai.AIErrorUpstream},
		{"listar ao vivo os modelos de um provedor desconhecido", http.MethodGet, "/api/ai/models?provider=mistral&live=1", nil, http.StatusBadRequest, unknown, ""},
		{"gravar a chave vazia de um provedor sem chave", http.MethodPut, "/api/ai/key", map[string]any{"apiKey": "", "provider": "ollama"}, http.StatusBadRequest, noOllamaKey, ""},
		{"gravar a chave com espaço de um provedor desconhecido", http.MethodPut, "/api/ai/key", map[string]any{"apiKey": "com espaço", "provider": "mistral"}, http.StatusBadRequest, unknown, ""},
		{"gravar a chave vazia sem dizer o provedor", http.MethodPut, "/api/ai/key", map[string]any{"apiKey": ""}, http.StatusBadRequest, "informe a chave de API", ""},
		{"apagar a chave de um provedor desconhecido", http.MethodDelete, "/api/ai/key?provider=mistral", nil, http.StatusBadRequest, unknown, ""},
		{"mudar o modelo de um provedor desconhecido", http.MethodPut, "/api/ai", map[string]any{"provider": "mistral", "model": "../fora"}, http.StatusBadRequest, unknown, ""},
	}
	for _, c := range cases {
		code, raw := h.rawSyncRequest(c.method, c.path, c.body, map[string]string{"Accept-Language": "pt-BR"})
		var failure ai.AIError
		_ = json.Unmarshal(raw, &failure)
		if code != c.status || failure.Error != c.errMsg || failure.Kind != c.kind {
			t.Errorf("%s = %d %s, quer %d %q (tipo %q)", c.name, code, raw, c.status, c.errMsg, c.kind)
		}
	}
	var st ai.AIStatus
	if code := h.do(http.MethodGet, "/api/ai", nil, &st); code != http.StatusOK || st.Provider != ai.AIProviderAnthropic || st.Credential.Source != ai.AICredentialNone {
		t.Errorf("depois das recusas, a configuração = %d %+v; quer a de um banco novo", code, st)
	}
}

// Os cabeçalhos das duas respostas da AI que não são o JSON de sempre. A
// falha da AI (o corpo com kind) é escrita por conta própria, e leva o que
// toda resposta de erro leva: o tipo do JSON, o idioma do pedido
// (Content-Language) e o aviso aos caches de que ela muda com ele (Vary). E
// apagar a conversa responde 204 sem corpo e sem tipo de conteúdo.
func TestAIErrorAndDeletedChatHeaders(t *testing.T) {
	h, svcPath, mockPath := chatOwnersViaAPI(t)
	doReq := func(method, path, locale string) (*http.Response, []byte) {
		t.Helper()
		req, err := http.NewRequest(method, h.srv.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if locale != "" {
			req.Header.Set("Accept-Language", locale)
		}
		resp, err := h.srv.Client().Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp, body
	}

	for locale, reason := range map[string]string{
		"pt-BR": "a integração com a IA não está disponível neste servidor",
		"en":    "the AI integration is not available on this server",
		"es":    "la integración con la IA no está disponible en este servidor",
	} {
		// O servidor de teste não tem o cliente da AI: o teste do provedor é
		// a falha da AI mais simples de provocar.
		resp, body := doReq(http.MethodPost, "/api/ai/test", locale)
		var failure ai.AIError
		_ = json.Unmarshal(body, &failure)
		if resp.StatusCode != http.StatusBadGateway || failure.Error != reason || failure.Kind != ai.AIErrorUpstream {
			t.Errorf("%s: a falha da IA = %d %s, quer 502 %q (tipo upstream)", locale, resp.StatusCode, body, reason)
		}
		if got := resp.Header.Get("Content-Type"); got != "application/json; charset=utf-8" {
			t.Errorf("%s: Content-Type da falha da IA = %q", locale, got)
		}
		if got := resp.Header.Get("Content-Language"); got != locale {
			t.Errorf("%s: Content-Language da falha da IA = %q", locale, got)
		}
		if got := resp.Header.Values("Vary"); !slices.Contains(got, "Accept-Language") {
			t.Errorf("%s: Vary da falha da IA = %q, quer Accept-Language entre eles", locale, got)
		}
	}

	for name, path := range map[string]string{"serviço": svcPath, "mock": mockPath} {
		resp, body := doReq(http.MethodDelete, path, "")
		if resp.StatusCode != http.StatusNoContent || len(body) != 0 {
			t.Errorf("apagar a conversa do %s = %d %q, quer 204 sem corpo", name, resp.StatusCode, body)
		}
		if got := resp.Header.Get("Content-Type"); got != "" {
			t.Errorf("apagar a conversa do %s: Content-Type = %q, quer nenhum", name, got)
		}
	}
}

// O corpo da prévia e da geração é lido inteiro, até o teto: o valor que
// fecha logo no começo, seguido de enchimento para além dos 5 MiB, é o 413 —
// e não a resposta de quem só decodificasse o primeiro valor. Com o
// enchimento até o teto exato, o pedido vale.
func TestAIGenerationReadsFullBody(t *testing.T) {
	c := newProvidersScenario(t)
	col, req := c.collection("")
	value := `{"prompt":"CRUD","requestIds":["` + req + `"]}`
	headers := map[string]string{middleware.TokenHeader: c.token, "Accept-Language": "pt-BR"}
	const limit = 5 << 20
	for _, route := range []string{"/mocks/generate/preview", "/mocks/generate"} {
		code, raw := c.rawHTTPRequestBytes(http.MethodPost, "/api/collections/"+col+route, []byte(value+strings.Repeat(" ", limit-len(value))), headers)
		if code != http.StatusOK {
			t.Errorf("%s com enchimento até o teto = %d %.200s, quer 200", route, code, raw)
		}
		code, raw = c.rawHTTPRequestBytes(http.MethodPost, "/api/collections/"+col+route, []byte(value+strings.Repeat(" ", limit+1-len(value))), headers)
		if want := `{"error":"o corpo passa do limite de 5 MiB"}`; code != http.StatusRequestEntityTooLarge || strings.TrimSpace(string(raw)) != want {
			t.Errorf("%s com enchimento um byte além do teto = %d %.200s, quer 413 %s", route, code, raw, want)
		}
	}
	// Só os dois pedidos que cabiam chegaram a um provedor: a prévia não
	// gera, e a geração gerou uma vez.
	if n := len(slices.DeleteFunc(c.providers[ai.AIProviderAnthropic].methods(), func(m string) bool { return m != "Generate" })); n != 1 {
		t.Errorf("o provedor recebeu %d gerações, quer 1", n)
	}
}

// rawAIResponse manda uma geração com o token do cenário e devolve o
// status, o Content-Type e o corpo da resposta.
func rawAIResponse(t *testing.T, c *providersScenario, path string, body any) (int, string, string) {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	r, err := http.NewRequest(http.MethodPost, c.srv.URL+path, bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set(middleware.TokenHeader, c.token)
	r.Header.Set("Accept-Language", "pt-BR")
	resp, err := c.srv.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, resp.Header.Get("Content-Type"), string(data)
}

// A saída do provedor que não se deixa ler vai sempre pelo fluxo, no evento
// error, mesmo que o provedor não tenha dado sinal de progresso nenhum — a
// geração já aconteceu, e gastou —: o fluxo abre para ele, e a resposta é o
// 200 de text/event-stream, nunca a recusa em JSON com o 502 do tipo. A falha
// do provedor nas mesmas condições, essa sim, é a recusa em JSON.
func TestAIUnreadableOutputStreamsEvenWithoutProgress(t *testing.T) {
	c := newProvidersScenario(t)
	col, req := c.collection("")
	path := "/api/collections/" + col + "/mocks/generate"
	payload := map[string]any{"prompt": "CRUD", "requestIds": []string{req}}
	provider := c.providers[ai.AIProviderAnthropic]
	respond := func(gen func(cfg ai.AIProviderSettings) (llm.GenerateResult, error)) {
		provider.mu.Lock()
		provider.generate = func(_ context.Context, cfg ai.AIProviderSettings, _ llm.GenerateRequest, _ func(llm.Progress)) (llm.GenerateResult, error) {
			return gen(cfg)
		}
		provider.mu.Unlock()
	}

	respond(func(cfg ai.AIProviderSettings) (llm.GenerateResult, error) {
		return llm.GenerateResult{Text: "isto não é JSON", Model: cfg.Model}, nil
	})
	code, contentType, body := rawAIResponse(t, c, path, payload)
	events := readSSEStream(t, body)
	if code != http.StatusOK || contentType != "text/event-stream" || len(events) != 1 || events[0].name != ai.MockGenerationEventError ||
		!strings.Contains(events[0].data, `"kind":"upstream"`) {
		t.Errorf("a saída que não se lê, sem progresso = %d %q %s; quer 200, em fluxo, com um evento error de tipo upstream", code, contentType, body)
	}

	respond(func(ai.AIProviderSettings) (llm.GenerateResult, error) {
		return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorAuth, Err: errors.New("a chave foi recusada")}
	})
	code, contentType, body = rawAIResponse(t, c, path, payload)
	if want := `{"error":"a chave foi recusada","kind":"auth"}`; code != http.StatusBadGateway || !strings.HasPrefix(contentType, "application/json") || strings.TrimSpace(body) != want {
		t.Errorf("a falha do provedor, sem progresso = %d %q %s; quer 502, em JSON, %s", code, contentType, body, want)
	}
}

// Quem pediu a geração e desistiu antes de qualquer sinal de progresso não tem
// a quem responder: a geração é cancelada no provedor, e o servidor não a
// registra como falha — a desistência não é um 500, e não vai ao log.
func TestAIAbandonedGenerationBeforeStreamIsNotServerError(t *testing.T) {
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatalf("abrir store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	var log safeBuffer
	// A geração avisa que chegou ao provedor e fica parada até quem pediu
	// desistir; sem desistência, devolve um rascunho depois de um prazo.
	arrived, canceled := make(chan struct{}), make(chan struct{})
	provider := &testProvider{id: ai.AIProviderAnthropic}
	provider.generate = func(ctx context.Context, cfg ai.AIProviderSettings, _ llm.GenerateRequest, _ func(llm.Progress)) (llm.GenerateResult, error) {
		close(arrived)
		select {
		case <-ctx.Done():
			close(canceled)
			return llm.GenerateResult{}, ctx.Err()
		case <-time.After(20 * time.Second):
			return llm.GenerateResult{Text: `{"mocks":[],"state":"","notes":""}`, Model: cfg.Model}, nil
		}
	}
	app := New(Config{}, Deps{Repository: st, AI: llm.NewRouter(map[string]llm.Provider{ai.AIProviderAnthropic: provider})},
		slog.New(slog.NewTextHandler(&log, nil)))
	srv := httptest.NewServer(app.Handler())
	closeSrv := sync.OnceFunc(srv.Close)
	t.Cleanup(closeSrv)
	h := &harness{t: t, srv: srv}
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "Eco", "method": "GET", "url": "/eco"})

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	b, _ := json.Marshal(map[string]any{"prompt": "CRUD", "requestIds": []string{req}})
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/api/collections/"+col+"/mocks/generate", bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	done := make(chan error, 1)
	go func() {
		resp, err := srv.Client().Do(httpReq)
		if err == nil {
			_ = resp.Body.Close()
		}
		done <- err
	}()
	select {
	case <-arrived:
	case err := <-done:
		t.Fatalf("a geração terminou sem chegar ao provedor: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("a geração não chegou ao provedor")
	}
	cancel()
	select {
	case <-canceled:
	case <-time.After(10 * time.Second):
		t.Fatal("a desistência não chegou ao provedor")
	}
	if err := <-done; err == nil {
		t.Error("o pedido de quem desistiu terminou com resposta")
	}
	// Close o servidor espera o manipulador da geração acabar: o que ele
	// tinha a registrar já está no log.
	closeSrv()
	for line := range strings.SplitSeq(log.String(), "\n") {
		if strings.Contains(line, "level=ERROR") || strings.Contains(line, "falha ao atender o pedido") || strings.Contains(line, "geração de mocks falhou") {
			t.Errorf("a desistência foi ao log como falha: %s", line)
		}
	}
}

// O prazo de escrita da geração também não fica na conexão quando ela é
// recusada antes de começar — a coleção que não existe, o pedido que não
// monta um contexto, a configuração que mudou — ou quando o provedor a recusa
// sem dar sinal de progresso: a resposta é um JSON comum, e o pedido seguinte
// na mesma conexão keep-alive, depois de o prazo passar, é atendido. (Com o
// fluxo aberto quem confere é TestAIStreamDeadlineDoesNotLeakToConnection.)
func TestAIRejectedGenerationDeadlineDoesNotLeakToConnection(t *testing.T) {
	const streamWriteTimeout = 100 * time.Millisecond
	c := newProvidersScenarioWith(t, func(_ *Deps, tp *tempos) { tp.escritaDaGeracao = streamWriteTimeout })
	col, req := c.collection("")
	provider := c.providers[ai.AIProviderAnthropic]
	provider.mu.Lock()
	provider.generate = func(context.Context, ai.AIProviderSettings, llm.GenerateRequest, func(llm.Progress)) (llm.GenerateResult, error) {
		return llm.GenerateResult{}, &llm.Error{Kind: ai.AIErrorNoCredential, Err: errors.New("grave uma chave de API")}
	}
	provider.mu.Unlock()

	conn, err := net.Dial("tcp", c.srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
	reader := bufio.NewReader(conn)
	doReq := func(method, path string, body any) (int, string, error) {
		t.Helper()
		var b []byte
		if body != nil {
			b, _ = json.Marshal(body)
		}
		r, _ := http.NewRequest(method, c.srv.URL+path, bytes.NewReader(b))
		r.Header.Set(middleware.TokenHeader, c.token)
		r.Header.Set("Content-Type", "application/json")
		if err := r.Write(conn); err != nil {
			t.Fatal(err)
		}
		resp, err := http.ReadResponse(reader, r)
		if err != nil {
			return 0, "", err
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		return resp.StatusCode, string(data), err
	}

	generate := "/api/collections/" + col + "/mocks/generate"
	targets := []string{req}
	rejections := []struct {
		name, path string
		body       map[string]any
		status     int
	}{
		{"a coleção que não existe", "/api/collections/nao-existe/mocks/generate", map[string]any{"prompt": "CRUD", "requestIds": targets}, http.StatusNotFound},
		{"o pedido sem texto", generate, map[string]any{"prompt": "", "requestIds": targets}, http.StatusBadRequest},
		{"a configuração que mudou", generate, map[string]any{"prompt": "CRUD", "requestIds": targets, "provider": "ollama"}, http.StatusConflict},
		{"o provedor que recusa sem dar sinal", generate, map[string]any{"prompt": "CRUD", "requestIds": targets}, http.StatusConflict},
	}
	for _, r := range rejections {
		code, body, err := doReq(http.MethodPost, r.path, r.body)
		if err != nil || code != r.status || strings.Contains(body, "event:") {
			t.Fatalf("%s = %d %s (%v), quer %d em JSON", r.name, code, body, err, r.status)
		}
		// O prazo que o manipulador pudesse ter deixado já passou; a conexão
		// continua boa.
		time.Sleep(3 * streamWriteTimeout)
		code, body, err = doReq(http.MethodGet, "/api/ai", nil)
		if err != nil || code != http.StatusOK || !strings.Contains(body, `"credential"`) {
			t.Fatalf("depois de %s, o pedido seguinte na mesma conexão = %d %s (%v)", r.name, code, body, err)
		}
	}
}

// brokenAIWriter simula um cliente que fechou a conexão: toda escrita falha.
type brokenAIWriter struct{ header http.Header }

func (e *brokenAIWriter) Header() http.Header { return e.header }

func (e *brokenAIWriter) WriteHeader(int) {}

func (e *brokenAIWriter) Flush() {}

func (e *brokenAIWriter) SetWriteDeadline(time.Time) error { return nil }

func (e *brokenAIWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

// Um evento de progresso que não pôde ser escrito cancela a geração no
// provedor, em vez de ela seguir gastando para ninguém: o contexto que o
// provedor recebeu cai assim que a escrita falha, sem esperar a geração
// acabar nem o servidor HTTP notar a conexão fechada.
func TestAIWriteFailureCancelsGenerationAtProvider(t *testing.T) {
	c := newProvidersScenario(t)
	col, req := c.collection("")
	canceled := make(chan struct{})
	provider := c.providers[ai.AIProviderAnthropic]
	provider.mu.Lock()
	provider.generate = func(ctx context.Context, cfg ai.AIProviderSettings, _ llm.GenerateRequest, progress func(llm.Progress)) (llm.GenerateResult, error) {
		progress(llm.Progress{Stage: ai.MockGenerationSending})
		select {
		case <-ctx.Done():
			close(canceled)
			return llm.GenerateResult{}, ctx.Err()
		case <-time.After(5 * time.Second):
			return llm.GenerateResult{Text: `{"mocks":[],"state":"","notes":""}`, Model: cfg.Model}, nil
		}
	}
	provider.mu.Unlock()

	b, _ := json.Marshal(map[string]any{"prompt": "CRUD", "requestIds": []string{req}})
	r := httptest.NewRequest(http.MethodPost, "/api/collections/"+col+"/mocks/generate", bytes.NewReader(b))
	r.Host = "127.0.0.1"
	r.RemoteAddr = "127.0.0.1:50000"
	r.Header.Set(middleware.TokenHeader, c.token)
	r.Header.Set("Content-Type", "application/json")
	c.server.Handler().ServeHTTP(&brokenAIWriter{header: http.Header{}}, r)
	select {
	case <-canceled:
	default:
		t.Error("a escrita do evento de progresso falhou, e a geração seguiu no provedor até o fim")
	}
}
