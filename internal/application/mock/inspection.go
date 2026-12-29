package mock

import (
	"context"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
)

// TrafficInspector é a capacidade opcional do gerente de mocks para transmitir
// e limpar o log ao vivo das requisições atendidas por uma coleção.
type TrafficInspector interface {
	SubscribeTraffic(collectionID string, after uint64) (backlog []dommock.MockTrafficEntry, dropped uint64, reset bool, ch <-chan dommock.MockTrafficEvent, cancel func())
	ClearTraffic(collectionID string)
}

var errInspectionFromMCP = apperr.Fail(apperr.Forbidden,
	i18n.New("o cliente MCP não pode ler nem limpar o inspetor de tráfego dos mocks"))

// CheckInspectionClient recusa o acesso ao inspetor pelo cliente MCP.
func (s *Service) CheckInspectionClient(_ context.Context, viaMCP bool) error {
	if viaMCP {
		return errInspectionFromMCP
	}
	return nil
}

// SubscribeTraffic assina o histórico e os eventos ao vivo do servidor mock
// da coleção.
func (s *Service) SubscribeTraffic(ctx context.Context, collectionID string, after uint64, viaMCP bool) (backlog []dommock.MockTrafficEntry, dropped uint64, reset bool, ch <-chan dommock.MockTrafficEvent, cancel func(), err error) {
	if err = s.CheckInspectionClient(ctx, viaMCP); err != nil {
		return nil, 0, false, nil, nil, err
	}
	if _, err = s.repo.GetCollection(ctx, collectionID); err != nil {
		return nil, 0, false, nil, nil, apperr.FromRepository(err, i18n.New("buscar coleção"))
	}
	insp, ok := s.manager.(TrafficInspector)
	if !ok {
		return nil, 0, false, nil, nil, apperr.Fail(apperr.Unavailable, i18n.New("este processo não tem servidor mock"))
	}
	backlog, dropped, reset, ch, cancel = insp.SubscribeTraffic(collectionID, after)
	return backlog, dropped, reset, ch, cancel, nil
}

// ClearTraffic limpa as entradas do inspetor ao vivo do mock da coleção.
func (s *Service) ClearTraffic(ctx context.Context, collectionID string, viaMCP bool) error {
	if err := s.CheckInspectionClient(ctx, viaMCP); err != nil {
		return err
	}
	if _, err := s.repo.GetCollection(ctx, collectionID); err != nil {
		return apperr.FromRepository(err, i18n.New("buscar coleção"))
	}
	insp, ok := s.manager.(TrafficInspector)
	if !ok {
		return apperr.Fail(apperr.Unavailable, i18n.New("este processo não tem servidor mock"))
	}
	insp.ClearTraffic(collectionID)
	return nil
}
