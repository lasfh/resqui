package server

import (
	"context"
	"encoding/json"
	"fmt"

	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket/wsjson"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/adapter/outbound/format/postman"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/execution"
)

// Confere afirmações do README rodando a API de verdade.

func readmeAdHoc(t *testing.T, a *apiE2E, collectionID string, req map[string]any) execution.Response {
	t.Helper()
	var resp execution.Response
	a.pedirJSON(http.MethodPost, "/api/run", map[string]any{"collectionId": collectionID, "request": req}, http.StatusOK, &resp)
	return resp
}

func TestAuditREADMEClaims(t *testing.T) {
	a := newE2EAPI(t)
	target := newE2ETarget(t)
	var col collection.Collection
	a.pedirJSON(http.MethodPost, "/api/collections", map[string]any{"name": "README", "variables": []map[string]any{
		{"key": "host", "value": strings.TrimPrefix(target.URL, "http://"), "enabled": true},
		{"key": "env", "value": "prod", "enabled": true},
		{"key": "url_prod", "value": "/de-producao", "enabled": true},
		{"key": "a", "value": "{{a}}", "enabled": true},
		{"key": "$guid", "value": "meu-guid", "enabled": true},
		{"key": "vazio", "value": "", "enabled": true},
		{"key": "comBarra", "value": "a/b c", "enabled": true},
	}}, http.StatusCreated, &col)

	// "Variáveis que citam variáveis": `{{ host }}` acha `host`, o marcador
	// mais interno resolve primeiro, e a referência circular para.
	t.Run("{{ host }} com espaços, {{url_{{env}}}} e a = {{a}}", func(t *testing.T) {
		readmeAdHoc(t, a, col.ID, map[string]any{"method": "GET", "url": "http://{{ host }}{{url_{{env}}}}?a={{a}}"})
		p := target.ultimo(t, "/de-producao")
		if p.RawQuery != "a=%7B%7Ba%7D%7D" && p.RawQuery != "a={{a}}" {
			t.Errorf("circular: query %q", p.RawQuery)
		}
	})

	// "Variáveis dinâmicas": a sua `$guid` vence; `$nome` desconhecido fica
	// literal; cada ocorrência de uma dinâmica é um valor novo.
	t.Run("$guid própria vence, $desconhecida fica literal, cada ocorrência é nova", func(t *testing.T) {
		readmeAdHoc(t, a, col.ID, map[string]any{"method": "POST", "url": "http://{{host}}/dinamicas",
			"body": map[string]any{"mode": "raw", "raw": "{{$guid}}|{{$naoExiste}}|{{$randomUUID}}|{{$randomUUID}}"}})
		parts := strings.Split(target.ultimo(t, "/dinamicas").Body, "|")
		if len(parts) != 4 || parts[0] != "meu-guid" || parts[1] != "{{$naoExiste}}" || parts[2] == parts[3] || !padraoUUID.MatchString(parts[2]) {
			t.Errorf("corpo = %q", parts)
		}
	})

	// "Variáveis de caminho": o nome vai até o primeiro `.`, a `/` do valor
	// vira %2F, e sem linha ligada o `:nome` segue literal.
	t.Run("/arquivos/:nome.json, / vira %2F, sem linha fica literal", func(t *testing.T) {
		readmeAdHoc(t, a, col.ID, map[string]any{"method": "GET", "url": "http://{{host}}/arquivos/:nome.json/:outro",
			"pathVariables": []map[string]any{
				{"key": "nome", "value": "{{comBarra}}", "enabled": true},
				{"key": "outro", "value": "x", "enabled": false},
			}})
		p := target.ultimo(t, "/arquivos/a%2Fb%20c.json/:outro")
		if p.Method != http.MethodGet {
			t.Errorf("caminho enviado = %q", p.Path)
		}
	})

	// "Executando uma requisição": sem Accept vai */*, sem User-Agent vai
	// resqui/<versão>, e um header que resolveu para vazio recebe o padrão.
	t.Run("Accept */* e User-Agent padrão, também no lugar de header vazio", func(t *testing.T) {
		readmeAdHoc(t, a, col.ID, map[string]any{"method": "GET", "url": "http://{{host}}/padroes"})
		readmeAdHoc(t, a, col.ID, map[string]any{"method": "GET", "url": "http://{{host}}/padroes-vazios",
			"headers": []map[string]any{{"key": "Accept", "value": "{{vazio}}", "enabled": true}, {"key": "User-Agent", "value": "{{vazio}}", "enabled": true}}})
		for _, c := range []string{"/padroes", "/padroes-vazios"} {
			p := target.ultimo(t, c)
			if len(p.Headers["Accept"]) != 1 || p.Headers["Accept"][0] != "*/*" ||
				len(p.Headers["User-Agent"]) != 1 || !strings.HasPrefix(p.Headers["User-Agent"][0], "resqui") {
				t.Errorf("%s: Accept %q, User-Agent %q", c, p.Headers["Accept"], p.Headers["User-Agent"])
			}
		}
	})

	// "Autenticação": a credencial só vai para a origem da primeira
	// requisição; num redirecionamento para outro host, nem o Authorization
	// nem uma API key em header próprio vão junto.
	t.Run("credencial não segue redirecionamento para outro host", func(t *testing.T) {
		other := newE2ETarget(t)
		// 127.0.0.1 → localhost: outro host, mesmo computador.
		dest := strings.Replace(other.URL, "127.0.0.1", "localhost", 1)
		redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, dest+"/pousou"+r.URL.Path, http.StatusFound)
		}))
		defer redirect.Close()
		for _, au := range []map[string]any{
			{"type": "bearer", "token": "segredo-bearer-123"},
			{"type": "apikey", "key": "X-Api-Key", "apiValue": "segredo-chave-123", "in": "header"},
			{"type": "basic", "username": "u", "password": "segredo-basic"},
		} {
			readmeAdHoc(t, a, col.ID, map[string]any{"method": "GET", "url": redirect.URL + "/" + au["type"].(string), "auth": au})
			p := other.ultimo(t, "/pousou/"+au["type"].(string))
			if len(p.Headers["Authorization"]) != 0 || len(p.Headers["X-Api-Key"]) != 0 {
				t.Errorf("%s: a credencial foi para outro host: %v", au["type"], p.Headers)
			}
		}
	})

	// "Exportar": o _postman_id sai sempre o mesmo para a mesma coleção.
	t.Run("_postman_id estável entre exportações", func(t *testing.T) {
		ids := []string{}
		for range 2 {
			_, raw, _ := a.chamar(http.MethodGet, "/api/collections/"+col.ID+"/export?format=postman", nil, nil)
			var doc struct {
				Info struct {
					ID string `json:"_postman_id"`
				} `json:"info"`
			}
			if err := json.Unmarshal(raw, &doc); err != nil {
				t.Fatal(err)
			}
			ids = append(ids, doc.Info.ID)
		}
		if ids[0] == "" || ids[0] != ids[1] {
			t.Errorf("_postman_id = %q", ids)
		}
	})

	// "Rodada de coleção": iterações até 100.000, atraso até dez minutos,
	// CSV com cabeçalho de uma coluna só com `;` é erro.
	t.Run("tetos da rodada e CSV com ;", func(t *testing.T) {
		a.pedirJSON(http.MethodPost, "/api/collections/"+col.ID+"/requests", map[string]any{"name": "r", "method": "GET", "url": "http://{{host}}/rodada?v={{v}}"}, http.StatusCreated, nil)
		for _, body := range []map[string]any{
			{"iterations": 100_001},
			{"delayMs": 600_001},
			{"data": map[string]string{"format": "csv", "content": "a;b\n1;2\n"}},
		} {
			b, _ := json.Marshal(body)
			if status, raw, _ := a.chamar(http.MethodPost, "/api/collections/"+col.ID+"/run", b, nil); status != http.StatusBadRequest {
				t.Errorf("%v: %d %s", body, status, raw)
			}
		}
		// E o 0x10 sem aspas continua texto.
		events := runE2E(t, a, col.ID, map[string]any{"data": map[string]string{"format": "csv", "content": "v\n0x10\n"}}, nil)
		if len(events) == 0 || events[len(events)-1].Nome != "done" {
			t.Fatalf("rodada sem done")
		}
		if q := target.ultimo(t, "/rodada").RawQuery; q != "v=0x10" {
			t.Errorf("0x10 do CSV chegou como %q", q)
		}
	})

	// "Do Postman": o tipo secret das globais vira variável secreta, e a
	// mesclagem só marca.
	t.Run("globais do Postman: secret vira secreta e a mesclagem só marca", func(t *testing.T) {
		a.pedirJSON(http.MethodPut, "/api/globals", map[string]any{"variables": []map[string]any{
			{"key": "jaMarcada", "value": "v", "enabled": true, "secret": true}}}, http.StatusOK, nil)
		file := `{"name":"g","_postman_variable_scope":"globals","values":[
			{"key":"nova","value":"segredo-novo","enabled":true,"type":"secret"},
			{"key":"jaMarcada","value":"v2","enabled":true,"type":"default"}]}`
		status, raw, _ := a.chamar(http.MethodPost, "/api/globals/import", []byte(file), nil)
		if status != http.StatusOK {
			t.Fatalf("importar globais = %d %s", status, raw)
		}
		if strings.Contains(string(raw), "secret-not-kept") {
			t.Errorf("o aviso antigo de marca perdida ainda sai: %s", raw)
		}
		var g environment.Globals
		a.pedirJSON(http.MethodGet, "/api/globals", nil, http.StatusOK, &g)
		flags := map[string]bool{}
		for _, v := range g.Variables {
			flags[v.Key] = v.Secret
		}
		if !flags["nova"] || !flags["jaMarcada"] {
			t.Errorf("marcas depois da importação = %v", flags)
		}
	})

	// "Exemplos": até 50 por requisição, corpo até 1 MiB (o que passa é
	// cortado, com aviso).
	t.Run("exemplos: 50 no máximo, corpo cortado em 1 MiB com aviso", func(t *testing.T) {
		var r collection.Request
		a.pedirJSON(http.MethodPost, "/api/collections/"+col.ID+"/requests", map[string]any{"name": "com exemplos", "method": "GET", "url": "http://x"}, http.StatusCreated, &r)
		largeBody := strings.Repeat("y", collection.MaxExampleBodyBytes+10)
		b, _ := json.Marshal(map[string]any{"name": "grande", "status": 200, "body": largeBody})
		status, raw, hdr := a.chamar(http.MethodPost, "/api/requests/"+r.ID+"/examples", b, nil)
		var after collection.Request
		_ = json.Unmarshal(raw, &after)
		var warnings []portable.Warning
		_ = json.Unmarshal([]byte(hdr.Get(handler.WarningsHeader)), &warnings)
		if status != http.StatusCreated || len(after.Examples) != 1 || len(after.Examples[0].Body) > collection.MaxExampleBodyBytes || len(warnings) == 0 {
			t.Errorf("exemplo de 1 MiB + 10: %d, %d exemplos, corpo %d bytes, avisos %v", status, len(after.Examples), len(after.Examples[0].Body), warnings)
		}
		for i := 1; i < collection.MaxExamples; i++ {
			a.pedirJSON(http.MethodPost, "/api/requests/"+r.ID+"/examples", map[string]any{"name": fmt.Sprint(i), "status": 200}, http.StatusCreated, nil)
		}
		if status, _, _ := a.chamar(http.MethodPost, "/api/requests/"+r.ID+"/examples", []byte(`{"name":"51","status":200}`), nil); status != http.StatusUnprocessableEntity {
			t.Errorf("51º exemplo = %d", status)
		}
	})

	// "Importar": coleção v1 do Postman é recusada com a explicação.
	t.Run("coleção v1 do Postman recusada com explicação", func(t *testing.T) {
		v1 := `{"id":"x","name":"antiga","order":["r1"],"requests":[{"id":"r1","name":"r","url":"http://x","method":"GET","collectionId":"x"}]}`
		status, raw, _ := a.chamar(http.MethodPost, "/api/collections/import", []byte(v1), nil)
		if status != http.StatusBadRequest || !strings.Contains(strings.ToLower(string(raw)), "v2.1") {
			t.Errorf("v1 = %d %s", status, raw)
		}
	})

	inHTTP3 := map[string]any{"httpVersion": "http3"}

	// "Opções de execução": o HTTP/3 só existe com https, e um http:// falha
	// na hora, sem os 5 s de espera por um servidor que não responde.
	t.Run("http3 com http:// falha na hora", func(t *testing.T) {
		start := time.Now()
		resp := readmeAdHoc(t, a, col.ID, map[string]any{"method": "GET", "url": "http://{{host}}/em-http3", "options": inHTTP3})
		if want := "o HTTP/3 só funciona com https, e o endereço é " + target.URL; resp.Error != want {
			t.Errorf("erro = %q\nquer  %q", resp.Error, want)
		}
		if d := time.Since(start); d > 2*time.Second {
			t.Errorf("levou %v", d)
		}
		if n := target.quantos("/em-http3"); n != 0 {
			t.Errorf("o alvo recebeu %d pedidos: a versão fixa caiu para outra", n)
		}
	})

	// "Opções de execução": o WebSocket sobe sempre em HTTP/1.1, qualquer que
	// seja a versão escolhida.
	t.Run("http3 com ws:// sobe em HTTP/1.1", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		dest := echoUpstream(t, nil)
		version := collection.HTTPVersion3
		c := a.controle(t, ctx)
		if err := wsjson.Write(ctx, c, dto.WSClientFrame{Type: "start", CollectionID: col.ID, Request: &collection.Request{
			Name: "sala", URL: "ws" + strings.TrimPrefix(dest.URL, "http"),
			Options: collection.RequestOptions{HTTPVersion: &version},
		}}); err != nil {
			t.Fatal(err)
		}
		out := readFrame(t, ctx, c)
		if out.Type != "open" || out.Response == nil || out.Response.Network == nil {
			t.Fatalf("abertura = %+v", out)
		}
		if v := out.Response.Network.HTTPVersion; v != "HTTP/1.1" {
			t.Errorf("o aperto de mão foi em %q", v)
		}
	})

	// "Exportar": o Postman não tem HTTP/3; a requisição sai como automática,
	// e o aviso diz qual foi.
	t.Run("http3 exportado para o Postman vira auto, com aviso", func(t *testing.T) {
		var own collection.Collection
		a.pedirJSON(http.MethodPost, "/api/collections", map[string]any{"name": "Em HTTP/3"}, http.StatusCreated, &own)
		a.pedirJSON(http.MethodPost, "/api/collections/"+own.ID+"/requests", map[string]any{
			"name": "rapida", "method": "GET", "url": "https://x", "options": inHTTP3}, http.StatusCreated, nil)
		status, raw, hdr := a.chamar(http.MethodGet, "/api/collections/"+own.ID+"/export?format=postman", nil, nil)
		var doc struct {
			Item []struct {
				Behavior struct {
					ProtocolVersion string `json:"protocolVersion"`
				} `json:"protocolProfileBehavior"`
			} `json:"item"`
		}
		if err := json.Unmarshal(raw, &doc); status != http.StatusOK || err != nil || len(doc.Item) != 1 {
			t.Fatalf("exportar = %d, %v: %s", status, err, raw)
		}
		if v := doc.Item[0].Behavior.ProtocolVersion; v != "auto" {
			t.Errorf("protocolVersion = %q, quer auto", v)
		}
		var warnings []portable.Warning
		if err := json.Unmarshal([]byte(hdr.Get(handler.WarningsHeader)), &warnings); err != nil {
			t.Fatalf("%s = %q: %v", handler.WarningsHeader, hdr.Get(handler.WarningsHeader), err)
		}
		found := false
		for _, w := range warnings {
			found = found || w.Code == postman.CodeExportHTTPVersion && w.Path == "rapida"
		}
		if !found {
			t.Errorf("faltou o aviso da versão do HTTP: %+v", warnings)
		}
	})

	// "Importar": as duas opções de HTTP/3 do curl fixam a versão, sem aviso.
	t.Run("curl com --http3 e --http3-only fixa http3", func(t *testing.T) {
		for _, opt := range []string{"--http3", "--http3-only"} {
			var out dto.CurlImport
			a.pedirJSON(http.MethodPost, "/api/import/curl", map[string]any{"command": "curl " + opt + " https://x.test"}, http.StatusOK, &out)
			if v := out.Request.Options.HTTPVersion; v == nil || *v != collection.HTTPVersion3 || len(out.Warnings) != 0 {
				t.Errorf("%s: opções %+v, avisos %q", opt, out.Request.Options, out.Warnings)
			}
		}
	})
}

// O token OAuth 2.0 obtido não sai em GET nem em exportação, mas aparece por
// decisão no código gerado (/codegen e /curl) e no retrato do envio (/run e
// histórico), como qualquer header de autenticação.
func TestAuditOAuth2TokenVisibility(t *testing.T) {
	m := montarE2E(t)
	a := m.api
	var folder collection.Folder
	a.pedirJSON(http.MethodGet, "/api/folders/"+m.ids["OAuth2"], nil, http.StatusOK, &folder)
	a.pedirJSON(http.MethodPost, "/api/oauth2/token", map[string]any{"auth": folder.Auth, "collectionId": m.colecao, "environmentId": m.ambiente}, http.StatusOK, nil)

	contains := func(method, route string, body any) bool {
		var b []byte
		if body != nil {
			b, _ = json.Marshal(body)
		}
		status, raw, _ := a.chamar(method, route, b, nil)
		if status/100 != 2 {
			t.Fatalf("%s %s = %d: %s", method, route, status, raw)
		}
		return strings.Contains(string(raw), e2eTokenOAuth)
	}
	req := m.ids["oauth2 herdado"]
	cases := []struct {
		route  string
		method string
		body   any
		want   bool
	}{
		{"/api/requests/" + req, http.MethodGet, nil, false},
		{"/api/folders/" + m.ids["OAuth2"], http.MethodGet, nil, false},
		{"/api/collections/" + m.colecao + "/export?format=postman", http.MethodGet, nil, false},
		{"/api/codegen", http.MethodPost, map[string]any{"target": "curl", "requestId": req, "environmentId": m.ambiente}, true},
		{"/api/requests/" + req + "/curl", http.MethodPost, map[string]any{"environmentId": m.ambiente}, true},
		{"/api/requests/" + req + "/run", http.MethodPost, map[string]any{"environmentId": m.ambiente}, true},
		{"/api/history", http.MethodGet, nil, true},
	}
	for _, c := range cases {
		if got := contains(c.method, c.route, c.body); got != c.want {
			t.Errorf("%s %s traz o token: %v, quer %v", c.method, c.route, got, c.want)
		}
	}
	a.semSegredoNoLog(e2eTokenOAuth)
}
