package script

import (
	"container/heap"
	"context"
	"errors"
	"sync"
	"time"

	"github.com/dop251/goja"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// eventLoop é o laço de eventos de UMA execução de script.
//
// Por que escrito à mão, e não o eventloop do goja_nodejs: aquele engole a
// exceção lançada dentro de um callback de temporizador, cria o próprio
// runtime já com um require() que lê o disco do host, e termina assim que não
// há temporizador — sem saber que existe uma requisição do script em andamento.
//
// Todo JavaScript roda na goroutine que chama run(). As outras goroutines
// (quem executa pm.sendRequest ou fala com o jar de cookies) só entregam
// conclusões pela fila, e é o laço que as executa: um goja.Runtime não pode
// ser tocado por duas goroutines.
type eventLoop struct {
	vm  *goja.Runtime
	ctx context.Context

	seq        int64
	active     map[int64]*timer
	queue      timerQueue
	immediates []*timer
	pending    int // operações do host que ainda vão responder

	mu    sync.Mutex
	ready []func() error // conclusões entregues por outras goroutines
	wake  chan struct{}

	// firstErr guarda a primeira exceção que escapou de um callback. O
	// Postman relata cada uma e segue rodando os outros temporizadores; como
	// erro do script vale a primeira, e as demais só são contadas — um
	// setInterval que lança a cada tique não pode acumular erros até o prazo.
	firstErr  error
	otherErrs int
}

// maxTimers impede que um laço de script que só agenda (`for(;;)
// setTimeout(f)`) consuma a memória do processo antes de o prazo estourar.
const maxTimers = 10_000

// maxTimerDelay é o maior atraso que um temporizador aceita, em
// milissegundos: o inteiro de 32 bits dos navegadores e do Node. Acima disso
// eles disparam em 1 ms, e aqui também — além de ser o que evita o estouro na
// conversão para time.Duration.
const maxTimerDelay = 1<<31 - 1

type timer struct {
	id       int64
	when     time.Time
	interval time.Duration // > 0 em setInterval
	fn       goja.Callable
	args     []goja.Value
	index    int // posição no heap; -1 fora dele
}

func newEventLoop(ctx context.Context, vm *goja.Runtime) *eventLoop {
	return &eventLoop{
		vm: vm, ctx: ctx,
		active: map[int64]*timer{},
		wake:   make(chan struct{}, 1),
	}
}

// install define no runtime as seis funções de temporizador. Os ids são
// números, como no sandbox do Postman (e não objetos, como no Node).
func (l *eventLoop) install() error {
	schedule := func(repeat, immediate bool) func(goja.FunctionCall) goja.Value {
		return func(call goja.FunctionCall) goja.Value {
			fn, ok := goja.AssertFunction(call.Argument(0))
			if !ok {
				// Navegadores aceitam string e fazem eval; aqui não: código
				// vindo de dado é o tipo de conveniência que vira injeção.
				panic(l.vm.NewTypeError("%s", i18n.Tc(l.ctx, "o primeiro argumento do temporizador deve ser uma função")))
			}
			if len(l.active) >= maxTimers {
				panic(l.vm.NewTypeError("%s", i18n.Tc(l.ctx, "limite de %d temporizadores ativos excedido", maxTimers)))
			}
			l.seq++
			t := &timer{id: l.seq, fn: fn, index: -1}
			firstArg := 2
			if immediate {
				firstArg = 1
			}
			if len(call.Arguments) > firstArg {
				t.args = append(t.args, call.Arguments[firstArg:]...)
			}
			l.active[t.id] = t
			if immediate {
				l.immediates = append(l.immediates, t)
				return l.vm.ToValue(t.id)
			}
			ms := call.Argument(1).ToInteger()
			switch {
			case ms < 0:
				ms = 0
			case ms > maxTimerDelay:
				ms = 1
			}
			delay := time.Duration(ms) * time.Millisecond
			if repeat {
				// Intervalo zero giraria o laço sem parar; o Node também sobe para 1 ms.
				if delay < time.Millisecond {
					delay = time.Millisecond
				}
				t.interval = delay
			}
			t.when = time.Now().Add(delay)
			heap.Push(&l.queue, t)
			return l.vm.ToValue(t.id)
		}
	}
	cancel := func(call goja.FunctionCall) goja.Value {
		// Qualquer clear* cancela qualquer tipo, como nos navegadores: scripts
		// reais chamam clearTimeout com id de setInterval.
		id := call.Argument(0).ToInteger()
		if t, ok := l.active[id]; ok {
			delete(l.active, id)
			if t.index >= 0 {
				heap.Remove(&l.queue, t.index)
			}
		}
		return goja.Undefined()
	}
	for name, fn := range map[string]func(goja.FunctionCall) goja.Value{
		"setTimeout": schedule(false, false), "setInterval": schedule(true, false), "setImmediate": schedule(false, true),
		"clearTimeout": cancel, "clearInterval": cancel, "clearImmediate": cancel,
	} {
		if err := l.vm.Set(name, fn); err != nil {
			return err
		}
	}
	return nil
}

// startOp registra que o host vai responder mais tarde. Enquanto houver
// uma operação em andamento o script não termina — é o que faz o callback de
// pm.sendRequest rodar depois de o corpo do script já ter acabado.
//
// A função devolvida pode ser chamada de QUALQUER goroutine, uma única vez;
// o que ela recebe roda na goroutine do laço. O erro que essa função devolve
// para o laço: é como uma interrupção nascida dentro do callback (o
// skipRequest chamado ao receber uma resposta) chega a quem precisa parar.
func (l *eventLoop) startOp() (complete func(func() error)) {
	l.pending++
	var once sync.Once
	return func(fn func() error) {
		once.Do(func() {
			l.mu.Lock()
			l.ready = append(l.ready, func() error {
				l.pending--
				return fn()
			})
			l.mu.Unlock()
			// Canal de capacidade 1 e envio sem bloqueio: se o laço já foi
			// embora (prazo estourado), quem conclui não fica preso para sempre.
			select {
			case l.wake <- struct{}{}:
			default:
			}
		})
	}
}

// call executa um callback do script e classifica o que escapar dele.
// Devolve erro só quando o laço tem que parar (interrupção); exceção comum de
// JavaScript é anotada e a vida segue.
func (l *eventLoop) call(fn goja.Callable, args ...goja.Value) error {
	_, err := fn(goja.Undefined(), args...)
	return l.classify(err)
}

func (l *eventLoop) classify(err error) error {
	if err == nil {
		return nil
	}
	var interrupted *goja.InterruptedError
	if errors.As(err, &interrupted) {
		return err
	}
	if l.firstErr == nil {
		l.firstErr = err
	} else {
		l.otherErrs++
	}
	return nil
}

// run gira o laço até não restar nada que possa acontecer: nenhum
// temporizador, nenhum imediato, nenhuma operação do host em andamento.
// A ordem dentro de cada volta é a das fases do Node — temporizadores
// vencidos, conclusões do host, imediatos —, e depois de cada callback o goja
// já esvaziou a fila de microtarefas (promises), como manda a especificação.
func (l *eventLoop) run() error {
	for {
		if err := l.ctx.Err(); err != nil {
			return err
		}

		// 1. Temporizadores vencidos, em ordem de vencimento.
		now := time.Now()
		for l.queue.Len() > 0 && !l.queue[0].when.After(now) {
			t := heap.Pop(&l.queue).(*timer)
			if t.interval > 0 {
				t.when = time.Now().Add(t.interval)
				heap.Push(&l.queue, t)
			} else {
				delete(l.active, t.id)
			}
			if err := l.call(t.fn, t.args...); err != nil {
				return err
			}
			if err := l.ctx.Err(); err != nil {
				return err
			}
		}

		// 2. Conclusões do host que já chegaram.
		l.mu.Lock()
		ready := l.ready
		l.ready = nil
		l.mu.Unlock()
		for i, fn := range ready {
			if err := l.ctx.Err(); err != nil {
				// O prazo acabou no meio da leva: as que sobraram ainda contam
				// como entregues, só não rodam.
				l.pending -= len(ready) - i
				return err
			}
			if err := fn(); err != nil {
				l.pending -= len(ready) - i - 1
				return err
			}
		}

		// 3. Imediatos: só os que estavam na fila no começo da volta. Um
		// imediato que agenda outro não pode impedir os temporizadores de rodar.
		immediates := l.immediates
		l.immediates = nil
		for _, t := range immediates {
			if _, alive := l.active[t.id]; !alive {
				continue // cancelado por clearImmediate
			}
			delete(l.active, t.id)
			if err := l.call(t.fn, t.args...); err != nil {
				return err
			}
		}

		if len(ready) > 0 || len(immediates) > 0 || len(l.immediates) > 0 {
			continue // algo rodou e pode ter agendado mais coisa
		}
		if l.queue.Len() == 0 && l.pending == 0 {
			return nil
		}

		// 4. Nada a fazer agora: dormir até o próximo temporizador, uma
		// conclusão do host ou o fim do prazo — o que vier primeiro.
		var timerCh <-chan time.Time
		var stop func() bool
		if l.queue.Len() > 0 {
			t := time.NewTimer(time.Until(l.queue[0].when))
			timerCh, stop = t.C, t.Stop
		}
		select {
		case <-timerCh:
		case <-l.wake:
		case <-l.ctx.Done():
		}
		if stop != nil {
			stop()
		}
	}
}

// timerQueue é um heap de temporizadores por vencimento; o empate é decidido
// pela ordem de criação, para `setTimeout(a, 0); setTimeout(b, 0)` rodar a
// antes de b sempre.
type timerQueue []*timer

func (f timerQueue) Len() int { return len(f) }
func (f timerQueue) Less(i, j int) bool {
	if f[i].when.Equal(f[j].when) {
		return f[i].id < f[j].id
	}
	return f[i].when.Before(f[j].when)
}
func (f timerQueue) Swap(i, j int) {
	f[i], f[j] = f[j], f[i]
	f[i].index, f[j].index = i, j
}
func (f *timerQueue) Push(x any) {
	t := x.(*timer)
	t.index = len(*f)
	*f = append(*f, t)
}
func (f *timerQueue) Pop() any {
	old := *f
	t := old[len(old)-1]
	old[len(old)-1] = nil
	*f = old[:len(old)-1]
	t.index = -1
	return t
}
