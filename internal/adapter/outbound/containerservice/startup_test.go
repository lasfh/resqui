package containerservice

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/oci"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/service"
)

// Testes de subida, console (ordem, ruído, idioma, reset) e rede efetiva do build.

// waitCreates espera o motor falso ter feito n `create`, até 5 s.
func (b *harness) waitCreates(n int) {
	b.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for b.eng.countCalls("create ") < n {
		if time.Now().After(deadline) {
			b.t.Fatalf("o motor fez %d create; esperava %d", b.eng.countCalls("create "), n)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// resquiLines são os textos das linhas de fonte resqui do console, no
// idioma l.
func (b *harness) resquiLines(id string, l i18n.Locale) []string {
	_, backlog, _, _, _, cancel := b.m.Subscribe(id, 0, l)
	defer cancel()
	var out []string
	for _, line := range backlog {
		if line.Src == service.ServiceLogResqui {
			out = append(out, line.Text)
		}
	}
	return out
}

// Regressão: salvar sem mudança enquanto espera a porta abrir cancelava a
// espera e prendia o serviço em starting; agora retoma no mesmo contêiner.
func TestSaveDuringPortWaitDoesNotStickInStarting(t *testing.T) {
	b := newHarness(t)
	b.eng.onStart = func(oci.ServiceSpec) fakeBehavior { return fakeBehavior{delay: 400 * time.Millisecond} }
	svc := b.service("api", func(s *service.MockService) { s.ReadyTimeoutSec = 30 })
	if err := b.m.Start(context.Background(), "api"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for b.eng.countCalls("start ") < 1 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)
	// A pessoa troca só o nome (ou aperta Ctrl+S sem mudar nada).
	svc.Name = "api-2"
	b.st.put(svc)
	b.m.Saved(context.Background(), svc)

	b.waitStatus("api", service.ServiceStateReady)
	c, err := b.m.Connect(context.Background(), "api")
	if err != nil {
		t.Fatalf("Conectar depois do salvar: %v", err)
	}
	c.Release()
	if n := b.eng.countCalls("create "); n != 1 {
		t.Fatalf("o salvar sem mudança recriou o contêiner (%d create)", n)
	}
	// E a saída do servidor de agora é vista.
	b.eng.mu.Lock()
	fs := b.eng.services[b.eng.created[0].Name]
	b.eng.mu.Unlock()
	fs.exit(3)
	if st := b.waitStatus("api", service.ServiceStateExited); st.ExitCode == nil || *st.ExitCode != 3 {
		t.Fatalf("estado depois da saída = %+v", st)
	}
}

// TestSaveDuringPortWaitKeepsDeadline: a espera retomada não ganha prazo
// novo — o servidor que nunca abre a porta vira not-listening no prazo
// contado do `start -a`, salvando no meio ou não.
func TestSaveDuringPortWaitKeepsDeadline(t *testing.T) {
	b := newHarness(t)
	b.eng.onStart = func(oci.ServiceSpec) fakeBehavior { return fakeBehavior{neverListen: true} }
	svc := b.service("api", func(s *service.MockService) { s.ReadyTimeoutSec = 1 })
	start := time.Now()
	_ = b.m.Start(context.Background(), "api")
	b.waitCreates(1)
	time.Sleep(600 * time.Millisecond)
	b.m.Saved(context.Background(), svc)
	st := b.waitStatus("api", service.ServiceStateFailed)
	if st.Reason != service.ServiceReasonNotListening {
		t.Fatalf("estado = %+v", st)
	}
	if d := time.Since(start); d > 1800*time.Millisecond {
		t.Fatalf("not-listening em %v; o prazo de 1 s recomeçou no salvar", d)
	}
}

// TestStartupConsoleOrderAndNoRepeats: "Construindo…" antes de
// "Iniciando…", que sai uma vez só, quando o contêiner de fato inicia; e
// "Sobe na primeira requisição." uma vez, mesmo com o motor achado
// no meio (a tela listando as imagens locais).
func TestStartupConsoleOrderAndNoRepeats(t *testing.T) {
	b := newHarness(t)
	b.service("df", func(s *service.MockService) {
		s.Mode, s.Image = service.MockServiceModeDockerfile, ""
		s.Files = []service.ServiceFile{{Path: "Dockerfile", Content: "FROM imagem-de-teste:1\n"}}
	})
	_ = b.m.Start(context.Background(), "df")
	b.waitStatus("df", service.ServiceStateReady)
	lines := b.resquiLines("df", i18n.PtBR)
	building, starting := slices.Index(lines, "Construindo o Dockerfile…"), slices.Index(lines, "Iniciando… esperando a porta 8080.")
	if building < 0 || starting < building {
		t.Fatalf("ordem das linhas = %q", lines)
	}
	if n := countEqual(lines, "Iniciando… esperando a porta 8080."); n != 1 {
		t.Fatalf("\"Iniciando…\" %d vezes: %q", n, lines)
	}

	b.service("dorme")
	_ = b.m.Status("dorme")
	b.m.OnPortStarted("col", false)
	time.Sleep(50 * time.Millisecond)
	_ = b.m.Status("dorme")
	if _, err := b.m.LocalImages(context.Background()); err != nil {
		t.Fatal(err)
	}
	_ = b.m.Status("dorme")
	if n := countEqual(b.resquiLines("dorme", i18n.PtBR), "Sobe na primeira requisição."); n != 1 {
		t.Fatalf("\"Pronto para subir\" %d vezes: %q", n, b.resquiLines("dorme", i18n.PtBR))
	}
}

// TestBuildLinesSkipEmpty: o --progress=plain separa os passos com
// linhas em branco, e as linhas em branco de dentro de um passo chegam só com
// o prefixo "#N <tempo>"; nenhuma vira linha "Resqui" vazia no console, e a
// linha com texto fica.
func TestBuildLinesSkipEmpty(t *testing.T) {
	b := newHarness(t)
	b.service("df", func(s *service.MockService) {
		s.Mode, s.Image = service.MockServiceModeDockerfile, ""
		s.Files = []service.ServiceFile{{Path: "Dockerfile", Content: "FROM imagem-de-teste:1\n"}}
	})
	b.eng.buildOutput = "#1 [internal] load build definition\n\n#1 DONE 0.0s\n\n#8 0.677 \n#8 0.678 \n#8 0.679 added 1 package\n"
	_ = b.m.Start(context.Background(), "df")
	b.waitStatus("df", service.ServiceStateReady)
	lines := b.resquiLines("df", i18n.PtBR)
	for _, l := range lines {
		if strings.TrimSpace(l) == "" || isEmptyBuildKitLine(l) {
			t.Fatalf("linha vazia no console: %q", lines)
		}
	}
	if !slices.Contains(lines, "#8 0.679 added 1 package") {
		t.Fatalf("a linha com texto sumiu: %q", lines)
	}
}

// TestResquiLinesUseSubscriberLocaleInManager: o mesmo console lido em inglês e em
// português — as frases do Resqui saem no idioma de quem assina, e não no do
// processo (Config.Locale).
func TestResquiLinesUseSubscriberLocaleInManager(t *testing.T) {
	b := newHarness(t)
	b.service("api")
	_ = b.m.Start(context.Background(), "api")
	b.waitStatus("api", service.ServiceStateReady)
	en := b.resquiLines("api", i18n.En)
	pt := b.resquiLines("api", i18n.PtBR)
	if !slices.Contains(en, "Starting… waiting for port 8080.") || slices.Contains(en, "Iniciando… esperando a porta 8080.") {
		t.Fatalf("console em inglês = %q", en)
	}
	if !slices.Contains(pt, "Iniciando… esperando a porta 8080.") {
		t.Fatalf("console em português = %q", pt)
	}
	// Sem idioma no Subscribe, vale o de Config.Locale.
	if empty := b.resquiLines("api", ""); !slices.Equal(empty, pt) {
		t.Fatalf("sem idioma = %q", empty)
	}
}

func TestSubscribeWithAfterFromAnotherSessionResets(t *testing.T) {
	b := newHarness(t)
	b.service("api")
	_, backlog, _, reset, _, cancel := b.m.Subscribe("api", 300, i18n.PtBR)
	defer cancel()
	if !reset || len(backlog) == 0 || backlog[0].Seq != 1 {
		t.Fatalf("after 300: reset %v, backlog %+v", reset, backlog)
	}
	last := backlog[len(backlog)-1].Seq
	_, backlog, _, reset, _, cancel2 := b.m.Subscribe("api", last, i18n.PtBR)
	defer cancel2()
	if reset || len(backlog) != 0 {
		t.Fatalf("after do fim: reset %v, backlog %+v", reset, backlog)
	}
}

func TestBuildNetworkUsesEffectiveValue(t *testing.T) {
	b := newHarness(t)
	b.eng.addImage("node:lts-alpine", "sha256:node", "")
	svc := b.service("api", func(s *service.MockService) {
		s.Mode, s.Preset, s.Image = service.MockServiceModePreset, service.ServicePresetNode, "node:lts-alpine"
		s.BuildNetwork = service.MockServiceBuildNetworkAuto
		s.Files = []service.ServiceFile{{Path: "package.json", Content: `{"dependencies":{"ws":"8"}}`}}
	})
	_ = b.m.Start(context.Background(), "api")
	b.waitStatus("api", service.ServiceStateReady)
	noNet := svc
	noNet.BuildNetwork = service.MockServiceNetworkNone
	b.st.put(noNet)
	b.m.Saved(context.Background(), noNet)
	deadline := time.Now().Add(5 * time.Second)
	for b.eng.countCalls("build ") < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	b.waitStatus("api", service.ServiceStateReady)
	b.eng.mu.Lock()
	builds := slices.Clone(b.eng.builds)
	b.eng.mu.Unlock()
	if len(builds) != 2 || !builds[0].Internet || builds[1].Internet || builds[0].Tag == builds[1].Tag {
		t.Fatalf("construções = %+v", builds)
	}
	// "internet" escrito no lugar do automático que já dava internet: o
	// mesmo valor efetivo, a mesma imagem.
	if a, c := depsDigest("sha256:node", svc), depsDigest("sha256:node", func() service.MockService {
		x := svc
		x.BuildNetwork = service.MockServiceNetworkInternet
		return x
	}()); a != c {
		t.Fatalf("o mesmo valor efetivo mudou o resumo: %s × %s", a, c)
	}
}

func countEqual(lines []string, s string) int {
	n := 0
	for _, l := range lines {
		if l == s {
			n++
		}
	}
	return n
}

// Regressão: diferente do Docker, o Podman recusa `start` se `--workdir` não
// existir na imagem. No modo preset sem arquivos, o `cp` do tar ainda precisa
// rodar para criar a pasta de trabalho gravável; no modo image sem arquivos,
// nenhum `--workdir` nem `cp` vai ao motor.
func TestPresetWithoutFilesCreatesWorkdirViaCopy(t *testing.T) {
	b := newHarness(t)
	b.eng.addImage("golang:1-alpine", "sha256:go", "")
	b.service("go-vazio", func(s *service.MockService) {
		s.Mode, s.Preset, s.Image, s.Workdir, s.Files = service.MockServiceModePreset, service.ServicePresetGo, "golang:1-alpine", "/app", nil
	})
	if err := b.m.Start(context.Background(), "go-vazio"); err != nil {
		t.Fatal(err)
	}
	b.waitStatus("go-vazio", service.ServiceStateReady)
	if n := b.eng.countCalls("copy "); n != 1 {
		t.Fatalf("preset sem arquivos: copiar = %d, quer 1", n)
	}
	b.eng.mu.Lock()
	workdirPreset := b.eng.created[0].Workdir
	b.eng.mu.Unlock()
	if workdirPreset != "/app" {
		t.Fatalf("preset sem arquivos: workdir = %q, quer /app", workdirPreset)
	}

	b.service("img-vazio", func(s *service.MockService) {
		s.Mode, s.Image, s.Workdir, s.Files = service.MockServiceModeImage, "golang:1-alpine", "/app", nil
	})
	if err := b.m.Start(context.Background(), "img-vazio"); err != nil {
		t.Fatal(err)
	}
	b.waitStatus("img-vazio", service.ServiceStateReady)
	if n := b.eng.countCalls("copy "); n != 1 {
		t.Fatalf("image sem arquivos não deve chamar copiar: total = %d, quer 1", n)
	}
	b.eng.mu.Lock()
	workdirImg := b.eng.created[1].Workdir
	b.eng.mu.Unlock()
	if workdirImg != "" {
		t.Fatalf("image sem arquivos: workdir = %q, quer vazio", workdirImg)
	}
}
