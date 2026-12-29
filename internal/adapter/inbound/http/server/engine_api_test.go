package server

import (
	"bufio"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/flow"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Os testes deste arquivo passam pela API inteira com o sandbox de scripts de
// verdade: o que um script faz tem de chegar ao banco, à resposta e ao
// histórico pelo mesmo caminho do botão Enviar.

// harnessComStore é o newHarness com acesso ao banco, para os testes que
// precisam preparar ou conferir o que a API não expõe.
func harnessComStore(t *testing.T) (*harness, *sqlite.Repository) {
	t.Helper()
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatalf("abrir store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	s := New(Config{}, Deps{Repository: st}, slog.New(slog.DiscardHandler))
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return &harness{t: t, srv: srv}, st
}

// valuesOf devolve o valor de cada variável ligada, pela chave.
func valuesOf(vars []shared.KeyValue) map[string]string {
	out := map[string]string{}
	for _, v := range vars {
		if v.Enabled {
			out[v.Key] = v.Value
		}
	}
	return out
}

// A autenticação de pasta chega à rede pela mesma rota de sempre: a requisição
// que herda pega a da pasta, e fora dela continua valendo a da coleção.
func TestFolderAuthIsInheritedByAPI(t *testing.T) {
	var received atomic.Value
	target := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		received.Store(r.Header.Get("Authorization"))
	}))
	defer target.Close()

	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{
		"name": "Demo", "auth": map[string]any{"type": "bearer", "token": "da-colecao"},
	})
	folder := h.mustCreate("/api/collections/"+col+"/folders", map[string]any{
		"name": "admin", "auth": map[string]any{"type": "bearer", "token": "da-pasta"},
	})
	inside := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "dentro", "method": "GET", "url": target.URL, "folderId": folder,
	})
	outside := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "fora", "method": "GET", "url": target.URL,
	})

	var resp execution.Response
	h.do(http.MethodPost, "/api/requests/"+inside+"/run", nil, &resp)
	if received.Load() != "Bearer da-pasta" {
		t.Errorf("dentro da pasta = %v, quer Bearer da-pasta", received.Load())
	}
	h.do(http.MethodPost, "/api/requests/"+outside+"/run", nil, &resp)
	if received.Load() != "Bearer da-colecao" {
		t.Errorf("fora da pasta = %v, quer Bearer da-colecao", received.Load())
	}
}

// O que um script define volta na resposta e fica gravado no escopo certo,
// pela mesma mesclagem em transação do PATCH de variáveis; a próxima
// requisição, sem script nenhum, já enxerga.
func TestScriptSetsVariablePersisted(t *testing.T) {
	var received atomic.Value
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received.Store(r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"token":"tk-da-resposta"}`)
	}))
	defer target.Close()

	h, st := harnessComStore(t)
	col := h.mustCreate("/api/collections", map[string]any{
		"name":      "Demo",
		"variables": []map[string]any{{"key": "versao", "value": "1", "enabled": true}},
	})
	env := h.mustCreate("/api/collections/"+col+"/environments", map[string]any{
		"name": "local",
		"variables": []map[string]any{
			{"key": "outra", "value": "fica", "enabled": true},
			{"key": "velha", "value": "sai", "enabled": true},
		},
	})
	login := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "login", "method": "POST", "url": target.URL,
		"scripts": map[string]any{"test": `
			pm.test('respondeu', () => pm.response.to.have.status(200));
			console.log('olá');
			pm.environment.set('token', pm.response.json().token);
			pm.environment.unset('velha');
			pm.collectionVariables.set('versao', 2);
			pm.globals.set('ultimoStatus', pm.response.code);
		`},
	})
	profile := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "perfil", "method": "GET", "url": target.URL,
		"auth": map[string]any{"type": "bearer", "token": "{{token}}"},
	})

	var resp execution.Response
	if code := h.do(http.MethodPost, "/api/requests/"+login+"/run",
		map[string]any{"environmentId": env}, &resp); code != http.StatusOK {
		t.Fatalf("run = %d", code)
	}
	if len(resp.Tests) != 1 || !resp.Tests[0].Passed || len(resp.Console) != 1 || resp.Console[0].Message != "olá" {
		t.Fatalf("resposta = testes %+v console %+v script %+v", resp.Tests, resp.Console, resp.Script)
	}
	if resp.Script == nil || len(resp.Script.Changes) != 4 {
		t.Fatalf("relato = %+v", resp.Script)
	}
	// O relato nomeia as variáveis, nunca o valor.
	if raw := shared.JSONOr(resp.Script, ""); strings.Contains(raw, "tk-da-resposta") {
		t.Errorf("o valor vazou no relato: %s", raw)
	}

	var envOut environment.Environment
	h.do(http.MethodGet, "/api/environments/"+env, nil, &envOut)
	values := valuesOf(envOut.Variables)
	if values["token"] != "tk-da-resposta" || values["outra"] != "fica" {
		t.Errorf("ambiente = %v", values)
	}
	if _, exists := values["velha"]; exists {
		t.Errorf("unset devia apagar: %v", values)
	}
	var colOut collection.Collection
	h.do(http.MethodGet, "/api/collections/"+col, nil, &colOut)
	if v := valuesOf(colOut.Variables)["versao"]; v != "2" {
		t.Errorf("coleção versao = %q", v)
	}
	if globals, err := st.GetGlobals(t.Context()); err != nil || valuesOf(globals.Variables)["ultimoStatus"] != "200" {
		t.Errorf("globais = %+v, %v", globals, err)
	}

	h.do(http.MethodPost, "/api/requests/"+profile+"/run", map[string]any{"environmentId": env}, &resp)
	if received.Load() != "Bearer tk-da-resposta" {
		t.Errorf("authorization = %v", received.Load())
	}

	// O histórico guarda os testes junto da resposta.
	var hist []*execution.HistoryEntry
	h.do(http.MethodGet, "/api/history", nil, &hist)
	if len(hist) != 2 || len(hist[1].Response.Tests) != 1 {
		t.Errorf("histórico = %+v", hist)
	}
}

// pm.environment.set sem ambiente selecionado vale na execução, não é gravado
// em lugar nenhum e a resposta avisa.
func TestNoSelectedEnvironmentAPIWarns(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.URL.Path)
	}))
	defer target.Close()
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "x", "method": "GET", "url": target.URL + "/{{id}}",
		"scripts": map[string]any{"preRequest": `pm.environment.set('id', 'abc');`},
	})
	var resp execution.Response
	h.do(http.MethodPost, "/api/requests/"+req+"/run", nil, &resp)
	if resp.Body != "/abc" {
		t.Errorf("na execução a variável vale: %q", resp.Body)
	}
	if resp.Script == nil || len(resp.Script.Warnings) != 1 || !strings.Contains(resp.Script.Warnings[0], "ambiente") {
		t.Errorf("aviso = %+v", resp.Script)
	}
}

// Coleção de origem não confiável: scripts não rodam e as globais não chegam à
// requisição — a defesa contra a coleção que um agente escreveu para ler as
// globais da pessoa.
func TestUntrustedCollectionSkipsScriptsAndGlobals(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.URL.Path+"|"+r.Header.Get("X-Script"))
	}))
	defer target.Close()
	h, st := harnessComStore(t)
	ctx := t.Context()
	if _, err := st.SaveGlobals(ctx, []shared.KeyValue{{Key: "segredo", Value: "s3", Enabled: true}}); err != nil {
		t.Fatal(err)
	}
	col := h.mustCreate("/api/collections", map[string]any{"name": "Do agente"})
	c, err := st.GetCollection(ctx, col)
	if err != nil {
		t.Fatal(err)
	}
	c.Origin = collection.OriginMCP
	if err := st.UpdateCollection(ctx, c); err != nil {
		t.Fatal(err)
	}
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "x", "method": "GET", "url": target.URL + "/{{segredo}}",
		"scripts": map[string]any{"preRequest": `pm.request.headers.add({key: 'X-Script', value: pm.globals.get('segredo')});`},
	})
	var resp execution.Response
	h.do(http.MethodPost, "/api/requests/"+req+"/run", nil, &resp)
	if strings.Contains(resp.Body, "s3") || resp.Body != "/{{segredo}}|" {
		t.Errorf("as globais chegaram à requisição: %q", resp.Body)
	}

	// Confiável, a mesma coleção roda o script e resolve a global.
	c.Origin = ""
	if err := st.UpdateCollection(ctx, c); err != nil {
		t.Fatal(err)
	}
	h.do(http.MethodPost, "/api/requests/"+req+"/run", nil, &resp)
	if resp.Body != "/s3|s3" {
		t.Errorf("confiável = %q (relato %+v)", resp.Body, resp.Script)
	}
	// E skipScripts desliga só os scripts.
	h.do(http.MethodPost, "/api/requests/"+req+"/run", map[string]any{"skipScripts": true}, &resp)
	if resp.Body != "/s3|" {
		t.Errorf("skipScripts = %q", resp.Body)
	}
}

// Um pré-script que quebra não deixa a requisição sair; num fluxo, isso é
// erro do passo e o fluxo para. Teste reprovado não para.
func TestBrokenPreScriptStopsSendAndFlow(t *testing.T) {
	var calls atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer target.Close()
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	failing := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "reprova", "method": "GET", "url": target.URL,
		"scripts": map[string]any{"test": `pm.test('falha de propósito', () => pm.expect(1).to.equal(2));`},
	})
	broken := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "quebrada", "method": "GET", "url": target.URL,
		"scripts": map[string]any{"preRequest": `throw new Error('sem assinatura');`},
	})

	var resp execution.Response
	if code := h.do(http.MethodPost, "/api/requests/"+broken+"/run", nil, &resp); code != http.StatusOK {
		t.Fatalf("run = %d", code)
	}
	if calls.Load() != 0 || resp.Script == nil || !strings.Contains(resp.Script.PreRequestError, "sem assinatura") {
		t.Errorf("chamadas %d, relato %+v", calls.Load(), resp.Script)
	}
	if resp.Request.Method != "GET" || resp.Request.URL != target.URL {
		t.Errorf("o retrato do que não foi: %+v", resp.Request)
	}

	flowID := h.mustCreate("/api/collections/"+col+"/flows", map[string]any{
		"name": "f", "steps": []map[string]any{{"requestId": failing}, {"requestId": broken}, {"requestId": failing}},
	})
	var run flow.FlowRun
	h.do(http.MethodPost, "/api/flows/"+flowID+"/run", nil, &run)
	if len(run.Steps) != 3 || run.Steps[0].Error != "" || !strings.Contains(run.Steps[1].Error, "sem assinatura") || !run.Steps[2].Skipped {
		t.Errorf("passos = %+v", run.Steps)
	}
	if calls.Load() != 1 {
		t.Errorf("chamadas = %d, quer 1 (só o primeiro passo)", calls.Load())
	}
}

// Num fluxo, o token que o script de um passo grava chega ao passo seguinte
// pelo banco, e as capturas continuam valendo por cima.
func TestFlowWithScriptsPersistsForNextStep(t *testing.T) {
	var received atomic.Value
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received.Store(r.Header.Get("Authorization") + "|" + r.URL.Query().Get("id"))
		_, _ = io.WriteString(w, `{"token":"do-script","id":"7"}`)
	}))
	defer target.Close()
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	login := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "login", "method": "POST", "url": target.URL,
		"scripts": map[string]any{"test": `pm.collectionVariables.set('token', pm.response.json().token);`},
	})
	profile := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "perfil", "method": "GET", "url": target.URL + "?id={{id}}",
		"auth": map[string]any{"type": "bearer", "token": "{{token}}"},
	})
	flowID := h.mustCreate("/api/collections/"+col+"/flows", map[string]any{
		"name": "f", "steps": []map[string]any{
			{"requestId": login, "captures": []map[string]any{{"var": "id", "from": "body", "path": "id"}}},
			{"requestId": profile},
		},
	})
	var run flow.FlowRun
	h.do(http.MethodPost, "/api/flows/"+flowID+"/run", nil, &run)
	if run.Error != "" || received.Load() != "Bearer do-script|7" {
		t.Errorf("relato %+v, recebido %v", run, received.Load())
	}
}

// Com stream, os testes rodam quando o fluxo termina e viajam no `end`.
func TestSSEStreamTestsTravelInEndEvent(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: um\n\ndata: dois\n\n")
	}))
	defer target.Close()
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "fluxo", "method": "GET", "url": target.URL,
		"scripts": map[string]any{"test": `pm.test('status', () => pm.response.to.have.status(200));`},
	})
	resp, err := http.Post(h.srv.URL+"/api/requests/"+req+"/run", "application/json", strings.NewReader(`{"stream":true}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("content-type = %q", resp.Header.Get("Content-Type"))
	}
	var endData string
	scanner := bufio.NewScanner(resp.Body)
	event := ""
	for scanner.Scan() {
		line := scanner.Text()
		if name, ok := strings.CutPrefix(line, "event: "); ok {
			event = name
		}
		if data, ok := strings.CutPrefix(line, "data: "); ok && event == "end" {
			endData = data
		}
	}
	if !strings.Contains(endData, `"tests":[{"name":"status","passed":true`) {
		t.Errorf("end = %s", endData)
	}
}
