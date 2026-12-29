package server

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/flow"
)

// heldRun segura o corpo com "Expect: 100-continue" para sinalizar,
// sem sleep, o momento exato em que o handler passou das validações iniciais
// e começou a ler o corpo.
type heldRun struct {
	readingBody chan struct{}
	body        string
	writer      *io.PipeWriter
	response    chan runResponse
}

type runResponse struct {
	status int
	body   []byte
	err    error
}

// startRun manda o POST e só volta quando o handler dele chegou à
// leitura do corpo. O tamanho do corpo vai declarado desde já: a rota da
// requisição salva só lê o corpo que diz o tamanho.
func (h *harness) startRun(path, body string) *heldRun {
	h.t.Helper()
	reader, writer := io.Pipe()
	e := &heldRun{readingBody: make(chan struct{}), body: body, writer: writer, response: make(chan runResponse, 1)}
	var once sync.Once
	trace := &httptrace.ClientTrace{Got100Continue: func() { once.Do(func() { close(e.readingBody) }) }}
	r, err := http.NewRequestWithContext(httptrace.WithClientTrace(h.t.Context(), trace), http.MethodPost, h.srv.URL+path, reader)
	if err != nil {
		h.t.Fatal(err)
	}
	r.ContentLength = int64(len(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Expect", "100-continue")
	go func() {
		resp, err := h.srv.Client().Do(r)
		if err != nil {
			e.response <- runResponse{err: err}
			return
		}
		defer resp.Body.Close()
		read, err := io.ReadAll(resp.Body)
		e.response <- runResponse{status: resp.StatusCode, body: read, err: err}
	}()
	select {
	case <-e.readingBody:
	case done := <-e.response:
		h.t.Fatalf("a execução respondeu sem ler o corpo: %d %s (%v)", done.status, done.body, done.err)
	case <-time.After(10 * time.Second):
		h.t.Fatal("o servidor não chegou a ler o corpo da execução")
	}
	return e
}

// terminar manda o corpo que faltava e devolve a resposta da execução.
func (e *heldRun) terminar(t *testing.T) (int, []byte) {
	t.Helper()
	if _, err := io.WriteString(e.writer, e.body); err != nil {
		t.Fatalf("enviar o corpo: %v", err)
	}
	if err := e.writer.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case done := <-e.response:
		if done.err != nil {
			t.Fatalf("a execução falhou: %v", done.err)
		}
		return done.status, done.body
	case <-time.After(10 * time.Second):
		t.Fatal("a execução não respondeu depois de o corpo chegar")
		return 0, nil
	}
}

// latestRun compara CreatedAt em vez de usar GET /api/history?limit=1
// porque a ordenação textual do banco corta zeros finais de milissegundos e
// pode inverter execuções no mesmo ms.
func latestRun(t *testing.T, h *harness) execution.HistoryEntry {
	t.Helper()
	var hist []execution.HistoryEntry
	if code := h.do(http.MethodGet, "/api/history?limit=500", nil, &hist); code != http.StatusOK || len(hist) == 0 {
		t.Fatalf("histórico = %d, com %d execuções; quer ao menos uma", code, len(hist))
	}
	return slices.MaxFunc(hist, func(a, b execution.HistoryEntry) int { return a.CreatedAt.Compare(b.CreatedAt.Time) })
}

// A execução da requisição salva lê a requisição UMA vez, antes do corpo — é
// a busca que dá o 404 —, e é a que leu que ela roda. O que outro pedido fizer
// com a requisição enquanto o corpo ainda está chegando não é relido: a que
// foi apagada nesse meio-tempo roda mesmo assim, e a que foi alterada roda
// como era.
func TestSavedRequestRunUsesSnapshotReadBeforeBody(t *testing.T) {
	var paths []string
	var mu sync.Mutex
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		_, _ = io.WriteString(w, "ok")
	}))
	defer target.Close()
	// called devolve os caminhos que o destino recebeu até agora, e os
	// esquece.
	called := func() []string {
		mu.Lock()
		defer mu.Unlock()
		seen := paths
		paths = nil
		return seen
	}

	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	create := func() string {
		return h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "lida antes", "method": "GET", "url": target.URL + "/antes"})
	}
	// check exige a resposta de uma execução que saiu para /antes.
	check := func(t *testing.T, code int, raw []byte) {
		t.Helper()
		var resp execution.Response
		if err := json.Unmarshal(raw, &resp); err != nil || code != http.StatusOK || resp.Status != http.StatusOK || resp.Error != "" {
			t.Fatalf("execução = %d %s (%v), quer 200 com a resposta do destino", code, raw, err)
		}
		if seen := called(); len(seen) != 1 || seen[0] != "/antes" {
			t.Errorf("o destino recebeu %q, quer só /antes: a requisição como foi lida antes do corpo", seen)
		}
	}

	t.Run("apagada enquanto o corpo chegava", func(t *testing.T) {
		req := create()
		run := h.startRun("/api/requests/"+req+"/run", `{}`)
		if code := h.do(http.MethodDelete, "/api/requests/"+req, nil, nil); code != http.StatusNoContent {
			t.Fatalf("DELETE = %d", code)
		}
		code, raw := run.terminar(t)
		check(t, code, raw)
		// E vai para o histórico com o id que tinha.
		if last := latestRun(t, h); last.RequestID == nil || *last.RequestID != req || last.Name != "lida antes" {
			t.Errorf("a última execução do histórico = %+v, quer a da requisição %s", last, req)
		}
	})

	t.Run("alterada enquanto o corpo chegava", func(t *testing.T) {
		req := create()
		run := h.startRun("/api/requests/"+req+"/run", `{}`)
		if code := h.do(http.MethodPut, "/api/requests/"+req, map[string]any{"name": "alterada", "url": target.URL + "/depois"}, nil); code != http.StatusOK {
			t.Fatalf("PUT = %d", code)
		}
		code, raw := run.terminar(t)
		check(t, code, raw)
		if last := latestRun(t, h); last.RequestID == nil || *last.RequestID != req || last.Name != "lida antes" {
			t.Errorf("a última execução do histórico = %+v, quer a da requisição %s com o nome de antes da alteração", last, req)
		}
		// A execução seguinte, essa sim, lê a alterada.
		var resp execution.Response
		if code := h.do(http.MethodPost, "/api/requests/"+req+"/run", nil, &resp); code != http.StatusOK {
			t.Fatalf("execução seguinte = %d", code)
		}
		if seen := called(); len(seen) != 1 || seen[0] != "/depois" {
			t.Errorf("a execução seguinte foi para %q, quer /depois", seen)
		}
	})

	t.Run("o rascunho roda com a identidade lida antes do corpo", func(t *testing.T) {
		req := create()
		draft, err := json.Marshal(map[string]any{"request": map[string]any{"name": "rascunho", "method": "GET", "url": target.URL + "/antes"}})
		if err != nil {
			t.Fatal(err)
		}
		run := h.startRun("/api/requests/"+req+"/run", string(draft))
		if code := h.do(http.MethodDelete, "/api/requests/"+req, nil, nil); code != http.StatusNoContent {
			t.Fatalf("DELETE = %d", code)
		}
		code, raw := run.terminar(t)
		check(t, code, raw)
		if last := latestRun(t, h); last.RequestID == nil || *last.RequestID != req || last.Name != "rascunho" {
			t.Errorf("a última execução do histórico = %+v, quer o rascunho com o id da requisição %s", last, req)
		}
	})
}

// A ordem das recusas das duas rotas de execução. Na da requisição salva, a
// que não existe é 404 antes de o corpo ser lido — malformado ou grande
// demais, ele nem é conferido —; depois vêm o corpo, a coleção, as opções, o
// ambiente e, por último, os arquivos do corpo da requisição.
func TestRunRejectsInOrder(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	other := h.mustCreate("/api/collections", map[string]any{"name": "Outra"})
	otherEnv := h.mustCreate("/api/collections/"+other+"/environments", map[string]any{"name": "da outra"})
	const missing = "0123456789abcdef0123456789abcdef"
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "com arquivo", "method": "POST", "url": "http://127.0.0.1:1",
		"body": map[string]any{"mode": "binary", "fileId": missing},
	})
	adHoc := func(rest string) string {
		return `{"request":{"name":"x","method":"POST","url":"http://127.0.0.1:1","body":{"mode":"binary","fileId":"` + missing + `"}}` + rest + `}`
	}
	large := `{"request":{"name":"` + strings.Repeat("a", handler.MaxRequestBody) + `"}}`

	cases := []struct {
		name   string
		path   string
		body   string
		status int
		errMsg string
	}{
		{"a salva que não existe, com corpo malformado", "/api/requests/nao-existe/run", `{"request":`, http.StatusNotFound, "buscar requisição: não encontrado"},
		{"a salva que não existe, com corpo grande demais", "/api/requests/nao-existe/run", large, http.StatusNotFound, "buscar requisição: não encontrado"},
		{"a salva, com corpo malformado", "/api/requests/" + req + "/run", `{"request":`, http.StatusBadRequest, "corpo inválido: unexpected EOF"},
		{"a salva, com corpo grande demais", "/api/requests/" + req + "/run", large, http.StatusRequestEntityTooLarge, "o corpo passa do limite de 5 MiB"},
		{
			"a salva: as opções antes do ambiente", "/api/requests/" + req + "/run", `{"options":{"prazo":1},"environmentId":"nao-existe"}`,
			http.StatusBadRequest, `opções inválidas: json: unknown field "prazo"`,
		},
		{
			"a salva: o ambiente que não existe antes dos arquivos", "/api/requests/" + req + "/run", `{"environmentId":"nao-existe"}`,
			http.StatusNotFound, "buscar ambiente: não encontrado",
		},
		{
			"a salva: o ambiente de outra coleção antes dos arquivos", "/api/requests/" + req + "/run", `{"environmentId":"` + otherEnv + `"}`,
			http.StatusBadRequest, "o ambiente informado é de outra coleção",
		},
		{"a salva: os arquivos do corpo por último", "/api/requests/" + req + "/run", `{}`, http.StatusNotFound, "carregar os arquivos do corpo: não encontrado"},

		{"a avulsa sem corpo", "/api/run", ``, http.StatusBadRequest, "corpo inválido: EOF"},
		{"a avulsa sem requisição", "/api/run", `{"collectionId":"nao-existe","stream":true}`, http.StatusBadRequest, "informe a requisição a executar"},
		{
			"a avulsa: a coleção antes das opções", "/api/run", adHoc(`,"collectionId":"nao-existe","options":{"prazo":1}`),
			http.StatusNotFound, "buscar coleção: não encontrado",
		},
		{
			"a avulsa: as opções antes do ambiente", "/api/run", adHoc(`,"collectionId":"` + col + `","options":{"prazo":1},"environmentId":"nao-existe"`),
			http.StatusBadRequest, `opções inválidas: json: unknown field "prazo"`,
		},
		{
			"a avulsa: o ambiente antes dos arquivos", "/api/run", adHoc(`,"collectionId":"` + col + `","environmentId":"` + otherEnv + `"`),
			http.StatusBadRequest, "o ambiente informado é de outra coleção",
		},
		{"a avulsa: os arquivos do corpo por último", "/api/run", adHoc(``), http.StatusNotFound, "carregar os arquivos do corpo: não encontrado"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			code, raw := h.rawHTTPRequestBytes(http.MethodPost, c.path, []byte(c.body), nil)
			var failure map[string]string
			_ = json.Unmarshal(raw, &failure)
			if code != c.status || failure["error"] != c.errMsg {
				t.Errorf("resposta = %d %.200s\nquer %d %q", code, raw, c.status, c.errMsg)
			}
		})
	}
	// Nenhuma recusa foi para o histórico: nada saiu.
	if raw := strings.TrimSpace(string(h.cru(http.MethodGet, "/api/history"))); raw != "[]" {
		t.Errorf("histórico depois das recusas = %s, quer []", raw)
	}
}

// Na rota da requisição salva o corpo é opcional, e só é lido o que declara o
// tamanho: o que chega em pedaços (sem Content-Length) vale como ausente —
// roda a salva, e não o rascunho que ele traz, e nem o corpo malformado é
// recusado. A avulsa lê o corpo que vier.
func TestSavedRequestRunReadsOnlySizedBody(t *testing.T) {
	var pathVal atomic.Value
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pathVal.Store(r.URL.Path)
		_, _ = io.WriteString(w, "ok")
	}))
	defer target.Close()

	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "salva", "method": "GET", "url": target.URL + "/salva"})
	draft := `{"request":{"name":"rascunho","method":"GET","url":"` + target.URL + `/rascunho"}}`

	// send manda o corpo sem declarar o tamanho quando chunked é verdadeiro.
	send := func(t *testing.T, apiPath, body string, chunked bool) (int, []byte) {
		t.Helper()
		var reader io.Reader = strings.NewReader(body)
		if chunked {
			// Um leitor que o cliente não conhece: ele não sabe o tamanho,
			// e manda em pedaços.
			reader = io.MultiReader(reader)
		}
		r, err := http.NewRequest(http.MethodPost, h.srv.URL+apiPath, reader)
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		resp, err := h.srv.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var read bytes.Buffer
		_, _ = read.ReadFrom(resp.Body)
		return resp.StatusCode, read.Bytes()
	}

	cases := []struct {
		name    string
		path    string
		body    string
		chunked bool
		status  int
		target  string // o caminho que o destino recebeu; vazio é nenhum
	}{
		{"a salva, com o tamanho: roda o rascunho", "/api/requests/" + req + "/run", draft, false, http.StatusOK, "/rascunho"},
		{"a salva, em pedaços: roda a salva", "/api/requests/" + req + "/run", draft, true, http.StatusOK, "/salva"},
		{"a salva, malformado e em pedaços: roda a salva", "/api/requests/" + req + "/run", `{"request":`, true, http.StatusOK, "/salva"},
		{"a salva, malformado com o tamanho: recusa", "/api/requests/" + req + "/run", `{"request":`, false, http.StatusBadRequest, ""},
		{"a avulsa, em pedaços: roda o que veio", "/api/run", draft, true, http.StatusOK, "/rascunho"},
		{"a avulsa, malformado e em pedaços: recusa", "/api/run", `{"request":`, true, http.StatusBadRequest, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			pathVal.Store("")
			code, raw := send(t, c.path, c.body, c.chunked)
			if code != c.status {
				t.Fatalf("resposta = %d %.200s, quer %d", code, raw, c.status)
			}
			if got := pathVal.Load(); got != c.target {
				t.Errorf("o destino recebeu %q, quer %q", got, c.target)
			}
		})
	}
}

// O contador soma toda execução enviada ao transporte (mesmo sem resposta do
// destino), e ignora requisições recusadas antes do envio.
func TestActiveRunsCountsSentRequests(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	defer target.Close()

	h, srvInstance := harnessWithServer(t)
	if n := srvInstance.ActiveRuns(); n != 0 {
		t.Fatalf("servidor novo com %d execuções", n)
	}
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "salva", "method": "GET", "url": target.URL})

	steps := []struct {
		name   string
		path   string
		body   map[string]any
		status int
		total  int64 // o contador depois do passo
	}{
		{"a avulsa", "/api/run", map[string]any{"request": map[string]any{"name": "a", "method": "GET", "url": target.URL}}, http.StatusOK, 1},
		{"a salva", "/api/requests/" + req + "/run", nil, http.StatusOK, 2},
		{"sem guardar no histórico também conta", "/api/run", map[string]any{
			"request": map[string]any{"name": "b", "method": "GET", "url": target.URL}, "saveHistory": false,
		}, http.StatusOK, 3},
		{"a recusada não conta", "/api/run", map[string]any{}, http.StatusBadRequest, 3},
		{"a que não existe não conta", "/api/requests/nao-existe/run", nil, http.StatusNotFound, 3},
		{"o destino que não responde conta: a requisição saiu", "/api/run", map[string]any{
			"request": map[string]any{"name": "c", "method": "GET", "url": "http://127.0.0.1:1"},
		}, http.StatusOK, 4},
		{"a que o pré-script barrou não conta: nada saiu", "/api/run", map[string]any{
			"request": map[string]any{"name": "d", "method": "GET", "url": target.URL,
				"scripts": map[string]any{"preRequest": `throw new Error('sem assinatura');`}},
		}, http.StatusOK, 4},
		{"a que o pré-script pulou não conta", "/api/run", map[string]any{
			"request": map[string]any{"name": "e", "method": "GET", "url": target.URL,
				"scripts": map[string]any{"preRequest": `pm.execution.skipRequest();`}},
		}, http.StatusOK, 4},
		{"o que o script envia conta junto: são duas", "/api/run", map[string]any{
			"request": map[string]any{"name": "f", "method": "GET", "url": target.URL,
				"scripts": map[string]any{"test": `pm.sendRequest('` + target.URL + `/aux', function () {});`}},
		}, http.StatusOK, 6},
	}
	for _, p := range steps {
		if code := h.do(http.MethodPost, p.path, p.body, nil); code != p.status {
			t.Fatalf("%s: %d, quer %d", p.name, code, p.status)
		}
		if n := srvInstance.ActiveRuns(); n != p.total {
			t.Errorf("%s: %d execuções contadas, quer %d", p.name, n, p.total)
		}
	}
}

// O miolo da execução serve também ao fluxo e à rodada de coleção, e grava
// para eles o que a execução mudou: o cookie que o destino mandou guardar fica
// no jar da coleção depois de um fluxo, e depois de uma rodada.
func TestFlowAndSuitePersistCollectionCookies(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "sessao", Value: "abc", Path: "/"})
	}))
	defer target.Close()

	h := newHarness(t)
	// newCollection cria uma coleção que guarda cookies, com uma requisição.
	newCollection := func(t *testing.T) (col, req string) {
		t.Helper()
		col = h.mustCreate("/api/collections", map[string]any{
			"name":    "Demo",
			"options": map[string]any{"timeoutSeconds": 30, "followRedirects": true, "cookieJar": true},
		})
		req = h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "login", "method": "GET", "url": target.URL})
		return col, req
	}
	// check exige o cookie do destino no jar da coleção.
	check := func(t *testing.T, col string) {
		t.Helper()
		var stored []execution.JarCookie
		h.do(http.MethodGet, "/api/collections/"+col+"/cookies", nil, &stored)
		if len(stored) != 1 || stored[0].Name != "sessao" || stored[0].Value != "abc" {
			t.Errorf("jar da coleção = %+v, quer o cookie que o destino mandou guardar", stored)
		}
	}

	t.Run("fluxo", func(t *testing.T) {
		col, req := newCollection(t)
		flowID := h.mustCreate("/api/collections/"+col+"/flows", map[string]any{"name": "f", "steps": []map[string]any{{"requestId": req}}})
		var run flow.FlowRun
		if code := h.do(http.MethodPost, "/api/flows/"+flowID+"/run", nil, &run); code != http.StatusOK || run.Error != "" {
			t.Fatalf("fluxo = %d %+v", code, run)
		}
		check(t, col)
	})

	t.Run("rodada", func(t *testing.T) {
		col, _ := newCollection(t)
		if status, events, failure := runCollection(h, col, nil); status != http.StatusOK || len(doTipo(events, "done")) != 1 {
			t.Fatalf("rodada = %d %q, com %d eventos", status, failure, len(events))
		}
		check(t, col)
	})
}

// A execução que não consegue gravar o histórico não é invalidada: a resposta
// do destino volta como veio, e a falha fica como um aviso no log do servidor
// — o mesmo log dos handlers, que é para onde olha quem procura o que deu
// errado. O destino fecha o banco com a requisição em curso: o que a execução
// lê já foi lido, e o que ela grava depois falha.
func TestHistoryWriteFailureIsLoggedToServerLog(t *testing.T) {
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatalf("abrir store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	var log safeBuffer
	srvInstance := New(Config{}, Deps{Repository: st}, slog.New(slog.NewTextHandler(&log, nil)))
	srv := httptest.NewServer(srvInstance.Handler())
	t.Cleanup(srv.Close)
	h := &harness{t: t, srv: srv}

	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if err := st.Close(); err != nil {
			t.Errorf("fechar o banco: %v", err)
		}
		_, _ = io.WriteString(w, "ok")
	}))
	defer target.Close()

	var resp execution.Response
	if code := h.do(http.MethodPost, "/api/run", map[string]any{
		"request": map[string]any{"name": "sem histórico", "method": "GET", "url": target.URL},
	}, &resp); code != http.StatusOK || resp.Status != http.StatusOK || resp.Body != "ok" || resp.Error != "" {
		t.Fatalf("execução = %d %+v, quer 200 com a resposta do destino", code, resp)
	}
	var warnings []string
	for line := range strings.SplitSeq(log.String(), "\n") {
		if strings.Contains(line, "level=WARN") {
			warnings = append(warnings, line)
		}
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "histórico") {
		t.Errorf("avisos no log do servidor = %q, quer um só, o do histórico que não foi gravado", warnings)
	}
	if n := srvInstance.ActiveRuns(); n != 1 {
		t.Errorf("execuções contadas = %d, quer 1: a requisição saiu", n)
	}
}
