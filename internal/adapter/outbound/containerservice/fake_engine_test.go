package containerservice

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/oci"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/service"
)

// O motor falso dos testes de unidade: serviço, construção e download sem
// Docker. O servidor falso que o `start` sobe é um http.Server de verdade numa
// porta efêmera em 127.0.0.1; remover o serviço o derruba com 137.

// fakeBehavior é como o servidor falso se porta ao iniciar.
type fakeBehavior struct {
	// delay antes de escutar; neverListen não escuta nunca (o servidor
	// preso a 127.0.0.1/::1 dentro do contêiner).
	delay       time.Duration
	neverListen bool
	// exitCode faz o servidor sair com o código depois de exitAfter.
	exitCode  int
	exitAfter time.Duration
	handler   http.Handler
}

type fakeEngine struct {
	t *testing.T

	mu       sync.Mutex
	mem      int64
	present  map[string]service.ServiceImageInfo
	services map[string]*fakeService
	calls    []string
	created  []oci.ServiceSpec
	copies   map[string][]byte
	envs     []string // o conteúdo de cada --env-file no create
	envFiles []string // os caminhos, para conferir que sumiram
	builds   []oci.BuildSpec
	// dockerfiles é o Dockerfile de cada construção, lido do -f.
	dockerfiles []string
	// contexts são os arquivos de cada contexto (caminho → conteúdo), lidos
	// durante a construção (a pasta some depois).
	contexts []map[string]string
	cleanups []string
	// serviceImgs são as imagens construídas (com os rótulos) que a
	// máquina falsa tem; removedImgs, os alvos de cada image rm.
	serviceImgs []oci.ServiceImage
	removedImgs []string
	// buildOutput é escrita na saída de cada construção, antes dos passos.
	buildOutput string

	// comportamentos
	onStart       func(s oci.ServiceSpec) fakeBehavior
	failCreate    error
	noBuildx      bool
	failBuild     string // a linha do passo que falha; vazio é sucesso
	blockBuild    chan struct{}
	pullResult    chan error
	performedPull []string
}

func newFakeEngine(t *testing.T) *fakeEngine {
	f := &fakeEngine{t: t, mem: 8 << 30, present: map[string]service.ServiceImageInfo{},
		services: map[string]*fakeService{}, copies: map[string][]byte{}}
	f.addImage("imagem-de-teste:1", "sha256:teste", "")
	t.Cleanup(f.stopAll)
	return f
}

// addImage põe uma imagem na máquina falsa, com ref como o nome dela.
func (f *fakeEngine) addImage(ref, id, user string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.present[ref] = service.ServiceImageInfo{Present: true, ID: id, Os: "linux", Arch: "arm64", User: user}
}

func (f *fakeEngine) record(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, s)
}

func (f *fakeEngine) countCalls(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

func (f *fakeEngine) kind() string  { return mock.MockEngineDocker }
func (f *fakeEngine) arch() string  { return "arm64" }
func (f *fakeEngine) memory() int64 { f.mu.Lock(); defer f.mu.Unlock(); return f.mem }

func (f *fakeEngine) publishedPort(ctx context.Context, name string, containerPort int) (int, error) {
	f.mu.Lock()
	fs := f.services[name]
	f.mu.Unlock()
	if fs == nil {
		return 0, errors.New("no such container")
	}
	fs.mu.Lock()
	p := fs.hostPort
	fs.mu.Unlock()
	if p == 0 {
		return 0, errors.New("port not ready")
	}
	return p, nil
}

func (f *fakeEngine) dial(ctx context.Context, hostPort int) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, "tcp", fmt.Sprintf("127.0.0.1:%d", hostPort))
}

func (f *fakeEngine) create(ctx context.Context, s oci.ServiceSpec) error {
	f.record("create " + s.Name)
	b, err := os.ReadFile(s.EnvFile)
	f.mu.Lock()
	defer f.mu.Unlock()
	if err == nil {
		f.envs = append(f.envs, string(b))
	}
	f.envFiles = append(f.envFiles, s.EnvFile)
	if f.failCreate != nil {
		return f.failCreate
	}
	f.created = append(f.created, s)
	f.services[s.Name] = &fakeService{s: s, done: make(chan int, 1)}
	return nil
}

func (f *fakeEngine) copy(ctx context.Context, name string, tar []byte) error {
	f.record("copy " + name)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.copies[name] = tar
	return nil
}

func (f *fakeEngine) start(name string, stdout, stderr io.Writer) (execution, error) {
	f.record("start " + name)
	f.mu.Lock()
	fs := f.services[name]
	onStart := f.onStart
	f.mu.Unlock()
	if fs == nil {
		return nil, errors.New("no such container")
	}
	c := fakeBehavior{}
	if onStart != nil {
		c = onStart(fs.s)
	}
	if c.handler == nil {
		c.handler = defaultHandler()
	}
	fmt.Fprintln(stdout, "servidor falso iniciando")
	fmt.Fprintln(stderr, "aviso do servidor falso")
	go func() {
		if c.neverListen {
			return
		}
		select {
		case <-time.After(c.delay):
		case <-fs.done:
			return
		}
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return
		}
		srv := &http.Server{Handler: c.handler}
		fs.mu.Lock()
		fs.srv = srv
		fs.hostPort = ln.Addr().(*net.TCPAddr).Port
		fs.mu.Unlock()
		go srv.Serve(ln)
		if c.exitAfter > 0 {
			time.AfterFunc(c.exitAfter, func() { fs.exit(c.exitCode) })
		}
	}()
	return fs, nil
}

func (f *fakeEngine) remove(names ...string) error {
	f.record("remove " + strings.Join(names, " "))
	for _, n := range names {
		f.mu.Lock()
		fs := f.services[n]
		f.mu.Unlock()
		if fs != nil {
			fs.exit(137)
		}
	}
	return nil
}

func (f *fakeEngine) inspect(ctx context.Context, ref string) (service.ServiceImageInfo, error) {
	f.record("inspect " + ref)
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.present[ref], nil
}

func (f *fakeEngine) images(ctx context.Context) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for r := range f.present {
		out = append(out, r)
	}
	slices.Sort(out)
	return out, nil
}

func (f *fakeEngine) prepareBuild(ctx context.Context) (bool, error) { return !f.noBuildx, nil }

func (f *fakeEngine) build(ctx context.Context, spec oci.BuildSpec, out io.Writer) error {
	f.record("build " + spec.Tag)
	// O Dockerfile deve ser o do contexto ou o gerado ao lado dele, sem arquivos extras na pasta.
	df, _ := os.ReadFile(spec.Dockerfile)
	workDir := filepath.Dir(spec.Dir)
	if !filepath.IsAbs(spec.Dockerfile) || (!strings.HasPrefix(spec.Dockerfile, spec.Dir+string(filepath.Separator)) &&
		spec.Dockerfile != filepath.Join(workDir, "Dockerfile")) {
		f.t.Errorf("o Dockerfile %s não é do contexto %s nem o gerado ao lado dele", spec.Dockerfile, spec.Dir)
	}
	entries, _ := os.ReadDir(workDir)
	for _, it := range entries {
		if it.Name() != "contexto" && it.Name() != "Dockerfile" {
			f.t.Errorf("a pasta da construção tem %s", it.Name())
		}
	}
	buildCtx := map[string]string{}
	_ = filepath.WalkDir(spec.Dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := os.ReadFile(path)
			rel, _ := filepath.Rel(spec.Dir, path)
			buildCtx[filepath.ToSlash(rel)] = string(b)
		}
		return nil
	})
	f.mu.Lock()
	f.builds = append(f.builds, spec)
	f.dockerfiles = append(f.dockerfiles, string(df))
	f.contexts = append(f.contexts, buildCtx)
	fail, block, before := f.failBuild, f.blockBuild, f.buildOutput
	f.mu.Unlock()
	io.WriteString(out, before)
	fmt.Fprintln(out, "#1 [internal] load build definition from Dockerfile")
	fmt.Fprintln(out, "#5 [2/3] RUN [\"npm\",\"ci\"]")
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if fail != "" {
		fmt.Fprintln(out, fail)
		fmt.Fprintln(out, "#5 ERROR: process did not complete successfully: exit code: 1")
		return errors.New("exit status 1")
	}
	f.addImage(spec.Tag, "sha256:construida-"+spec.Tag, "")
	return nil
}

func (f *fakeEngine) pull(ctx context.Context, ref string, out io.Writer) error {
	f.mu.Lock()
	f.performedPull = append(f.performedPull, ref)
	res := f.pullResult
	f.mu.Unlock()
	fmt.Fprintln(out, "Pulling from "+ref)
	select {
	case err := <-res:
		if err == nil {
			f.addImage(ref, "sha256:baixada", "")
		}
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (f *fakeEngine) cleanImages(ctx context.Context, serviceID string, keep ...string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cleanups = append(f.cleanups, serviceID)
	return 0
}

func (f *fakeEngine) serviceImages(ctx context.Context) ([]oci.ServiceImage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.serviceImgs), nil
}

func (f *fakeEngine) removeImage(ctx context.Context, target string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removedImgs = append(f.removedImgs, target)
	f.serviceImgs = slices.DeleteFunc(f.serviceImgs, func(i oci.ServiceImage) bool { return i.Ref == target || i.ID == target })
	return nil
}

// removedTargets são os alvos dos image rm, em ordem.
func (f *fakeEngine) removedTargets() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.removedImgs)
}

func (f *fakeEngine) exists(ctx context.Context, name string) (bool, error) {
	f.record("exists " + name)
	f.mu.Lock()
	defer f.mu.Unlock()
	if fs := f.services[name]; fs != nil && !fs.finished() {
		return true, nil
	}
	return false, nil
}

// alive são os contêineres falsos ainda no ar.
func (f *fakeEngine) alive() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for n, fs := range f.services {
		if !fs.finished() {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out
}

func (f *fakeEngine) stopAll() {
	f.mu.Lock()
	var list []*fakeService
	for _, s := range f.services {
		list = append(list, s)
	}
	f.mu.Unlock()
	for _, s := range list {
		s.exit(137)
	}
}

// fakeService é um contêiner de serviço falso: o `start -a` dele é o
// wait.
type fakeService struct {
	s    oci.ServiceSpec
	done chan int

	mu       sync.Mutex
	srv      *http.Server
	hostPort int
	exited   bool
	exitCode int
}

func (fs *fakeService) wait() (int, error) {
	c := <-fs.done
	return c, nil
}

func (fs *fakeService) finished() bool {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	return fs.exited
}

func (fs *fakeService) exit(code int) {
	fs.mu.Lock()
	if fs.exited {
		fs.mu.Unlock()
		return
	}
	fs.exited, fs.exitCode = true, code
	srv := fs.srv
	fs.hostPort = 0
	fs.mu.Unlock()
	if srv != nil {
		_ = srv.Close()
	}
	fs.done <- code
}

// defaultHandler responde /ok e conta quem pediu.
func defaultHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") })
	return mux
}

// fakeStore é o banco dos testes.
type fakeStore struct {
	mu          sync.Mutex
	services    map[string]service.MockService
	collections map[string]*collection.Collection
}

func newFakeStore() *fakeStore {
	return &fakeStore{services: map[string]service.MockService{}, collections: map[string]*collection.Collection{
		"col": {ID: "col", Name: "Coleção"},
		"ia":  {ID: "ia", Name: "Do agente", Origin: "mcp"},
	}}
}

func (s *fakeStore) put(svc service.MockService) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Cópia dos arquivos, como o banco faria: o teste que muda o conteúdo
	// depois não mexe no que o gerente leu.
	svc.Files = slices.Clone(svc.Files)
	s.services[svc.ID] = svc
}

func (s *fakeStore) GetService(ctx context.Context, id string) (service.MockService, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	svc, ok := s.services[id]
	if !ok {
		return service.MockService{}, errNotFound
	}
	svc.Files = slices.Clone(svc.Files)
	return svc, nil
}

var errNotFound = errors.New("não achado")

func (s *fakeStore) ListServices(ctx context.Context, collectionID string, withContent bool) ([]service.MockService, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []service.MockService
	for _, svc := range s.services {
		if svc.CollectionID == collectionID {
			out = append(out, svc)
		}
	}
	slices.SortFunc(out, func(a, b service.MockService) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func (s *fakeStore) GetCollection(ctx context.Context, id string) (*collection.Collection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.collections[id]
	if !ok {
		return nil, errNotFound
	}
	cp := *c
	return &cp, nil
}

func (s *fakeStore) SetServiceEnabled(ctx context.Context, id string, enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	svc, ok := s.services[id]
	if !ok {
		return errNotFound
	}
	svc.Enabled = enabled
	s.services[id] = svc
	return nil
}

func (s *fakeStore) ServiceIDs(ctx context.Context) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := make([]string, 0, len(s.services))
	for id := range s.services {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids, nil
}

// fakePorts é o gerente dos mocks dos testes.
type fakePorts struct {
	mu      sync.Mutex
	running map[string]bool
}

func (p *fakePorts) Status(collectionID string) (bool, string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.running[collectionID] {
		return true, "http://127.0.0.1:1"
	}
	return false, ""
}

func (p *fakePorts) set(collectionID string, running bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.running == nil {
		p.running = map[string]bool{}
	}
	p.running[collectionID] = running
}

// harness é o gerente com o motor, o banco e as portas falsos.
type harness struct {
	t     *testing.T
	m     *Manager
	eng   *fakeEngine
	st    *fakeStore
	ports *fakePorts

	mu            sync.Mutex
	opens         int
	openErr       error
	requestedLong []bool
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	b := &harness{t: t, eng: newFakeEngine(t), st: newFakeStore(), ports: &fakePorts{}}
	b.ports.set("col", true)
	b.ports.set("ia", true)
	b.m = New(Config{Store: b.st, Ports: b.ports, Locale: i18n.PtBR})
	b.m.open = func(ctx context.Context, long bool) (engine, error) {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.opens++
		b.requestedLong = append(b.requestedLong, long)
		if b.openErr != nil {
			return nil, b.openErr
		}
		return b.eng, nil
	}
	b.m.settings = settings{requestWait: 3 * time.Second, backoff: 300 * time.Millisecond,
		readyInterval: 5 * time.Millisecond, closeTimeout: 3 * time.Second}
	b.m.hooks = hooks{writeEnvFile: writeTestEnvFile, tarFiles: testTarFiles}
	t.Cleanup(b.m.Close)
	return b
}

func (b *harness) openCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.opens
}

// service grava um serviço ligado e aprovado, no modo image com a imagem de
// teste, e o devolve.
func (b *harness) service(id string, mutate ...func(*service.MockService)) service.MockService {
	svc := service.MockService{ID: id, CollectionID: "col", Name: id, Enabled: true, Approved: true, Mode: service.MockServiceModeImage,
		Image: "imagem-de-teste:1", Port: 8080, PathPrefix: "/" + id, ReadyTimeoutSec: 5}
	for _, f := range mutate {
		f(&svc)
	}
	svc = svc.Sanitized()
	if err := svc.Validate(); err != nil {
		b.t.Fatalf("serviço de teste inválido: %v", err)
	}
	b.st.put(svc)
	return svc
}

// waitCleanups espera a limpeza das imagens (pelo id do serviço, a da
// instalação sem DatabaseID) ter sido pedida para cada id, até 5 s: ela corre
// em segundo plano.
func (b *harness) waitCleanups(ids ...string) {
	b.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		b.eng.mu.Lock()
		cleanups := slices.Clone(b.eng.cleanups)
		b.eng.mu.Unlock()
		missing := slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return slices.Contains(cleanups, id) })
		if len(missing) == 0 {
			return
		}
		if time.Now().After(deadline) {
			b.t.Fatalf("limpezas pedidas %q; faltam %q", cleanups, missing)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// waitNoneRunning espera, até 5 s, nenhum contêiner no ar. O estado de
// parado pode chegar antes de a parada rodar (o OnPortStopped o muda na
// hora, de propósito): quem confere os contêineres depois dele espera.
func (b *harness) waitNoneRunning() {
	b.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		alive := b.eng.alive()
		if len(alive) == 0 {
			return
		}
		if time.Now().After(deadline) {
			b.t.Fatalf("ficaram no ar: %v", alive)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// waitStatus espera o serviço chegar ao estado, até 5 s.
func (b *harness) waitStatus(id, state string) service.ServiceStatus {
	b.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		st := b.m.Status(id)
		if st.State == state {
			return st
		}
		if time.Now().After(deadline) {
			b.t.Fatalf("o serviço %s ficou em %+v; esperava %s", id, st, state)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// writeTestEnvFile escreve o --env-file (0600, uma variável por linha).
func writeTestEnvFile(dir string, vars [][2]string) (string, error) {
	f, err := os.CreateTemp(dir, "ambiente-")
	if err != nil {
		return "", err
	}
	defer f.Close()
	if err := f.Chmod(0o600); err != nil {
		return "", err
	}
	for _, v := range vars {
		fmt.Fprintf(f, "%s=%s\n", v[0], v[1])
	}
	return f.Name(), nil
}

// testTarFiles é um "tar" que só lista os caminhos: o motor falso não o abre.
func testTarFiles(workdir string, files []service.ServiceFile) ([]byte, error) {
	var b strings.Builder
	for _, f := range files {
		b.WriteString(workdir + "/" + f.Path + "\n")
	}
	return []byte(b.String()), nil
}
