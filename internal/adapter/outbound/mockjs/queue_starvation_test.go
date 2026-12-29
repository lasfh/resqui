package mockjs

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/lasfh/resqui/internal/domain/mock"
)

// Regra de justiça entre filas de lote: maior jejum vai primeiro (máx. 2).

// engineState lê o ctx.state do motor no formato do teste.
func engineState(t *testing.T, m *engine, v any) {
	t.Helper()
	state, failure, err := m.snapshot()
	if err != nil || failure != nil {
		t.Fatalf("instantâneo: %v %+v", err, failure)
	}
	if err := json.Unmarshal([]byte(state), v); err != nil {
		t.Fatalf("estado %s: %v", state, err)
	}
}

// jejuns é o acompanhamento, pelo lado de fora, de quantas conversas
// seguidas cada fila terminou com trabalho esperando sem rodar nada.
type starvations struct {
	streak [numQueues]int
	worst  [numQueues]int
}

func (j *starvations) record(f queue, waiting, ranCount bool) {
	if waiting && !ranCount {
		j.streak[f]++
	} else {
		j.streak[f] = 0
	}
	j.worst[f] = max(j.worst[f], j.streak[f])
}

// slowWithPending: o handle async de /p espera 20 ms e se resolve; as
// mensagens da página ocupam o callback 300 ms cada e voltam em eco.
const slowWithPending = `async function handle(req, ctx) {
  if (req.path === '/p') {
    await new Promise((r) => setTimeout(r, 20));
    for (const c of ctx.connections()) c.send('RESOLVEU');
    ctx.state.resolvido = true;
    return { body: 'ok' };
  }
  return ctx.websocket((ws) => {
    ws.onMessage((m) => { const fim = Date.now() + 300; while (Date.now() < fim) {} ws.send(m); });
  });
}`

// Handle async resolvido deve responder mesmo sob enxurrada de callbacks de 300 ms.
func TestResolvedResponseDoesNotWaitForFloodInEngine(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: slowWithPending})
	callStream(t, m, "m", wsRequest("/", ""), 1)
	r := callStream(t, m, "m", getRequest("/p"), 10)
	if !r.pending {
		t.Fatalf("o handle não ficou pendente: %+v", r)
	}
	n := 0
	msg := func() parentEvent {
		n++
		return parentEvent{E: eventMsg, Con: 1, Message: strPtr(fmt.Sprint("m", n))}
	}
	queue := []parentEvent{{E: eventTimer, Tid: armedTID(t, r.done.actions)}, msg(), msg(), msg(), msg()}
	resolvedAt, respondedAt := -1, -1
	var echoes []string
	for batch := 0; batch < 5 && respondedAt < 0; batch++ {
		rl, fatal := m.handleEvents(queue)
		if fatal != nil {
			t.Fatal(fatal)
		}
		for _, a := range rl.done.actions {
			switch {
			case a.A == actionRespond && a.Con == 10:
				if a.Error != nil || a.Res == nil || a.Res.Body != "ok" {
					t.Fatalf("resposta = %+v, erro %+v", a.Res, a.Error)
				}
				respondedAt = batch
			case a.A == actionSend && a.Con == 1 && *a.Message != "RESOLVEU":
				echoes = append(echoes, *a.Message)
			case a.A == actionClose:
				t.Fatalf("a conexão %d fechou: %+v", a.Con, a)
			}
		}
		var state struct{ Resolvido bool }
		engineState(t, m, &state)
		if state.Resolvido && resolvedAt < 0 {
			resolvedAt = batch
		}
		// A enxurrada continua: os adiados voltam à frente, e a página manda
		// mais, para o lote seguinte ter de novo 1,2 s de callbacks.
		queue = queue[len(queue)-rl.deferred:]
		for len(queue) < 4 {
			queue = append(queue, msg())
		}
	}
	if resolvedAt < 0 || respondedAt < 0 || respondedAt > resolvedAt+2 {
		t.Fatalf("resolveu no lote %d e respondeu no %d (-1: nunca)", resolvedAt, respondedAt)
	}
	for i, e := range echoes {
		if e != fmt.Sprint("m", i+1) {
			t.Fatalf("ecos fora de ordem ou repetidos: %v", echoes)
		}
	}
	t.Logf("resolveu no lote %d, respondeu no %d; %d ecos no caminho", resolvedAt, respondedAt, len(echoes))
}

// Ponta a ponta: handle async resolvido responde durante enxurrada contínua.
func TestResolvedResponseDoesNotWaitForFlood(t *testing.T) {
	s := newSupervisor(t, Config{})
	sv := newStreamServer(t, s, sourceAt("p", "GET", "/p", `async function handle(req, ctx) {
  await new Promise((r) => setTimeout(r, 20));
  for (const c of ctx.connections()) c.send('RESOLVEU');
  return { body: 'ok' };
}`), sourceAt("m", "GET", "/m", `function handle(req, ctx) {
  return ctx.websocket((ws) => {
    ws.onMessage((m) => { const fim = Date.now() + 300; while (Date.now() < fim) {} ws.send(m); });
  });
}`))
	p := dialWS(t, sv.url("ws", "/m"))
	start := time.Now()
	const duration = 20 * time.Second
	stopCh := make(chan struct{})
	stoppedCh := make(chan struct{})
	go func() {
		defer close(stoppedCh)
		tk := time.NewTicker(150 * time.Millisecond)
		defer tk.Stop()
		for i := 0; time.Since(start) < duration; i++ {
			select {
			case <-stopCh:
				return
			case <-tk.C:
			}
			if p.Write(context.Background(), websocket.MessageText, []byte(fmt.Sprint("m", i))) != nil {
				return
			}
		}
	}()
	var resolvedAt, echoes atomic.Int64
	go func() {
		for {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			_, d, err := p.Read(ctx)
			cancel()
			if err != nil {
				return
			}
			if string(d) == "RESOLVEU" {
				resolvedAt.Store(int64(time.Since(start)))
			} else {
				echoes.Add(1)
			}
		}
	}()
	defer func() {
		close(stopCh)
		<-stoppedCh
		_ = p.Close(websocket.StatusNormalClosure, "")
	}()
	// A enxurrada pega ritmo: os lotes já passam de 1 s.
	time.Sleep(time.Second)
	cli := &http.Client{Timeout: 70 * time.Second}
	r, err := cli.Get(sv.url("http", "/p"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	response := time.Since(start)
	if r.StatusCode != http.StatusOK || string(b) != "ok" {
		t.Fatalf("GET /p = %d %q", r.StatusCode, b)
	}
	waitUntil(t, func() bool { return resolvedAt.Load() > 0 })
	wait := response - time.Duration(resolvedAt.Load())
	t.Logf("resolveu aos %v, respondeu aos %v (%v depois); %d ecos até ali; enxurrada até %v",
		time.Duration(resolvedAt.Load()).Round(time.Millisecond), response.Round(time.Millisecond), wait.Round(time.Millisecond),
		echoes.Load(), duration)
	if response >= duration || wait > 3*time.Second {
		t.Errorf("a resposta saiu %v depois de o handle se resolver, aos %v (a enxurrada ia até %v)",
			wait.Round(time.Millisecond), response.Round(time.Millisecond), duration)
	}
	if n := s.deathsOf("c1"); n != 0 {
		t.Errorf("o trabalhador morreu %d vez(es)", n)
	}
}

// singleSession: "uma sessão por usuário" — o handle do aperto de mão fecha as
// sessões anteriores (c.close() no chamar, fora de um lote), e o onClose
// delas fica ocupado 300 ms. A conexão de papel "eco" anota e devolve cada
// mensagem.
const singleSession = `function handle(req, ctx) {
  const papel = req.query.papel;
  if (papel === 'sess') for (const c of ctx.connections()) if (c.data.sess) c.close(4000, 'outra sessão');
  return ctx.websocket((ws) => {
    if (papel === 'eco') ws.onMessage((m) => { (ctx.state.ecos = ctx.state.ecos || []).push(m); ws.send(m); });
    if (papel === 'sess') {
      ws.data.sess = true;
      ws.onClose(() => { const fim = Date.now() + 300; while (Date.now() < fim) {} ctx.state.oc = (ctx.state.oc || 0) + 1; });
    }
  });
}`

// Eventos não sofrem fome mesmo quando reconexões geram onClose a cada lote.
func TestEventsDoNotStarveBehindCallOnClose(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: singleSession})
	callStream(t, m, "m", wsRequest("/", "papel=eco"), 1)
	con := uint64(1)
	reconnect := func() {
		con++
		callStream(t, m, "m", wsRequest("/", "papel=sess"), con)
	}
	reconnect()
	const conversations = 6
	var evs []parentEvent
	var ranCounts []int
	var j starvations
	fullDeferred := 0
	for n := range conversations {
		for range 4 {
			reconnect()
		}
		evs = append(evs, parentEvent{E: eventMsg, Con: 1, Message: strPtr(fmt.Sprint("e", n))})
		r, fatal := m.handleEvents(evs)
		if fatal != nil {
			t.Fatal(fatal)
		}
		if _, err := validateActions(r.done.actions, func(c uint64) bool { return c > 0 }); err != nil {
			t.Fatalf("o pai mataria o trabalhador honesto: %v", err)
		}
		ranCount := len(evs) - r.deferred
		ranCounts = append(ranCounts, ranCount)
		evs = evs[ranCount:]
		j.record(queueEvents, len(evs) > 0, ranCount > 0)
		if ranCount == 0 && r.deferred > 0 {
			fullDeferred++
		} else {
			fullDeferred = 0
		}
		if fullDeferred >= 3 || j.streak[queueEvents] > 2 {
			t.Fatalf("os eventos ficaram %d conversas seguidas sem rodar (eventos por lote %v)", j.streak[queueEvents], ranCounts)
		}
	}
	var state struct {
		Ecos []string
		Oc   int
	}
	engineState(t, m, &state)
	// Os que ficaram rodam assim que a tempestade passa.
	deliverLikeParent(t, m, evs)
	var end struct{ Ecos []string }
	engineState(t, m, &end)
	want := make([]string, conversations)
	for i := range want {
		want[i] = fmt.Sprint("e", i)
	}
	if !slices.Equal(end.Ecos, want) {
		t.Fatalf("ecos = %v", end.Ecos)
	}
	// Na tempestade, os eventos rodaram em pelo menos metade das conversas, e
	// os onClose também andaram.
	with := 0
	for _, r := range ranCounts {
		if r > 0 {
			with++
		}
	}
	if ranCounts[0]+ranCounts[1]+ranCounts[2] == 0 || with < conversations/2 || state.Oc == 0 {
		t.Fatalf("eventos por lote %v, %d onClose na tempestade", ranCounts, state.Oc)
	}
	t.Logf("eventos por lote na tempestade %v; %d onClose rodaram nela", ranCounts, state.Oc)
}

// threeQueues: cada resposta de /p tem um toJSON de 600 ms, cada onClose das
// conexões de papel "sai" e cada mensagem ocupam 600 ms; todos anotam no
// estado, na ordem em que rodam.
const threeQueues = `async function handle(req, ctx) {
  const ocupar = () => { const t0 = Date.now(); while (Date.now() - t0 < 600) {} };
  const anotar = (o) => { (ctx.state.ordem = ctx.state.ordem || []).push(o); };
  if (req.path === '/p') {
    const n = req.query.n;
    await new Promise((r) => setTimeout(r, 10));
    return { body: { toJSON() { ocupar(); anotar('R' + n); return { n }; } } };
  }
  return ctx.websocket((ws) => {
    ws.onMessage((m) => { ocupar(); anotar('E' + m); });
    if (req.query.sai) ws.onClose(() => { ocupar(); anotar('C' + ws.id); });
  });
}`

// As três filas saturando ao mesmo tempo: três respostas com toJSON de
// 600 ms, três onClose de 600 ms e quatro mensagens de 600 ms, tudo esperando
// desde a primeira conversa — cabem duas chamadas por conversa. Contada por
// fila, pelo lado de fora: nenhuma fica 3 conversas seguidas com trabalho
// esperando sem começar uma chamada, e o jejum do motor nunca passa de 2.
// Nada se perde nem roda duas vezes, e as mensagens rodam na ordem, tanto
// na conversa em que os eventos vão por último quanto na que vão primeiro.
func TestThreeSaturatedQueuesRunEveryThreeConversations(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: threeQueues})
	callStream(t, m, "m", wsRequest("/", ""), 1)
	var evs []parentEvent
	for con := uint64(10); con <= 12; con++ {
		r := callStream(t, m, "m", mock.MockHTTPRequest{Method: "GET", Path: "/p", Query: fmt.Sprint("n=", con)}, con)
		if !r.pending {
			t.Fatalf("o handle %d não ficou pendente: %+v", con, r)
		}
		evs = append(evs, parentEvent{E: eventTimer, Tid: armedTID(t, r.done.actions)})
	}
	for con := uint64(2); con <= 4; con++ {
		callStream(t, m, "m", wsRequest("/", "sai=1"), con)
		evs = append(evs, parentEvent{E: eventClosed, Con: con, Code: 1000})
	}
	for i := 1; i <= 4; i++ {
		evs = append(evs, parentEvent{E: eventMsg, Con: 1, Message: strPtr(fmt.Sprint(i))})
	}
	var j starvations
	var responded []uint64
	var lines []string
	eventsFirst, eventsLast := false, false
	onClose := 0
	hasMore := false
	for n := 0; len(evs) > 0 || hasMore; n++ {
		if n > 20 {
			t.Fatal("não terminou em 20 conversas")
		}
		order := m.queueOrder()
		r, fatal := m.handleEvents(evs)
		if fatal != nil {
			t.Fatal(fatal)
		}
		if _, err := validateActions(r.done.actions, func(c uint64) bool { return c > 0 }); err != nil {
			t.Fatalf("o pai mataria o trabalhador honesto: %v", err)
		}
		responses := 0
		for _, a := range r.done.actions {
			switch a.A {
			case actionRespond:
				if a.Error != nil || a.Res == nil || a.Res.Body != fmt.Sprintf(`{"n":"%d"}`, a.Con) {
					t.Fatalf("a resposta de %d = %+v, erro %+v", a.Con, a.Res, a.Error)
				}
				responded = append(responded, a.Con)
				responses++
			case actionClose:
				t.Fatalf("a conexão %d fechou: %+v", a.Con, a)
			}
		}
		var state struct{ Ordem []string }
		engineState(t, m, &state)
		now := 0
		for _, o := range state.Ordem {
			if strings.HasPrefix(o, "C") {
				now++
			}
		}
		ranCount := len(evs) - r.deferred
		if ranCount > 0 && order[0] == queueEvents {
			eventsFirst = true
		}
		if ranCount > 0 && order[numQueues-1] == queueEvents {
			eventsLast = true
		}
		evs = evs[ranCount:]
		hasMore = r.done.more
		// Da primeira conversa em diante, as três respostas e os três onClose
		// já estão esperando (os temporizadores vencem e as conexões fecham
		// nela).
		j.record(queueResponses, len(responded) < 3, responses > 0)
		j.record(queueOnClose, now < 3, now > onClose)
		j.record(queueEvents, len(evs) > 0, ranCount > 0)
		lines = append(lines, fmt.Sprintf("%d: ordem %v, respostas %d, onClose %d, eventos %d, jejum %v",
			n, order, responses, now-onClose, ranCount, m.starvation))
		onClose = now
		for f := range numQueues {
			if j.streak[f] > 2 || m.starvation[f] > 2 {
				t.Fatalf("a fila %d ficou %d conversas seguidas sem rodar (jejum %v):\n%s", f, j.streak[f], m.starvation,
					strings.Join(lines, "\n"))
			}
		}
	}
	t.Logf("por conversa:\n%s", strings.Join(lines, "\n"))
	var state struct{ Ordem []string }
	engineState(t, m, &state)
	var es, rs, cs []string
	for _, o := range state.Ordem {
		switch o[0] {
		case 'E':
			es = append(es, o)
		case 'R':
			rs = append(rs, o)
		case 'C':
			cs = append(cs, o)
		}
	}
	slices.Sort(rs)
	slices.Sort(cs)
	if fmt.Sprint(es) != "[E1 E2 E3 E4]" || fmt.Sprint(rs) != "[R10 R11 R12]" || fmt.Sprint(cs) != "[C2 C3 C4]" {
		t.Fatalf("ordem = %v", state.Ordem)
	}
	slices.Sort(responded)
	if fmt.Sprint(responded) != "[10 11 12]" {
		t.Fatalf("responderam %v", responded)
	}
	// A saturação existiu: cada fila ficou pelo menos uma conversa sem rodar.
	for f := range numQueues {
		if j.worst[f] == 0 {
			t.Errorf("a fila %d nunca esperou: o teste não saturou as filas", f)
		}
	}
	if !eventsFirst || !eventsLast {
		t.Errorf("os eventos rodaram indo primeiro %v e indo por último %v", eventsFirst, eventsLast)
	}
}

// O jejum é do runtime: o código salvo de novo (uma carga nova) começa do
// zero, e o chamar não mexe nele.
func TestStarvationStartsAtZeroAndUnchangedByCall(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: singleSession})
	if m.starvation != [numQueues]int{} {
		t.Fatalf("jejum no começo = %v", m.starvation)
	}
	callStream(t, m, "m", wsRequest("/", "papel=eco"), 1)
	callStream(t, m, "m", wsRequest("/", "papel=sess"), 2)
	for con := uint64(3); con <= 6; con++ {
		callStream(t, m, "m", wsRequest("/", "papel=sess"), con)
	}
	// Quatro onClose de 300 ms enchem a conversa: o eco volta adiado.
	r, fatal := m.handleEvents([]parentEvent{{E: eventMsg, Con: 1, Message: strPtr("a")}})
	if fatal != nil || r.deferred != 1 {
		t.Fatalf("eventos: %v, adiados %d", fatal, r.deferred)
	}
	if m.starvation != [numQueues]int{0, 0, 1} {
		t.Fatalf("jejum = %v", m.starvation)
	}
	callStream(t, m, "m", wsRequest("/", "papel=sess"), 7)
	if m.starvation != [numQueues]int{0, 0, 1} {
		t.Fatalf("o chamar mexeu no jejum: %v", m.starvation)
	}
	if o := m.queueOrder(); o != [numQueues]queue{queueEvents, queueResponses, queueOnClose} {
		t.Fatalf("ordem = %v", o)
	}
}
