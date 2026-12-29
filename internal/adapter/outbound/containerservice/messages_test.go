package containerservice

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/mockserver"
	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/service"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

func intPtr(n int) *int { return &n }

func TestStatusMessages(t *testing.T) {
	info := messageInfo{name: "node-1", port: 8080, readyTimeout: 30, memoryMiB: 512,
		presetImage: "node:lts-alpine", sizeMB: 68}
	cases := []struct {
		name string
		st   service.ServiceStatus
		i    messageInfo
		want string
	}{
		// Sem motivo é desligado pela pessoa; com port-off espera a porta do mock.
		{"stopped", service.ServiceStatus{State: "stopped"}, info, "Desligado."},
		{"stopped porta", service.ServiceStatus{State: "stopped", Reason: service.ServiceReasonPortOff}, info, "Ligue o servidor mock para usar o serviço."},
		{"sleeping", service.ServiceStatus{State: "sleeping"}, info, "Sobe na primeira requisição."},
		{"needs-approval", service.ServiceStatus{State: "needs-approval"}, info, "Veio de um arquivo importado. Confira o que ele roda antes de ligar."},
		{"untrusted", service.ServiceStatus{State: "untrusted"}, info, "Coleção criada por um agente. Os serviços só rodam depois que você confiar nela."},
		{"no-engine", service.ServiceStatus{State: "no-engine", Reason: dommock.MockIsolationReasonNoEngine}, info,
			"Os serviços não sobem: o Docker e o Podman não foram encontrados neste computador. Os mocks fixos e em JavaScript continuam funcionando."},
		{"no-engine podman", service.ServiceStatus{State: "no-engine", Reason: dommock.MockIsolationReasonEngineDown, Engine: dommock.MockEnginePodman}, info,
			"Os serviços não sobem: o Podman não está rodando. Os mocks fixos e em JavaScript continuam funcionando."},
		{"needs-image", service.ServiceStatus{State: "needs-image", Image: "node:lts-alpine"}, info,
			"A imagem node:lts-alpine não está neste computador. Baixe-a (≈ 68 MB) para o serviço subir."},
		{"needs-image sem tamanho", service.ServiceStatus{State: "needs-image", Image: "redis:7"}, info,
			"A imagem redis:7 não está neste computador. Baixe-a para o serviço subir (o tamanho aparece depois de baixar)."},
		{"pulling", service.ServiceStatus{State: "pulling", Image: "node:lts-alpine"}, info, "Baixando node:lts-alpine…"},
		{"pull-auth", service.ServiceStatus{State: "needs-image", Reason: "pull-auth", Image: "r.exemplo/a"}, info,
			"O registro pediu login. O Resqui baixa só imagens públicas: rode `docker pull r.exemplo/a` no seu terminal e volte."},
		{"pull-auth podman", service.ServiceStatus{State: "needs-image", Reason: "pull-auth", Engine: dommock.MockEnginePodman, Image: "r.exemplo/a"}, info,
			"O registro pediu login. O Resqui baixa só imagens públicas: rode `podman pull r.exemplo/a` no seu terminal e volte."},
		{"pull-limit", service.ServiceStatus{State: "needs-image", Reason: "pull-limit", Image: "a"}, info,
			"O Docker Hub limitou os downloads anônimos deste endereço (100 a cada 6 horas). Tente mais tarde ou baixe no terminal com login."},
		{"pull-not-found", service.ServiceStatus{State: "needs-image", Reason: "pull-not-found", Image: "nao/existe"}, info,
			"A imagem nao/existe não existe no registro (ou é privada)."},
		{"pull", service.ServiceStatus{State: "needs-image", Reason: "pull", Image: "a", Detail: "EOF"}, info, "O download da imagem a falhou: EOF."},
		{"building preset", service.ServiceStatus{State: "building", Detail: "package.json"}, info, "Instalando dependências (package.json)…"},
		{"building dockerfile", service.ServiceStatus{State: "building"}, info, "Construindo o Dockerfile…"},
		{"build", service.ServiceStatus{State: "failed", Reason: "build", Detail: "[3/4] RUN npm ci"}, info, "A construção falhou em [3/4] RUN npm ci; veja o console."},
		// O CLI que falha antes do primeiro passo não deixa passo para citar:
		// nada de "falhou em ;".
		{"build sem passo", service.ServiceStatus{State: "failed", Reason: "build"}, info, "A construção falhou; veja o console."},
		{"no-buildx", service.ServiceStatus{State: "failed", Reason: "no-buildx"}, info, "O Docker deste computador não tem o BuildKit (buildx); atualize o Docker Desktop."},
		{"starting", service.ServiceStatus{State: "starting"}, info, "Iniciando… esperando a porta 8080."},
		{"ready", service.ServiceStatus{State: "ready", ReadyMs: 312}, info, "No ar — porta 8080 dentro do contêiner (pronto em 312 ms)."},
		{"ready lento", service.ServiceStatus{State: "ready", ReadyMs: 42_100}, info, "No ar — porta 8080 dentro do contêiner (pronto em 42 s)."},
		{"not-listening", service.ServiceStatus{State: "failed", Reason: "not-listening"}, info,
			"O servidor não abriu a porta 8080 em 30 s. Ele precisa escutar em 0.0.0.0 (e não só em 127.0.0.1 ou ::1), na porta da variável PORT."},
		{"exit", service.ServiceStatus{State: "exited", Reason: "exit", ExitCode: intPtr(3)}, info, "O servidor saiu com o código 3. Veja o console."},
		{"memory", service.ServiceStatus{State: "exited", Reason: "memory", ExitCode: intPtr(137)}, info,
			"O servidor foi encerrado: passou do limite de memória (512 MiB) ou foi parado de fora."},
		{"engine-refused", service.ServiceStatus{State: "failed", Reason: "engine-refused", Detail: "invalid reference"}, info,
			"O Docker recusou o contêiner do serviço: invalid reference."},
		{"limit memória", service.ServiceStatus{State: "limit", Detail: "1152/1638"}, info,
			"Já há serviços usando 1152 MiB; o limite deste computador é 1638 MiB (40% da memória do Docker). Pare outro serviço ou diminua a memória."},
		{"limit memória podman", service.ServiceStatus{State: "limit", Engine: dommock.MockEnginePodman, Detail: "1152/1638"}, info,
			"Já há serviços usando 1152 MiB; o limite deste computador é 1638 MiB (40% da memória do Podman). Pare outro serviço ou diminua a memória."},
		{"limit teto", service.ServiceStatus{State: "limit"}, info, "Já há 8 serviços no ar."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := statusMessage(tc.st, tc.i, i18n.PtBR); got != tc.want {
				t.Fatalf("pt-BR:\n%q\nesperava\n%q", got, tc.want)
			}
			for _, l := range []i18n.Locale{i18n.En, i18n.Es} {
				got := statusMessage(tc.st, tc.i, l)
				if got == tc.want || got == "" || strings.Contains(got, "%!") {
					t.Fatalf("%s sem tradução: %q", l, got)
				}
			}
		})
	}
	// Todo estado tem frase (nenhum cai no nome cru).
	for _, s := range service.ServiceStates() {
		if got := statusMessage(service.ServiceStatus{State: s}, info, i18n.PtBR); got == s {
			t.Errorf("o estado %s não tem frase", s)
		}
	}
}

func TestEmulationWarning(t *testing.T) {
	if got := emulationWarning("x:1", i18n.En); got != "Image x:1: it will run emulated, more slowly." {
		t.Fatalf("aviso de emulação = %q", got)
	}
}

func TestStatusErrorHasRetryAfter(t *testing.T) {
	for state, want := range map[string]time.Duration{
		service.ServiceStateStarting: 2 * time.Second, service.ServiceStatePulling: 5 * time.Second,
		service.ServiceStateBuilding: 5 * time.Second, service.ServiceStateNoEngine: 5 * time.Second,
		service.ServiceStateExited: 0, service.ServiceStateNeedsImage: 0, service.ServiceStateNeedsApproval: 0,
	} {
		e := statusError(service.ServiceStatus{State: state}, messageInfo{})
		if e.Status != http.StatusServiceUnavailable || e.RetryAfter != want || e.State != state {
			t.Errorf("%s: %+v", state, e)
		}
	}
}

func TestDirectDialError(t *testing.T) {
	cases := []struct {
		err     error
		status  int
		snippet string
	}{
		{syscall.ECONNREFUSED, http.StatusBadGateway, "o serviço api não aceitou a conexão na porta 8080 (ele escuta em 0.0.0.0?)"},
		{os.ErrDeadlineExceeded, http.StatusGatewayTimeout, "o serviço api não aceitou a conexão em 5 s"},
		{context.DeadlineExceeded, http.StatusGatewayTimeout, "o serviço api não aceitou a conexão em 5 s"},
		{errors.New("http2: client conn not usable"), http.StatusBadGateway, "a ligação com o contêiner do serviço api caiu"},
	}
	for _, tc := range cases {
		var e *mockserver.ServiceError
		if !errors.As(dialError("api", 8080, tc.err), &e) || e.Status != tc.status || e.State != service.ServiceStateReady ||
			e.Message(i18n.PtBR) != tc.snippet {
			t.Errorf("%v → %+v (%q)", tc.err, e, func() string {
				if e == nil || e.Message == nil {
					return ""
				}
				return e.Message(i18n.PtBR)
			}())
		}
	}
	// Textos do catálogo de internal/adapter/outbound/mockserver, nos três idiomas.
	if e := dialError("api", 8080, syscall.ECONNREFUSED).(*mockserver.ServiceError); e.Message(i18n.En) == e.Message(i18n.PtBR) ||
		e.Message(i18n.Es) == e.Message(i18n.PtBR) {
		t.Errorf("sem tradução: en %q es %q", e.Message(i18n.En), e.Message(i18n.Es))
	}
	if err := dialError("api", 8080, context.Canceled); !errors.Is(err, context.Canceled) {
		t.Errorf("o cancelado virou %v", err)
	}
	if e := connectionsExhaustedError("api"); e.RetryAfter != time.Second {
		t.Errorf("Retry-After das vagas = %v", e.RetryAfter)
	}
}

func TestServiceEnvAppliesPresetDefaultsUnderneath(t *testing.T) {
	svc := service.MockService{Mode: service.MockServiceModePreset, Preset: service.ServicePresetPython, Port: 9000,
		Env: []service.ServiceEnv{{Name: "PYTHONUNBUFFERED", Value: "0"}, {Name: "X", Value: "a=b"}}}
	got := serviceEnv(svc)
	want := [][2]string{{"PORT", "9000"}, {"HOME", "/tmp"}, {"PYTHONDONTWRITEBYTECODE", "1"}, {"PYTHONUNBUFFERED", "0"}, {"X", "a=b"}}
	if len(got) != len(want) {
		t.Fatalf("ambiente = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ambiente = %v, esperava %v", got, want)
		}
	}
	imgSvc := service.MockService{Mode: service.MockServiceModeImage, Preset: "", Port: 1}
	if got := serviceEnv(imgSvc); len(got) != 2 {
		t.Fatalf("no modo image, só PORT e HOME: %v", got)
	}
}

func TestServiceCommand(t *testing.T) {
	p := service.MockService{Mode: service.MockServiceModePreset, Preset: service.ServicePresetNode}
	if got := serviceCommand(p); strings.Join(got, " ") != "node server.js" {
		t.Fatalf("preset sem comando = %v", got)
	}
	p.Command = []string{"node", "--watch", "server.js"}
	if got := serviceCommand(p); len(got) != 3 {
		t.Fatalf("o da pessoa = %v", got)
	}
	if got := serviceCommand(service.MockService{Mode: service.MockServiceModeImage}); got != nil {
		t.Fatalf("imagem sem comando = %v; é o CMD dela", got)
	}
}

func TestRuntimeFingerprintIgnoresRouting(t *testing.T) {
	a := service.MockService{Name: "a", PathPrefix: "/a", CORS: "resqui", Image: "x", Port: 1,
		Files: []service.ServiceFile{{Path: "b", Content: "2"}, {Path: "a", Content: "1"}}}
	b := a
	b.Name, b.PathPrefix, b.CORS, b.StripPrefix, b.Position, b.Enabled, b.Approved = "b", "/b", "service", true, 3, true, true
	b.Files = []service.ServiceFile{{Path: "a", Content: "1", Size: 1}, {Path: "b", Content: "2"}}
	if runtimeFingerprint(a) != runtimeFingerprint(b) {
		t.Fatal("o roteamento mudou a impressão")
	}
	c := a
	c.Env = []service.ServiceEnv{{Name: "X", Value: "1"}}
	if runtimeFingerprint(a) == runtimeFingerprint(c) {
		t.Fatal("uma variável nova não mudou a impressão")
	}
}

func TestBuildSteps(t *testing.T) {
	p := &buildSteps{titles: map[string]string{}}
	for _, l := range []string{
		"#0 building with \"default\" instance using docker driver",
		"#4 [1/3] FROM docker.io/library/node",
		"#5 [2/3] COPY package.json ./",
		"#6 [3/3] RUN [\"npm\",\"ci\"]",
		"#6 1.2 npm ERR! code E404",
		"#5 DONE 0.1s",
		"#6 ERROR: process \"npm ci\" did not complete successfully: exit code: 1",
		"ERROR: failed to build",
	} {
		p.observe(l)
	}
	if got := p.failedStep(); got != `[3/3] RUN ["npm","ci"]` {
		t.Fatalf("passo = %q", got)
	}
	podman := &buildSteps{titles: map[string]string{}}
	podman.observe("STEP 2/3: RUN false")
	podman.observe("Error: building at STEP \"RUN false\": exit status 1")
	if got := podman.failedStep(); got != "STEP 2/3: RUN false" {
		t.Fatalf("passo no Podman = %q", got)
	}
}

// Garante paridade entre as frases do console e as da tela (servicos.ts).
// A tela é a referência; ficam de fora apenas mensagens com layout próprio
// na interface (botão de baixar, comando em bloco e estado desligado).
func TestServerMessagesMatchUI(t *testing.T) {
	// Valores que não aparecem em nenhum outro lugar das frases: voltam a
	// ser os parâmetros do texto da tela.
	const port, seconds = 4321, 97
	info := messageInfo{port: port, readyTimeout: seconds}
	type testCase struct {
		name string
		text func(i18n.Locale) string
	}
	cases := []testCase{
		{"stopped/port-off", func(l i18n.Locale) string {
			return statusMessage(service.ServiceStatus{State: service.ServiceStateStopped, Reason: service.ServiceReasonPortOff}, info, l)
		}},
		{"sleeping", func(l i18n.Locale) string {
			return statusMessage(service.ServiceStatus{State: service.ServiceStateSleeping}, info, l)
		}},
		{"needs-approval", func(l i18n.Locale) string {
			return statusMessage(service.ServiceStatus{State: service.ServiceStateNeedsApproval}, info, l)
		}},
		{"untrusted", func(l i18n.Locale) string {
			return statusMessage(service.ServiceStatus{State: service.ServiceStateUntrusted}, info, l)
		}},
		{"not-listening", func(l i18n.Locale) string {
			return statusMessage(service.ServiceStatus{State: service.ServiceStateFailed, Reason: service.ServiceReasonNotListening}, info, l)
		}},
	}
	for _, l := range []i18n.Locale{i18n.PtBR, i18n.En, i18n.Es} {
		b, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "web", "src", "i18n", "locales", string(l), "servicos.ts"))
		if err != nil {
			t.Fatalf("textos da tela em %s: %v", l, err)
		}
		uiText := string(b)
		for _, tc := range cases {
			serverText := tc.text(l)
			// O texto da tela é um modelo: os números voltam a ser os nomes
			// dos parâmetros dele.
			tmpl := strings.ReplaceAll(serverText, strconv.Itoa(port), "${porta}")
			tmpl = strings.ReplaceAll(tmpl, strconv.Itoa(seconds), "${segundos}")
			if !strings.Contains(uiText, tmpl) {
				t.Errorf("%s, %s: o servidor diz %q, que não está nos textos da tela", l, tc.name, serverText)
			}
		}
	}
}
