package containerservice

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/mockserver"
	"github.com/lasfh/resqui/internal/adapter/outbound/oci"
	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/service"
)

// request faz um GET pelo transporte da conexão, como a porta do mock faria.
func request(t *testing.T, c *mockserver.Connection, path string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, "http://servico"+path, nil)
	resp, err := c.Transport.RoundTrip(req)
	if err != nil {
		t.Fatalf("pedido pelo túnel falhou: %v", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// requireServiceError confere que err é *mockserver.ServiceError e o devolve.
func requireServiceError(t *testing.T, err error) *mockserver.ServiceError {
	t.Helper()
	var e *mockserver.ServiceError
	if !errors.As(err, &e) {
		t.Fatalf("erro %v (%T), esperava *mock.ErroDoServico", err, err)
	}
	return e
}

func TestConnectStartsSleepingServiceAndProxies(t *testing.T) {
	b := newHarness(t)
	b.service("api")
	if st := b.m.Status("api"); st.State != service.ServiceStateSleeping {
		t.Fatalf("estado antes do primeiro pedido = %+v, esperava sleeping", st)
	}
	if n := b.openCount(); n != 0 {
		t.Fatalf("o motor foi achado %d vezes antes de qualquer pedido; a abertura não acorda o motor (D14)", n)
	}
	c, err := b.m.Connect(context.Background(), "api")
	if err != nil {
		t.Fatalf("Conectar: %v", err)
	}
	defer c.Release()
	if status, body := request(t, c, "/ok"); status != 200 || body != "ok" {
		t.Fatalf("pedido pelo serviço = %d %q", status, body)
	}
	st := b.m.Status("api")
	if st.State != service.ServiceStateReady || st.Engine != dommock.MockEngineDocker {
		t.Fatalf("estado depois do pedido = %+v", st)
	}
	if got := b.requestedLong; len(got) != 1 || !got[0] {
		t.Fatalf("aberturas do motor = %v; a primeira tem o prazo longo", got)
	}
}

func TestConnectWaitsForStartupThenReturns503WithRetryAfter(t *testing.T) {
	b := newHarness(t)
	b.m.settings.requestWait = 150 * time.Millisecond
	b.eng.onStart = func(oci.ServiceSpec) fakeBehavior { return fakeBehavior{delay: time.Hour} }
	b.service("lento")
	start := time.Now()
	_, err := b.m.Connect(context.Background(), "lento")
	e := requireServiceError(t, err)
	if e.Status != http.StatusServiceUnavailable || e.State != service.ServiceStateStarting || e.RetryAfter != 2*time.Second {
		t.Fatalf("erro = %+v; esperava 503 starting com Retry-After 2 s", e)
	}
	if d := time.Since(start); d < 150*time.Millisecond {
		t.Fatalf("o pedido não esperou a subida: %v", d)
	}
	if got := e.Message(i18n.PtBR); got != "Iniciando… esperando a porta 8080." {
		t.Fatalf("texto = %q", got)
	}
}

func TestConnectWaitsForSlightlySlowServerAndResponds(t *testing.T) {
	b := newHarness(t)
	b.eng.onStart = func(oci.ServiceSpec) fakeBehavior { return fakeBehavior{delay: 200 * time.Millisecond} }
	b.service("api")
	c, err := b.m.Connect(context.Background(), "api")
	if err != nil {
		t.Fatalf("Conectar: %v", err)
	}
	c.Release()
	if st := b.m.Status("api"); st.ReadyMs < 200 {
		t.Fatalf("ReadyMs = %d, esperava pelo menos o atraso de 200 ms", st.ReadyMs)
	}
}

func TestServerNeverListeningFailsWithIPv6Hint(t *testing.T) {
	b := newHarness(t)
	b.eng.onStart = func(oci.ServiceSpec) fakeBehavior { return fakeBehavior{neverListen: true} }
	b.service("v6", func(s *service.MockService) { s.ReadyTimeoutSec = 1 })
	if err := b.m.Start(context.Background(), "v6"); err != nil {
		t.Fatal(err)
	}
	st := b.waitStatus("v6", service.ServiceStateFailed)
	if st.Reason != service.ServiceReasonNotListening {
		t.Fatalf("motivo = %q", st.Reason)
	}
	text := statusMessage(st, infoFor(b.st.services["v6"]), i18n.PtBR)
	if !strings.Contains(text, "::1") || !strings.Contains(text, "0.0.0.0") || !strings.Contains(text, "em 1 s") {
		t.Fatalf("frase do not-listening = %q", text)
	}
	if alive := b.eng.alive(); len(alive) != 0 {
		t.Fatalf("ficaram no ar: %v", alive)
	}
}

func TestExitedServerDoesNotAutoRestart(t *testing.T) {
	b := newHarness(t)
	b.eng.onStart = func(oci.ServiceSpec) fakeBehavior {
		return fakeBehavior{exitCode: 3, exitAfter: 100 * time.Millisecond}
	}
	b.service("sai")
	if err := b.m.Start(context.Background(), "sai"); err != nil {
		t.Fatal(err)
	}
	st := b.waitStatus("sai", service.ServiceStateExited)
	if st.Reason != service.ServiceReasonExit || st.ExitCode == nil || *st.ExitCode != 3 {
		t.Fatalf("estado = %+v; esperava exited/exit com código 3", st)
	}
	created := b.eng.countCalls("create ")
	_, err := b.m.Connect(context.Background(), "sai")
	e := requireServiceError(t, err)
	if e.State != service.ServiceStateExited || e.RetryAfter != 0 {
		t.Fatalf("pedido depois da saída = %+v", e)
	}
	if got := e.Message(i18n.PtBR); got != "O servidor saiu com o código 3. Veja o console." {
		t.Fatalf("texto = %q", got)
	}
	time.Sleep(50 * time.Millisecond)
	if n := b.eng.countCalls("create "); n != created {
		t.Fatalf("o serviço que saiu foi recriado sozinho (%d → %d criações): sem laço de reinício (D14)", created, n)
	}
	if alive := b.eng.alive(); len(alive) != 0 {
		t.Fatalf("ficaram no ar: %v", alive)
	}
}

func TestExit137ReportsMemoryReason(t *testing.T) {
	b := newHarness(t)
	b.eng.onStart = func(oci.ServiceSpec) fakeBehavior {
		return fakeBehavior{exitCode: 137, exitAfter: 100 * time.Millisecond}
	}
	b.service("oom", func(s *service.MockService) { s.MemoryMiB = 256 })
	_ = b.m.Start(context.Background(), "oom")
	st := b.waitStatus("oom", service.ServiceStateExited)
	if st.Reason != service.ServiceReasonMemory {
		t.Fatalf("motivo = %q, esperava memory", st.Reason)
	}
	if got := statusMessage(st, infoFor(b.st.services["oom"]), i18n.PtBR); !strings.Contains(got, "256 MiB") {
		t.Fatalf("frase = %q", got)
	}
}

func TestSaveWithoutRuntimeChangeDoesNotRestart(t *testing.T) {
	b := newHarness(t)
	svc := b.service("api", func(s *service.MockService) {
		s.Files = []service.ServiceFile{{Path: "a.txt", Content: "1"}}
	})
	_ = b.m.Start(context.Background(), "api")
	b.waitStatus("api", service.ServiceStateReady)
	svc.Name, svc.PathPrefix, svc.CORS, svc.StripPrefix, svc.Position = "outro-nome", "/outro", service.MockServiceCORSService, true, 7
	b.st.put(svc)
	b.m.Saved(context.Background(), svc)
	time.Sleep(100 * time.Millisecond)
	if n := b.eng.countCalls("create "); n != 1 {
		t.Fatalf("salvar só o nome, o prefixo e o CORS recriou o contêiner (%d criações)", n)
	}
	if st := b.m.Status("api"); st.State != service.ServiceStateReady {
		t.Fatalf("estado = %+v", st)
	}
}

// Alvos da geração com IA são usados só pela tela; alterá-los não recria o contêiner.
func TestSaveOnlyAITargetsDoesNotRestart(t *testing.T) {
	b := newHarness(t)
	svc := b.service("api", func(s *service.MockService) {
		s.Files = []service.ServiceFile{{Path: "a.txt", Content: "1"}}
		s.AITargets = []string{"r1"}
	})
	_ = b.m.Start(context.Background(), "api")
	b.waitStatus("api", service.ServiceStateReady)
	svc.AITargets = []string{"r2", "r3"}
	b.st.put(svc)
	b.m.Saved(context.Background(), svc)
	time.Sleep(100 * time.Millisecond)
	if n := b.eng.countCalls("create "); n != 1 {
		t.Fatalf("salvar só os alvos da geração recriou o contêiner (%d criações)", n)
	}
	if st := b.m.Status("api"); st.State != service.ServiceStateReady {
		t.Fatalf("estado = %+v", st)
	}
}

func TestSaveNewCodeRecreatesService(t *testing.T) {
	b := newHarness(t)
	svc := b.service("api", func(s *service.MockService) {
		s.Files = []service.ServiceFile{{Path: "a.txt", Content: "1"}}
	})
	_ = b.m.Start(context.Background(), "api")
	b.waitStatus("api", service.ServiceStateReady)
	first := b.eng.created[0].Name
	svc.Files = []service.ServiceFile{{Path: "b.txt", Content: "2"}}
	b.st.put(svc)
	b.m.Saved(context.Background(), svc)
	deadline := time.Now().Add(5 * time.Second)
	for b.eng.countCalls("create ") < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	b.waitStatus("api", service.ServiceStateReady)
	if n := b.eng.countCalls("remove " + first); n < 1 {
		t.Fatalf("o contêiner anterior não foi removido: %v", b.eng.calls)
	}
	b.eng.mu.Lock()
	tar := string(b.eng.copies[b.eng.created[1].Name])
	b.eng.mu.Unlock()
	if !strings.Contains(tar, "b.txt") || strings.Contains(tar, "a.txt") {
		t.Fatalf("o código copiado no salvamento = %q", tar)
	}
	c, err := b.m.Connect(context.Background(), "api")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Release()
	if status, _ := request(t, c, "/ok"); status != 200 {
		t.Fatalf("depois de salvar, o pedido deu %d", status)
	}
}

func TestChangePortRecreatesService(t *testing.T) {
	b := newHarness(t)
	svc := b.service("api")
	_ = b.m.Start(context.Background(), "api")
	b.waitStatus("api", service.ServiceStateReady)
	svc.Port = 9090
	b.st.put(svc)
	b.m.Saved(context.Background(), svc)
	deadline := time.Now().Add(5 * time.Second)
	for b.eng.countCalls("create ") < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	b.waitStatus("api", service.ServiceStateReady)
	if got := b.eng.created[1].Port; got != 9090 {
		t.Fatalf("porta do contêiner novo = %d, esperava 9090", got)
	}
	if alive := b.eng.alive(); len(alive) != 1 {
		t.Fatalf("no ar = %v; esperava só o serviço novo", alive)
	}
}

func TestEnvFileRemovedEvenWhenCreateFails(t *testing.T) {
	for _, shouldFail := range []bool{false, true} {
		b := newHarness(t)
		if shouldFail {
			b.eng.failCreate = oci.NewFailure(dommock.MockIsolationReasonEngineError, dommock.MockEngineDocker, "invalid reference format")
		}
		b.service("env", func(s *service.MockService) {
			s.Env = []service.ServiceEnv{{Name: "SEGREDO", Value: "v4l0r", Secret: true}}
		})
		_ = b.m.Start(context.Background(), "env")
		if shouldFail {
			st := b.waitStatus("env", service.ServiceStateFailed)
			if st.Reason != service.ServiceReasonEngineRefused || !strings.Contains(st.Detail, "invalid reference") {
				t.Fatalf("estado = %+v", st)
			}
		} else {
			b.waitStatus("env", service.ServiceStateReady)
		}
		b.eng.mu.Lock()
		envFiles, envs := b.eng.envFiles, b.eng.envs
		b.eng.mu.Unlock()
		if len(envFiles) != 1 || len(envs) != 1 {
			t.Fatalf("falhar=%v: %d arquivos de ambiente", shouldFail, len(envFiles))
		}
		if _, err := os.Stat(envFiles[0]); !os.IsNotExist(err) {
			t.Fatalf("falhar=%v: o --env-file ficou no disco (%v)", shouldFail, err)
		}
		if want := "PORT=8080\nHOME=/tmp\nSEGREDO=v4l0r\n"; envs[0] != want {
			t.Fatalf("falhar=%v: ambiente = %q", shouldFail, envs[0])
		}
	}
}

func TestApprovalAndTrustBlockStartup(t *testing.T) {
	b := newHarness(t)
	b.service("importado", func(s *service.MockService) { s.Approved = false })
	b.service("do-agente", func(s *service.MockService) { s.CollectionID = "ia" })
	for id, state := range map[string]string{"importado": service.ServiceStateNeedsApproval, "do-agente": service.ServiceStateUntrusted} {
		if st := b.m.Status(id); st.State != state {
			t.Fatalf("%s: estado = %+v, esperava %s", id, st, state)
		}
		e := requireServiceError(t, b.m.Start(context.Background(), id))
		if e.Status != http.StatusConflict || e.State != state {
			t.Fatalf("%s: Start = %+v, esperava 409 %s", id, e, state)
		}
		_, err := b.m.Connect(context.Background(), id)
		if e := requireServiceError(t, err); e.Status != http.StatusServiceUnavailable || e.State != state {
			t.Fatalf("%s: Conectar = %+v", id, e)
		}
	}
	if n := b.openCount(); n != 0 {
		t.Fatalf("o motor foi procurado %d vezes para serviços que não podem subir", n)
	}
}

func TestImportedNeedsApprovalEvenWhenDisabled(t *testing.T) {
	for _, portUp := range []bool{true, false} {
		b := newHarness(t)
		b.ports.set("col", portUp)
		b.service("importado", func(s *service.MockService) { s.Enabled, s.Approved = false, false })
		if st := b.m.Status("importado"); st.State != service.ServiceStateNeedsApproval {
			t.Fatalf("porta ligada=%v: estado = %+v, esperava needs-approval", portUp, st)
		}
		if n := b.openCount(); n != 0 {
			t.Fatalf("o motor foi procurado %d vezes", n)
		}
	}
}

func TestStartWithPortOffWaitsForPort(t *testing.T) {
	b := newHarness(t)
	b.ports.set("col", false)
	b.service("api")
	for _, action := range []func(context.Context, string) error{b.m.Start, b.m.Restart} {
		if err := action(context.Background(), "api"); err != nil {
			t.Fatalf("ação com a porta desligada = %v, esperava nil", err)
		}
		st := b.m.Status("api")
		if st.State != service.ServiceStateStopped || st.Reason != service.ServiceReasonPortOff {
			t.Fatalf("estado = %+v, esperava stopped/port-off", st)
		}
		if got := statusMessage(st, infoFor(b.st.services["api"]), i18n.PtBR); got != "Ligue o servidor mock para usar o serviço." {
			t.Fatalf("frase = %q", got)
		}
	}
	if n := b.openCount(); n != 0 {
		t.Fatalf("o motor foi procurado %d vezes com a porta desligada", n)
	}
	b.ports.set("col", true)
	b.m.OnPortStarted("col", true)
	b.waitStatus("api", service.ServiceStateReady)

	// Desligado pela pessoa: sem motivo, e o Start (sem a API ter ligado)
	// é recusado.
	b.service("off", func(s *service.MockService) { s.Enabled = false })
	if st := b.m.Status("off"); st.State != service.ServiceStateStopped || st.Reason != "" {
		t.Fatalf("desligado = %+v, esperava stopped sem motivo", st)
	}
	e := requireServiceError(t, b.m.Start(context.Background(), "off"))
	if e.Status != http.StatusConflict || e.Message(i18n.PtBR) != "Desligado." {
		t.Fatalf("Start do desligado = %+v %q", e, e.Message(i18n.PtBR))
	}

	// De agente, com a porta desligada: é o untrusted que vale (ligar o mock
	// não o faria rodar), e o Start é recusado.
	b.ports.set("ia", false)
	b.service("agente", func(s *service.MockService) { s.CollectionID = "ia" })
	if e := requireServiceError(t, b.m.Start(context.Background(), "agente")); e.State != service.ServiceStateUntrusted {
		t.Fatalf("Start do de agente com a porta desligada = %+v", e)
	}
}

// TestPortStoppedMarksEnabledAsPortOff: desligar o mock da coleção
// para o serviço no ar, e o estado diz por quê (port-off) — o desligado
// continua "Desligado.".
func TestPortStoppedMarksEnabledAsPortOff(t *testing.T) {
	b := newHarness(t)
	b.service("api")
	b.service("off", func(s *service.MockService) { s.Enabled = false })
	_ = b.m.Start(context.Background(), "api")
	b.waitStatus("api", service.ServiceStateReady)
	_ = b.m.Status("off")
	b.ports.set("col", false)
	b.m.OnPortStopped("col")
	st := b.waitStatus("api", service.ServiceStateStopped)
	if st.Reason != service.ServiceReasonPortOff {
		t.Fatalf("ligado com a porta desligada = %+v", st)
	}
	if st := b.m.Status("off"); st.State != service.ServiceStateStopped || st.Reason != "" {
		t.Fatalf("desligado = %+v", st)
	}
	// O stopped vem antes de a parada rodar, de propósito
	// (TestPortStoppedUpdatesStatusBeforeStopRuns): os contêineres
	// saem logo depois.
	b.waitNoneRunning()
}

func TestMissingEngineReportsNoEngineAndBacksOff(t *testing.T) {
	b := newHarness(t)
	b.openErr = oci.NewFailure(dommock.MockIsolationReasonEngineDown, dommock.MockEngineDocker, "")
	b.service("api")
	_, err := b.m.Connect(context.Background(), "api")
	e := requireServiceError(t, err)
	if e.State != service.ServiceStateNoEngine || e.RetryAfter != 5*time.Second {
		t.Fatalf("erro = %+v", e)
	}
	if got := e.Message(i18n.PtBR); got != "Os serviços não sobem: o Docker não está rodando. Os mocks fixos e em JavaScript continuam funcionando." {
		t.Fatalf("texto = %q", got)
	}
	st := b.m.Status("api")
	if st.Reason != dommock.MockIsolationReasonEngineDown {
		t.Fatalf("motivo = %q", st.Reason)
	}
	// Durante o recuo, nenhum pedido fala com o motor.
	for range 3 {
		_, _ = b.m.Connect(context.Background(), "api")
	}
	if n := b.openCount(); n != 1 {
		t.Fatalf("o motor foi procurado %d vezes durante o recuo", n)
	}
	// Depois do recuo, o motor volta e o pedido sobe o serviço.
	b.mu.Lock()
	b.openErr = nil
	b.mu.Unlock()
	time.Sleep(350 * time.Millisecond)
	c, err := b.m.Connect(context.Background(), "api")
	if err != nil {
		t.Fatalf("Conectar depois do recuo: %v", err)
	}
	c.Release()
	if got := b.requestedLong; len(got) != 2 || !got[1] {
		t.Fatalf("aberturas = %v; depois de uma falha, a próxima ainda tem o prazo longo", got)
	}
}

func TestMissingImageNeedsImageAndPullStartsService(t *testing.T) {
	b := newHarness(t)
	b.eng.pullResult = make(chan error, 1)
	b.service("api", func(s *service.MockService) { s.Image = "node:lts-alpine" })
	_ = b.m.Start(context.Background(), "api")
	st := b.waitStatus("api", service.ServiceStateNeedsImage)
	if st.Image != "node:lts-alpine" {
		t.Fatalf("imagem que falta = %q", st.Image)
	}
	if err := b.m.Pull(context.Background(), "api", "node:lts-alpine"); err != nil {
		t.Fatal(err)
	}
	if st := b.m.Status("api"); st.State != service.ServiceStatePulling {
		t.Fatalf("estado durante o download = %+v", st)
	}
	// Um por vez no Resqui.
	b.service("outro")
	e := requireServiceError(t, b.m.Pull(context.Background(), "outro", "python:3-alpine"))
	if e.Status != http.StatusConflict || e.State != service.ServiceStatePulling {
		t.Fatalf("segundo download = %+v", e)
	}
	b.eng.pullResult <- nil
	b.waitStatus("api", service.ServiceStateReady)
}

func TestFailedPullReportsReason(t *testing.T) {
	b := newHarness(t)
	b.eng.pullResult = make(chan error, 1)
	b.service("api", func(s *service.MockService) { s.Image = "privado.exemplo/app:1" })
	_ = b.m.Pull(context.Background(), "api", "privado.exemplo/app:1")
	b.eng.pullResult <- &pullError{reason: service.ServiceReasonPullAuth, detail: "unauthorized"}
	st := b.waitStatus("api", service.ServiceStateNeedsImage)
	if st.Reason != service.ServiceReasonPullAuth || st.Image != "privado.exemplo/app:1" {
		t.Fatalf("estado = %+v", st)
	}
	if got := statusMessage(st, messageInfo{}, i18n.PtBR); !strings.Contains(got, "docker pull privado.exemplo/app:1") {
		t.Fatalf("frase = %q", got)
	}
}

func TestCancelPullReturnsToNeedsImage(t *testing.T) {
	b := newHarness(t)
	b.eng.pullResult = make(chan error)
	b.service("api", func(s *service.MockService) { s.Image = "node:lts-alpine" })
	_ = b.m.Pull(context.Background(), "api", "node:lts-alpine")
	b.m.CancelPull("api")
	st := b.waitStatus("api", service.ServiceStateNeedsImage)
	if st.Reason != "" {
		t.Fatalf("motivo depois de cancelar = %q", st.Reason)
	}
	if err := b.m.Pull(context.Background(), "api", "node:lts-alpine"); err != nil {
		t.Fatalf("o download cancelado não liberou a vez: %v", err)
	}
}

func TestPresetWithManifestBuildsOnlyWhenManifestChanges(t *testing.T) {
	b := newHarness(t)
	b.eng.addImage("node:lts-alpine", "sha256:node", "")
	svc := b.service("api", func(s *service.MockService) {
		s.Mode, s.Preset, s.Image = service.MockServiceModePreset, service.ServicePresetNode, "node:lts-alpine"
		s.Files = []service.ServiceFile{{Path: "package.json", Content: `{"dependencies":{"ws":"8"}}`}, {Path: "server.js", Content: "1"}}
	})
	_ = b.m.Start(context.Background(), "api")
	b.waitStatus("api", service.ServiceStateReady)
	if n := b.eng.countCalls("build "); n != 1 {
		t.Fatalf("construções = %d", n)
	}
	b.eng.mu.Lock()
	c, df := b.eng.builds[0], b.eng.dockerfiles[0]
	b.eng.mu.Unlock()
	if !c.Internet || !strings.HasPrefix(c.Tag, oci.ServiceContainerPrefix) {
		t.Fatalf("construção = %+v", c)
	}
	want := "FROM node:lts-alpine\nWORKDIR /app\nCOPY package.json ./\nRUN [\"npm\",\"install\",\"--omit=dev\"]\n"
	if df != want {
		t.Fatalf("Dockerfile gerado = %q, esperava %q", df, want)
	}
	if created := b.eng.created[0]; created.Image != "sha256:construida-"+c.Tag || created.Workdir != "/app" {
		t.Fatalf("o serviço não roda a imagem construída: %+v", created)
	}
	// Só o código mudou: nada de construir de novo.
	svc.Files[1].Content = "2"
	b.st.put(svc)
	b.m.Saved(context.Background(), svc)
	deadline := time.Now().Add(5 * time.Second)
	for b.eng.countCalls("create ") < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	b.waitStatus("api", service.ServiceStateReady)
	if n := b.eng.countCalls("build "); n != 1 {
		t.Fatalf("mudar só o código reconstruiu (%d construções)", n)
	}
}

func TestFailedBuildReportsStep(t *testing.T) {
	b := newHarness(t)
	b.eng.failBuild = "#5 0.512 npm ERR! 404"
	b.eng.addImage("node:lts-alpine", "sha256:node", "")
	b.service("api", func(s *service.MockService) {
		s.Mode, s.Preset, s.Image = service.MockServiceModePreset, service.ServicePresetNode, "node:lts-alpine"
		s.Files = []service.ServiceFile{{Path: "package.json", Content: "{}"}}
	})
	_ = b.m.Start(context.Background(), "api")
	st := b.waitStatus("api", service.ServiceStateFailed)
	if st.Reason != service.ServiceReasonBuild || st.Detail != `[2/3] RUN ["npm","ci"]` {
		t.Fatalf("estado = %+v", st)
	}
	_, backlog, _, _, _, cancel := b.m.Subscribe("api", 0, i18n.PtBR)
	defer cancel()
	found := false
	for _, l := range backlog {
		found = found || (l.Src == service.ServiceLogResqui && strings.Contains(l.Text, "npm ERR! 404"))
	}
	if !found {
		t.Fatalf("a saída da construção não foi ao console: %+v", backlog)
	}
}

func TestSaveAgainCancelsOngoingBuild(t *testing.T) {
	b := newHarness(t)
	b.eng.blockBuild = make(chan struct{})
	b.eng.addImage("node:lts-alpine", "sha256:node", "")
	svc := b.service("api", func(s *service.MockService) {
		s.Mode, s.Preset, s.Image = service.MockServiceModePreset, service.ServicePresetNode, "node:lts-alpine"
		s.Files = []service.ServiceFile{{Path: "package.json", Content: "{}"}}
	})
	_ = b.m.Start(context.Background(), "api")
	b.waitStatus("api", service.ServiceStateBuilding)
	if st := b.m.Status("api"); st.Detail != "package.json" {
		t.Fatalf("building sem o manifesto: %+v", st)
	}
	svc.Files[0].Content = `{"name":"x"}`
	b.st.put(svc)
	b.eng.mu.Lock()
	b.eng.blockBuild = nil
	b.eng.mu.Unlock()
	b.m.Saved(context.Background(), svc)
	b.waitStatus("api", service.ServiceStateReady)
	if n := b.eng.countCalls("build "); n != 2 {
		t.Fatalf("construções = %d; a primeira (cancelada) e a do salvamento novo", n)
	}
}

func TestDockerfilePassedVerbatimToBuilder(t *testing.T) {
	b := newHarness(t)
	original := "# syntax=docker/dockerfile:1\nFROM alpine:3\nCOPY <<EOF /x\noi\nEOF\nCOPY dado.txt /dado.txt\n"
	b.service("df", func(s *service.MockService) {
		s.Mode, s.Image, s.Dockerfile = service.MockServiceModeDockerfile, "", "docker/Dockerfile"
		s.Files = []service.ServiceFile{{Path: "docker/Dockerfile", Content: original}, {Path: "dado.txt", Content: "construído"}}
	})
	_ = b.m.Start(context.Background(), "df")
	b.waitStatus("df", service.ServiceStateReady)
	b.eng.mu.Lock()
	c, df, buildCtx := b.eng.builds[0], b.eng.dockerfiles[0], b.eng.contexts[0]
	b.eng.mu.Unlock()
	if df != original {
		t.Fatalf("o construtor recebeu %q; queria o Dockerfile da pessoa como está", df)
	}
	if c.Dockerfile != filepath.Join(c.Dir, "docker", "Dockerfile") {
		t.Fatalf("-f %s; queria o Dockerfile dentro do contexto %s", c.Dockerfile, c.Dir)
	}
	if len(buildCtx) != 2 || buildCtx["docker/Dockerfile"] != original || buildCtx["dado.txt"] != "construído" {
		t.Fatalf("contexto = %q; queria todos os arquivos do serviço", buildCtx)
	}
	if n := b.eng.countCalls("inspect alpine:3"); n != 0 {
		t.Fatalf("a base foi procurada no computador antes da construção (%d vezes)", n)
	}
	if n := b.eng.countCalls("build "); n != 1 {
		t.Fatalf("construções = %d", n)
	}
}

func TestDockerfileBuildsWithoutCopyingCode(t *testing.T) {
	b := newHarness(t)
	b.service("df", func(s *service.MockService) {
		s.Mode, s.Image = service.MockServiceModeDockerfile, ""
		s.Files = []service.ServiceFile{{Path: "Dockerfile", Content: "FROM imagem-de-teste:1\nCOPY . /srv\n"}, {Path: "x.sh", Content: "#!/bin/sh", Executable: true}}
	})
	_ = b.m.Start(context.Background(), "df")
	b.waitStatus("df", service.ServiceStateReady)
	if n := b.eng.countCalls("copy "); n != 0 {
		t.Fatalf("no modo dockerfile o código vai na imagem; houve %d cp", n)
	}
	if b.eng.created[0].Workdir != "" {
		t.Fatalf("--workdir no modo dockerfile trocaria o WORKDIR do Dockerfile: %q", b.eng.created[0].Workdir)
	}
}

func TestMissingBuildxAsksToUpdate(t *testing.T) {
	b := newHarness(t)
	b.eng.noBuildx = true
	b.service("df", func(s *service.MockService) {
		s.Mode, s.Image = service.MockServiceModeDockerfile, ""
		s.Files = []service.ServiceFile{{Path: "Dockerfile", Content: "FROM imagem-de-teste:1\n"}}
	})
	_ = b.m.Start(context.Background(), "df")
	if st := b.waitStatus("df", service.ServiceStateFailed); st.Reason != service.ServiceReasonNoBuildx {
		t.Fatalf("estado = %+v", st)
	}
}

func TestPortStartedFromMCPSleepsAndFromUIStarts(t *testing.T) {
	b := newHarness(t)
	b.ports.set("col", false)
	b.service("a")
	b.service("b", func(s *service.MockService) { s.Enabled = false })
	if st := b.m.Status("a"); st.State != service.ServiceStateStopped {
		t.Fatalf("com a porta desligada = %+v", st)
	}
	b.ports.set("col", true)
	b.m.OnPortStarted("col", false)
	b.waitStatus("a", service.ServiceStateSleeping)
	if n := b.openCount(); n != 0 {
		t.Fatalf("ligar a porta pelo MCP acordou o motor")
	}
	b.m.OnPortStarted("col", true)
	b.waitStatus("a", service.ServiceStateReady)
	if st := b.m.Status("b"); st.State != service.ServiceStateStopped {
		t.Fatalf("o desligado = %+v", st)
	}
	b.ports.set("col", false)
	b.m.OnPortStopped("col")
	b.waitStatus("a", service.ServiceStateStopped)
	// O stopped vem antes de a parada rodar; os contêineres saem depois.
	b.waitNoneRunning()
}

func TestRestartingPortFromUIStartsExitedService(t *testing.T) {
	b := newHarness(t)
	first := true
	b.eng.onStart = func(oci.ServiceSpec) fakeBehavior {
		if first {
			first = false
			return fakeBehavior{exitCode: 1, exitAfter: 50 * time.Millisecond}
		}
		return fakeBehavior{}
	}
	b.service("api")
	_ = b.m.Start(context.Background(), "api")
	b.waitStatus("api", service.ServiceStateExited)
	b.m.OnPortStarted("col", true)
	b.waitStatus("api", service.ServiceStateReady)
}

// Regressão: desligar e religar a porta rapidamente (parada ainda na fila)
// deve marcar starting imediatamente e subir o serviço.
func TestStoppingAndRestartingPortImmediatelyStartsService(t *testing.T) {
	b := newHarness(t)
	b.service("api")
	_ = b.m.Start(context.Background(), "api")
	b.waitStatus("api", service.ServiceStateReady)
	b.eng.mu.Lock()
	b.eng.onStart = func(oci.ServiceSpec) fakeBehavior { return fakeBehavior{delay: 100 * time.Millisecond} }
	b.eng.mu.Unlock()

	b.ports.set("col", false)
	b.m.OnPortStopped("col")
	b.ports.set("col", true)
	b.m.OnPortStarted("col", true)
	if st := b.m.unit("api", "").status(); st.State != service.ServiceStateStarting {
		t.Fatalf("logo depois de religar = %s/%s; queria starting", st.State, st.Reason)
	}
	// O pedido do meio-tempo espera a subida, em vez da frase da porta.
	conn, err := b.m.Connect(context.Background(), "api")
	if err != nil {
		t.Fatalf("Conectar durante a subida: %v", err)
	}
	conn.Release()
	b.waitStatus("api", service.ServiceStateReady)
	if alive := b.eng.alive(); len(alive) != 1 {
		t.Fatalf("no ar: %v; queria o serviço", alive)
	}
}

// Regressão: o estado muda para stopped/port-off antes de a parada concluir
// para que leituras logo após o PUT não vejam ready.
func TestPortStoppedUpdatesStatusBeforeStopRuns(t *testing.T) {
	b := newHarness(t)
	b.service("api")
	b.service("desligado", func(s *service.MockService) { s.Enabled = false })
	_ = b.m.Start(context.Background(), "api")
	b.waitStatus("api", service.ServiceStateReady)
	_, _, _, _, ch, cancel := b.m.Subscribe("api", 0, i18n.PtBR)
	defer cancel()

	u := b.m.unit("api", "")
	u.turn.Lock() // a parada fica na fila, como enquanto os contêineres saem
	b.ports.set("col", false)
	b.m.OnPortStopped("col")

	if st := b.m.Status("api"); st.State != service.ServiceStateStopped || st.Reason != service.ServiceReasonPortOff {
		u.turn.Unlock()
		t.Fatalf("logo depois de desligar a porta = %s/%s; queria stopped/port-off", st.State, st.Reason)
	}
	if st := b.m.Status("desligado"); st.State != service.ServiceStateStopped || st.Reason != "" {
		u.turn.Unlock()
		t.Fatalf("o serviço desligado pela pessoa = %s/%s; queria stopped sem motivo", st.State, st.Reason)
	}
	if alive := b.eng.alive(); len(alive) != 1 {
		u.turn.Unlock()
		t.Fatalf("no ar antes de a parada rodar: %v; queria o serviço ainda lá", alive)
	}
	// O assinante do SSE recebe o estado novo já, sem esperar a parada.
	received := false
	for !received {
		select {
		case ev := <-ch:
			if ev.Status != nil && ev.Status.State == service.ServiceStateStopped {
				if ev.Status.Reason != service.ServiceReasonPortOff {
					u.turn.Unlock()
					t.Fatalf("o SSE recebeu %s/%s; queria stopped/port-off", ev.Status.State, ev.Status.Reason)
				}
				received = true
			}
		case <-time.After(2 * time.Second):
			u.turn.Unlock()
			t.Fatal("o SSE não recebeu o stopped antes de a parada rodar")
		}
	}
	u.turn.Unlock()

	deadline := time.Now().Add(5 * time.Second)
	for len(b.eng.alive()) != 0 {
		if time.Now().After(deadline) {
			t.Fatalf("a parada não tirou os contêineres: %v", b.eng.alive())
		}
		time.Sleep(5 * time.Millisecond)
	}
	if st := b.m.Status("api"); st.State != service.ServiceStateStopped || st.Reason != service.ServiceReasonPortOff {
		t.Fatalf("depois da parada = %s/%s; queria stopped/port-off", st.State, st.Reason)
	}
	// A frase da porta vai ao console uma vez: a parada, quando roda, acha o
	// mesmo estado e não a repete.
	_, backlog, _, _, _, closeSub := b.m.Subscribe("api", 0, i18n.PtBR)
	closeSub()
	count := 0
	for _, l := range backlog {
		if l.Text == "Ligue o servidor mock para usar o serviço." {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("a frase da porta desligada apareceu %d vezes no console; queria 1", count)
	}
}

// O MCP religa a porta enquanto a parada do desligar ainda está na fila: a
// tarefa dele não cancela a parada, e as duas podem rodar em qualquer ordem.
// No fim, com a porta ligada, o serviço dorme — nunca "port-off". A ordem
// entre as duas tarefas é a do agendador, por isso a cena se repete.
func TestRestartingFromMCPWithStopQueuedEndsSleeping(t *testing.T) {
	b := newHarness(t)
	b.service("api")
	u := b.m.unit("api", "")
	for i := range 10 {
		_ = b.m.Start(context.Background(), "api")
		b.waitStatus("api", service.ServiceStateReady)

		u.turn.Lock()
		b.ports.set("col", false)
		b.m.OnPortStopped("col")
		b.ports.set("col", true)
		b.m.OnPortStarted("col", false)
		u.turn.Unlock()

		// A parada já rodou quando a marca sai; o que estava no ar, saiu.
		deadline := time.Now().Add(5 * time.Second)
		for {
			u.mu.Lock()
			stopping := u.stopping
			u.mu.Unlock()
			if !stopping && len(b.eng.alive()) == 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("volta %d: a parada não terminou (no ar: %v)", i, b.eng.alive())
			}
			time.Sleep(5 * time.Millisecond)
		}
		// A tarefa do MCP, se ficou por último, termina logo depois. Lido do
		// estado guardado, e não pelo Status: o Status recalcula o repouso
		// com a porta de agora e esconderia o "port-off" que o SSE recebeu.
		for {
			st := u.status()
			if st.State == service.ServiceStateSleeping {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("volta %d: estado = %s/%s; queria sleeping com a porta religada", i, st.State, st.Reason)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
}

func TestStopStopsAndRemoves(t *testing.T) {
	b := newHarness(t)
	b.service("api")
	_ = b.m.Start(context.Background(), "api")
	b.waitStatus("api", service.ServiceStateReady)
	_ = b.st.SetServiceEnabled(context.Background(), "api", false)
	if err := b.m.Stop(context.Background(), "api"); err != nil {
		t.Fatal(err)
	}
	if st := b.m.Status("api"); st.State != service.ServiceStateStopped {
		t.Fatalf("estado = %+v", st)
	}
	if alive := b.eng.alive(); len(alive) != 0 {
		t.Fatalf("ficaram no ar: %v", alive)
	}
	if got := statusMessage(b.m.Status("api"), infoFor(b.st.services["api"]), i18n.PtBR); got != "Desligado." {
		t.Fatalf("frase = %q", got)
	}
}

func TestRemoveCollectionStopsAndCleans(t *testing.T) {
	b := newHarness(t)
	b.service("a")
	b.service("b")
	_ = b.m.Start(context.Background(), "a")
	b.waitStatus("a", service.ServiceStateReady)
	_ = b.m.Status("b")
	b.m.RemoveCollection("col")
	if alive := b.eng.alive(); len(alive) != 0 {
		t.Fatalf("ficaram no ar: %v", alive)
	}
	if b.m.existing("a") != nil || b.m.existing("b") != nil {
		t.Fatal("as unidades da coleção apagada ficaram no gerente")
	}
	b.waitCleanups("a", "b")
}

func TestDeleteStopsCleansAndClosesConsole(t *testing.T) {
	b := newHarness(t)
	b.service("api")
	_ = b.m.Start(context.Background(), "api")
	b.waitStatus("api", service.ServiceStateReady)
	_, _, _, _, ch, cancel := b.m.Subscribe("api", 0, i18n.PtBR)
	defer cancel()
	if err := b.m.Delete(context.Background(), "api"); err != nil {
		t.Fatal(err)
	}
	if alive := b.eng.alive(); len(alive) != 0 {
		t.Fatalf("ficaram no ar: %v", alive)
	}
	for range ch {
	}
}

// Regressão: requisição já roteada enquanto a linha ainda sai do banco após
// Delete ou RemoveCollection não pode recriar nem subir o serviço apagado.
func TestDeletedServiceDoesNotRestartOnIncomingRequest(t *testing.T) {
	b := newHarness(t)
	b.service("api")
	_ = b.m.Start(context.Background(), "api")
	b.waitStatus("api", service.ServiceStateReady)
	_ = b.m.Delete(context.Background(), "api")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	cx, err := b.m.Connect(ctx, "api")
	cancel()
	if err == nil {
		cx.Release()
		t.Fatal("o Conectar do serviço apagado deu uma conexão")
	}
	e := requireServiceError(t, err)
	if e.Status != http.StatusNotFound || e.Message(i18n.PtBR) != "O serviço foi apagado." || e.Message(i18n.En) == e.Message(i18n.PtBR) {
		t.Fatalf("Conectar do apagado = %+v %q", e, e.Message(i18n.PtBR))
	}
	// As outras portas de entrada também não sobem nada: Start, Saved, a
	// porta religada pela tela.
	_ = b.m.Start(context.Background(), "api")
	b.m.Saved(context.Background(), b.st.services["api"])
	b.m.OnPortStarted("col", true)
	b.st.mu.Lock()
	delete(b.st.services, "api")
	b.st.mu.Unlock()
	time.Sleep(300 * time.Millisecond)
	if v := b.eng.alive(); len(v) > 0 {
		t.Fatalf("o serviço apagado voltou ao ar: %v", v)
	}
	if b.m.existing("api") != nil {
		t.Fatal("a unidade do serviço apagado voltou ao gerente")
	}

	// Apagar a coleção: a cascata leva as linhas depois, e um pedido no meio
	// não sobe nada.
	b.service("a")
	_ = b.m.Start(context.Background(), "a")
	b.waitStatus("a", service.ServiceStateReady)
	b.m.RemoveCollection("col")
	if _, err := b.m.Connect(context.Background(), "a"); requireServiceError(t, err).Status != http.StatusNotFound {
		t.Fatalf("Conectar depois de apagar a coleção = %v", err)
	}
	time.Sleep(300 * time.Millisecond)
	if v := b.eng.alive(); len(v) > 0 {
		t.Fatalf("o serviço da coleção apagada voltou ao ar: %v", v)
	}
}

// TestQueuedStartForDeletedServiceDoesNotRun: uma subida que entrou na vez da unidade
// antes do Delete (um pedido que acordou o serviço) não põe nada no ar
// depois dele — o apagado é marcado antes da parada e conferido na vez.
func TestQueuedStartForDeletedServiceDoesNotRun(t *testing.T) {
	b := newHarness(t)
	b.service("api")
	u := b.m.unit("api", "col")
	u.turn.Lock() // a subida fica na fila
	u.mu.Lock()
	u.markStarting()
	u.mu.Unlock()
	u.schedule(false, u.startUp)
	b.m.markDeleted("api")
	u.turn.Unlock()
	if err := b.m.Delete(context.Background(), "api"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if v := b.eng.alive(); len(v) > 0 {
		t.Fatalf("a subida da fila pôs o apagado no ar: %v", v)
	}
	// O Delete procura o motor para limpar as imagens; a subida não chegou
	// a criar contêiner.
	if n := b.eng.countCalls("create "); n != 0 {
		t.Fatalf("a subida do apagado foi até o motor (%d chamadas)", n)
	}
}

func TestCloseStopsEverything(t *testing.T) {
	b := newHarness(t)
	b.service("a")
	b.service("b")
	_ = b.m.Start(context.Background(), "a")
	_ = b.m.Start(context.Background(), "b")
	b.waitStatus("a", service.ServiceStateReady)
	b.waitStatus("b", service.ServiceStateReady)
	root := b.m.session.root
	start := time.Now()
	b.m.Close()
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("Close levou %v", d)
	}
	if alive := b.eng.alive(); len(alive) != 0 {
		t.Fatalf("ficaram no ar: %v", alive)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("o diretório da sessão ficou: %v", err)
	}
}

func TestBudgetByMemoryAndMaxCount(t *testing.T) {
	b := newHarness(t)
	b.eng.mem = 4 << 30 // 40% = 1638 MiB
	b.service("a", func(s *service.MockService) { s.MemoryMiB = 1280 })
	b.service("b", func(s *service.MockService) { s.MemoryMiB = 512 })
	_ = b.m.Start(context.Background(), "a")
	b.waitStatus("a", service.ServiceStateReady)
	_ = b.m.Start(context.Background(), "b")
	st := b.waitStatus("b", service.ServiceStateLimit)
	if st.Detail != "1280/1638" {
		t.Fatalf("detalhe do limit = %q", st.Detail)
	}
	if got := statusMessage(st, messageInfo{}, i18n.PtBR); !strings.Contains(got, "1280 MiB") || !strings.Contains(got, "1638 MiB") {
		t.Fatalf("frase = %q", got)
	}
	// Parar o primeiro libera a vez do segundo.
	_ = b.st.SetServiceEnabled(context.Background(), "a", false)
	_ = b.m.Stop(context.Background(), "a")
	_ = b.m.Start(context.Background(), "b")
	b.waitStatus("b", service.ServiceStateReady)

	// Um serviço só cabe sempre, mesmo maior que os 40%.
	m := b.m
	u := newUnit(m, "grande", "col")
	m.mu.Lock()
	m.units["b"].reservedMiB = 0
	m.mu.Unlock()
	if _, ok := m.reserve(u, 4096, 1<<30); !ok {
		t.Fatal("um serviço sozinho tem de caber")
	}
	m.release(u)
	// O teto de 8 no ar.
	for i := range maxRunningServices {
		o := newUnit(m, "x"+string(rune('a'+i)), "col")
		m.mu.Lock()
		m.units[o.id] = o
		m.mu.Unlock()
		if _, ok := m.reserve(o, 128, 0); !ok {
			t.Fatalf("o %dº serviço não coube", i+1)
		}
	}
	st, ok := m.reserve(u, 128, 0)
	if ok || st.State != service.ServiceStateLimit || st.Detail != "" {
		t.Fatalf("o 9º = %+v %v", st, ok)
	}
	if got := statusMessage(st, messageInfo{}, i18n.PtBR); got != "Já há 8 serviços no ar." {
		t.Fatalf("frase = %q", got)
	}
}

func TestExhaustedSlotsReturn503Immediately(t *testing.T) {
	b := newHarness(t)
	b.service("api")
	var conns []*mockserver.Connection
	for range maxInFlightRequests {
		c, err := b.m.Connect(context.Background(), "api")
		if err != nil {
			t.Fatal(err)
		}
		conns = append(conns, c)
	}
	start := time.Now()
	_, err := b.m.Connect(context.Background(), "api")
	e := requireServiceError(t, err)
	if e.Status != http.StatusServiceUnavailable || e.RetryAfter != time.Second || time.Since(start) > time.Second {
		t.Fatalf("a vaga a mais = %+v", e)
	}
	conns[0].Release()
	conns[0].Release() // idempotente
	c, err := b.m.Connect(context.Background(), "api")
	if err != nil {
		t.Fatalf("depois de liberar: %v", err)
	}
	c.Release()
	for _, c := range conns[1:] {
		c.Release()
	}
}

func TestRecordWritesRequestLineWithoutQuery(t *testing.T) {
	b := newHarness(t)
	b.service("api")
	c, err := b.m.Connect(context.Background(), "api")
	if err != nil {
		t.Fatal(err)
	}
	c.Record("GET", "/x?token=segredo", 201, 12*time.Millisecond, 345)
	c.Release()
	_, backlog, _, _, _, cancel := b.m.Subscribe("api", 0, i18n.PtBR)
	defer cancel()
	last := backlog[len(backlog)-1]
	if last.Src != service.ServiceLogRequest || last.Text != "GET /x → 201 · 12 ms · 345 B" {
		t.Fatalf("linha do pedido = %+v", last)
	}
}

func TestConsoleReceivesServerOutputAcrossRestarts(t *testing.T) {
	b := newHarness(t)
	b.service("api")
	_ = b.m.Start(context.Background(), "api")
	b.waitStatus("api", service.ServiceStateReady)
	_ = b.m.Restart(context.Background(), "api")
	deadline := time.Now().Add(5 * time.Second)
	for b.eng.countCalls("create ") < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	b.waitStatus("api", service.ServiceStateReady)
	_, backlog, _, _, _, cancel := b.m.Subscribe("api", 0, i18n.PtBR)
	defer cancel()
	var stdouts, stderrs int
	for _, l := range backlog {
		switch {
		case l.Src == service.ServiceLogStdout && l.Text == "servidor falso iniciando":
			stdouts++
		case l.Src == service.ServiceLogStderr && l.Text == "aviso do servidor falso":
			stderrs++
		}
	}
	if stdouts != 2 || stderrs != 2 {
		t.Fatalf("linhas das duas vidas do servidor: stdout %d, stderr %d", stdouts, stderrs)
	}
}

func TestSubscribeReceivesLiveStatusesAndLines(t *testing.T) {
	b := newHarness(t)
	b.service("api")
	st, backlog, _, _, ch, cancel := b.m.Subscribe("api", 0, i18n.PtBR)
	defer cancel()
	if st.State != service.ServiceStateSleeping || len(backlog) == 0 {
		t.Fatalf("assinatura = %+v, %d linhas", st, len(backlog))
	}
	last := backlog[len(backlog)-1].Seq
	_ = b.m.Start(context.Background(), "api")
	timeout := time.After(5 * time.Second)
	var states []string
	for {
		select {
		case v := <-ch:
			if v.Status != nil {
				states = append(states, v.Status.State)
			}
			if v.Log != nil {
				if v.Log.Seq <= last {
					t.Fatalf("linha repetida ou fora de ordem: %d depois de %d", v.Log.Seq, last)
				}
				last = v.Log.Seq
			}
			if len(states) > 0 && states[len(states)-1] == service.ServiceStateReady {
				if states[0] != service.ServiceStateStarting {
					t.Fatalf("estados = %v", states)
				}
				return
			}
		case <-timeout:
			t.Fatalf("estados recebidos = %v", states)
		}
	}
}

func TestImageWithoutEngineExposesEngineStatus(t *testing.T) {
	b := newHarness(t)
	b.openErr = oci.NewFailure(dommock.MockIsolationReasonPermission, dommock.MockEngineDocker, "")
	_, err := b.m.Image(context.Background(), "node:lts-alpine")
	var noEng interface {
		EngineStatus() dommock.MockIsolationStatus
	}
	if !errors.As(err, &noEng) || noEng.EngineStatus().Reason != dommock.MockIsolationReasonPermission {
		t.Fatalf("erro = %v", err)
	}
	b.mu.Lock()
	b.openErr = nil
	b.mu.Unlock()
	time.Sleep(350 * time.Millisecond)
	info, err := b.m.Image(context.Background(), "imagem-de-teste:1")
	if err != nil || !info.Present {
		t.Fatalf("Image = %+v, %v", info, err)
	}
	imgs, err := b.m.LocalImages(context.Background())
	if err != nil || len(imgs) != 1 {
		t.Fatalf("LocalImages = %v, %v", imgs, err)
	}
}

// O Usuário escrito no serviço chega ao motor como veio (ele vira o --user);
// vazio, nenhum vai (TestContainerLabelsAndMarks confere esse caso).
func TestConfiguredUserPassedToEngine(t *testing.T) {
	b := newHarness(t)
	b.service("api", func(s *service.MockService) { s.User = " 1000:1000 " })
	_ = b.m.Start(context.Background(), "api")
	b.waitStatus("api", service.ServiceStateReady)
	if s := b.eng.created[0]; s.User != "1000:1000" {
		t.Fatalf("Usuario = %q", s.User)
	}
}

func TestContainerLabelsAndMarks(t *testing.T) {
	b := newHarness(t)
	b.m.c.ExtraLabels = [][2]string{{"dev.resqui.teste", "1"}}
	b.service("api")
	_ = b.m.Start(context.Background(), "api")
	b.waitStatus("api", service.ServiceStateReady)
	s := b.eng.created[0]
	if s.ServiceID != "api" || s.Instance == "" || s.PID != os.Getpid() || len(s.Extra) != 1 {
		t.Fatalf("marcas do serviço = %+v", s.Labels)
	}
	if !strings.HasPrefix(s.Name, oci.ServiceContainerPrefix) || len(s.Name) != len(oci.ServiceContainerPrefix)+12 {
		t.Fatalf("nome do serviço = %q", s.Name)
	}
	// Sem usuário escrito no serviço, nenhum vai ao motor: vale o da imagem.
	if s.User != "" || s.MemoryMiB != 512 || s.CPUs != 1 || s.Port != 8080 {
		t.Fatalf("serviço = %+v", s)
	}
}
