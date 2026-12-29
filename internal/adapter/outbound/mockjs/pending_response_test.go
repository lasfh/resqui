package mockjs

import (
	"encoding/json"
	"testing"

	"github.com/lasfh/resqui/internal/domain/mock"
)

// A resposta de um handle async que se resolveu depois de o pai tratar o
// pedido como pendente (responderResolvidos): o código do mock ainda roda
// nela — o toJSON do corpo —, e ela viaja na linha de um lote de eventos.

// Um setTimeout no toJSON do corpo é do próprio pedido, seja qual for a
// passada da conversa em que a resposta sai: ele é largado com a resposta,
// como os de qualquer handle que responde. Antes o dono era o que sobrava da
// chamada anterior: de ninguém (e a resposta virava o TypeError de "fora do
// handle") ou a conexão do último callback (e o temporizador sobrevivia à
// resposta, com dono alheio).
func TestPendingResponseToJSONUsesRequestOwner(t *testing.T) {
	const code = `globalThis.res = globalThis.res || [];
async function handle(req, ctx) {
  if (req.path === '/p') {
    setTimeout(() => {}, 50000);
    await new Promise((r) => globalThis.res.push(r));
    return { body: { toJSON() { setTimeout(() => { ctx.state.vazou = true; }, 10); return 'ok'; } } };
  }
  if (req.path === '/r') { for (const r of globalThis.res) r(); globalThis.res = []; return { body: 'r' }; }
  return ctx.websocket((ws) => {
    ws.onMessage((m) => { if (m === 'resolve') { for (const r of globalThis.res) r(); globalThis.res = []; } });
  });
}`
	cases := []struct {
		name string
		// resolverAntes resolve o pendente num chamar, antes do lote (a
		// resposta sai na primeira passada); senão é um evento do lote que
		// o resolve (segunda passada).
		resolveBefore bool
		batch         []parentEvent
	}{
		{"resolvido antes, primeira passada", true, []parentEvent{{E: eventMsg, Con: 1, Message: strPtr("x")}}},
		{"resolvido por um evento, segunda passada", false, []parentEvent{{E: eventMsg, Con: 1, Message: strPtr("resolve")}}},
		{"resolvido antes, lote vazio", true, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := testEngine(t, "", programSource{ID: "m", Code: code})
			callStream(t, m, "m", wsRequest("/", ""), 1)
			callStream(t, m, "m", mock.MockHTTPRequest{Method: "GET", Path: "/p"}, 10)
			if tc.resolveBefore {
				callStream(t, m, "m", mock.MockHTTPRequest{Method: "GET", Path: "/r"}, 11)
			}
			responses, _ := deliverLikeParent(t, m, tc.batch)
			respondedAt := false
			for _, actions := range responses {
				for _, a := range actions {
					switch a.A {
					case actionRespond:
						if a.Con != 10 {
							continue
						}
						if a.Error != nil || a.Res == nil {
							t.Fatalf("a resposta do pedido 10 saiu com erro: %+v", a.Error)
						}
						if a.Res.Body != `"ok"` {
							t.Errorf("corpo %q, queria %q", a.Res.Body, `"ok"`)
						}
						respondedAt = true
					case actionArm:
						if a.Tid != 0 && a.Dono != 10 {
							t.Errorf("temporizador %d armado com dono %d: o do toJSON vazou para outro dono", a.Tid, a.Dono)
						}
						if a.Dono == 10 && respondedAt {
							t.Errorf("temporizador %d do pedido 10 sobreviveu à resposta", a.Tid)
						}
					}
				}
			}
			if !respondedAt {
				t.Fatal("o pedido 10 não foi respondido")
			}
			if n := m.hasTimer(10); n {
				t.Error("o pedido 10 respondeu e ainda tem temporizador armado")
			}
		})
	}
}

// O corpo de quase 4 MiB de uma resposta pendente chega inteiro ao pai mesmo
// quando a conversa tem um onClose esperando e um evento que manda 4 MiB: o
// corpo entra no limiar do lote, e o evento fica para a conversa seguinte.
// Antes a linha bruta dava 10 MiB, e responseLine trocava o corpo válido
// pelo erro de corpo para ela caber.
func TestLargePendingResponseBodyDoesNotFailByLine(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: `globalThis.res = globalThis.res || [];
async function handle(req, ctx) {
  if (req.path === '/p') {
    for (const r of globalThis.res) r();
    globalThis.res = [];
    setTimeout(() => {}, 50000);
    await new Promise((r) => globalThis.res.push(r));
    return { body: 'a'.repeat((4 << 20) - 1024) };
  }
  const papel = req.query.papel;
  if (papel === 'sess') for (const c of ctx.connections()) if (c.data.sess) c.close(4000, 'outra');
  return ctx.websocket((ws) => {
    if (papel === 'eco') ws.onMessage(() => { for (let i = 0; i < 4; i++) ws.send('\x01'.repeat(1 << 20)); });
    if (papel === 'sess') {
      ws.data.sess = true;
      ws.onClose(() => { for (const c of ctx.connections()) if (c.id === 99) c.send('\x01'.repeat((511 << 10) - 1)); });
    }
  });
}`})
	callStream(t, m, "m", wsRequest("/", "papel=eco"), 99)
	callStream(t, m, "m", wsRequest("/", "papel=sess"), 1)
	callStream(t, m, "m", wsRequest("/", "papel=sess"), 2) // fecha a 1: um onClose esperando
	callStream(t, m, "m", mock.MockHTTPRequest{Method: "GET", Path: "/p"}, 10)
	callStream(t, m, "m", mock.MockHTTPRequest{Method: "GET", Path: "/p"}, 11) // resolve o 10
	queue := []parentEvent{{E: eventMsg, Con: 99, Message: strPtr("x")}}
	hasMore := true
	body, echoes, fromOnClose := 0, 0, 0
	for round := 0; round < 8 && (len(queue) > 0 || hasMore); round++ {
		r, fatal := m.handleEvents(queue)
		if fatal != nil {
			t.Fatal(fatal)
		}
		msg := workerMessage{T: msgDone, ID: 1, Acoes: r.done.actions, Logs: r.done.logs}
		raw, err := jsonLine(msg)
		if err != nil {
			t.Fatal(err)
		}
		if len(raw) > maxWorkerLine {
			t.Errorf("volta %d: a linha tem %d bytes, acima do teto de %d: algo teria de ser cortado dela", round, len(raw), maxWorkerLine)
		}
		line, err := responseLine(msg)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := validateActions(r.done.actions, func(con uint64) bool { return con > 0 }); err != nil {
			t.Errorf("volta %d: o pai recusaria as ações: %v", round, err)
		}
		var decoded workerMessage
		if err := json.Unmarshal(line, &decoded); err != nil {
			t.Fatal(err)
		}
		for _, a := range decoded.Acoes {
			switch {
			case a.A == actionRespond && a.Con == 10:
				if a.Error != nil || a.Res == nil {
					t.Fatalf("a resposta do pedido 10 virou erro: %+v", a.Error)
				}
				body = len(a.Res.Body)
			case a.A == actionSend && a.Con == 99 && a.Message != nil && len(*a.Message) == 1<<20:
				echoes++
			case a.A == actionSend && a.Con == 99:
				fromOnClose++
			}
		}
		queue = queue[len(queue)-r.deferred:]
		hasMore = r.done.more
	}
	if body != 4<<20-1024 {
		t.Errorf("o corpo do pedido 10 chegou com %d bytes, queria %d", body, 4<<20-1024)
	}
	if echoes != 4 || fromOnClose != 1 {
		t.Errorf("chegaram %d ecos de 1 MiB e %d envios do onClose, queria 4 e 1", echoes, fromOnClose)
	}
	if len(queue) > 0 || hasMore {
		t.Errorf("sobrou trabalho depois de 8 conversas: %d eventos, mais=%v", len(queue), hasMore)
	}
}
