package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	svccodegen "github.com/lasfh/resqui/internal/application/codegen"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/execution"
)

// A lista dos alvos da geração de código: os dez, com o cURL primeiro, cada um
// com id, rótulo e linguagem.
func TestCodegenListsTargets(t *testing.T) {
	h := newHarness(t)
	var targets []dto.CodegenTarget
	if code := h.do(http.MethodGet, "/api/codegen/targets", nil, &targets); code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if len(targets) != 10 || targets[0] != (dto.CodegenTarget{ID: "curl", Label: "cURL", Language: "shell"}) {
		t.Errorf("alvos = %+v", targets)
	}
	for _, tgt := range targets {
		if tgt.ID == "" || tgt.Label == "" || tgt.Language == "" {
			t.Errorf("alvo incompleto: %+v", tgt)
		}
	}
}

// TestCodegenResolvesLikeSend: o código sai com as heranças, as variáveis do
// ambiente e a autenticação já aplicadas, como o Enviar mandaria.
func TestCodegenResolvesLikeSend(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{
		"name":    "Demo",
		"auth":    map[string]any{"type": "bearer", "token": "{{tok}}"},
		"headers": []map[string]any{{"key": "X-Colecao", "value": "c", "enabled": true}},
	})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "criar", "method": "POST", "url": "{{host}}/users/:id",
		"pathVariables": []map[string]any{{"key": "id", "value": "42", "enabled": true}},
		"body":          map[string]any{"mode": "raw", "rawType": "json", "raw": `{"nome":"Zé"}`},
	})
	env := h.mustCreate("/api/collections/"+col+"/environments", map[string]any{
		"name": "local",
		"variables": []map[string]any{
			{"key": "host", "value": "https://api.exemplo.com", "enabled": true},
			{"key": "tok", "value": "do-ambiente", "enabled": true},
		},
	})

	var out dto.CodegenResult
	code := h.do(http.MethodPost, "/api/codegen", map[string]any{
		"target": "python-requests", "requestId": req, "environmentId": env,
	}, &out)
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if out.Language != "python" {
		t.Errorf("linguagem = %q", out.Language)
	}
	for _, snippet := range []string{"https://api.exemplo.com/users/42", "Bearer do-ambiente", "X-Colecao", "Zé"} {
		if !strings.Contains(out.Code, snippet) {
			t.Errorf("código sem %q:\n%s", snippet, out.Code)
		}
	}

	// O rascunho vale por cima da salva, e o shell escolhido é respeitado.
	code = h.do(http.MethodPost, "/api/codegen", map[string]any{
		"target": "curl", "requestId": req, "environmentId": env,
		"draft":   map[string]any{"name": "criar", "method": "DELETE", "url": "{{host}}/rascunho"},
		"options": map[string]any{"shell": "powershell"},
	}, &out)
	if code != http.StatusOK {
		t.Fatalf("rascunho: status = %d", code)
	}
	if !strings.Contains(out.Code, "curl.exe") || !strings.Contains(out.Code, "/rascunho") ||
		!strings.Contains(out.Code, "DELETE") {
		t.Errorf("rascunho em PowerShell:\n%s", out.Code)
	}
}

// TestCodegenFromUnsavedDraft: uma aba nunca salva gera código
// só pelo draft, com a coleção dele.
func TestCodegenFromUnsavedDraft(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{
		"name":      "Demo",
		"variables": []map[string]any{{"key": "host", "value": "https://c.exemplo.com", "enabled": true}},
	})
	var out dto.CodegenResult
	code := h.do(http.MethodPost, "/api/codegen", map[string]any{
		"target": "http",
		"draft":  map[string]any{"name": "novo", "method": "GET", "url": "{{host}}/x", "collectionId": col},
	}, &out)
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.HasPrefix(out.Code, "GET /x HTTP/1.1") || !strings.Contains(out.Code, "c.exemplo.com") {
		t.Errorf("mensagem HTTP:\n%s", out.Code)
	}
}

// TestCodegenIncludesJarCookies: o retrato do runner não traz os cookies que
// o cliente HTTP acrescenta pelo jar; o código precisa deles, e um cookie
// escrito à mão vence o guardado de mesmo nome.
func TestCodegenIncludesJarCookies(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "sessao", Value: "abc", Path: "/"})
		http.SetCookie(w, &http.Cookie{Name: "tema", Value: "escuro", Path: "/"})
	}))
	defer target.Close()

	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{
		"name":    "Demo",
		"options": map[string]any{"timeoutSeconds": 30, "followRedirects": true, "cookieJar": true},
	})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "login", "method": "GET", "url": target.URL,
		"cookies": []map[string]any{{"key": "tema", "value": "claro", "enabled": true}},
	})
	var resp execution.Response
	h.do(http.MethodPost, "/api/requests/"+req+"/run", nil, &resp)

	var out dto.CodegenResult
	if code := h.do(http.MethodPost, "/api/codegen", map[string]any{"target": "curl", "requestId": req}, &out); code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(out.Code, "Cookie: tema=claro; sessao=abc") {
		t.Errorf("o comando deveria levar o cookie escrito e o guardado:\n%s", out.Code)
	}
}

// TestCodegenWarnsAboutFiles: o corpo leva o nome do arquivo guardado e um
// aviso de que é preciso trocá-lo pelo caminho local.
func TestCodegenWarnsAboutFiles(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	fileID := h.uploadArquivo("dados.bin", "application/octet-stream", "xyz")
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "subir", "method": "PUT", "url": "https://api.exemplo.com/arquivos/1",
		"body": map[string]any{"mode": "binary", "fileId": fileID},
	})
	var out dto.CodegenResult
	if code := h.do(http.MethodPost, "/api/codegen", map[string]any{"target": "curl", "requestId": req}, &out); code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(out.Code, "--data-binary '@dados.bin'") {
		t.Errorf("comando:\n%s", out.Code)
	}
	if len(out.Warnings) != 1 || !strings.Contains(out.Warnings[0], "dados.bin") {
		t.Errorf("avisos = %v", out.Warnings)
	}
}

// As recusas da geração de código, cada uma com o status dela e a frase: o alvo
// e a requisição que faltam ou não existem, o ambiente de outra coleção, o que
// o alvo não sabe escrever (422), a opção e o campo desconhecidos, a URL em
// branco e o HTTP/3 sem TLS.
func TestCodegenRejections(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	getWithBody := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "g", "method": "GET", "url": "https://api.exemplo.com",
		"body": map[string]any{"mode": "raw", "raw": "corpo"},
	})
	withoutURL := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "vazia", "method": "GET", "url": ""})
	http3WithoutTLS := map[string]any{
		"name": "h3", "method": "GET", "url": "http://api.exemplo.com", "collectionId": col,
		"options": map[string]any{"httpVersion": "http3"},
	}
	other := h.mustCreate("/api/collections", map[string]any{"name": "Outra"})
	otherEnv := h.mustCreate("/api/collections/"+other+"/environments", map[string]any{"name": "e"})

	cases := []struct {
		name   string
		body   map[string]any
		status int
	}{
		{"alvo desconhecido", map[string]any{"target": "cobol", "requestId": getWithBody}, http.StatusBadRequest},
		{"sem alvo", map[string]any{"requestId": getWithBody}, http.StatusBadRequest},
		{"sem requisição", map[string]any{"target": "curl"}, http.StatusBadRequest},
		{"requisição inexistente", map[string]any{"target": "curl", "requestId": "nada"}, http.StatusNotFound},
		{"ambiente de outra coleção", map[string]any{"target": "curl", "requestId": getWithBody, "environmentId": otherEnv}, http.StatusBadRequest},
		{"o alvo não escreve GET com corpo", map[string]any{"target": "java-okhttp", "requestId": getWithBody}, http.StatusUnprocessableEntity},
		{"shell desconhecido", map[string]any{"target": "curl", "requestId": getWithBody, "options": map[string]any{"shell": "fish"}}, http.StatusBadRequest},
		{"URL em branco", map[string]any{"target": "curl", "requestId": withoutURL}, http.StatusBadRequest},
		{"HTTP/3 sem TLS", map[string]any{"target": "curl", "draft": http3WithoutTLS}, http.StatusBadRequest},
		{"campo desconhecido", map[string]any{"target": "curl", "requestId": getWithBody, "extra": true}, http.StatusBadRequest},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var failure map[string]string
			if code := h.do(http.MethodPost, "/api/codegen", c.body, &failure); code != c.status {
				t.Errorf("status = %d, quer %d (%v)", code, c.status, failure)
			}
			if failure["error"] == "" {
				t.Errorf("a recusa deveria trazer a frase: %v", failure)
			}
		})
	}
}

// TestCodegenPinsHTTP3: a versão escolhida nas opções da coleção atravessa a
// resolução das opções e chega ao gerador, que a fixa sem queda para outra.
func TestCodegenPinsHTTP3(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{
		"name":    "Demo",
		"options": map[string]any{"httpVersion": "http3"},
	})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "r", "method": "GET", "url": "https://api.exemplo.com",
	})
	var out dto.CodegenResult
	if code := h.do(http.MethodPost, "/api/codegen", map[string]any{"target": "curl", "requestId": req}, &out); code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(out.Code, "--http3-only") {
		t.Errorf("o comando deveria fixar o HTTP/3:\n%s", out.Code)
	}
}

// TestCodegenOAuth2WithoutTokenWarns: o token de OAuth 2.0 é buscado no envio, e
// gerar código não sai buscando um; o código vem sem ele, com o aviso.
func TestCodegenOAuth2WithoutTokenWarns(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{
		"name": "Demo",
		"auth": map[string]any{"type": "oauth2", "params": map[string]any{
			"grant_type": "client_credentials", "accessTokenUrl": "https://auth.exemplo.com/token",
			"clientId": "id", "clientSecret": "segredo",
		}},
	})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "r", "url": "https://api.exemplo.com"})
	var out dto.CodegenResult
	var failure map[string]any
	code := h.do(http.MethodPost, "/api/codegen", map[string]any{"target": "curl", "requestId": req}, &failure)
	if code != http.StatusOK {
		t.Fatalf("status = %d: %v", code, failure)
	}
	h.do(http.MethodPost, "/api/codegen", map[string]any{"target": "curl", "requestId": req}, &out)
	if strings.Contains(out.Code, "Authorization") || strings.Contains(out.Code, "segredo") {
		t.Errorf("sem token, nada de Authorization nem de segredo no código:\n%s", out.Code)
	}
	if len(out.Warnings) != 1 || out.Warnings[0] != svccodegen.WarnOAuth2WithoutToken {
		t.Errorf("avisos = %v", out.Warnings)
	}
}

// Depois de obtido, o token OAuth 2.0 fica guardado, e a geração seguinte o
// usa: o código sai com o Authorization, sem aviso e sem nova ida ao servidor
// de autorização.
func TestCodegenOAuth2UsesCachedToken(t *testing.T) {
	var calls atomic.Int32
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"tk-guardado-123","token_type":"Bearer","expires_in":3600}`))
	}))
	t.Cleanup(issuer.Close)

	h := newHarness(t)
	auth := map[string]any{"type": "oauth2", "params": map[string]any{
		"grant_type": "client_credentials", "accessTokenUrl": issuer.URL + "/token",
		"clientId": "id", "clientSecret": "segredo", "addTokenTo": "header",
	}}
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo", "auth": auth})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "r", "url": "https://api.exemplo.com"})

	var failure map[string]any
	if code := h.do(http.MethodPost, "/api/oauth2/token", map[string]any{"auth": auth, "collectionId": col}, &failure); code != http.StatusOK {
		t.Fatalf("obter token = %d: %v", code, failure)
	}
	var out dto.CodegenResult
	if code := h.do(http.MethodPost, "/api/codegen", map[string]any{"target": "curl", "requestId": req}, &out); code != http.StatusOK {
		t.Fatalf("codegen = %d", code)
	}
	if !strings.Contains(out.Code, "Bearer tk-guardado-123") {
		t.Errorf("o código deveria sair com o token guardado:\n%s", out.Code)
	}
	if len(out.Warnings) != 0 {
		t.Errorf("com token guardado não há aviso: %v", out.Warnings)
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("pedidos ao servidor de autorização = %d, quer só o de obter", n)
	}
}
