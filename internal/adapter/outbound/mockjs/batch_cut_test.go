package mockjs

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/lasfh/resqui/internal/adapter/outbound/mockserver"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
)

// Cada chamada mantém seu próprio teto mesmo em lotes mistos; o trabalhador
// corta o lote nos limiares para a resposta caber na linha.

// entregarComoOPai simula o laço do pai, reenviando adiados à frente e
// verificando o limite da linha e o invariante de jejum (máx. 2 conversas).
func deliverLikeParent(t *testing.T, m *engine, evs []parentEvent) (responses [][]action, ranCounts []int) {
	t.Helper()
	hasMore := false
	fullDeferred := 0
	for rounds := 0; rounds == 0 || len(evs) > 0 || hasMore; rounds++ {
		if rounds > 1000 {
			t.Fatal("o lote não terminou em mil voltas")
		}
		r, fatal := m.handleEvents(evs)
		if fatal != nil {
			t.Fatalf("eventos: %v", fatal)
		}
		if r.deferred < 0 || r.deferred > len(evs) {
			t.Fatalf("adiados %d de %d", r.deferred, len(evs))
		}
		if _, err := validateActions(r.done.actions, func(con uint64) bool { return con > 0 }); err != nil {
			t.Fatalf("o pai mataria o trabalhador honesto: %v", err)
		}
		line, err := responseLine(workerMessage{T: msgDone, ID: 1, Acoes: r.done.actions, Logs: r.done.logs})
		if err != nil || len(line) > maxWorkerLine {
			t.Fatalf("resposta de %d bytes, %v", len(line), err)
		}
		if len(evs) > 0 && r.deferred == len(evs) {
			fullDeferred++
		} else {
			fullDeferred = 0
		}
		if fullDeferred >= 3 {
			t.Fatalf("o lote não vazio voltou inteiro como adiados %d vezes seguidas", fullDeferred)
		}
		if j := slices.Max(m.starvation[:]); j > 2 {
			t.Fatalf("jejum %v: uma fila passou de 2 conversas sem rodar", m.starvation)
		}
		responses = append(responses, r.done.actions)
		ranCounts = append(ranCounts, len(evs)-r.deferred)
		evs = evs[len(evs)-r.deferred:]
		hasMore = r.done.more
	}
	return responses, ranCounts
}

// armedTID é o tid do primeiro armar das ações.
func armedTID(t *testing.T, actions []action) uint64 {
	t.Helper()
	for _, a := range actions {
		if a.A == actionArm {
			return a.Tid
		}
	}
	t.Fatalf("nenhum temporizador armado: %+v", actions)
	return 0
}

// A reprodução do verificador, no motor: cinco mensagens de 1 MiB de uma
// página ao eco (o exemplo 3, conexão 1) e o vencimento do relógio de OUTRA
// conexão (2), tudo num lote que o pai monta (dentro de maxBatchBytes).
// Antes, os ecos gastavam o teto de 4 MiB do lote e o 'tic' de 3 bytes
// levava "RangeError: too much data sent in one call", fechando a conexão 2
// com 1011. Agora cada callback tem o seu teto: os cinco ecos e o 'tic'
// saem, ninguém fecha, e o lote é cortado depois de cada eco cheio.
func TestConnectionBurstDoesNotExhaustNeighborLimit(t *testing.T) {
	m, failures := testEngine(t, "", programSource{ID: "e", Code: example3}, programSource{ID: "r", Code: clock})
	if len(failures) > 0 {
		t.Fatal(failures)
	}
	if r := callStream(t, m, "e", wsRequest("/e", ""), 1); r.stream == nil {
		t.Fatalf("abrir o eco = %+v", r)
	}
	r := callStream(t, m, "r", wsRequest("/r", ""), 2)
	tid := armedTID(t, r.done.actions)
	var evs []parentEvent
	var sent []string
	for i := range 5 {
		msg := fmt.Sprintf("%d", i) + strings.Repeat("x", maxStreamMessage-1)
		sent = append(sent, msg)
		evs = append(evs, parentEvent{E: eventMsg, Con: 1, Message: &msg})
	}
	evs = append(evs, parentEvent{E: eventTimer, Tid: tid})
	// O pai de hoje não junta as cinco num lote (maxBatchBytes), mas o
	// trabalhador não conta com isso: ele recebe o lote que vier (o de um
	// pai de antes, o de um teste) e se protege sozinho.
	responses, ranCounts := deliverLikeParent(t, m, evs)
	var echoes, ticks []string
	for _, actions := range responses {
		for _, a := range actions {
			switch {
			case a.A == actionClose:
				t.Fatalf("a conexão %d fechou: %d %q", a.Con, a.Code, a.Reason)
			case a.A == actionSend && a.Con == 1:
				echoes = append(echoes, *a.Message)
			case a.A == actionSend && a.Con == 2:
				ticks = append(ticks, *a.Message)
			}
		}
	}
	if len(echoes) != 5 || fmt.Sprint(ticks) != "[tic]" {
		t.Fatalf("%d ecos, tics %v", len(echoes), ticks)
	}
	for i := range echoes {
		if echoes[i] != sent[i] {
			t.Fatalf("o eco %d veio fora de ordem ou diferente", i)
		}
	}
	// Cada eco cheio passa do limiar de bytes: um por lote, e o tique no
	// último.
	if fmt.Sprint(ranCounts) != "[1 1 1 1 1 1]" {
		t.Errorf("eventos por lote = %v", ranCounts)
	}
}

// O mesmo com mensagens pequenas que o código amplia: cinco mensagens de um
// byte, que o pai junta num lote só, e cada callback manda 1 MiB. É o corte
// do trabalhador, e não o teto do lote do pai, que segura a resposta: sem
// ele, o quinto callback passaria de 4 MiB juntados — e, contado por lote, o
// 'tic' do vizinho levaria o RangeError.
func TestAmplifiedSmallMessagesDoNotExhaustNeighborLimit(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "a", Code: `function handle(req, ctx) {
  return ctx.websocket((ws) => { ws.onMessage((m) => ws.send(m.repeat(1 << 20))); });
}`}, programSource{ID: "r", Code: clock})
	callStream(t, m, "a", wsRequest("/a", ""), 1)
	tid := armedTID(t, callStream(t, m, "r", wsRequest("/r", ""), 2).done.actions)
	var evs []parentEvent
	for i := range 5 {
		evs = append(evs, parentEvent{E: eventMsg, Con: 1, Message: strPtr(fmt.Sprint(i))})
	}
	evs = append(evs, parentEvent{E: eventTimer, Tid: tid})
	if send, _ := splitBatch(evs); len(send) != len(evs) {
		t.Fatalf("o pai mandaria o lote em partes: %d de %d", len(send), len(evs))
	}
	responses, ranCounts := deliverLikeParent(t, m, evs)
	var arrived []string
	for _, actions := range responses {
		for _, a := range actions {
			if a.A == actionClose {
				t.Fatalf("a conexão %d fechou: %d %q", a.Con, a.Code, a.Reason)
			}
			arrived = append(arrived, fmt.Sprintf("%d:%c", a.Con, (*a.Message)[0]))
		}
	}
	if strings.Join(arrived, " ") != "1:0 1:1 1:2 1:3 1:4 2:t" || fmt.Sprint(ranCounts) != "[1 1 1 1 1 1]" {
		t.Fatalf("chegou %v, eventos por lote %v", arrived, ranCounts)
	}
}

// De ponta a ponta, com o trabalhador de verdade: a página manda cinco
// mensagens de 1 MiB ao eco enquanto outra conexão da coleção, de outro
// cliente e de outro mock, recebe um 'tic' a cada 50 ms. A testemunha
// continua aberta e recebendo; a página recebe os ecos. A fila de saída da
// página (2 MiB) pode fechá-la com 1008 se o cliente não ler a tempo — é a
// regra da fila, documentada —; o que não pode é o 1011 do RangeError, em
// nenhuma das duas: nenhum callback passou de 4 MiB.
func TestPageBurstDoesNotCloseNeighbor(t *testing.T) {
	s := newSupervisor(t, Config{})
	sv := newStreamServer(t, s, sourceAt("e", "GET", "/e", example3), sourceAt("r", "GET", "/r", clock))
	witness := dialWS(t, sv.url("ws", "/r"))
	if _, m := readWS(t, witness); m != "tic" {
		t.Fatalf("testemunha = %q", m)
	}
	page := dialWS(t, sv.url("ws", "/e"))
	page.SetReadLimit(2 << 20)
	if _, m := readWS(t, page); m != "conectado" {
		t.Fatalf("página = %q", m)
	}
	var sent [][]byte
	for i := range 5 {
		sent = append(sent, append([]byte{byte('0' + i)}, bytes.Repeat([]byte{'x'}, maxStreamMessage-1)...))
	}
	go func() {
		for _, msg := range sent {
			if page.Write(context.Background(), websocket.MessageText, msg) != nil {
				return
			}
		}
	}()
	// A testemunha lê em paralelo, do começo ao fim.
	witnessDone := make(chan error, 1)
	stopCh := make(chan struct{})
	go func() {
		for {
			select {
			case <-stopCh:
				witnessDone <- nil
				return
			default:
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*callTimeout)
			_, d, err := witness.Read(ctx)
			cancel()
			if err != nil {
				witnessDone <- err
				return
			}
			if string(d) != "tic" {
				witnessDone <- fmt.Errorf("a testemunha leu %q", d)
				return
			}
		}
	}()
	for i := range sent {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_, d, err := page.Read(ctx)
		cancel()
		if err != nil {
			var ce websocket.CloseError
			if asCloseError(err, &ce) && ce.Code == websocket.StatusPolicyViolation {
				t.Logf("a página fechou com 1008 no eco %d: a fila de saída de 2 MiB encheu (regra da fila)", i)
				break
			}
			t.Fatalf("eco %d: %v", i, err)
		}
		if !bytes.Equal(d, sent[i]) {
			t.Fatalf("o eco %d veio fora de ordem ou diferente", i)
		}
	}
	time.Sleep(200 * time.Millisecond)
	close(stopCh)
	if err := <-witnessDone; err != nil {
		var ce websocket.CloseError
		if asCloseError(err, &ce) {
			t.Fatalf("a testemunha fechou com %d %q", ce.Code, ce.Reason)
		}
		t.Fatalf("testemunha: %v", err)
	}
	if n := s.deathsOf("c1"); n != 0 {
		t.Errorf("o trabalhador morreu %d vez(es)", n)
	}
}

// Sessenta e quatro eventos pequenos em que cada callback manda cinco
// mensagens à mesma conexão: 320 envios num lote, acima dos 256 de uma
// chamada — que cada callback respeita. Antes, o 52º callback levava
// "RangeError: too many messages to one connection in one call" e fechava a
// conexão com 1011. Agora tudo chega, na ordem, e o lote é cortado em 130
// envios à conexão (o limiar de 128 e mais um callback), que cabem na fila
// de saída dela.
func TestSmallCallbacksToSameConnectionDoNotSumLimit(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: fivePerMessage})
	callStream(t, m, "m", wsRequest("/", ""), 1)
	var evs []parentEvent
	for i := range maxBatchEvents {
		evs = append(evs, parentEvent{E: eventMsg, Con: 1, Message: strPtr(fmt.Sprintf("m%02d", i))})
	}
	responses, ranCounts := deliverLikeParent(t, m, evs)
	var arrived []string
	for _, actions := range responses {
		sends := 0
		for _, a := range actions {
			if a.A != actionSend {
				t.Fatalf("ação %s: %+v", a.A, a)
			}
			sends++
			arrived = append(arrived, *a.Message)
		}
		if sends > maxOutboundQueue {
			t.Errorf("um lote mandou %d envios à conexão: passa da fila de saída (%d)", sends, maxOutboundQueue)
		}
	}
	var want []string
	for i := range maxBatchEvents {
		for k := range 5 {
			want = append(want, fmt.Sprintf("m%02d:%d", i, k))
		}
	}
	if strings.Join(arrived, " ") != strings.Join(want, " ") {
		t.Fatalf("chegou fora de ordem ou faltando: %d de %d", len(arrived), len(want))
	}
	if fmt.Sprint(ranCounts) != "[26 26 12]" {
		t.Errorf("eventos por lote = %v", ranCounts)
	}
}

// fivePerMessage responde cada mensagem com cinco, numeradas.
const fivePerMessage = `function handle(req, ctx) {
  return ctx.websocket((ws) => {
    ws.onMessage((m) => { for (let i = 0; i < 5; i++) ws.send(m + ':' + i); });
  });
}`

// registro anota, no estado, cada callback que roda: é por ele que o teste
// vê que nenhum evento adiado se perde nem roda duas vezes.
const recorder = `function handle(req, ctx) {
  const papel = req.query.papel;
  return ctx.websocket((ws) => {
    const anotar = (o) => { (ctx.state.ordem = ctx.state.ordem || []).push(o); };
    if (papel === 'grande') ws.onMessage((m) => { anotar('grande ' + m.length); ws.send('y'.repeat(600 << 10)); });
    if (papel === 'relogio') setInterval(() => anotar('tic'), 1000);
    if (papel === 'sai') ws.onClose((c) => anotar('fechou ' + c));
    if (papel === 'eco') ws.onMessage((m) => { anotar('eco ' + m); ws.send(m); });
  });
}`

// O corte do lote: os eventos depois do que passou do limiar voltam ao pai
// como adiados, na ordem — o vencimento de um intervalo, o fechamento de uma
// conexão e as mensagens —, e rodam nos lotes seguintes: nenhum se perde,
// nenhum roda duas vezes. O onClose roda no fim da conversa em que a conexão
// fechou, se ainda couber; a que passou do limiar o deixa para a seguinte,
// que o roda PRIMEIRO, antes dos eventos dela ('fechou 1001' antes de
// 'eco d').
func TestBatchCutReturnsDeferredInOrder(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: recorder})
	callStream(t, m, "m", wsRequest("/", "papel=grande"), 1)
	tid := armedTID(t, callStream(t, m, "m", wsRequest("/", "papel=relogio"), 2).done.actions)
	callStream(t, m, "m", wsRequest("/", "papel=sai"), 3)
	callStream(t, m, "m", wsRequest("/", "papel=eco"), 4)
	evs := []parentEvent{
		{E: eventMsg, Con: 1, Message: strPtr("a")},
		{E: eventTimer, Tid: tid},
		{E: eventClosed, Con: 3, Code: 1001},
		{E: eventMsg, Con: 4, Message: strPtr("b")},
		{E: eventMsg, Con: 1, Message: strPtr("cc")},
		{E: eventMsg, Con: 4, Message: strPtr("d")},
	}
	r, fatal := m.handleEvents(evs)
	if fatal != nil {
		t.Fatal(fatal)
	}
	// 600 KiB passam do limiar de 512 KiB: o primeiro roda sozinho.
	if r.deferred != len(evs)-1 || len(r.done.actions) != 1 {
		t.Fatalf("adiados %d, ações %d", r.deferred, len(r.done.actions))
	}
	responses, ranCounts := deliverLikeParent(t, m, evs[1:])
	if fmt.Sprint(ranCounts) != "[4 1]" {
		t.Errorf("eventos por lote = %v", ranCounts)
	}
	echoes := 0
	for _, actions := range responses {
		for _, a := range actions {
			if a.A == actionSend && a.Con == 4 {
				echoes++
			}
		}
	}
	state, _, _ := m.snapshot()
	if want := `{"ordem":["grande 1","tic","eco b","grande 2","fechou 1001","eco d"]}`; state != want || echoes != 2 {
		t.Fatalf("estado = %s, %d ecos", state, echoes)
	}
	// O intervalo continua armado, e vence de novo uma vez só.
	runBatch(t, m, parentEvent{E: eventTimer, Tid: tid})
	if state, _, _ := m.snapshot(); !strings.HasSuffix(state, `"eco d","tic"]}`) {
		t.Fatalf("estado = %s", state)
	}
}

// closeWithPayload: o onClose de cada conexão manda 600 KiB às que ficam.
const closeWithPayload = `function handle(req, ctx) {
  return ctx.websocket((ws) => {
    ws.onClose(() => {
      (ctx.state.fechados = ctx.state.fechados || []).push(ws.id);
      for (const c of ctx.connections()) c.send('z'.repeat(600 << 10));
    });
  });
}`

// Os onClose de um lote também são chamadas, cada uma com o seu teto, e o
// limiar vale entre eles: o que não coube fica para a próxima conversa, e o
// trabalhador avisa o pai (mais) para ela vir mesmo sem evento.
func TestOnCloseAfterThresholdWaitsForNextConversation(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: closeWithPayload})
	for con := uint64(1); con <= 4; con++ {
		callStream(t, m, "m", wsRequest("/", ""), con)
	}
	// Três conexões saem no mesmo lote, e cada onClose manda 600 KiB à que
	// fica: o primeiro já passa do limiar, e os outros dois rodam um por
	// conversa.
	r, fatal := m.handleEvents([]parentEvent{{E: eventClosed, Con: 1, Code: 1000}, {E: eventClosed, Con: 2, Code: 1000},
		{E: eventClosed, Con: 3, Code: 1000}})
	if fatal != nil || r.deferred != 0 {
		t.Fatalf("eventos: %v, adiados %d", fatal, r.deferred)
	}
	if !r.done.more {
		t.Fatal("sobraram onClose e o trabalhador não avisou o pai")
	}
	state, _, _ := m.snapshot()
	if state != `{"fechados":[1]}` {
		t.Fatalf("estado depois do primeiro lote = %s", state)
	}
	responses, _ := deliverLikeParent(t, m, nil)
	if len(responses) == 0 {
		t.Fatal("nenhuma conversa a mais")
	}
	if state, _, _ := m.snapshot(); state != `{"fechados":[1,2,3]}` {
		t.Fatalf("estado no fim = %s", state)
	}
}

// O teto continua valendo para UM callback: o que sozinho passa de 4 MiB, de
// 1000 ações ou de 256 envios a uma conexão leva o RangeError e só a conexão
// dele fecha (1011); o relógio da vizinha, no mesmo lote, segue.
func TestSingleCallbackOverLimitGetsRangeError(t *testing.T) {
	cases := []struct{ name, code, substr string }{
		{"4 MiB", `for (let i = 0; i < 5; i++) ws.send('x'.repeat(1 << 20))`, "RangeError: too much data sent in one call (max 4194304 bytes)"},
		{"1000 ações", `for (let i = 0; i < 501; i++) clearTimeout(setTimeout(() => {}, 10))`, "RangeError: too many messages in one call (max 1000)"},
		{"256 envios", `for (let i = 0; i < 257; i++) ws.send('x')`, "RangeError: too many messages to one connection in one call (max 256)"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m, failures := testEngine(t, "",
				programSource{ID: "g", Code: "function handle(req, ctx) { return ctx.websocket((ws) => { ws.onMessage(() => { " + c.code + " }); }) }"},
				programSource{ID: "r", Code: clock})
			if len(failures) > 0 {
				t.Fatal(failures)
			}
			callStream(t, m, "g", wsRequest("/", ""), 1)
			tid := armedTID(t, callStream(t, m, "r", wsRequest("/", ""), 2).done.actions)
			responses, _ := deliverLikeParent(t, m, []parentEvent{{E: eventMsg, Con: 1, Message: strPtr("vai")}, {E: eventTimer, Tid: tid}})
			var closedList []string
			tic := false
			for _, actions := range responses {
				for _, a := range actions {
					switch {
					case a.A == actionClose:
						closedList = append(closedList, fmt.Sprintf("%d %d %s", a.Con, a.Code, a.Reason))
					case a.A == actionSend && a.Con == 2:
						tic = tic || *a.Message == "tic"
					}
				}
			}
			if len(closedList) != 1 || !strings.HasPrefix(closedList[0], "1 1011 ") || !strings.Contains(closedList[0], truncateUTF8(c.substr, maxFailureReason)) || !tic {
				t.Fatalf("fechados %q, tic %v", closedList, tic)
			}
		})
	}
}

// Do lado do pai: o vencimento de um intervalo que volta adiado fica no
// lugar dele, à frente, e não se soma ao vencimento novo que caiu na fila
// enquanto o lote rodava — o intervalo não acumula, como no navegador, e o
// callback não roda duas vezes seguidas. A ordem dos adiados é a do lote, e
// os de outra época não voltam.
func TestDeferredIntervalDoesNotAccumulateInQueue(t *testing.T) {
	s := New(Config{Log: discard})
	l := stoppedCollection(s, "c1").loop
	defer l.shutdown(1001, reasonDisabled)
	con := l.nextConnID()
	if _, reject := l.open(con, &streamOutput{Kind: mockserver.StreamWebSocket}, i18n.PtBR); reject != opened {
		t.Fatal("não abriu")
	}
	l.mu.Lock()
	l.armLocked(&action{A: actionArm, Tid: 7, Ms: 3_600_000, Rep: true, Dono: con})
	l.armLocked(&action{A: actionArm, Tid: 8, Ms: 3_600_000, Dono: con})
	interval := l.timers[7]
	l.mu.Unlock()
	// O vencimento entra na fila, e o lote o tira junto de uma mensagem e de
	// um fechamento.
	l.fired(interval)
	l.mu.Lock()
	l.queue = append(l.queue, queueItem{ev: parentEvent{E: eventMsg, Con: con, Message: strPtr("m")}},
		queueItem{ev: parentEvent{E: eventClosed, Con: 99, Code: 1000}})
	l.mu.Unlock()
	batch, epoch, ok := l.dequeue()
	if !ok || len(batch) != 3 {
		t.Fatalf("lote = %+v", batch)
	}
	// Enquanto o lote rodava, o intervalo venceu de novo (ele saiu da fila em
	// tirar) e o temporizador de uma vez, também.
	l.mu.Lock()
	oneShot := l.timers[8]
	l.mu.Unlock()
	l.fired(interval)
	l.fired(oneShot)
	l.requeueDeferred(batch, epoch)
	var q []string
	l.mu.Lock()
	for _, it := range l.queue {
		q = append(q, fmt.Sprintf("%s:%d", it.ev.E, it.ev.Tid+it.ev.Con))
	}
	inQueue := interval.queued
	l.mu.Unlock()
	if strings.Join(q, " ") != fmt.Sprintf("tempo:7 msg:%d fechou:99 tempo:8", con) || !inQueue {
		t.Fatalf("fila = %v, naFila %v", q, inQueue)
	}
	// Os de outra época não voltam.
	l.reset(1012, reasonChanged)
	l.requeueDeferred([]parentEvent{{E: eventMsg, Con: con, Message: strPtr("velho")}}, epoch)
	l.mu.Lock()
	n := len(l.queue)
	l.mu.Unlock()
	if n != 0 {
		t.Fatalf("%d eventos de outra época voltaram", n)
	}
}

// O Testar com a rajada de (TestConnectionBurstDoesNotExhaustNeighborLimit):
// cinco mensagens de 1 MiB no mesmo instante e um intervalo de 50 ms que
// manda 'tic', na mesma conexão. Os ecos e os tiques chegam; ninguém leva o
// RangeError, e a sessão vai até o horizonte.
func TestTryBurstDoesNotExhaustTimerLimit(t *testing.T) {
	s := newSupervisor(t, Config{})
	var inputs []dommock.MockTryInput
	var sent []string
	for i := range 5 {
		msg := fmt.Sprintf("%d", i) + strings.Repeat("x", maxStreamMessage-1)
		sent = append(sent, msg)
		inputs = append(inputs, dommock.MockTryInput{AtMS: 100, Text: &msg})
	}
	r := s.Try(context.Background(), dommock.MockTryRequest{Code: `function handle(req, ctx) {
  return ctx.websocket((ws) => {
    ws.onMessage((m) => ws.send(m));
    setInterval(() => ws.send('tic'), 50);
  });
}`, Path: "/", Request: wsRequest("/", ""), Stream: &dommock.MockTryStream{HorizonMS: 1000, Inputs: inputs}})
	if r.Error != nil || r.Close != nil || r.End != dommock.MockTryEndHorizon {
		t.Fatalf("resultado: erro %+v, close %+v, fim %q, logs %q", r.Error, r.Close, r.End, r.Logs)
	}
	var echoes []string
	ticks := 0
	for _, m := range r.Messages {
		switch {
		case m.Direction == execution.WSReceived && m.Data == "tic":
			ticks++
		case m.Direction == execution.WSReceived:
			echoes = append(echoes, m.Data)
		}
	}
	if len(echoes) != 5 || ticks != 20 {
		t.Fatalf("%d ecos, %d tiques", len(echoes), ticks)
	}
	for i := range echoes {
		if echoes[i] != sent[i] {
			t.Fatalf("o eco %d veio fora de ordem ou diferente", i)
		}
	}
}

// O Testar com (TestSmallCallbacksToSameConnectionDoNotSumLimit): 64
// mensagens no mesmo instante, cada uma respondida com cinco. Tudo chega,
// na ordem, sem RangeError.
func TestTrySmallCallbacksToSameConnection(t *testing.T) {
	s := newSupervisor(t, Config{})
	var inputs []dommock.MockTryInput
	var want []string
	for i := range maxBatchEvents {
		m := fmt.Sprintf("m%02d", i)
		inputs = append(inputs, dommock.MockTryInput{AtMS: 100, Text: &m})
		for k := range 5 {
			want = append(want, fmt.Sprintf("%s:%d", m, k))
		}
	}
	r := s.Try(context.Background(), dommock.MockTryRequest{Code: fivePerMessage, Path: "/", Request: wsRequest("/", ""),
		Stream: &dommock.MockTryStream{Inputs: inputs}})
	if r.Error != nil || r.Close != nil || r.End != dommock.MockTryEndIdle {
		t.Fatalf("resultado: erro %+v, close %+v, fim %q, logs %q", r.Error, r.Close, r.End, r.Logs)
	}
	var arrived []string
	sent := 0
	for _, m := range r.Messages {
		if m.Direction == execution.WSReceived {
			arrived = append(arrived, m.Data)
		} else {
			sent++
		}
	}
	if sent != maxBatchEvents || strings.Join(arrived, " ") != strings.Join(want, " ") {
		t.Fatalf("%d enviadas; chegaram %d de %d, ou fora de ordem", sent, len(arrived), len(want))
	}
}

// Um Text de entrada do Testar que não é UTF-8 válido não derruba o
// trabalhador avulso: vai como o JSON da API o deixaria, com U+FFFD.
func TestTryNonUTF8Text(t *testing.T) {
	s := newSupervisor(t, Config{})
	bad := "a\xffb"
	r := s.Try(context.Background(), dommock.MockTryRequest{Code: example3, Path: "/", Request: wsRequest("/", ""),
		Stream: &dommock.MockTryStream{Inputs: []dommock.MockTryInput{{AtMS: 10, Text: &bad}}}})
	if r.Error != nil || len(r.Messages) != 3 || r.Messages[2].Data != "a\uFFFDb" {
		t.Fatalf("resultado: erro %+v, mensagens %+v", r.Error, r.Messages)
	}
}

// A abertura de um fluxo que perdeu os headers para caber na linha deixa o
// registro no log do Resqui, com quantos se perderam; a que não perdeu nada
// não escreve nada.
func TestDroppedHeadersAreLogged(t *testing.T) {
	var b bytes.Buffer
	log := slog.New(slog.NewTextHandler(&b, nil))
	warnDroppedHeaders(log, &workerMessage{Stream: &streamOutput{Kind: "sse"}}, "collection", "c1")
	if b.Len() != 0 {
		t.Fatalf("escreveu sem perder nada: %s", b.String())
	}
	warnDroppedHeaders(log, &workerMessage{Stream: &streamOutput{Kind: "sse"}, SemCabecalhos: 1000}, "collection", "c1")
	if !strings.Contains(b.String(), "abriu sem os headers") || !strings.Contains(b.String(), "headers=64") ||
		!strings.Contains(b.String(), "collection=c1") {
		t.Fatalf("log = %s", b.String())
	}
}

// No Testar, o onClose que ficou depois do limiar — o callback mandou
// 600 KiB e fechou a conexão — ainda roda antes do instantâneo do estado,
// como a bomba o buscaria no ar.
func TestTryRunsDeferredOnClose(t *testing.T) {
	s := newSupervisor(t, Config{})
	oi := "oi"
	r := s.Try(context.Background(), dommock.MockTryRequest{Code: `function handle(req, ctx) {
  return ctx.websocket((ws) => {
    ws.onClose(() => { ctx.state.onClose = true; });
    ws.onMessage(() => { ws.send('y'.repeat(600 << 10)); ws.close(4000, 'fim'); });
  });
}`, Path: "/", Request: wsRequest("/", ""), Stream: &dommock.MockTryStream{Inputs: []dommock.MockTryInput{{AtMS: 10, Text: &oi}}}})
	if r.Error != nil || r.Close == nil || r.Close.Code != 4000 || r.State != `{"onClose":true}` {
		t.Fatalf("resultado: erro %+v, close %+v, estado %q", r.Error, r.Close, r.State)
	}
}

// --- Fome do onClose e prazo de cada chamada

// echoAndLeave devolve mensagens no papel "eco" e registra o código de fechamento
// no papel "sai".
const echoAndLeave = `function handle(req, ctx) {
  const papel = req.query.papel;
  return ctx.websocket((ws) => {
    if (papel === 'eco') ws.onMessage((m) => ws.send(m));
    if (papel === 'sai') ws.onClose((c) => { ctx.state.fechou = c; });
  });
}`

// A fome, no motor: uma página manda ao eco, sem parar, mensagens de 600 KiB
// — cada uma passa sozinha do limiar do lote, e o pai (splitBatch) as manda
// uma por lote, com a próxima sempre na fila. A conexão 2 fecha no meio da
// enxurrada. Antes, o onClose dela só rodava no fim de uma conversa abaixo do
// limiar, e nenhuma ficava abaixo: em 50 lotes ele não rodou. Agora ele roda
// no começo da conversa seguinte à do fechamento, e nenhuma mensagem se
// perde, nem sai fora de ordem.
func TestOnCloseDoesNotStarveBehindLargeEvents(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: echoAndLeave})
	callStream(t, m, "m", wsRequest("/", "papel=eco"), 1)
	callStream(t, m, "m", wsRequest("/", "papel=sai"), 2)
	large := func(i int) parentEvent {
		return parentEvent{E: eventMsg, Con: 1, Message: strPtr(fmt.Sprintf("%04d", i) + strings.Repeat("x", 600<<10))}
	}
	queue := []parentEvent{large(0), {E: eventClosed, Con: 2, Code: 1001}, large(1)}
	nextIdx := 2
	var echoes []string
	closeBatch, onCloseBatch := -1, -1
	for n := 0; n < 50 && onCloseBatch < 0; n++ {
		batch, rest := splitBatch(queue)
		r, fatal := m.handleEvents(batch)
		if fatal != nil {
			t.Fatal(fatal)
		}
		if _, err := validateActions(r.done.actions, func(con uint64) bool { return con > 0 }); err != nil {
			t.Fatalf("o pai mataria o trabalhador honesto: %v", err)
		}
		for _, ev := range batch[:len(batch)-r.deferred] {
			if ev.E == eventClosed {
				closeBatch = n
			}
		}
		for _, a := range r.done.actions {
			if a.A == actionSend {
				echoes = append(echoes, (*a.Message)[:4])
			}
		}
		if state, _, _ := m.snapshot(); strings.Contains(state, `"fechou":1001`) {
			onCloseBatch = n
		}
		// Os adiados voltam à frente, e a página manda mais uma.
		queue = append(append(slices.Clone(batch[len(batch)-r.deferred:]), rest...), large(nextIdx))
		nextIdx++
	}
	if closeBatch < 0 || onCloseBatch < 0 || onCloseBatch > closeBatch+1 {
		t.Fatalf("o fechou rodou no lote %d e o onClose no %d (-1: nunca)", closeBatch, onCloseBatch)
	}
	for i, e := range echoes {
		if e != fmt.Sprintf("%04d", i) {
			t.Fatalf("eco %d = %s: fora de ordem ou repetido (%v)", i, e, echoes)
		}
	}
}

// A fome, de ponta a ponta: uma página manda ao eco, sem parar, mensagens de
// 600 KiB, e outra conexão, cujo onClose manda 'bye' às outras, sai no meio
// da enxurrada. A testemunha recebe o 'bye' enquanto a enxurrada
// continua — antes, só depois de ela acabar (nenhum em 8 s).
func TestOnCloseRunsDuringLargeMessageFlood(t *testing.T) {
	s := newSupervisor(t, Config{})
	sv := newStreamServer(t, s, sourceAt("m", "GET", "/m", `function handle(req, ctx) {
  return ctx.websocket((ws) => {
    const papel = req.query.papel;
    if (papel === 'eco') ws.onMessage((m) => ws.send(m));
    if (papel === 'sai') ws.onClose(() => { for (const c of ctx.connections()) if (c.id !== ws.id) c.send('bye'); });
  });
}`))
	witness := dialWS(t, sv.url("ws", "/m?papel=w"))
	leaver := dialWS(t, sv.url("ws", "/m?papel=sai"))
	stopCh := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	var lastEcho time.Time
	msg := bytes.Repeat([]byte{'x'}, 600<<10)
	var pages []*websocket.Conn
	for range 1 {
		p := dialWS(t, sv.url("ws", "/m?papel=eco"))
		p.SetReadLimit(2 << 20)
		pages = append(pages, p)
		wg.Add(2)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stopCh:
					return
				default:
				}
				if p.Write(context.Background(), websocket.MessageText, msg) != nil {
					return
				}
			}
		}()
		go func() {
			defer wg.Done()
			for {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				_, d, err := p.Read(ctx)
				cancel()
				if err != nil {
					return
				}
				if len(d) == len(msg) {
					mu.Lock()
					lastEcho = time.Now()
					mu.Unlock()
				}
			}
		}()
	}
	defer func() {
		close(stopCh)
		for _, p := range pages {
			_ = p.Close(websocket.StatusNormalClosure, "")
		}
		wg.Wait()
	}()
	// A enxurrada pega ritmo antes de a conexão sair.
	time.Sleep(300 * time.Millisecond)
	exited := time.Now()
	_ = leaver.Close(websocket.StatusNormalClosure, "")
	// O fechou entra no fim da fila, atrás das mensagens que a página já
	// tinha posto nela (até 16), e cada uma vai num lote só dela: a espera é
	// a da fila, e com o detector de corridas passa de 2 s. Antes, o 'bye'
	// não vinha enquanto a enxurrada durasse.
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	_, d, err := witness.Read(ctx)
	cancel()
	if err != nil || string(d) != "bye" {
		t.Fatalf("a testemunha não recebeu o 'bye' em 15 s com a enxurrada no ar: %q %v", d, err)
	}
	arrived := time.Now()
	// A enxurrada continuava: um eco chega depois do 'bye'.
	waitUntil(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return lastEcho.After(arrived)
	})
	t.Logf("o 'bye' chegou %v depois do fechamento", arrived.Sub(exited).Round(time.Millisecond))
	if n := s.deathsOf("c1"); n != 0 {
		t.Errorf("o trabalhador morreu %d vez(es)", n)
	}
}

// leaveWithPayload: o onClose de cada conexão de papel "sai" anota no estado e
// manda 300 KiB às que ficam — dois deles passam do limiar de bytes do
// lote. A de papel "eco" anota e devolve cada mensagem.
const leaveWithPayload = `function handle(req, ctx) {
  const papel = req.query.papel;
  return ctx.websocket((ws) => {
    const anotar = (o) => { (ctx.state.ordem = ctx.state.ordem || []).push(o); };
    if (papel === 'sai') ws.onClose(() => {
      anotar('fechou ' + ws.id);
      for (const c of ctx.connections()) c.send('z'.repeat(300 << 10));
    });
    if (papel === 'eco') ws.onMessage((m) => { anotar('eco ' + m); ws.send(m); });
  });
}`

// onClose pendentes têm prioridade no empate de jejum; na conversa seguinte o
// jejum põe os eventos à frente (dois lotes para 4 onClose e 3 mensagens).
func TestPendingOnCloseFillingConversationDefersFullBatch(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: leaveWithPayload})
	callStream(t, m, "m", wsRequest("/", "papel=eco"), 1)
	var closeEvents []parentEvent
	for con := uint64(2); con <= 7; con++ {
		callStream(t, m, "m", wsRequest("/", "papel=sai"), con)
		closeEvents = append(closeEvents, parentEvent{E: eventClosed, Con: con, Code: 1000})
	}
	// Seis conexões saem no mesmo lote: os dois primeiros onClose enchem a
	// conversa, e quatro ficam para depois.
	r, fatal := m.handleEvents(closeEvents)
	if fatal != nil || r.deferred != 0 || !r.done.more {
		t.Fatalf("eventos: %v, adiados %d, mais %v", fatal, r.deferred, r.done.more)
	}
	sends := len(r.done.actions)
	evs := []parentEvent{{E: eventMsg, Con: 1, Message: strPtr("a")}, {E: eventMsg, Con: 1, Message: strPtr("b")},
		{E: eventMsg, Con: 1, Message: strPtr("c")}}
	responses, ranCounts := deliverLikeParent(t, m, evs)
	if fmt.Sprint(ranCounts) != "[0 3]" {
		t.Fatalf("eventos por lote = %v (o lote inteiro volta uma vez, e o jejum põe os eventos à frente)", ranCounts)
	}
	var echoes []string
	for _, actions := range responses {
		for _, a := range actions {
			if a.A != actionSend || a.Con != 1 {
				t.Fatalf("ação inesperada: %+v", a)
			}
			if len(*a.Message) == 1 {
				echoes = append(echoes, *a.Message)
			} else {
				sends++
			}
		}
	}
	state, _, _ := m.snapshot()
	want := `{"ordem":["fechou 2","fechou 3","fechou 4","fechou 5","eco a","eco b","eco c","fechou 6","fechou 7"]}`
	if state != want || strings.Join(echoes, "") != "abc" || sends != 6 {
		t.Fatalf("estado = %s, ecos %v, %d envios de onClose", state, echoes, sends)
	}
}

// ocupado: cada mensagem é quantos milissegundos o callback fica ocupado
// antes de responder 'feito'. "Infinity" nunca acaba.
const busy = `function handle(req, ctx) {
  return ctx.websocket((ws) => {
    ws.onMessage((ms) => { const t0 = Date.now(); while (Date.now() - t0 < Number(ms)) {} ws.send('feito ' + ms); });
    if (req.query.sai) ws.onClose(() => {
      const t0 = Date.now(); while (Date.now() - t0 < Number(req.query.sai)) {}
      (ctx.state.fechados = ctx.state.fechados || []).push(ws.id);
    });
  });
}`

// O prazo do lote só decide se um callback começa: três callbacks honestos
// de 300 ms da conexão 1 e um de 300 ms da conexão 2 no mesmo lote rodam
// inteiros, e ninguém fecha. Antes, o da conexão 2 recebia só os ~100 ms que
// sobravam do lote, era interrompido e fechava com 1011.
func TestBatchTimeoutDoesNotInterruptOtherConnection(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: busy})
	callStream(t, m, "m", wsRequest("/", ""), 1)
	callStream(t, m, "m", wsRequest("/", ""), 2)
	responses, _ := deliverLikeParent(t, m, []parentEvent{{E: eventMsg, Con: 1, Message: strPtr("300")},
		{E: eventMsg, Con: 1, Message: strPtr("300")}, {E: eventMsg, Con: 1, Message: strPtr("300")},
		{E: eventMsg, Con: 2, Message: strPtr("300")}})
	var doneList []string
	for _, actions := range responses {
		for _, a := range actions {
			if a.A == actionClose {
				t.Fatalf("a conexão %d fechou: %d %q (interrompido %v)", a.Con, a.Code, a.Reason, a.Interrompido)
			}
			doneList = append(doneList, fmt.Sprintf("%d:%s", a.Con, *a.Message))
		}
	}
	if strings.Join(doneList, " ") != "1:feito 300 1:feito 300 1:feito 300 2:feito 300" {
		t.Fatalf("feitos = %v", doneList)
	}
}

// Um callback que sozinho passa de 1 s continua interrompido, e só a conexão
// dele fecha com 1011; o de antes dele e o de depois rodam (o de depois, que
// começaria depois do prazo do lote, no lote seguinte).
func TestSingleSlowCallbackIsStillInterrupted(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: busy})
	for con := uint64(1); con <= 3; con++ {
		callStream(t, m, "m", wsRequest("/", ""), con)
	}
	responses, ranCounts := deliverLikeParent(t, m, []parentEvent{{E: eventMsg, Con: 2, Message: strPtr("300")},
		{E: eventMsg, Con: 1, Message: strPtr("Infinity")}, {E: eventMsg, Con: 3, Message: strPtr("0")}})
	var doneList, closedList []string
	for _, actions := range responses {
		for _, a := range actions {
			switch a.A {
			case actionClose:
				closedList = append(closedList, fmt.Sprintf("%d:%d:%v", a.Con, a.Code, a.Interrompido))
			case actionSend:
				doneList = append(doneList, fmt.Sprintf("%d:%s", a.Con, *a.Message))
			}
		}
	}
	if fmt.Sprint(closedList) != "[1:1011:true]" || strings.Join(doneList, " ") != "2:feito 300 3:feito 0" {
		t.Fatalf("fechados %v, feitos %v", closedList, doneList)
	}
	if fmt.Sprint(ranCounts) != "[2 1]" {
		t.Errorf("eventos por lote = %v", ranCounts)
	}
}

// Cada onClose do fechamento tem o prazo inteiro dele: dois onClose honestos
// de 600 ms no mesmo lote rodam até o fim. Antes, o fechamento tinha um
// prazo de 1 s dividido entre eles, e o segundo era interrompido com 400 ms.
func TestEachOnCloseGetsFullTimeout(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: busy})
	callStream(t, m, "m", wsRequest("/", "sai=600"), 1)
	callStream(t, m, "m", wsRequest("/", "sai=600"), 2)
	deliverLikeParent(t, m, []parentEvent{{E: eventClosed, Con: 1, Code: 1000}, {E: eventClosed, Con: 2, Code: 1000}})
	if state, _, _ := m.snapshot(); state != `{"fechados":[1,2]}` {
		t.Fatalf("estado = %s", state)
	}
}

// Cada resposta de um handle pendente também tem o prazo inteiro: dois
// handle async que se resolvem no mesmo lote, cada corpo com um toJSON de
// 600 ms, respondem os dois. Antes, o segundo recebia o que sobrava do
// fechamento e virava o erro de prazo (504).
func TestPendingResponseGetsFullTimeout(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: `async function handle(req, ctx) {
  await new Promise((r) => setTimeout(r, 10));
  return { status: 200, body: { toJSON() { const t0 = Date.now(); while (Date.now() - t0 < 600) {} return { ok: true }; } } };
}`})
	var evs []parentEvent
	for con := uint64(1); con <= 2; con++ {
		r := callStream(t, m, "m", getRequest("/"), con)
		if !r.pending {
			t.Fatalf("o handle %d não ficou pendente: %+v", con, r)
		}
		evs = append(evs, parentEvent{E: eventTimer, Tid: armedTID(t, r.done.actions)})
	}
	responses, _ := deliverLikeParent(t, m, evs)
	var ok []uint64
	for _, actions := range responses {
		for _, a := range actions {
			if a.A != actionRespond {
				continue
			}
			if a.Error != nil || a.Res == nil || a.Res.Body != `{"ok":true}` {
				t.Fatalf("a resposta de %d = %+v, erro %+v", a.Con, a.Res, a.Error)
			}
			ok = append(ok, a.Con)
		}
	}
	if fmt.Sprint(ok) != "[1 2]" {
		t.Fatalf("responderam %v", ok)
	}
}

// O pior caso de tempo de um trabalhador honesto: o lote quase no fim (três
// callbacks de 300 ms), um callback de 950 ms que começa antes do prazo do
// lote e roda inteiro, e o onClose de uma conexão que fechou no começo do
// lote, que já não começa nele e fica para a conversa seguinte (mais) — onde
// roda primeiro. O lote termina bem antes de o pai desistir dele
// (doneTimeout menos a tolerância).
func TestHonestWorstCaseFitsParentWait(t *testing.T) {
	m, _ := testEngine(t, "", programSource{ID: "m", Code: busy})
	callStream(t, m, "m", wsRequest("/", ""), 1)
	callStream(t, m, "m", wsRequest("/", ""), 2)
	callStream(t, m, "m", wsRequest("/", "sai=500"), 3)
	startTime := time.Now()
	r, fatal := m.handleEvents([]parentEvent{{E: eventClosed, Con: 3, Code: 1000},
		{E: eventMsg, Con: 1, Message: strPtr("300")}, {E: eventMsg, Con: 1, Message: strPtr("300")},
		{E: eventMsg, Con: 1, Message: strPtr("300")}, {E: eventMsg, Con: 2, Message: strPtr("950")}})
	d := time.Since(startTime)
	if fatal != nil || r.deferred != 0 || !r.done.more {
		t.Fatalf("eventos: %v, adiados %d, mais %v", fatal, r.deferred, r.done.more)
	}
	for _, a := range r.done.actions {
		if a.A == actionClose {
			t.Fatalf("a conexão %d fechou: %+v", a.Con, a)
		}
	}
	if len(r.done.actions) != 4 {
		t.Fatalf("ações = %+v", r.done.actions)
	}
	if d > batchTimeout+callTimeout+300*time.Millisecond || d > doneTimeout-parentGrace {
		t.Errorf("o lote levou %v (o pai espera %v)", d, doneTimeout)
	}
	t.Logf("o lote levou %v; o pai espera %v", d.Round(time.Millisecond), doneTimeout)
	// A conversa seguinte, mesmo sem evento, roda o onClose que ficou.
	r, fatal = m.handleEvents(nil)
	if fatal != nil || r.done.more {
		t.Fatalf("eventos: %v, mais %v", fatal, r.done.more)
	}
	if state, _, _ := m.snapshot(); state != `{"fechados":[3]}` {
		t.Fatalf("estado = %s", state)
	}
}

// Pior caso de ponta a ponta: o pai não mata o trabalhador honesto.
func TestParentDoesNotKillHonestWorkerWorstCase(t *testing.T) {
	s := newSupervisor(t, Config{})
	sv := newStreamServer(t, s, sourceAt("ws", "GET", "/ws", `function handle(req, ctx) {
  return ctx.websocket((ws) => {
    const ocupar = (ms) => { const t0 = Date.now(); while (Date.now() - t0 < ms) {} };
    ws.onMessage((ms) => { ocupar(Number(ms)); ws.send('feito ' + ms); });
    if (req.query.sai) ws.onClose(() => { ocupar(500); for (const c of ctx.connections()) c.send('bye'); });
  });
}`), sourceAt("segura", "POST", "/segura", `function handle() { const t0 = Date.now(); while (Date.now() - t0 < 500) {} return {}; }`))
	a, b, c := dialWS(t, sv.url("ws", "/ws")), dialWS(t, sv.url("ws", "/ws")), dialWS(t, sv.url("ws", "/ws?sai=1"))
	held := make(chan struct{})
	go func() {
		defer close(held)
		r, err := http.Post(sv.url("http", "/segura"), "text/plain", nil)
		if err == nil {
			r.Body.Close()
		}
	}()
	time.Sleep(100 * time.Millisecond)
	ctx := context.Background()
	for _, ms := range []string{"300", "300", "300"} {
		if err := a.Write(ctx, websocket.MessageText, []byte(ms)); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(20 * time.Millisecond)
	if err := b.Write(ctx, websocket.MessageText, []byte("950")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	_ = c.Close(websocket.StatusNormalClosure, "")
	<-held
	for range 3 {
		if _, m := readWS(t, a); m != "feito 300" {
			t.Fatalf("a = %q", m)
		}
	}
	seen := map[string]bool{}
	for range 2 {
		_, m := readWS(t, b)
		seen[m] = true
	}
	if !seen["feito 950"] || !seen["bye"] {
		t.Fatalf("b recebeu %v", seen)
	}
	if n := s.deathsOf("c1"); n != 0 {
		t.Errorf("o trabalhador morreu %d vez(es)", n)
	}
}

// E o pai mata o trabalhador que não responde a um lote, depois de
// doneTimeout — e não antes: a conexão fecha com 1011, e é uma morte.
func TestParentKillsUnresponsiveBatchWorker(t *testing.T) {
	processOnly(t)
	s := newSupervisor(t, Config{Log: discard, Command: lyingCommand("lote-calado")})
	sv := newStreamServer(t, s, sourceAt("w", "GET", "/w", `function handle(req, ctx) { return ctx.websocket(() => {}); }`))
	c := dialWS(t, sv.url("ws", "/w"))
	startTime := time.Now()
	if err := c.Write(context.Background(), websocket.MessageText, []byte("oi")); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), doneTimeout+3*time.Second)
	defer cancel()
	_, _, err := c.Read(ctx)
	d := time.Since(startTime)
	var ce websocket.CloseError
	if !asCloseError(err, &ce) || ce.Code != websocket.StatusInternalError {
		t.Fatalf("leitura = %v", err)
	}
	if d < doneTimeout-50*time.Millisecond || d > doneTimeout+2*time.Second {
		t.Errorf("o pai matou o trabalhador calado em %v (espera %v)", d, doneTimeout)
	}
	if n := s.deathsOf("c1"); n != 1 {
		t.Errorf("mortes = %d", n)
	}
}

// No Testar, o mesmo prazo: quatro mensagens no mesmo instante, cada
// callback ocupado 300 ms, rodam inteiras e ninguém fecha. (A fome do onClose
// não existe no Testar: há uma conexão só, e a sessão acaba quando ela fecha;
// o onClose que ficou para depois roda na drenagem final,
// TestTryRunsDeferredOnClose.)
func TestTryHonestSameTimeCallbacksNotInterrupted(t *testing.T) {
	s := newSupervisor(t, Config{})
	var inputs []dommock.MockTryInput
	for range 4 {
		ms := "300"
		inputs = append(inputs, dommock.MockTryInput{AtMS: 100, Text: &ms})
	}
	r := s.Try(context.Background(), dommock.MockTryRequest{Code: busy, Path: "/", Request: wsRequest("/", ""),
		Stream: &dommock.MockTryStream{Inputs: inputs}})
	if r.Error != nil || r.Close != nil || r.End != dommock.MockTryEndIdle {
		t.Fatalf("resultado: erro %+v, close %+v, fim %q, logs %q", r.Error, r.Close, r.End, r.Logs)
	}
	doneList := 0
	for _, m := range r.Messages {
		if m.Direction == execution.WSReceived && m.Data == "feito 300" {
			doneList++
		}
	}
	if doneList != 4 {
		t.Fatalf("%d de 4 callbacks responderam: %+v", doneList, r.Messages)
	}
}
