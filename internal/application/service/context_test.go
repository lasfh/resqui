package service

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/service"
)

type ctxTrace struct {
	seen []string
}

type callerMarkKey struct{}

func (c *ctxTrace) check(ctx context.Context, call string) {
	state := "vale"
	if ctx.Err() != nil {
		state = "caiu"
	}
	if ctx.Value(callerMarkKey{}) == nil {
		state += ", e não saiu do contexto de quem pediu"
	}
	c.seen = append(c.seen, call+": "+state)
}

type ctxTracingRepo struct {
	*fakeRepo
	c *ctxTrace
}

func (r ctxTracingRepo) GetCollection(ctx context.Context, id string) (*collection.Collection, error) {
	r.c.check(ctx, "repo.GetCollection")
	return r.fakeRepo.GetCollection(ctx, id)
}

func (r ctxTracingRepo) ListServices(ctx context.Context, collectionID string, withContent bool) ([]service.MockService, error) {
	r.c.check(ctx, "repo.ListServices")
	return r.fakeRepo.ListServices(ctx, collectionID, withContent)
}

func (r ctxTracingRepo) CreateService(ctx context.Context, svc *service.MockService) error {
	r.c.check(ctx, "repo.CreateService")
	return r.fakeRepo.CreateService(ctx, svc)
}

func (r ctxTracingRepo) GetService(ctx context.Context, id string) (service.MockService, error) {
	r.c.check(ctx, "repo.GetService")
	return r.fakeRepo.GetService(ctx, id)
}

func (r ctxTracingRepo) UpdateService(ctx context.Context, svc *service.MockService) error {
	r.c.check(ctx, "repo.UpdateService")
	return r.fakeRepo.UpdateService(ctx, svc)
}

func (r ctxTracingRepo) DeleteService(ctx context.Context, id string) error {
	r.c.check(ctx, "repo.DeleteService")
	return r.fakeRepo.DeleteService(ctx, id)
}

func (r ctxTracingRepo) SetServiceApproved(ctx context.Context, id string, approved bool) error {
	r.c.check(ctx, "repo.SetServiceApproved")
	return r.fakeRepo.SetServiceApproved(ctx, id, approved)
}

func (r ctxTracingRepo) SetServiceEnabled(ctx context.Context, id string, enabled bool) error {
	r.c.check(ctx, "repo.SetServiceEnabled")
	return r.fakeRepo.SetServiceEnabled(ctx, id, enabled)
}

type ctxTracingManager struct {
	*fakeManager
	c *ctxTrace
}

func (m ctxTracingManager) Saved(ctx context.Context, svc service.MockService) {
	m.c.check(ctx, "manager.Saved")
	m.fakeManager.Saved(ctx, svc)
}

func (m ctxTracingManager) Approve(ctx context.Context, serviceID string) error {
	m.c.check(ctx, "manager.Approve")
	return m.fakeManager.Approve(ctx, serviceID)
}

func (m ctxTracingManager) Start(ctx context.Context, serviceID string) error {
	m.c.check(ctx, "manager.Start")
	return m.fakeManager.Start(ctx, serviceID)
}

func (m ctxTracingManager) Stop(ctx context.Context, serviceID string) error {
	m.c.check(ctx, "manager.Stop")
	return m.fakeManager.Stop(ctx, serviceID)
}

func (m ctxTracingManager) Restart(ctx context.Context, serviceID string) error {
	m.c.check(ctx, "manager.Restart")
	return m.fakeManager.Restart(ctx, serviceID)
}

func (m ctxTracingManager) Delete(ctx context.Context, serviceID string) error {
	m.c.check(ctx, "manager.Delete")
	return m.fakeManager.Delete(ctx, serviceID)
}

func (m ctxTracingManager) Pull(ctx context.Context, serviceID, image string) error {
	m.c.check(ctx, "manager.Pull")
	return m.fakeManager.Pull(ctx, serviceID, image)
}

func (m ctxTracingManager) Image(ctx context.Context, ref string) (service.ServiceImageInfo, error) {
	m.c.check(ctx, "manager.Image")
	return m.fakeManager.Image(ctx, ref)
}

func (m ctxTracingManager) LocalImages(ctx context.Context) ([]string, error) {
	m.c.check(ctx, "manager.LocalImages")
	return m.fakeManager.LocalImages(ctx)
}

// Operações síncronas propagam o contexto do chamador ("caiu"); Saved e Pull
// usam context.WithoutCancel ("vale") para sobreviverem ao fim da requisição.
func TestContextPropagationPerCall(t *testing.T) {
	cases := []struct {
		name string
		call func(ctx context.Context, s *Service) error
		want []string
	}{
		{
			// As predefinições não leem o banco nem levam contexto ao gerente.
			name: "as predefinições",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.ListPresets(ctx, false)
				return err
			},
		},
		{
			name: "consultar a imagem",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.InspectImage(ctx, "python:3-alpine", false)
				return err
			},
			want: []string{"manager.Image: caiu"},
		},
		{
			name: "listar as imagens locais",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.ListImages(ctx, false)
				return err
			},
			want: []string{"manager.LocalImages: caiu"},
		},
		{
			name: "listar os serviços",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.List(ctx, "c1", false)
				return err
			},
			want: []string{"repo.GetCollection: caiu", "repo.ListServices: caiu"},
		},
		{
			name: "criar",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.Create(ctx, "c1", testService("", "", "novo", false), false)
				return err
			},
			want: []string{"repo.CreateService: caiu", "manager.Saved: vale"},
		},
		{
			name: "buscar",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.Get(ctx, "s1", false)
				return err
			},
			want: []string{"repo.GetService: caiu"},
		},
		{
			name: "gravar",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.Update(ctx, "s1", testService("", "", "api", false), false)
				return err
			},
			want: []string{"repo.UpdateService: caiu", "manager.Saved: vale"},
		},
		{
			name: "apagar",
			call: func(ctx context.Context, s *Service) error { return s.Delete(ctx, "s1", false) },
			want: []string{"repo.GetService: caiu", "manager.Delete: caiu", "repo.DeleteService: caiu"},
		},
		{
			name: "aprovar",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.Approve(ctx, "s2", false)
				return err
			},
			want: []string{"repo.GetService: caiu", "repo.SetServiceApproved: caiu", "repo.SetServiceEnabled: caiu", "manager.Approve: caiu"},
		},
		{
			name: "iniciar",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.Start(ctx, "s1", false)
				return err
			},
			want: []string{"repo.GetService: caiu", "repo.GetCollection: caiu", "repo.SetServiceEnabled: caiu", "manager.Start: caiu"},
		},
		{
			name: "parar",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.Stop(ctx, "s1", false)
				return err
			},
			want: []string{"repo.GetService: caiu", "repo.SetServiceEnabled: caiu", "manager.Stop: caiu"},
		},
		{
			name: "reiniciar",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.Restart(ctx, "s1", false)
				return err
			},
			want: []string{"repo.GetService: caiu", "repo.GetCollection: caiu", "manager.Restart: caiu"},
		},
		{
			name: "baixar a imagem",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.PullImage(ctx, "s1", dto.PullRequest{Image: "python:3-alpine"}, false)
				return err
			},
			want: []string{"repo.GetService: caiu", "manager.Pull: vale"},
		},
		{
			name: "cancelar o download",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.CancelPull(ctx, "s1", false)
				return err
			},
			want: []string{"repo.GetService: caiu"},
		},
		{
			// A busca do serviço é do pedido; a assinatura em si não leva
			// contexto: quem a encerra é a função de cancelar.
			name: "assinar o console",
			call: func(ctx context.Context, s *Service) error {
				_, _, _, _, _, cancel, err := s.Subscribe(ctx, "s1", 0, i18n.PtBR, false)
				if err == nil {
					cancel()
				}
				return err
			},
			want: []string{"repo.GetService: caiu"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			seen := &ctxTrace{}
			s := NewService(ctxTracingRepo{f.repo, seen}, ctxTracingManager{f.manager, seen}, slog.New(slog.DiscardHandler))

			ctx, cancel := context.WithCancel(context.WithValue(t.Context(), callerMarkKey{}, tc.name))
			cancel()
			if err := tc.call(ctx, s); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(seen.seen, tc.want) {
				t.Errorf("os contextos recebidos foram\n  %s\nquer\n  %s", strings.Join(seen.seen, "\n  "), strings.Join(tc.want, "\n  "))
			}
		})
	}
}

type ctxTracingLogHandler struct{ c *ctxTrace }

func (l ctxTracingLogHandler) Enabled(context.Context, slog.Level) bool { return true }

func (l ctxTracingLogHandler) Handle(ctx context.Context, r slog.Record) error {
	l.c.check(ctx, "log: "+r.Message)
	return nil
}

func (l ctxTracingLogHandler) WithAttrs([]slog.Attr) slog.Handler { return l }

func (l ctxTracingLogHandler) WithGroup(string) slog.Handler { return l }

func TestLogRecordCarriesRequestContext(t *testing.T) {
	cases := []struct {
		name string
		// failMethod é o método do gerente que devolve erro.
		failMethod string
		call       func(ctx context.Context, s *Service) error
		want       []string
	}{
		{
			name: "apagar o serviço que o gerente não para", failMethod: "manager.Delete",
			call: func(ctx context.Context, s *Service) error { return s.Delete(ctx, "s1", false) },
			want: []string{"log: não foi possível parar o serviço removido: caiu"},
		},
		{
			name: "aprovar o serviço que não sobe agora", failMethod: "manager.Approve",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.Approve(ctx, "s2", false)
				return err
			},
			want: []string{"log: o serviço aprovado não subiu: caiu"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			f.failures[tc.failMethod] = errDisk
			seen := &ctxTrace{}
			s := NewService(f.repo, f.manager, slog.New(ctxTracingLogHandler{seen}))

			ctx, cancel := context.WithCancel(context.WithValue(t.Context(), callerMarkKey{}, tc.name))
			cancel()
			if err := tc.call(ctx, s); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(seen.seen, tc.want) {
				t.Errorf("os registros do log foram\n  %s\nquer\n  %s", strings.Join(seen.seen, "\n  "), strings.Join(tc.want, "\n  "))
			}
		})
	}
}
