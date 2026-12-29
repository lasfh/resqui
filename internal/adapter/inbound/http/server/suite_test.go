package server

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	hsuite "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/suite"
	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	svcsuite "github.com/lasfh/resqui/internal/application/suite"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// parsedEvent é um bloco SSE da rodada: o nome e o JSON cru.
type parsedEvent struct {
	Nome  string
	Dados map[string]any
}

// runCollection chama a rota e lê o fluxo até o fim. Devolve o status e, se a
// resposta não for SSE, a mensagem de erro JSON.
func runCollection(h *harness, col string, body any) (int, []parsedEvent, string) {
	h.t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, h.srv.URL+"/api/collections/"+col+"/run", strings.NewReader(string(b)))
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		h.t.Fatalf("rodar: %v", err)
	}
	defer resp.Body.Close()
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&e)
		return resp.StatusCode, nil, e.Error
	}
	var events []parsedEvent
	reader := bufio.NewReader(resp.Body)
	var current parsedEvent
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			break
		}
		line = strings.TrimRight(line, "\n")
		field, value, _ := strings.Cut(line, ": ")
		switch field {
		case "event":
			current.Nome = value
		case "data":
			if err := json.Unmarshal([]byte(value), &current.Dados); err != nil {
				h.t.Fatalf("evento ilegível: %v", err)
			}
		case "":
			events = append(events, current)
			current = parsedEvent{}
		}
	}
	return resp.StatusCode, events, ""
}

// doTipo devolve os eventos de um tipo, na ordem; e derruba o teste se o type
// do JSON não for o nome do evento.
func doTipo(events []parsedEvent, eventType string) []parsedEvent {
	var out []parsedEvent
	for _, e := range events {
		if e.Nome == eventType {
			if e.Dados["type"] != eventType {
				panic("type do JSON diferente do nome do evento: " + e.Nome)
			}
			out = append(out, e)
		}
	}
	return out
}

// echoTarget responde o caminho e conta as chamadas.
func echoTarget(t *testing.T, calls *atomic.Int32) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = io.WriteString(w, r.URL.Path)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// A rodada de coleção transmite os eventos na ordem — start, e por iteração o
// progresso e cada requisição, e done com o resumo —, usa uma linha dos dados
// por iteração, manda tests como lista vazia onde não há script, e grava cada
// execução no histórico.
func TestCollectionSuiteStreamsEventsAndRecordsHistory(t *testing.T) {
	var calls atomic.Int32
	target := echoTarget(t, &calls)
	h, st := harnessComStore(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	folder := h.mustCreate("/api/collections/"+col+"/folders", map[string]any{"name": "p"})
	env := h.mustCreate("/api/collections/"+col+"/environments", map[string]any{"name": "dev",
		"variables": []map[string]any{{"key": "base", "value": target.URL, "enabled": true}}})
	h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "a", "method": "GET", "url": "{{base}}/a",
		"folderId": folder, "scripts": map[string]any{"test": `pm.test('ok', () => pm.response.to.have.status(200))`}})
	h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "b", "method": "GET", "url": "{{base}}/{{id}}"})

	status, events, msg := runCollection(h, col, map[string]any{
		"environmentId": env, "data": map[string]string{"format": "csv", "content": "id\nx1\nx2\n"},
	})
	if status != http.StatusOK {
		t.Fatalf("rodada = %d %s", status, msg)
	}
	names := []string{}
	for _, e := range events {
		names = append(names, e.Nome)
	}
	want := []string{"start", "iteration", "progress", "request", "progress", "request",
		"iteration", "progress", "request", "progress", "request", "done"}
	if !slices.Equal(names, want) {
		t.Fatalf("eventos = %v", names)
	}
	reqs := doTipo(events, "request")
	if reqs[3].Dados["response"] == nil {
		t.Fatal("request sem response")
	}
	if got := reqs[3].Dados["response"].(map[string]any)["url"]; got != target.URL+"/x2" {
		t.Errorf("a segunda iteração deveria usar a linha 2 dos dados: %v", got)
	}
	if tests, ok := reqs[1].Dados["tests"].([]any); !ok || len(tests) != 0 {
		t.Errorf("tests sem script deveria vir [] e não null: %#v", reqs[1].Dados["tests"])
	}
	done := doTipo(events, "done")[0].Dados
	summary := done["summary"].(map[string]any)
	if summary["requests"].(map[string]any)["total"] != float64(4) || done["aborted"] != nil {
		t.Errorf("done = %v", done)
	}
	history, err := st.ListHistory(t.Context(), 0)
	if err != nil || len(history) != 4 {
		t.Errorf("histórico = %d entradas (%v), quer 4", len(history), err)
	}
}

// requestIds vale na ordem dada; com folderId, a seleção é dentro da pasta.
func TestSuiteFollowsRequestIdsOrder(t *testing.T) {
	var calls atomic.Int32
	target := echoTarget(t, &calls)
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	folder := h.mustCreate("/api/collections/"+col+"/folders", map[string]any{"name": "p"})
	a := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "a", "url": target.URL + "/a", "folderId": folder})
	b := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "b", "url": target.URL + "/b", "folderId": folder})
	outside := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "c", "url": target.URL + "/c"})

	_, events, _ := runCollection(h, col, map[string]any{"requestIds": []string{b, a}})
	var order []string
	for _, e := range doTipo(events, "request") {
		order = append(order, e.Dados["item"].(map[string]any)["name"].(string))
	}
	if !slices.Equal(order, []string{"b", "a"}) {
		t.Errorf("ordem = %v, quer [b a]", order)
	}

	status, _, msg := runCollection(h, col, map[string]any{"folderId": folder, "requestIds": []string{outside}})
	if status != http.StatusBadRequest || msg == "" {
		t.Errorf("requisição fora da pasta = %d %q, quer 400", status, msg)
	}
}

// O que se descobre antes de começar volta como erro JSON, sem abrir o fluxo.
func TestSuiteRejectsBeforeStarting(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	emptyCol := h.mustCreate("/api/collections", map[string]any{"name": "Vazia"})
	other := h.mustCreate("/api/collections", map[string]any{"name": "Outra"})
	otherFolder := h.mustCreate("/api/collections/"+other+"/folders", map[string]any{"name": "p"})
	otherEnv := h.mustCreate("/api/collections/"+other+"/environments", map[string]any{"name": "e"})
	h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "a", "url": "http://127.0.0.1:1"})

	cases := []struct {
		name string
		col  string
		body map[string]any
		want int
	}{
		{"coleção inexistente", "nao-existe", nil, http.StatusNotFound},
		{"coleção sem requisições", emptyCol, nil, http.StatusBadRequest},
		{"iterações zero", col, map[string]any{"iterations": 0}, http.StatusBadRequest},
		{"atraso negativo", col, map[string]any{"delayMs": -1}, http.StatusBadRequest},
		{"campo desconhecido", col, map[string]any{"folder": "x"}, http.StatusBadRequest},
		{"formato de dados desconhecido", col, map[string]any{"data": map[string]string{"format": "xml", "content": "<a/>"}}, http.StatusBadRequest},
		{"JSON de dados que não é lista", col, map[string]any{"data": map[string]string{"format": "json", "content": `{"a":1}`}}, http.StatusBadRequest},
		{"pasta inexistente", col, map[string]any{"folderId": "nao-existe"}, http.StatusNotFound},
		{"pasta de outra coleção", col, map[string]any{"folderId": otherFolder}, http.StatusBadRequest},
		{"ambiente de outra coleção", col, map[string]any{"environmentId": otherEnv}, http.StatusBadRequest},
		{"requisição que não existe", col, map[string]any{"requestIds": []string{"x"}}, http.StatusBadRequest},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			status, events, msg := runCollection(h, c.col, c.body)
			if status != c.want || events != nil || msg == "" {
				t.Errorf("status = %d (%q), eventos %d; quer %d com mensagem", status, msg, len(events), c.want)
			}
		})
	}
}

// As variáveis que os scripts mudam numa rodada só são gravadas, na coleção e
// nas globais, com persistVariables.
func TestSuitePersistsVariablesOnlyWhenRequested(t *testing.T) {
	var calls atomic.Int32
	target := echoTarget(t, &calls)
	h, st := harnessComStore(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "a", "url": target.URL,
		"scripts": map[string]any{"test": `pm.collectionVariables.set('n', String(Number(pm.collectionVariables.get('n') || 0) + 1)); pm.globals.set('g', 'x')`}})

	runCollection(h, col, map[string]any{"iterations": 2})
	if c, _ := st.GetCollection(t.Context(), col); len(c.Variables) != 0 {
		t.Errorf("sem persistVariables gravou %+v", c.Variables)
	}
	runCollection(h, col, map[string]any{"iterations": 3, "persistVariables": true})
	c, _ := st.GetCollection(t.Context(), col)
	g, _ := st.GetGlobals(t.Context())
	if valuesOf(c.Variables)["n"] != "3" || valuesOf(g.Variables)["g"] != "x" {
		t.Errorf("variáveis gravadas: coleção %+v, globais %+v", c.Variables, g.Variables)
	}
}

// Na rodada de uma coleção criada por um agente os scripts não rodam e as
// globais não são resolvidas.
func TestUntrustedCollectionSuiteSkipsScripts(t *testing.T) {
	var calls atomic.Int32
	target := echoTarget(t, &calls)
	h, st := harnessComStore(t)
	if _, err := st.SaveGlobals(t.Context(), []shared.KeyValue{{Key: "segredo", Value: "s3", Enabled: true}}); err != nil {
		t.Fatal(err)
	}
	col := h.mustCreate("/api/collections", map[string]any{"name": "Do agente"})
	c, _ := st.GetCollection(t.Context(), col)
	c.Origin = collection.OriginMCP
	if err := st.UpdateCollection(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "a", "url": target.URL + "/{{segredo}}",
		"scripts": map[string]any{"test": `pm.test('roda', () => {})`}})

	_, events, _ := runCollection(h, col, nil)
	req := doTipo(events, "request")[0].Dados
	if tests := req["tests"].([]any); len(tests) != 0 {
		t.Errorf("script rodou numa coleção não confiável: %v", tests)
	}
	if url := req["response"].(map[string]any)["url"].(string); strings.Contains(url, "s3") {
		t.Errorf("a global chegou à requisição: %s", url)
	}
}

// Com saveResponses cada requisição da rodada leva a resposta completa, com o
// corpo cortado no teto (MaxFullBodyBytes) e marcado como truncado; sem
// saveResponses ela não vem.
func TestSuiteSavesResponsesWithBodyCap(t *testing.T) {
	large := strings.Repeat("é", hsuite.MaxFullBodyBytes) // dois bytes cada
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/grande" {
			_, _ = io.WriteString(w, large)
			return
		}
		_, _ = io.WriteString(w, "pequeno")
	}))
	defer target.Close()
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "g", "url": target.URL + "/grande"})
	h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "p", "url": target.URL + "/p"})

	_, events, _ := runCollection(h, col, map[string]any{"saveResponses": true})
	reqs := doTipo(events, "request")
	g := reqs[0].Dados["full"].(map[string]any)
	if body := g["body"].(string); len(body) > hsuite.MaxFullBodyBytes || g["bodyTruncated"] != true || !strings.HasPrefix(large, body) {
		t.Errorf("corpo grande = %d bytes, truncado %v", len(body), g["bodyTruncated"])
	}
	p := reqs[1].Dados["full"].(map[string]any)
	if p["body"] != "pequeno" || p["bodyTruncated"] != nil {
		t.Errorf("corpo pequeno = %v", p)
	}
	_, events, _ = runCollection(h, col, nil)
	if doTipo(events, "request")[0].Dados["full"] != nil {
		t.Error("full sem saveResponses")
	}
}

// Com stopOnFailure a rodada para na primeira requisição que falha, e o done
// diz que foi abortada e por quê.
func TestSuiteStopOnFailureReportsReason(t *testing.T) {
	var calls atomic.Int32
	target := echoTarget(t, &calls)
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "a", "url": target.URL,
		"scripts": map[string]any{"test": `pm.test('falha', () => pm.expect(1).to.eql(2))`}})
	h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "b", "url": target.URL})

	_, events, _ := runCollection(h, col, map[string]any{"stopOnFailure": true})
	done := doTipo(events, "done")[0].Dados
	if done["aborted"] != true || done["error"] == nil || done["error"] == "" {
		t.Errorf("done = %v", done)
	}
	if calls.Load() != 1 {
		t.Errorf("chamadas = %d, quer 1", calls.Load())
	}
}

// Com stopOnFailure (o --bail), a asserção reprovada no PRÉ-script impede o
// envio da requisição e encerra a rodada. Quem faz isso é o embrulho da rodada
// em volta do sandbox de scripts (suite.Instrument), que New põe entre o
// sandbox e o engine: sem ele, a requisição sai do mesmo jeito.
func TestSuiteWithBailSkipsSendAfterFailedPreRequestAssertion(t *testing.T) {
	var calls atomic.Int32
	target := echoTarget(t, &calls)
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "a", "method": "GET", "url": target.URL + "/a",
		"scripts": map[string]any{"preRequest": `pm.test('reprova', () => { pm.expect(1).to.equal(2) })`}})
	h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "b", "method": "GET", "url": target.URL + "/b"})

	// O controle: sem o bail, a asserção reprovada não impede nada.
	if status, _, msg := runCollection(h, col, nil); status != http.StatusOK {
		t.Fatalf("rodada sem bail = %d %s", status, msg)
	}
	if n := calls.Load(); n != 2 {
		t.Fatalf("sem bail, o alvo recebeu %d requisição(ões); quer as 2", n)
	}

	calls.Store(0)
	status, events, msg := runCollection(h, col, map[string]any{"stopOnFailure": true})
	if status != http.StatusOK {
		t.Fatalf("rodada com bail = %d %s", status, msg)
	}
	if n := calls.Load(); n != 0 {
		t.Errorf("com stopOnFailure e a asserção reprovada no pré-script, o alvo recebeu %d requisição(ões); quer nenhuma", n)
	}
	if reqs := doTipo(events, "request"); len(reqs) != 1 {
		t.Errorf("com stopOnFailure, %d evento(s) request; quer 1 (a rodada para na primeira)", len(reqs))
	}
}

// harnessWithServer dá acesso ao Server, para os testes que mexem no limite
// de rodadas.
func harnessWithServer(t *testing.T) (*harness, *Server) {
	t.Helper()
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatalf("abrir store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	srvInstance := New(Config{}, Deps{Repository: st}, slog.New(slog.DiscardHandler))
	srv := httptest.NewServer(srvInstance.Handler())
	t.Cleanup(srv.Close)
	return &harness{t: t, srv: srv}, srvInstance
}

// Com todas as vagas das rodadas ocupadas a rota responde 429; liberada uma, a
// rodada começa.
func TestSuiteLimitsConcurrentRuns(t *testing.T) {
	h, srvInstance := harnessWithServer(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "a", "url": "http://127.0.0.1:1"})
	for range svcsuite.MaxConcurrentRuns {
		srvInstance.rodadas <- struct{}{}
	}
	if status, _, _ := runCollection(h, col, nil); status != http.StatusTooManyRequests {
		t.Errorf("acima do limite = %d, quer 429", status)
	}
	<-srvInstance.rodadas
	if status, _, msg := runCollection(h, col, nil); status != http.StatusOK {
		t.Errorf("com vaga = %d %s", status, msg)
	}
}

// Close a conexão cancela a rodada: as requisições param de sair e a vaga
// volta.
func TestClosingConnectionCancelsSuiteRun(t *testing.T) {
	var calls atomic.Int32
	target := echoTarget(t, &calls)
	h, srvInstance := harnessWithServer(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "a", "url": target.URL})

	ctx, cancel := context.WithCancel(t.Context())
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, h.srv.URL+"/api/collections/"+col+"/run",
		strings.NewReader(`{"iterations":1000,"delayMs":20}`))
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(resp.Body)
	for {
		name, _ := readSSEBlock(t, reader)
		if name == "request" {
			break
		}
	}
	cancel()
	resp.Body.Close()

	deadline := time.Now().Add(5 * time.Second)
	for len(srvInstance.rodadas) > 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if len(srvInstance.rodadas) != 0 {
		t.Fatal("a rodada não terminou depois de a conexão fechar")
	}
	before := calls.Load()
	time.Sleep(100 * time.Millisecond)
	if after := calls.Load(); after != before || after >= 1000 {
		t.Errorf("requisições continuaram saindo: %d → %d", before, after)
	}
}

// O Parar interrompe também um script de teste em laço: o engine roda os
// testes sem o cancelamento de quem chamou, e é o Instrument da suite, ligado
// em New, que devolve esse cancelamento dentro de uma rodada.
func TestClosingConnectionInterruptsLoopingScript(t *testing.T) {
	var calls atomic.Int32
	target := echoTarget(t, &calls)
	h, srvInstance := harnessWithServer(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "a", "url": target.URL,
		"scripts": map[string]any{"test": `while (true) {}`}})

	ctx, cancel := context.WithCancel(t.Context())
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, h.srv.URL+"/api/collections/"+col+"/run", strings.NewReader(`{}`))
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(resp.Body)
	for {
		name, _ := readSSEBlock(t, reader)
		if name == "progress" {
			break
		}
	}
	for calls.Load() == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	start := time.Now()
	cancel()
	resp.Body.Close()
	for len(srvInstance.rodadas) > 0 && time.Since(start) < 10*time.Second {
		time.Sleep(10 * time.Millisecond)
	}
	if waited := time.Since(start); waited > 5*time.Second {
		t.Errorf("a rodada levou %v para parar depois de a conexão fechar", waited)
	}
}

// O semáforo das rodadas nasce com o servidor, em New: é um só por servidor,
// com as vagas de sempre e nenhuma ocupada, e não é dividido entre
// servidores.
func TestSuiteSemaphoreIsPerServer(t *testing.T) {
	a, b := serverWithoutRouter(t, nil), serverWithoutRouter(t, nil)
	// Cada servidor tem o dele: o de um não é o do outro.
	runs := a.rodadas
	if runs == nil || runs == b.rodadas {
		t.Error("o semáforo das rodadas não é um por servidor")
	}
	if cap(runs) != svcsuite.MaxConcurrentRuns || len(runs) != 0 {
		t.Errorf("semáforo das rodadas com %d vagas e %d ocupadas, quer %d e nenhuma", cap(runs), len(runs), svcsuite.MaxConcurrentRuns)
	}
}
