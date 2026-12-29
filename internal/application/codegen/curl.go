package codegen

import (
	"context"
	"errors"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/codegen"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// GetRequest busca a requisição salva antes da leitura do corpo de
// POST /api/requests/{id}/curl; o valor retornado é passado a ExportCurl.
func (s *Service) GetRequest(ctx context.Context, id string) (*collection.Request, error) {
	saved, err := s.repo.GetRequest(ctx, id)
	if err != nil {
		return nil, apperr.FromRepository(err, i18n.New("buscar requisição"))
	}
	return saved, nil
}

// ExportCurl gera o comando cURL equivalente à requisição usando o mesmo
// preparo de Generate. saved não é relida do banco para evitar corrida enquanto
// o corpo do pedido ainda chega.
func (s *Service) ExportCurl(ctx context.Context, saved *collection.Request, payload dto.RunPayload) (dto.CurlExport, error) {
	target := saved
	if payload.Request != nil {
		draft := *payload.Request
		draft.ID, draft.CollectionID, draft.FolderID = saved.ID, saved.CollectionID, saved.FolderID
		target = &draft
	}

	cgReq, notes, opts, err := s.requestForCodegen(ctx, target, payload)
	if err != nil {
		return dto.CurlExport{}, err
	}
	command, err := codegen.Generate("curl", cgReq, opts)
	switch {
	case errors.Is(err, codegen.ErrUnsupported):
		return dto.CurlExport{}, apperr.Fail(apperr.Unprocessable, err)
	case err != nil:
		return dto.CurlExport{}, apperr.Fail(apperr.InvalidInput, err)
	}
	return dto.CurlExport{Command: command, Notes: notes}, nil
}
