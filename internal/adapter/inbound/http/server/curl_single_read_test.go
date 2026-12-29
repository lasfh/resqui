package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	svccodegen "github.com/lasfh/resqui/internal/application/codegen"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/execution"
)

// A exportação para cURL lê a requisição UMA vez, antes do corpo — é a busca
// que dá o 404 —, e é da que leu que sai o comando. O que outro pedido fizer
// com a requisição enquanto o corpo ainda está chegando não é relido: a que
// foi apagada nesse meio-tempo é exportada mesmo assim, e a que foi alterada
// sai como era.
func TestCurlUsesRequestReadBeforeBody(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{
		"name":      "Demo",
		"variables": []map[string]any{{"key": "host", "value": "https://api.exemplo.com", "enabled": true}},
	})
	createReq := func() string {
		return h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "lida antes", "method": "GET", "url": "{{host}}/antes"})
	}
	// check exige o comando de uma exportação para a URL dada.
	check := func(t *testing.T, code int, raw []byte, url string) {
		t.Helper()
		var out dto.CurlExport
		if err := json.Unmarshal(raw, &out); err != nil || code != http.StatusOK || !strings.HasPrefix(out.Command, "curl '"+url+"'") {
			t.Errorf("exportação = %d %s (%v), quer 200 com o comando de %s", code, raw, err, url)
		}
	}

	t.Run("apagada enquanto o corpo chegava", func(t *testing.T) {
		req := createReq()
		export := h.startRun("/api/requests/"+req+"/curl", `{}`)
		if code := h.do(http.MethodDelete, "/api/requests/"+req, nil, nil); code != http.StatusNoContent {
			t.Fatalf("DELETE = %d", code)
		}
		code, raw := export.terminar(t)
		check(t, code, raw, "https://api.exemplo.com/antes")
	})

	t.Run("alterada enquanto o corpo chegava", func(t *testing.T) {
		req := createReq()
		export := h.startRun("/api/requests/"+req+"/curl", `{}`)
		if code := h.do(http.MethodPut, "/api/requests/"+req, map[string]any{"name": "alterada", "url": "{{host}}/depois"}, nil); code != http.StatusOK {
			t.Fatalf("PUT = %d", code)
		}
		code, raw := export.terminar(t)
		check(t, code, raw, "https://api.exemplo.com/antes")
		// A exportação seguinte, essa sim, lê a alterada.
		code, raw = h.rawHTTPRequestBytes(http.MethodPost, "/api/requests/"+req+"/curl", []byte(`{}`), nil)
		check(t, code, raw, "https://api.exemplo.com/depois")
	})

	t.Run("o rascunho sai com a identidade lida antes do corpo", func(t *testing.T) {
		req := createReq()
		// A variável do rascunho só se resolve pela coleção da requisição
		// salva: é dela que o rascunho herda o lugar.
		export := h.startRun("/api/requests/"+req+"/curl", `{"request":{"name":"rascunho","method":"GET","url":"{{host}}/rascunho"}}`)
		if code := h.do(http.MethodDelete, "/api/requests/"+req, nil, nil); code != http.StatusNoContent {
			t.Fatalf("DELETE = %d", code)
		}
		code, raw := export.terminar(t)
		check(t, code, raw, "https://api.exemplo.com/rascunho")
	})
}

// A ordem das recusas da geração de código e da exportação para cURL, com o
// texto de cada uma. No cURL, a requisição que não existe é 404 antes de o
// corpo ser lido — malformado ou grande demais, ele nem é conferido —; depois
// vêm o corpo, as opções, o ambiente e os arquivos do corpo da requisição. No
// código, o alvo vem antes de qualquer leitura do banco; depois a requisição,
// o ambiente, os arquivos e, por último, o que o gerador recusa.
func TestCodegenAndCurlRejectInOrder(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	other := h.mustCreate("/api/collections", map[string]any{"name": "Outra"})
	otherEnv := h.mustCreate("/api/collections/"+other+"/environments", map[string]any{"name": "da outra"})
	const missingFile = "0123456789abcdef0123456789abcdef"
	withoutFile := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "com arquivo", "method": "POST", "url": "https://api.exemplo.com",
		"body": map[string]any{"mode": "binary", "fileId": missingFile},
	})
	getWithBody := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "g", "method": "GET", "url": "https://api.exemplo.com", "body": map[string]any{"mode": "raw", "raw": "corpo"},
	})
	oversized := `{"environmentId":"` + strings.Repeat("a", handler.MaxRequestBody) + `"}`
	curl := func(id string) string { return "/api/requests/" + id + "/curl" }

	cases := []struct {
		name   string
		path   string
		body   string
		status int
		errMsg string
	}{
		{"cURL: a que não existe, com corpo malformado", curl("nao-existe"), `{"request":`, http.StatusNotFound, "buscar requisição: não encontrado"},
		{"cURL: a que não existe, com corpo grande demais", curl("nao-existe"), oversized, http.StatusNotFound, "buscar requisição: não encontrado"},
		{"cURL: corpo malformado", curl(withoutFile), `{"request":`, http.StatusBadRequest, "corpo inválido: unexpected EOF"},
		{"cURL: corpo grande demais", curl(withoutFile), oversized, http.StatusRequestEntityTooLarge, "o corpo passa do limite de 5 MiB"},
		{
			"cURL: as opções antes do ambiente", curl(withoutFile), `{"options":{"prazo":1},"environmentId":"nao-existe"}`,
			http.StatusBadRequest, `opções inválidas: json: unknown field "prazo"`,
		},
		{
			"cURL: o ambiente que não existe antes dos arquivos", curl(withoutFile), `{"environmentId":"nao-existe"}`,
			http.StatusNotFound, "buscar ambiente: não encontrado",
		},
		{
			"cURL: o ambiente de outra coleção antes dos arquivos", curl(withoutFile), `{"environmentId":"` + otherEnv + `"}`,
			http.StatusBadRequest, "o ambiente informado é de outra coleção",
		},
		{"cURL: os arquivos do corpo por último", curl(withoutFile), `{}`, http.StatusNotFound, "carregar os arquivos do corpo: não encontrado"},

		{"código: sem corpo", "/api/codegen", ``, http.StatusBadRequest, "corpo inválido: EOF"},
		{"código: corpo grande demais", "/api/codegen", oversized, http.StatusRequestEntityTooLarge, "o corpo passa do limite de 5 MiB"},
		{
			"código: o alvo antes da requisição", "/api/codegen", `{"target":"cobol","requestId":"nao-existe","environmentId":"nao-existe"}`,
			http.StatusBadRequest, `alvo de geração de código desconhecido: "cobol"`,
		},
		{
			"código: o alvo comprido é cortado na mensagem", "/api/codegen", `{"target":"` + strings.Repeat("á", 50) + `"}`,
			http.StatusBadRequest, `alvo de geração de código desconhecido: "` + strings.Repeat("á", 40) + `…"`,
		},
		{
			"código: sem requisição nem rascunho", "/api/codegen", `{"target":"curl","environmentId":"nao-existe"}`,
			http.StatusBadRequest, "informe a requisição: requestId ou draft",
		},
		{
			"código: a requisição antes do ambiente", "/api/codegen", `{"target":"curl","requestId":"nao-existe","environmentId":"nao-existe"}`,
			http.StatusNotFound, "buscar requisição: não encontrado",
		},
		{
			"código: o ambiente antes dos arquivos", "/api/codegen", `{"target":"curl","requestId":"` + withoutFile + `","environmentId":"` + otherEnv + `"}`,
			http.StatusBadRequest, "o ambiente informado é de outra coleção",
		},
		{
			"código: os arquivos antes do gerador", "/api/codegen", `{"target":"curl","requestId":"` + withoutFile + `","options":{"shell":"fish"}}`,
			http.StatusNotFound, "carregar os arquivos do corpo: não encontrado",
		},
		{
			"código: o shell que o gerador não conhece", "/api/codegen", `{"target":"curl","requestId":"` + getWithBody + `","options":{"shell":"fish"}}`,
			http.StatusBadRequest, `gerar código: shell desconhecido: "fish"`,
		},
		{
			"código: o alvo que não escreve a requisição", "/api/codegen", `{"target":"java-okhttp","requestId":"` + getWithBody + `"}`,
			http.StatusUnprocessableEntity, "gerar código: o alvo não consegue escrever esta requisição: o OkHttp não envia corpo em GET",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, raw := h.rawHTTPRequestBytes(http.MethodPost, tc.path, []byte(tc.body), nil)
			var failure map[string]string
			_ = json.Unmarshal(raw, &failure)
			if code != tc.status || failure["error"] != tc.errMsg {
				t.Errorf("resposta = %d %.200s\nquer %d %q", code, raw, tc.status, tc.errMsg)
			}
		})
	}
	// Gerar código não executa: nada foi para o histórico.
	if raw := strings.TrimSpace(string(h.cru(http.MethodGet, "/api/history"))); raw != "[]" {
		t.Errorf("histórico depois das recusas = %s, quer []", raw)
	}
}

// Na exportação para cURL o corpo é opcional, e só é lido o que declara o
// tamanho: o que chega em pedaços (sem Content-Length) vale como ausente — o
// ambiente que ele traz não é usado, e nem o corpo malformado é recusado. A
// geração de código lê o corpo que vier.
func TestCurlOnlyReadsBodyWithContentLength(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{
		"name":      "Demo",
		"variables": []map[string]any{{"key": "host", "value": "https://da-colecao.exemplo.com", "enabled": true}},
	})
	env := h.mustCreate("/api/collections/"+col+"/environments", map[string]any{
		"name":      "local",
		"variables": []map[string]any{{"key": "host", "value": "https://do-ambiente.exemplo.com", "enabled": true}},
	})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "salva", "method": "GET", "url": "{{host}}/x"})
	withEnv := `{"environmentId":"` + env + `"}`

	// send manda o corpo declarando o tamanho, ou em pedaços.
	send := func(t *testing.T, path, body string, chunked bool) (int, []byte) {
		t.Helper()
		var reader io.Reader = strings.NewReader(body)
		if chunked {
			// Um leitor que o cliente não conhece: ele não sabe o tamanho,
			// e manda em pedaços.
			reader = io.MultiReader(reader)
		}
		r, err := http.NewRequest(http.MethodPost, h.srv.URL+path, reader)
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		resp, err := h.srv.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(resp.Body)
		return resp.StatusCode, buf.Bytes()
	}

	cases := []struct {
		name    string
		path    string
		body    string
		chunked bool
		status  int
		target  string // o host do comando ou do código; vazio é nenhum
	}{
		{"o cURL, com o tamanho: usa o ambiente do corpo", "/api/requests/" + req + "/curl", withEnv, false, http.StatusOK, "https://do-ambiente.exemplo.com/x"},
		{"o cURL, em pedaços: o corpo vale como ausente", "/api/requests/" + req + "/curl", withEnv, true, http.StatusOK, "https://da-colecao.exemplo.com/x"},
		{"o cURL, malformado e em pedaços: exporta a salva", "/api/requests/" + req + "/curl", `{"request":`, true, http.StatusOK, "https://da-colecao.exemplo.com/x"},
		{"o cURL, malformado com o tamanho: recusa", "/api/requests/" + req + "/curl", `{"request":`, false, http.StatusBadRequest, ""},
		{
			"o código, em pedaços: lê o que veio", "/api/codegen", `{"target":"curl","requestId":"` + req + `","environmentId":"` + env + `"}`, true,
			http.StatusOK, "https://do-ambiente.exemplo.com/x",
		},
		{"o código, malformado e em pedaços: recusa", "/api/codegen", `{"target":`, true, http.StatusBadRequest, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, raw := send(t, tc.path, tc.body, tc.chunked)
			if code != tc.status {
				t.Fatalf("resposta = %d %.200s, quer %d", code, raw, tc.status)
			}
			if tc.target == "" {
				return
			}
			// O comando do cURL e o código do alvo curl são o mesmo texto.
			var out struct {
				Command string `json:"command"`
				Code    string `json:"code"`
			}
			if err := json.Unmarshal(raw, &out); err != nil || !strings.HasPrefix(out.Command+out.Code, "curl '"+tc.target+"'") {
				t.Errorf("resposta = %s (%v), quer o comando de %s", raw, err, tc.target)
			}
		})
	}
}

// Os cookies guardados entram no código e no comando do cURL também quando a
// URL da requisição começa por uma variável — o caso de quase toda requisição
// salva —: o jar é consultado pela URL já resolvida, a que o envio usaria, e
// não pelo texto que está escrito na requisição.
func TestCodegenAndCurlIncludeJarCookiesWithVariableURL(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "sessao", Value: "abc", Path: "/"})
	}))
	defer target.Close()

	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{
		"name":      "Demo",
		"variables": []map[string]any{{"key": "host", "value": target.URL, "enabled": true}},
		"options":   map[string]any{"timeoutSeconds": 30, "followRedirects": true, "cookieJar": true},
	})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "login", "method": "GET", "url": "{{host}}/login"})
	// A execução é que guarda o cookie no jar da coleção.
	var resp execution.Response
	if code := h.do(http.MethodPost, "/api/requests/"+req+"/run", nil, &resp); code != http.StatusOK || resp.Status != http.StatusOK {
		t.Fatalf("execução = %d, com a resposta %d %s", code, resp.Status, resp.Error)
	}

	var codeRes dto.CodegenResult
	if code := h.do(http.MethodPost, "/api/codegen", map[string]any{"target": "curl", "requestId": req}, &codeRes); code != http.StatusOK {
		t.Fatalf("código = %d", code)
	}
	var cmdRes dto.CurlExport
	if code := h.do(http.MethodPost, "/api/requests/"+req+"/curl", map[string]any{}, &cmdRes); code != http.StatusOK {
		t.Fatalf("cURL = %d", code)
	}
	for label, text := range map[string]string{"o código": codeRes.Code, "o comando do cURL": cmdRes.Command} {
		if !strings.HasPrefix(text, "curl '"+target.URL+"/login'") || !strings.Contains(text, "--header 'Cookie: sessao=abc'") {
			t.Errorf("%s deveria ir para a URL resolvida e levar o cookie guardado:\n%s", label, text)
		}
	}
}

// O aviso do OAuth 2.0 sem token é de quem usa essa autenticação: a requisição
// que herda a da coleção o recebe, e a que diz não ter autenticação nenhuma
// (none) não herda — nem a credencial, nem o aviso —, como a que tem a dela.
func TestCodegenAndCurlOnlyWarnOAuth2WhenInherited(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{
		"name": "Demo",
		"auth": map[string]any{"type": "oauth2", "params": map[string]any{
			"grant_type": "client_credentials", "accessTokenUrl": "https://auth.exemplo.com/token",
			"clientId": "id", "clientSecret": "segredo",
		}},
	})
	cases := []struct {
		name  string
		auth  map[string]any
		warns bool
	}{
		{"a que herda", map[string]any{"type": "inherit"}, true},
		{"a que não tem autenticação", map[string]any{"type": "none"}, false},
		{"a que tem a dela", map[string]any{"type": "bearer", "token": "da-requisição"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": tc.name, "method": "GET", "url": "https://api.exemplo.com", "auth": tc.auth})
			var codeRes dto.CodegenResult
			if code := h.do(http.MethodPost, "/api/codegen", map[string]any{"target": "curl", "requestId": req}, &codeRes); code != http.StatusOK {
				t.Fatalf("código = %d", code)
			}
			var cmdRes dto.CurlExport
			if code := h.do(http.MethodPost, "/api/requests/"+req+"/curl", map[string]any{}, &cmdRes); code != http.StatusOK {
				t.Fatalf("cURL = %d", code)
			}
			var want []string
			if tc.warns {
				want = []string{svccodegen.WarnOAuth2WithoutToken}
			}
			for label, warnings := range map[string][]string{"os avisos do código": codeRes.Warnings, "as notas do cURL": cmdRes.Notes} {
				if len(warnings) != len(want) || (len(want) == 1 && warnings[0] != want[0]) {
					t.Errorf("%s = %q, quer %q", label, warnings, want)
				}
			}
			if strings.Contains(codeRes.Code, "segredo") || strings.Contains(cmdRes.Command, "segredo") {
				t.Errorf("o segredo do cliente foi para o código:\n%s\n%s", codeRes.Code, cmdRes.Command)
			}
		})
	}
}
