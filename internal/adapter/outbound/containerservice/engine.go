package containerservice

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/oci"
	"github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/service"
)

// engine abstrai o Docker ou Podman para o gerente e permite substituição nos
// testes de unidade.
type engine interface {
	// kind é mock.MockEngine*; arch é a arquitetura do servidor; memory é MemTotal em bytes (0 se ausente).
	kind() string
	arch() string
	memory() int64
	// create faz o `create` do serviço; copy, o `cp -` do tar para a raiz.
	create(ctx context.Context, s oci.ServiceSpec) error
	copy(ctx context.Context, name string, tar []byte) error
	// start faz o `start -a`: a saída e a saída de erro do servidor vão
	// para os dois escritores enquanto ele roda.
	start(name string, stdout, stderr io.Writer) (execution, error)
	// publishedPort lê a porta no loopback do host publicada para containerPort.
	publishedPort(ctx context.Context, name string, containerPort int) (int, error)
	// dial abre uma conexão TCP até a porta publicada do serviço.
	dial(ctx context.Context, hostPort int) (net.Conn, error)
	// remove é o `rm -f -v`; um que não existe não é erro.
	remove(names ...string) error
	inspect(ctx context.Context, ref string) (service.ServiceImageInfo, error)
	images(ctx context.Context) ([]string, error)
	prepareBuild(ctx context.Context) (bool, error)
	// build roda o build por diretório; cancelar ctx encerra o CLI e a construção.
	build(ctx context.Context, spec oci.BuildSpec, out io.Writer) error
	// pull roda o pull; o erro classifica o motivo (service.ServiceReasonPull*) em pullError.
	pull(ctx context.Context, ref string, out io.Writer) error
	// cleanImages apaga as imagens construídas do serviço, menos as de
	// keep (pelo id do serviço, de qualquer banco: a limpeza de quando a
	// instalação não tem DatabaseID).
	cleanImages(ctx context.Context, serviceID string, keep ...string) int
	// serviceImages lista as imagens construídas para serviços, de
	// qualquer serviço e de qualquer banco, com os rótulos; removeImage é
	// o `image rm` (sem -f) de uma delas, pela etiqueta ou pelo ID.
	serviceImages(ctx context.Context) ([]oci.ServiceImage, error)
	removeImage(ctx context.Context, target string) error
	// exists diz se há um contêiner com esse nome, parado ou no ar.
	exists(ctx context.Context, name string) (bool, error)
}

// execution é o `start -a` de um serviço no ar.
type execution interface {
	// wait volta quando o servidor sai, com o código de saída (o CLI
	// anexado devolve o do contêiner; 137 é SIGKILL).
	wait() (int, error)
}

// opener acha o motor e prepara a sessão; long usa o prazo da primeira
// preparação (VM acordando). O erro é *oci.Failure.
type opener func(ctx context.Context, long bool) (engine, error)

// pullError representa um pull que falhou com motivo service.ServiceReasonPull*.
type pullError struct {
	reason string
	detail string
}

func (e *pullError) Error() string { return "pull: " + e.reason + ": " + e.detail }

// Prazos dos comandos do motor que não são os da sessão.
const (
	commandTimeout = 30 * time.Second
	buildTimeout   = 30 * time.Minute // inclui o download de imagens base pelo construtor
	pullTimeout    = 30 * time.Minute
	dialTimeout    = 5 * time.Second
)

// cliEngine é o motor de verdade: o CLI do Docker ou do Podman, com o
// ambiente montado do zero e o DOCKER_CONFIG privado da sessão.
type cliEngine struct {
	m         *oci.Engine
	configDir string
	log       *slog.Logger

	buildxOnce sync.Once
	buildx     bool
	buildxErr  error
}

var _ engine = (*cliEngine)(nil)

func (r *cliEngine) kind() string  { return r.m.Kind }
func (r *cliEngine) arch() string  { return r.m.Arch }
func (r *cliEngine) memory() int64 { return r.m.MemTotal }

func (r *cliEngine) publishedPort(ctx context.Context, name string, containerPort int) (int, error) {
	return r.m.PublishedPort(ctx, name, containerPort)
}

func (r *cliEngine) dial(ctx context.Context, hostPort int) (net.Conn, error) {
	d := net.Dialer{Timeout: dialTimeout}
	return d.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(hostPort)))
}

func (r *cliEngine) create(ctx context.Context, s oci.ServiceSpec) error {
	_, err := r.m.Run(ctx, commandTimeout, nil, r.m.ServiceArgs(s)...)
	return err
}

func (r *cliEngine) copy(ctx context.Context, name string, tar []byte) error {
	_, err := r.m.Run(ctx, commandTimeout, bytes.NewReader(tar), r.m.CopyArgs(name)...)
	return err
}

// start sobe o `start -a` com as duas saídas separadas, lidas pelo os/exec
// sem parar (o escritor de linhas nunca bloqueia).
func (r *cliEngine) start(name string, stdout, stderr io.Writer) (execution, error) {
	cmd := r.m.Command("start", "-a", name)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	// Um neto do servidor que herdou a saída não prende o Wait: o CLI já
	// saiu, e o que ele escrever depois disso não é do console.
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		return nil, oci.NewFailure(mock.MockIsolationReasonEngineError, r.m.Kind, err.Error())
	}
	return &cliExecution{cmd: cmd}, nil
}

type cliExecution struct{ cmd *exec.Cmd }

func (e *cliExecution) wait() (int, error) {
	err := e.cmd.Wait()
	var exitErr *exec.ExitError
	if err == nil || errors.As(err, &exitErr) {
		return e.cmd.ProcessState.ExitCode(), nil
	}
	return -1, err
}

func (r *cliEngine) remove(names ...string) error { return r.m.RemoveWithVolumes(names...) }

func (r *cliEngine) inspect(ctx context.Context, ref string) (service.ServiceImageInfo, error) {
	return r.m.InspectImage(ctx, ref)
}

func (r *cliEngine) images(ctx context.Context) ([]string, error) { return r.m.LocalImages(ctx) }

// prepareBuild confere o BuildKit uma vez por sessão (o construtor
// legado do Docker falha com o tar do macOS).
func (r *cliEngine) prepareBuild(ctx context.Context) (bool, error) {
	r.buildxOnce.Do(func() { r.buildx, r.buildxErr = oci.PrepareBuildx(r.m, r.configDir) })
	return r.buildx, r.buildxErr
}

// build roda o build com o ambiente a mais dele (o
// BUILDX_GIT_INFO=false, oci.BuildCommand). Após uma falha, consulta o
// próprio servidor do motor para detectar queda do daemon sem confundir erros
// de passos RUN (ex.: "no such file or directory") com motor parado.
func (r *cliEngine) build(ctx context.Context, spec oci.BuildSpec, out io.Writer) error {
	err := runLong(ctx, buildTimeout, out, r.m.BuildCommand(spec))
	if err == nil || ctx.Err() != nil {
		return err
	}
	if f := r.m.CheckDaemon(ctx); f != nil && f.Permanent() {
		return f
	}
	return err
}

// pull roda o pull anônimo sem credenciais no DOCKER_CONFIG/REGISTRY_AUTH_FILE.
// Se o servidor do motor caiu, devolve *oci.Failure definitiva para invalidar o cache.
func (r *cliEngine) pull(ctx context.Context, ref string, out io.Writer) error {
	tail := &logTail{}
	err := runLong(ctx, pullTimeout, io.MultiWriter(out, tail), r.m.Command(r.m.PullArgs(ref)...))
	if err == nil || ctx.Err() != nil {
		return err
	}
	if f := r.m.CheckDaemon(ctx); f != nil && f.Permanent() {
		return f
	}
	return &pullError{reason: oci.ClassifyPullError(tail.text()), detail: lastLine(tail.text())}
}

func (r *cliEngine) cleanImages(ctx context.Context, serviceID string, keep ...string) int {
	return r.m.CleanServiceImages(ctx, serviceID, keep...)
}

func (r *cliEngine) serviceImages(ctx context.Context) ([]oci.ServiceImage, error) {
	return r.m.ServiceImages(ctx)
}

func (r *cliEngine) removeImage(ctx context.Context, target string) error {
	_, err := r.m.Run(ctx, commandTimeout, nil, "image", "rm", target)
	return err
}

// exists verifica o nome exato via `ps -a` (o filtro name casa por trecho).
func (r *cliEngine) exists(ctx context.Context, name string) (bool, error) {
	out, err := r.m.Run(ctx, oci.ShortTimeout, nil, "ps", "-a", "--filter", "name="+name, "--format", "{{.Names}}")
	if err != nil {
		return false, err
	}
	for line := range strings.Lines(out) {
		if strings.TrimPrefix(strings.TrimSpace(line), "/") == name {
			return true, nil
		}
	}
	return false, nil
}

// runLong executa um comando longo com stdout e stderr em out e o mata se
// ctx for cancelado.
func runLong(ctx context.Context, timeout time.Duration, out io.Writer, cmd *exec.Cmd) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd.Stdout, cmd.Stderr = out, out
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { _ = cmd.Process.Kill() })
	defer stop()
	err := cmd.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

// logTail guarda o fim do que recebe (a saída de erro de um CLI) e, com
// log, manda cada escrita ao log em Debug.
type logTail struct {
	log  *slog.Logger
	name string

	mu  sync.Mutex
	buf []byte
}

const maxTail = 8 << 10

func (c *logTail) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.buf = append(c.buf, p...)
	if len(c.buf) > maxTail {
		c.buf = append(c.buf[:0], c.buf[len(c.buf)-maxTail:]...)
	}
	if c.log != nil {
		c.log.Debug("saída do motor de serviço", "container", c.name, "output", strings.TrimSpace(string(p)))
	}
	return len(p), nil
}

func (c *logTail) text() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return string(c.buf)
}

// lastLine é a última linha não vazia de s.
func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// session guarda o diretório privado (DOCKER_CONFIG/REGISTRY_AUTH_FILE), a
// instância dos rótulos, o recuo após falha e o motor encontrado.
type session struct {
	// root é o diretório privado da sessão (0700): config é o DOCKER_CONFIG,
	// envDir o dos --env-file, e as construções fazem o contexto aqui.
	root, config, envDir string
	instance, host       string

	mu sync.Mutex
	// eng é o motor da última preparação que deu certo; nil até a primeira
	// e depois de o motor cair.
	eng engine
	// proven diz que já houve uma preparação que deu certo e que o motor
	// não caiu desde então: o prazo longo é só da primeira.
	proven bool
	// nextTry e lastErr são o recuo global: antes de nextTry, a preparação
	// devolve a última falha sem falar com o motor.
	nextTry time.Time
	lastErr error
	// removed diz que o Close já apagou o diretório: nada o recria.
	removed bool
	// reaper é o subprocesso service-reaper desta sessão (iniciado uma vez).
	reaper *reaper
	// imagesSwept diz que a limpeza das imagens sem serviço da primeira
	// preparação já foi agendada.
	imagesSwept bool
}

// newSession cria a sessão, ainda sem o diretório: ele nasce na primeira
// necessidade do motor (ensureDir) — um Resqui que nunca sobe serviço
// não deixa nada no disco, nem quando morre com kill -9.
func newSession() *session {
	s := &session{instance: oci.NewInstanceID()}
	s.host, _ = os.Hostname()
	return s
}

// dirPrefix é o começo do nome do diretório privado de uma sessão,
// no diretório temporário do sistema: "resqui-servicos-<pid>-<acaso>".
const dirPrefix = "resqui-servicos-"

// ensureDir cria o diretório privado (0700) uma vez. Sem ele, config fica
// vazio e o oci recusa o Docker para não ler credenciais/proxies do host.
// Chamado com session.mu travado.
func (s *session) ensureDir() {
	if s.root != "" || s.removed {
		return
	}
	root, err := oci.CreatePrivateDir(dirPrefix)
	if err != nil {
		return
	}
	s.root = root
	config, envDir := filepath.Join(root, "config"), filepath.Join(root, "ambiente")
	if os.Mkdir(config, 0o700) == nil && os.Mkdir(envDir, 0o700) == nil {
		s.config, s.envDir = config, envDir
	}
}

// cleanDeadDirs delega para oci.CleanDeadDirs, mantendo o
// atalho local usado pelos testes de limpeza do gerente.
func cleanDeadDirs(dir string, self int) int {
	return oci.CleanDeadDirs(dir, dirPrefix, self)
}

// remove apaga o diretório privado (Close).
func (s *session) remove() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.removed = true
	if s.root != "" {
		_ = os.RemoveAll(s.root)
	}
}

// closeReaper sinaliza saída limpa ao subprocesso service-reaper da sessão.
func (s *session) closeReaper() {
	s.mu.Lock()
	v := s.reaper
	s.reaper = nil
	s.mu.Unlock()
	v.close()
}

// openReal é o abridor do motor de verdade: Find com o prazo da vez,
// varredura dos órfãos de sessões mortas na primeira preparação e início do
// vigia leve (service-reaper) para garantir limpeza em kill -9.
func (m *Manager) openReal(ctx context.Context, long bool) (engine, error) {
	se := m.session
	timeout := oci.ShortTimeout
	if long {
		timeout = oci.LongTimeout
	}
	cm, err := oci.Find(ctx, oci.Discovery{Env: os.Environ(), ConfigDir: se.config, Timeout: timeout, Candidates: m.c.Candidates})
	if err != nil {
		return nil, err
	}
	if long {
		if n, err := cm.SweepKind(ctx, oci.KindValueService, oci.ServiceContainerPrefix, se.host, se.instance); err != nil {
			m.c.Log.Debug("varredura dos contêineres órfãos de serviço falhou", "error", err)
		} else if n > 0 {
			m.c.Log.Info("contêineres órfãos de serviço removidos", "count", n)
		}
		if se.reaper == nil && !se.removed {
			se.reaper = startReaper(cm.CLI, cm.Env(), se.instance, se.root, m.c.Log)
		}
	}
	return &cliEngine{m: cm, configDir: se.config, log: m.c.Log}, nil
}

// engine devolve o motor da sessão, achando-o na primeira necessidade (com o
// prazo longo) e depois de ele cair; durante o recuo global, devolve a
// última falha sem falar com o motor. Serializado: duas subidas ao mesmo
// tempo não acham o motor duas vezes.
func (m *Manager) engine(ctx context.Context) (engine, error) {
	eng, sweep, err := m.prepareEngine(ctx)
	if sweep {
		// Na primeira preparação da sessão, as imagens deste banco que
		// ficaram sem serviço (apagado numa sessão sem motor, a coleção
		// apagada de outra instância) saem — em segundo plano: a subida que
		// pediu o motor não espera a limpeza.
		m.goBackground(func() {
			ctx, cancel := context.WithTimeout(m.ctx, imageCleanupTimeout)
			defer cancel()
			m.cleanOrphanImages(ctx, eng)
		})
	}
	return eng, err
}

// prepareEngine é o motor sob a trava da sessão; sweep diz que esta é a
// primeira preparação que deu certo e que a limpeza das imagens ainda não
// foi feita.
func (m *Manager) prepareEngine(ctx context.Context) (eng engine, sweep bool, err error) {
	se := m.session
	se.mu.Lock()
	defer se.mu.Unlock()
	if se.eng != nil {
		return se.eng, false, nil
	}
	se.ensureDir()
	if se.lastErr != nil && m.now().Before(se.nextTry) {
		return nil, false, se.lastErr
	}
	eng, err = m.open(ctx, !se.proven)
	if err != nil {
		if ctx.Err() != nil {
			return nil, false, err
		}
		se.nextTry, se.lastErr = m.now().Add(m.settings.backoff), err
		return nil, false, err
	}
	se.eng, se.proven, se.lastErr = eng, true, nil
	m.kind.Store(eng.kind())
	sweep = !se.imagesSwept && m.c.DatabaseID != ""
	se.imagesSwept = true
	return eng, sweep, nil
}

// inBackoff diz se a sessão está no recuo global depois de uma falha.
func (m *Manager) inBackoff() bool {
	m.session.mu.Lock()
	defer m.session.mu.Unlock()
	return m.session.eng == nil && m.session.lastErr != nil && m.now().Before(m.session.nextTry)
}

// forgetEngine descarta o motor quando um comando mostra que ele caiu (o
// motor parou, sumiu, mudou de permissão): a próxima subida o acha de novo,
// com o prazo longo — a VM pode estar voltando.
func (m *Manager) forgetEngine(eng engine, err error) {
	var f *oci.Failure
	if !errors.As(err, &f) || f.Reason == mock.MockIsolationReasonEngineError || f.Reason == mock.MockIsolationReasonEngineSlow {
		return
	}
	se := m.session
	se.mu.Lock()
	defer se.mu.Unlock()
	if se.eng == eng {
		se.eng, se.proven = nil, false
	}
}
