package mockjs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/mockserver"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
)

// WorkerCommand é o subcomando oculto que transforma o binário do Resqui num
// trabalhador do sandbox: `resqui mock-worker`. cmd/resqui o despacha antes
// de flag.Parse e do indicador da barra de menu — senão as flags do servidor
// recusariam o argumento e o macOS ganharia um segundo ícone.
const WorkerCommand = "mock-worker"

// Config é o que o supervisor precisa de fora do pacote.
type Config struct {
	// Version é a versão do binário, conferida no aperto de mão.
	Version string
	// Command monta o comando que sobe um trabalhador. nil é o próprio
	// executável (os.Executable, sem links simbólicos, resolvido uma vez em
	// New) com WorkerCommand; os
	// testes passam o binário de teste, reconhecido no TestMain. O
	// supervisor põe por cima o ambiente vazio, o diretório e os pipes.
	Command func() *exec.Cmd
	// Log recebe as subidas, mortes e a degradação do Seatbelt. nil é
	// slog.Default().
	Log *slog.Logger
	// WithoutSystemSandbox desliga a camada do sistema (o Seatbelt no
	// macOS). Para os testes do caminho sem ela; o Resqui não a desliga.
	WithoutSystemSandbox bool
}

// Supervisor cuida dos trabalhadores: um por coleção com mock com código no
// ar (no máximo maxWorkers), mais os avulsos do teste e da
// conferência de sintaxe. Seguro para uso concorrente.
type Supervisor struct {
	cfg Config
	// recuos e pausa são os de limits.go; ficam no valor para os testes do
	// disjuntor não esperarem segundos.
	backoffs []time.Duration
	pause    time.Duration

	mu          sync.Mutex
	collections map[string]*collection
	// vivos são todos os processos no ar, das coleções e avulsos: é o que o
	// Close encerra.
	aliveProcs map[*process]struct{}
	closed     bool

	ephemerals chan struct{}
	// conexoes conta os fluxos abertos de todas as coleções
	// (maxTotalConnections); entrada e saida são os orçamentos de bytes das
	// mensagens esperando o trabalhador e das esperando o cliente, divididos
	// por todas as conexões (flow.go).
	connections atomic.Int32
	inbound     budget
	outbound    budget
	// abertas são as conexões abertas de todas as coleções, guardadas por
	// fluxosMu: é nelas que o orçamento de saída cheio procura a maior fila
	// (reserveOutbound, flow.go).
	streamsMu sync.Mutex
	openConns map[*connection]struct{}
	// procLauncher é o lançador do processo à parte (process_launcher.go).
	procLauncher processLauncher
	// isolamento é o estado da camada do sistema (isolamento*, startup.go):
	// ainda não provada, ativa ou indisponível.
	isolation atomic.Int32
	// exe é a identidade do executável dos trabalhadores quando o supervisor
	// nasceu, conferida antes de cada subida (executable.go).
	exe executable
	// avisouTroca garante um aviso só no log quando o executável muda.
	warnedReplace atomic.Bool
}

// O supervisor implementa mockserver.Executor.
var _ mockserver.Executor = (*Supervisor)(nil)

// colecao é o trabalhador de uma coleção e o que o cerca.
type collection struct {
	id string
	// vez é a ficha de quem conversa com o trabalhador: um pedido por vez,
	// porque o runtime goja é de uma goroutine só.
	turn  chan struct{}
	queue atomic.Int32

	// protegidos por mu (lidos e escritos por quem tem a vez, e pelo Stop,
	// que não espera a vez para matar).
	mu      sync.Mutex
	proc    *process
	hash    string
	stopped bool

	// laco guarda as conexões abertas e os temporizadores da coleção, e leva
	// os eventos deles ao trabalhador (flow.go).
	loop *loop

	// protegidos por Supervisor.mu.
	deaths      []time.Time
	retryAfter  time.Time
	pausedUntil time.Time
	pauseHash   string
	// noTeto: a coleção já teve um trabalhador no ar e ocupa uma vaga do
	// teto até sair (Stop); recusada: passou do teto na subida e saiu da
	// lista — os pedidos que já a tinham na mão recebem o mesmo 503.
	hasSlot, rejected bool
}

// New monta o supervisor. Não sobe trabalhador nenhum: cada um sobe no
// primeiro pedido da sua coleção.
func New(cfg Config) *Supervisor {
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	s := &Supervisor{
		cfg:         cfg,
		backoffs:    backoffs,
		pause:       breakerPause,
		collections: map[string]*collection{},
		aliveProcs:  map[*process]struct{}{},
		ephemerals:  make(chan struct{}, maxEphemeral),
		exe:         identifyExecutable(cfg.Command),
	}
	s.inbound.limit, s.outbound.limit = maxTotalInbound, maxTotalOutbound
	s.procLauncher = processLauncher{s: s}
	return s
}

// Handle roda o manipulador mockID de prog para req no trabalhador da coleção
// (implementa mockserver.Executor). Recarrega quando o programa muda e aguarda
// handles async pendentes fora da vez da coleção.
func (s *Supervisor) Handle(ctx context.Context, prog mockserver.Program, mockID string, req dommock.MockHTTPRequest) mockserver.Result {
	l := i18n.FromContext(ctx)
	if !prog.Trusted {
		// O servidor de mock já recusou; aqui é a segunda trava.
		return mockserver.Result{Error: &dommock.MockCodeError{Kind: dommock.MockErrorUnavailable,
			Message: i18n.T(l, "o código deste mock não roda até você confiar na coleção")}}
	}
	var src *mockserver.Source
	for i := range prog.Sources {
		if prog.Sources[i].MockID == mockID {
			src = &prog.Sources[i]
			break
		}
	}
	if src == nil {
		return mockserver.Result{Error: codeError(&workerError{Kind: errKindNoMock}, l), RetryAfter: time.Second}
	}
	reqText, err := buildRequest(src.Path, req)
	if err != nil {
		return mockserver.Result{Error: codeError(&workerError{Kind: errKindInternal}, l)}
	}
	c, errRes := s.getCollection(ctx, prog.CollectionID, l)
	if errRes != nil {
		return *errRes
	}
	hash := programHash(prog)
	if r := s.isPaused(c, hash, l); r != nil {
		return *r
	}
	if r := c.acquireTurn(ctx, l); r != nil {
		return *r
	}
	// A vez é solta no fim, ou antes de esperar um handle pendente.
	hasTurn := true
	release := func() {
		if hasTurn {
			hasTurn = false
			c.releaseTurn()
		}
	}
	defer release()

	p, r := s.ensureWorker(c, prog, hash, l)
	if r != nil {
		return *r
	}
	con := c.loop.nextConnID()
	resp, err := p.request(parentMessage{T: msgCall, Mock: mockID, Req: reqText, Con: con}, callTimeout+parentGrace)
	if err != nil {
		return mockserver.Result{Error: s.handleDeath(c, p, err, hash, l)}
	}
	if resp.T != msgResponse {
		// Fora do protocolo: só um trabalhador adulterado responde a uma
		// chamada com outra coisa, e ele não fica no ar.
		return mockserver.Result{Error: s.handleDeath(c, p, &errDied{reason: deathCrash}, hash, l)}
	}
	return s.afterCall(ctx, c, p, hash, con, resp, l, release)
}

// afterCall confere a resposta do trabalhador e faz o que ela pede além
// da resposta comum: abre o fluxo (a conexão é registrada antes das ações,
// que podem mandar eventos e armar temporizadores dela) ou espera o handle
// pendente (registrado antes das ações, pelo mesmo motivo; a espera é FORA
// da vez). As ações para as outras conexões da coleção — o broadcast — valem
// em qualquer caso. Quem chama tem a vez; soltar a devolve.
func (s *Supervisor) afterCall(ctx context.Context, c *collection, p *process, hash string, con uint64,
	resp *workerMessage, l i18n.Locale, release func()) mockserver.Result {
	bins, err := c.loop.verify(resp.Acoes)
	if err == nil {
		err = validateShape(resp, con)
	}
	if err != nil {
		s.cfg.Log.Warn("o trabalhador de mock respondeu fora do protocolo", "collection", c.id, "error", err)
		return mockserver.Result{Error: s.handleDeath(c, p, &errDied{reason: deathCrash}, hash, l)}
	}
	if resp.Mais {
		// Handles pendentes se resolveram, ou um onClose ficou para depois:
		// na conversa de um handle nenhuma outra chamada começa (chamar, no
		// trabalhador), e a bomba vai buscá-los assim que esta chamada soltar
		// a vez.
		c.loop.nudge()
	}
	warnDroppedHeaders(s.cfg.Log, resp, "collection", c.id)
	logs := callLogs(resp, l)
	switch {
	case resp.Error == nil && resp.Stream != nil:
		f, reject := c.loop.open(con, resp.Stream, l)
		c.loop.apply(resp.Acoes, bins)
		if f == nil {
			if reject == loopStopped {
				// Stop, Close ou Reconfigure chegou com o pedido em voo.
				return mockserver.Result{RetryAfter: time.Second, Logs: logs,
					Error: &dommock.MockCodeError{Kind: dommock.MockErrorUnavailable, Message: c.loop.stopReason()(l)}}
			}
			msgText := i18n.T(l, "este mock já tem %d conexões abertas", maxConnectionsPerCollection)
			if reject == resquiFull {
				msgText = i18n.T(l, "o Resqui já tem %d conexões de mock abertas", maxTotalConnections)
			}
			return mockserver.Result{RetryAfter: 5 * time.Second, Logs: logs,
				Error: &dommock.MockCodeError{Kind: dommock.MockErrorUnavailable, Message: msgText}}
		}
		return mockserver.Result{Stream: f, Logs: logs}
	case resp.Error == nil && resp.Pendente:
		ch, reject := c.loop.waitSlot(con)
		c.loop.apply(resp.Acoes, bins)
		if reject == loopStopped {
			return mockserver.Result{RetryAfter: time.Second, Logs: logs,
				Error: &dommock.MockCodeError{Kind: dommock.MockErrorUnavailable, Message: c.loop.stopReason()(l)}}
		}
		if reject != opened {
			return mockserver.Result{RetryAfter: time.Second, Logs: logs, Error: &dommock.MockCodeError{Kind: dommock.MockErrorUnavailable,
				Message: i18n.T(l, "o mock já tem %d pedidos esperando um temporizador; tente de novo", maxPending)}}
		}
		release()
		return waitPending(ctx, c, con, ch, logs, l)
	}
	c.loop.apply(resp.Acoes, bins)
	r := callResultToMock(resp, l)
	r.Logs = logs
	return r
}

// warnDroppedHeaders deixa no log o fluxo que abriu sem os headers do
// ctx.sse ou do ctx.websocket: com o que o código mandou na mesma chamada,
// eles não cabiam na linha do trabalhador (responseLine), e a conexão
// abrir sem eles é melhor que o trabalhador sair. Sem o registro, quem
// escreveu o mock não teria por onde saber por que o header não chegou. O
// número vem do trabalhador: é cortado no teto que o prelúdio deixa.
func warnDroppedHeaders(log *slog.Logger, resp *workerMessage, attrs ...any) {
	if resp.SemCabecalhos <= 0 || resp.Stream == nil {
		return
	}
	attrs = append(attrs, "headers", min(resp.SemCabecalhos, maxOutputHeaders))
	log.Warn("o fluxo do mock abriu sem os headers que o código pediu: com as mensagens da mesma chamada, eles não cabiam na resposta do trabalhador", attrs...)
}

// waitPending espera a resposta do handle async con, até
// maxPendingWait ou até o cliente desistir.
func waitPending(ctx context.Context, c *collection, con uint64, ch chan waitEnd, logs []string, l i18n.Locale) mockserver.Result {
	t := time.NewTimer(maxPendingWait)
	defer t.Stop()
	select {
	case end := <-ch:
		if end.reason != nil {
			// A época acabou com o pedido esperando: o código mudou, o
			// trabalhador morreu, o mock foi desligado.
			return mockserver.Result{RetryAfter: time.Second, Logs: logs,
				Error: &dommock.MockCodeError{Kind: dommock.MockErrorUnavailable, Message: end.reason(l)}}
		}
		r := callResultToMock(&workerMessage{T: msgResponse, Res: end.a.Res, Error: end.a.Error}, l)
		r.Logs = logs
		return r
	case <-t.C:
		c.loop.giveUp(con)
		return mockserver.Result{Logs: logs, Error: &dommock.MockCodeError{Kind: dommock.MockErrorTimeout,
			Message: i18n.T(l, "o handle async esperou mais de %d s", int(maxPendingWait/time.Second))}}
	case <-ctx.Done():
		c.loop.giveUp(con)
		return mockserver.Result{Logs: logs, Error: &dommock.MockCodeError{Kind: dommock.MockErrorUnavailable,
			Message: i18n.T(l, "o pedido foi cancelado: o mock foi desligado ou o cliente desistiu")}}
	}
}

// validateShape confere a forma da resposta a um chamar que o prelúdio
// nunca produziria fora dela: um fluxo de tipo desconhecido ou com headers
// demais, ou um handle
// pendente sem nenhum temporizador do próprio pedido (que nunca se
// resolveria, e seguraria uma vaga de espera por 60 s).
func validateShape(resp *workerMessage, con uint64) error {
	if resp.Error != nil {
		return nil
	}
	if resp.Stream != nil {
		if resp.Stream.Kind != mockserver.StreamSSE && resp.Stream.Kind != mockserver.StreamWebSocket {
			return fmt.Errorf("fluxo de tipo desconhecido: %q", truncateUTF8(resp.Stream.Kind, 32)) //i18n:keep vai só para o log
		}
		// O prelúdio recusa mais headers que isso (lerCabecalhos), como na
		// resposta comum; o valor de cada um é conferido ao abrir
		// (sanitizeStreamHeaders).
		if len(resp.Stream.Headers) > maxOutputHeaders {
			return fmt.Errorf("fluxo com %d headers", len(resp.Stream.Headers)) //i18n:keep vai só para o log
		}
		return nil
	}
	if resp.Pendente {
		for _, a := range resp.Acoes {
			if a.A == actionArm && a.Dono == con {
				return nil
			}
		}
		return fmt.Errorf("pendente sem temporizador do pedido %d", con) //i18n:keep vai só para o log
	}
	return nil
}

// callLogs são os logs de uma chamada, conferidos, mais a linha dos
// temporizadores que caíram com a resposta, no idioma do pedido.
func callLogs(resp *workerMessage, l i18n.Locale) []string {
	logs := sanitizeLogs(resp.Logs)
	if resp.Descartados > 0 && len(logs) < maxLogs {
		logs = append(logs, discardedTimersLog(min(resp.Descartados, maxTimers), l))
	}
	return logs
}

// discardedTimersLog é a linha dos logs dos temporizadores que caíram
// porque o handle que os armou já respondeu: nenhum sobrevive à resposta.
func discardedTimersLog(n int, l i18n.Locale) string {
	return i18n.T(l, "%d temporizador(es) descartado(s): o handle já respondeu", n)
}

// callResultToMock passa a resposta do trabalhador para o Result.
func callResultToMock(resp *workerMessage, l i18n.Locale) mockserver.Result {
	logs := sanitizeLogs(resp.Logs)
	if resp.T != msgResponse {
		return mockserver.Result{Error: codeError(&workerError{Kind: errKindInternal}, l), Logs: logs}
	}
	if resp.Error != nil {
		return mockserver.Result{Error: codeError(resp.Error, l), Logs: logs}
	}
	if resp.Res == nil {
		return mockserver.Result{Error: codeError(&workerError{Kind: errKindResponse}, l), Logs: logs}
	}
	out, reason := validateResponse(resp.Res, l)
	if reason != "" {
		return mockserver.Result{Error: &dommock.MockCodeError{Kind: dommock.MockErrorInvalidResponse, Message: reason}, Logs: logs}
	}
	return mockserver.Result{Response: out, Logs: logs}
}

// getCollection devolve o trabalhador (talvez ainda não subido) da coleção,
// criando o lugar dele se houver vaga.
//
// Um pedido de contexto já cancelado é recusado, e a conferência é feita sob
// s.mu, a mesma trava do Stop. O servidor de mock cancela o contexto de base
// dos pedidos ANTES de chamar Stop ao desligar o mock ou apagar a coleção:
// assim, o pedido que estava em voo e chega aqui depois do Stop não recria a
// coleção com um trabalhador que ninguém mais encerraria. O que chegou antes
// do Stop encontra a coleção marcada como parada (garantir).
func (s *Supervisor) getCollection(ctx context.Context, id string, l i18n.Locale) (*collection, *mockserver.Result) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, &mockserver.Result{Error: &dommock.MockCodeError{Kind: dommock.MockErrorUnavailable,
			Message: i18n.T(l, "o Resqui está encerrando")}}
	}
	if ctx.Err() != nil {
		return nil, &mockserver.Result{Error: &dommock.MockCodeError{Kind: dommock.MockErrorUnavailable,
			Message: i18n.T(l, "o pedido foi cancelado: o mock foi desligado ou o cliente desistiu")}}
	}
	if c := s.collections[id]; c != nil {
		return c, nil
	}
	if cap := maxWorkers; len(s.collections) >= cap {
		return nil, overWorkerLimit(cap, l)
	}
	c := &collection{id: id, turn: make(chan struct{}, 1)}
	c.loop = newLoop(s, c)
	c.turn <- struct{}{}
	s.collections[id] = c
	return c, nil
}

// acimaDoTeto é a resposta à coleção que não cabe no teto de trabalhadores.
func overWorkerLimit(cap int, l i18n.Locale) *mockserver.Result {
	return &mockserver.Result{RetryAfter: 30 * time.Second, Error: &dommock.MockCodeError{Kind: dommock.MockErrorUnavailable,
		Message: i18n.T(l, "já há %d coleções com mock com código no ar; desligue o mock de outra para ligar este", cap)}}
}

// reserveWorkerSlot confere e reserva vaga em maxWorkers depois da subida,
// removendo a coleção excedente em caso de corrida.
func (s *Supervisor) reserveWorkerSlot(c *collection, l i18n.Locale) *mockserver.Result {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c.hasSlot {
		return nil
	}
	cap := maxWorkers
	if !c.rejected {
		n := 0
		for _, other := range s.collections {
			if other != c && other.hasSlot {
				n++
			}
		}
		if n < cap {
			c.hasSlot = true
			return nil
		}
		c.rejected = true
		if s.collections[c.id] == c {
			delete(s.collections, c.id)
		}
	}
	return overWorkerLimit(cap, l)
}

// rejectedByLimit é o 503 de quem pegou a coleção antes de ela ser recusada
// pelo teto (reserveWorkerSlot): não sobe outro trabalhador só para recusá-lo.
func (s *Supervisor) rejectedByLimit(c *collection, l i18n.Locale) *mockserver.Result {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !c.rejected {
		return nil
	}
	return overWorkerLimit(maxWorkers, l)
}

// pausada diz se o disjuntor da coleção está aberto. O código mudar fecha o
// disjuntor: a pausa é para o código que morreu, não para o novo.
func (s *Supervisor) isPaused(c *collection, hash string, l i18n.Locale) *mockserver.Result {
	s.mu.Lock()
	defer s.mu.Unlock()
	remaining := time.Until(c.pausedUntil)
	if remaining <= 0 {
		return nil
	}
	if hash != c.pauseHash {
		c.pausedUntil, c.deaths, c.retryAfter = time.Time{}, nil, time.Time{}
		return nil
	}
	return &mockserver.Result{RetryAfter: remaining, Error: &dommock.MockCodeError{Kind: dommock.MockErrorUnavailable,
		Message: i18n.T(l, "o mock foi reiniciado %d vezes no último minuto e está pausado por %d s", deathsToPause, int(s.pause/time.Second))}}
}

// acquireTurn espera a vez de conversar com o trabalhador, até queueWait,
// com no máximo maxQueued esperando.
func (c *collection) acquireTurn(ctx context.Context, l i18n.Locale) *mockserver.Result {
	busy := &mockserver.Result{RetryAfter: time.Second, Error: &dommock.MockCodeError{Kind: dommock.MockErrorUnavailable,
		Message: i18n.T(l, "o mock está ocupado; tente de novo")}}
	if c.queue.Add(1) > maxQueued {
		c.queue.Add(-1)
		return busy
	}
	defer c.queue.Add(-1)
	t := time.NewTimer(queueWait)
	defer t.Stop()
	select {
	case <-c.turn:
		return nil
	case <-t.C:
		return busy
	case <-ctx.Done():
		return busy
	}
}

func (c *collection) releaseTurn() { c.turn <- struct{}{} }

// garantir devolve o trabalhador da coleção no ar e com o programa prog
// carregado: sobe um se não houver (respeitando o recuo), e recarrega se o
// programa mudou. Quem chama tem a vez.
func (s *Supervisor) ensureWorker(c *collection, prog mockserver.Program, hash string, l i18n.Locale) (*process, *mockserver.Result) {
	c.mu.Lock()
	p, loaded, stopped := c.proc, c.hash, c.stopped
	c.mu.Unlock()
	if stopped {
		return nil, &mockserver.Result{Error: deathError(deathCrash, l), RetryAfter: time.Second}
	}
	if p != nil && !p.alive() {
		// Morreu entre dois pedidos (um kill de fora, por exemplo).
		s.handleDeath(c, p, p.death(), hash, l)
		p = nil
	}
	if p == nil {
		s.mu.Lock()
		remaining := time.Until(c.retryAfter)
		s.mu.Unlock()
		if remaining > 0 {
			return nil, &mockserver.Result{RetryAfter: remaining, Error: &dommock.MockCodeError{Kind: dommock.MockErrorUnavailable,
				Message: i18n.T(l, "o mock está reiniciando; tente de novo")}}
		}
		if r := s.rejectedByLimit(c, l); r != nil {
			return nil, r
		}
		fresh, err := s.spawn()
		if err != nil {
			s.recordDeath(c, hash)
			return nil, &mockserver.Result{RetryAfter: 5 * time.Second, Error: &dommock.MockCodeError{Kind: dommock.MockErrorUnavailable,
				Message: i18n.T(l, "o executor de mocks não pôde ser iniciado: %s; reinicie o Resqui", i18n.Localize(err, l))}}
		}
		if r := s.reserveWorkerSlot(c, l); r != nil {
			s.shutdown(fresh)
			return nil, r
		}
		c.mu.Lock()
		if c.stopped {
			c.mu.Unlock()
			s.shutdown(fresh)
			return nil, &mockserver.Result{Error: deathError(deathCrash, l), RetryAfter: time.Second}
		}
		c.proc, c.hash = fresh, ""
		c.mu.Unlock()
		go s.watchExit(c, fresh)
		p, loaded = fresh, ""
		s.cfg.Log.Debug("trabalhador de mock no ar", "collection", c.id, "pid", p.pid(), "seatbelt", p.sandbox)
	}
	if loaded != hash {
		if r := s.loadProgram(c, p, prog, hash, l); r != nil {
			return nil, r
		}
	}
	return p, nil
}

// carregar manda o programa ao trabalhador; o estado volta ao inicial. A
// carga cria um runtime novo, e as closures dos fluxos abertos somem com o
// velho: as conexões fecham antes (1012, "o código do mock mudou"), e o
// EventSource reconecta sozinho no código novo.
func (s *Supervisor) loadProgram(c *collection, p *process, prog mockserver.Program, hash string, l i18n.Locale) *mockserver.Result {
	c.loop.reset(1012, reasonChanged)
	sources := make([]programSource, 0, len(prog.Sources))
	for _, f := range prog.Sources {
		sources = append(sources, programSource{ID: f.MockID, Code: f.Code})
	}
	resp, err := p.request(parentMessage{T: msgLoad, Sources: sources, Estado: prog.Seed}, loadTimeout+parentGrace)
	if err != nil {
		return &mockserver.Result{Error: s.handleDeath(c, p, err, hash, l)}
	}
	if resp.T != msgLoaded {
		return &mockserver.Result{Error: s.handleDeath(c, p, &errDied{reason: deathCrash}, hash, l)}
	}
	c.mu.Lock()
	if c.proc == p {
		c.hash = hash
	}
	c.mu.Unlock()
	return nil
}

// watchExit detecta saídas não solicitadas do trabalhador fora de um pedido,
// fechando conexões SSE/WebSocket imediatamente com 1011. Pega a vez para
// evitar tratar a mesma morte duas vezes.
func (s *Supervisor) watchExit(c *collection, p *process) {
	select {
	case <-p.done:
	case <-c.loop.stop:
		return
	}
	select {
	case <-c.turn:
	case <-c.loop.stop:
		return
	}
	defer c.releaseTurn()
	c.mu.Lock()
	cur, hash := c.proc == p, c.hash
	c.mu.Unlock()
	if cur {
		s.handleDeath(c, p, p.death(), hash, i18n.PtBR)
	}
}

// morreu registra a morte do trabalhador de uma coleção e devolve o erro de
// quem estava no meio do pedido.
func (s *Supervisor) handleDeath(c *collection, p *process, err error, hash string, l i18n.Locale) *dommock.MockCodeError {
	reason := deathCrash
	var m *errDied
	if errors.As(err, &m) {
		reason = m.reason
	}
	// As closures dos fluxos morrem com o trabalhador: as conexões fecham
	// com 1011, e os pedidos pendentes recebem o erro.
	c.loop.reset(1011, reasonStopped(reason))
	s.shutdown(p)
	c.mu.Lock()
	if c.proc == p {
		c.proc, c.hash = nil, ""
	}
	stopped := c.stopped
	c.mu.Unlock()
	if !stopped {
		n := s.recordDeath(c, hash)
		s.cfg.Log.Warn("o trabalhador de mock saiu", "collection", c.id, "reason", reason, "pid", p.pid(), "crashes", n)
		s.cfg.Log.Debug("saída de erro do trabalhador de mock", "collection", c.id, "stderr", p.stderr.String())
	}
	return deathError(reason, l)
}

// recordDeath conta a morte na janela, marca o recuo da próxima subida e
// abre o disjuntor quando elas passam do limite — para o programa hash, que
// é o que o código mudar libera. Devolve quantas mortes há na janela.
func (s *Supervisor) recordDeath(c *collection, hash string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	recent := c.deaths[:0]
	for _, t := range c.deaths {
		if now.Sub(t) < deathWindow {
			recent = append(recent, t)
		}
	}
	c.deaths = append(recent, now)
	n := len(c.deaths)
	c.retryAfter = now.Add(s.backoffs[min(n-1, len(s.backoffs)-1)])
	if n >= deathsToPause {
		c.pauseHash = hash
		c.pausedUntil = now.Add(s.pause)
		s.cfg.Log.Warn("mock com código pausado: o trabalhador morreu vezes demais", "collection", c.id, "pause", s.pause)
	}
	return n
}

// guardar põe o processo na lista dos vivos, ou o encerra se o supervisor
// fechou no meio da subida.
func (s *Supervisor) trackProcess(p *process) (*process, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		go p.shutdown()
		return nil, i18n.New("o Resqui está encerrando")
	}
	s.aliveProcs[p] = struct{}{}
	return p, nil
}

// encerrar mata o processo e o tira da lista dos vivos.
func (s *Supervisor) shutdown(p *process) {
	p.shutdown()
	s.mu.Lock()
	delete(s.aliveProcs, p)
	s.mu.Unlock()
}

// Stop encerra o trabalhador da coleção e fecha conexões com 1001
// (implementa mockserver.Executor). Não espera a vez.
func (s *Supervisor) Stop(collectionID string) {
	s.stopCollection(collectionID, 1001, reasonDisabled)
}

// parar é o Stop com o código e o motivo do fechamento das conexões: o
// mesmo fim para o desligar, o Close e o Reconfigure, cada um com o seu.
func (s *Supervisor) stopCollection(collectionID string, code int, reason closeReason) {
	s.mu.Lock()
	c := s.collections[collectionID]
	delete(s.collections, collectionID)
	s.mu.Unlock()
	if c == nil {
		return
	}
	c.mu.Lock()
	p := c.proc
	c.proc, c.hash, c.stopped = nil, "", true
	c.mu.Unlock()
	// As conexões primeiro: o fim delas vai para a fila de saída antes de o
	// trabalhador sair, e o cliente recebe o código certo, e não o 1011 da
	// morte.
	c.loop.shutdown(code, reason)
	if p != nil {
		s.shutdown(p)
		s.cfg.Log.Debug("trabalhador de mock encerrado", "collection", collectionID, "pid", p.pid())
	}
}

// Close encerra todos os trabalhadores, das coleções e avulsos. Chamado na
// saída do Resqui; depois dele, todo pedido recebe "indisponível".
func (s *Supervisor) Close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	// 1001: o Resqui está saindo (RFC 6455, "going away").
	s.stopAll(1001, textShutDown)
}

// stopAll encerra os trabalhadores de todas as coleções e os avulsos,
// sem marcar o supervisor como fechado: é o Close e o Reconfigure. codigo e
// motivo são os do fechamento das conexões abertas (o código do WebSocket e
// o motivo em pt-BR, a chave do catálogo, traduzido por quem escreve o
// quadro); os pedidos em voo recebem o erro de um trabalhador que morreu.
func (s *Supervisor) stopAll(code int, reason string) {
	end := reasonFromText(reason)
	s.mu.Lock()
	ids := make([]string, 0, len(s.collections))
	for id := range s.collections {
		ids = append(ids, id)
	}
	aliveList := make([]*process, 0, len(s.aliveProcs))
	for p := range s.aliveProcs {
		aliveList = append(aliveList, p)
	}
	s.mu.Unlock()
	// Em paralelo para não somar o tempo de saída de vários trabalhadores.
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Go(func() { s.stopCollection(id, code, end) })
	}
	for _, p := range aliveList {
		wg.Go(func() { s.shutdown(p) })
	}
	wg.Wait()
}

// State devolve o estado atual (texto JSON) do trabalhador da coleção. live
// é falso quando não há trabalhador no ar: quem chama mostra o estado
// inicial.
func (s *Supervisor) State(ctx context.Context, collectionID string) (state string, live bool, err error) {
	l := i18n.FromContext(ctx)
	s.mu.Lock()
	c := s.collections[collectionID]
	s.mu.Unlock()
	if c == nil {
		return "", false, nil
	}
	if r := c.acquireTurn(ctx, l); r != nil {
		return "", false, i18n.New("o mock está ocupado; tente de novo")
	}
	defer c.releaseTurn()
	c.mu.Lock()
	p, loaded := c.proc, c.hash
	c.mu.Unlock()
	if p == nil || !p.alive() || loaded == "" {
		return "", false, nil
	}
	resp, err := p.request(parentMessage{T: msgState}, callTimeout+parentGrace)
	if err != nil {
		s.handleDeath(c, p, err, loaded, l)
		return "", false, nil
	}
	if resp.Error != nil {
		return "", true, i18n.Errorf("ler o estado do mock: %s", codeError(resp.Error, l).Message)
	}
	if len(resp.JSON) > maxStateBytes || !json.Valid([]byte(resp.JSON)) {
		return "", true, i18n.Errorf("ler o estado do mock: %s", codeError(&workerError{Kind: errKindState, Code: stateCodeTooLarge}, l).Message)
	}
	return resp.JSON, true, nil
}

// Reset volta o estado da coleção ao inicial de prog, recarregando o código
// de prog no trabalhador, se houver um no ar. Fecha também o disjuntor: é o
// "Reiniciar" da pessoa. Numa coleção não confiável, ou sem mock com código
// ligado, encerra o trabalhador.
func (s *Supervisor) Reset(ctx context.Context, prog mockserver.Program) error {
	l := i18n.FromContext(ctx)
	if !prog.Trusted || len(prog.Sources) == 0 {
		// Sem código que possa rodar, o trabalhador não tem o que fazer:
		// sai do ar e libera a vaga de maxWorkers — senão uma coleção
		// cujos mocks com código foram apagados ou desligados a seguraria
		// enquanto o servidor de mock dela estivesse ligado.
		s.Stop(prog.CollectionID)
		return nil
	}
	s.mu.Lock()
	c := s.collections[prog.CollectionID]
	if c != nil {
		c.pausedUntil, c.deaths, c.retryAfter = time.Time{}, nil, time.Time{}
	}
	s.mu.Unlock()
	if c == nil {
		return nil
	}
	if r := c.acquireTurn(ctx, l); r != nil {
		return i18n.New("o mock está ocupado; tente de novo")
	}
	defer c.releaseTurn()
	c.mu.Lock()
	p := c.proc
	c.mu.Unlock()
	if p == nil || !p.alive() {
		// Sem trabalhador, o estado já é o inicial: o próximo pedido sobe um
		// com ele.
		return nil
	}
	// A falha da carga já foi registrada como morte; o estado voltou ao
	// inicial do mesmo jeito.
	_ = s.loadProgram(c, p, prog, programHash(prog), l)
	return nil
}

// Try roda um manipulador em um trabalhador avulso sem afetar o mock no ar.
// Para SSE/WebSocket ou handle async com temporizador, executa em relógio
// simulado (tryStream). Sandbox informa o isolamento usado.
func (s *Supervisor) Try(ctx context.Context, req dommock.MockTryRequest) dommock.MockTryResult {
	l := i18n.FromContext(ctx)
	res := dommock.MockTryResult{Logs: []string{}, State: req.Seed, Type: dommock.MockTryTypeHTTP}
	if res.State == "" {
		res.State = "{}"
	}
	if err := req.Validate(); err != nil {
		res.Error = &dommock.MockCodeError{Kind: dommock.MockErrorInvalidResponse, Message: i18n.Localize(err, l)}
		return res
	}
	reqText, err := buildRequest(req.Path, req.Request)
	if err != nil {
		res.Error = codeError(&workerError{Kind: errKindInternal}, l)
		return res
	}
	p, e := s.acquireEphemeral(ctx, l)
	if e != nil {
		res.Error = e
		return res
	}
	defer s.releaseEphemeral(p)
	res.Sandbox = s.workerSandbox(p)

	loadResp, err := p.request(parentMessage{T: msgLoad, Sources: []programSource{{ID: "try", Code: req.Code}},
		Estado: req.Seed}, loadTimeout+parentGrace)
	if err != nil {
		res.Error = ephemeralError(err, l)
		return res
	}
	if len(loadResp.Erros) > 0 {
		e := loadResp.Erros[0]
		res.Error = codeError(&e, l)
		return res
	}
	startTime := time.Now()
	resp, err := p.request(parentMessage{T: msgCall, Mock: "try", Req: reqText, Con: tryConnID}, callTimeout+parentGrace)
	res.DurationMS = time.Since(startTime).Milliseconds()
	if err != nil {
		res.Error = ephemeralError(err, l)
		return res
	}
	bins, err := validateActions(resp.Acoes, allocatedInTry)
	if err == nil {
		err = validateShape(resp, tryConnID)
	}
	if err != nil {
		// O trabalhador adulterado não continua: o estado também não vale.
		s.cfg.Log.Warn("o trabalhador de mock do teste respondeu fora do protocolo", "error", err)
		p.kill()
		res.Error, res.State = deathError(deathCrash, l), ""
		return res
	}
	warnDroppedHeaders(s.cfg.Log, resp, "test", true)
	switch {
	case resp.T == msgResponse && resp.Error == nil && resp.Stream != nil && resp.Stream.Kind == mockserver.StreamWebSocket &&
		!isWSHandshake(req.Request):
		// O servidor responderia 426 sem rodar o fn: o Testar mostra o mesmo.
		res.Response = noHandshakeResponse(l)
		res.Logs = callLogs(resp, l)
	case resp.T == msgResponse && resp.Error == nil && (resp.Stream != nil || resp.Pendente):
		if !s.tryStream(p, req, resp, bins, &res, l) {
			res.State = ""
			return res
		}
	default:
		r := callResultToMock(resp, l)
		res.Response, res.Error, res.Logs = r.Response, r.Error, callLogs(resp, l)
	}
	if res.Response != nil {
		truncateDisplayBody(res.Response)
	}
	// Erros ao ler o estado final vão em StateError para não mascarar uma
	// resposta válida do manipulador.
	state, err := p.request(parentMessage{T: msgState}, callTimeout+parentGrace)
	switch {
	case err != nil:
		res.State, res.StateError = "", ephemeralError(err, l)
	case state.Error != nil:
		res.State, res.StateError = "", codeError(state.Error, l)
	case state.T != msgState || len(state.JSON) > maxStateBytes || !json.Valid([]byte(state.JSON)):
		res.State, res.StateError = "", codeError(&workerError{Kind: errKindState, Code: stateCodeTooLarge}, l)
	default:
		res.State = state.JSON
	}
	return res
}

// workerSandbox diz o isolamento de um trabalhador (domain/mock.MockSandbox*).
func (s *Supervisor) workerSandbox(p *process) string {
	if p.sandbox {
		return dommock.MockSandboxSeatbelt
	}
	if sb := s.procLauncher.sandbox(); sb == dommock.MockSandboxProcess {
		return sb
	}
	// Uma plataforma com a camada do sistema, e este subiu sem ela.
	return dommock.MockSandboxUnavailable
}

// ephemeralError é o erro de um trabalhador avulso que morreu no meio.
func ephemeralError(err error, l i18n.Locale) *dommock.MockCodeError {
	var m *errDied
	if errors.As(err, &m) {
		e := deathError(m.reason, l)
		if m.reason == deathMemory {
			e.Message = i18n.T(l, "o código passou do limite de memória de %d MiB", maxMemory>>20)
		}
		if m.reason == deathTimeout {
			e.Message = i18n.T(l, "o código do mock passou de 1 s e foi interrompido")
		}
		return e
	}
	return deathError(deathCrash, l)
}

// avulso sobe um trabalhador de um pedido só, esperando a vaga até
// queueWait.
func (s *Supervisor) acquireEphemeral(ctx context.Context, l i18n.Locale) (*process, *dommock.MockCodeError) {
	t := time.NewTimer(queueWait)
	defer t.Stop()
	select {
	case s.ephemerals <- struct{}{}:
	case <-t.C:
		return nil, &dommock.MockCodeError{Kind: dommock.MockErrorUnavailable, Message: i18n.T(l, "o mock está ocupado; tente de novo")}
	case <-ctx.Done():
		return nil, &dommock.MockCodeError{Kind: dommock.MockErrorUnavailable, Message: i18n.T(l, "o mock está ocupado; tente de novo")}
	}
	s.mu.Lock()
	isClosed := s.closed
	s.mu.Unlock()
	if isClosed {
		<-s.ephemerals
		return nil, &dommock.MockCodeError{Kind: dommock.MockErrorUnavailable, Message: i18n.T(l, "o Resqui está encerrando")}
	}
	p, err := s.spawn()
	if err != nil {
		<-s.ephemerals
		return nil, &dommock.MockCodeError{Kind: dommock.MockErrorUnavailable,
			Message: i18n.T(l, "o executor de mocks não pôde ser iniciado: %s; reinicie o Resqui", i18n.Localize(err, l))}
	}
	return p, nil
}

func (s *Supervisor) releaseEphemeral(p *process) {
	s.shutdown(p)
	<-s.ephemerals
}

// CheckSyntax confere a sintaxe de cada código sem rodá-lo, num trabalhador
// avulso — o parser também é código nativo sobre entrada hostil, e não roda
// no processo principal. O resultado vem na ordem de codes, nil onde não há
// erro; o erro da função é o trabalhador não ter subido.
func (s *Supervisor) CheckSyntax(ctx context.Context, codes []string) ([]*ai.MockSyntaxError, error) {
	l := i18n.FromContext(ctx)
	out := make([]*ai.MockSyntaxError, len(codes))
	if len(codes) == 0 {
		return out, nil
	}
	if len(codes) > ai.MaxMockGenerationTargets*4 {
		return nil, i18n.Errorf("códigos demais para conferir de uma vez: %d", len(codes))
	}
	isSend := make([]string, len(codes))
	for i, c := range codes {
		if len(c) > dommock.MaxMockCodeBytes {
			out[i] = &ai.MockSyntaxError{Message: i18n.T(l, "o código do mock passa do limite de %d KiB", dommock.MaxMockCodeBytes>>10)}
			continue
		}
		isSend[i] = c
	}
	p, e := s.acquireEphemeral(ctx, l)
	if e != nil {
		return nil, errors.New(e.Message) //i18n:keep já vem traduzida para o idioma do pedido
	}
	defer s.releaseEphemeral(p)
	resp, err := p.request(parentMessage{T: msgCheck, Codigos: isSend}, loadTimeout+parentGrace)
	if err != nil || resp.T != msgChecked {
		return nil, i18n.New("o trabalhador do mock parou ao conferir a sintaxe")
	}
	for _, e := range resp.Erros {
		if e.Indice < 0 || e.Indice >= len(out) || out[e.Indice] != nil {
			continue
		}
		ce := codeError(&e, l)
		out[e.Indice] = &ai.MockSyntaxError{Message: ce.Message, Line: ce.Line, Column: ce.Column}
	}
	return out, nil
}

// programHash resume o que, mudando, recarrega o trabalhador: o código de
// cada mock, na ordem, e o estado inicial.
func programHash(prog mockserver.Program) string {
	h := sha256.New()
	write := func(s string) {
		var n [8]byte
		for i := range 8 {
			n[i] = byte(len(s) >> (8 * i))
		}
		h.Write(n[:])
		h.Write([]byte(s))
	}
	write(prog.Seed)
	for _, f := range prog.Sources {
		write(f.MockID)
		write(f.Code)
	}
	return hex.EncodeToString(h.Sum(nil))
}
