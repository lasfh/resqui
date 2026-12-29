package containerservice

import (
	"archive/tar"
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/lasfh/resqui/internal/adapter/outbound/oci"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/service"
)

// Os testes com o motor de verdade: o serviço é o servidor de
// testdata/servidor, importado numa imagem de um binário só — nada vem de
// registro. Só rodam com RESQUI_TESTE_SERVICOS=1; com
// RESQUI_TESTE_EXIGIR_CONTEINER=1, a falta do motor é falha, e não pulo.
//
// Tudo o que eles criam leva dev.resqui.teste=1 e o rótulo do processo
// (processLabel), e o TestMain apaga, no fim, os contêineres e as
// imagens com esse rótulo.

const processLabel = "dev.resqui.teste.processo"

// realEnv é o que a primeira bancada real prepara, uma vez por
// processo.
type realEnv struct {
	cli         string
	podman      bool
	arch        string
	mark        string
	serverImage string
	err         error
	skip        string
}

var (
	realOnce sync.Once
	hostEnv  realEnv
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == ReaperCommand {
		os.Exit(RunReaper(os.Stdin))
	}
	if os.Getenv(childEnvVar) != "" {
		os.Exit(runChild())
	}
	code := m.Run()
	if hostEnv.mark != "" {
		cleanAllForProcess()
	}
	os.Exit(code)
}

// setupReal acha o docker, compila e importa as duas imagens.
func setupReal(t *testing.T) *realEnv {
	t.Helper()
	if os.Getenv("RESQUI_TESTE_SERVICOS") != "1" {
		t.Skip("teste com contêiner: ligue com RESQUI_TESTE_SERVICOS=1")
	}
	realOnce.Do(func() {
		name := testEngineName()
		cli, err := exec.LookPath(name)
		if err != nil {
			hostEnv.skip = "sem o CLI do " + name + ": " + err.Error()
			return
		}
		hostEnv.cli = cli
		hostEnv.podman = name == "podman"
		osName, err := dockerCLI(10*time.Second, nil, "version", "--format", "{{.Server.Os}}")
		if err != nil {
			hostEnv.skip = "motor fora do ar: " + err.Error()
			return
		}
		if osName != "linux" {
			hostEnv.skip = "motor de contêineres " + osName
			return
		}
		arch, err := engineArch()
		if err != nil {
			hostEnv.skip = "motor fora do ar: " + err.Error()
			return
		}
		hostEnv.arch = arch
		var b [4]byte
		_, _ = rand.Read(b[:])
		hostEnv.mark = fmt.Sprintf("%d-%s", os.Getpid(), hex.EncodeToString(b[:]))
		hostEnv.serverImage, hostEnv.err = importServer(arch)
	})
	if hostEnv.skip != "" {
		if os.Getenv("RESQUI_TESTE_EXIGIR_CONTEINER") == "1" {
			t.Fatal(hostEnv.skip)
		}
		t.Skip(hostEnv.skip)
	}
	if hostEnv.err != nil {
		t.Fatal(hostEnv.err)
	}
	return &hostEnv
}

// testEngineName escolhe o CLI via RESQUI_TESTE_MOTOR (padrão: docker).
func testEngineName() string {
	if name := os.Getenv("RESQUI_TESTE_MOTOR"); name != "" {
		return name
	}
	return "docker"
}

// engineArch é a arquitetura do servidor: {{.Server.Arch}} no Docker; o
// Podman só tem {{.Server.OsArch}} ("linux/arm64").
func engineArch() (string, error) {
	if !hostEnv.podman {
		return dockerCLI(10*time.Second, nil, "version", "--format", "{{.Server.Arch}}")
	}
	s, err := dockerCLI(10*time.Second, nil, "version", "--format", "{{.Server.OsArch}}")
	if err != nil {
		return "", err
	}
	_, arch, _ := strings.Cut(s, "/")
	return arch, nil
}

// importArgs é o começo do import de uma imagem para a arquitetura arch:
// o podman import não tem --platform, tem --arch.
func importArgs(arch string) []string {
	if hostEnv.podman {
		return []string{"import", "--arch", arch}
	}
	return []string{"import", "--platform", "linux/" + arch}
}

// labelFormat é o rótulo name num --format do ps: no Podman os rótulos
// são um mapa.
func labelFormat(name string) string {
	if hostEnv.podman {
		return `{{index .Labels "` + name + `"}}`
	}
	return `{{.Label "` + name + `"}}`
}

// dockerCLI roda o CLI com o ambiente do teste para acessar o motor local.
func dockerCLI(timeout time.Duration, stdin io.Reader, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, hostEnv.cli, args...)
	cmd.Stdin = stdin
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("docker %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

// buildLinuxBin compila o pacote (relativo à raiz do módulo) para linux.
func buildLinuxBin(arch, pkg string) ([]byte, error) {
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(file), "..", "..", "..", "..")
	dir, err := os.MkdirTemp("", "resqui-teste-servico-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	bin := filepath.Join(dir, "bin")
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags", "-s -w", "-o", bin, filepath.Join(root, pkg))
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+arch)
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("compilar %s: %w\n%s", pkg, err, out)
	}
	return os.ReadFile(bin)
}

// singleBinaryTar é o tar de uma imagem com um binário só, em /<name>.
func singleBinaryTar(name string, content []byte) []byte {
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o555, Size: int64(len(content))})
	tw.Write(content)
	tw.Close()
	return b.Bytes()
}

// importServer compila o servidor de teste e o importa (Go estático,
// sem shell, ENTRYPOINT /servidor).
func importServer(arch string) (string, error) {
	bin, err := buildLinuxBin(arch, "internal/adapter/outbound/containerservice/testdata/servidor")
	if err != nil {
		return "", err
	}
	ref := "resqui-teste-servico:" + hostEnv.mark
	_, err = dockerCLI(2*time.Minute, bytes.NewReader(singleBinaryTar("servidor", bin)), append(importArgs(arch),
		"--change", `ENTRYPOINT ["/servidor"]`,
		"--change", "LABEL dev.resqui.teste=1",
		"--change", "LABEL "+processLabel+"="+hostEnv.mark,
		"-", ref)...)
	return ref, err
}

// cleanAllForProcess apaga os contêineres e as imagens com o rótulo deste
// processo (as construídas pelos testes também o levam, pelas marcas).
func cleanAllForProcess() {
	filter := "label=" + processLabel + "=" + hostEnv.mark
	if ids, _ := dockerCLI(30*time.Second, nil, "ps", "-aq", "--filter", filter); ids != "" {
		dockerCLI(30*time.Second, nil, append([]string{"rm", "-f", "-v"}, strings.Fields(ids)...)...)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		refs, _ := dockerCLI(30*time.Second, nil, "image", "ls", "--filter", filter, "--format", "{{.Repository}}:{{.Tag}}")
		if refs == "" || time.Now().After(deadline) {
			if refs != "" {
				fmt.Fprintln(os.Stderr, "imagens de teste que ficaram:", refs)
			}
			return
		}
		for _, r := range strings.Fields(refs) {
			dockerCLI(30*time.Second, nil, "image", "rm", r)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// realHarness é o gerente com o motor de verdade e o banco falso.
type realHarness struct {
	t     *testing.T
	env   *realEnv
	m     *Manager
	st    *fakeStore
	ports *fakePorts
}

func newRealHarness(t *testing.T) *realHarness {
	t.Helper()
	env := setupReal(t)
	b := &realHarness{t: t, env: env, st: newFakeStore(), ports: &fakePorts{}}
	b.ports.set("col", true)
	cfg := Config{Store: b.st, Ports: b.ports, Locale: i18n.PtBR,
		ExtraLabels: [][2]string{{"dev.resqui.teste", "1"}, {processLabel, env.mark}}}
	if os.Getenv("RESQUI_TESTE_MOTOR") != "" {
		// O gerente acha o motor só por este CLI (com Docker e Podman na
		// máquina, ele preferiria o Docker).
		cfg.Candidates = []string{env.cli}
	}
	b.m = New(cfg)
	t.Cleanup(b.m.Close)
	return b
}

// withT devolve a mesma bancada falando com outro t. Dentro de um t.Run a falha
// tem de ser do subteste: um Fatalf no t do pai, vindo de dentro dele, encerra
// o teste inteiro e esconde os subtestes seguintes ("subtest may have called
// FailNow on a parent test").
func (b *realHarness) withT(t *testing.T) *realHarness {
	c := *b
	c.t = t
	return &c
}

// service grava um serviço ligado, no modo image com o servidor de teste.
func (b *realHarness) service(id string, mutate ...func(*service.MockService)) service.MockService {
	b.t.Helper()
	svc := service.MockService{ID: id, CollectionID: "col", Name: id, Enabled: true, Approved: true, Mode: service.MockServiceModeImage,
		Image: b.env.serverImage, Port: 8080, PathPrefix: "/" + id, ReadyTimeoutSec: 10, MemoryMiB: 256}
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

func (b *realHarness) wait(id, state string, timeout time.Duration) service.ServiceStatus {
	b.t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		st := b.m.Status(id)
		if st.State == state {
			return st
		}
		if time.Now().After(deadline) {
			b.t.Fatalf("o serviço %s ficou em %+v; esperava %s\nconsole:\n%s", id, st, state, b.console(id))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// waitReady espera o ready pelo prazo, e desiste na hora se o serviço
// chegou a um estado de que não sai sozinho (failed, exited): esperar o
// prazo inteiro por um servidor que já morreu só esconde o console.
func (b *realHarness) waitReady(id string, timeout time.Duration) service.ServiceStatus {
	b.t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		st := b.m.Status(id)
		switch st.State {
		case service.ServiceStateReady:
			return st
		case service.ServiceStateFailed, service.ServiceStateExited:
			b.t.Fatalf("o serviço %s ficou em %+v; esperava ready\nconsole:\n%s", id, st, b.console(id))
		}
		if time.Now().After(deadline) {
			b.t.Fatalf("o serviço %s ficou em %+v depois de %v; esperava ready\nconsole:\n%s", id, st, timeout, b.console(id))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (b *realHarness) console(id string) string {
	_, lines, _, _, _, cancel := b.m.Subscribe(id, 0, i18n.PtBR)
	cancel()
	var s strings.Builder
	for _, l := range lines {
		fmt.Fprintf(&s, "[%s] %s\n", l.Src, l.Text)
	}
	return s.String()
}

// request faz um GET pela porta (Connect + o transporte), como o servidor de
// mock faria.
func (b *realHarness) request(id, path string) (int, string) {
	b.t.Helper()
	c, err := b.m.Connect(context.Background(), id)
	if err != nil {
		b.t.Fatalf("Conectar %s: %v\nconsole:\n%s", id, err, b.console(id))
	}
	defer c.Release()
	req, _ := http.NewRequest(http.MethodGet, "http://servico"+path, nil)
	resp, err := c.Transport.RoundTrip(req)
	if err != nil {
		b.t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

// containers lista os contêineres deste processo do serviço id (nome|tipo).
func (b *realHarness) containers(id string) []string {
	out, _ := dockerCLI(10*time.Second, nil, "ps", "-a", "--filter", "label="+processLabel+"="+b.env.mark,
		"--filter", "label=dev.resqui.servico="+id, "--format", `{{.Names}}|`+labelFormat("dev.resqui.kind"))
	if out == "" {
		return nil
	}
	return strings.Fields(out)
}

func (b *realHarness) assertNoContainers(id string, timeout time.Duration) {
	b.t.Helper()
	deadline := time.Now().Add(timeout)
	for len(b.containers(id)) > 0 {
		if time.Now().After(deadline) {
			b.t.Fatalf("ficaram no motor: %v", b.containers(id))
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestContainerStartsAndServesHTTPSSEAndWebSocket(t *testing.T) {
	b := newRealHarness(t)
	b.service("api")
	start := time.Now()
	if status, body := b.request("api", "/ok"); status != 200 || body != "ok" {
		t.Fatalf("/ok = %d %q", status, body)
	}
	st := b.m.Status("api")
	t.Logf("primeiro pedido respondido em %v (ReadyMs %d, motor %s)", time.Since(start).Round(time.Millisecond), st.ReadyMs, st.Engine)
	if time.Since(start) > 2*time.Second && os.Getenv("RESQUI_TESTE_EXIGIR_CONTEINER") == "1" {
		t.Errorf("ligar levou %v; o contrato mede < 2 s", time.Since(start))
	}
	names := b.containers("api")
	if len(names) != 1 {
		t.Fatalf("contêineres do serviço = %v; esperava 1", names)
	}
	// Um único contêiner com --init e porta publicada somente em 127.0.0.1.
	name, kind, _ := strings.Cut(names[0], "|")
	if kind != "service" {
		t.Fatalf("tipo do contêiner = %q, esperava service", kind)
	}
	insp, err := dockerCLI(10*time.Second, nil, "inspect", "--format",
		`{{json .HostConfig.PortBindings}}|{{.HostConfig.Init}}|{{.Config.User}}|{{json .HostConfig.CapDrop}}`, name)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(insp, "|")
	if !strings.Contains(parts[0], `"HostIp":"127.0.0.1"`) {
		t.Errorf("%s não publicou apenas em 127.0.0.1: %s", name, parts[0])
	}
	if parts[1] != "true" {
		t.Errorf("%s sem --init: %s", name, parts[1])
	}
	if parts[2] != "" || (parts[3] != "null" && parts[3] != "[]") {
		t.Errorf("serviço: usuário %q, capacidades cortadas %s", parts[2], parts[3])
	}
	t.Logf("%s (%s): %s", name, kind, insp)

	// SSE: eventos chegam pelo transporte direto em loopback.
	c, err := b.m.Connect(context.Background(), "api")
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodGet, "http://servico/sse?n=3&ms=50", nil)
	resp, err := c.Transport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	events := 0
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		if strings.HasPrefix(sc.Text(), "data: ") {
			events++
		}
	}
	resp.Body.Close()
	c.Release()
	if events != 3 {
		t.Fatalf("SSE: %d eventos", events)
	}

	// WebSocket: o eco do servidor, pelo mesmo transporte.
	c, err = b.m.Connect(context.Background(), "api")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Release()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws://servico/ws", &websocket.DialOptions{HTTPClient: &http.Client{Transport: c.Transport}})
	if err != nil {
		t.Fatalf("WebSocket: %v", err)
	}
	defer ws.CloseNow()
	if err := ws.Write(ctx, websocket.MessageText, []byte("eco")); err != nil {
		t.Fatal(err)
	}
	if _, m, err := ws.Read(ctx); err != nil || string(m) != "eco" {
		t.Fatalf("eco = %q, %v", m, err)
	}
	// A saída do servidor chegou ao console.
	if !strings.Contains(b.console("api"), "[stdout] pedido GET /ok") {
		t.Fatalf("console sem a saída do servidor:\n%s", b.console("api"))
	}
}

func TestContainerSaveReplacesCode(t *testing.T) {
	b := newRealHarness(t)
	svc := b.service("api", func(s *service.MockService) {
		s.Files = []service.ServiceFile{{Path: "velho.txt", Content: "v1"}, {Path: "sub/fica.txt", Content: "a"}}
	})
	if _, body := b.request("api", "/arquivo?p=/app/velho.txt"); body != "v1" {
		t.Fatalf("arquivo = %q", body)
	}
	svc.Files = []service.ServiceFile{{Path: "novo.txt", Content: "v2"}, {Path: "sub/fica.txt", Content: "b"}}
	b.st.put(svc)
	start := time.Now()
	b.m.Saved(context.Background(), svc)
	time.Sleep(20 * time.Millisecond)
	b.wait("api", service.ServiceStateReady, 10*time.Second)
	t.Logf("salvar → pronto em %v", time.Since(start).Round(time.Millisecond))
	if status, body := b.request("api", "/arquivo?p=/app/novo.txt"); status != 200 || body != "v2" {
		t.Fatalf("arquivo novo = %d %q", status, body)
	}
	if status, _ := b.request("api", "/arquivo?p=/app/velho.txt"); status != http.StatusNotFound {
		t.Fatalf("o arquivo apagado ainda está lá (%d)", status)
	}
	if _, body := b.request("api", "/arquivo?p=/app/sub/fica.txt"); body != "b" {
		t.Fatalf("sub/fica.txt = %q", body)
	}
	if names := b.containers("api"); len(names) != 1 {
		t.Fatalf("contêineres após salvar = %v; esperava 1", names)
	}
}

func TestContainerSlowServerWaitsUpTo10s(t *testing.T) {
	b := newRealHarness(t)
	b.service("lento", func(s *service.MockService) { s.Env = []service.ServiceEnv{{Name: "DELAY_MS", Value: "1000"}} })
	start := time.Now()
	if status, _ := b.request("lento", "/ok"); status != 200 {
		t.Fatalf("status %d", status)
	}
	if d := time.Since(start); d < time.Second {
		t.Fatalf("respondeu em %v, antes do atraso", d)
	}
}

func TestContainerIPv6OnlyServerNeverBecomesReady(t *testing.T) {
	b := newRealHarness(t)
	b.service("v6", func(s *service.MockService) {
		s.Command, s.ReadyTimeoutSec = []string{"-escutar", "[::1]:8080"}, 2
	})
	_ = b.m.Start(context.Background(), "v6")
	st := b.wait("v6", service.ServiceStateFailed, 15*time.Second)
	if st.Reason != service.ServiceReasonNotListening {
		t.Fatalf("estado = %+v\n%s", st, b.console("v6"))
	}
	b.assertNoContainers("v6", 5*time.Second)
}

func TestContainerExitWithCode(t *testing.T) {
	b := newRealHarness(t)
	b.service("sai")
	b.request("sai", "/sair?codigo=3")
	st := b.wait("sai", service.ServiceStateExited, 10*time.Second)
	if st.Reason != service.ServiceReasonExit || st.ExitCode == nil || *st.ExitCode != 3 {
		t.Fatalf("estado = %+v", st)
	}
	b.assertNoContainers("sai", 5*time.Second)
}

func TestContainerOOMReportsMemory(t *testing.T) {
	b := newRealHarness(t)
	b.service("oom", func(s *service.MockService) { s.MemoryMiB = 128 })
	c, err := b.m.Connect(context.Background(), "oom")
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodGet, "http://servico/comer", nil)
	if resp, err := c.Transport.RoundTrip(req); err == nil {
		resp.Body.Close()
	}
	c.Release()
	st := b.wait("oom", service.ServiceStateExited, 20*time.Second)
	if st.Reason != service.ServiceReasonMemory {
		t.Fatalf("estado = %+v\n%s", st, b.console("oom"))
	}
}

func TestContainerStopIgnoringTermIsFast(t *testing.T) {
	b := newRealHarness(t)
	b.service("teimoso", func(s *service.MockService) { s.Env = []service.ServiceEnv{{Name: "IGNORE_TERM", Value: "1"}} })
	b.request("teimoso", "/ok")
	_ = b.st.SetServiceEnabled(context.Background(), "teimoso", false)
	start := time.Now()
	if err := b.m.Stop(context.Background(), "teimoso"); err != nil {
		t.Fatal(err)
	}
	d := time.Since(start)
	b.assertNoContainers("teimoso", 2*time.Second)
	t.Logf("parar levou %v", d.Round(time.Millisecond))
	if d > 500*time.Millisecond && os.Getenv("RESQUI_TESTE_EXIGIR_CONTEINER") == "1" {
		t.Errorf("parar levou %v; o contrato pede < 500 ms", d)
	}
}

func TestContainerInitReapsZombies(t *testing.T) {
	b := newRealHarness(t)
	b.service("z")
	if status, body := b.request("z", "/filho-orfao"); status != 200 {
		t.Fatalf("/filho-orfao = %d %q", status, body)
	}
	time.Sleep(700 * time.Millisecond)
	if _, n := b.request("z", "/zumbis"); n != "0" {
		t.Fatalf("zumbis no contêiner com --init: %s", n)
	}
}

func TestContainerEnvDoesNotStayOnDisk(t *testing.T) {
	b := newRealHarness(t)
	b.service("env", func(s *service.MockService) {
		s.Env = []service.ServiceEnv{{Name: "TOKEN_X", Value: "valor-do-teste", Secret: true}}
	})
	if _, v := b.request("env", "/ambiente?nome=TOKEN_X"); v != "valor-do-teste" {
		t.Fatalf("variável no servidor = %q", v)
	}
	if _, v := b.request("env", "/ambiente?nome=HOME"); v != "/tmp" {
		t.Fatalf("HOME = %q", v)
	}
	entries, err := os.ReadDir(b.m.session.envDir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("o diretório dos --env-file tem %d arquivos (%v)", len(entries), err)
	}
}

func TestContainerMissingImageNeedsPull(t *testing.T) {
	b := newRealHarness(t)
	b.service("falta", func(s *service.MockService) { s.Image = "resqui-teste-nao-existe:" + b.env.mark })
	_ = b.m.Start(context.Background(), "falta")
	st := b.wait("falta", service.ServiceStateNeedsImage, 10*time.Second)
	if st.Image != "resqui-teste-nao-existe:"+b.env.mark {
		t.Fatalf("estado = %+v", st)
	}
}

// Usa apenas registros .invalid para garantir que nada externo seja baixado.
func TestContainerBuildsRegularDockerfile(t *testing.T) {
	b := newRealHarness(t)
	b.service("df", func(s *service.MockService) {
		s.Mode, s.Image = service.MockServiceModeDockerfile, ""
		s.BuildNetwork = service.MockServiceNetworkNone
		s.Files = []service.ServiceFile{
			{Path: "Dockerfile", Content: "FROM " + b.env.serverImage + "\nCOPY dado.txt /dado.txt\n"},
			{Path: "dado.txt", Content: "construído"},
		}
	})
	// Durante a construção, requisições recebem 503 na hora.
	_ = b.m.Start(context.Background(), "df")
	b.wait("df", service.ServiceStateReady, 2*time.Minute)
	if _, body := b.request("df", "/arquivo?p=/dado.txt"); body != "construído" {
		t.Fatalf("arquivo da imagem construída = %q\n%s", body, b.console("df"))
	}
	refs, _ := dockerCLI(10*time.Second, nil, "image", "ls", "--filter", "label=dev.resqui.servico=df", "--filter", "label="+processLabel+"="+b.env.mark, "--format", "{{.Repository}}:{{.Tag}}")
	if !strings.HasPrefix(refs, "resqui-svc-") {
		t.Fatalf("imagem construída = %q", refs)
	}
	// Um heredoc, que o construtor embutido entende sem # syntax: o arquivo
	// que ele escreve está na imagem que sobe.
	b.service("heredoc", func(s *service.MockService) {
		s.Mode, s.Image, s.BuildNetwork = service.MockServiceModeDockerfile, "", service.MockServiceNetworkNone
		s.Files = []service.ServiceFile{{Path: "Dockerfile", Content: "FROM " + b.env.serverImage + "\nCOPY <<EOF /heredoc.txt\ndo heredoc\nEOF\n"}}
	})
	_ = b.m.Start(context.Background(), "heredoc")
	b.wait("heredoc", service.ServiceStateReady, 2*time.Minute)
	if _, body := b.request("heredoc", "/arquivo?p=/heredoc.txt"); strings.TrimSpace(body) != "do heredoc" {
		t.Fatalf("arquivo do heredoc = %q\n%s", body, b.console("heredoc"))
	}
	for _, tc := range []struct {
		id, dockerfile, state, reason string
	}{
		{"falha", "FROM " + b.env.serverImage + "\nRUN false\n", service.ServiceStateFailed, service.ServiceReasonBuild},
		// A base que não existe: o construtor tenta baixá-la, e o registro
		// nunca resolve.
		{"base", "FROM registro.invalid/resqui-teste-nao-existe:1\n", service.ServiceStateFailed, service.ServiceReasonBuild},
		// Outro frontend: o construtor tenta buscá-lo, com o mesmo fim.
		{"sintaxe", "# syntax=registro.invalid/resqui-teste-fe:1\nFROM " + b.env.serverImage + "\n", service.ServiceStateFailed, service.ServiceReasonBuild},
		// O ADD de uma URL é buscado pelo construtor mesmo sem internet na
		// construção; o endereço é .invalid.
		{"remoto", "FROM " + b.env.serverImage + "\nADD https://exemplo.invalid/a.txt /a.txt\n", service.ServiceStateFailed, service.ServiceReasonBuild},
	} {
		b.service(tc.id, func(s *service.MockService) {
			s.Mode, s.Image, s.BuildNetwork = service.MockServiceModeDockerfile, "", service.MockServiceNetworkNone
			s.Files = []service.ServiceFile{{Path: "Dockerfile", Content: tc.dockerfile}}
		})
		_ = b.m.Start(context.Background(), tc.id)
		st := b.wait(tc.id, tc.state, 60*time.Second)
		if st.Reason != tc.reason {
			t.Errorf("%s: estado = %+v\n%s", tc.id, st, b.console(tc.id))
		}
		t.Logf("%s: %s", tc.id, statusMessage(st, messageInfo{}, i18n.PtBR))
	}
	// Apagar o serviço apaga as imagens dele (em segundo plano).
	if err := b.m.Delete(context.Background(), "df"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		refs, _ = dockerCLI(10*time.Second, nil, "image", "ls", "--filter", "label=dev.resqui.servico=df", "--filter", "label="+processLabel+"="+b.env.mark, "-q")
		if refs == "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("a imagem do serviço apagado ficou: %s", refs)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func TestContainerServerWritesToCodeDir(t *testing.T) {
	b := newRealHarness(t)
	b.service("grava", func(s *service.MockService) {
		s.Workdir = "/app"
		s.User = "1000:1000"
		s.Files = []service.ServiceFile{{Path: "dados/db.json", Content: "{}"}}
	})
	// O servidor roda mesmo com o Usuário escrito: sem isto, a imagem de
	// teste rodaria como root, que é o dono dos arquivos.
	if _, who := b.request("grava", "/arquivo?p=/proc/self/status"); !strings.Contains(who, "Uid:\t1000\t") {
		t.Fatalf("o servidor não roda com o uid 1000:\n%s", who)
	}
	for _, c := range []struct{ path, value string }{
		{"/app/dados/db.json", "atualizado"},
		{"/app/uploads/novo.txt", "enviado"},
	} {
		if status, body := b.request("grava", "/gravar?p="+c.path+"&v="+c.value); status != 200 {
			t.Fatalf("gravar %s = %d %q\n%s", c.path, status, body, b.console("grava"))
		}
		if _, body := b.request("grava", "/arquivo?p="+c.path); body != c.value {
			t.Errorf("%s = %q, quer %q", c.path, body, c.value)
		}
	}
}

// randomDBID é um DatabaseID novo: os testes nunca tocam nas imagens de um
// banco de verdade nem nas de outro teste.
func randomDBID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func TestContainerOrphanImagesRemovedOnlyForThisDatabase(t *testing.T) {
	b := newRealHarness(t)
	dbID := randomDBID()
	b.m.c.DatabaseID = dbID
	b.service("df", func(s *service.MockService) {
		s.Mode, s.Image, s.BuildNetwork = service.MockServiceModeDockerfile, "", service.MockServiceNetworkNone
		s.Files = []service.ServiceFile{{Path: "Dockerfile", Content: "FROM " + b.env.serverImage + "\nCOPY dado.txt /dado.txt\n"}, {Path: "dado.txt", Content: "x"}}
	})
	_ = b.m.Start(context.Background(), "df")
	b.wait("df", service.ServiceStateReady, 2*time.Minute)
	builtRef, _ := dockerCLI(10*time.Second, nil, "image", "ls", "--filter", "label="+oci.LabelDatabase+"="+dbID,
		"--filter", "label=dev.resqui.servico=df", "--format", "{{.Repository}}:{{.Tag}}")
	if !strings.HasPrefix(builtRef, "resqui-svc-") {
		t.Fatalf("a imagem construída não levou o rótulo do banco: %q", builtRef)
	}
	builtRef = strings.TrimSpace(builtRef)
	b.m.Close()

	// Duas imagens que a limpeza não pode tocar: de outro banco e sem banco,
	// as duas de um serviço que não existe.
	var nb [6]byte
	_, _ = rand.Read(nb[:])
	repo := "resqui-svc-" + hex.EncodeToString(nb[:])
	importImg := func(tag string, labels ...string) {
		t.Helper()
		args := append(importArgs(b.env.arch), "--change", "LABEL dev.resqui.kind=service-image", "--change", "LABEL dev.resqui.servico=sumiu",
			"--change", "LABEL dev.resqui.teste=1", "--change", "LABEL "+processLabel+"="+b.env.mark)
		for _, r := range labels {
			args = append(args, "--change", "LABEL "+r)
		}
		if _, err := dockerCLI(time.Minute, bytes.NewReader(singleBinaryTar("x", []byte(tag))), append(args, "-", repo+":"+tag)...); err != nil {
			t.Fatal(err)
		}
	}
	importImg("outro-banco", oci.LabelDatabase+"="+randomDBID())
	importImg("sem-banco")
	defer dockerCLI(30*time.Second, nil, "image", "rm", repo+":outro-banco", repo+":sem-banco")

	// Sessão nova, mesmo banco: o serviço df sumiu do banco (apagado sem
	// motor); outro serviço sobe e a primeira preparação limpa.
	other := newRealHarness(t)
	other.m.c.DatabaseID = dbID
	other.service("api")
	other.request("api", "/ok")
	deadline := time.Now().Add(30 * time.Second)
	for {
		still, _ := dockerCLI(10*time.Second, nil, "image", "ls", "-q", builtRef)
		if still == "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("a imagem do serviço que sumiu ficou: %s", builtRef)
		}
		time.Sleep(100 * time.Millisecond)
	}
	for _, tag := range []string{"outro-banco", "sem-banco"} {
		if still, _ := dockerCLI(10*time.Second, nil, "image", "ls", "-q", repo+":"+tag); still == "" {
			t.Fatalf("a limpeza apagou a imagem %s", tag)
		}
	}
}

func TestContainerSweepsDeadOrphansAndKeepsLiveOnes(t *testing.T) {
	env := setupReal(t)
	host, _ := os.Hostname()
	// Um pid morto: o de um processo que já saiu.
	dead := exec.Command("true")
	_ = dead.Run()
	create := func(name string, pid int) {
		t.Helper()
		if _, err := dockerCLI(30*time.Second, nil, "create", "--name", name, "--network", "none",
			"--label", "dev.resqui.kind=service", "--label", "dev.resqui.servico=orfao", "--label", "dev.resqui.instancia=0000000000000000",
			"--label", "dev.resqui.host="+host, "--label", "dev.resqui.pid="+strconv.Itoa(pid),
			"--label", "dev.resqui.teste=1", "--label", processLabel+"="+env.mark, env.serverImage); err != nil {
			t.Fatal(err)
		}
	}
	var b [6]byte
	_, _ = rand.Read(b[:])
	orphan := "resqui-svc-" + hex.EncodeToString(b[:])
	_, _ = rand.Read(b[:])
	live := "resqui-svc-" + hex.EncodeToString(b[:])
	create(orphan, dead.ProcessState.Pid())
	create(live, os.Getpid())
	defer dockerCLI(30*time.Second, nil, "rm", "-f", "-v", orphan, live)

	h := newRealHarness(t)
	h.service("api")
	h.request("api", "/ok") // a primeira preparação varre
	exists := func(name string) bool {
		s, _ := dockerCLI(10*time.Second, nil, "ps", "-aq", "--filter", "name=^"+name+"$")
		return s != ""
	}
	if exists(orphan) {
		t.Fatal("o órfão de pid morto ficou")
	}
	if !exists(live) {
		t.Fatal("o contêiner de uma sessão viva foi varrido")
	}
	// Duas instâncias vivas não se varrem.
	other := newRealHarness(t)
	other.service("api2")
	other.request("api2", "/ok")
	if len(h.containers("api")) != 1 {
		t.Fatalf("a segunda instância varreu a primeira: %v", h.containers("api"))
	}
}

// O processo filho do teste de kill -9: sobe um serviço, diz o diretório e
// espera ser morto; o vigia (service-reaper) remove o contêiner no EOF do pipe.
const childEnvVar = "RESQUI_TESTE_SERVICO_FILHO"

func runChild() int {
	var cfg struct{ CLI, Arch, Mark, Image string }
	if err := json.Unmarshal([]byte(os.Getenv(childEnvVar)), &cfg); err != nil {
		fmt.Println("ERRO", err)
		return 1
	}
	hostEnv = realEnv{cli: cfg.CLI, arch: cfg.Arch, mark: cfg.Mark, serverImage: cfg.Image}
	st := newFakeStore()
	ports := &fakePorts{}
	ports.set("col", true)
	st.put(service.MockService{ID: "filho", CollectionID: "col", Name: "filho", Enabled: true, Approved: true, Mode: service.MockServiceModeImage,
		Image: cfg.Image, Port: 8080, PathPrefix: "/", CORS: "resqui", Workdir: "/app", BuildNetwork: "none",
		MemoryMiB: 256, CPUs: 1, ReadyTimeoutSec: 10})
	m := New(Config{Store: st, Ports: ports,
		ExtraLabels: [][2]string{{"dev.resqui.teste", "1"}, {processLabel, cfg.Mark}}})
	c, err := m.Connect(context.Background(), "filho")
	if err != nil {
		fmt.Println("ERRO", err)
		return 1
	}
	c.Release()
	fmt.Println("PRONTO", m.session.root)
	select {}
}

func TestContainerKill9LeavesNothing(t *testing.T) {
	env := setupReal(t)
	cfg, _ := json.Marshal(map[string]string{"CLI": env.cli, "Arch": env.arch, "Mark": env.mark, "Image": env.serverImage})
	child := exec.Command(os.Args[0], "-test.run=^$")
	child.Env = append(os.Environ(), childEnvVar+"="+string(cfg))
	stdout, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	defer child.Process.Kill()
	line, _ := bufio.NewReader(stdout).ReadString('\n')
	ready, root, _ := strings.Cut(strings.TrimSpace(line), " ")
	if strings.Contains(filepath.Base(root), "resqui-servicos-") {
		defer os.RemoveAll(root)
	}
	if ready != "PRONTO" {
		child.Process.Kill()
		child.Wait()
		t.Fatalf("o filho não subiu o serviço: %q", line)
	}
	filter := "label=dev.resqui.servico=filho"
	before, _ := dockerCLI(10*time.Second, nil, "ps", "-q", "--filter", filter, "--filter", "label="+processLabel+"="+env.mark)
	if len(strings.Fields(before)) != 1 {
		t.Fatalf("contêineres do filho antes do kill: %q", before)
	}
	_ = child.Process.Signal(syscall.SIGKILL)
	_ = child.Wait()
	start := time.Now()
	for {
		s, _ := dockerCLI(10*time.Second, nil, "ps", "-aq", "--filter", filter, "--filter", "label="+processLabel+"="+env.mark)
		if s == "" {
			t.Logf("kill -9 no dono → nada no motor em %v", time.Since(start).Round(time.Millisecond))
			return
		}
		if time.Since(start) > 5*time.Second {
			t.Fatalf("ficaram no motor 5 s depois do kill -9: %q", s)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Executa exemplos com imagens oficiais locais (RESQUI_TESTE_PREDEFINICOES=1).
func TestPresetsWithLocalImages(t *testing.T) {
	if os.Getenv("RESQUI_TESTE_PREDEFINICOES") != "1" {
		t.Skip("predefinições com as imagens de verdade: ligue com RESQUI_TESTE_PREDEFINICOES=1")
	}
	b := newRealHarness(t)
	for _, p := range presets() {
		t.Run(p.ID, func(t *testing.T) {
			b := b.withT(t)
			if _, err := dockerCLI(10*time.Second, nil, "image", "inspect", "--format", "{{.Id}}", p.Image); err != nil {
				t.Skipf("a imagem %s não está nesta máquina (nada é baixado)", p.Image)
			}
			b.service(p.ID, func(s *service.MockService) {
				s.Mode, s.Preset, s.Image, s.Port, s.Env, s.MemoryMiB, s.ReadyTimeoutSec, s.Files =
					service.MockServiceModePreset, p.ID, p.Image, p.Port, p.Env, p.MemoryMiB, p.ReadyTimeoutSec, p.Files
			})
			// Cada uma sai do ar no fim: as cinco juntas passam do orçamento de
			// memória (40% da do motor), e a última ficaria em "limit".
			defer func() { _ = b.m.Delete(context.Background(), p.ID) }()
			// Espera o prazo da predefinição antes de pedir (o Go compila na
			// partida em ~12 s com 1 CPU, acima dos 10 s de espera do pedido).
			start := time.Now()
			_ = b.m.Start(context.Background(), p.ID)
			b.waitReady(p.ID, time.Duration(p.ReadyTimeoutSec)*time.Second)
			t.Logf("%s: pronto em %v", p.ID, time.Since(start).Round(time.Millisecond))
			status, body := b.request(p.ID, "/hello")
			t.Logf("%s: /hello = %d %s em %v", p.ID, status, strings.TrimSpace(body), time.Since(start).Round(time.Millisecond))
			if status != 200 || !strings.Contains(body, "hello") {
				t.Fatalf("/hello = %d %q\n%s", status, body, b.console(p.ID))
			}
			c, err := b.m.Connect(context.Background(), p.ID)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Release()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://servico/events", nil)
			resp, err := c.Transport.RoundTrip(req)
			if err != nil {
				t.Fatal(err)
			}
			sc := bufio.NewScanner(resp.Body)
			first := ""
			for sc.Scan() {
				if strings.HasPrefix(sc.Text(), "data: ") {
					first = sc.Text()
					break
				}
			}
			resp.Body.Close()
			if first == "" {
				t.Fatalf("SSE sem evento\n%s", b.console(p.ID))
			}
			if p.ID == service.ServicePresetBun {
				ws, _, err := websocket.Dial(ctx, "ws://servico/ws", &websocket.DialOptions{HTTPClient: &http.Client{Transport: c.Transport}})
				if err != nil {
					t.Fatalf("WebSocket: %v", err)
				}
				defer ws.CloseNow()
				ws.Write(ctx, websocket.MessageText, []byte("eco"))
				if _, m, err := ws.Read(ctx); err != nil || string(m) != "eco" {
					t.Fatalf("eco = %q, %v", m, err)
				}
			}
		})
	}
}

// TestPresetBuildsDependenciesWithoutNetwork passa pelo caminho da
// construção da predefinição (o Dockerfile gerado, FROM pela referência
// local, COPY do manifesto, RUN da instalação) sem rede nenhuma: o Node com
// um package.json sem dependências. A imagem construída leva os rótulos do
// processo e sai no fim.
func TestPresetBuildsDependenciesWithoutNetwork(t *testing.T) {
	if os.Getenv("RESQUI_TESTE_PREDEFINICOES") != "1" {
		t.Skip("predefinições com as imagens de verdade: ligue com RESQUI_TESTE_PREDEFINICOES=1")
	}
	b := newRealHarness(t)
	p, _ := preset(service.ServicePresetNode)
	if _, err := dockerCLI(10*time.Second, nil, "image", "inspect", "--format", "{{.Id}}", p.Image); err != nil {
		t.Skipf("a imagem %s não está nesta máquina (nada é baixado)", p.Image)
	}
	b.service("deps", func(s *service.MockService) {
		s.Mode, s.Preset, s.Image, s.Port, s.Env, s.BuildNetwork = service.MockServiceModePreset, p.ID, p.Image, p.Port, p.Env, service.MockServiceNetworkNone
		s.Files = append([]service.ServiceFile{{Path: "package.json", Content: `{"name":"teste","version":"1.0.0","private":true}`}}, p.Files...)
	})
	start := time.Now()
	_ = b.m.Start(context.Background(), "deps")
	b.wait("deps", service.ServiceStateReady, 5*time.Minute)
	t.Logf("construir as dependências e subir: %v", time.Since(start).Round(time.Millisecond))
	if status, body := b.request("deps", "/hello"); status != 200 || !strings.Contains(body, "hello") {
		t.Fatalf("/hello = %d %q\n%s", status, body, b.console("deps"))
	}
	refs, _ := dockerCLI(10*time.Second, nil, "image", "ls", "--filter", "label=dev.resqui.servico=deps",
		"--filter", "label="+processLabel+"="+b.env.mark, "--format", "{{.Repository}}:{{.Tag}}")
	if !strings.HasPrefix(refs, "resqui-svc-") {
		t.Fatalf("imagem das dependências = %q", refs)
	}
	console := b.console("deps")
	if !strings.Contains(console, "Instalando dependências (package.json)") || !strings.Contains(console, "RUN [\"npm\",\"install\",\"--omit=dev\"]") {
		t.Fatalf("console da construção:\n%s", console)
	}
	// Mudar só o código não reconstrói.
	svc, _ := b.st.GetService(context.Background(), "deps")
	svc.Files[1].Content += "\n// mudou\n"
	b.st.put(svc)
	start = time.Now()
	b.m.Saved(context.Background(), svc)
	b.wait("deps", service.ServiceStateReady, time.Minute)
	t.Logf("salvar só o código: %v", time.Since(start).Round(time.Millisecond))
	if n := strings.Count(b.console("deps"), "Instalando dependências"); n != 1 {
		t.Fatalf("construções = %d", n)
	}
}

// Acessa registros públicos de pacotes; só roda com RESQUI_TESTE_PREDEFINICOES=1.
func TestPresetsWithDependencies(t *testing.T) {
	if os.Getenv("RESQUI_TESTE_PREDEFINICOES") != "1" {
		t.Skip("construção com dependências: ligue com RESQUI_TESTE_PREDEFINICOES=1")
	}
	harness := newRealHarness(t)
	checkLibEcho := func(b *realHarness, sid string) {
		t := b.t
		c, err := b.m.Connect(context.Background(), sid)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Release()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		ws, _, err := websocket.Dial(ctx, "ws://servico/", &websocket.DialOptions{HTTPClient: &http.Client{Transport: c.Transport}})
		if err != nil {
			t.Fatalf("WebSocket da biblioteca: %v\n%s", err, b.console(sid))
		}
		defer ws.CloseNow()
		ws.Write(ctx, websocket.MessageText, []byte("eco"))
		if _, m, err := ws.Read(ctx); err != nil || string(m) != "eco" {
			t.Fatalf("eco = %q, %v", m, err)
		}
	}
	checkHello := func(want string) func(*realHarness, string) {
		return func(b *realHarness, sid string) {
			if status, body := b.request(sid, "/hello"); status != 200 || !strings.Contains(body, want) {
				b.t.Fatalf("/hello = %d %q; queria %q\n%s", status, body, want, b.console(sid))
			}
		}
	}
	const goMod = "module example.com/service\n\ngo 1.22\n\nrequire github.com/rs/zerolog v1.33.0\n"
	const goMain = "package main\n\nimport (\n\t\"encoding/json\"\n\t\"net/http\"\n\t\"os\"\n\n\t\"github.com/rs/zerolog\"\n)\n\nfunc main() {\n\tlog := zerolog.New(zerolog.ConsoleWriter{Out: os.Stderr, NoColor: true}).With().Timestamp().Logger()\n\thttp.HandleFunc(\"/hello\", func(w http.ResponseWriter, r *http.Request) {\n\t\tjson.NewEncoder(w).Encode(map[string]string{\"message\": \"hello\", \"dep\": zerolog.LevelFieldName})\n\t})\n\tlog.Info().Msg(\"listening\")\n\thttp.ListenAndServe(\"0.0.0.0:\"+os.Getenv(\"PORT\"), nil)\n}\n"
	cases := []struct {
		name, id string
		files    []service.ServiceFile
		verify   func(*realHarness, string)
	}{
		{"node", service.ServicePresetNode, []service.ServiceFile{
			{Path: "package.json", Content: `{"name":"teste","private":true,"dependencies":{"ws":"^8"}}`},
			{Path: "server.js", Content: "const { WebSocketServer } = require('ws');\nconst wss = new WebSocketServer({ host: '0.0.0.0', port: Number(process.env.PORT) });\nwss.on('connection', (ws) => ws.on('message', (m) => ws.send(m.toString())));\nconsole.log('ws no ar');\n"},
		}, checkLibEcho},
		{"python", service.ServicePresetPython, []service.ServiceFile{
			{Path: "requirements.txt", Content: "websockets>=12\n"},
			{Path: "server.py", Content: "import asyncio, os\nfrom websockets.asyncio.server import serve\n\nasync def eco(ws):\n    async for m in ws:\n        await ws.send(m)\n\nasync def main():\n    async with serve(eco, '0.0.0.0', int(os.environ['PORT'])):\n        print('ws no ar', flush=True)\n        await asyncio.get_running_loop().create_future()\n\nasyncio.run(main())\n"},
		}, checkLibEcho},
		{"bun", service.ServicePresetBun, []service.ServiceFile{
			{Path: "package.json", Content: `{"name":"teste","private":true,"dependencies":{"ms":"2.1.3"}}`},
			{Path: "server.ts", Content: "import ms from \"ms\";\n\nBun.serve({\n  hostname: \"0.0.0.0\",\n  port: Number(process.env.PORT),\n  fetch() {\n    return Response.json({ message: \"hello\", dep: ms(60000) });\n  },\n});\nconsole.log(\"bun no ar\");\n"},
		}, checkHello(`"dep":"1m"`)},
		{"go", service.ServicePresetGo, []service.ServiceFile{
			{Path: "go.mod", Content: goMod},
			{Path: "main.go", Content: goMain},
		}, checkHello(`"dep":"level"`)},
		// O go.sum que a pessoa colou, só com as somas da dependência direta:
		// ele cobre, na pasta do código, o go.sum completo que a construção
		// gravou na imagem, e o servidor tem de completar as somas das
		// indiretas sem rede, pelo cache de módulos.
		{"go-soma-parcial", service.ServicePresetGo, []service.ServiceFile{
			{Path: "go.mod", Content: goMod},
			{Path: "go.sum", Content: "github.com/rs/zerolog v1.33.0 h1:1cU2KZkvPxNyfgEmhHAz/1A9Bz+llsdYzklWFzgp0r8=\ngithub.com/rs/zerolog v1.33.0/go.mod h1:/7mN4D5sKwJLZQ2b/znpjC3/GQWY/xaDXUM0kKWRHss=\n"},
			{Path: "main.go", Content: goMain},
		}, checkHello(`"dep":"level"`)},
	}
	for _, tc := range cases {
		p, _ := preset(tc.id)
		t.Run(tc.name, func(t *testing.T) {
			b := harness.withT(t)
			if _, err := dockerCLI(10*time.Second, nil, "image", "inspect", "--format", "{{.Id}}", p.Image); err != nil {
				t.Skipf("a imagem %s não está nesta máquina (nada é baixado)", p.Image)
			}
			for _, netMode := range []string{service.MockServiceNetworkInternet, service.MockServiceNetworkNone} {
				sid := tc.name + "-" + netMode
				b.service(sid, func(s *service.MockService) {
					s.Mode, s.Preset, s.Image, s.Port, s.Env, s.ReadyTimeoutSec, s.Files, s.BuildNetwork =
						service.MockServiceModePreset, tc.id, p.Image, p.Port, p.Env, max(60, p.ReadyTimeoutSec), tc.files, netMode
					s.MemoryMiB = p.MemoryMiB
				})
				// Cada um sai do ar no fim: juntos passam do orçamento de memória.
				defer func() { _ = b.m.Delete(context.Background(), sid) }()
				start := time.Now()
				_ = b.m.Start(context.Background(), sid)
				if netMode == service.MockServiceNetworkNone {
					st := b.wait(sid, service.ServiceStateFailed, 5*time.Minute)
					if st.Reason != service.ServiceReasonBuild {
						t.Fatalf("sem internet na construção: %+v", st)
					}
					continue
				}
				b.waitReady(sid, 10*time.Minute)
				t.Logf("%s: construir e subir em %v", sid, time.Since(start).Round(time.Millisecond))
				tc.verify(b, sid)
				// Fora do ar antes do caso sem internet, que só constrói.
				_ = b.m.Delete(context.Background(), sid)
			}
		})
	}
}
