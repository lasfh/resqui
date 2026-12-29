package sqlite

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/execution"
)

// sseEvents monta uma lista de eventos SSE, um por nome, numerados a partir de 1
// e com um dado que diz o número. O nome ":" vira um comentário vazio: o
// batimento do fluxo.
func sseEvents(names ...string) []execution.SSEEvent {
	var out []execution.SSEEvent
	for i, n := range names {
		if n == ":" {
			out = append(out, execution.SSEEvent{Index: i + 1, Comment: new("")})
			continue
		}
		out = append(out, execution.SSEEvent{Index: i + 1, Event: n, Data: fmt.Sprintf(`{"n":%d}`, i+1), ElapsedMS: float64(10 * i)})
	}
	return out
}

// wsMessages monta n mensagens de WebSocket numeradas a partir de 1, alternando
// a enviada e a recebida, com o dado "m<número>".
func wsMessages(n int) []execution.WSMessage {
	var out []execution.WSMessage
	for i := range n {
		dir := execution.WSSent
		if i%2 == 1 {
			dir = execution.WSReceived
		}
		out = append(out, execution.WSMessage{Index: i + 1, Direction: dir, Data: fmt.Sprintf("m%d", i+1), Size: 2})
	}
	return out
}

// eventNames junta os nomes dos eventos com vírgula, na ordem em que
// estão: é como os testes comparam uma amostra.
func eventNames(evs []execution.SSEEvent) string {
	var names []string
	for _, e := range evs {
		names = append(names, e.Event)
	}
	return strings.Join(names, ",")
}

func TestLastStreamsFollowsRules(t *testing.T) {
	st := newStore(t)
	ctx := t.Context()

	// r1: SSE com batimentos no meio e mais itens do que a amostra leva.
	sse := &execution.Response{Status: 200, ContentType: "text/event-stream", Stream: true,
		Events: sseEvents(":", "a", ":", "b", "c", "d", "e", "f", "g")}
	recordExecution(t, st, "r1", "GET", sse)

	// r2: a resposta SSE antiga não vale depois de uma resposta JSON.
	recordExecution(t, st, "r2", "GET", &execution.Response{Status: 200, Stream: true, Events: sseEvents("velho")})
	recordExecution(t, st, "r2", "GET", jsonResponse(200, `{"ok":true}`))

	// r3: a sessão de WebSocket que caiu sem mensagem não esconde a anterior.
	recordExecution(t, st, "r3", "WS", &execution.Response{Status: 101, WebSocket: true, Messages: wsMessages(7)})
	recordExecution(t, st, "r3", "WS", &execution.Response{Status: 0, Error: "recusada"})

	// r4: só batimentos não é amostra; outro método também não.
	recordExecution(t, st, "r4", "GET", &execution.Response{Status: 200, Stream: true, Events: sseEvents(":", ":")})
	recordExecution(t, st, "r5", "POST", &execution.Response{Status: 200, Stream: true, Events: sseEvents("post")})

	// r6: um fluxo gravado sem a marca stream, mas com o Content-Type de
	// eventos, é fluxo; e o mais recente entre WS e SSE vence.
	recordExecution(t, st, "r6", "WS", &execution.Response{Status: 101, WebSocket: true, Messages: wsMessages(1)})
	recordExecution(t, st, "r6", "GET", &execution.Response{Status: 200, ContentType: "text/event-stream; charset=utf-8", Events: sseEvents("novo")})

	got, err := st.LastStreams(ctx, map[string]string{"r1": "get", "r2": "GET", "r3": "GET", "r4": "GET", "r5": "GET", "r6": "GET", "r9": "GET"})
	if err != nil {
		t.Fatal(err)
	}
	if r := got["r1"]; r.WebSocket || r.Method != "GET" || eventNames(r.Events) != "a,b,c,d,e" {
		t.Errorf("r1 = %+v, quer os eventos a,b,c,d,e sem os batimentos", r)
	}
	if r := got["r1"]; len(r.Events) > 0 && (r.Events[0].Data != `{"n":2}` || r.Events[0].Index != 2) {
		t.Errorf("r1 perdeu os campos do evento: %+v", r.Events[0])
	}
	if r := got["r3"]; !r.WebSocket || len(r.Messages) != maxStreamItems || r.Messages[0].Data != "m1" || r.Messages[1].Direction != execution.WSReceived {
		t.Errorf("r3 = %+v, quer as 5 primeiras mensagens da sessão com mensagens", r)
	}
	if r := got["r6"]; r.WebSocket || eventNames(r.Events) != "novo" {
		t.Errorf("r6 = %+v, quer a resposta SSE (a mais recente)", r)
	}
	for _, id := range []string{"r2", "r4", "r5", "r9"} {
		if r, ok := got[id]; ok {
			t.Errorf("%s não devia ter amostra: %+v", id, r)
		}
	}
}

func TestLastStreamsIncludeExecutionSecrets(t *testing.T) {
	st := newStore(t)
	recordExecution(t, st, "r1", "WS", &execution.Response{
		Status: 101, WebSocket: true, Messages: wsMessages(1),
		Request: execution.ExecutedRequest{URL: "ws://x/sala?token=segredo-na-url-123",
			Headers: map[string][]string{"Authorization": {"Bearer segredo-no-header-456"}}},
	})
	got, err := st.LastStreams(t.Context(), map[string]string{"r1": "GET"})
	if err != nil {
		t.Fatal(err)
	}
	secrets := got["r1"].Secrets
	for _, want := range []string{"segredo-na-url-123", "segredo-no-header-456"} {
		if !slices.ContainsFunc(secrets, func(s string) bool { return strings.Contains(s, want) }) {
			t.Errorf("segredos = %q, falta %q", secrets, want)
		}
	}
}

func TestLastStreamsSkipsCorruptedRow(t *testing.T) {
	st := newStore(t)
	ctx := t.Context()
	recordExecution(t, st, "r1", "GET", &execution.Response{Status: 200, Stream: true, Events: sseEvents("bom")})
	recordExecution(t, st, "r2", "GET", &execution.Response{Status: 200, Stream: true, Events: sseEvents("x")})
	recordExecution(t, st, "r3", "WS", &execution.Response{Status: 101, WebSocket: true, Messages: wsMessages(1)})
	if _, err := st.db.ExecContext(ctx, `UPDATE history SET response = '{quebrado' WHERE request_id = 'r2'`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.ExecContext(ctx, `UPDATE history SET response = '{"webSocket":true,"messages":["texto",3]}' WHERE request_id = 'r3'`); err != nil {
		t.Fatal(err)
	}
	got, err := st.LastStreams(ctx, map[string]string{"r1": "GET", "r2": "GET", "r3": "GET"})
	if err != nil {
		t.Fatal(err)
	}
	if eventNames(got["r1"].Events) != "bom" {
		t.Errorf("r1 = %+v", got["r1"])
	}
	if _, ok := got["r2"]; ok {
		t.Errorf("r2 estragada voltou: %+v", got["r2"])
	}
	if _, ok := got["r3"]; ok {
		t.Errorf("r3 sem mensagem de verdade voltou: %+v", got["r3"])
	}
}
