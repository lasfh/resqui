// Package file implementa as regras dos arquivos anexados ao corpo das
// requisições (metadados no banco, conteúdo em disco).
package file

import (
	"context"
	"errors"
	"io"

	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

type fileRepo interface {
	SaveFile(ctx context.Context, name, contentType string, r io.Reader) (*environment.UploadedFile, error)
	GetFile(ctx context.Context, id string) (*environment.UploadedFile, error)
	ReadFile(ctx context.Context, id string) (*environment.UploadedFile, []byte, error)
}

// Service implementa as regras dos arquivos enviados (sem estado interno).
type Service struct {
	repo fileRepo
}

// NewService cria o serviço de arquivos sobre repo.
func NewService(repo fileRepo) *Service {
	return &Service{repo: repo}
}

// Save persiste content e devolve os metadados. O teto é imposto pelo
// repositório (shared.MaxFileBytes).
func (s *Service) Save(ctx context.Context, name, contentType string, content io.Reader) (*environment.UploadedFile, error) {
	saved, err := s.repo.SaveFile(ctx, name, contentType, content)
	if errors.Is(err, shared.ErrFileTooLarge) {
		return nil, apperr.Fail(apperr.TooLarge, err)
	}
	if err != nil {
		return nil, apperr.FromRepository(err, i18n.New("salvar arquivo"))
	}
	return saved, nil
}

// Get devolve os metadados do arquivo pelo id.
func (s *Service) Get(ctx context.Context, id string) (*environment.UploadedFile, error) {
	f, err := s.repo.GetFile(ctx, id)
	if err != nil {
		return nil, apperr.FromRepository(err, i18n.New("buscar arquivo"))
	}
	return f, nil
}

// Resolve carrega os arquivos referenciados por body. Devolve erros crus do
// repositório para que cada chamador os embrulhe com o próprio contexto via
// apperr.FromRepository.
func (s *Service) Resolve(ctx context.Context, body collection.Body) (map[string]httpclient.File, error) {
	ids := body.FileIDs()
	if len(ids) == 0 {
		return nil, nil
	}
	out := make(map[string]httpclient.File, len(ids))
	for _, id := range ids {
		meta, content, err := s.repo.ReadFile(ctx, id)
		if err != nil {
			return nil, err
		}
		out[id] = httpclient.File{Name: meta.Name, ContentType: meta.ContentType, Content: content}
	}
	return out, nil
}
