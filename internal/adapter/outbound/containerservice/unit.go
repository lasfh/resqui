package containerservice

import (
	"context"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/oci"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/service"
)

// unit é um serviço nesta sessão: o estado, o console e o contêiner no ar.
// As ações (subir, salvar, parar) passam por um laço: uma por vez (turn), e a
// mais nova cancela a que está em curso — salvar de novo no meio de uma
// construção mata o CLI dela. Os eventos de fora (o servidor saiu) entram no
// mesmo laço, sem cancelar ninguém, e conferem que ainda falam do contêiner
// de agora: um evento de uma subida anterior é descartado.
type unit struct {
	m       *Manager
	id      string
	console *console
	// slots limita conexões encaminhadas simultâneas (acima do teto responde 503 na hora).
	slots chan struct{}
	// turn serializa as ações.
	turn sync.Mutex

	mu         sync.Mutex
	collection string
	st         service.ServiceStatus
	info       messageInfo
	// notify fecha a cada mudança de estado (e é trocado): é o que o
	// Connect espera.
	notify chan struct{}
	// epoch é o contexto das ações agendadas desde a última que cancela as
	// anteriores; cancelEpoch o cancela.
	epoch       context.Context
	cancelEpoch context.CancelFunc
	exec        *runningService
	// fingerprint é a da especificação no ar (runtimeFingerprint): salvar sem
	// mudá-la não reinicia.
	fingerprint string
	// builtTag é a etiqueta da última imagem construída nesta sessão; a
	// limpeza depois de uma construção nova a mantém, como a anterior.
	builtTag string
	// download cancela o download em curso deste serviço.
	download context.CancelFunc
	removed  bool
	// pendingLine diz que o estado de agora foi marcado sem a frase no console
	// (markStarting): ela vai quando o mesmo estado for confirmado.
	pendingLine bool
	// stopping diz que o OnPortStopped agendou a parada e ela ainda não
	// rodou: o estado já é o da porta desligada (stopped, port-off no
	// ligado), mas o contêiner ainda pode estar saindo, e quem liga de novo
	// nesse meio-tempo não pode tomá-lo por "já no ar".
	stopping bool

	// reservedMiB são os MiB deste serviço no orçamento (guardada sob Manager.mu).
	reservedMiB int
}

// runningService é o contêiner do serviço e o `start -a` dele.
type runningService struct {
	name      string
	port      int
	hostPort  int
	eng       engine
	exec      execution
	transport *serviceTransport
	// exited fecha quando o servidor sai; exitCode é o de saída (válido depois).
	exited   chan struct{}
	exitCode int
	// stopped diz que quem o tirou foi o Resqui; ready, que a subida o viu
	// pronto (sob unit.mu).
	stopped, ready bool
	// startedAt é o da subida que o criou (o ReadyMs conta dele); deadline, até
	// quando ele pode demorar a abrir a porta; emulated, se a imagem é de
	// outra arquitetura. Ficam com ele para a espera poder ser retomada
	// sobre o mesmo contêiner sem ganhar prazo novo.
	startedAt, deadline time.Time
	emulated            bool
}

// Limites do orçamento e de conexões por serviço.
const (
	maxRunningServices  = 8
	memoryFraction      = 0.4
	maxInFlightRequests = 256
	maxIdlePerService   = 16
)

func newUnit(m *Manager, id, collectionID string) *unit {
	return &unit{m: m, id: id, collection: collectionID, console: newConsole(), slots: make(chan struct{}, maxInFlightRequests),
		notify: make(chan struct{})}
}

// schedule põe f no laço da unidade. Com cancel, cancela antes a ação em
// curso e as que esperam a vez; sem ele (os eventos), f corre na época de
// agora e é cancelada pela próxima ação que cancela. Devolve um canal que
// fecha quando f termina (ou foi descartada).
func (u *unit) schedule(cancel bool, f func(ctx context.Context)) <-chan struct{} {
	done := make(chan struct{})
	m := u.m
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		close(done)
		return done
	}
	m.bg.Add(1)
	m.mu.Unlock()

	u.mu.Lock()
	if u.removed {
		u.mu.Unlock()
		m.bg.Done()
		close(done)
		return done
	}
	if cancel || u.epoch == nil {
		if u.cancelEpoch != nil {
			u.cancelEpoch()
		}
		u.epoch, u.cancelEpoch = context.WithCancel(m.ctx)
	}
	ctx := u.epoch
	u.mu.Unlock()

	go func() {
		defer m.bg.Done()
		defer close(done)
		u.turn.Lock()
		defer u.turn.Unlock()
		if ctx.Err() != nil {
			return
		}
		f(ctx)
	}()
	return done
}

// status é o estado agora.
func (u *unit) status() service.ServiceStatus {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.st
}

// snapshot é o estado, os dados das frases, o aviso da próxima mudança e o
// contêiner do serviço no ar, juntos.
func (u *unit) snapshot() (service.ServiceStatus, messageInfo, <-chan struct{}, *runningService) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.st, u.info, u.notify, u.exec
}

// setInfo guarda a coleção e os dados das frases do serviço lido.
func (u *unit) setInfo(collectionID string, i messageInfo) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if collectionID != "" {
		u.collection = collectionID
	}
	u.info = i
}

// setStatus troca o estado, avisa quem espera, publica para os assinantes e
// escreve a frase no console. O mesmo estado de novo não é mudança.
func (u *unit) setStatus(st service.ServiceStatus) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.setStatusLocked(st)
}

func (u *unit) setStatusLocked(st service.ServiceStatus) { u.transition(st, true) }

// markStarting põe starting na hora em que a pessoa age (ligar, reiniciar,
// salvar, o primeiro pedido): a resposta da API e os pedidos que chegam já
// veem o serviço a caminho. A linha "Iniciando…" do console fica para
// quando o contêiner for de fato iniciado — antes, a subida pode ainda
// construir a imagem, e o console diria "Iniciando…" antes de
// "Construindo…". Chamado com u.mu na mão.
func (u *unit) markStarting() {
	// Subir de novo é a ação mais nova: a parada pendente (OnPortStopped),
	// se havia, foi cancelada por ela.
	u.stopping = false
	u.transition(service.ServiceStatus{State: service.ServiceStateStarting}, false)
}

// transition é a mudança de estado; withLine diz se a frase vai ao console agora
// ou fica pendente até o mesmo estado ser confirmado (markStarting).
func (u *unit) transition(st service.ServiceStatus, withLine bool) {
	st.ServiceID = u.id
	st.Detail = mock.MockIsolationDetail(st.Detail)
	// O motor só diz algo nos estados em que ele trabalhou. Nos calculados
	// do banco e da porta, achar o motor no meio (a tela listando as imagens
	// locais) mudaria o estado sem mudar nada, e o console repetiria "Pronto
	// para subir no primeiro pedido.".
	if st.Engine == "" && !isIdle(st.State) {
		st.Engine = u.m.engineKind()
	}
	if sameStatus(u.st, st) {
		if withLine && u.pendingLine {
			u.pendingLine = false
			u.writeMessage(u.st)
		}
		return
	}
	st.Since = u.m.now()
	u.st = st
	close(u.notify)
	u.notify = make(chan struct{})
	u.console.publishStatus(st)
	u.pendingLine = !withLine
	if withLine {
		u.writeMessage(st)
	}
}

// writeMessage põe no console a frase do estado, guardada com os dados que
// ela cita: cada assinante a lê no idioma dele.
func (u *unit) writeMessage(st service.ServiceStatus) {
	info := u.info
	u.console.writeLocal(service.ServiceLogResqui, func(l i18n.Locale) string { return statusMessage(st, info, l) })
}

// setStatusIfIdle troca o estado só se o de agora é um dos calculados
// (isIdle): um estado que a subida deixou (saiu, falhou, precisa de
// imagem) fica até alguém agir.
func (u *unit) setStatusIfIdle(st service.ServiceStatus) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if isIdle(u.st.State) {
		u.setStatusLocked(st)
	}
}

// isIdle diz se o estado é dos que se calculam do banco e da porta, sem
// nada no ar: desligado, dormindo, sem aprovação e coleção de agente.
func isIdle(state string) bool {
	switch state {
	case "", service.ServiceStateStopped, service.ServiceStateSleeping, service.ServiceStateNeedsApproval, service.ServiceStateUntrusted:
		return true
	}
	return false
}

// isStartingOrUp diz se o serviço está no ar ou a caminho dele.
func isStartingOrUp(state string) bool {
	switch state {
	case service.ServiceStateReady, service.ServiceStateStarting, service.ServiceStateBuilding, service.ServiceStatePulling:
		return true
	}
	return false
}

func sameStatus(a, b service.ServiceStatus) bool {
	code := func(p *int) int {
		if p == nil {
			return -1 << 31
		}
		return *p
	}
	return a.State == b.State && a.Reason == b.Reason && a.Detail == b.Detail && a.Image == b.Image &&
		a.Emulated == b.Emulated && a.ReadyMs == b.ReadyMs && code(a.ExitCode) == code(b.ExitCode) && a.Engine == b.Engine
}

// refreshIdle recalcula, do banco e da porta, o estado de quem está em
// repouso; os outros ficam.
func (u *unit) refreshIdle(ctx context.Context) {
	if !isIdle(u.status().State) {
		return
	}
	svc, col, err := u.m.loadService(ctx, u.id)
	if err != nil {
		return
	}
	idle, info, _ := u.m.idleStatus(svc, col)
	u.setInfo(svc.CollectionID, info)
	u.setStatusIfIdle(idle)
}

// wake sobe o serviço dormindo ao receber o primeiro pedido, marcando
// starting na hora para que requisições simultâneas aguardem a mesma subida.
func (u *unit) wake() {
	u.mu.Lock()
	switch u.st.State {
	case service.ServiceStateSleeping, service.ServiceStateNoEngine, service.ServiceStateLimit:
		u.markStarting()
	default:
		u.mu.Unlock()
		return
	}
	u.mu.Unlock()
	u.schedule(true, u.startUp)
}

// labels são os rótulos dos contêineres e das imagens deste serviço.
func (u *unit) labels() oci.Labels {
	se := u.m.session
	return oci.Labels{Instance: se.instance, Host: se.host, PID: os.Getpid(), ServiceID: u.id, Extra: u.m.c.ExtraLabels}
}

// imageLabels inclui oci.LabelDatabase para que a limpeza de imagens sem
// serviço só remova as pertencentes a este banco.
func (u *unit) imageLabels() oci.Labels {
	lb := u.labels()
	if u.m.c.DatabaseID != "" {
		lb.Extra = append(slices.Clone(lb.Extra), [2]string{oci.LabelDatabase, u.m.c.DatabaseID})
	}
	return lb
}

// removeContainer tira o contêiner do serviço (salvar, reiniciar), e diz se
// havia um.
func (u *unit) removeContainer() bool {
	u.mu.Lock()
	rs := u.exec
	u.exec = nil
	if rs != nil {
		rs.stopped = true
	}
	u.fingerprint = ""
	u.mu.Unlock()
	if rs == nil {
		return false
	}
	if rs.transport != nil {
		rs.transport.CloseIdleConnections()
	}
	_ = rs.eng.remove(rs.name)
	return true
}

// teardown tira o contêiner do serviço do ar e remove com -v.
func (u *unit) teardown() {
	u.mu.Lock()
	rs := u.exec
	u.exec, u.fingerprint = nil, ""
	if rs != nil {
		rs.stopped = true
	}
	u.mu.Unlock()
	if rs == nil {
		return
	}
	if rs.transport != nil {
		rs.transport.CloseIdleConnections()
	}
	if err := rs.eng.remove(rs.name); err != nil {
		u.m.c.Log.Debug("não foi possível remover o contêiner do serviço", "service", u.id, "error", err)
	}
}

// stopAll derruba e devolve a reserva do orçamento.
func (u *unit) stopAll() {
	u.teardown()
	u.m.release(u)
}
