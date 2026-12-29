package containerservice

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/mockserver"
	"github.com/lasfh/resqui/internal/adapter/outbound/oci"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/service"
)

// Store define as operações de banco usadas pelo gerente (implementado pelo
// repositório SQLite).
type Store interface {
	GetService(ctx context.Context, id string) (service.MockService, error)
	ListServices(ctx context.Context, collectionID string, withContent bool) ([]service.MockService, error)
	GetCollection(ctx context.Context, id string) (*collection.Collection, error)
	SetServiceEnabled(ctx context.Context, id string, enabled bool) error
	// ServiceIDs são os serviços que existem, de todas as coleções: a
	// limpeza das imagens construídas apaga as dos que não existem mais.
	ServiceIDs(ctx context.Context) ([]string, error)
}

// Ports informa se a porta do mock da coleção está ativa (*mockserver.Manager).
// Sem porta ligada, o serviço não sobe.
type Ports interface {
	Status(collectionID string) (bool, string)
}

// Config é o que o gerente recebe de cmd/resqui.
type Config struct {
	// Store é o banco (GetService, ListServices, GetCollection,
	// SetServiceEnabled).
	Store Store
	// Ports é o gerente dos mocks (Status).
	Ports Ports
	Log   *slog.Logger
	// Locale é o idioma de quem assina o console sem dizer o seu; vazio é o
	// do ambiente (i18n.FromEnv). As linhas que o próprio Resqui escreve
	// (estados, avisos) são guardadas como mensagem e argumentos e saem no
	// idioma de cada assinante, e as respostas da porta, no de cada pedido.
	Locale i18n.Locale
	// DatabaseID identifica o banco desta instalação (16 hex; cmd/resqui o tira
	// do caminho absoluto do arquivo). Vai como rótulo nas imagens que o
	// Resqui constrói, para a limpeza das que ficaram sem serviço só tocar
	// nas deste banco: outra instância, com outro banco no mesmo Docker (um
	// teste, a extensão com outro perfil), não apaga as destas. Vazio
	// desliga essa limpeza.
	DatabaseID string

	// Testes: CLIs candidatos e rótulos extras (ex.: dev.resqui.teste=1).
	Candidates  []string
	ExtraLabels [][2]string
}

// Manager é o gerente dos serviços em contêiner de todas as coleções.
type Manager struct {
	c        Config
	locale   i18n.Locale
	session  *session
	open     opener
	settings settings
	now      func() time.Time

	// ctx é o de tudo que roda em segundo plano; Close o cancela.
	ctx    context.Context
	cancel context.CancelFunc
	bg     sync.WaitGroup

	mu     sync.Mutex
	units  map[string]*unit
	closed bool
	// deleted evita que uma requisição já roteada recrie e suba um serviço
	// enquanto a linha dele ainda não saiu do banco após Delete/RemoveCollection.
	deleted map[string]bool

	// builds limita builds a um por vez.
	builds chan struct{}
	// dl controla o download de imagem em curso (um por vez).
	dl struct {
		sync.Mutex
		service, image string
		cancel         context.CancelFunc
	}
	kind atomic.Value // string: mock.MockEngine* do motor achado

	// hooks permite substituir as funções puras de oci nos testes de unidade.
	hooks hooks
}

// hooks agrupa as funções de internal/adapter/outbound/oci que não falam com o motor.
type hooks struct {
	writeEnvFile func(dir string, vars [][2]string) (string, error)
	tarFiles     func(workdir string, files []service.ServiceFile) ([]byte, error)
}

type settings struct {
	requestWait   time.Duration
	backoff       time.Duration
	readyInterval time.Duration
	closeTimeout  time.Duration
}

var defaultSettings = settings{
	requestWait:   10 * time.Second,
	backoff:       5 * time.Second,
	readyInterval: 50 * time.Millisecond,
	closeTimeout:  3 * time.Second,
}

// O gerente é o lado dos serviços que o servidor de mock usa.
var _ mockserver.Services = (*Manager)(nil)

// New cria o gerente sem falar com o motor até a primeira necessidade.
func New(c Config) *Manager {
	if c.Log == nil {
		c.Log = slog.New(slog.DiscardHandler)
	}
	m := &Manager{c: c, locale: c.Locale, session: newSession(), settings: defaultSettings, now: time.Now,
		units: map[string]*unit{}, deleted: map[string]bool{}, builds: make(chan struct{}, 1),
		hooks: hooks{writeEnvFile: oci.WriteEnvFile, tarFiles: oci.TarFiles}}
	if m.locale == "" {
		m.locale = i18n.FromEnv()
	}
	m.open = m.openReal
	m.ctx, m.cancel = context.WithCancel(context.Background())
	return m
}

// Close para todos os serviços no ar, em paralelo, até 3 s, apaga o
// diretório privado da sessão e encerra o vigia com saída limpa. Se o
// processo morrer antes disso (kill -9), o EOF no pipe faz o vigia remover os
// contêineres e o diretório temporário.
func (m *Manager) Close() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	all := make([]*unit, 0, len(m.units))
	for _, u := range m.units {
		all = append(all, u)
	}
	m.mu.Unlock()
	m.cancel()

	timeout := time.After(m.settings.closeTimeout)
	var stops sync.WaitGroup
	for _, u := range all {
		stops.Go(u.stopAll)
	}
	wait := func(wg *sync.WaitGroup) {
		done := make(chan struct{})
		go func() { wg.Wait(); close(done) }()
		select {
		case <-done:
		case <-timeout:
		}
	}
	wait(&stops)
	wait(&m.bg)
	for _, u := range all {
		u.console.closeAll()
	}
	m.session.remove()
	m.session.closeReaper()
}

// goBackground roda f em segundo plano, contado para o Close.
func (m *Manager) goBackground(f func()) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.bg.Add(1)
	m.mu.Unlock()
	go func() {
		defer m.bg.Done()
		f()
	}()
}

// unit devolve a unidade do serviço, criando-a na primeira vez. A de um
// serviço apagado nesta sessão nasce removida e fica fora do gerente:
// nenhuma ação entra no laço dela, e nada sobe.
func (m *Manager) unit(id, collectionID string) *unit {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.deleted[id] {
		u := newUnit(m, id, collectionID)
		u.removed = true
		return u
	}
	u := m.units[id]
	if u == nil {
		u = newUnit(m, id, collectionID)
		m.units[id] = u
	} else if collectionID != "" {
		u.mu.Lock()
		u.collection = collectionID
		u.mu.Unlock()
	}
	return u
}

// markDeleted lembra os serviços apagados (ver Manager.deleted). Vem
// antes da parada: a subida que entrar depois na vez da unidade já os vê.
func (m *Manager) markDeleted(ids ...string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, id := range ids {
		m.deleted[id] = true
	}
}

// isDeleted diz se o serviço foi apagado nesta sessão.
func (m *Manager) isDeleted(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.deleted[id]
}

// existing é a unidade do serviço, se já há uma.
func (m *Manager) existing(id string) *unit {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.units[id]
}

// forKnownCollection são as unidades da coleção que esta sessão conhece.
func (m *Manager) forKnownCollection(collectionID string) []*unit {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*unit
	for _, u := range m.units {
		u.mu.Lock()
		if u.collection == collectionID {
			out = append(out, u)
		}
		u.mu.Unlock()
	}
	return out
}

// forget tira a unidade do gerente (serviço apagado): fecha o console e as
// assinaturas, e nenhuma ação nova entra no laço dela.
func (m *Manager) forget(u *unit) {
	m.mu.Lock()
	if m.units[u.id] == u {
		delete(m.units, u.id)
	}
	u.reservedMiB = 0
	m.mu.Unlock()
	u.mu.Lock()
	u.removed = true
	if u.cancelEpoch != nil {
		u.cancelEpoch()
	}
	u.mu.Unlock()
	u.console.closeAll()
}

// loadService lê o serviço (com os arquivos) e a coleção dele.
func (m *Manager) loadService(ctx context.Context, id string) (service.MockService, *collection.Collection, error) {
	svc, err := m.c.Store.GetService(ctx, id)
	if err != nil {
		return service.MockService{}, nil, err
	}
	col, err := m.c.Store.GetCollection(ctx, svc.CollectionID)
	if err != nil {
		return service.MockService{}, nil, err
	}
	return svc, col, nil
}

// portRunning diz se a porta do mock da coleção está no ar.
func (m *Manager) portRunning(collectionID string) bool {
	if m.c.Ports == nil {
		return false
	}
	running, _ := m.c.Ports.Status(collectionID)
	return running
}

// idleStatus calcula o estado do serviço parado com base no banco e na porta.
func (m *Manager) idleStatus(svc service.MockService, col *collection.Collection) (service.ServiceStatus, messageInfo, bool) {
	return m.idleStatusWithPort(svc, col, m.portRunning(svc.CollectionID))
}

func (m *Manager) idleStatusWithPort(svc service.MockService, col *collection.Collection, portUp bool) (service.ServiceStatus, messageInfo, bool) {
	info := infoFor(svc)
	switch {
	// A falta de aprovação precede o desligado para que serviços importados
	// (desligados e não aprovados) exibam a ação de revisão e aprovação.
	case !svc.Approved:
		return service.ServiceStatus{State: service.ServiceStateNeedsApproval}, info, false
	case !svc.Enabled:
		return service.ServiceStatus{State: service.ServiceStateStopped}, info, false
	// Coleção de agente precede a porta: ligar o mock não a habilitaria.
	case col == nil || !col.Trusted():
		return service.ServiceStatus{State: service.ServiceStateUntrusted}, info, false
	case !portUp:
		return service.ServiceStatus{State: service.ServiceStateStopped, Reason: service.ServiceReasonPortOff}, info, false
	}
	return service.ServiceStatus{State: service.ServiceStateSleeping}, info, true
}

// waitsForPort diz se o repouso é o do serviço ligado que espera a porta do
// mock: Start e Restart dão certo nele (a intenção fica gravada, e o serviço
// sobe quando a porta ligar).
func waitsForPort(st service.ServiceStatus) bool {
	return st.State == service.ServiceStateStopped && st.Reason == service.ServiceReasonPortOff
}

// engineKind é o motor achado (mock.MockEngine*), vazio antes.
func (m *Manager) engineKind() string {
	k, _ := m.kind.Load().(string)
	return k
}

// noEngineStatus é o no-engine da falha de achar o motor, com o motivo do
// isolamento (o mesmo vocabulário dos mocks com código).
func noEngineStatus(err error) service.ServiceStatus {
	var f *oci.Failure
	if errors.As(err, &f) {
		return service.ServiceStatus{State: service.ServiceStateNoEngine, Reason: f.Reason, Detail: f.Detail, Engine: f.Engine}
	}
	return service.ServiceStatus{State: service.ServiceStateNoEngine, Reason: dommock.MockIsolationReasonEngineError, Detail: errorText(err)}
}

// errorStatus é o estado de um comando do motor que falhou no meio da
// subida: um fato da máquina (o motor parou, sumiu, mudou de permissão) é
// no-engine, e o motor é esquecido para ser achado de novo; o resto é o
// motor recusando o contêiner, com a primeira linha do erro.
func (m *Manager) errorStatus(eng engine, err error) service.ServiceStatus {
	var f *oci.Failure
	if errors.As(err, &f) {
		if f.Permanent() {
			m.forgetEngine(eng, err)
			return service.ServiceStatus{State: service.ServiceStateNoEngine, Reason: f.Reason, Detail: f.Detail, Engine: f.Engine}
		}
		return service.ServiceStatus{State: service.ServiceStateFailed, Reason: service.ServiceReasonEngineRefused, Detail: f.Detail, Engine: f.Engine}
	}
	return service.ServiceStatus{State: service.ServiceStateFailed, Reason: service.ServiceReasonEngineRefused, Detail: errorText(err)}
}

// reserve aplica o orçamento de serviços (máx. maxRunningServices e 40% da
// memória do motor, permitindo sempre ao menos um serviço).
func (m *Manager) reserve(u *unit, memoryMiB int, memTotal int64) (service.ServiceStatus, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	requested := memoryMiB
	used, running := 0, 0
	for _, o := range m.units {
		if o != u && o.reservedMiB > 0 {
			used += o.reservedMiB
			running++
		}
	}
	if running >= maxRunningServices {
		return service.ServiceStatus{State: service.ServiceStateLimit}, false
	}
	if memTotal > 0 {
		limit := max(requested, int(memoryFraction*float64(memTotal>>20)))
		if used+requested > limit {
			return service.ServiceStatus{State: service.ServiceStateLimit, Detail: fmt.Sprintf("%d/%d", used, limit)}, false
		}
	}
	u.reservedMiB = requested
	return service.ServiceStatus{}, true
}

// release devolve a reserva do serviço.
func (m *Manager) release(u *unit) {
	m.mu.Lock()
	u.reservedMiB = 0
	m.mu.Unlock()
}

// pullingImage é a imagem que o download em curso baixa para o serviço (vazio se
// nenhum).
func (m *Manager) pullingImage(serviceID string) string {
	m.dl.Lock()
	defer m.dl.Unlock()
	if m.dl.service == serviceID {
		return m.dl.image
	}
	return ""
}
