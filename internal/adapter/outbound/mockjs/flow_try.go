package mockjs

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/mockserver"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
)

// Testar de um mock de SSE/WebSocket (ou handle async com temporizador) em
// relógio simulado no trabalhador avulso: adianta direto para o próximo
// vencimento ou entrada do cliente. Date.now()/new Date() continuam usando o
// relógio real para não divergir do mock no ar.

// tryConnID é a identidade do pedido do Testar: um trabalhador avulso, um
// pedido só.
const tryConnID = 1

// allocatedInTry é a única identidade que o pai deu no Testar.
func allocatedInTry(con uint64) bool { return con == tryConnID }

// isWSHandshake diz se o pedido do Testar é um aperto de mão de WebSocket, com
// a regra do servidor de mock: GET, Upgrade: websocket e o token upgrade em
// Connection.
func isWSHandshake(req dommock.MockHTTPRequest) bool {
	if method := strings.ToUpper(strings.TrimSpace(req.Method)); method != "" && method != http.MethodGet {
		return false
	}
	upgrade, connection := false, false
	for _, h := range req.Headers {
		switch strings.ToLower(strings.TrimSpace(h[0])) {
		case "upgrade":
			upgrade = upgrade || strings.EqualFold(strings.TrimSpace(h[1]), "websocket")
		case "connection":
			for v := range strings.SplitSeq(h[1], ",") {
				connection = connection || strings.EqualFold(strings.TrimSpace(v), "upgrade")
			}
		}
	}
	return upgrade && connection
}

// noHandshakeResponse é o 426 que o servidor de mock dá a um ctx.websocket
// num pedido que não é aperto de mão: o Testar mostra o mesmo.
func noHandshakeResponse(l i18n.Locale) *dommock.MockHTTPResponse {
	body, _ := json.Marshal(map[string]string{"error": i18n.T(l, "este mock é um WebSocket: conecte com ws://")})
	return &dommock.MockHTTPResponse{Status: http.StatusUpgradeRequired, Body: string(body),
		Headers: [][2]string{{"Content-Type", "application/json; charset=utf-8"}, {"Upgrade", "websocket"}}}
}

// simulatedTimer é um temporizador no relógio do teste.
type simulatedTimer struct {
	tid, owner uint64
	due        time.Duration
	period     time.Duration
	rep        bool
}

// simulacao é o estado do Testar em relógio simulado.
type simulation struct {
	res  *dommock.MockTryResult
	l    i18n.Locale
	kind string
	now  time.Duration
	open bool
	// itens são os eventos e mensagens já escritos na transcrição.
	items   int
	timers  map[uint64]*simulatedTimer
	byOwner map[uint64]int
}

// tryStream continua o Testar cuja chamada abriu um fluxo ou ficou
// esperando um temporizador: aplica as ações da abertura e adianta o
// relógio, lote a lote, até o mock fechar, nada mais estar armado, o
// horizonte chegar ou um teto do teste. Devolve falso quando o trabalhador
// morreu no meio (ou foi morto por mandar o que o prelúdio nunca
// produziria); res.Error diz por quê.
func (s *Supervisor) tryStream(p *process, req dommock.MockTryRequest, resp *workerMessage, bins [][]byte,
	res *dommock.MockTryResult, l i18n.Locale) bool {
	script := dommock.MockTryStream{}
	if req.Stream != nil {
		script = *req.Stream
	}
	horizon := time.Duration(script.Horizon()) * time.Millisecond
	// As entradas não precisam vir em ordem: ordenadas pelo instante, e as
	// do mesmo instante na ordem dada.
	inputs := slices.Clone(script.Inputs)
	slices.SortStableFunc(inputs, func(a, b dommock.MockTryInput) int { return cmp.Compare(a.AtMS, b.AtMS) })

	sim := &simulation{res: res, l: l, open: true, timers: map[uint64]*simulatedTimer{},
		byOwner: map[uint64]int{}}
	res.Simulated = true
	if resp.Stream != nil {
		sim.kind = resp.Stream.Kind
		res.Type = resp.Stream.Kind
	}
	res.Logs = callLogs(resp, l)
	sim.apply(resp.Acoes, bins)

	// pedir manda um lote ao trabalhador e confere a resposta como o laço
	// confere; nil quando ele morreu ou foi morto por mandar o que o prelúdio
	// nunca produziria (res.Error diz por quê).
	ask := func(batch []parentEvent) (*workerMessage, [][]byte) {
		done, err := p.request(parentMessage{T: msgEvents, Eventos: batch}, doneTimeout)
		if err != nil {
			res.Error = ephemeralError(err, l)
			return nil, nil
		}
		var bins [][]byte
		if done.T == msgDone && done.Error == nil && done.Adiados >= 0 && done.Adiados <= len(batch) {
			bins, err = validateActions(done.Acoes, allocatedInTry)
		} else {
			err = errBatchProtocol
		}
		if err != nil {
			s.cfg.Log.Warn("o trabalhador de mock do teste respondeu fora do protocolo", "error", err)
			p.kill()
			res.Error = deathError(deathCrash, l)
			return nil, nil
		}
		return done, bins
	}

	var deferred []parentEvent
	again := resp.Mais
	startTime := time.Now()
	for batches := 0; sim.open; batches++ {
		if batches >= maxTryBatches || sim.items >= maxTryItems || time.Since(startTime) > tryWallTimeout {
			res.End = dommock.MockTryEndLimit
			break
		}
		batch := deferred
		if len(batch) == 0 && !again {
			nextItem, has := sim.next(inputs)
			if !has {
				res.End = dommock.MockTryEndIdle
				break
			}
			if nextItem > horizon {
				res.End = dommock.MockTryEndHorizon
				// O relógio simulado andou até o horizonte, mesmo sem nada
				// vencer nele: é até aí que o teste esperou. Sem isso, um
				// handle que nunca respondeu sairia com durationMs 0.
				sim.now = max(sim.now, horizon)
				break
			}
			sim.now = max(sim.now, nextItem)
			batch = sim.dueTimers()
			for len(inputs) > 0 && time.Duration(inputs[0].AtMS)*time.Millisecond <= sim.now {
				if ev, ok := sim.buildInput(inputs[0]); ok {
					batch = append(batch, ev)
				}
				inputs = inputs[1:]
			}
		}
		batch, deferred = splitBatch(batch)
		again = false
		done, bins := ask(batch)
		if done == nil {
			return false
		}
		delivered := batch[:len(batch)-done.Adiados]
		if done.Adiados > 0 {
			// Os do fim do lote não rodaram (o prazo do lote acabou, ou o que
			// o trabalhador juntou chegou ao limiar do lote): voltam à frente,
			// na ordem, antes dos que splitBatch deixou, e no mesmo instante —
			// o relógio só anda quando não há adiado. Um intervalo vencido já
			// se rearmou em vencidos, e não volta duas vezes. Podem ser todos
			// (os onClose que esperavam rodam antes dos eventos e encheram a
			// conversa); cada lote ainda assim roda uma chamada, e o teste
			// anda.
			deferred = append(slices.Clone(batch[len(delivered):]), deferred...)
		}
		sim.recordInputs(delivered)
		sim.logs(done)
		sim.apply(done.Acoes, bins)
		again = done.Mais
	}
	// Fechada a sessão, o que o trabalhador deixou para a próxima conversa —
	// o onClose que ficou depois do limiar do lote — ainda roda, como a
	// bomba o buscaria no ar: o estado e os logs do Testar são os de depois
	// dele. As ações não entram na transcrição, que já fechou.
	for extra := 0; !sim.open && again && extra < maxTryBatches && time.Since(startTime) <= tryWallTimeout; extra++ {
		done, _ := ask(nil)
		if done == nil {
			return false
		}
		sim.logs(done)
		again = done.Mais
	}
	if res.End == "" {
		res.End = dommock.MockTryEndClosed
	}
	res.DurationMS = int64(sim.now / time.Millisecond)
	return true
}

// errBatchProtocol é a resposta a um lote que não é um feito, ou com
// adiados fora da faixa.
var errBatchProtocol = errors.New("resposta ao lote fora do protocolo") //i18n:keep vai só para o log

// proximo é o próximo instante em que algo acontece: o menor vencimento ou
// a próxima entrada do cliente.
func (sim *simulation) next(inputs []dommock.MockTryInput) (time.Duration, bool) {
	nextItem, has := time.Duration(0), false
	for _, t := range sim.timers {
		if !has || t.due < nextItem {
			nextItem, has = t.due, true
		}
	}
	if len(inputs) > 0 {
		at := time.Duration(inputs[0].AtMS) * time.Millisecond
		if !has || at < nextItem {
			nextItem, has = at, true
		}
	}
	return nextItem, has
}

// vencidos são os eventos dos temporizadores que vencem até agora, pelo
// vencimento e depois pela ordem em que foram armados. Um intervalo se
// rearma em ritmo fixo; um setTimeout sai.
func (sim *simulation) dueTimers() []parentEvent {
	var due []*simulatedTimer
	for _, t := range sim.timers {
		if t.due <= sim.now {
			due = append(due, t)
		}
	}
	slices.SortFunc(due, func(a, b *simulatedTimer) int {
		return cmp.Or(cmp.Compare(a.due, b.due), cmp.Compare(a.tid, b.tid))
	})
	batch := make([]parentEvent, 0, len(due))
	for _, t := range due {
		batch = append(batch, parentEvent{E: eventTimer, Tid: t.tid})
		if t.rep {
			t.due += t.period
			if t.due <= sim.now {
				t.due = sim.now + t.period
			}
		} else {
			sim.forget(t)
		}
	}
	return batch
}

// entrada converte uma entrada do cliente simulado num evento. Mensagens só
// existem no WebSocket; o fechamento vale para o SSE também (o cliente que
// sai). Num handle pendente não há cliente com quem conversar.
func (sim *simulation) buildInput(e dommock.MockTryInput) (parentEvent, bool) {
	switch {
	case sim.kind == "":
		return parentEvent{}, false
	case e.Close != nil:
		return parentEvent{E: eventClosed, Con: tryConnID, Code: *e.Close}, true
	case sim.kind != mockserver.StreamWebSocket:
		return parentEvent{}, false
	case e.Text != nil:
		// Um texto que não é UTF-8 válido iria em base64 como texto, e o
		// trabalhador recusaria a linha (textFromWire) — e sairia, levando o
		// Testar junto. Pela API ele nem chega assim (o JSON já troca o byte
		// inválido por U+FFFD); aqui a troca é a mesma, para quem chama o
		// Testar de outro jeito.
		t := strings.ToValidUTF8(*e.Text, "\uFFFD")
		return parentEvent{E: eventMsg, Con: tryConnID, Message: &t}, true
	case e.Base64 != nil:
		return parentEvent{E: eventMsg, Con: tryConnID, Bin: *e.Base64}, true
	}
	return parentEvent{}, false
}

// recordInputs põe na transcrição o que o cliente simulado mandou e
// chegou ao trabalhador: as mensagens (direção "out", do ponto de vista de
// quem testa) e o fechamento.
func (sim *simulation) recordInputs(batch []parentEvent) {
	for _, ev := range batch {
		if ev.Con != tryConnID || !sim.open {
			continue
		}
		switch ev.E {
		case eventMsg:
			m := execution.WSMessage{Direction: execution.WSSent}
			if ev.Message != nil {
				m.Data, m.Size = *ev.Message, len(*ev.Message)
			} else {
				b, _ := base64.StdEncoding.DecodeString(ev.Bin)
				m.Data, m.Binary, m.Size = ev.Bin, true, len(b)
			}
			sim.addMessage(m)
		case eventClosed:
			if sim.kind == mockserver.StreamWebSocket {
				sim.res.Close = &execution.WSClose{Code: ev.Code}
			}
			sim.res.ClosedBy = dommock.MockTryClosedByClient
			sim.closeSim()
		}
	}
}

// logs junta os logs de um lote aos do teste, no teto.
func (sim *simulation) logs(done *workerMessage) {
	for _, line := range callLogs(done, sim.l) {
		if len(sim.res.Logs) >= maxTryLogs {
			return
		}
		sim.res.Logs = append(sim.res.Logs, line)
	}
}

// log acrescenta uma linha do pai aos logs do teste.
func (sim *simulation) log(line string) {
	if len(sim.res.Logs) < maxTryLogs {
		sim.res.Logs = append(sim.res.Logs, line)
	}
}

func (sim *simulation) closeSim() {
	sim.open = false
	clear(sim.timers)
	clear(sim.byOwner)
}

func (sim *simulation) forget(t *simulatedTimer) {
	delete(sim.timers, t.tid)
	if sim.byOwner[t.owner]--; sim.byOwner[t.owner] <= 0 {
		delete(sim.byOwner, t.owner)
	}
}

func (sim *simulation) addEvent(e execution.SSEEvent) {
	if sim.items >= maxTryItems {
		return
	}
	sim.items++
	e.Index = len(sim.res.Events) + 1
	e.ElapsedMS = float64(sim.now / time.Millisecond)
	sim.res.Events = append(sim.res.Events, e)
}

func (sim *simulation) addMessage(m execution.WSMessage) {
	if sim.items >= maxTryItems {
		return
	}
	sim.items++
	m.Index = len(sim.res.Messages) + 1
	m.ElapsedMS = float64(sim.now / time.Millisecond)
	sim.res.Messages = append(sim.res.Messages, m)
}

// aplicar escreve na transcrição as ações já conferidas, no instante de
// agora, e arma e desarma os temporizadores do relógio do teste. Depois de
// fechado, nada mais entra.
func (sim *simulation) apply(actions []action, bins [][]byte) {
	for i := range actions {
		a := &actions[i]
		if !sim.open {
			return
		}
		if a.A != actionArm && a.A != actionDisarm && a.Con != tryConnID {
			continue
		}
		switch a.A {
		case actionEvent:
			if sim.kind != mockserver.StreamSSE {
				continue
			}
			e := execution.SSEEvent{Event: a.Event}
			if a.Data != nil {
				e.Data = *a.Data
			}
			if a.IDSSE != nil {
				e.ID = *a.IDSSE
			}
			if a.Retry != nil {
				e.Retry = *a.Retry
			}
			sim.addEvent(e)
		case actionComment:
			if sim.kind == mockserver.StreamSSE {
				t := *a.Message
				sim.addEvent(execution.SSEEvent{Comment: &t})
			}
		case actionSend:
			if sim.kind != mockserver.StreamWebSocket {
				continue
			}
			m := execution.WSMessage{Direction: execution.WSReceived}
			if a.Message != nil {
				m.Data, m.Size = *a.Message, len(*a.Message)
			} else {
				m.Data, m.Binary, m.Size = a.Bin, true, len(bins[i])
			}
			sim.addMessage(m)
		case actionClose:
			if sim.kind == "" {
				continue
			}
			if a.Interrompido {
				sim.log(reasonInterrupted(sim.l))
			}
			if sim.kind == mockserver.StreamWebSocket {
				c := &execution.WSClose{Code: cmp.Or(a.Code, 1000), Reason: truncateUTF8(a.Reason, maxCloseReason)}
				if a.Interrompido {
					c.Reason = reasonInterrupted(sim.l)
				}
				sim.res.Close = c
			}
			sim.res.ClosedBy = dommock.MockTryClosedByMock
			sim.closeSim()
		case actionArm:
			if sim.timers[a.Tid] != nil || len(sim.timers) >= maxTimers ||
				sim.byOwner[a.Dono] >= maxTimersPerOwner {
				continue
			}
			d := time.Duration(a.Ms) * time.Millisecond
			sim.timers[a.Tid] = &simulatedTimer{tid: a.Tid, owner: a.Dono, due: sim.now + d, period: d, rep: a.Rep}
			sim.byOwner[a.Dono]++
		case actionDisarm:
			if t := sim.timers[a.Tid]; t != nil {
				sim.forget(t)
			}
		case actionRespond:
			if sim.kind != "" {
				continue
			}
			r := callResultToMock(&workerMessage{T: msgResponse, Res: a.Res, Error: a.Error}, sim.l)
			sim.res.Response, sim.res.Error = r.Response, r.Error
			sim.closeSim()
		}
	}
}

// splitBatch corta um lote nos tetos de um só (maxBatchEvents eventos e
// maxBatchBytes de dados como vão na linha, em texto ou em base64, o que
// for menor: eventSize; o primeiro sempre vai) e devolve o resto. É a
// mesma conta do laço (tirar).
func splitBatch(batch []parentEvent) (send, kept []parentEvent) {
	total := 0
	for k, ev := range batch {
		n := eventSize(ev)
		if k == maxBatchEvents || (k > 0 && total+n > maxBatchBytes) {
			return batch[:k], batch[k:]
		}
		total += n
	}
	return batch, nil
}
