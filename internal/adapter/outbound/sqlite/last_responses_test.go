package sqlite

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/domain/execution"
)

// recordExecution grava uma execução no formato usado por RecordHistory
// em internal/application/run.
func recordExecution(t testing.TB, st *Repository, id, method string, resp *execution.Response) {
	t.Helper()
	entry := &execution.HistoryEntry{Name: "n", Method: method, URL: "http://x/y", Status: resp.Status, Response: resp}
	if id != "" {
		entry.RequestID = &id
	}
	if err := st.AddHistory(t.Context(), entry); err != nil {
		t.Fatal(err)
	}
}

// jsonResponse monta uma resposta JSON com o status e o corpo dados; o texto do
// status é o próprio número.
func jsonResponse(status int, body string) *execution.Response {
	return &execution.Response{Status: status, StatusText: fmt.Sprint(status), ContentType: "application/json", Body: body}
}

// A mais recente por status até o limite, só do método atual, com status > 0 e sem WebSocket.
func TestLastResponsesFollowsRules(t *testing.T) {
	st := newStore(t)
	ctx := t.Context()
	recordExecution(t, st, "r1", "GET", jsonResponse(200, `{"v":"200-antiga"}`))
	recordExecution(t, st, "r1", "GET", jsonResponse(404, `{"v":"404"}`))
	recordExecution(t, st, "r1", "POST", jsonResponse(201, `{"v":"post"}`))
	recordExecution(t, st, "r1", "GET", jsonResponse(0, ""))
	recordExecution(t, st, "r1", "WS", &execution.Response{Status: 101, WebSocket: true})
	recordExecution(t, st, "r1", "GET", jsonResponse(500, `{"v":"500"}`))
	recordExecution(t, st, "r1", "GET", jsonResponse(401, `{"v":"401"}`))
	recordExecution(t, st, "r1", "get", jsonResponse(200, `{"v":"200-recente"}`))
	recordExecution(t, st, "r2", "GET", jsonResponse(200, `{"v":"de-r2"}`))
	recordExecution(t, st, "r3", "GET", jsonResponse(200, `{"v":"de-r3"}`))
	recordExecution(t, st, "", "GET", jsonResponse(200, `{"v":"avulsa"}`))

	got, err := st.LastResponses(ctx, map[string]string{"r1": "get", "r2": "GET", "r9": "GET"}, 3)
	if err != nil {
		t.Fatal(err)
	}
	var r1 []string
	for _, r := range got["r1"] {
		r1 = append(r1, fmt.Sprintf("%d %s %s", r.Status, r.Method, r.Body))
	}
	want := []string{`200 get {"v":"200-recente"}`, `401 GET {"v":"401"}`, `500 GET {"v":"500"}`}
	if strings.Join(r1, "|") != strings.Join(want, "|") {
		t.Errorf("r1 = %q, quer %q", r1, want)
	}
	if len(got["r2"]) != 1 || got["r2"][0].Body != `{"v":"de-r2"}` || got["r2"][0].ContentType != "application/json" || got["r2"][0].StatusText != "200" {
		t.Errorf("r2 = %+v", got["r2"])
	}
	if _, ok := got["r3"]; ok {
		t.Error("veio resposta de uma requisição que não foi pedida")
	}
	if len(got) != 2 {
		t.Errorf("requisições na resposta = %d", len(got))
	}
	if got["r1"][0].CreatedAt.IsZero() {
		t.Error("a data da execução não foi lida")
	}

	// O POST, hoje, só tem a sua; o limite vale.
	got, err = st.LastResponses(ctx, map[string]string{"r1": "POST"}, 3)
	if err != nil || len(got["r1"]) != 1 || got["r1"][0].Status != 201 {
		t.Errorf("POST = %+v, %v", got, err)
	}
	got, err = st.LastResponses(ctx, map[string]string{"r1": "GET"}, 1)
	if err != nil || len(got["r1"]) != 1 || got["r1"][0].Status != 200 {
		t.Errorf("limite 1 = %+v, %v", got, err)
	}
	// Nada pedido, nada lido.
	if got, err := st.LastResponses(ctx, nil, 3); err != nil || len(got) != 0 {
		t.Errorf("sem alvos = %+v, %v", got, err)
	}
}

func TestLastResponsesFlagsAndTruncation(t *testing.T) {
	st := newStore(t)
	ctx := t.Context()
	recordExecution(t, st, "bin", "GET", &execution.Response{Status: 200, ContentType: "image/png", Body: "iVBORw0KGgo=", BodyBase64: true})
	recordExecution(t, st, "sse", "GET", &execution.Response{Status: 200, ContentType: "text/event-stream", Body: "data: x", Stream: true})
	big := strings.Repeat("é", maxLastResponseBody+10)
	recordExecution(t, st, "grande", "GET", &execution.Response{Status: 200, Body: big})
	exact := strings.Repeat("a", maxLastResponseBody)
	recordExecution(t, st, "exato", "GET", &execution.Response{Status: 200, Body: exact})
	recordExecution(t, st, "cortado", "GET", &execution.Response{Status: 200, Body: strings.Repeat("b", maxHistoryBody+10)})

	got, err := st.LastResponses(ctx, map[string]string{"bin": "GET", "sse": "GET", "grande": "GET", "exato": "GET", "cortado": "GET"}, 3)
	if err != nil {
		t.Fatal(err)
	}
	if r := got["bin"][0]; !r.BodyBase64 || r.Body != "" || r.ContentType != "image/png" {
		t.Errorf("binário = %+v", r)
	}
	if r := got["sse"][0]; !r.Stream || r.Body != "" {
		t.Errorf("fluxo = %+v", r)
	}
	if r := got["grande"][0]; !r.BodyTruncated || r.Body != strings.Repeat("é", maxLastResponseBody) {
		t.Errorf("grande: cortado=%v, %d bytes", r.BodyTruncated, len(r.Body))
	}
	if r := got["exato"][0]; r.BodyTruncated || r.Body != exact {
		t.Errorf("exato: cortado=%v, %d bytes", r.BodyTruncated, len(r.Body))
	}
	if r := got["cortado"][0]; !r.BodyTruncated || len(r.Body) != maxLastResponseBody {
		t.Errorf("cortado no histórico: cortado=%v, %d bytes", r.BodyTruncated, len(r.Body))
	}
}

// BenchmarkLastResponses mede LastResponses com o histórico cheio: mil
// execuções de 256 KiB, vinte alvos com dez execuções cada (de três status) e
// o resto de outras requisições.
//
//	go test ./internal/adapter/outbound/sqlite -run '^$' -bench LastResponses -benchtime 20x
func BenchmarkLastResponses(b *testing.B) {
	st, err := Open(filepath.Join(b.TempDir(), "cheio.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer st.Close()
	body := `{"dados":"` + strings.Repeat("x", maxHistoryBody-20) + `"}`
	targets := map[string]string{}
	start := time.Now()
	for i := range maxHistoryEntries {
		id := fmt.Sprintf("outra-%d", i)
		if i < 200 {
			id = fmt.Sprintf("alvo-%d", i%20)
			targets[id] = "GET"
		}
		recordExecution(b, st, id, "GET", &execution.Response{Status: 200 + i%3, Body: body, ContentType: "application/json"})
	}
	b.Logf("histórico cheio gravado em %s", time.Since(start))
	b.ResetTimer()
	for b.Loop() {
		got, err := st.LastResponses(b.Context(), targets, 3)
		if err != nil || len(got) != 20 || len(got["alvo-0"]) != 3 {
			b.Fatalf("%d alvos, %v", len(got), err)
		}
	}
}

// Uma linha com JSON inválido não pode derrubar a leitura dos demais alvos.
func TestLastResponsesSkipsCorruptedRow(t *testing.T) {
	st := newStore(t)
	ctx := t.Context()
	recordExecution(t, st, "r1", "GET", jsonResponse(200, `{"v":"r1"}`))
	recordExecution(t, st, "r2", "GET", jsonResponse(200, `{"v":"r2"}`))
	recordExecution(t, st, "r2", "GET", jsonResponse(404, `{"v":"r2-404"}`))
	if _, err := st.db.ExecContext(ctx, `UPDATE history SET response = 'não é json {' WHERE request_id = 'r2' AND status = 200`); err != nil {
		t.Fatal(err)
	}
	got, err := st.LastResponses(ctx, map[string]string{"r1": "GET", "r2": "GET"}, 3)
	if err != nil {
		t.Fatalf("uma linha estragada derrubou a leitura: %v", err)
	}
	if len(got["r1"]) != 1 || got["r1"][0].Body != `{"v":"r1"}` {
		t.Errorf("r1 = %+v", got["r1"])
	}
	if len(got["r2"]) != 1 || got["r2"][0].Status != 404 || got["r2"][0].Body != `{"v":"r2-404"}` {
		t.Errorf("r2 = %+v", got["r2"])
	}
}

func TestLastResponsesIncludeExecutionSecrets(t *testing.T) {
	st := newStore(t)
	ctx := t.Context()
	resp := jsonResponse(200, `{"id":"sessao-COOKIE-123456"}`)
	resp.Request = execution.ExecutedRequest{Method: "GET", URL: "http://api.exemplo/x?api_key=QUERY-SEGREDO-1&q=parametro-livre",
		Headers: map[string][]string{"Authorization": {"Bearer RASCUNHO-TOKEN-123"}, "X-Comum": {"valor-publico"}}}
	resp.Cookies = []execution.ResponseCookie{{Name: "sid", Value: "sessao-COOKIE-123456"}}
	recordExecution(t, st, "r1", "GET", resp)

	got, err := st.LastResponses(ctx, map[string]string{"r1": "GET"}, 3)
	if err != nil || len(got["r1"]) != 1 {
		t.Fatalf("got = %+v, %v", got, err)
	}
	secrets := strings.Join(got["r1"][0].Secrets, "\n")
	for _, want := range []string{"RASCUNHO-TOKEN-123", "QUERY-SEGREDO-1", "sessao-COOKIE-123456"} {
		if !strings.Contains(secrets, want) {
			t.Errorf("faltou %q nos segredos: %q", want, got["r1"][0].Secrets)
		}
	}
	for _, unwanted := range []string{"valor-publico", "parametro-livre", "api.exemplo"} {
		if strings.Contains(secrets, unwanted) {
			t.Errorf("%q não é segredo e veio: %q", unwanted, got["r1"][0].Secrets)
		}
	}
}

// SSE gravado sem flag stream (ex.: runner de coleção/fluxo/MCP) ainda é reconhecido pelo Content-Type.
func TestLastResponsesDetectsStreamByContentType(t *testing.T) {
	st := newStore(t)
	ctx := t.Context()
	recordExecution(t, st, "sse", "GET", &execution.Response{Status: 200, ContentType: "Text/Event-Stream; charset=utf-8", Body: "event: x\ndata: y\n\n"})
	got, err := st.LastResponses(ctx, map[string]string{"sse": "GET"}, 3)
	if err != nil || len(got["sse"]) != 1 {
		t.Fatalf("got = %+v, %v", got, err)
	}
	if r := got["sse"][0]; !r.Stream || r.Body != "" {
		t.Errorf("fluxo sem transmissão = %+v", r)
	}
}

// Leitura interrompida com status vem marcada como truncada porque o fim pode cortar um segredo.
func TestLastResponsesInterruptedReadMarkedTruncated(t *testing.T) {
	st := newStore(t)
	ctx := t.Context()
	partial := jsonResponse(200, `{"eco":"comeco-de-um-segr`)
	partial.Error = "falha ao ler o corpo da resposta: unexpected EOF"
	recordExecution(t, st, "parcial", "GET", partial)
	recordExecution(t, st, "inteira", "GET", jsonResponse(200, `{"ok":true}`))
	got, err := st.LastResponses(ctx, map[string]string{"parcial": "GET", "inteira": "GET"}, 3)
	if err != nil {
		t.Fatal(err)
	}
	if r := got["parcial"]; len(r) != 1 || !r[0].BodyTruncated {
		t.Errorf("parcial = %+v", r)
	}
	if r := got["inteira"]; len(r) != 1 || r[0].BodyTruncated {
		t.Errorf("inteira = %+v", r)
	}
}
