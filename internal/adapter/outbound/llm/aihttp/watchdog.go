package aihttp

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Prazos da vigia (separados de Client.Timeout, que cortaria fluxos longos).
const (
	// DefaultRemoteIdle é o silêncio tolerado da OpenAI: um raciocínio high
	// sem resumo pode passar minutos sem evento visível.
	DefaultRemoteIdle = 5 * time.Minute
	// DefaultLocalIdle é o silêncio tolerado dos servidores desta máquina:
	// cobre a carga do modelo e a leitura do prompt, que num computador sem
	// GPU dedicada levam minutos sem um byte.
	DefaultLocalIdle = 10 * time.Minute
	// DefaultTotal é o prazo de uma geração inteira, para todos: corta o
	// servidor que goteja um byte por vez e nunca fica ocioso.
	DefaultTotal = 30 * time.Minute
	// DefaultLocalQuick é o prazo de listar os modelos e testar a conexão de
	// um servidor local: é loopback, e a aba não pode ficar esperando.
	DefaultLocalQuick = 3 * time.Second
)

// RemoteTimeouts são os prazos de uma geração na OpenAI.
func RemoteTimeouts() Timeouts {
	return Timeouts{FirstByte: DefaultRemoteIdle, Idle: DefaultRemoteIdle, Total: DefaultTotal}
}

// LocalTimeouts são os prazos de uma geração no LM Studio e no Ollama.
func LocalTimeouts() Timeouts {
	return Timeouts{FirstByte: DefaultLocalIdle, Idle: DefaultLocalIdle, Total: DefaultTotal}
}

// Timeouts são os prazos de uma chamada vigiada. Zero desliga o prazo.
type Timeouts struct {
	// FirstByte é o silêncio tolerado desde Watch até o primeiro byte do
	// corpo: inclui a espera do cabeçalho e o silêncio entre o cabeçalho e o
	// primeiro dado (o LM Studio manda o cabeçalho antes de carregar o
	// modelo). Zero vale Idle.
	FirstByte time.Duration
	// Idle é o silêncio tolerado entre dois pedaços do corpo, depois do
	// primeiro.
	Idle time.Duration
	// Total é o prazo da chamada inteira.
	Total time.Duration
}

// ErrIdle é o sentinela do silêncio além do prazo (antes ou depois do
// primeiro byte); ErrTotal, o do prazo total. A causa de verdade é um
// *TimeoutError, que se reconhece com errors.Is por um dos dois.
var (
	ErrIdle  = i18n.New("o servidor de IA ficou em silêncio por tempo demais")
	ErrTotal = i18n.New("a chamada ao servidor de IA passou do prazo total")
)

// TimeoutError é a causa com que a vigia cancela o contexto.
type TimeoutError struct {
	// Total marca o prazo total; falso é silêncio.
	Total bool
	// FirstByte marca o silêncio antes do primeiro byte do corpo — o
	// servidor nem começou (carga do modelo, leitura do prompt, fila) —; falso
	// é o silêncio no meio do fluxo.
	FirstByte bool
	// After é o prazo que venceu.
	After time.Duration
}

func (e *TimeoutError) Error() string { return e.Unwrap().Error() }

// Unwrap devolve ErrTotal ou ErrIdle: é por ele que errors.Is reconhece a
// causa e i18n.Localize a traduz.
func (e *TimeoutError) Unwrap() error {
	if e.Total {
		return ErrTotal
	}
	return ErrIdle
}

// Watchdog vigia uma chamada: cancela o contexto dela, com um *TimeoutError
// como causa, quando o servidor fica em silêncio além do prazo ou a chamada
// passa do prazo total. Seguro para uso concorrente.
//
// O uso, num cliente:
//
//	ctx, wd := aihttp.Watch(ctx, aihttp.LocalTimeouts())
//	defer wd.Stop()
//	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, url, body)
//	resp, err := client.Do(req)
//	if err != nil {
//		if cause := wd.Cause(); cause != nil { … o servidor não respondeu … }
//		…
//	}
//	defer resp.Body.Close()
//	sse := aihttp.NewSSE(wd.Body(resp.Body), aihttp.Limits{})
//	// um erro de sse.Next que é errors.Is(err, aihttp.ErrIdle) é o silêncio
type Watchdog struct {
	ctx         context.Context
	cancel      context.CancelCauseFunc
	cancelTotal context.CancelFunc
	timeouts    Timeouts

	mu           sync.Mutex
	timer        *time.Timer
	gotFirstByte bool // já chegou o primeiro byte do corpo
	stopped      bool
}

// Watch começa a vigiar: o prazo até o primeiro byte já corre. O contexto
// devolvido é o da chamada (o do http.NewRequestWithContext); cancelar o pai
// também o cancela, sem causa da vigia. Chame Stop quando a chamada acabar,
// para soltar o relógio.
func Watch(parent context.Context, t Timeouts) (context.Context, *Watchdog) {
	if t.FirstByte <= 0 {
		t.FirstByte = t.Idle
	}
	w := &Watchdog{timeouts: t, cancelTotal: func() {}}
	base := parent
	if t.Total > 0 {
		base, w.cancelTotal = context.WithTimeoutCause(parent, t.Total, &TimeoutError{Total: true, After: t.Total})
	}
	w.ctx, w.cancel = context.WithCancelCause(base)
	if t.FirstByte > 0 {
		w.timer = time.AfterFunc(t.FirstByte, w.expired)
	}
	return w.ctx, w
}

// expired é o relógio do silêncio que disparou.
func (w *Watchdog) expired() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stopped {
		return
	}
	timeout := w.timeouts.FirstByte
	if w.gotFirstByte {
		timeout = w.timeouts.Idle
	}
	w.cancel(&TimeoutError{FirstByte: !w.gotFirstByte, After: timeout})
}

// markActivity registra bytes recebidos: o relógio volta a contar o prazo de
// silêncio do meio do fluxo.
func (w *Watchdog) markActivity() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.gotFirstByte = true
	if w.stopped || w.timer == nil {
		return
	}
	if w.timeouts.Idle <= 0 {
		// Só havia prazo até o primeiro byte.
		w.timer.Stop()
		return
	}
	w.timer.Reset(w.timeouts.Idle)
}

// Body embrulha o corpo da resposta: cada leitura com bytes reinicia o prazo
// de silêncio, e a leitura que falha porque a vigia cancelou devolve a causa
// (*TimeoutError) no lugar do "context canceled" do transporte. Close fecha o
// corpo de baixo; não para a vigia (isso é Stop).
func (w *Watchdog) Body(body io.ReadCloser) io.ReadCloser {
	return &watchedBody{body: body, w: w}
}

// Cause devolve o *TimeoutError com que a vigia cancelou a chamada, ou nil
// se ela não cancelou (a chamada correu bem, ou quem cancelou foi o contexto
// de quem pediu).
func (w *Watchdog) Cause() error {
	var te *TimeoutError
	if errors.As(context.Cause(w.ctx), &te) {
		return te
	}
	return nil
}

// Stop para a vigia e cancela o contexto da chamada, soltando o relógio e a
// conexão. Pode ser chamado mais de uma vez; depois dele, a vigia não
// cancela mais nada com causa própria.
func (w *Watchdog) Stop() {
	w.mu.Lock()
	w.stopped = true
	if w.timer != nil {
		w.timer.Stop()
	}
	w.mu.Unlock()
	w.cancel(nil)
	w.cancelTotal()
}

// watchedBody é o corpo de Watchdog.Body.
type watchedBody struct {
	body io.ReadCloser
	w    *Watchdog
}

func (c *watchedBody) Read(p []byte) (int, error) {
	n, err := c.body.Read(p)
	if n > 0 {
		c.w.markActivity()
	}
	if err != nil && err != io.EOF {
		if cause := c.w.Cause(); cause != nil {
			return n, cause
		}
	}
	return n, err
}

func (c *watchedBody) Close() error { return c.body.Close() }
