package mockjs

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/adapter/outbound/mockserver"
	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
)

// Lado do pai das respostas em fluxo (SSE), WebSocket e temporizadores.
//
// Conexões e relógios ficam no processo do Resqui; o trabalhador guarda só as
// closures. A bomba envia eventos em lotes com a mesma vez dos pedidos HTTP e
// executa as ações revalidadas. Tudo o que vem do trabalhador é entrada não
// confiável: ações para conexões recém-fechadas são descartadas em silêncio,
// e ações impossíveis para o prelúdio matam o trabalhador (validateActions).

// Os motivos de fechamento que o pai escreve, em pt-BR: são as chaves do
// catálogo, traduzidas no idioma de cada conexão. stopAll os recebe como
// texto (o Close e o Reconfigure).
const (
	textDisabled = "o mock foi desligado"
	textShutDown = "o Resqui foi encerrado"
	textChanged  = "o código do mock mudou"
)

// closeReason escreve o motivo de um fechamento no idioma de quem conectou:
// as conexões de uma coleção podem ser de pedidos em idiomas diferentes.
type closeReason func(l i18n.Locale) string

func reasonDisabled(l i18n.Locale) string   { return i18n.T(l, textDisabled) }
func reasonShutDown(l i18n.Locale) string   { return i18n.T(l, textShutDown) }
func reasonChanged(l i18n.Locale) string    { return i18n.T(l, textChanged) }
func reasonSlowReader(l i18n.Locale) string { return i18n.T(l, "o cliente não lê") }

// reasonInterrupted é o do callback que passou do prazo: o mesmo texto do
// handle que passa do prazo.
func reasonInterrupted(l i18n.Locale) string {
	return i18n.T(l, "o código do mock passou de 1 s e foi interrompido")
}

// fixedReason é um motivo que já vem escrito: o do ws.close(código, motivo)
// do código, ou o do cliente.
func fixedReason(text string) closeReason {
	return func(i18n.Locale) string { return text }
}

// reasonFromText traduz o motivo que stopAll recebe como texto. Um texto
// fora da lista sai como veio.
func reasonFromText(text string) closeReason {
	switch text {
	case textDisabled:
		return reasonDisabled
	case textShutDown:
		return reasonShutDown
	case textChanged:
		return reasonChanged
	}
	return fixedReason(text)
}

// reasonStopped é o da morte do trabalhador: "o mock parou: {motivo}".
func reasonStopped(death string) closeReason {
	return func(l i18n.Locale) string {
		var why string
		switch death {
		case deathMemory:
			why = i18n.T(l, "passou do limite de memória")
		case deathTimeout:
			why = i18n.T(l, "passou de 1 s")
		default:
			why = i18n.T(l, "o trabalhador saiu")
		}
		return i18n.T(l, "o mock parou: %s", why)
	}
}

// errConnectionClosed é o Receive de uma conexão que o pai já fechou: o
// servidor só olha se é nil, para parar de entregar.
var errConnectionClosed = errors.New("conexão fechada") //i18n:keep sinal interno ao servidor de mock, que só confere se é nil

// orcamento é um teto de bytes dividido por todas as conexões do Resqui: o
// processo do Resqui não é isolado, e 128 conexões com 1 MiB cada na fila
// somariam o que um teto por conexão não segura sozinho. O primeiro pedido
// sempre cabe (uma mensagem tem no máximo 1 MiB).
type budget struct {
	limit int64
	mu    sync.Mutex
	used  int64
	// livre fecha quando algo é devolvido: acorda quem espera em pegar.
	freed chan struct{}
}

// tentar reserva n bytes, se couberem.
func (o *budget) tryAcquire(n int64) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.used > 0 && o.used+n > o.limit {
		return false
	}
	o.used += n
	return true
}

// pegar reserva n bytes, esperando até caberem, até ctx acabar ou desistir
// fechar.
func (o *budget) acquire(ctx context.Context, n int64, abort <-chan struct{}) error {
	for {
		o.mu.Lock()
		if o.used == 0 || o.used+n <= o.limit {
			o.used += n
			o.mu.Unlock()
			return nil
		}
		if o.freed == nil {
			o.freed = make(chan struct{})
		}
		freed := o.freed
		o.mu.Unlock()
		select {
		case <-freed:
		case <-abort:
			return errConnectionClosed
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// devolver solta n bytes reservados.
func (o *budget) release(n int64) {
	if n == 0 {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.used -= n
	if o.freed != nil {
		close(o.freed)
		o.freed = nil
	}
}

// laco é o que uma coleção tem de fluxos e de temporizadores, no pai.
type loop struct {
	s *Supervisor
	c *collection

	mu sync.Mutex
	// nextConn é a última identidade dada a um pedido: crescente e nunca
	// reaproveitada, nem entre épocas, para uma ação atrasada não acertar
	// uma conexão nova.
	nextConn uint64
	// epoca muda a cada fim de época (reiniciar): um lote tirado antes dela
	// é de closures que não existem mais e não é entregue.
	epoch       uint64
	connections map[uint64]*connection
	timers      map[uint64]*timer
	byOwner     map[uint64]int
	waiters     map[uint64]chan waitEnd
	queue       []queueItem
	// again pede um lote mesmo sem evento: o trabalhador tem respostas de
	// handles pendentes que não couberam na última linha.
	again       bool
	notifyCh    chan struct{}
	stop        chan struct{}
	stopped     bool
	pumpRunning bool
	// stopCause é o motivo com que a coleção parou (encerrar).
	stopCause closeReason
}

// queueItem é um evento esperando a vez. bytes e de dizem a reserva de
// entrada de uma mensagem do cliente, devolvida quando ela sai da fila;
// linha, quanto os dados dela ocupam na linha do protocolo (eventSize),
// que é o que o teto do lote conta.
type queueItem struct {
	ev        parentEvent
	bytes     int64
	lineBytes int
	from      *connection
}

// eventSize é quanto os dados de um evento ocupam na linha do
// protocolo: o texto como ele vai — com os escapes do JSON ou em base64, o
// que for menor (wireSize) —, ou o base64 do binário. É o que o teto
// do lote soma, no laço e no Testar: contado assim, o lote cabe na linha que
// o trabalhador lê com certeza, seja qual for o texto.
func eventSize(ev parentEvent) int {
	n := len(ev.Bin)
	if ev.Message != nil {
		n += wireSize(*ev.Message)
	}
	return n
}

// temporizador é um setTimeout ou setInterval armado no pai.
type timer struct {
	tid, owner uint64
	period     time.Duration
	rep        bool
	timer      *time.Timer
	queued     bool
	next       time.Time
}

// waitEnd é o que acorda um pedido pendente: a ação responder do
// trabalhador, ou o fim da época (motivo), que vira o erro do pedido.
type waitEnd struct {
	a      action
	reason closeReason
}

func newLoop(s *Supervisor, c *collection) *loop {
	return &loop{s: s, c: c, connections: map[uint64]*connection{}, timers: map[uint64]*timer{},
		byOwner: map[uint64]int{}, waiters: map[uint64]chan waitEnd{},
		notifyCh: make(chan struct{}, 1), stop: make(chan struct{})}
}

// nextConnID dá a identidade de um pedido (e da conexão, se ele abrir uma).
func (l *loop) nextConnID() uint64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.nextConn++
	return l.nextConn
}

func (l *loop) notify() {
	select {
	case l.notifyCh <- struct{}{}:
	default:
	}
}

// ensurePumpLocked sobe a bomba na primeira vez que a coleção tem uma
// conexão ou um pedido pendente. Quem chama tem l.mu.
func (l *loop) ensurePumpLocked() {
	if l.pumpRunning || l.stopped {
		return
	}
	l.pumpRunning = true
	go l.pump()
}

// bombear leva os eventos ao trabalhador, em lotes e com a vez da coleção,
// até a coleção parar. Entre dois lotes, um pedido HTTP que esperava a vez
// entra (o canal acorda quem espera na ordem de chegada): um pedido nunca
// espera mais que um lote. O lote é tirado já com a vez: o que chegou
// enquanto um pedido a segurava vai junto, no mesmo lote.
func (l *loop) pump() {
	for {
		select {
		case <-l.notifyCh:
		case <-l.stop:
			return
		}
		for !l.empty() {
			select {
			case <-l.c.turn:
			case <-l.stop:
				return
			}
			batch, epoch, ok := l.dequeue()
			if ok {
				l.deliver(batch, epoch)
			}
			l.c.releaseTurn()
			if !ok {
				break
			}
		}
	}
}

// vazia diz se não há nada a entregar.
func (l *loop) empty() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.queue) == 0 && !l.again
}

// tirar tira o próximo lote da fila: até maxBatchEvents eventos e
// maxBatchBytes de dados como eles vão na linha (eventSize; o
// primeiro sempre vai: 1 MiB vira no máximo ~1,34 MiB, muito abaixo da linha
// de maxParentLine). Um temporizador tirado pode voltar à fila no próximo
// vencimento; uma mensagem tirada devolve a vaga de entrada da conexão e a
// reserva do orçamento. ok é falso quando não há nada a entregar.
func (l *loop) dequeue() (batch []parentEvent, epoch uint64, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	total := 0
	k := 0
	for k < len(l.queue) && k < maxBatchEvents {
		n := l.queue[k].lineBytes
		if k > 0 && total+n > maxBatchBytes {
			break
		}
		total += n
		k++
	}
	if k == 0 && !l.again {
		return nil, 0, false
	}
	l.again = false
	batch = make([]parentEvent, k)
	for i, it := range l.queue[:k] {
		batch[i] = it.ev
		switch it.ev.E {
		case eventTimer:
			if t := l.timers[it.ev.Tid]; t != nil {
				t.queued = false
			}
		case eventMsg:
			if it.from != nil {
				it.from.releaseInbound()
				l.s.inbound.release(it.bytes)
			}
		}
	}
	l.queue = append(l.queue[:0], l.queue[k:]...)
	return batch, l.epoch, true
}

// entregar manda um lote ao trabalhador e executa as ações. Quem chama tem
// a vez.
func (l *loop) deliver(batch []parentEvent, epoch uint64) {
	c := l.c
	c.mu.Lock()
	p, hash := c.proc, c.hash
	c.mu.Unlock()
	l.mu.Lock()
	stale := l.epoch != epoch
	l.mu.Unlock()
	if p == nil || hash == "" || stale {
		// Sem trabalhador, ou de outra época: as conexões a que o lote se
		// referia já fecharam (reiniciar).
		return
	}
	if !p.alive() {
		// Morreu entre dois lotes (um kill de fora, o vigia de memória): é a
		// bomba que vê, e as conexões fecham agora, e não no próximo pedido.
		l.s.handleDeath(c, p, p.death(), hash, i18n.PtBR)
		return
	}
	resp, err := p.request(parentMessage{T: msgEvents, Eventos: batch}, doneTimeout)
	if err != nil {
		l.s.handleDeath(c, p, err, hash, i18n.PtBR)
		return
	}
	if resp.T != msgDone || resp.Error != nil || resp.Adiados < 0 || resp.Adiados > len(batch) {
		// Um feito com erro não existe no protocolo: ações da conversa teriam
		// sumido, dessincronizando pai e trabalhador.
		l.tampered(p, hash, fmt.Errorf("resposta ao lote fora do protocolo: %q, erro %v, %d adiados de %d", resp.T, resp.Error != nil, resp.Adiados, len(batch))) //i18n:keep vai só para o log, em português como os outros
		return
	}
	bins, err := l.verify(resp.Acoes)
	if err != nil {
		l.tampered(p, hash, err)
		return
	}
	if resp.Adiados > 0 {
		l.requeueDeferred(batch[len(batch)-resp.Adiados:], epoch)
	}
	l.apply(resp.Acoes, bins)
	if resp.Mais {
		l.nudge()
	}
	if len(resp.Logs) > 0 {
		l.s.cfg.Log.Debug("ctx.log de um fluxo", "collection", c.id, "logs", sanitizeLogs(resp.Logs))
	}
}

// requeueDeferred põe de volta à frente da fila, na ordem, os eventos do fim
// do lote que o trabalhador não rodou — o prazo do lote acabou, ou o que ele
// juntou chegou ao limiar (batchBytesThreshold) —, sem reserva: a deles já
// foi devolvida em tirar. Os de uma época que já acabou não voltam.
//
// Podem ser todos os eventos do lote: o trabalhador pode rodar antes as
// respostas de pendentes e os onClose que esperavam (a ordem das filas pelo
// jejum delas, em worker_flow.go), e se eles enchem a conversa nenhum
// evento começa. Não é girar em falso: cada conversa roda pelo menos uma
// chamada, e a regra do jejum garante que um trabalhador honesto não devolve
// o lote inteiro mais de 2 conversas seguidas.
//
// O temporizador de intervalo tirado no lote ficou com inQueue falso, e pode
// ter vencido de novo enquanto o lote rodava: o vencimento novo foi para o
// fim da fila. Voltando o adiado, o intervalo teria dois na fila e o
// callback rodaria duas vezes seguidas — o acúmulo que venceu evita (como no
// navegador). Fica o adiado, que é o mais antigo, no lugar dele, e o de trás
// sai.
func (l *loop) requeueDeferred(deferred []parentEvent, epoch uint64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.epoch != epoch {
		return
	}
	round := make([]queueItem, 0, len(deferred)+len(l.queue))
	dups := map[uint64]bool{}
	for _, ev := range deferred {
		if ev.E == eventTimer {
			if t := l.timers[ev.Tid]; t != nil && t.rep {
				if t.queued {
					dups[ev.Tid] = true
				}
				t.queued = true
			}
		}
		round = append(round, queueItem{ev: ev, lineBytes: eventSize(ev)})
	}
	for _, it := range l.queue {
		if it.ev.E == eventTimer && dups[it.ev.Tid] {
			delete(dups, it.ev.Tid)
			continue
		}
		round = append(round, it)
	}
	l.queue = round
	l.notify()
}

// adulterado mata o trabalhador que mandou o que o prelúdio nunca
// produziria: conta como morte, e as conexões fecham com 1011.
func (l *loop) tampered(p *process, hash string, err error) {
	l.s.cfg.Log.Warn("o trabalhador de mock mandou uma ação fora do protocolo", "collection", l.c.id, "error", err)
	l.s.handleDeath(l.c, p, &errDied{reason: deathCrash}, hash, i18n.PtBR)
}

// cutucar pede um lote, mesmo vazio: o trabalhador tem mais a dizer.
func (l *loop) nudge() {
	l.mu.Lock()
	l.again = true
	l.ensurePumpLocked()
	l.mu.Unlock()
	l.notify()
}

// conferir confere as ações de uma resposta do trabalhador contra as
// identidades que este laço deu.
func (l *loop) verify(actions []action) ([][]byte, error) {
	l.mu.Lock()
	last := l.nextConn
	l.mu.Unlock()
	return validateActions(actions, func(con uint64) bool { return con > 0 && con <= last })
}

// validateActions confere o que o prelúdio nunca produziria, e que por isso só
// um trabalhador adulterado manda: tipo de ação desconhecido; armar sem dono
// ou de um dono que o pai nunca deu, ou abaixo do atraso mínimo; evento SSE
// com CR, LF ou NUL no event ou no id, ou retry fora da faixa; base64
// inválido; mensagem acima de 1 MiB; código de fechamento fora da lista;
// ações demais na resposta, ou para uma conexão, ou bytes demais — os bytes
// UTF-8 dos textos e os do binário já decodificado, do mesmo jeito que o
// prelúdio conta. Os tetos de uma resposta não são os de uma chamada: o
// prelúdio confere cada chamada (um handle, um callback) e o trabalhador
// corta o lote no limiar, então uma resposta honesta tem até o limiar mais
// uma chamada cheia (maxParentActions, maxParentBytes, maxParentSendsPerConnection)
// — e nada além disso. Não é a conta da linha: é o protocolo que garante que
// as ações cabem nela, mandando em base64 o texto que os escapes do JSON
// incham (useBase64). Um campo em base64 fora do protocolo nem chega aqui: a
// linha não decodifica. alocado diz se uma identidade foi dada pelo pai.
// Devolve os binários já decodificados, na posição de cada ação.
//
// O que pode ser corrida — a conexão que acabou de fechar, o temporizador
// que já venceu — não é conferido aqui: aplicar o descarta em silêncio.
func validateActions(actions []action, allocated func(con uint64) bool) ([][]byte, error) {
	if len(actions) > maxParentActions {
		return nil, fmt.Errorf("ações demais: %d", len(actions)) //i18n:keep vai só para o log
	}
	var bins [][]byte
	sends := map[uint64]int{}
	bytes := 0
	for i := range actions {
		a := &actions[i]
		isSend := false
		switch a.A {
		case actionEvent:
			isSend = true
			if strings.ContainsAny(a.Event, "\r\n\x00") || len(a.Event) > maxSSEField {
				return nil, fmt.Errorf("event fora da forma") //i18n:keep vai só para o log
			}
			if a.IDSSE != nil && (strings.ContainsAny(*a.IDSSE, "\r\n\x00") || len(*a.IDSSE) > maxSSEField) {
				return nil, fmt.Errorf("id fora da forma") //i18n:keep vai só para o log
			}
			if a.Retry != nil && (*a.Retry < minRetry || *a.Retry > maxRetry) {
				return nil, fmt.Errorf("retry fora da faixa: %d", *a.Retry) //i18n:keep vai só para o log
			}
			bytes += len(a.Event)
			if a.IDSSE != nil {
				bytes += len(*a.IDSSE)
			}
			if a.Data != nil {
				if len(*a.Data) > maxStreamMessage {
					return nil, fmt.Errorf("data acima do teto") //i18n:keep vai só para o log
				}
				bytes += len(*a.Data)
			}
		case actionComment:
			isSend = true
			if a.Message == nil || strings.ContainsAny(*a.Message, "\r\n") || len(*a.Message) > maxComment {
				return nil, fmt.Errorf("comentário fora da forma") //i18n:keep vai só para o log
			}
			bytes += len(*a.Message)
		case actionSend:
			isSend = true
			switch {
			case a.Message != nil && a.Bin == "":
				if len(*a.Message) > maxStreamMessage {
					return nil, fmt.Errorf("mensagem acima do teto") //i18n:keep vai só para o log
				}
				bytes += len(*a.Message)
			case a.Message == nil && a.Bin != "":
				if base64.StdEncoding.DecodedLen(len(a.Bin)) > maxStreamMessage+2 {
					return nil, fmt.Errorf("binário acima do teto") //i18n:keep vai só para o log
				}
				b, err := base64.StdEncoding.DecodeString(a.Bin)
				if err != nil || len(b) > maxStreamMessage {
					return nil, fmt.Errorf("binário inválido ou acima do teto") //i18n:keep vai só para o log
				}
				if bins == nil {
					bins = make([][]byte, len(actions))
				}
				bins[i] = b
				bytes += len(b)
			default:
				return nil, fmt.Errorf("enviar sem texto nem binário, ou com os dois") //i18n:keep vai só para o log
			}
		case actionClose:
			if a.Code != 0 && !dommock.MockCloseCodeAllowed(a.Code) {
				return nil, fmt.Errorf("código de fechamento fora da lista: %d", a.Code) //i18n:keep vai só para o log
			}
		case actionArm:
			if a.Tid == 0 || !allocated(a.Dono) {
				return nil, fmt.Errorf("armar sem dono que o pai deu: %d", a.Dono) //i18n:keep vai só para o log
			}
			minimum := minTimeout
			if a.Rep {
				minimum = minInterval
			}
			if time.Duration(a.Ms)*time.Millisecond < minimum {
				return nil, fmt.Errorf("armar abaixo do mínimo: %d ms", a.Ms) //i18n:keep vai só para o log
			}
		case actionDisarm:
		case actionRespond:
			if (a.Res == nil) == (a.Error == nil) {
				return nil, fmt.Errorf("responder sem uma resposta e um erro") //i18n:keep vai só para o log
			}
		default:
			return nil, fmt.Errorf("ação desconhecida: %q", truncateUTF8(a.A, 32)) //i18n:keep vai só para o log
		}
		if (a.A != actionArm && a.A != actionDisarm) && a.Con == 0 {
			return nil, fmt.Errorf("ação %s sem conexão", a.A) //i18n:keep vai só para o log
		}
		if isSend {
			sends[a.Con]++
			if sends[a.Con] > maxParentSendsPerConnection {
				return nil, fmt.Errorf("envios demais para a conexão %d", a.Con) //i18n:keep vai só para o log
			}
		}
		if bytes > maxParentBytes {
			return nil, fmt.Errorf("bytes demais numa resposta: %d", bytes) //i18n:keep vai só para o log
		}
	}
	if bins == nil {
		bins = make([][]byte, len(actions))
	}
	return bins, nil
}

// aplicar executa as ações já conferidas, em ordem. O que é de uma conexão
// ou de um pedido que já acabou é descartado em silêncio: o cliente pode ter
// saído no meio do lote.
func (l *loop) apply(actions []action, bins [][]byte) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i := range actions {
		a := &actions[i]
		switch a.A {
		case actionSend, actionEvent, actionComment:
			c := l.connections[a.Con]
			if c == nil || (a.A == actionSend) != (c.kind == mockserver.StreamWebSocket) {
				continue
			}
			if !c.enqueue(frameFromAction(a, bins[i]), l.s) {
				// O cliente não lê: a fila de saída encheu. O código fica
				// sabendo (onClose com 1008).
				l.removeLocked(c, 1008, reasonSlowReader, true, true)
			}
		case actionClose:
			c := l.connections[a.Con]
			if c == nil {
				continue
			}
			code := a.Code
			if code == 0 {
				code = 1000
			}
			reason := fixedReason(truncateUTF8(strings.ToValidUTF8(a.Reason, "�"), maxCloseReason))
			if a.Interrompido {
				reason = reasonInterrupted
			}
			// O trabalhador já esqueceu a conexão: não há o que avisar.
			l.removeLocked(c, code, reason, false, false)
		case actionArm:
			l.armLocked(a)
		case actionDisarm:
			if t := l.timers[a.Tid]; t != nil {
				l.forgetLocked(t)
			}
		case actionRespond:
			if ch := l.waiters[a.Con]; ch != nil {
				delete(l.waiters, a.Con)
				l.disarmOwnerLocked(a.Con)
				ch <- waitEnd{a: *a}
			}
		}
	}
}

// frameFromAction converte uma ação de envio já conferida.
func frameFromAction(a *action, bin []byte) mockserver.Frame {
	switch a.A {
	case actionEvent:
		ev := &mockserver.SSEEvent{Event: a.Event}
		if a.Data != nil {
			ev.Data, ev.HasData = *a.Data, true
		}
		if a.IDSSE != nil {
			ev.ID, ev.HasID = *a.IDSSE, true
		}
		if a.Retry != nil {
			ev.Retry, ev.HasRetry = *a.Retry, true
		}
		return mockserver.Frame{Event: ev}
	case actionComment:
		t := *a.Message
		return mockserver.Frame{Comment: &t}
	}
	if a.Message != nil {
		return mockserver.Frame{Data: []byte(*a.Message)}
	}
	return mockserver.Frame{Data: bin, Binary: true}
}

// frameSize é quanto um envio pesa na fila de saída.
func frameSize(e mockserver.Frame) int64 {
	switch {
	case e.Event != nil:
		return int64(len(e.Event.Data) + len(e.Event.Event) + len(e.Event.ID) + 16)
	case e.Comment != nil:
		return int64(len(*e.Comment) + 4)
	}
	return int64(len(e.Data))
}

// armLocked arma no pai o temporizador que o trabalhador pediu, dentro
// dos tetos (quantos por coleção e por dono; o prelúdio já os confere, e o
// pai não arma além deles). Um dono que já acabou — a conexão que fechou, o
// pedido que respondeu — não arma nada: o trabalhador vai esquecê-lo.
func (l *loop) armLocked(a *action) {
	if l.timers[a.Tid] != nil || len(l.timers) >= maxTimers ||
		l.byOwner[a.Dono] >= maxTimersPerOwner {
		return
	}
	if l.connections[a.Dono] == nil && l.waiters[a.Dono] == nil {
		return
	}
	d := time.Duration(a.Ms) * time.Millisecond
	t := &timer{tid: a.Tid, owner: a.Dono, period: d, rep: a.Rep, next: time.Now().Add(d)}
	t.timer = time.AfterFunc(d, func() { l.fired(t) })
	l.timers[a.Tid] = t
	l.byOwner[a.Dono]++
}

// forgetLocked desarma e esquece um temporizador.
func (l *loop) forgetLocked(t *timer) {
	t.timer.Stop()
	delete(l.timers, t.tid)
	if l.byOwner[t.owner]--; l.byOwner[t.owner] <= 0 {
		delete(l.byOwner, t.owner)
	}
}

// venceu põe o evento do temporizador na fila — uma vez só: um intervalo
// que vence de novo antes de o anterior ser entregue não acumula, como no
// navegador. O intervalo se rearma sozinho, em ritmo fixo.
func (l *loop) fired(t *timer) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.timers[t.tid] != t {
		return
	}
	if !t.queued {
		t.queued = true
		l.queue = append(l.queue, queueItem{ev: parentEvent{E: eventTimer, Tid: t.tid}})
		l.notify()
	}
	if !t.rep {
		l.forgetLocked(t)
		return
	}
	// Ritmo fixo, e não atraso fixo: o próximo vencimento conta do
	// anterior, para o intervalo não escorregar a cada volta (medido com
	// Reset(periodo): 10 tiques de 1 s em 10,060 s). Um intervalo atrasado
	// demais pula as voltas perdidas.
	now := time.Now()
	t.next = t.next.Add(t.period)
	if t.next.Before(now) {
		t.next = now.Add(t.period)
	}
	t.timer.Reset(time.Until(t.next))
}

// Por que uma conexão não abriu.
const (
	opened = iota
	collectionFull
	resquiFull
	// loopStopped: a coleção parou (Stop, Close, Reconfigure) entre a
	// resposta do trabalhador e o registro da conexão.
	loopStopped
)

// abrir registra a conexão con nos tetos de conexões. Se recusada por teto,
// avisa o trabalhador (1013). Se o laço já parou (Stop concorrente sem pegar
// a vez), recusa sem avisar para não criar conexão zumbi nem prender orçamento
// de entrada. Headers e subprotocolo passam pela mesma conferência da
// resposta comum.
func (l *loop) open(con uint64, f *streamOutput, locale i18n.Locale) (*connection, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stopped {
		return nil, loopStopped
	}
	reject := opened
	switch {
	case len(l.connections) >= maxConnectionsPerCollection:
		reject = collectionFull
	case l.s.connections.Add(1) > maxTotalConnections:
		l.s.connections.Add(-1)
		reject = resquiFull
	}
	if reject != opened {
		l.queue = append(l.queue, queueItem{ev: parentEvent{E: eventClosed, Con: con, Code: 1013}})
		l.ensurePumpLocked()
		l.notify()
		return nil, reject
	}
	c := &connection{l: l, id: con, kind: f.Kind, protocol: sanitizeSubprotocol(f.Protocol),
		headers: sanitizeStreamHeaders(f.Headers), locale: locale,
		notify: make(chan struct{}, 1), inbound: make(chan struct{}, maxPendingInbound), closed: make(chan struct{})}
	l.connections[con] = c
	l.s.registerConnection(c)
	l.ensurePumpLocked()
	return c, opened
}

// sanitizeStreamHeaders confere os headers da abertura de um fluxo como
// validateResponse confere os da resposta comum: nome que o servidor de mock
// permite, valor até maxHeaderValue e sem CR, LF nem NUL. O que não
// passa é descartado. O teto de quantos (maxOutputHeaders) é de
// validateShape: o prelúdio recusa mais que isso, e só um trabalhador
// adulterado o manda.
func sanitizeStreamHeaders(h [][2]string) [][2]string {
	out := make([][2]string, 0, len(h))
	for _, pair := range h {
		name, val := pair[0], pair[1]
		if !mockserver.AllowedHeader(name) || len(val) > maxHeaderValue || strings.ContainsAny(val, "\r\n\x00") {
			continue
		}
		out = append(out, [2]string{name, val})
	}
	return out
}

// sanitizeSubprotocol é o subprotocolo do WebSocket, ou "" quando ele não é um
// texto que caiba num header: até maxSSEField bytes, sem caractere de
// controle. O prelúdio só devolve um dos que o cliente ofereceu, e o aperto
// de mão só aceita um destes; isto é para o trabalhador adulterado.
func sanitizeSubprotocol(p string) string {
	if len(p) > maxSSEField {
		return ""
	}
	for i := 0; i < len(p); i++ {
		if p[i] < 0x20 || p[i] == 0x7f {
			return ""
		}
	}
	return p
}

// stopReason é o motivo com que a coleção parou (o do Stop, do Close ou
// do Reconfigure): é a mensagem do pedido que chegou ao laço depois disso.
func (l *loop) stopReason() closeReason {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stopCause == nil {
		return reasonDisabled
	}
	return l.stopCause
}

// removeLocked fecha a conexão no cliente, remove do laço e desarma seus
// temporizadores. Remove também mensagens pendentes da fila devolvendo vaga e
// orçamento de entrada. avisar envia fechou ao trabalhador; descartar limpa a
// fila de saída.
func (l *loop) removeLocked(c *connection, code int, reason closeReason, notify, discardOut bool) {
	if l.connections[c.id] != c {
		return
	}
	text := reason(c.locale)
	c.finish(code, text, discardOut)
	delete(l.connections, c.id)
	l.s.connections.Add(-1)
	l.s.forgetConnection(c)
	l.disarmOwnerLocked(c.id)
	l.removeFromQueueLocked(c)
	if notify {
		l.queue = append(l.queue, queueItem{ev: parentEvent{E: eventClosed, Con: c.id, Code: code,
			Reason: truncateUTF8(strings.ToValidUTF8(text, "�"), maxCloseReason)}})
		l.notify()
	}
}

// removeFromQueueLocked tira da fila as mensagens da conexão c, devolvendo a
// vaga e a reserva de cada uma. Quem chama tem l.mu.
func (l *loop) removeFromQueueLocked(c *connection) {
	kept := l.queue[:0]
	for _, it := range l.queue {
		if it.from == c {
			c.releaseInbound()
			l.s.inbound.release(it.bytes)
			continue
		}
		kept = append(kept, it)
	}
	clear(l.queue[len(kept):])
	l.queue = kept
}

func (l *loop) disarmOwnerLocked(owner uint64) {
	for _, t := range l.timers {
		if t.owner == owner {
			l.forgetLocked(t)
		}
	}
}

// reiniciar é o fim de uma época: o trabalhador morreu, o programa foi
// recarregado, a coleção parou ou o Resqui está saindo, e as closures se
// foram. Toda conexão fecha (o WebSocket com codigo — 1011 na morte, 1012
// na recarga, 1001 no desligar —, o SSE terminando o corpo, e o EventSource
// reconecta sozinho no código novo), todo temporizador cai, todo pedido
// pendente recebe o erro e a fila é descartada.
//
// As closures se foram, e por isso o onClose do código não roda: o
// trabalhador não recebe o evento fechou (o runtime que o guardava foi
// trocado, ou morreu). O cliente recebe o código; o código do mock, nada.
func (l *loop) reset(code int, reason closeReason) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.resetLocked(code, reason)
}

// resetLocked é o reiniciar de quem já tem l.mu.
func (l *loop) resetLocked(code int, reason closeReason) {
	l.epoch++
	for _, c := range l.connections {
		l.removeLocked(c, code, reason, false, false)
	}
	for _, t := range l.timers {
		l.forgetLocked(t)
	}
	for con, ch := range l.waiters {
		delete(l.waiters, con)
		ch <- waitEnd{reason: reason}
	}
	for _, it := range l.queue {
		if it.from != nil {
			it.from.releaseInbound()
			l.s.inbound.release(it.bytes)
		}
	}
	l.queue = nil
	l.again = false
}

// encerrar é o fim da coleção (Stop, Close, Reconfigure): o fim da época e
// a bomba parada, sob a mesma trava — senão uma conexão registrada entre os
// dois passos escaparia do fim e ficaria num laço sem bomba.
func (l *loop) shutdown(code int, reason closeReason) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.resetLocked(code, reason)
	if !l.stopped {
		l.stopped = true
		l.stopCause = reason
		close(l.stop)
	}
}

// esperar registra a espera de um handle pendente no teto da coleção; recusa
// se o laço já parou (ninguém mais resolveria a promessa).
func (l *loop) waitSlot(con uint64) (ch chan waitEnd, reject int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stopped {
		return nil, loopStopped
	}
	l.ensurePumpLocked()
	if len(l.waiters) >= maxPending {
		l.queue = append(l.queue, queueItem{ev: parentEvent{E: eventClosed, Con: con}})
		l.notify()
		return nil, collectionFull
	}
	ch = make(chan waitEnd, 1)
	l.waiters[con] = ch
	return ch, opened
}

// desistir: o cliente de um handle pendente saiu, ou a espera passou do
// teto. Os temporizadores do pedido caem, e o trabalhador esquece a promessa.
func (l *loop) giveUp(con uint64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.waiters[con]; !ok {
		return
	}
	delete(l.waiters, con)
	l.disarmOwnerLocked(con)
	l.queue = append(l.queue, queueItem{ev: parentEvent{E: eventClosed, Con: con}})
	l.notify()
}

// contar diz quantas conexões, temporizadores e pedidos pendentes a coleção
// tem (para os testes e o log).
func (l *loop) count() (conns, timers, pendingList int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.connections), len(l.timers), len(l.waiters)
}

// conexao é um fluxo aberto no pai (fila de saída com teto e vagas de entrada
// para contrapressão). Implementa mockserver.Stream.
type connection struct {
	l        *loop
	id       uint64
	kind     string
	protocol string
	headers  [][2]string
	// idioma é o do pedido que abriu a conexão: os motivos de fechamento
	// que o pai escreve saem nele.
	locale i18n.Locale

	mu       sync.Mutex
	outbound []mockserver.Frame
	// bytes é o que a fila de saída tem reservado no orçamento do Resqui.
	bytes  int64
	done   bool
	notify chan struct{}
	// entrada são as vagas de mensagens do cliente esperando o trabalhador.
	inbound chan struct{}
	// fechada fecha quando o pai fecha a conexão.
	closed chan struct{}
}

var _ mockserver.Stream = (*connection)(nil)

// Kind implementa mockserver.Stream.
func (c *connection) Kind() string { return c.kind }

// Protocol implementa mockserver.Stream.
func (c *connection) Protocol() string { return c.protocol }

// Headers implementa mockserver.Stream.
func (c *connection) Headers() [][2]string { return c.headers }

func (c *connection) wake() {
	select {
	case c.notify <- struct{}{}:
	default:
	}
}

// enfileirar põe um envio na fila de saída; falso quando ele não cabe nos
// tetos da própria conexão (o cliente não lê), ou quando o orçamento do
// Resqui está cheio e é esta a conexão com a maior fila. Quem chama tem l.mu
// — e só quem tem l.mu enfileira nesta conexão: entre soltar c.mu e pegá-lo
// de novo, a fila dela só pode ter diminuído (o Wait) ou acabado.
func (c *connection) enqueue(e mockserver.Frame, s *Supervisor) bool {
	n := frameSize(e)
	c.mu.Lock()
	if c.done {
		c.mu.Unlock()
		return true
	}
	if len(c.outbound) >= maxOutboundQueue || c.bytes+n > maxQueueBytes {
		c.mu.Unlock()
		return false
	}
	mine := c.bytes
	c.mu.Unlock()
	if !s.reserveOutbound(n, c, mine) {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.done {
		s.outbound.release(n)
		return true
	}
	c.outbound = append(c.outbound, e)
	c.bytes += n
	c.wake()
	return true
}

// reserveOutbound reserva n bytes no orçamento de saída. Se cheio, despeja a
// conexão com a MAIOR fila (a que não lê), e não a que está enviando agora.
// Retorna falso quando c já tem a maior fila. Termina em no máximo
// maxTotalConnections voltas.
func (s *Supervisor) reserveOutbound(n int64, c *connection, mine int64) bool {
	for !s.outbound.tryAcquire(n) {
		v := s.largestQueue(c, mine)
		if v == nil {
			return false
		}
		v.evict(mine)
	}
	return true
}

// registerConnection e forgetConnection mantêm a lista de todas as conexões
// abertas do Resqui, de todas as coleções: é nela que reserveOutbound procura
// a maior fila. Quem chama tem o l.mu da conexão (a ordem das travas é
// l.mu, depois s.fluxosMu, depois c.mu).
func (s *Supervisor) registerConnection(c *connection) {
	s.streamsMu.Lock()
	defer s.streamsMu.Unlock()
	if s.openConns == nil {
		s.openConns = map[*connection]struct{}{}
	}
	s.openConns[c] = struct{}{}
}

func (s *Supervisor) forgetConnection(c *connection) {
	s.streamsMu.Lock()
	defer s.streamsMu.Unlock()
	delete(s.openConns, c)
}

// largestQueue acha, entre as conexões abertas, a de maior fila de saída, se
// ela tiver mais que acima bytes; nil se nenhuma tiver. fora não conta.
func (s *Supervisor) largestQueue(exclude *connection, above int64) *connection {
	s.streamsMu.Lock()
	defer s.streamsMu.Unlock()
	var largest *connection
	for c := range s.openConns {
		if c == exclude {
			continue
		}
		c.mu.Lock()
		b, end := c.bytes, c.done
		c.mu.Unlock()
		if !end && b > above {
			largest, above = c, b
		}
	}
	return largest
}

// despejar fecha a conexão que não lê para o orçamento do Resqui caber: o
// que estava na fila de saída dela é descartado e devolvido agora, e o fim
// (1008, "o cliente não lê") vai ao cliente. O laço dela — que pode ser de
// outra coleção, e cuja trava quem chama não pode pegar — a tira da lista e
// avisa o trabalhador (o onClose(1008) roda) numa goroutine à parte. Nada
// acontece se, nesse meio-tempo, a fila dela baixou de acima bytes (o
// cliente voltou a ler) ou ela já acabou.
func (c *connection) evict(above int64) {
	c.mu.Lock()
	if c.done || c.bytes <= above {
		c.mu.Unlock()
		return
	}
	c.finishLocked(1008, reasonSlowReader(c.locale), true)
	c.mu.Unlock()
	go func() {
		l := c.l
		l.mu.Lock()
		defer l.mu.Unlock()
		l.removeLocked(c, 1008, reasonSlowReader, true, true)
	}()
}

// terminar enfileira o fim (se ainda não houver) e acorda quem espera.
// descartar joga fora o que a fila tinha: o cliente que não lê não vai
// recebê-lo.
func (c *connection) finish(code int, reason string, discardOut bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.finishLocked(code, reason, discardOut)
}

// finishLocked é o terminar de quem já tem c.mu.
func (c *connection) finishLocked(code int, reason string, discardOut bool) {
	if c.done {
		return
	}
	c.done = true
	if discardOut {
		c.outbound = nil
		c.l.s.outbound.release(c.bytes)
		c.bytes = 0
	}
	c.outbound = append(c.outbound, mockserver.Frame{Close: true, Code: code, Reason: reason})
	close(c.closed)
	c.wake()
}

// Wait implementa mockserver.Stream: aguarda e drena a fila de saída.
func (c *connection) Wait(ctx context.Context) ([]mockserver.Frame, error) {
	for {
		c.mu.Lock()
		if len(c.outbound) > 0 {
			out := c.outbound
			c.outbound = nil
			c.l.s.outbound.release(c.bytes)
			c.bytes = 0
			c.mu.Unlock()
			return out, nil
		}
		c.mu.Unlock()
		select {
		case <-c.notify:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// Receive implementa mockserver.Stream: enfileira a mensagem com contrapressão
// (vaga por conexão e orçamento global de entrada).
func (c *connection) Receive(ctx context.Context, rawData []byte, binary bool) error {
	select {
	case c.inbound <- struct{}{}:
	case <-c.closed:
		return errConnectionClosed
	case <-ctx.Done():
		return ctx.Err()
	}
	l := c.l
	n := int64(len(rawData))
	if err := l.s.inbound.acquire(ctx, n, c.closed); err != nil {
		c.releaseInbound()
		return err
	}
	ev := parentEvent{E: eventMsg, Con: c.id}
	if binary || !utf8.Valid(rawData) {
		ev.Bin = base64.StdEncoding.EncodeToString(rawData)
	} else {
		t := string(rawData)
		ev.Message = &t
	}
	l.mu.Lock()
	if l.connections[c.id] != c {
		l.mu.Unlock()
		c.releaseInbound()
		l.s.inbound.release(n)
		return errConnectionClosed
	}
	l.queue = append(l.queue, queueItem{ev: ev, bytes: n, lineBytes: eventSize(ev), from: c})
	l.mu.Unlock()
	l.notify()
	return nil
}

func (c *connection) releaseInbound() {
	select {
	case <-c.inbound:
	default:
	}
}

// Shutdown implementa mockserver.Stream: avisa o trabalhador (onClose) e libera
// a fila de saída.
func (c *connection) Shutdown(code int, reason string) {
	l := c.l
	l.mu.Lock()
	l.removeLocked(c, code, fixedReason(reason), true, false)
	l.mu.Unlock()
	c.mu.Lock()
	c.outbound = nil
	l.s.outbound.release(c.bytes)
	c.bytes = 0
	c.mu.Unlock()
}
