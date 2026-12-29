package mock

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/mockserver"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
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

func (r ctxTracingRepo) ListMockConfigs(ctx context.Context) ([]dommock.MockConfig, error) {
	r.c.check(ctx, "repo.ListMockConfigs")
	return r.fakeRepo.ListMockConfigs(ctx)
}

func (r ctxTracingRepo) ListCollections(ctx context.Context) ([]*collection.Collection, error) {
	r.c.check(ctx, "repo.ListCollections")
	return r.fakeRepo.ListCollections(ctx)
}

func (r ctxTracingRepo) GetCollection(ctx context.Context, id string) (*collection.Collection, error) {
	r.c.check(ctx, "repo.GetCollection")
	return r.fakeRepo.GetCollection(ctx, id)
}

func (r ctxTracingRepo) GetMockConfig(ctx context.Context, collectionID string) (dommock.MockConfig, error) {
	r.c.check(ctx, "repo.GetMockConfig")
	return r.fakeRepo.GetMockConfig(ctx, collectionID)
}

func (r ctxTracingRepo) SaveMockConfig(ctx context.Context, cfg dommock.MockConfig) error {
	r.c.check(ctx, "repo.SaveMockConfig")
	return r.fakeRepo.SaveMockConfig(ctx, cfg)
}

func (r ctxTracingRepo) ListMocks(ctx context.Context, collectionID string) ([]*dommock.Mock, error) {
	r.c.check(ctx, "repo.ListMocks")
	return r.fakeRepo.ListMocks(ctx, collectionID)
}

func (r ctxTracingRepo) ListMockSources(ctx context.Context, collectionID string) ([]dommock.MockSource, error) {
	r.c.check(ctx, "repo.ListMockSources")
	return r.fakeRepo.ListMockSources(ctx, collectionID)
}

func (r ctxTracingRepo) CreateMock(ctx context.Context, m *dommock.Mock) error {
	r.c.check(ctx, "repo.CreateMock")
	return r.fakeRepo.CreateMock(ctx, m)
}

func (r ctxTracingRepo) GetMock(ctx context.Context, id string) (*dommock.Mock, error) {
	r.c.check(ctx, "repo.GetMock")
	return r.fakeRepo.GetMock(ctx, id)
}

func (r ctxTracingRepo) UpdateMock(ctx context.Context, m *dommock.Mock) error {
	r.c.check(ctx, "repo.UpdateMock")
	return r.fakeRepo.UpdateMock(ctx, m)
}

func (r ctxTracingRepo) DeleteMock(ctx context.Context, id string) error {
	r.c.check(ctx, "repo.DeleteMock")
	return r.fakeRepo.DeleteMock(ctx, id)
}

func (r ctxTracingRepo) ListServices(ctx context.Context, collectionID string, withContent bool) ([]service.MockService, error) {
	r.c.check(ctx, "repo.ListServices")
	return r.fakeRepo.ListServices(ctx, collectionID, withContent)
}

type ctxTracingExecutor struct {
	*fakeExecutor
	c *ctxTrace
}

func (e ctxTracingExecutor) Try(ctx context.Context, req dommock.MockTryRequest) dommock.MockTryResult {
	e.c.check(ctx, "executor.Try")
	return e.fakeExecutor.Try(ctx, req)
}

func (e ctxTracingExecutor) State(ctx context.Context, collectionID string) (string, bool, error) {
	e.c.check(ctx, "executor.State")
	return e.fakeExecutor.State(ctx, collectionID)
}

func (e ctxTracingExecutor) Reset(ctx context.Context, prog mockserver.Program) error {
	e.c.check(ctx, "executor.Reset")
	return e.fakeExecutor.Reset(ctx, prog)
}

// Operações do pedido mantêm o contexto cancelável; apenas a recarga pós-escrita
// usa context.WithoutCancel (preservando os valores do pedido).
func TestContextPropagationPerCall(t *testing.T) {
	// reloadCalls é o que a recarga do programa faz, com o contexto que não cai.
	reloadCalls := []string{"repo.GetCollection: vale", "repo.ListMockSources: vale", "repo.GetMockConfig: vale", "executor.Reset: vale"}
	join := func(parts ...[]string) []string { return slices.Concat(parts...) }
	savedCfg := dommock.MockConfig{CollectionID: "c1", Port: 9000}

	cases := []struct {
		name string
		call func(ctx context.Context, s *Service) error
		want []string
	}{
		{
			name: "a visão geral",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.ListServers(ctx)
				return err
			},
			want: []string{"repo.ListMockConfigs: caiu", "repo.ListCollections: caiu"},
		},
		{
			name: "o servidor de mock da coleção",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.GetCollection(ctx, "c1")
				return err
			},
			want: []string{"repo.GetCollection: caiu", "repo.GetMockConfig: caiu", "repo.ListServices: caiu", "repo.ListMocks: caiu"},
		},
		{
			name: "configurar sem mudar o estado inicial",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.UpdateCollection(ctx, "c1", savedCfg, dommock.MockConfig{CollectionID: "c1", Port: 9001}, false)
				return err
			},
			want: []string{"repo.SaveMockConfig: caiu", "repo.ListServices: caiu", "repo.ListMocks: caiu"},
		},
		{
			// A gravação é do pedido; a recarga que ela dispara, não.
			name: "configurar com outro estado inicial",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.UpdateCollection(ctx, "c1", savedCfg, dommock.MockConfig{CollectionID: "c1", Port: 9000, Seed: `{"n":2}`}, false)
				return err
			},
			want: join([]string{"repo.SaveMockConfig: caiu"}, reloadCalls, []string{"repo.ListServices: caiu", "repo.ListMocks: caiu"}),
		},
		{
			name: "listar os mocks",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.List(ctx, "c1")
				return err
			},
			want: []string{"repo.ListMocks: caiu"},
		},
		{
			name: "criar um mock fixo",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.Create(ctx, "c1", dommock.Mock{Name: "novo", Path: "/novo"}, false)
				return err
			},
			want: []string{"repo.CreateMock: caiu"},
		},
		{
			name: "criar um mock com código",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.Create(ctx, "c1", dommock.Mock{Name: "novo", Path: "/novo", Kind: dommock.MockKindCode, Code: sampleCode}, false)
				return err
			},
			want: join([]string{"repo.ListMocks: caiu", "repo.CreateMock: caiu"}, reloadCalls),
		},
		{
			name: "buscar e atualizar um mock com código",
			call: func(ctx context.Context, s *Service) error {
				current, err := s.GetByID(ctx, "m2")
				if err != nil {
					return err
				}
				_, err = s.UpdateByID(ctx, current, dommock.Mock{Name: "outro nome"}, dto.PresentFields{"name": true}, false)
				return err
			},
			want: join([]string{"repo.GetMock: caiu", "repo.ListMocks: caiu", "repo.UpdateMock: caiu"}, reloadCalls),
		},
		{
			name: "apagar um mock com código",
			call: func(ctx context.Context, s *Service) error { return s.Delete(ctx, "m2") },
			want: join([]string{"repo.GetMock: caiu", "repo.DeleteMock: caiu"}, reloadCalls),
		},
		{
			name: "testar um manipulador",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.TryCode(ctx, "c1", dommock.MockTryRequest{Code: sampleCode}, false)
				return err
			},
			want: []string{"repo.GetCollection: caiu", "executor.Try: caiu"},
		},
		{
			name: "ler o estado",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.GetState(ctx, "c1")
				return err
			},
			want: []string{"repo.GetCollection: caiu", "repo.GetMockConfig: caiu", "executor.State: caiu"},
		},
		{
			// Ao contrário da recarga de depois de uma escrita, a de quem zera
			// o estado é o próprio pedido: lê o programa e recarrega com o
			// contexto dele.
			name: "zerar o estado",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.ResetState(ctx, "c1", false)
				return err
			},
			want: []string{"repo.GetCollection: caiu",
				"repo.GetCollection: caiu", "repo.ListMockSources: caiu", "repo.GetMockConfig: caiu", "executor.Reset: caiu",
				"repo.GetCollection: caiu", "repo.GetMockConfig: caiu", "executor.State: caiu"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			f.repo.mocks = []*dommock.Mock{fixedMock("m1", "fixo"), codeMock("m2", "codigo")}
			seen := &ctxTrace{}
			s := NewService(ctxTracingRepo{f.repo, seen}, f.manager, ctxTracingExecutor{f.executor.(*fakeExecutor), seen},
				f.services, slog.New(slog.DiscardHandler))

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

func TestLogRecordCarriesScopeContext(t *testing.T) {
	savedCfg := dommock.MockConfig{CollectionID: "c1", Port: 9000}
	nextSeed := dommock.MockConfig{CollectionID: "c1", Port: 9000, Seed: `{"n":2}`}

	cases := []struct {
		name string
		// failMethods são os métodos dos dublês que devolvem erro.
		failMethods []string
		call        func(ctx context.Context, s *Service) error
		want        []string
	}{
		{
			name: "as listas informativas que não se leem", failMethods: []string{"repo.ListServices", "repo.ListMocks"},
			call: func(ctx context.Context, s *Service) error {
				_, err := s.GetCollection(ctx, "c1")
				return err
			},
			want: []string{"log: não foi possível listar os serviços do mock: caiu", "log: não foi possível listar as rotas do mock: caiu"},
		},
		{
			name: "a recarga que não lê o programa", failMethods: []string{"repo.ListMockSources"},
			call: func(ctx context.Context, s *Service) error {
				_, err := s.UpdateCollection(ctx, "c1", savedCfg, nextSeed, false)
				return err
			},
			want: []string{"log: não foi possível ler o programa dos mocks para recarregar: vale"},
		},
		{
			name: "a recarga que o executor recusa", failMethods: []string{"executor.Reset"},
			call: func(ctx context.Context, s *Service) error {
				_, err := s.UpdateCollection(ctx, "c1", savedCfg, nextSeed, false)
				return err
			},
			want: []string{"log: não foi possível recarregar os mocks com código: vale"},
		},
		{
			name: "o mock da coleção removida que não desliga", failMethods: []string{"manager.Apply"},
			call: func(ctx context.Context, s *Service) error {
				s.StopForCollection(ctx, "c1")
				return nil
			},
			want: []string{"log: não foi possível desligar o mock da coleção removida: caiu"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			for _, method := range tc.failMethods {
				f.failures[method] = errDisk
			}
			seen := &ctxTrace{}
			s := NewService(f.repo, f.manager, f.executor, f.services, slog.New(ctxTracingLogHandler{seen}))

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
