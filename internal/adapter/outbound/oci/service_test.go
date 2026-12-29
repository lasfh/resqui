package oci

import (
	"archive/tar"
	"bytes"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/service"
)

var (
	docker = &Engine{Kind: mock.MockEngineDocker, Arch: "arm64"}
	podman = &Engine{Kind: mock.MockEnginePodman, Arch: "amd64"}
)

func testLabels() Labels {
	return Labels{Instance: "inst", Host: "maquina", PID: 42, ServiceID: "svc1", Extra: [][2]string{{"dev.resqui.teste", "1"}}}
}

// O serviço, flag por flag, com os opcionais.
func TestServiceArgs(t *testing.T) {
	s := ServiceSpec{Image: "sha256:img", Name: "resqui-svc-0123456789ab", Port: 8080,
		User: "1000:1000", Workdir: "/app", EnvFile: "/priv/resqui-env-1", Command: []string{"node", "server.js"},
		MemoryMiB: 512, CPUs: 1, Labels: testLabels()}
	base := "create --rm --init --pull=never " +
		"-p 127.0.0.1::8080 " +
		"--tmpfs /tmp:rw,exec,nosuid,nodev,size=256m,mode=1777 " +
		"--memory 512m --memory-swap 512m --cpus 1 --pids-limit 256 " +
		"--ulimit core=0 --ulimit nofile=4096:4096 --log-driver none --user 1000:1000 "
	labels := "--name resqui-svc-0123456789ab --label dev.resqui.kind=service --label dev.resqui.servico=svc1 " +
		"--label dev.resqui.instancia=inst --label dev.resqui.host=maquina --label dev.resqui.pid=42 --label dev.resqui.teste=1 "
	want := base + "--workdir /app --env-file /priv/resqui-env-1 " + labels + "sha256:img node server.js"
	if got := strings.Join(docker.ServiceArgs(s), " "); got != want {
		t.Errorf("docker:\n%s\nquer\n%s", got, want)
	}
	// A entrada trocada leva o primeiro item do comando; o Podman, o
	// --http-proxy=false.
	s.OverrideEntrypoint, s.Command = true, []string{"/srv/bin", "-flag", "x"}
	want = base + "--workdir /app --env-file /priv/resqui-env-1 " + labels + "--entrypoint /srv/bin --http-proxy=false sha256:img -flag x"
	if got := strings.Join(podman.ServiceArgs(s), " "); got != want {
		t.Errorf("podman:\n%s\nquer\n%s", got, want)
	}
	// Sem pasta, sem comando: o CMD da imagem.
	s.Workdir, s.Command, s.OverrideEntrypoint = "", nil, true
	want = base + "--env-file /priv/resqui-env-1 " + labels + "sha256:img"
	if got := strings.Join(docker.ServiceArgs(s), " "); got != want {
		t.Errorf("sem pasta:\n%s\nquer\n%s", got, want)
	}
	// Sem usuário escrito, nenhum --user: vale o da imagem.
	s.User = ""
	want = strings.Replace(want, "--user 1000:1000 ", "", 1)
	if got := strings.Join(docker.ServiceArgs(s), " "); got != want {
		t.Errorf("sem usuário:\n%s\nquer\n%s", got, want)
	}
}

// Os tetos que a pessoa ajusta não viram "sem limite" por um zero, e o
// usuário escrito passa como veio (o modelo já o validou).
func TestServiceArgsLimitsAndUser(t *testing.T) {
	flagValue := func(args []string, flag string) string {
		i := slices.Index(args, flag)
		if i < 0 || i+1 >= len(args) {
			return ""
		}
		return args[i+1]
	}
	cases := []struct {
		mem               int
		cpus              float64
		user              string
		wMem, wCPU, wUser string
	}{
		{0, 0, "", "512m", "1", ""},
		{-5, -1, "0", "512m", "1", "0"},
		{1, math.NaN(), "70:70", "128m", "1", "70:70"},
		{1 << 30, math.Inf(1), "0:0", "4096m", "4", "0:0"},
		{1024, 0.25, "1000:1000", "1024m", "0.25", "1000:1000"},
	}
	for _, c := range cases {
		args := docker.ServiceArgs(ServiceSpec{Image: "i", Port: 8080, MemoryMiB: c.mem, CPUs: c.cpus, User: c.user})
		if flagValue(args, "--memory") != c.wMem || flagValue(args, "--memory-swap") != c.wMem || flagValue(args, "--cpus") != c.wCPU || flagValue(args, "--user") != c.wUser {
			t.Errorf("%+v: memória %s, cpus %s, usuário %s", c, flagValue(args, "--memory"), flagValue(args, "--cpus"), flagValue(args, "--user"))
		}
	}
}

func TestServiceArgsTmpfsScalesWithMemory(t *testing.T) {
	t.Parallel()
	cases := []struct {
		memoryMiB int
		wantSize  string
	}{
		{0, "size=256m"},
		{256, "size=256m"},
		{512, "size=256m"},
		{1024, "size=512m"},
		{2048, "size=1024m"},
		{4096, "size=1024m"},
	}
	for _, c := range cases {
		t.Run(c.wantSize, func(t *testing.T) {
			t.Parallel()
			args := docker.ServiceArgs(ServiceSpec{Image: "i", Port: 8080, MemoryMiB: c.memoryMiB})
			i := slices.Index(args, "--tmpfs")
			if i < 0 || i+1 >= len(args) {
				t.Fatalf("--tmpfs ausente em %v", args)
			}
			want := "/tmp:rw,exec,nosuid,nodev," + c.wantSize + ",mode=1777"
			if args[i+1] != want {
				t.Errorf("memory=%d: --tmpfs = %q, quer %q", c.memoryMiB, args[i+1], want)
			}
		})
	}
}

func TestNewServiceContainerName(t *testing.T) {
	s := NewServiceContainerName()
	if !strings.HasPrefix(s, ServiceContainerPrefix) || len(s) != len(ServiceContainerPrefix)+12 {
		t.Errorf("NewServiceContainerName = %q", s)
	}
	if other := NewServiceContainerName(); other == s {
		t.Error("o nome não é ao acaso")
	}
}

// flagsWithValue são as flags do create/build que tomam o argumento
// seguinte como valor (como o pflag do CLI faz, mesmo que ele comece com -).
var flagsWithValue = map[string]bool{"--network": true, "-p": true, "--user": true, "--tmpfs": true, "--memory": true, "--memory-swap": true, "--cpus": true,
	"--pids-limit": true, "--ulimit": true, "--log-driver": true, "--workdir": true, "--env-file": true, "--name": true,
	"--label": true, "--entrypoint": true, "--metadata-file": true, "-t": true, "-f": true, "--platform": true}

// allowedFlags são as únicas que podem aparecer, por comando.
var allowedFlags = map[string][]string{
	"create": {"--rm", "--init", "--pull", "-p", "--user", "--tmpfs", "--memory",
		"--memory-swap", "--cpus", "--pids-limit", "--ulimit", "--log-driver", "--workdir", "--env-file", "--name", "--label",
		"--entrypoint", "--http-proxy"},
	"build": {"--network", "--progress", "--provenance", "--label", "--metadata-file", "-t", "-f", "--http-proxy"},
}

// parseArgs separa as flags (nome → valores) do que vem depois delas, como o
// CLI lê.
func parseArgs(t *testing.T, args []string) (command string, flags map[string][]string, positionals []string) {
	t.Helper()
	flags = map[string][]string{}
	command, rest := args[0], args[1:]
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		if !strings.HasPrefix(a, "-") {
			return command, flags, rest[i:]
		}
		name, value, hasEq := strings.Cut(a, "=")
		if !hasEq && flagsWithValue[name] {
			i++
			value = rest[i]
		}
		flags[name] = append(flags[name], value)
	}
	return command, flags, nil
}

// Nenhuma flag proibida em nenhuma combinação de campos: o que vem da pessoa
// só entra como valor de flag fixa ou depois da imagem, e -p é sempre
// 127.0.0.1::<porta>.
func TestNoForbiddenFlags(t *testing.T) {
	check := func(t *testing.T, args []string, image string) {
		t.Helper()
		command, flags, positionals := parseArgs(t, args)
		for name, values := range flags {
			if !slices.Contains(allowedFlags[command], name) {
				t.Errorf("%s: flag %s=%q fora da lista: %q", command, name, values, args)
			}
		}
		for _, v := range flags["-p"] {
			if !strings.HasPrefix(v, "127.0.0.1::") {
				t.Errorf("-p %s (tem de publicar só em 127.0.0.1::<porta>)", v)
			}
		}
		for _, v := range flags["--network"] {
			if v != "none" && v != "default" {
				t.Errorf("--network %s", v)
			}
		}
		if command != "build" && (len(positionals) == 0 || positionals[0] != image) {
			t.Errorf("a imagem não é o primeiro posicional: %q", args)
		}
	}
	hostile := [][]string{nil, {"--privileged"}, {"-v", "/:/host"}, {"--network", "host"}, {"sh", "-c", "echo --cap-add ALL"}}
	for _, m := range []*Engine{docker, podman} {
		for _, cmd := range hostile {
			for _, override := range []bool{false, true} {
				for _, workdir := range []string{"", "/app", "--privileged"} {
					for _, user := range []string{"", "0:0", "65533", "--userns=host"} {
						for _, mem := range []int{0, -1, 1 << 30} {
							for _, cpus := range []float64{0, math.NaN(), 100} {
								s := ServiceSpec{Image: "sha256:img", Name: "resqui-svc-a", Port: 8080, User: user,
									Workdir: workdir, EnvFile: "/priv/env", Command: cmd, OverrideEntrypoint: override,
									MemoryMiB: mem, CPUs: cpus, Labels: testLabels()}
								check(t, m.ServiceArgs(s), "sha256:img")
							}
						}
					}
				}
			}
		}
		for _, internet := range []bool{false, true} {
			for _, file := range []string{"/priv/ctx/Dockerfile", "../../etc/passwd", "--privileged"} {
				check(t, m.BuildArgs(BuildSpec{Dir: "/priv/ctx", Dockerfile: file, Tag: "resqui-svc-a:00", Internet: internet,
					MetadataFile: "/priv/meta.json", Labels: testLabels()}), "")
			}
		}
	}
}

// O cp, o pull e a construção, flag por flag, nos dois motores.
func TestCopyPullAndBuildArgs(t *testing.T) {
	if got := strings.Join(docker.CopyArgs("resqui-svc-a"), " "); got != "cp - resqui-svc-a:/" {
		t.Errorf("cp docker = %s", got)
	}
	if got := strings.Join(podman.CopyArgs("resqui-svc-a"), " "); got != "cp --archive=false - resqui-svc-a:/" {
		t.Errorf("cp podman = %s", got)
	}
	if got := strings.Join(docker.PullArgs("node:lts-alpine"), " "); got != "pull --platform linux/arm64 node:lts-alpine" {
		t.Errorf("pull docker = %s", got)
	}
	if got := strings.Join(podman.PullArgs("node:lts-alpine"), " "); got != "pull --platform linux/amd64 docker.io/library/node:lts-alpine" {
		t.Errorf("pull podman = %s", got)
	}
	canonical := map[string]string{
		"node":                             "docker.io/library/node",
		"node@sha256:ab":                   "docker.io/library/node@sha256:ab",
		"oven/bun:1-alpine":                "docker.io/oven/bun:1-alpine",
		"ghcr.io/x/y:1":                    "ghcr.io/x/y:1",
		"localhost/x:1":                    "localhost/x:1",
		"registro:5000/x":                  "registro:5000/x",
		"docker.io/library/python:3":       "docker.io/library/python:3",
		"quay.io/podman/hello":             "quay.io/podman/hello",
		"a/b/c":                            "docker.io/a/b/c",
		"mcr.microsoft.com/mssql/server:2": "mcr.microsoft.com/mssql/server:2",
		// Normalização de referências seguida pelo construtor e pelo pull do Podman.
		"index.docker.io/library/x:1":      "docker.io/library/x:1",
		"index.docker.io/x:1":              "docker.io/library/x:1",
		"index.docker.io/org/x:1":          "docker.io/org/x:1",
		"registry-1.docker.io/library/x:1": "registry-1.docker.io/library/x:1",
		"MeuReg/x:1":                       "MeuReg/x:1",
		"LOCALHOST/x:1":                    "LOCALHOST/x:1",
		"meureg/x:1":                       "docker.io/meureg/x:1",
	}
	for ref, want := range canonical {
		if got := CanonicalRef(ref); got != want {
			t.Errorf("CanonicalRef(%q) = %q, quer %q", ref, got, want)
		}
	}
	// O pull do Podman vai com a referência completa pela mesma regra.
	for ref, want := range map[string]string{"index.docker.io/library/x:1": "docker.io/library/x:1", "MeuReg/x:1": "MeuReg/x:1",
		"meureg/x:1": "docker.io/meureg/x:1"} {
		if got := podman.PullArgs(ref); !slices.Equal(got, []string{"pull", "--platform", "linux/amd64", want}) {
			t.Errorf("pull podman %q = %q", ref, got)
		}
		if got := docker.PullArgs(ref); !slices.Equal(got, []string{"pull", "--platform", "linux/arm64", ref}) {
			t.Errorf("pull docker %q = %q", ref, got)
		}
	}

	dockerfile := filepath.Join(string(filepath.Separator)+"priv", "ctx", "docker", "Dockerfile")
	c := BuildSpec{Dir: "/priv/ctx", Dockerfile: dockerfile, Tag: "resqui-svc-0123456789ab:0011223344556677",
		MetadataFile: "/priv/meta.json", Labels: testLabels()}
	labels := "--label dev.resqui.kind=service-image --label dev.resqui.servico=svc1 --label dev.resqui.instancia=inst " +
		"--label dev.resqui.host=maquina --label dev.resqui.pid=42 --label dev.resqui.teste=1 "
	// Contexto vai por diretório com Dockerfile em -f, sem --pull nem --policy.
	tail := "-t resqui-svc-0123456789ab:0011223344556677 -f " + dockerfile + " /priv/ctx"
	want := "build --network none --progress=plain --provenance=false " + labels + "--metadata-file /priv/meta.json " + tail
	if got := strings.Join(docker.BuildArgs(c), " "); got != want {
		t.Errorf("build docker:\n%s\nquer\n%s", got, want)
	}
	c.Internet = true
	want = strings.Replace(want, "--network none", "--network default", 1)
	if got := strings.Join(docker.BuildArgs(c), " "); got != want {
		t.Errorf("build docker com internet:\n%s", got)
	}
	// No Podman, --http-proxy=false evita herdar proxy da VM nos passos RUN.
	if got := strings.Join(podman.BuildArgs(c), " "); got != "build --http-proxy=false "+labels+tail {
		t.Errorf("build podman com internet:\n%s", got)
	}
	c.Internet = false
	if got := strings.Join(podman.BuildArgs(c), " "); got != "build --http-proxy=false --network none "+labels+tail {
		t.Errorf("build podman:\n%s", got)
	}
	// Rótulos extras de Labels.Extra (ex.: LabelDatabase) entram após os fixos.
	c.Extra = [][2]string{{LabelDatabase, "0123456789abcdef"}, {"dev.resqui.teste", "1"}}
	for _, m := range []*Engine{docker, podman} {
		args := strings.Join(m.BuildArgs(c), " ")
		if !strings.Contains(args, "--label dev.resqui.pid=42 --label dev.resqui.banco=0123456789abcdef --label dev.resqui.teste=1 ") {
			t.Errorf("%s: os rótulos a mais não estão na construção:\n%s", m.Kind, args)
		}
	}
}

func TestBuildEnv(t *testing.T) {
	c := BuildSpec{Dir: "/priv/ctx", Dockerfile: "/priv/ctx/Dockerfile", Tag: "resqui-svc-a:00"}
	if got := docker.BuildEnv(); !slices.Equal(got, []string{"BUILDX_GIT_INFO=false"}) {
		t.Errorf("docker = %q", got)
	}
	if got := podman.BuildEnv(); got != nil {
		t.Errorf("podman = %q", got)
	}
	m := &Engine{Kind: mock.MockEngineDocker, CLI: "/bin/docker", env: []string{"PATH=/bin", "DOCKER_CONFIG=/priv/config",
		"BUILDX_GIT_INFO=true"}}
	cmd := m.BuildCommand(c)
	if want := []string{"PATH=/bin", "DOCKER_CONFIG=/priv/config", "BUILDX_GIT_INFO=false"}; !slices.Equal(cmd.Env, want) {
		t.Errorf("ambiente do build = %q, quer %q", cmd.Env, want)
	}
	if !slices.Equal(cmd.Args[1:], m.BuildArgs(c)) {
		t.Errorf("argumentos = %q", cmd.Args)
	}
	// Os outros comandos não a levam.
	if other := m.Command("ps"); slices.Contains(other.Env, "BUILDX_GIT_INFO=false") {
		t.Errorf("o ps levou o ambiente do build: %q", other.Env)
	}
	// O Podman constrói sem variável a mais.
	p := &Engine{Kind: mock.MockEnginePodman, CLI: "/bin/podman", env: []string{"PATH=/bin"}}
	if cmd := p.BuildCommand(c); !slices.Equal(cmd.Env, []string{"PATH=/bin"}) {
		t.Errorf("podman: %q", cmd.Env)
	}
}

func TestTarFiles(t *testing.T) {
	files := []service.ServiceFile{
		{Path: "src/lib/b.js", Content: "b"},
		{Path: "server.js", Content: "console.log(1)\n"},
		{Path: "bin/run.sh", Content: "#!/bin/sh\n", Executable: true},
		{Path: "src/a.js", Content: ""},
	}
	before := time.Now().Add(-time.Second)
	data, err := TarFiles("/srv/app", files)
	if err != nil {
		t.Fatal(err)
	}
	type row struct {
		name string
		kind byte
		mode int64
		data string
	}
	want := []row{
		{"srv/", tar.TypeDir, 0o755, ""},
		{"srv/app/", tar.TypeDir, 0o777, ""},
		{"srv/app/bin/", tar.TypeDir, 0o777, ""},
		{"srv/app/server.js", tar.TypeReg, 0o666, "console.log(1)\n"},
		{"srv/app/src/", tar.TypeDir, 0o777, ""},
		{"srv/app/bin/run.sh", tar.TypeReg, 0o777, "#!/bin/sh\n"},
		{"srv/app/src/a.js", tar.TypeReg, 0o666, ""},
		{"srv/app/src/lib/", tar.TypeDir, 0o777, ""},
		{"srv/app/src/lib/b.js", tar.TypeReg, 0o666, "b"},
	}
	tr := tar.NewReader(bytes.NewReader(data))
	var got []row
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(tr)
		got = append(got, row{h.Name, h.Typeflag, h.Mode, string(b)})
		if h.Uid != 0 || h.Gid != 0 || h.Uname != "" || h.Gname != "" || len(h.PAXRecords) != 0 {
			t.Errorf("%s: dono %d:%d %q:%q pax %v", h.Name, h.Uid, h.Gid, h.Uname, h.Gname, h.PAXRecords)
		}
		if h.ModTime.Before(before) || h.ModTime.After(time.Now().Add(time.Second)) {
			t.Errorf("%s: data %v", h.Name, h.ModTime)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("tar:\n%v\nquer\n%v", got, want)
	}
	// A mesma entrada em outra ordem dá o mesmo tar (menos a data).
	slices.Reverse(files)
	other, err := TarFiles("/srv/app", files)
	if err != nil || len(other) != len(data) {
		t.Errorf("outra ordem: %d bytes, %v", len(other), err)
	}
	// Sem arquivos, só as pastas da pasta de trabalho.
	empty, err := TarFiles("/app", nil)
	if err != nil {
		t.Fatal(err)
	}
	if h, err := tar.NewReader(bytes.NewReader(empty)).Next(); err != nil || h.Name != "app/" || h.Typeflag != tar.TypeDir || h.Mode != 0o777 {
		t.Errorf("vazio: %+v %v", h, err)
	}
}

// O tar recusa o que sairia da pasta de trabalho ou daria dois arquivos no
// mesmo lugar, mesmo que o modelo tenha deixado passar.
func TestTarFilesRejectsInvalid(t *testing.T) {
	for _, w := range []string{"", "app", "/", "/app/", "/a/../b", "/a//b", "/a\x00b", "/a\nb"} {
		if _, err := TarFiles(w, nil); err == nil {
			t.Errorf("aceitou a pasta %q", w)
		}
	}
	for _, p := range []string{"", "/abs", "../x", "a/../../x", "a//b", "a/./b", ".", "a/", `a\b`, "a\x00b", "a\tb"} {
		if _, err := TarFiles("/app", []service.ServiceFile{{Path: p}}); err == nil {
			t.Errorf("aceitou o caminho %q", p)
		}
	}
	if _, err := TarFiles("/app", []service.ServiceFile{{Path: "a"}, {Path: "a"}}); err == nil {
		t.Error("aceitou o caminho repetido")
	}
	_, err := TarFiles("/app", []service.ServiceFile{{Path: "a"}, {Path: "a/b"}})
	if err == nil || i18n.Localize(err, i18n.En) != `build the service files: the path "a" is both a file and a folder` {
		t.Errorf("arquivo e pasta: %v", err)
	}
}

// O --env-file: 0600, uma linha por variável, o valor inteiro (com =); nome
// fora da regra e valor com quebra de linha recusados sem deixar arquivo e
// sem citar o valor.
func TestWriteEnvFile(t *testing.T) {
	dir := t.TempDir()
	filePath, err := WriteEnvFile(dir, [][2]string{{"PORT", "8080"}, {"HOME", "/tmp"}, {"TOKEN", "a=b=c"}, {"VAZIA", ""}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filePath)
	if string(b) != "PORT=8080\nHOME=/tmp\nTOKEN=a=b=c\nVAZIA=\n" {
		t.Errorf("conteúdo %q", b)
	}
	if st, _ := os.Stat(filePath); runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Errorf("modo %v", st.Mode().Perm())
	}
	if err := os.Remove(filePath); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", "1A", "A B", "A=B", "#A", "A*", "Á", " A", "A\n"} {
		if _, err := WriteEnvFile(dir, [][2]string{{name, "x"}}); err == nil {
			t.Errorf("aceitou o nome %q", name)
		}
	}
	for _, val := range []string{"segredo\nX=1", "segredo\r", "seg\x00redo"} {
		_, err := WriteEnvFile(dir, [][2]string{{"OK", "1"}, {"SENHA", val}})
		if err == nil || strings.Contains(err.Error(), "segredo") || strings.Contains(err.Error(), "seg") {
			t.Errorf("valor %q: %v", val, err)
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("sobrou %v", entries)
	}
	if _, err := WriteEnvFile(dir+"/nao-existe", nil); err == nil {
		t.Error("escreveu em pasta que não existe")
	}
}

// O motivo do pull que falhou, pela saída de erro.
func TestClassifyPullError(t *testing.T) {
	cases := map[string]string{
		`Error response from daemon: Head "https://registry-1.docker.io/v2/library/x/manifests/1": unauthorized: incorrect username or password`: service.ServiceReasonPullAuth,
		"Error response from daemon: unauthorized: authentication required":                                                                      service.ServiceReasonPullAuth,
		"Error response from daemon: denied: requested access to the resource is denied":                                                         service.ServiceReasonPullAuth,
		"Error response from daemon: pull access denied for nome-inexistente/x, repository does not exist or may require 'docker login': " +
			"denied: requested access to the resource is denied": service.ServiceReasonPullNotFound,
		// A saída real, gravada pela verificação (2026-12-21, Docker Desktop
		// 29.10, pull anônimo pela rota do Resqui): sem o ": denied: …" do
		// fim, que as versões anteriores punham.
		"Error response from daemon: pull access denied for imagem-que-nao-existe-7f3a9c, repository does not exist or may require 'docker login'": service.ServiceReasonPullNotFound,
		"Error response from daemon: toomanyrequests: You have reached your pull rate limit.":                                                      service.ServiceReasonPullLimit,
		"Error response from daemon: manifest for node:nao-existe not found: manifest unknown: manifest unknown":                                   service.ServiceReasonPullNotFound,
		"Error: initializing source docker://quay.io/x/y:1: reading manifest 1 in quay.io/x/y: manifest unknown":                                   service.ServiceReasonPullNotFound,
		"Error: initializing source docker://ghcr.io/x/y:1: reading manifest 1 in ghcr.io/x/y: name unknown":                                       service.ServiceReasonPullNotFound,
		"Error response from daemon: Get \"https://registry-1.docker.io/v2/\": dial tcp: lookup registry-1.docker.io: no such host":                service.ServiceReasonPull,
		"": service.ServiceReasonPull,
		// Incompatibilidade de plataforma cai no motivo geral mesmo contendo "not found".
		"Error response from daemon: no matching manifest for linux/arm64/v8 in the manifest list entries: no match for platform in manifest: not found":    service.ServiceReasonPull,
		"Error response from daemon: no match for platform in manifest sha256:00: not found":                                                                service.ServiceReasonPull,
		"Error response from daemon: image with reference x:1 was found but does not match the specified platform: wanted linux/arm64, actual: linux/amd64": service.ServiceReasonPull,
		"NO MATCHING MANIFEST for linux/arm64 in the manifest list entries: Not Found":                                                                      service.ServiceReasonPull,
	}
	for stderr, want := range cases {
		if got := ClassifyPullError(stderr); got != want {
			t.Errorf("ClassifyPullError(%q) = %q, quer %q", stderr, got, want)
		}
	}
}

// Regressão: o Podman recusa host port 0 explícito ("got 0"); a porta do host
// precisa ficar omitida (127.0.0.1::<porta>) tanto no Docker quanto no Podman.
func TestServiceArgsPublishesEphemeralPortWithoutExplicitZero(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		port int
		want string
	}{
		{"zero", 0, "127.0.0.1::1"},
		{"negativa", -5, "127.0.0.1::1"},
		{"padrao", 8080, "127.0.0.1::8080"},
		{"maxima", 65535, "127.0.0.1::65535"},
	}
	for _, m := range []*Engine{docker, podman} {
		for _, c := range cases {
			t.Run(m.Kind+"/"+c.name, func(t *testing.T) {
				t.Parallel()
				args := m.ServiceArgs(ServiceSpec{Image: "sha256:img", Port: c.port})
				i := slices.Index(args, "-p")
				if i < 0 || i+1 >= len(args) {
					t.Fatalf("-p ausente em %v", args)
				}
				if got := args[i+1]; got != c.want || strings.Contains(got, ":0:") {
					t.Errorf("-p = %q, quer %q", got, c.want)
				}
			})
		}
	}
}
