package aihttp

import (
	"sync"
	"time"
)

// HeartbeatInterval é o intervalo de silêncio após o qual o batimento reemite
// a etapa de espera (durante carga do modelo ou leitura longa do prompt).
const HeartbeatInterval = 5 * time.Second

// Heartbeat emite um valor fixo a cada intervalo sem atividade, serializando
// todas as chamadas a emit com mutex para não concorrer no fluxo da tela.
//
//	waiting := llm.Progress{Stage: ai.MockGenerationWaiting}
//	hb := aihttp.StartHeartbeat(aihttp.HeartbeatInterval, progress, waiting)
//	defer hb.Stop()
//	hb.Emit(waiting)
//	hb.Emit(llm.Progress{Stage: "thinking", Chars: n})
//	hb.Touch()
type Heartbeat[T any] struct {
	interval time.Duration
	emit     func(T)
	beat     T

	mu      sync.Mutex
	last    time.Time // a última atividade (Emit, Touch ou batida)
	stopped bool
	stop    chan struct{}
	done    chan struct{}
}

// StartHeartbeat começa o batimento: a primeira batida sai depois de um
// intervalo inteiro sem atividade (a primeira emissão, logo depois de o
// pedido sair, é de quem chama, com Emit). interval ≤ 0 vale
// HeartbeatInterval. Com emit nil não há goroutine nem emissão nenhuma —
// é a geração sem quem acompanhe.
func StartHeartbeat[T any](interval time.Duration, emit func(T), beat T) *Heartbeat[T] {
	if interval <= 0 {
		interval = HeartbeatInterval
	}
	h := &Heartbeat[T]{interval: interval, emit: emit, beat: beat, last: time.Now(),
		stop: make(chan struct{}), done: make(chan struct{})}
	if emit == nil {
		h.stopped = true
		close(h.done)
		return h
	}
	go h.run()
	return h
}

// run é a goroutine do batimento. Só ela mexe no relógio; Touch e Emit só
// trocam a hora da última atividade, e ela recalcula quanto falta.
func (h *Heartbeat[T]) run() {
	defer close(h.done)
	timer := time.NewTimer(h.interval)
	defer timer.Stop()
	for {
		select {
		case <-h.stop:
			return
		case <-timer.C:
		}
		h.mu.Lock()
		if h.stopped {
			h.mu.Unlock()
			return
		}
		wait := h.interval - time.Since(h.last)
		if wait <= 0 {
			h.emit(h.beat)
			h.last = time.Now()
			wait = h.interval
		}
		h.mu.Unlock()
		timer.Reset(wait)
	}
}

// Emit emite v, sob a mesma trava das batidas, e conta como atividade: a
// próxima batida só sai depois de mais um intervalo de silêncio. Depois de
// Stop, continua emitindo (a última etapa de uma geração pode vir depois),
// só sem batidas.
func (h *Heartbeat[T]) Emit(v T) {
	if h.emit == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.last = time.Now()
	h.emit(v)
}

// Touch registra atividade sem emitir nada: o texto da resposta que chega
// entre duas emissões de progresso também é sinal de vida, e uma batida de
// espera no meio dele faria a tela voltar a "esperando o modelo".
func (h *Heartbeat[T]) Touch() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.last = time.Now()
}

// Stop para o batimento e espera a goroutine sair: depois dele nenhuma
// batida é emitida. Pode ser chamado mais de uma vez. Não o chame de dentro
// da função de progresso (ela roda sob a trava, e Stop esperaria a si mesmo).
func (h *Heartbeat[T]) Stop() {
	h.mu.Lock()
	alreadyStopped := h.stopped
	h.stopped = true
	h.mu.Unlock()
	if !alreadyStopped {
		close(h.stop)
	}
	<-h.done
}
