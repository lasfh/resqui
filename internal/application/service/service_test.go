package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/mockserver"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
	domsvc "github.com/lasfh/resqui/internal/domain/service"
	"github.com/lasfh/resqui/internal/domain/shared"
)

func TestNewServiceHasNoSideEffects(t *testing.T) {
	f := newFixture()
	if s := f.service(); s == nil {
		t.Fatal("NewService devolveu nil")
	}
	f.assertCalls(t)
	f.assertLog(t, 0)
}

func operations(ctx context.Context, viaMCP bool) map[string]func(*Service) error {
	return map[string]func(*Service) error{
		"ListPresets":  func(s *Service) error { _, err := s.ListPresets(ctx, viaMCP); return err },
		"InspectImage": func(s *Service) error { _, err := s.InspectImage(ctx, "x:1", viaMCP); return err },
		"ListImages":   func(s *Service) error { _, err := s.ListImages(ctx, viaMCP); return err },
		"List":         func(s *Service) error { _, err := s.List(ctx, "c1", viaMCP); return err },
		"Create": func(s *Service) error {
			_, err := s.Create(ctx, "c1", testService("", "", "novo", false), viaMCP)
			return err
		},
		"Get": func(s *Service) error { _, err := s.Get(ctx, "s1", viaMCP); return err },
		"Update": func(s *Service) error {
			_, err := s.Update(ctx, "s1", testService("", "", "api", false), viaMCP)
			return err
		},
		"Delete":     func(s *Service) error { return s.Delete(ctx, "s1", viaMCP) },
		"Approve":    func(s *Service) error { _, err := s.Approve(ctx, "s1", viaMCP); return err },
		"Start":      func(s *Service) error { _, err := s.Start(ctx, "s1", viaMCP); return err },
		"Stop":       func(s *Service) error { _, err := s.Stop(ctx, "s1", viaMCP); return err },
		"Restart":    func(s *Service) error { _, err := s.Restart(ctx, "s1", viaMCP); return err },
		"PullImage":  func(s *Service) error { _, err := s.PullImage(ctx, "s1", dto.PullRequest{}, viaMCP); return err },
		"CancelPull": func(s *Service) error { _, err := s.CancelPull(ctx, "s1", viaMCP); return err },
		"Subscribe": func(s *Service) error {
			_, _, _, _, _, _, err := s.Subscribe(ctx, "s1", 0, i18n.PtBR, viaMCP)
			return err
		},
	}
}

func TestAllOperationsRejectMCPAndMissingManager(t *testing.T) {
	if n := len(operations(t.Context(), false)); n != 15 {
		t.Fatalf("a lista tem %d operações, quer as 15 do serviço", n)
	}
	for name, call := range operations(t.Context(), true) {
		t.Run(name+" pelo MCP", func(t *testing.T) {
			for _, withManager := range []bool{true, false} {
				f := newFixture()
				if !withManager {
					f.manager = nil
				}
				assertFailure(t, call(f.service()), apperr.Forbidden, "o cliente MCP não pode ver nem mexer nos serviços em contêiner")
				f.assertCalls(t)
			}
		})
	}
	for name, call := range operations(t.Context(), false) {
		t.Run(name+" sem gerente", func(t *testing.T) {
			f := newFixture()
			f.manager = nil
			err := call(f.service())
			assertFailure(t, err, apperr.Unavailable, "os serviços em contêiner não estão disponíveis nesta compilação")
			// É o erro que a geração com IA também responde: o mesmo valor.
			if !errors.Is(err, ErrUnavailable) {
				t.Errorf("o erro não é o ErrUnavailable: %v", err)
			}
			f.assertCalls(t)
		})
		t.Run(name+" pela tela", func(t *testing.T) {
			f := newFixture()
			if err := call(f.service()); err != nil {
				t.Errorf("recusado: %v", err)
			}
		})
	}
}

func TestClientAndManagerChecks(t *testing.T) {
	f := newFixture()
	s := f.service()
	fromMCP, unavailable := "o cliente MCP não pode ver nem mexer nos serviços em contêiner", "os serviços em contêiner não estão disponíveis nesta compilação"

	assertFailure(t, s.CheckClient(t.Context(), true), apperr.Forbidden, fromMCP)
	assertFailure(t, s.CheckClientAndManager(t.Context(), true), apperr.Forbidden, fromMCP)
	if err := errors.Join(s.CheckClient(t.Context(), false), s.CheckClientAndManager(t.Context(), false)); err != nil {
		t.Errorf("a tela, com gerente, foi recusada: %v", err)
	}

	f.manager = nil
	s = f.service()
	// A recusa ao MCP não olha o gerente: o corpo é lido entre as duas, para
	// o teto de tamanho valer até num processo sem gerente.
	if err := s.CheckClient(t.Context(), false); err != nil {
		t.Errorf("CheckClient sem gerente = %v, quer nil", err)
	}
	assertFailure(t, s.CheckClientAndManager(t.Context(), false), apperr.Unavailable, unavailable)
	// E, sem gerente, o MCP continua sendo recusado como MCP.
	assertFailure(t, s.CheckClientAndManager(t.Context(), true), apperr.Forbidden, fromMCP)
	f.assertCalls(t)
}

func TestPresetsAndImages(t *testing.T) {
	f := newFixture()
	f.manager.image = domsvc.ServiceImageInfo{Present: true, ID: "sha256:abc", Arch: "arm64"}
	f.manager.images = []string{"python:3-alpine", "node:lts-alpine"}
	s := f.service()

	if presets, err := s.ListPresets(t.Context(), false); err != nil || len(presets) != 2 || presets[1].ReadyTimeoutSec != 120 {
		t.Errorf("ListPresets = %+v, %v", presets, err)
	}
	if info, err := s.InspectImage(t.Context(), "python:3-alpine", false); err != nil || !reflect.DeepEqual(info, domsvc.ServiceImageInfo{Present: true, ID: "sha256:abc", Arch: "arm64"}) {
		t.Errorf("InspectImage = %+v, %v", info, err)
	}
	if images, err := s.ListImages(t.Context(), false); err != nil || !reflect.DeepEqual(images, []string{"python:3-alpine", "node:lts-alpine"}) {
		t.Errorf("ListImages = %v, %v", images, err)
	}
	f.assertCalls(t, "manager.Image python:3-alpine", "manager.LocalImages")

	f.manager.presets, f.manager.images = nil, nil
	if presets, err := s.ListPresets(t.Context(), false); err != nil || presets == nil || len(presets) != 0 {
		t.Errorf("sem predefinição = %#v, %v; quer a lista vazia", presets, err)
	}
	if images, err := s.ListImages(t.Context(), false); err != nil || images == nil || len(images) != 0 {
		t.Errorf("sem imagem = %#v, %v; quer a lista vazia", images, err)
	}
}

func TestInspectImageRejectsInvalidReference(t *testing.T) {
	for ref, msg := range map[string]string{"": "informe a imagem", "--privileged": "imagem inválida"} {
		f := newFixture()
		_, err := f.service().InspectImage(t.Context(), ref, false)
		if err == nil || apperr.KindOf(err) != apperr.InvalidInput || !strings.Contains(err.Error(), msg) {
			t.Errorf("ref %q = %v, quer entrada inválida com %q", ref, err, msg)
		}
		f.assertCalls(t)
	}
}

func TestEngineFailure(t *testing.T) {
	noEngine := &fakeEngineError{dommock.MockIsolationStatus{Engine: dommock.MockEngineDocker, Reason: dommock.MockIsolationReasonEngineDown}}
	cases := []struct {
		name string
		err  error
		want dommock.MockIsolationStatus
	}{
		{"sem motor", noEngine, noEngine.st},
		{"sem motor embrulhado", fmt.Errorf("preparar: %w", noEngine), noEngine.st},
		{"binário sem o executor", errors.ErrUnsupported, dommock.MockIsolationStatus{Reason: dommock.MockIsolationReasonNoEngine}},
		{"binário sem o executor, embrulhado", fmt.Errorf("abrir: %w", errors.ErrUnsupported), dommock.MockIsolationStatus{Reason: dommock.MockIsolationReasonNoEngine}},
	}
	callers := map[string]func(*Service) error{
		"manager.Image":       func(s *Service) error { _, err := s.InspectImage(t.Context(), "x:1", false); return err },
		"manager.LocalImages": func(s *Service) error { _, err := s.ListImages(t.Context(), false); return err },
	}
	for method, op := range callers {
		for _, tc := range cases {
			t.Run(method+" "+tc.name, func(t *testing.T) {
				f := newFixture()
				f.failures[method] = tc.err
				err := op(f.service())
				var got *NoEngineError
				if !errors.As(err, &got) {
					t.Fatalf("erro = %v (%T), quer um NoEngineError", err, err)
				}
				if !reflect.DeepEqual(got.Engine, tc.want) || !errors.Is(err, tc.err) || err.Error() != tc.err.Error() {
					t.Errorf("NoEngineError = %+v (%v), quer o motor %+v e a causa", got.Engine, err, tc.want)
				}
			})
		}
		t.Run(method+" falha qualquer", func(t *testing.T) {
			f := newFixture()
			f.failures[method] = errDisk
			err := op(f.service())
			assertFailure(t, err, apperr.Internal, "consultar o motor de contêiner: disco cheio")
			var got *NoEngineError
			if errors.As(err, &got) || !errors.Is(err, errDisk) {
				t.Errorf("a falha qualquer virou NoEngineError, ou perdeu a causa: %v", err)
			}
			// Quem registra a falha do servidor é quem responde: aqui, nada.
			f.assertLog(t, 0)
		})
	}
}

func TestList(t *testing.T) {
	f := newFixture()
	f.manager.statuses = map[string]domsvc.ServiceStatus{"s1": {ServiceID: "s1", State: domsvc.ServiceStateReady, ReadyMs: 140}}
	list, err := f.service().List(t.Context(), "c1", false)
	if err != nil || len(list) != 2 {
		t.Fatalf("List = %+v, %v", list, err)
	}
	if env := list[0].Service.Env; env[0].Value != "" || !env[0].Secret || env[0].Name != "API_KEY" || env[1].Value != "dev" {
		t.Errorf("variáveis na lista = %+v", env)
	}
	if list[0].Status.State != domsvc.ServiceStateReady || list[0].Status.ReadyMs != 140 || list[1].Status.State != domsvc.ServiceStateStopped {
		t.Errorf("estados na lista = %+v e %+v", list[0].Status, list[1].Status)
	}
	// O segredo continua onde estava: a lista de variáveis foi copiada.
	if f.repo.services[0].Env[0].Value != "s3gr3d0" {
		t.Error("esvaziar o segredo da lista mexeu no serviço do repositório")
	}
	f.assertCalls(t, "repo.GetCollection c1", "repo.ListServices c1 content=false")

	// O serviço sem variáveis passa como está.
	f.repo.services = []domsvc.MockService{{ID: "s9", CollectionID: "c2", Name: "sem-env"}}
	if list, err = f.service().List(t.Context(), "c2", false); err != nil || len(list) != 1 || list[0].Service.Env != nil {
		t.Errorf("serviço sem variáveis = %+v, %v", list, err)
	}

	// Coleção sem serviço é a lista vazia, e não nil.
	f.repo.services = nil
	if list, err = f.service().List(t.Context(), "c1", false); err != nil || list == nil || len(list) != 0 {
		t.Errorf("coleção sem serviço = %#v, %v; quer a lista vazia", list, err)
	}

	_, err = f.service().List(t.Context(), "nao-existe", false)
	assertFailure(t, err, apperr.NotFound, "buscar coleção: não encontrado")
}

func TestCreate(t *testing.T) {
	f := newFixture()
	body := testService("escolhido-por-fora", "outra", "novo", false)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	out, err := f.service().Create(ctx, "c1", body, false)
	if err != nil {
		t.Fatal(err)
	}
	if out.Service.ID != "novo" || out.Service.CollectionID != "c1" || !out.Service.Approved || out.Service.Env[0].Value != "s3gr3d0" {
		t.Errorf("criado = %+v", out.Service)
	}
	if out.Status.ServiceID != "novo" || out.Status.State != domsvc.ServiceStateStopped {
		t.Errorf("estado = %+v", out.Status)
	}
	if !reflect.DeepEqual(out.Service, *f.repo.saved) || !reflect.DeepEqual(out.Service, *f.manager.saved) {
		t.Errorf("o que foi devolvido não é o que foi gravado nem o que o gerente recebeu:\n%+v\n%+v\n%+v", out.Service, *f.repo.saved, *f.manager.saved)
	}
	// O id do corpo é zerado antes de gravar, e o Saved não cai com o pedido.
	f.assertCalls(t, `repo.CreateService c1 "novo" id="" approved=true`, "manager.Saved novo ctxValid=true")
}

func TestCreateAppliesPresetDefaults(t *testing.T) {
	cases := []struct {
		name             string
		mode, preset     string
		memory, timeout  int
		wantMem, wantSec int
	}{
		{"go, sem os dois", "", "go", 0, 0, 1024, 120},
		{"go, modo preset escrito", domsvc.MockServiceModePreset, "go", 0, 0, 1024, 120},
		{"go, com os dois", "", "go", 768, 45, 768, 45},
		{"go, só com a memória", "", "go", 768, 0, 768, 120},
		{"go, só com o prazo", "", "go", 0, 45, 1024, 45},
		{"predefinição que o gerente não tem", "", "php", 0, 0, domsvc.DefaultServiceMemoryMiB, domsvc.DefaultServiceReadyTimeoutSec},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			out, err := f.service().Create(t.Context(), "c1", domsvc.MockService{
				Name: "novo", Mode: tc.mode, Preset: tc.preset, Image: "img:1", Port: 8080, PathPrefix: "/novo",
				MemoryMiB: tc.memory, ReadyTimeoutSec: tc.timeout,
			}, false)
			if err != nil {
				t.Fatal(err)
			}
			if out.Service.MemoryMiB != tc.wantMem || out.Service.ReadyTimeoutSec != tc.wantSec {
				t.Errorf("memória %d e prazo %d, quer %d e %d", out.Service.MemoryMiB, out.Service.ReadyTimeoutSec, tc.wantMem, tc.wantSec)
			}
		})
	}

	// Fora do modo preset nada é completado, tenha o serviço a predefinição
	// que tiver: a memória e o prazo ficam como vieram, para o saneamento.
	f := newFixture()
	svc := domsvc.MockService{Mode: domsvc.MockServiceModeImage, Preset: "go"}
	f.service().applyPresetDefaults(&svc)
	if svc.MemoryMiB != 0 || svc.ReadyTimeoutSec != 0 {
		t.Errorf("no modo image: memória %d e prazo %d, quer os dois como vieram", svc.MemoryMiB, svc.ReadyTimeoutSec)
	}
}

func TestCreateAndUpdateRejections(t *testing.T) {
	invalid := testService("", "", "Nome Com Espaço", false)
	valid := testService("", "", "api", false)
	writers := map[string]struct {
		method string
		label  string
		call   func(*Service, domsvc.MockService) error
	}{
		"Create": {"repo.CreateService", "criar serviço", func(s *Service, svc domsvc.MockService) error {
			_, err := s.Create(t.Context(), "c1", svc, false)
			return err
		}},
		"Update": {"repo.UpdateService", "atualizar serviço", func(s *Service, svc domsvc.MockService) error {
			_, err := s.Update(t.Context(), "s1", svc, false)
			return err
		}},
	}
	for name, w := range writers {
		t.Run(name+" inválido", func(t *testing.T) {
			f := newFixture()
			err := w.call(f.service(), invalid)
			if err == nil || apperr.KindOf(err) != apperr.InvalidInput || !strings.Contains(err.Error(), "o nome do serviço") {
				t.Errorf("erro = %v, quer entrada inválida com o motivo", err)
			}
			f.assertCalls(t)
		})
		for _, sentinel := range []error{domsvc.ErrServiceLimit, domsvc.ErrServiceConflict} {
			t.Run(name+" "+sentinel.Error(), func(t *testing.T) {
				f := newFixture()
				f.failures[w.method] = sentinel
				err := w.call(f.service(), valid)
				// O conflito leva o motivo do repositório, sem o contexto.
				assertFailure(t, err, apperr.Conflict, sentinel.Error())
				if f.manager.saved != nil {
					t.Error("a gravação recusada avisou o gerente")
				}
			})
		}
		t.Run(name+" com falha do banco", func(t *testing.T) {
			f := newFixture()
			f.failures[w.method] = errDisk
			assertFailure(t, w.call(f.service(), valid), apperr.Internal, w.label+": disco cheio")
			f.failures[w.method] = shared.ErrNotFound
			assertFailure(t, w.call(f.service(), valid), apperr.NotFound, w.label+": não encontrado")
			if f.manager.saved != nil {
				t.Error("a gravação que falhou avisou o gerente")
			}
		})
	}
}

func TestGet(t *testing.T) {
	f := newFixture()
	f.manager.statuses = map[string]domsvc.ServiceStatus{"s1": {ServiceID: "s1", State: domsvc.ServiceStateReady}}
	out, err := f.service().Get(t.Context(), "s1", false)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(out.Service, testService("s1", "c1", "api", true)) || out.Status.State != domsvc.ServiceStateReady {
		t.Errorf("Get = %+v", out)
	}
	f.assertCalls(t, "repo.GetService s1")

	_, err = f.service().Get(t.Context(), "nao-existe", false)
	assertFailure(t, err, apperr.NotFound, "buscar serviço: não encontrado")
}

func TestUpdate(t *testing.T) {
	f := newFixture()
	body := testService("outro-id", "outra", "api", false)
	body.PathPrefix = "/v2"
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	out, err := f.service().Update(ctx, "s1", body, false)
	if err != nil {
		t.Fatal(err)
	}
	if out.Service.ID != "s1" || !out.Service.Approved || out.Service.CollectionID != "c1" || out.Service.PathPrefix != "/v2" {
		t.Errorf("gravado = %+v", out.Service)
	}
	if !reflect.DeepEqual(out.Service, *f.manager.saved) {
		t.Errorf("o gerente recebeu %+v, e não o que foi gravado", *f.manager.saved)
	}
	// Não há busca antes: o que não existe é o não encontrado da gravação.
	f.assertCalls(t, `repo.UpdateService s1 "api"`, "manager.Saved s1 ctxValid=true")

	f = newFixture()
	_, err = f.service().Update(t.Context(), "nao-existe", body, false)
	assertFailure(t, err, apperr.NotFound, "atualizar serviço: não encontrado")
	f.assertCalls(t, `repo.UpdateService nao-existe "api"`)
}

func TestDelete(t *testing.T) {
	f := newFixture()
	if err := f.service().Delete(t.Context(), "s1", false); err != nil {
		t.Fatal(err)
	}
	f.assertCalls(t, "repo.GetService s1", "manager.Delete s1", "repo.DeleteService s1")
	f.assertLog(t, 0)

	f = newFixture()
	f.failures["manager.Delete"] = errors.New("sem motor")
	if err := f.service().Delete(t.Context(), "s1", false); err != nil {
		t.Fatalf("a falha do gerente impediu a remoção: %v", err)
	}
	f.assertCalls(t, "repo.GetService s1", "manager.Delete s1", "repo.DeleteService s1")
	f.assertLog(t, 1, "level=WARN", "não foi possível parar o serviço removido", "service=s1", "sem motor")

	f = newFixture()
	assertFailure(t, f.service().Delete(t.Context(), "nao-existe", false), apperr.NotFound, "buscar serviço: não encontrado")
	f.assertCalls(t, "repo.GetService nao-existe")

	f = newFixture()
	f.failures["repo.DeleteService"] = errDisk
	assertFailure(t, f.service().Delete(t.Context(), "s1", false), apperr.Internal, "remover serviço: disco cheio")
}

func TestApprove(t *testing.T) {
	f := newFixture()
	f.failures["manager.Approve"] = errors.New("a porta do mock está desligada")
	f.manager.statuses = map[string]domsvc.ServiceStatus{"s2": {ServiceID: "s2", State: domsvc.ServiceStateStopped, Reason: domsvc.ServiceReasonPortOff}}
	out, err := f.service().Approve(t.Context(), "s2", false)
	if err != nil {
		t.Fatalf("a aprovação do que não sobe agora falhou: %v", err)
	}
	if out.Status.ServiceID != "s2" || out.Status.Reason != domsvc.ServiceReasonPortOff {
		t.Errorf("estado = %+v", out.Status)
	}
	f.assertCalls(t, "repo.GetService s2", "repo.SetServiceApproved s2 true", "repo.SetServiceEnabled s2 true", "manager.Approve s2")
	// O que o gerente disse fica só no log, em nível de depuração.
	f.assertLog(t, 1, "level=DEBUG", "o serviço aprovado não subiu", "service=s2", "a porta do mock está desligada")

	for method, want := range map[string]struct {
		label string
		calls []string
	}{
		"repo.SetServiceApproved": {"aprovar serviço", []string{"repo.GetService s2", "repo.SetServiceApproved s2 true"}},
		"repo.SetServiceEnabled":  {"ligar serviço", []string{"repo.GetService s2", "repo.SetServiceApproved s2 true", "repo.SetServiceEnabled s2 true"}},
	} {
		f = newFixture()
		f.failures[method] = errDisk
		_, err = f.service().Approve(t.Context(), "s2", false)
		assertFailure(t, err, apperr.Internal, want.label+": disco cheio")
		// A gravação que falha não chega ao gerente.
		f.assertCalls(t, want.calls...)
	}

	f = newFixture()
	_, err = f.service().Approve(t.Context(), "nao-existe", false)
	assertFailure(t, err, apperr.NotFound, "buscar serviço: não encontrado")
	f.assertCalls(t, "repo.GetService nao-existe")
}

func TestStartStopRestart(t *testing.T) {
	f := newFixture()
	f.manager.statuses = map[string]domsvc.ServiceStatus{"s1": {ServiceID: "s1", State: domsvc.ServiceStateReady}}
	s := f.service()

	if out, err := s.Start(t.Context(), "s1", false); err != nil || out.Status.State != domsvc.ServiceStateReady {
		t.Errorf("Start = %+v, %v", out, err)
	}
	if out, err := s.Restart(t.Context(), "s1", false); err != nil || out.Status.ServiceID != "s1" {
		t.Errorf("Restart = %+v, %v", out, err)
	}
	if out, err := s.Stop(t.Context(), "s1", false); err != nil || out.Status.ServiceID != "s1" {
		t.Errorf("Stop = %+v, %v", out, err)
	}
	f.assertCalls(t,
		"repo.GetService s1", "repo.GetCollection c1", "repo.SetServiceEnabled s1 true", "manager.Start s1",
		"repo.GetService s1", "repo.GetCollection c1", "manager.Restart s1",
		"repo.GetService s1", "repo.SetServiceEnabled s1 false", "manager.Stop s1")

	// O não aprovado pode ser parado: parar não é ligar.
	f = newFixture()
	if _, err := f.service().Stop(t.Context(), "s2", false); err != nil {
		t.Errorf("parar o não aprovado = %v", err)
	}

	for name, tc := range map[string]struct {
		label string
		call  func(*Service) error
	}{
		"Start": {"ligar serviço", func(s *Service) error { _, err := s.Start(t.Context(), "s1", false); return err }},
		"Stop":  {"desligar serviço", func(s *Service) error { _, err := s.Stop(t.Context(), "s1", false); return err }},
	} {
		f = newFixture()
		f.failures["repo.SetServiceEnabled"] = errDisk
		assertFailure(t, tc.call(f.service()), apperr.Internal, tc.label+": disco cheio")
		if last := f.calls[len(f.calls)-1]; !strings.HasPrefix(last, "repo.SetServiceEnabled") {
			t.Errorf("%s: a gravação do ligado falhou e o gerente foi chamado: %q", name, f.calls)
		}
	}
}

func TestStartableService(t *testing.T) {
	actions := map[string]func(*Service, string) error{
		"Start":   func(s *Service, id string) error { _, err := s.Start(t.Context(), id, false); return err },
		"Restart": func(s *Service, id string) error { _, err := s.Restart(t.Context(), id, false); return err },
	}
	for name, action := range actions {
		t.Run(name+" do não aprovado", func(t *testing.T) {
			f := newFixture()
			assertActionError(t, action(f.service(), "s2"), domsvc.ServiceStateNeedsApproval, "aprove o serviço antes de ligá-lo: ele veio de um arquivo importado")
			// A aprovação é conferida antes da coleção.
			f.assertCalls(t, "repo.GetService s2")
		})
		t.Run(name+" na coleção de um agente", func(t *testing.T) {
			f := newFixture()
			actionErr := assertActionError(t, action(f.service(), "s3"), domsvc.ServiceStateUntrusted, "esta coleção foi criada por um agente: serviços em contêiner não rodam nela")
			f.assertCalls(t, "repo.GetService s3", "repo.GetCollection c2")
			// O motivo sai no idioma pedido, pelo catálogo.
			if en, es := actionErr.Reason(i18n.En), actionErr.Reason(i18n.Es); !strings.Contains(en, "this collection was created by an agent") || !strings.Contains(es, "esta colección la creó un agente") {
				t.Errorf("motivo em inglês %q e em espanhol %q", en, es)
			}
		})
		t.Run(name+" do que não existe", func(t *testing.T) {
			f := newFixture()
			assertFailure(t, action(f.service(), "nao-existe"), apperr.NotFound, "buscar serviço: não encontrado")
			f.assertCalls(t, "repo.GetService nao-existe")
		})
		t.Run(name+" com a coleção que sumiu", func(t *testing.T) {
			f := newFixture()
			f.repo.collections = nil
			assertFailure(t, action(f.service(), "s1"), apperr.NotFound, "buscar coleção: não encontrado")
			f.assertCalls(t, "repo.GetService s1", "repo.GetCollection c1")
		})
	}
}

func TestActionError(t *testing.T) {
	fromManager := &mockserver.ServiceError{Status: http.StatusServiceUnavailable, State: domsvc.ServiceStateUntrusted,
		Message: func(l i18n.Locale) string {
			if l == i18n.En {
				return "agent collection"
			}
			return "coleção de agente"
		}}
	cases := []struct {
		name               string
		err                error
		wantState, wantMsg string
		wantEn             string
	}{
		{"erro do serviço com estado e texto", fromManager, domsvc.ServiceStateUntrusted, "coleção de agente", "agent collection"},
		{"erro do serviço embrulhado", fmt.Errorf("ligar: %w", fromManager), domsvc.ServiceStateUntrusted, "coleção de agente", "agent collection"},
		{
			// Sem estado no erro, vale o do gerente agora.
			"erro do serviço sem estado", &mockserver.ServiceError{Message: func(i18n.Locale) string { return "já baixando" }},
			domsvc.ServiceStatePulling, "já baixando", "já baixando",
		},
		{
			// Sem texto, o motivo é a mensagem do erro: o nome do status.
			"erro do serviço sem texto", &mockserver.ServiceError{Status: http.StatusServiceUnavailable, State: domsvc.ServiceStateFailed},
			domsvc.ServiceStateFailed, "Service Unavailable", "Service Unavailable",
		},
		{"erro qualquer", errors.New("a porta do mock está desligada"), domsvc.ServiceStatePulling, "a porta do mock está desligada", "a porta do mock está desligada"},
	}
	actions := map[string]struct {
		method string
		call   func(*Service) error
	}{
		"Start":   {"manager.Start", func(s *Service) error { _, err := s.Start(t.Context(), "s1", false); return err }},
		"Stop":    {"manager.Stop", func(s *Service) error { _, err := s.Stop(t.Context(), "s1", false); return err }},
		"Restart": {"manager.Restart", func(s *Service) error { _, err := s.Restart(t.Context(), "s1", false); return err }},
		"PullImage": {"manager.Pull", func(s *Service) error {
			_, err := s.PullImage(t.Context(), "s1", dto.PullRequest{}, false)
			return err
		}},
	}
	for name, action := range actions {
		for _, tc := range cases {
			t.Run(name+" "+tc.name, func(t *testing.T) {
				f := newFixture()
				f.manager.statuses = map[string]domsvc.ServiceStatus{"s1": {ServiceID: "s1", State: domsvc.ServiceStatePulling}}
				f.failures[action.method] = tc.err
				err := action.call(f.service())
				rejection := assertActionError(t, err, tc.wantState, tc.wantMsg)
				if got := rejection.Reason(i18n.En); got != tc.wantEn {
					t.Errorf("motivo em inglês = %q, quer %q", got, tc.wantEn)
				}
				// A mensagem do erro é a do gerente, inteira, em português:
				// é a que vai para o log.
				if !errors.Is(err, tc.err) || err.Error() != tc.err.Error() {
					t.Errorf("a causa se perdeu: %v", err)
				}
			})
		}
		t.Run(name+" do serviço que sumiu no meio", func(t *testing.T) {
			f := newFixture()
			f.failures[action.method] = fmt.Errorf("ler o serviço: %w", shared.ErrNotFound)
			err := action.call(f.service())
			assertFailure(t, err, apperr.NotFound, "buscar serviço: não encontrado")
			if _, ok := errors.AsType[*ActionError](err); ok {
				t.Error("o não encontrado saiu como recusa de ação")
			}
		})
	}
}

func TestPullImage(t *testing.T) {
	cases := []struct {
		name   string
		reqImg string
		status domsvc.ServiceStatus
		want   string
	}{
		{"a do pedido", "python:3-alpine", domsvc.ServiceStatus{State: domsvc.ServiceStateNeedsImage, Image: "base:2"}, "python:3-alpine"},
		{"a que o needs-image pede", "", domsvc.ServiceStatus{State: domsvc.ServiceStateNeedsImage, Image: "base:2"}, "base:2"},
		{"a do serviço", "", domsvc.ServiceStatus{State: domsvc.ServiceStateStopped}, "resqui-teste:1"},
		// A imagem do estado só vale no needs-image.
		{"a do serviço, com imagem noutro estado", "", domsvc.ServiceStatus{State: domsvc.ServiceStateReady, Image: "base:2"}, "resqui-teste:1"},
		// E o needs-image sem imagem cai na do serviço.
		{"a do serviço, no needs-image sem imagem", "", domsvc.ServiceStatus{State: domsvc.ServiceStateNeedsImage}, "resqui-teste:1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			tc.status.ServiceID = "s1"
			f.manager.statuses = map[string]domsvc.ServiceStatus{"s1": tc.status}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			out, err := f.service().PullImage(ctx, "s1", dto.PullRequest{Image: tc.reqImg}, false)
			if err != nil || out.Status.ServiceID != "s1" {
				t.Fatalf("PullImage = %+v, %v", out, err)
			}
			f.assertCalls(t, "repo.GetService s1", "manager.Pull s1 "+tc.want+" ctxValid=true")
		})
	}

	t.Run("imagem que não serve", func(t *testing.T) {
		f := newFixture()
		_, err := f.service().PullImage(t.Context(), "s1", dto.PullRequest{Image: "-x"}, false)
		if err == nil || apperr.KindOf(err) != apperr.InvalidInput || !strings.Contains(err.Error(), "imagem inválida") {
			t.Errorf("erro = %v, quer entrada inválida", err)
		}
		f.assertCalls(t, "repo.GetService s1")
	})

	t.Run("serviço que não existe", func(t *testing.T) {
		f := newFixture()
		_, err := f.service().PullImage(t.Context(), "nao-existe", dto.PullRequest{Image: "x:1"}, false)
		assertFailure(t, err, apperr.NotFound, "buscar serviço: não encontrado")
		f.assertCalls(t, "repo.GetService nao-existe")
	})
}

func TestCancelPull(t *testing.T) {
	f := newFixture()
	out, err := f.service().CancelPull(t.Context(), "s1", false)
	if err != nil || out.Status.ServiceID != "s1" {
		t.Errorf("CancelPull = %+v, %v", out, err)
	}
	f.assertCalls(t, "repo.GetService s1", "manager.CancelPull s1")

	f = newFixture()
	_, err = f.service().CancelPull(t.Context(), "nao-existe", false)
	assertFailure(t, err, apperr.NotFound, "buscar serviço: não encontrado")
	f.assertCalls(t, "repo.GetService nao-existe")
}

func TestSubscribe(t *testing.T) {
	f := newFixture()
	lines := []domsvc.ServiceLogLine{{Seq: 3, Text: "três"}, {Seq: 4, Text: "quatro"}}
	f.manager.backlog, f.manager.dropped, f.manager.reset = lines, 7, true
	f.manager.events = make(chan domsvc.ServiceEvent, 1)
	f.manager.statuses = map[string]domsvc.ServiceStatus{"s1": {ServiceID: "s1", State: domsvc.ServiceStateReady}}

	status, backlog, dropped, reset, events, cancel, err := f.service().Subscribe(t.Context(), "s1", 2, i18n.Es, false)
	if err != nil {
		t.Fatal(err)
	}
	if status.State != domsvc.ServiceStateReady || !reflect.DeepEqual(backlog, lines) || dropped != 7 || !reset {
		t.Errorf("assinatura = %+v, %+v, %d, %v", status, backlog, dropped, reset)
	}
	f.manager.events <- domsvc.ServiceEvent{Log: &domsvc.ServiceLogLine{Seq: 5, Text: "ao vivo"}}
	if v := <-events; v.Log == nil || v.Log.Text != "ao vivo" {
		t.Errorf("o canal devolvido não é o do gerente: %v", v)
	}
	if cancel(); !f.manager.cancelled {
		t.Error("a função devolvida não cancela a assinatura do gerente")
	}
	f.assertCalls(t, "repo.GetService s1", "manager.Subscribe s1 after=2 locale=es")

	f = newFixture()
	_, _, _, _, events, cancel, err = f.service().Subscribe(t.Context(), "nao-existe", 0, i18n.PtBR, false)
	assertFailure(t, err, apperr.NotFound, "buscar serviço: não encontrado")
	if events != nil || cancel != nil {
		t.Error("em erro, veio canal ou função de cancelar")
	}
	f.assertCalls(t, "repo.GetService nao-existe")
}

func TestRepositoryErrors(t *testing.T) {
	ctx := t.Context()
	cases := []struct {
		name   string
		method string
		label  string
		call   func(*Service) error
	}{
		{"List, na coleção", "repo.GetCollection", "buscar coleção", func(s *Service) error { _, err := s.List(ctx, "c1", false); return err }},
		{"List, nos serviços", "repo.ListServices", "listar serviços", func(s *Service) error { _, err := s.List(ctx, "c1", false); return err }},
		{"Create", "repo.CreateService", "criar serviço", func(s *Service) error {
			_, err := s.Create(ctx, "c1", testService("", "", "novo", false), false)
			return err
		}},
		{"Get", "repo.GetService", "buscar serviço", func(s *Service) error { _, err := s.Get(ctx, "s1", false); return err }},
		{"Update", "repo.UpdateService", "atualizar serviço", func(s *Service) error {
			_, err := s.Update(ctx, "s1", testService("", "", "api", false), false)
			return err
		}},
		{"Delete, na busca", "repo.GetService", "buscar serviço", func(s *Service) error { return s.Delete(ctx, "s1", false) }},
		{"Delete", "repo.DeleteService", "remover serviço", func(s *Service) error { return s.Delete(ctx, "s1", false) }},
		{"Approve, na busca", "repo.GetService", "buscar serviço", func(s *Service) error { _, err := s.Approve(ctx, "s1", false); return err }},
		{"Approve, na aprovação", "repo.SetServiceApproved", "aprovar serviço", func(s *Service) error { _, err := s.Approve(ctx, "s1", false); return err }},
		{"Approve, no ligado", "repo.SetServiceEnabled", "ligar serviço", func(s *Service) error { _, err := s.Approve(ctx, "s1", false); return err }},
		{"Start, na busca", "repo.GetService", "buscar serviço", func(s *Service) error { _, err := s.Start(ctx, "s1", false); return err }},
		{"Start, na coleção", "repo.GetCollection", "buscar coleção", func(s *Service) error { _, err := s.Start(ctx, "s1", false); return err }},
		{"Start, no ligado", "repo.SetServiceEnabled", "ligar serviço", func(s *Service) error { _, err := s.Start(ctx, "s1", false); return err }},
		{"Stop, na busca", "repo.GetService", "buscar serviço", func(s *Service) error { _, err := s.Stop(ctx, "s1", false); return err }},
		{"Stop, no ligado", "repo.SetServiceEnabled", "desligar serviço", func(s *Service) error { _, err := s.Stop(ctx, "s1", false); return err }},
		{"Restart, na busca", "repo.GetService", "buscar serviço", func(s *Service) error { _, err := s.Restart(ctx, "s1", false); return err }},
		{"Restart, na coleção", "repo.GetCollection", "buscar coleção", func(s *Service) error { _, err := s.Restart(ctx, "s1", false); return err }},
		{"PullImage", "repo.GetService", "buscar serviço", func(s *Service) error {
			_, err := s.PullImage(ctx, "s1", dto.PullRequest{}, false)
			return err
		}},
		{"CancelPull", "repo.GetService", "buscar serviço", func(s *Service) error { _, err := s.CancelPull(ctx, "s1", false); return err }},
		{"Subscribe", "repo.GetService", "buscar serviço", func(s *Service) error {
			_, _, _, _, _, _, err := s.Subscribe(ctx, "s1", 0, i18n.PtBR, false)
			return err
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			f.failures[tc.method] = shared.ErrNotFound
			assertFailure(t, tc.call(f.service()), apperr.NotFound, tc.label+": não encontrado")
			// A falha do banco encerra a operação: nada mais é chamado, nem
			// no banco nem no gerente.
			if last := f.calls[len(f.calls)-1]; !strings.HasPrefix(last, tc.method) {
				t.Errorf("depois da falha em %s o serviço ainda chamou %q", tc.method, last)
			}

			f = newFixture()
			f.failures[tc.method] = errDisk
			err := tc.call(f.service())
			assertFailure(t, err, apperr.Internal, tc.label+": disco cheio")
			if !errors.Is(err, errDisk) {
				t.Errorf("a causa se perdeu: %v", err)
			}
		})
	}
}
