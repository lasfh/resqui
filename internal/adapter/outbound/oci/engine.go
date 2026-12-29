package oci

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/lasfh/resqui/internal/domain/mock"
)

// Engine representa um CLI de contêiner encontrado com endpoint local resolvido
// e servidor respondendo. Todo comando roda com ambiente isolado (env).
type Engine struct {
	CLI         string
	DisplayName string // caminho sem links simbólicos, exibido na tela
	// Kind é mock.MockEngineDocker ou Podman, detectado via --version (não pelo nome).
	Kind string
	// Endpoint é o endereço resolvido uma vez; vazio indica Podman local sem serviço.
	Endpoint string
	// Os, Arch e Version vêm do servidor (daemon/VM), não do host do Resqui.
	Os, Arch, Version string
	MemTotal          int64 // bytes; 0 se indisponível

	env     []string
	timeout time.Duration
}

// Discovery configura a descoberta do motor.
type Discovery struct {
	Env        []string // os.Environ(); só HOME e vars de daemon são lidas na resolução do endpoint
	ConfigDir  string   // DOCKER_CONFIG/auth privado e vazio do Resqui
	Timeout    time.Duration
	Candidates []string // substitui caminhos fixos e PATH (usado em testes)
}

// Find acha o motor: os CLIs em caminhos fixos e depois no PATH (o Docker
// antes do Podman), o tipo pela saída de --version, o endpoint, a versão e a
// memória do servidor. O erro é sempre uma *Failure, já classificada.
//
// Com Docker e Podman instalados, se o Docker não está instalado direito ou
// não está rodando, tenta o Podman; se nenhum serve, o motivo é o do
// primeiro — o que a pessoa mais provavelmente quis usar.
func Find(ctx context.Context, d Discovery) (*Engine, error) {
	env := envList(d.Env)
	if d.Timeout <= 0 {
		d.Timeout = ShortTimeout
	}
	clis := d.Candidates
	if clis == nil {
		clis = systemCandidates(env)
	}
	var first *Failure
	seen := map[string]bool{}
	for _, cli := range clis {
		// O mesmo executável do mesmo motor por dois caminhos (o docker que
		// é um link para o podman, e o podman) é tentado uma vez só.
		kind := identify(ctx, cli, env)
		key := resolveSymlinks(cli) + "|" + kind
		if kind == "" || seen[key] {
			continue
		}
		seen[key] = true
		eng, f, tryNext := prepare(ctx, cli, kind, env, d)
		if f == nil {
			return eng, nil
		}
		if first == nil {
			first = f
		}
		if !tryNext {
			break
		}
	}
	if first != nil {
		return nil, first
	}
	return nil, NewFailure(mock.MockIsolationReasonNoEngine, "", "")
}

// systemCandidates verifica caminhos fixos antes do PATH porque apps GUI
// no macOS não herdam /usr/local/bin nem ~/.docker/bin.
func systemCandidates(env envList) []string {
	var out []string
	for _, name := range []string{"docker", "podman"} {
		if c := findCLI(name, env); c != "" {
			out = append(out, c)
		}
	}
	return out
}

func findCLI(name string, env envList) string {
	for _, p := range fixedPaths(name, env) {
		if isExecutable(p) {
			return p
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		if abs, err := filepath.Abs(p); err == nil {
			return abs
		}
	}
	return ""
}

// fixedPaths lista locais conhecidos de instalação do CLI por SO.
func fixedPaths(name string, env envList) []string {
	home := env.home()
	switch runtime.GOOS {
	case "darwin":
		if name == "docker" {
			return []string{
				filepath.Join(home, ".docker", "bin", "docker"),
				"/usr/local/bin/docker",
				"/Applications/Docker.app/Contents/Resources/bin/docker",
				"/opt/homebrew/bin/docker",
				filepath.Join(home, ".orbstack", "bin", "docker"),
				filepath.Join(home, ".rd", "bin", "docker"),
			}
		}
		return []string{"/opt/podman/bin/podman", "/opt/homebrew/bin/podman", "/usr/local/bin/podman", filepath.Join(home, ".local", "bin", "podman")}
	case "windows":
		pf, _ := env.get("ProgramFiles")
		if pf == "" {
			pf = `C:\Program Files`
		}
		local, _ := env.get("LOCALAPPDATA")
		if name == "docker" {
			out := []string{filepath.Join(pf, "Docker", "Docker", "resources", "bin", "docker.exe")}
			if local != "" {
				out = append(out, filepath.Join(local, "Programs", "DockerDesktop", "resources", "bin", "docker.exe"))
			}
			return out
		}
		return []string{filepath.Join(pf, "RedHat", "Podman", "podman.exe")}
	default:
		return []string{"/usr/bin/" + name, "/usr/local/bin/" + name}
	}
}

func isExecutable(p string) bool {
	st, err := os.Stat(p)
	if err != nil || st.IsDir() {
		return false
	}
	return runtime.GOOS == "windows" || st.Mode().Perm()&0o111 != 0
}

func resolveSymlinks(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// identify detecta o motor pela saída de --version (Docker escreve
// "Docker version ..."; Podman escreve "<argv0> version ..." em minúsculas,
// inclusive quando invocado via symlink "docker").
func identify(ctx context.Context, cli string, env envList) string {
	output, err := execCLI(ctx, cli, baseEnv(cli, env), identifyTimeout, nil, "--version")
	if err != nil {
		return ""
	}
	return kindFromVersion(output)
}

// kindFromVersion é o motor pela saída de --version (ver identify).
func kindFromVersion(output string) string {
	text := firstLine(output)
	if strings.HasPrefix(text, "Docker version ") {
		return mock.MockEngineDocker
	}
	name, rest, ok := strings.Cut(text, " ")
	if !ok || !strings.HasPrefix(rest, "version ") {
		return ""
	}
	switch strings.TrimSuffix(name, ".exe") {
	case "podman", "podman-remote", "docker":
		return mock.MockEnginePodman
	}
	return ""
}

// prepare resolve o endpoint, monta o ambiente do CLI e pergunta ao
// servidor quem ele é. tryNext diz que vale tentar o CLI seguinte: o motor
// está parado, ou nem se soube para onde este CLI falaria (o endpoint não
// resolveu — um CLI que não é o que diz ser, ou a configuração dele
// quebrada). Uma recusa do motor que respondeu não passa ao seguinte: a
// pessoa escolheu esse motor, e ele está no ar.
func prepare(ctx context.Context, cli, kind string, env envList, d Discovery) (_ *Engine, _ *Failure, tryNext bool) {
	eng := &Engine{CLI: cli, DisplayName: resolveSymlinks(cli), Kind: kind, timeout: d.Timeout}
	fail := func(f *Failure) (*Engine, *Failure, bool) {
		f.Engine, f.CLI = kind, eng.DisplayName
		return nil, f, f.Reason == mock.MockIsolationReasonEngineDown
	}
	if kind == mock.MockEngineDocker && d.ConfigDir == "" {
		// DOCKER_CONFIG vazio é o mesmo que não o pôr: o CLI leria o
		// config.json da pessoa, com os proxies. Sem o diretório, não roda.
		return fail(NewFailure(mock.MockIsolationReasonEngineError, kind, "DOCKER_CONFIG"))
	}
	if kind == mock.MockEnginePodman && d.ConfigDir != "" {
		// Garante authfile vazio e privado para impedir que o Podman leia
		// credenciais de ~/.config/containers/auth.json ou ~/.docker/config.json.
		authFile := filepath.Join(d.ConfigDir, "auth.json")
		if err := os.WriteFile(authFile, []byte(`{"auths":{}}`+"\n"), 0o600); err != nil {
			return fail(NewFailure(mock.MockIsolationReasonEngineError, kind, "REGISTRY_AUTH_FILE"))
		}
	}
	endpoint, identity, f := eng.resolveEndpoint(ctx, env)
	if f != nil {
		_, _, _ = fail(f)
		return nil, f, f.Reason == mock.MockIsolationReasonEngineDown || f.Reason == mock.MockIsolationReasonEngineError
	}
	if endpoint != "" {
		if local, host := EndpointLocal(endpoint); !local {
			return fail(NewFailure(mock.MockIsolationReasonRemote, kind, host))
		}
	}
	eng.Endpoint = endpoint
	eng.env = cliEnv(kind, cli, endpoint, identity, d.ConfigDir, env)
	if f := eng.queryServer(ctx); f != nil {
		return fail(f)
	}
	if eng.Os != "linux" {
		return fail(NewFailure(mock.MockIsolationReasonOS, kind, eng.Os))
	}
	return eng, nil, false
}

// resolveEndpoint lê o endpoint efetivo do daemon com o ambiente do usuário
// filtrado (único comando que lê ~/.docker). Depois fixa DOCKER_HOST e isola a config.
func (e *Engine) resolveEndpoint(ctx context.Context, env envList) (endpoint, identity string, f *Failure) {
	if e.Kind == mock.MockEnginePodman {
		return e.resolvePodmanEndpoint(ctx, env)
	}
	filtered := env.filter(append([]string{"HOME", "DOCKER_CONFIG", "DOCKER_HOST", "DOCKER_CONTEXT"}, windowsEnvVars...)...)
	output, cliErr := execCLI(ctx, e.CLI, filtered, e.timeout, nil, "context", "inspect", "--format", "{{.Endpoints.docker.Host}}")
	if cliErr != nil {
		return "", "", cliFailure(e.Kind, cliErr)
	}
	endpoint = firstLine(output)
	if endpoint == "" {
		return "", "", NewFailure(mock.MockIsolationReasonEngineError, e.Kind, "docker context inspect")
	}
	return endpoint, "", nil
}

// resolvePodmanEndpoint lê CONTAINER_HOST ou a conexão padrão/selecionada
// via `system connection list`; vazio usa o Podman local.
func (e *Engine) resolvePodmanEndpoint(ctx context.Context, env envList) (endpoint, identity string, f *Failure) {
	if v, _ := env.get("CONTAINER_HOST"); v != "" {
		key, _ := env.get("CONTAINER_SSHKEY")
		return v, key, nil
	}
	filtered := env.filter(append([]string{"HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_RUNTIME_DIR", "TMPDIR", "CONTAINER_CONNECTION"}, windowsEnvVars...)...)
	output, cliErr := execCLI(ctx, e.CLI, filtered, e.timeout, nil, "system", "connection", "list", "--format", "{{.Name}}|{{.URI}}|{{.Default}}|{{.Identity}}")
	if cliErr != nil {
		return "", "", cliFailure(e.Kind, cliErr)
	}
	selected, _ := env.get("CONTAINER_CONNECTION")
	for line := range strings.Lines(output) {
		c := strings.Split(strings.TrimSpace(line), "|")
		if len(c) != 4 {
			continue
		}
		if (selected != "" && c[0] == selected) || (selected == "" && c[2] == "true") {
			return c[1], c[3], nil
		}
	}
	if selected != "" {
		return "", "", NewFailure(mock.MockIsolationReasonEngineError, e.Kind, "CONTAINER_CONNECTION="+selected)
	}
	return "", "", nil
}

// EndpointLocal permite apenas unix://, npipe:// local (//./pipe/…) e tcp:// ou
// ssh:// em loopback (127.0.0.0/8, ::1, localhost), impedindo envio de código e
// headers para outra máquina.
func EndpointLocal(endpoint string) (local bool, host string) {
	u, err := url.Parse(endpoint)
	if err != nil {
		if i := strings.LastIndex(endpoint, "@"); i >= 0 {
			endpoint = endpoint[i+1:]
		}
		return false, endpoint
	}
	switch u.Scheme {
	case "unix":
		return true, ""
	case "npipe":
		// Apenas "//./pipe/..." é local; outro servidor abriria pipe remoto via SMB.
		if (u.Host == "" && strings.HasPrefix(u.Path, "//./pipe/")) || (u.Host == "." && strings.HasPrefix(u.Path, "/pipe/")) {
			return true, ""
		}
		if u.Host != "" {
			return false, u.Host
		}
		server, _, _ := strings.Cut(strings.TrimLeft(u.Path, "/"), "/")
		return false, server
	case "tcp", "ssh":
		h := u.Hostname()
		if h == "localhost" {
			return true, ""
		}
		if ip := net.ParseIP(h); ip != nil && ip.IsLoopback() {
			return true, ""
		}
	}
	return false, u.Host
}

// windowsEnvVars são variáveis mínimas que o docker.exe precisa no Windows.
var windowsEnvVars = func() []string {
	if runtime.GOOS == "windows" {
		return []string{"USERPROFILE", "SystemRoot", "LOCALAPPDATA", "APPDATA"}
	}
	return nil
}()

// baseEnv é o mínimo de qualquer comando: HOME, um PATH fixo de
// sistema com a pasta do CLI (o herdado pode ser o de GUI, ou ter qualquer
// coisa) e, no Windows, o que o sistema precisa.
func baseEnv(cli string, env envList) []string {
	filtered := env.filter(append([]string{"HOME"}, windowsEnvVars...)...)
	return append(filtered, "PATH="+fixedPATH(cli, env))
}

func fixedPATH(cli string, env envList) string {
	dir := filepath.Dir(cli)
	if runtime.GOOS == "windows" {
		root, _ := env.get("SystemRoot")
		if root == "" {
			root = `C:\Windows`
		}
		return dir + ";" + filepath.Join(root, "System32") + ";" + root
	}
	return dir + ":/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
}

// cliEnv monta o ambiente isolado do CLI após resolver o endpoint, sem
// tokens, chaves de API nem proxies do host. DOCKER_CONFIG/REGISTRY_AUTH_FILE
// privados impedem o CLI de ler config.json/auth.json da pessoa.
func cliEnv(kind, cli, endpoint, identity, configDir string, env envList) []string {
	out := baseEnv(cli, env)
	if kind == mock.MockEnginePodman {
		// Sem root, o socket, a configuração e o armazenamento vêm das
		// variáveis XDG e de TMPDIR (ex.: podman machine no macOS).
		out = append(out, env.filter("XDG_RUNTIME_DIR", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "TMPDIR")...)
		if configDir != "" {
			out = append(out, "REGISTRY_AUTH_FILE="+filepath.Join(configDir, "auth.json"))
		}
		if endpoint != "" {
			out = append(out, "CONTAINER_HOST="+endpoint)
		}
		if identity != "" {
			out = append(out, "CONTAINER_SSHKEY="+identity)
		}
		return out
	}
	return append(out, "DOCKER_HOST="+endpoint, "DOCKER_CONFIG="+configDir)
}

// queryServer lê SO, arquitetura, versão e memória do daemon/VM. No
// Docker a arquitetura vem de `version` (arm64, padrão Go) e não de `info`;
// no Podman tudo vem de `info`.
func (e *Engine) queryServer(ctx context.Context) *Failure {
	if e.Kind == mock.MockEnginePodman {
		output, cliErr := e.run(ctx, nil, "info", "--format", "{{.Host.OS}}|{{.Host.Arch}}|{{.Version.Version}}|{{.Host.MemTotal}}")
		if cliErr != nil {
			return cliFailure(e.Kind, cliErr)
		}
		c := strings.Split(firstLine(output), "|")
		if len(c) != 4 {
			return NewFailure(mock.MockIsolationReasonEngineError, e.Kind, output)
		}
		e.Os, e.Arch, e.Version = c[0], normalizeArch(c[1]), c[2]
		e.MemTotal, _ = strconv.ParseInt(c[3], 10, 64)
		return nil
	}
	output, cliErr := e.run(ctx, nil, "version", "--format", "{{.Server.Os}}|{{.Server.Arch}}|{{.Server.Version}}")
	if cliErr != nil {
		return cliFailure(e.Kind, cliErr)
	}
	c := strings.Split(firstLine(output), "|")
	if len(c) != 3 {
		return NewFailure(mock.MockIsolationReasonEngineError, e.Kind, output)
	}
	e.Os, e.Arch, e.Version = c[0], normalizeArch(c[1]), c[2]
	output, cliErr = e.run(ctx, nil, "info", "--format", "{{.MemTotal}}")
	if cliErr != nil {
		return cliFailure(e.Kind, cliErr)
	}
	e.MemTotal, _ = strconv.ParseInt(firstLine(output), 10, 64)
	return nil
}

// Command monta um *exec.Cmd de longa duração (ex.: start -a, build, pull)
// com o ambiente isolado do CLI.
func (e *Engine) Command(args ...string) *exec.Cmd {
	cmd := exec.Command(e.CLI, args...)
	cmd.Env = append([]string(nil), e.env...)
	cmd.Dir = os.TempDir()
	configureCLI(cmd)
	return cmd
}

// run roda um comando curto do motor com o prazo do motor.
func (e *Engine) run(ctx context.Context, stdin io.Reader, args ...string) (string, *cliError) {
	return execCLI(ctx, e.CLI, e.env, e.timeout, stdin, args...)
}

// cliError é um comando do motor que não deu certo: a saída, o código e se
// foi o prazo do Resqui que o cortou.
type cliError struct {
	command  string
	exitCode int
	timedOut bool
	stderr   string
	err      error
}

func (e *cliError) Error() string {
	return e.command + ": " + e.err.Error() + ": " + firstLine(e.stderr)
}

// execCLI roda um comando curto do CLI com prazo, ambiente e saída
// limitados. O WaitDelay segura o caso de um filho do CLI que herdou os
// pipes e não sai depois do kill: o Resqui não fica esperando por ele.
func execCLI(ctx context.Context, cli string, env []string, timeout time.Duration, stdin io.Reader, args ...string) (string, *cliError) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, cli, args...)
	cmd.Env = env
	cmd.Dir = os.TempDir()
	cmd.Stdin = stdin
	cmd.WaitDelay = time.Second
	stdout := &limitedBuffer{max: maxCLIOutput}
	stderr := &limitedBuffer{max: maxCLIErrorOutput}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	configureCLI(cmd)
	if err := cmd.Run(); err != nil {
		cliErr := &cliError{command: strings.Join(args[:min(len(args), 2)], " "), exitCode: -1, stderr: stderr.String(), err: err}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			cliErr.exitCode = exitErr.ExitCode()
		}
		cliErr.timedOut = ctx.Err() != nil
		return "", cliErr
	}
	return stdout.String(), nil
}

// cliFailure classifica a falha pelo timeout ou pelo stderr (permission denied,
// conexão recusada/socket ausente -> motor parado; demais -> recusa do motor).
func cliFailure(kind string, cliErr *cliError) *Failure {
	if cliErr.timedOut {
		return NewFailure(mock.MockIsolationReasonEngineSlow, kind, cliErr.command)
	}
	if reason := reasonFromStderr(cliErr.stderr); reason != "" {
		return NewFailure(reason, kind, cliErr.stderr)
	}
	detail := cliErr.stderr
	if strings.TrimSpace(detail) == "" {
		detail = cliErr.command + ": " + cliErr.err.Error()
	}
	return NewFailure(mock.MockIsolationReasonEngineError, kind, detail)
}

// normalizeArch converte nomes do kernel/daemon (x86_64, aarch64) para
// o vocabulário do Go usado na seleção do artefato e no --platform.
func normalizeArch(arch string) string {
	switch arch {
	case "x86_64":
		return "amd64"
	case "aarch64":
		return "arm64"
	default:
		return arch
	}
}

// withCLI preenche o caminho exibido do CLI na falha antes de devolvê-la.
func (e *Engine) withCLI(f *Failure) *Failure {
	if f != nil && f.CLI == "" {
		f.CLI = e.DisplayName
	}
	return f
}

// CheckDaemon verifica, sem alterar campos de Engine, se o servidor do
// motor continua acessível após a falha de um comando longo (build ou pull),
// evitando confundir erros de passos RUN ou de registros com queda do daemon.
func (e *Engine) CheckDaemon(ctx context.Context) *Failure {
	sctx, cancel := context.WithTimeout(ctx, ShortTimeout)
	defer cancel()
	args := []string{"version", "--format", "{{.Server.Os}}"}
	if e.Kind == mock.MockEnginePodman {
		args = []string{"info", "--format", "{{.Host.OS}}"}
	}
	if _, cliErr := execCLI(sctx, e.CLI, e.env, ShortTimeout, nil, args...); cliErr != nil {
		return e.withCLI(cliFailure(e.Kind, cliErr))
	}
	return nil
}

// reasonFromStderr reconhece, na saída de erro do CLI, o motor parado e a
// falta de permissão.
func reasonFromStderr(stderr string) string {
	s := strings.ToLower(stderr)
	switch {
	case strings.Contains(s, "permission denied"):
		return mock.MockIsolationReasonPermission
	case strings.Contains(s, "failed to connect"), strings.Contains(s, "connection refused"),
		strings.Contains(s, "cannot connect"), strings.Contains(s, "unable to connect"),
		strings.Contains(s, "is the docker daemon running"), strings.Contains(s, "error during connect"),
		strings.Contains(s, "no such file or directory"):
		return mock.MockIsolationReasonEngineDown
	}
	return ""
}

// firstLine é a primeira linha não vazia de s, sem os espaços das
// pontas.
func firstLine(s string) string {
	for line := range strings.Lines(s) {
		if t := strings.TrimSpace(line); t != "" {
			return t
		}
	}
	return ""
}

// envList é uma lista "NOME=valor", como os.Environ().
type envList []string

// get é o valor de name (o último, como o os/exec faria). No Windows o nome
// não distingue maiúsculas.
func (a envList) get(name string) (string, bool) {
	for i := len(a) - 1; i >= 0; i-- {
		k, v, ok := strings.Cut(a[i], "=")
		if !ok {
			continue
		}
		if k == name || (runtime.GOOS == "windows" && strings.EqualFold(k, name)) {
			return v, true
		}
	}
	return "", false
}

// filter devolve só as variáveis nomeadas que existem.
func (a envList) filter(names ...string) []string {
	var out []string
	for _, n := range names {
		if v, ok := a.get(n); ok {
			out = append(out, n+"="+v)
		}
	}
	return out
}

// home é o HOME da pessoa (USERPROFILE no Windows).
func (a envList) home() string {
	for _, n := range []string{"HOME", "USERPROFILE"} {
		if v, ok := a.get(n); ok && v != "" {
			return v
		}
	}
	home, _ := os.UserHomeDir()
	return home
}

// limitedBuffer guarda até max bytes do que recebe e descarta o resto, sem
// devolver erro: o CLI não recebe EPIPE por falar demais.
type limitedBuffer struct {
	max int
	buf bytes.Buffer
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if rem := l.max - l.buf.Len(); rem > 0 {
		l.buf.Write(p[:min(len(p), rem)])
	}
	return len(p), nil
}

func (l *limitedBuffer) String() string { return l.buf.String() }
