package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/execution"
)

// A prévia da geração com as últimas respostas recebidas, de um histórico
// gravado de verdade (execuções pela rota /run contra um servidor de teste):
// a seção nova sai com o status, o Content-Type e o corpo limpo, e nada mais
// da execução — nem a URL com token na query, nem o Authorization enviado,
// nem o Set-Cookie e os outros headers recebidos, nem o corpo enviado, nem o
// console, os testes e as variáveis que o script mexeu.
func TestAIPreviewUsesLastResponsesFromHistory(t *testing.T) {
	c := newAIScenario(t, false)
	c.raw(http.MethodPut, "/api/ai/key", map[string]any{"apiKey": fakeAIKey}, nil)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("falha") == "1" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"erro":"produto não achado"}`))
			return
		}
		w.Header().Set("Set-Cookie", "sid=VAZOU-cookie-recebido; Path=/")
		w.Header().Set("X-Interno", "VAZOU-header-recebido")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":1,"nome":"Lâmpada","eco":"VAZOU-segredo-da-variavel",` +
			`"chave":"sk-proj-VAZOU-INVENTADA-abcdefghij1234567890_XYZ","access_token":"VAZOU-pelo-nome"}`))
	}))
	t.Cleanup(target.Close)

	col := c.mustCreate("/api/collections", map[string]any{
		"name": "Loja",
		"variables": []map[string]any{
			{"key": "base", "value": target.URL, "enabled": true},
			{"key": "token", "value": "VAZOU-segredo-da-variavel", "enabled": true, "secret": true},
		},
	})
	req := c.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "Criar produto", "method": "POST", "url": "{{base}}/produtos?api_key=VAZOU-chave-na-url",
		"headers": []map[string]any{{"key": "Authorization", "value": "Bearer VAZOU-header-enviado", "enabled": true}},
		"body":    map[string]any{"mode": "raw", "rawType": "json", "raw": `{"nome":"Lâmpada","senha":"VAZOU-senha-enviada"}`},
		"scripts": map[string]any{"test": `console.log("VAZOU-console");
pm.test("VAZOU-nome-do-teste", function () {});
pm.collectionVariables.set("capturada", "VAZOU-variavel-alterada");`},
	})

	run := func(body map[string]any) execution.Response {
		t.Helper()
		var resp execution.Response
		if code := c.do(http.MethodPost, "/api/requests/"+req+"/run", body, &resp); code != http.StatusOK {
			t.Fatalf("run = %d", code)
		}
		return resp
	}
	if resp := run(nil); resp.Status != http.StatusCreated || len(resp.Console) == 0 {
		t.Fatalf("a execução não rodou como devia: %d, console %v, erro %q", resp.Status, resp.Console, resp.Error)
	}
	// O rascunho da tela (a mesma requisição, com outra URL) grava com o id
	// dela; o de outro método e o que não chegou ao servidor não contam.
	draft := func(method, url string) map[string]any {
		return map[string]any{"request": map[string]any{"name": "Criar produto", "method": method, "url": url,
			"body": map[string]any{"mode": "raw", "rawType": "json", "raw": `{"senha":"VAZOU-senha-enviada"}`}}}
	}
	if resp := run(draft("POST", target.URL+"/produtos?falha=1&api_key=VAZOU-chave-na-url")); resp.Status != http.StatusNotFound {
		t.Fatalf("rascunho = %d", resp.Status)
	}
	run(draft("GET", target.URL+"/produtos?api_key=VAZOU-chave-na-url"))
	if resp := run(draft("POST", "http://127.0.0.1:1/fora-do-ar")); resp.Status != 0 {
		t.Fatalf("a execução sem servidor deu status %d", resp.Status)
	}

	preview := func(enabled bool, locale string) ai.MockGenerationPreview {
		t.Helper()
		body := map[string]any{"prompt": "CRUD de produtos", "requestIds": []string{req}, "includeExampleBodies": true}
		if enabled {
			body["includeLastResponses"] = true
		}
		code, _, raw := c.raw(http.MethodPost, "/api/collections/"+col+"/mocks/generate/preview", body, map[string]string{"Accept-Language": locale})
		var p ai.MockGenerationPreview
		_ = json.Unmarshal([]byte(raw), &p)
		if code != http.StatusOK {
			t.Fatalf("prévia = %d %s", code, raw)
		}
		return p
	}

	p := preview(true, "pt-BR")
	if i := strings.Index(p.Context, "VAZOU"); i >= 0 {
		t.Errorf("a prévia leva segredo: %q", p.Context[max(0, i-80):min(len(p.Context), i+60)])
	}
	for _, excluded := range []string{"127.0.0.1", "Set-Cookie", "X-Interno", "capturada", "console"} {
		if strings.Contains(p.Context, excluded) {
			t.Errorf("a prévia leva %q da execução:\n%s", excluded, p.Context)
		}
	}
	want := "last responses received (from history):\n- 404 Not Found application/json\n```json\n{\"erro\":\"produto não achado\"}\n```\n" +
		"- 201 Created application/json\n```json\n"
	if !strings.Contains(p.Context, want) || !strings.Contains(p.Context, `"nome":"Lâmpada"`) || !strings.Contains(p.Context, `"access_token":"‹oculto›"`) {
		t.Errorf("faltou a seção das respostas recebidas:\n%s", p.Context)
	}
	if warnings := strings.Join(p.Warnings, "\n"); !strings.Contains(warnings, `a requisição "Criar produto" não tem exemplo de resposta salvo: foi usada a última resposta recebida, do histórico`) {
		t.Errorf("avisos = %q", p.Warnings)
	}

	// Desligada (ou ausente, como num cliente antigo): nada do histórico, e o
	// aviso de sempre.
	p = preview(false, "en")
	if strings.Contains(p.Context, "from history") || strings.Contains(p.Context, "Lâmpada") {
		t.Errorf("desligada, a prévia leva o histórico:\n%s", p.Context)
	}
	if warnings := strings.Join(p.Warnings, "\n"); !strings.Contains(warnings, `the request "Criar produto" has no saved response example: the model will infer the shape of the response`) {
		t.Errorf("avisos desligada = %q", p.Warnings)
	}

	// Com exemplo salvo, o exemplo é a fonte, e o histórico não entra.
	c.do(http.MethodPut, "/api/requests/"+req, map[string]any{"name": "Criar produto", "method": "POST", "url": "{{base}}/produtos",
		"examples": []map[string]any{{"name": "criado", "status": 201, "body": `{"origem":"do-exemplo"}`}}}, nil)
	p = preview(true, "pt-BR")
	if strings.Contains(p.Context, "from history") || !strings.Contains(p.Context, "do-exemplo") {
		t.Errorf("com exemplo, a prévia usou o histórico:\n%s", p.Context)
	}

	c.anthropic.mu.Lock()
	calls := c.anthropic.messages + c.anthropic.models
	c.anthropic.mu.Unlock()
	if calls != 0 {
		t.Errorf("a prévia chamou a Anthropic %d vezes", calls)
	}
}

// O que só a execução conhecia — o token de um rascunho no Authorization, a
// sessão que a resposta mandou guardar — não sai pelo eco do servidor num
// campo de nome comum: a coleção salva não sabe desses valores, e só o
// histórico os tem (redact.ResponseSecrets, como o MCP ao mostrar uma
// execução).
func TestAIPreviewRedactsExecutionRevealedSecrets(t *testing.T) {
	c := newAIScenario(t, false)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Set-Cookie", "sessao=VAZOU-sessao-do-cookie-1; Path=/")
		echo := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		_, _ = w.Write([]byte(`{"id":"VAZOU-sessao-do-cookie-1","eco":"` + echo + `","nome":"Lâmpada"}`))
	}))
	t.Cleanup(target.Close)
	col := c.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	req := c.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "Sessão", "method": "POST", "url": target.URL + "/sessoes"})
	draft := map[string]any{"request": map[string]any{"name": "Sessão", "method": "POST", "url": target.URL + "/sessoes",
		"headers": []map[string]any{{"key": "Authorization", "value": "Bearer VAZOU-token-do-rascunho-2", "enabled": true}}}}
	var resp execution.Response
	if code := c.do(http.MethodPost, "/api/requests/"+req+"/run", draft, &resp); code != http.StatusOK || resp.Status != http.StatusOK {
		t.Fatalf("run = %d, status %d, erro %q", code, resp.Status, resp.Error)
	}
	if !strings.Contains(resp.Body, "VAZOU-token-do-rascunho-2") {
		t.Fatalf("o servidor de teste não ecoou o token: %s", resp.Body)
	}

	body := map[string]any{"prompt": "sessões", "requestIds": []string{req}, "includeExampleBodies": true, "includeLastResponses": true}
	code, _, raw := c.raw(http.MethodPost, "/api/collections/"+col+"/mocks/generate/preview", body, nil)
	var p ai.MockGenerationPreview
	_ = json.Unmarshal([]byte(raw), &p)
	if code != http.StatusOK {
		t.Fatalf("prévia = %d %s", code, raw)
	}
	if i := strings.Index(p.Context, "VAZOU"); i >= 0 {
		t.Errorf("a prévia leva o que a execução revelou: %q", p.Context[max(0, i-80):min(len(p.Context), i+60)])
	}
	if !strings.Contains(p.Context, `{"id":"‹oculto›","eco":"‹oculto›","nome":"Lâmpada"}`) {
		t.Errorf("o corpo limpo perdeu a forma:\n%s", p.Context)
	}
}

// A sessão que o jar guardou de um login e mandou no header Cookie de outra
// requisição: ecoada sozinha no corpo, num campo de nome comum, também sai.
// O header leva os cookies juntos (`sessao=…`), e é o valor de cada um que
// tem de ser conhecido.
func TestAIPreviewRedactsCookieJarSession(t *testing.T) {
	c := newAIScenario(t, false)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/login" {
			w.Header().Set("Set-Cookie", "sessao=VAZOU-sessao-do-jar-9; Path=/")
			_, _ = w.Write([]byte(`{"ok":true}`))
			return
		}
		value := ""
		if ck, err := r.Cookie("sessao"); err == nil {
			value = ck.Value
		}
		_, _ = w.Write([]byte(`{"id":"` + value + `","nome":"Lâmpada"}`))
	}))
	t.Cleanup(target.Close)
	col := c.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	login := c.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "Login", "method": "POST", "url": target.URL + "/login"})
	me := c.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "Eu", "method": "GET", "url": target.URL + "/eu"})
	withJar := map[string]any{"options": map[string]any{"cookieJar": true}}
	var resp execution.Response
	c.do(http.MethodPost, "/api/requests/"+login+"/run", withJar, &resp)
	if code := c.do(http.MethodPost, "/api/requests/"+me+"/run", withJar, &resp); code != http.StatusOK || !strings.Contains(resp.Body, "VAZOU-sessao-do-jar-9") {
		t.Fatalf("o jar não mandou a sessão: %d %s", code, resp.Body)
	}

	body := map[string]any{"prompt": "perfil", "requestIds": []string{me}, "includeExampleBodies": true, "includeLastResponses": true}
	code, _, raw := c.raw(http.MethodPost, "/api/collections/"+col+"/mocks/generate/preview", body, nil)
	var p ai.MockGenerationPreview
	_ = json.Unmarshal([]byte(raw), &p)
	if code != http.StatusOK {
		t.Fatalf("prévia = %d %s", code, raw)
	}
	if i := strings.Index(p.Context, "VAZOU"); i >= 0 {
		t.Errorf("a sessão do jar vazou: %q", p.Context[max(0, i-80):min(len(p.Context), i+60)])
	}
	if !strings.Contains(p.Context, `{"id":"‹oculto›","nome":"Lâmpada"}`) {
		t.Errorf("o corpo limpo perdeu a forma:\n%s", p.Context)
	}
}
