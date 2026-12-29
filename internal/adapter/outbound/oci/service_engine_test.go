package oci

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/service"
)

// Testes dos comandos do motor com um CLI falso (o próprio binário de teste
// invocado via symlink docker/podman grava chamadas em chamadas.jsonl).

// TestMain deixa o binário de teste fazer o papel do CLI quando chamado
// pelo link.
func TestMain(m *testing.M) {
	if name := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe"); name == "docker" || name == "podman" {
		// syscall.Exit, e não os.Exit: com -race, o os.Exit espera 1 s.
		syscall.Exit(fakeCLI(os.Args[1:]))
	}
	os.Exit(m.Run())
}

// fakeCLI responde a cada comando com o arquivo do cenário.
func fakeCLI(args []string) int {
	dir := filepath.Dir(os.Args[0])
	line, _ := json.Marshal(args)
	if f, err := os.OpenFile(filepath.Join(dir, "chamadas.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		_, _ = f.Write(append(line, '\n'))
		_ = f.Close()
	}
	readFile := func(name string) (string, bool) {
		b, err := os.ReadFile(filepath.Join(dir, name))
		return string(b), err == nil
	}
	fail := func(code int, msg string) int {
		fmt.Fprintln(os.Stderr, msg)
		return code
	}
	if len(args) == 0 {
		return 2
	}
	if _, ok := readFile("pendurado"); ok {
		time.Sleep(time.Hour)
	}
	switch args[0] {
	case "version", "info":
		if s, ok := readFile("daemon-stderr"); ok {
			return fail(1, s)
		}
		fmt.Println("linux")
	case "buildx":
		_, available := readFile("buildx-do-sistema")
		var cfg buildxConfig
		b, _ := os.ReadFile(filepath.Join(os.Getenv("DOCKER_CONFIG"), "config.json"))
		_ = json.Unmarshal(b, &cfg)
		_, broken := readFile("buildx-quebrado")
		for _, d := range cfg.CliPluginsExtraDirs {
			if _, err := os.Stat(filepath.Join(d, "docker-buildx")); err == nil && !broken {
				available = true
			}
		}
		if !available {
			return fail(1, "docker: unknown command: docker buildx")
		}
		fmt.Println("github.com/docker/buildx v0.39.0 falso")
		return 0
	case "ps":
		s, _ := readFile("ps")
		fmt.Print(s)
	case "rm":
		if s, ok := readFile("rm-stderr"); ok {
			return fail(1, s)
		}
	case "container":
		return fail(1, "Error: No such object: "+args[len(args)-1])
	case "image":
		switch args[1] {
		case "inspect":
			// "inspecoes" responde por ID (um objeto JSON id → linha), como o
			// motor: imprime as que acha e, se faltou alguma, sai com erro — e o
			// Resqui perde a saída padrão.
			if s, ok := readFile("inspecoes"); ok {
				var lines map[string]string
				_ = json.Unmarshal([]byte(s), &lines)
				missing := ""
				for _, id := range args[4:] {
					if l, ok := lines[id]; ok {
						fmt.Println(l)
					} else {
						missing = id
					}
				}
				if missing != "" {
					return fail(1, "Error response from daemon: No such image: "+missing)
				}
				return 0
			}
			s, ok := readFile("inspect")
			if !ok {
				return fail(1, "Error response from daemon: No such image: "+args[len(args)-1])
			}
			fmt.Print(s)
		case "ls":
			if s, ok := readFile("ls-stderr"); ok {
				return fail(1, s)
			}
			s, _ := readFile("imagens")
			fmt.Print(s)
		case "rm":
			if s, _ := readFile("em-uso"); slices.Contains(strings.Fields(s), args[2]) {
				return fail(1, "Error response from daemon: conflict: unable to remove repository reference (must force)")
			}
		}
	case "cp":
		b, _ := io.ReadAll(os.Stdin)
		_ = os.WriteFile(filepath.Join(dir, "recebido"), b, 0o600)
	case "create":
		if s, ok := readFile("create-stderr"); ok {
			return fail(125, s)
		}
		fmt.Println("idfalso")
	}
	return 0
}

// fakeEngine monta um Engine com o CLI falso do tipo dado, num diretório
// temporário: o link fica em <dir>/bin, o DOCKER_CONFIG em <dir>/config e a
// casa em <dir>/casa. Devolve o motor e a pasta do link (a do cenário).
func fakeEngine(t *testing.T, kind string) (*Engine, string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	for _, d := range []string{bin, filepath.Join(dir, "config"), filepath.Join(dir, "casa")} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	name := "docker"
	if kind == mock.MockEnginePodman {
		name = "podman"
	}
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	cli := filepath.Join(bin, name)
	if err := os.Symlink(exe, cli); err != nil {
		t.Skipf("sem link simbólico para o CLI falso: %v", err)
	}
	eng := &Engine{CLI: cli, DisplayName: cli, Kind: kind, Os: "linux", Arch: "arm64", timeout: 5 * time.Second,
		env: []string{"HOME=" + filepath.Join(dir, "casa"), "PATH=/usr/bin:/bin", "DOCKER_CONFIG=" + filepath.Join(dir, "config")}}
	return eng, bin
}

// writeScenario escreve o arquivo do cenário ao lado do link.
func writeScenario(t *testing.T, bin, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(bin, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// recordedCalls são as chamadas anotadas pelo CLI falso, cada uma com os
// argumentos unidos por espaço; com comando, só as dele.
func recordedCalls(t *testing.T, bin, command string) []string {
	t.Helper()
	f, err := os.Open(filepath.Join(bin, "chamadas.jsonl"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var args []string
		if err := json.Unmarshal(sc.Bytes(), &args); err != nil {
			t.Fatal(err)
		}
		if command == "" || (len(args) > 0 && args[0] == command) {
			out = append(out, strings.Join(args, " "))
		}
	}
	return out
}

// deadPID é o pid de um processo que já saiu.
func deadPID(t *testing.T) string {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	return strconv.Itoa(cmd.Process.Pid)
}

func TestSweepKindSeparatesKinds(t *testing.T) {
	eng, bin := fakeEngine(t, mock.MockEngineDocker)
	dead, alive := deadPID(t), strconv.Itoa(os.Getpid())
	writeScenario(t, bin, "ps", strings.Join([]string{
		"resqui-svc-0123456789ab|h|" + dead + "|morta",
		"resqui-svc-vivo|h|" + alive + "|outra",
		"resqui-svc-minha|h|" + dead + "|minha",
		"resqui-svc-outrohost|x|" + dead + "|morta",
		"resqui-mock-0123456789ab|h|" + dead + "|morta",
	}, "\n"))
	n, err := eng.SweepKind(context.Background(), KindValueService, ServiceContainerPrefix, "h", "minha")
	if err != nil || n != 1 {
		t.Errorf("SweepKind = %d %v", n, err)
	}
	ps := recordedCalls(t, bin, "ps")
	if len(ps) != 1 || !strings.Contains(ps[0], "--filter label=dev.resqui.kind=service --format") {
		t.Errorf("ps = %q", ps)
	}
	want := []string{"rm -f -v resqui-svc-0123456789ab"}
	if rm := recordedCalls(t, bin, "rm"); !slices.Equal(rm, want) {
		t.Errorf("rm = %q", rm)
	}
}

// orphanWithPrefix: o prefixo é parâmetro, e vazio não casa com nada.
func TestOrphanWithPrefix(t *testing.T) {
	dead := deadPID(t)
	cases := []struct {
		line, prefix string
		want         bool
	}{
		{"resqui-svc-a|h|" + dead + "|outra", ServiceContainerPrefix, true},
		{"resqui-mock-a|h|" + dead + "|outra", ServiceContainerPrefix, false},
		{"resqui-svc-a|h|" + dead + "|outra", "resqui-mock-", false},
		{"resqui-svc-a|h|" + dead + "|outra", "", false},
		{"resqui-svc-a|h|" + dead + "|minha", ServiceContainerPrefix, false},
		{"resqui-svc-a|outro|" + dead + "|outra", ServiceContainerPrefix, false},
	}
	for _, c := range cases {
		if _, ok := orphanWithPrefix(c.line, c.prefix, "h", "minha"); ok != c.want {
			t.Errorf("orphanWithPrefix(%q, %q) = %v", c.line, c.prefix, ok)
		}
	}
}

// rm -f -v num comando só; "no such container" não é erro, "already in
// progress" espera o motor terminar, e o resto é falha.
func TestRemoveWithVolumes(t *testing.T) {
	eng, bin := fakeEngine(t, mock.MockEngineDocker)
	if err := eng.RemoveWithVolumes(); err != nil || recordedCalls(t, bin, "") != nil {
		t.Fatalf("sem nomes: %v %q", err, recordedCalls(t, bin, ""))
	}
	if err := eng.RemoveWithVolumes("resqui-svc-a", "", "resqui-svc-a-g"); err != nil {
		t.Fatal(err)
	}
	if rm := recordedCalls(t, bin, "rm"); !slices.Equal(rm, []string{"rm -f -v resqui-svc-a resqui-svc-a-g"}) {
		t.Errorf("rm = %q", rm)
	}
	writeScenario(t, bin, "rm-stderr", "Error response from daemon: No such container: resqui-svc-a")
	if err := eng.RemoveWithVolumes("resqui-svc-a", "resqui-svc-a-g"); err != nil {
		t.Errorf("no such container: %v", err)
	}
	writeScenario(t, bin, "rm-stderr", "Error response from daemon: No such container: resqui-svc-a\n"+
		"Error response from daemon: removal of container resqui-svc-a-g is already in progress")
	if err := eng.RemoveWithVolumes("resqui-svc-a", "resqui-svc-a-g"); err != nil {
		t.Errorf("already in progress: %v", err)
	}
	if c := recordedCalls(t, bin, "container"); len(c) != 1 || !strings.HasSuffix(c[0], " resqui-svc-a-g") {
		t.Errorf("esperou %q", c)
	}
	writeScenario(t, bin, "rm-stderr", "Error response from daemon: o motor quebrou")
	err := eng.RemoveWithVolumes("resqui-svc-a")
	var f *Failure
	if !errors.As(err, &f) || f.Reason != mock.MockIsolationReasonEngineError || f.Detail != "Error response from daemon: o motor quebrou" {
		t.Errorf("falha = %v", err)
	}
}

// As imagens do serviço saem pela etiqueta (pelo ID só as sem etiqueta),
// menos as de manter, sem -f; a recusa do motor não conta.
func TestCleanServiceImages(t *testing.T) {
	eng, bin := fakeEngine(t, mock.MockEngineDocker)
	if n := eng.CleanServiceImages(context.Background(), ""); n != 0 || recordedCalls(t, bin, "") != nil {
		t.Fatalf("sem id: %d", n)
	}
	writeScenario(t, bin, "imagens", "sha256:aaa|resqui-svc-x:1111\nsha256:bbb|resqui-svc-x:2222\n"+
		"sha256:ccc|resqui-svc-x:3333\nsha256:ddd|<none>:<none>\nsha256:eee|resqui-svc-x:5555\n")
	writeScenario(t, bin, "em-uso", "resqui-svc-x:5555")
	if n := eng.CleanServiceImages(context.Background(), "svc1", "resqui-svc-x:1111", "bbb"); n != 2 {
		t.Errorf("apagou %d, quer 2", n)
	}
	ls := recordedCalls(t, bin, "image")
	if !strings.Contains(ls[0], "image ls --no-trunc --filter label=dev.resqui.kind=service-image --filter label=dev.resqui.servico=svc1") {
		t.Errorf("ls = %q", ls[0])
	}
	if rm := ls[1:]; !slices.Equal(rm, []string{"image rm resqui-svc-x:3333", "image rm sha256:ddd", "image rm resqui-svc-x:5555"}) {
		t.Errorf("rm = %q", rm)
	}
}

func TestCleanServiceImagesPodmanLocalhost(t *testing.T) {
	eng, bin := fakeEngine(t, mock.MockEnginePodman)
	writeScenario(t, bin, "imagens", strings.Join([]string{
		"sha256:aaa|localhost/resqui-svc-x:atual",
		"sha256:bbb|resqui-svc-x:anterior",
		"sha256:ccc|localhost/resqui-svc-x:antiga",
	}, "\n")+"\n")
	if n := eng.CleanServiceImages(context.Background(), "svc1", "resqui-svc-x:atual", "localhost/resqui-svc-x:anterior"); n != 1 {
		t.Fatalf("apagou %d, quer 1", n)
	}
	ls := recordedCalls(t, bin, "image")
	if rm := ls[1:]; !slices.Equal(rm, []string{"image rm localhost/resqui-svc-x:antiga"}) {
		t.Errorf("rm = %q", rm)
	}
}

func TestServiceImages(t *testing.T) {
	const (
		a = "sha256:aaaa"
		b = "sha256:bbbb"
		c = "sha256:cccc"
		d = "sha256:dddd"
		e = "sha256:eeee"
	)
	inspects := map[string]string{
		a: `"sha256:aaaa" ["resqui-svc-0123456789ab:1111","resqui-svc-0123456789ab:2222"] {"dev.resqui.kind":"service-image","dev.resqui.servico":"svc1","dev.resqui.banco":"0011223344556677","dev.resqui.teste":"1"}`,
		b: `"sha256:bbbb" [] {"dev.resqui.kind":"service-image","dev.resqui.servico":"svc2"}`,
		c: `"sha256:cccc" null {"dev.resqui.kind":"service-image","dev.resqui.servico":"svc3","dev.resqui.banco":"ffff|x y\"z"}`,
		d: `"sha256:dddd" ["outra:1"] null`,
		e: `"sha256:eeee" ["localhost/resqui-svc-aaaaaaaaaaaa:3333"] {"dev.resqui.kind":"service-image","dev.resqui.servico":"svc4","dev.resqui.banco":"0011223344556677"}`,
	}
	want := []ServiceImage{
		{ID: a, Ref: "resqui-svc-0123456789ab:1111", ServiceID: "svc1", DatabaseID: "0011223344556677"},
		{ID: a, Ref: "resqui-svc-0123456789ab:2222", ServiceID: "svc1", DatabaseID: "0011223344556677"},
		{ID: b, ServiceID: "svc2"},
		{ID: c, ServiceID: "svc3", DatabaseID: `ffff|x y"z`},
		{ID: e, Ref: "localhost/resqui-svc-aaaaaaaaaaaa:3333", ServiceID: "svc4", DatabaseID: "0011223344556677"},
	}
	writeInspects := func(t *testing.T, bin string, m map[string]string) {
		t.Helper()
		j, _ := json.Marshal(m)
		writeScenario(t, bin, "inspecoes", string(j))
	}
	format := "image inspect --format {{json .ID}} {{json .RepoTags}} {{json .Config.Labels}} "
	for _, kind := range []string{mock.MockEngineDocker, mock.MockEnginePodman} {
		t.Run(kind, func(t *testing.T) {
			eng, bin := fakeEngine(t, kind)
			clearCalls := func() { _ = os.Remove(filepath.Join(bin, "chamadas.jsonl")) }
			// Nenhuma: uma chamada só, e a lista vazia (não nil).
			got, err := eng.ServiceImages(context.Background())
			if err != nil || got == nil || len(got) != 0 {
				t.Fatalf("sem imagens = %#v %v", got, err)
			}
			if ch := recordedCalls(t, bin, "image"); !slices.Equal(ch, []string{"image ls --no-trunc --filter label=dev.resqui.kind=service-image --format {{.ID}}"}) {
				t.Errorf("chamadas = %q", ch)
			}
			clearCalls()

			writeScenario(t, bin, "imagens", a+"\n"+a+"\n"+b+"\n\n"+c+"\n"+d+"\n"+e+"\n")
			writeInspects(t, bin, inspects)
			got, err = eng.ServiceImages(context.Background())
			if err != nil || !slices.Equal(got, want) {
				t.Errorf("ServiceImages =\n%+v %v\nquer\n%+v", got, err, want)
			}
			if ch := recordedCalls(t, bin, "image"); len(ch) != 2 || ch[1] != format+strings.Join([]string{a, b, c, d, e}, " ") {
				t.Errorf("chamadas = %q", ch)
			}
			clearCalls()

			// A que sumiu entre o ls e o inspect: uma por uma, sem ela.
			withoutB := maps.Clone(inspects)
			delete(withoutB, b)
			writeInspects(t, bin, withoutB)
			got, err = eng.ServiceImages(context.Background())
			if q := slices.DeleteFunc(slices.Clone(want), func(i ServiceImage) bool { return i.ID == b }); err != nil || !slices.Equal(got, q) {
				t.Errorf("sem b = %+v %v", got, err)
			}
			if ch := recordedCalls(t, bin, "image"); len(ch) != 2+5 || ch[2] != format+a || ch[6] != format+e {
				t.Errorf("chamadas = %q", ch)
			}

			// Saída que não se lê: erro, sem lista pela metade.
			broken := maps.Clone(inspects)
			broken[c] = `"sha256:cccc" ["x"`
			writeInspects(t, bin, broken)
			got, err = eng.ServiceImages(context.Background())
			if err == nil || got != nil || !strings.Contains(i18n.Localize(err, i18n.En), "read the service images: unexpected output") {
				t.Errorf("quebrada = %+v %v", got, err)
			}

			// O motor que recusa: *Failure com a primeira linha.
			writeScenario(t, bin, "ls-stderr", "Error response from daemon: o motor quebrou")
			_, err = eng.ServiceImages(context.Background())
			var f *Failure
			if !errors.As(err, &f) || f.Reason != mock.MockIsolationReasonEngineError || f.Detail != "Error response from daemon: o motor quebrou" {
				t.Errorf("recusa = %#v", err)
			}
		})
	}
}

// A lista da "imagem pronta": repo:tag, sem <none>, sem as do Resqui, em
// ordem e sem repetição.
func TestLocalImages(t *testing.T) {
	eng, bin := fakeEngine(t, mock.MockEngineDocker)
	writeScenario(t, bin, "imagens", "python:3-alpine\nnode:lts-alpine\n<none>:<none>\nredis:<none>\n"+
		"resqui-svc-0123456789ab:00ff\nlocalhost/resqui-svc-1:2\nnode:lts-alpine\n\n")
	got, err := eng.LocalImages(context.Background())
	if err != nil || !slices.Equal(got, []string{"node:lts-alpine", "python:3-alpine"}) {
		t.Errorf("LocalImages = %q %v", got, err)
	}
	if c := recordedCalls(t, bin, "image"); !slices.Equal(c, []string{"image ls --format {{.Repository}}:{{.Tag}}"}) {
		t.Errorf("chamadas = %q", c)
	}
	writeScenario(t, bin, "imagens", "")
	if got, err := eng.LocalImages(context.Background()); err != nil || got == nil || len(got) != 0 {
		t.Errorf("vazia = %#v %v", got, err)
	}
}

// O inspect pelo CLI: a referência passa pela regra do modelo antes, a
// ausente é Present falso sem erro.
func TestInspectImageViaCLI(t *testing.T) {
	eng, bin := fakeEngine(t, mock.MockEngineDocker)
	info, err := eng.InspectImage(context.Background(), "python:3-alpine")
	if err != nil || info.Present {
		t.Errorf("ausente = %+v %v", info, err)
	}
	recorded, err := os.ReadFile(filepath.Join("testdata", "inspect-python-3-alpine.json"))
	if err != nil {
		t.Fatal(err)
	}
	writeScenario(t, bin, "inspect", string(recorded))
	info, err = eng.InspectImage(context.Background(), "python:3-alpine")
	if err != nil || !info.Present || info.Arch != "arm64" || info.Emulated {
		t.Errorf("presente = %+v %v", info, err)
	}
	if c := recordedCalls(t, bin, "image"); c[len(c)-1] != "image inspect --format {{json .}} python:3-alpine" {
		t.Errorf("chamada = %q", c[len(c)-1])
	}
	before := len(recordedCalls(t, bin, ""))
	for _, ref := range []string{"", "--privileged", "a b", "-v"} {
		if _, err := eng.InspectImage(context.Background(), ref); err == nil {
			t.Errorf("aceitou %q", ref)
		}
	}
	if after := len(recordedCalls(t, bin, "")); after != before {
		t.Errorf("a referência inválida chegou ao CLI")
	}
}

// A leitura do image inspect: a saída gravada desta máquina (python:3-alpine,
// Docker 29.10, containerd image store) e as formas que a tela usa.
func TestParseInspect(t *testing.T) {
	recorded, err := os.ReadFile(filepath.Join("testdata", "inspect-python-3-alpine.json"))
	if err != nil {
		t.Fatal(err)
	}
	info, err := parseInspect(string(recorded), "arm64")
	want := service.ServiceImageInfo{Present: true, ID: "sha256:13776e2caf0d34b5e76aedb7cec8682d4912b694e2cfda15ec7391124c1d211b",
		Os: "linux", Arch: "arm64", Cmd: []string{"python3"}, Workdir: "/", Size: 84894369}
	if err != nil || !equalImageInfo(info, want) {
		t.Errorf("python = %+v %v", info, err)
	}
	// Como o redis:7-alpine do protótipo (entrada, comando, uma porta,
	// pasta), em amd64 num motor arm64: emulada.
	redis := `{"Id":"sha256:r","Os":"linux","Architecture":"amd64","Size":10,"Config":{"Entrypoint":["docker-entrypoint.sh"],` +
		`"Cmd":["redis-server"],"ExposedPorts":{"6379/tcp":{}},"User":"","WorkingDir":"/data"}}`
	info, err = parseInspect(redis, "arm64")
	want = service.ServiceImageInfo{Present: true, ID: "sha256:r", Os: "linux", Arch: "amd64", Emulated: true,
		Entrypoint: []string{"docker-entrypoint.sh"}, Cmd: []string{"redis-server"}, ExposedPorts: []int{6379}, Workdir: "/data", Size: 10}
	if err != nil || !equalImageInfo(info, want) {
		t.Errorf("redis = %+v %v", info, err)
	}
	// O caddy expõe 80, 443, 443/udp e 2019: só TCP, em ordem, sem repetir.
	// E o Podman sem formato devolve uma lista.
	caddy := `[{"Id":"sha256:c","Os":"linux","Architecture":"arm64","Config":{"ExposedPorts":` +
		`{"443/tcp":{},"80/tcp":{},"443/udp":{},"2019/tcp":{},"x/tcp":{}},"User":"caddy"}}]`
	info, err = parseInspect(caddy, "arm64")
	if err != nil || !slices.Equal(info.ExposedPorts, []int{80, 443, 2019}) || info.User != "caddy" {
		t.Errorf("caddy = %+v %v", info, err)
	}
	for _, bad := range []string{"", "nada", "[]", `{"Os":"linux"}`, "{"} {
		if _, err := parseInspect(bad, "arm64"); err == nil {
			t.Errorf("leu %q", bad)
		}
	}
}

func equalImageInfo(a, b service.ServiceImageInfo) bool {
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return bytes.Equal(ja, jb)
}

// Run devolve a saída padrão; a recusa vira *Failure com a primeira linha
// da saída de erro e o CLI; o prazo estourado é lentidão; a entrada chega
// ao CLI.
func TestRun(t *testing.T) {
	eng, bin := fakeEngine(t, mock.MockEngineDocker)
	output, err := eng.Run(context.Background(), 0, nil, "create", "x")
	if err != nil || output != "idfalso\n" {
		t.Errorf("create = %q %v", output, err)
	}
	if _, err := eng.Run(context.Background(), time.Second, strings.NewReader("tar falso"), eng.CopyArgs("resqui-svc-a")...); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(bin, "recebido")); string(b) != "tar falso" {
		t.Errorf("entrada = %q", b)
	}
	writeScenario(t, bin, "create-stderr", "docker: Error response from daemon: invalid mount config\nSee 'docker create --help'.")
	_, err = eng.Run(context.Background(), 0, nil, "create", "x")
	var f *Failure
	if !errors.As(err, &f) || f.Reason != mock.MockIsolationReasonEngineError ||
		f.Detail != "docker: Error response from daemon: invalid mount config" || f.CLI != eng.DisplayName {
		t.Errorf("recusa = %#v", err)
	}
	writeScenario(t, bin, "pendurado", "")
	started := time.Now()
	_, err = eng.Run(context.Background(), 200*time.Millisecond, nil, "version")
	if !errors.As(err, &f) || f.Reason != mock.MockIsolationReasonEngineSlow || time.Since(started) > 3*time.Second {
		t.Errorf("prazo = %v em %v", err, time.Since(started))
	}
}

func TestPrepareBuildx(t *testing.T) {
	noSystemPlugins := func(t *testing.T) {
		prev := systemPluginDirs
		systemPluginDirs = nil
		t.Cleanup(func() { systemPluginDirs = prev })
	}
	writePlugin := func(t *testing.T, dir string) string {
		t.Helper()
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, "docker-buildx")
		if err := os.WriteFile(p, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	realPath := func(p string) string {
		r, err := filepath.EvalSymlinks(p)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	readConfig := func(t *testing.T, dir string) (string, os.FileMode) {
		t.Helper()
		st, err := os.Stat(filepath.Join(dir, "config.json"))
		if errors.Is(err, os.ErrNotExist) {
			return "", 0
		}
		b, _ := os.ReadFile(filepath.Join(dir, "config.json"))
		return string(b), st.Mode().Perm()
	}
	if runtime.GOOS == "windows" {
		t.Skip("o plugin falso é um script sh")
	}

	t.Run("já responde", func(t *testing.T) {
		noSystemPlugins(t)
		eng, bin := fakeEngine(t, mock.MockEngineDocker)
		writeScenario(t, bin, "buildx-do-sistema", "")
		cfg := t.TempDir()
		if ok, err := PrepareBuildx(eng, cfg); !ok || err != nil {
			t.Fatalf("= %v %v", ok, err)
		}
		if c, _ := readConfig(t, cfg); c != "" {
			t.Errorf("escreveu %q", c)
		}
		// Uma pergunta só ao buildx: nada de consultar a ajuda do build.
		if b := recordedCalls(t, bin, "buildx"); !slices.Equal(b, []string{"buildx version"}) {
			t.Errorf("chamadas = %q", b)
		}
	})
	t.Run("ao lado do CLI", func(t *testing.T) {
		noSystemPlugins(t)
		eng, bin := fakeEngine(t, mock.MockEngineDocker)
		dir := filepath.Join(filepath.Dir(bin), "cli-plugins")
		writePlugin(t, dir)
		cfg := t.TempDir()
		if ok, err := PrepareBuildx(eng, cfg); !ok || err != nil {
			t.Fatalf("= %v %v", ok, err)
		}
		c, mode := readConfig(t, cfg)
		want, _ := json.Marshal(buildxConfig{CliPluginsExtraDirs: []string{realPath(dir)}})
		if c != string(want) || mode != 0o600 {
			t.Errorf("config = %s %v, quer %s 0600", c, mode, want)
		}
		if b := recordedCalls(t, bin, "buildx"); !slices.Equal(b, []string{"buildx version", "buildx version"}) {
			t.Errorf("chamadas = %q", b)
		}
	})
	t.Run("link na casa", func(t *testing.T) {
		noSystemPlugins(t)
		eng, bin := fakeEngine(t, mock.MockEngineDocker)
		target := writePlugin(t, filepath.Join(t.TempDir(), "Docker.app", "cli-plugins"))
		homePlugins := filepath.Join(filepath.Dir(bin), "casa", ".docker", "cli-plugins")
		if err := os.MkdirAll(homePlugins, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(homePlugins, "docker-buildx")); err != nil {
			t.Fatal(err)
		}
		cfg := t.TempDir()
		if ok, err := PrepareBuildx(eng, cfg); !ok || err != nil {
			t.Fatalf("= %v %v", ok, err)
		}
		want, _ := json.Marshal(buildxConfig{CliPluginsExtraDirs: []string{filepath.Dir(realPath(target))}})
		if c, _ := readConfig(t, cfg); c != string(want) {
			t.Errorf("config = %s, quer %s", c, want)
		}
	})
	t.Run("sem plugin", func(t *testing.T) {
		noSystemPlugins(t)
		eng, _ := fakeEngine(t, mock.MockEngineDocker)
		cfg := t.TempDir()
		if ok, err := PrepareBuildx(eng, cfg); ok || err != nil {
			t.Fatalf("= %v %v", ok, err)
		}
		if entries, _ := os.ReadDir(cfg); len(entries) != 0 {
			t.Errorf("sobrou %v", entries)
		}
	})
	t.Run("plugin que não serve", func(t *testing.T) {
		noSystemPlugins(t)
		eng, bin := fakeEngine(t, mock.MockEngineDocker)
		writePlugin(t, filepath.Join(filepath.Dir(bin), "cli-plugins"))
		writeScenario(t, bin, "buildx-quebrado", "")
		cfg := t.TempDir()
		if ok, err := PrepareBuildx(eng, cfg); ok || err != nil {
			t.Fatalf("= %v %v", ok, err)
		}
		if entries, _ := os.ReadDir(cfg); len(entries) != 0 {
			t.Errorf("sobrou %v", entries)
		}
		if b := recordedCalls(t, bin, "buildx"); len(b) != 2 {
			t.Errorf("conferiu %d vezes, quer 2", len(b))
		}
	})
	t.Run("podman", func(t *testing.T) {
		eng, bin := fakeEngine(t, mock.MockEnginePodman)
		if ok, err := PrepareBuildx(eng, t.TempDir()); !ok || err != nil || recordedCalls(t, bin, "") != nil {
			t.Errorf("= %v %v", ok, err)
		}
	})
}

// Com o motor desta máquina (RESQUI_TESTE_SERVICOS=1), sem subir contêiner
// nem baixar nada: o buildx responde pelo DOCKER_CONFIG privado depois de
// PrepareBuildx (e o config.json, quando escrito, só tem a pasta do
// plugin); a lista de imagens e o inspect leem a saída de verdade; a imagem
// que não existe é Present falso.
func TestServiceWithRealEngine(t *testing.T) {
	if os.Getenv("RESQUI_TESTE_SERVICOS") != "1" {
		t.Skip("RESQUI_TESTE_SERVICOS=1 liga os testes com o motor desta máquina")
	}
	cfg := t.TempDir()
	// RESQUI_TESTE_MOTOR permite selecionar docker ou podman no PATH.
	var candidates []string
	if name := os.Getenv("RESQUI_TESTE_MOTOR"); name != "" {
		if p, err := exec.LookPath(name); err == nil {
			candidates = []string{p}
		} else {
			candidates = []string{name} // não existe: pula (ou falha, exigindo o motor)
		}
	}
	eng, err := Find(context.Background(), Discovery{Env: os.Environ(), ConfigDir: cfg, Timeout: LongTimeout, Candidates: candidates})
	if err != nil {
		if os.Getenv("RESQUI_TESTE_EXIGIR_CONTEINER") == "1" {
			t.Fatalf("sem motor de contêiner: %v", err)
		}
		t.Skipf("sem motor de contêiner: %v", err)
	}
	if name := os.Getenv("RESQUI_TESTE_MOTOR"); name != "" && eng.Kind != name {
		t.Fatalf("RESQUI_TESTE_MOTOR=%s, mas o motor achado é %s", name, eng.Kind)
	}
	ok, err := PrepareBuildx(eng, cfg)
	if !ok || err != nil {
		t.Errorf("PrepareBuildx = %v %v", ok, err)
	}
	if b, err := os.ReadFile(filepath.Join(cfg, "config.json")); err == nil {
		var c map[string]any
		if json.Unmarshal(b, &c) != nil || len(c) != 1 || c["cliPluginsExtraDirs"] == nil {
			t.Errorf("config.json = %s", b)
		}
		t.Logf("config.json = %s", b)
	}
	if eng.Kind == mock.MockEngineDocker && !buildxAvailable(eng.CLI, envWithConfig(eng.env, cfg)) {
		t.Error("o buildx não responde depois de PrepareBuildx")
	}
	images, err := eng.LocalImages(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d imagens locais", len(images))
	if len(images) > 0 {
		info, err := eng.InspectImage(context.Background(), images[0])
		if err != nil || !info.Present || info.ID == "" || info.Arch == "" {
			t.Errorf("inspect %s = %+v %v", images[0], info, err)
		}
		// O formato do inspect de ServiceImages lido no motor de verdade,
		// com uma imagem que não existe no meio (a volta uma por uma).
		parsed, err := eng.inspectServiceImages(context.Background(), []string{info.ID, "sha256:" + strings.Repeat("0", 64)})
		if err != nil || len(parsed) != 1 || parsed[0].id != info.ID || !slices.Contains(parsed[0].tags, images[0]) {
			t.Errorf("inspect das imagens de serviço = %+v %v", parsed, err)
		}
	}
	if _, err := eng.ServiceImages(context.Background()); err != nil {
		t.Errorf("ServiceImages: %v", err)
	}
	info, err := eng.InspectImage(context.Background(), "resqui-teste-imagem-que-nao-existe:0")
	if err != nil || info.Present {
		t.Errorf("inexistente = %+v %v", info, err)
	}
}

func TestCheckDaemon(t *testing.T) {
	cases := []struct {
		name     string
		kind     string
		stderr   string
		wantReas string
		wantPerm bool
		wantCmd  string
	}{
		{"docker vivo", mock.MockEngineDocker, "", "", false, "version --format {{.Server.Os}}"},
		{"podman vivo", mock.MockEnginePodman, "", "", false, "info --format {{.Host.OS}}"},
		{"docker parado", mock.MockEngineDocker, "Cannot connect to the Docker daemon at unix:///var/run/docker.sock", mock.MockIsolationReasonEngineDown, true, "version --format {{.Server.Os}}"},
		{"podman parado", mock.MockEnginePodman, "Cannot connect to Podman. Please verify your connection", mock.MockIsolationReasonEngineDown, true, "info --format {{.Host.OS}}"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			eng, bin := fakeEngine(t, c.kind)
			if c.stderr != "" {
				writeScenario(t, bin, "daemon-stderr", c.stderr)
			}
			f := eng.CheckDaemon(context.Background())
			if c.wantReas == "" {
				if f != nil {
					t.Fatalf("esperava nil, recebeu %+v", f)
				}
			} else if f == nil || f.Reason != c.wantReas || f.Permanent() != c.wantPerm {
				t.Fatalf("CheckDaemon = %+v, quer motivo=%s definitiva=%v", f, c.wantReas, c.wantPerm)
			}
			if got := recordedCalls(t, bin, ""); len(got) != 1 || got[0] != c.wantCmd {
				t.Errorf("chamadas = %q, quer [%q]", got, c.wantCmd)
			}
		})
	}
}
