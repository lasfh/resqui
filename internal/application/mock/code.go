package mock

import (
	"context"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
)

// mockIsolationProvider é opcional no executor para informar o sandbox usado
// (dommock.MockSandbox*).
type mockIsolationProvider interface {
	Isolation() string
}

var errNoMockExecutor = apperr.Fail(apperr.Unavailable,
	i18n.New("o executor de mocks com código não está disponível neste processo"))

// UnreadableStateError indica que o estado do mock existe mas não pôde ser lido
// (ex.: grande demais ou trabalhador ocupado), preservando Sandbox.
type UnreadableStateError struct {
	Err     error
	Sandbox string
}

func (e *UnreadableStateError) Error() string { return e.Err.Error() }

func (e *UnreadableStateError) Unwrap() error { return e.Err }

// CheckTryClient bloqueia testes de manipuladores vindos do MCP
// (executa código na máquina do usuário).
func (s *Service) CheckTryClient(_ context.Context, viaMCP bool) error {
	if viaMCP {
		return apperr.Fail(apperr.Forbidden, i18n.New("o cliente MCP não pode testar mock com código"))
	}
	return nil
}

// TryCode executa um manipulador uma vez em trabalhador avulso, sem ligar o
// mock nem alterar o estado no ar. Recusa chamadas do MCP.
func (s *Service) TryCode(ctx context.Context, collectionID string, req dommock.MockTryRequest, viaMCP bool) (dommock.MockTryResult, error) {
	if err := s.CheckTryClient(ctx, viaMCP); err != nil {
		return dommock.MockTryResult{}, err
	}
	if err := req.Validate(); err != nil {
		return dommock.MockTryResult{}, apperr.Fail(apperr.InvalidInput, err)
	}
	if _, err := s.repo.GetCollection(ctx, collectionID); err != nil {
		return dommock.MockTryResult{}, apperr.FromRepository(err, i18n.New("buscar coleção"))
	}
	if s.executor == nil {
		return dommock.MockTryResult{}, errNoMockExecutor
	}
	return s.executor.Try(ctx, req), nil
}

// GetState devolve o estado vivo do mock ou o estado inicial se não houver
// trabalhador ativo.
func (s *Service) GetState(ctx context.Context, collectionID string) (dommock.MockState, error) {
	if _, err := s.repo.GetCollection(ctx, collectionID); err != nil {
		return dommock.MockState{}, apperr.FromRepository(err, i18n.New("buscar coleção"))
	}
	cfg, err := s.repo.GetMockConfig(ctx, collectionID)
	if err != nil {
		return dommock.MockState{}, apperr.FromRepository(err, i18n.New("buscar configuração do mock"))
	}
	out := dommock.MockState{State: cfg.Seed}
	if out.State == "" {
		out.State = "{}"
	}
	if s.manager != nil {
		out.Running, _ = s.manager.Status(collectionID)
	}
	if e := s.executor; e != nil {
		setIsolation(&out, e)
		state, live, err := e.State(ctx, collectionID)
		if err != nil {
			// Propaga o motivo em vez de cair silenciosamente no estado inicial.
			return dommock.MockState{}, &UnreadableStateError{
				Err:     apperr.Fail(apperr.Conflict, err),
				Sandbox: out.Sandbox,
			}
		}
		if live {
			out.State = state
		}
	}
	out.Bytes = len(out.State)
	return out, nil
}

// ResetState restaura o estado inicial e recarrega o código no trabalhador.
// Recusa chamadas do MCP porque recarregar executa o código de topo.
func (s *Service) ResetState(ctx context.Context, collectionID string, viaMCP bool) (dommock.MockState, error) {
	if viaMCP {
		return dommock.MockState{}, apperr.Fail(apperr.Forbidden, i18n.New("o cliente MCP não pode zerar o estado do mock"))
	}
	if _, err := s.repo.GetCollection(ctx, collectionID); err != nil {
		return dommock.MockState{}, apperr.FromRepository(err, i18n.New("buscar coleção"))
	}
	if e := s.executor; e != nil {
		prog, err := s.program.CollectionProgram(ctx, collectionID)
		if err != nil {
			return dommock.MockState{}, apperr.FromRepository(err, i18n.New("ler o programa dos mocks"))
		}
		if err := e.Reset(ctx, prog); err != nil {
			return dommock.MockState{}, apperr.Fail(apperr.Unavailable, err)
		}
	}
	return s.GetState(ctx, collectionID)
}

func setIsolation(out *dommock.MockState, e executor) {
	if i, ok := e.(mockIsolationProvider); ok {
		out.Sandbox = i.Isolation()
	}
}

// reloadCodeMocks recarrega o programa com context.WithoutCancel para
// que um mock recém-gravado não fique defasado se o cliente desconectar.
func (s *Service) reloadCodeMocks(ctx context.Context, collectionID string) {
	e := s.executor
	if e == nil {
		return
	}
	ctx = context.WithoutCancel(ctx)
	prog, err := s.program.CollectionProgram(ctx, collectionID)
	if err != nil {
		s.log.WarnContext(ctx, "não foi possível ler o programa dos mocks para recarregar", "collection", collectionID, "error", err)
		return
	}
	if err := e.Reset(ctx, prog); err != nil {
		s.log.WarnContext(ctx, "não foi possível recarregar os mocks com código", "collection", collectionID, "error", err)
	}
}

// StopForCollection libera porta, trabalhador e serviços em contêiner de uma
// coleção removida.
func (s *Service) StopForCollection(ctx context.Context, collectionID string) {
	if s.manager != nil {
		if err := s.manager.Apply(dommock.MockConfig{CollectionID: collectionID, Enabled: false}); err != nil {
			s.log.WarnContext(ctx, "não foi possível desligar o mock da coleção removida", "collection", collectionID, "error", err)
		}
	}
	if e := s.executor; e != nil {
		e.Stop(collectionID)
	}
	// Os serviços em contêiner da coleção também: as linhas já foram com a
	// cascata, mas os contêineres e as imagens construídas são do gerente.
	if s.services != nil {
		s.services.RemoveCollection(collectionID)
	}
}
