// Package request contém as regras das requisições salvas: CRUD, mover e
// duplicar. A execução fica em internal/application/run e os exemplos em
// internal/application/example.
package request

import (
	"context"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

type requestRepo interface {
	GetCollection(ctx context.Context, id string) (*collection.Collection, error)
	CreateRequest(ctx context.Context, r *collection.Request) error
	GetRequest(ctx context.Context, id string) (*collection.Request, error)
	UpdateRequest(ctx context.Context, r *collection.Request) error
	DeleteRequest(ctx context.Context, id string) error
	MoveRequest(ctx context.Context, id string, folderID *string, position int) error
}

// immutableFields são os campos (nome JSON) imutáveis em um PUT: coleção, pasta e
// posição mudam só ao mover; sourceKey, só na sincronização.
var immutableFields = []string{"id", "collectionId", "folderId", "position", "sourceKey", "createdAt", "updatedAt"}

// Service tem as regras das requisições salvas.
type Service struct {
	repo requestRepo
}

// NewService devolve o serviço sobre o repositório.
func NewService(repo requestRepo) *Service {
	return &Service{repo: repo}
}

// GetCollection devolve a coleção em que a requisição será criada.
func (s *Service) GetCollection(ctx context.Context, id string) (*collection.Collection, error) {
	c, err := s.repo.GetCollection(ctx, id)
	if err != nil {
		return nil, apperr.FromRepository(err, i18n.New("buscar coleção"))
	}
	return c, nil
}

// Create grava req na coleção informada (ignorando collectionId e sourceKey
// do corpo) e devolve os avisos dos exemplos cortados no idioma do contexto.
// col não é relida aqui: remoção concorrente vira erro da gravação.
func (s *Service) Create(ctx context.Context, col *collection.Collection, req collection.Request) (*collection.Request, []shared.Warning, error) {
	if req.Name == "" {
		return nil, nil, apperr.Fail(apperr.InvalidInput, i18n.New("o nome da requisição é obrigatório"))
	}
	req.CollectionID = col.ID
	req.SourceKey = ""
	// Contado antes de gravar porque o repositório corta a lista em silêncio.
	warnings := examplesWarnings(i18n.FromContext(ctx), req.Name, req.Examples)
	if err := s.repo.CreateRequest(ctx, &req); err != nil {
		return nil, nil, apperr.FromRepository(err, i18n.New("criar requisição"))
	}
	return &req, warnings, nil
}

// Get devolve a requisição pelo id.
func (s *Service) Get(ctx context.Context, id string) (*collection.Request, error) {
	req, err := s.repo.GetRequest(ctx, id)
	if err != nil {
		return nil, apperr.FromRepository(err, i18n.New("buscar requisição"))
	}
	return req, nil
}

// Update aplica os campos presentes sobre current (via apperr.ApplyPresentFields),
// preservando os fixos. Não relê o registro: preserva a semântica de última
// escrita vence e garante 404 na gravação se removido durante a leitura do corpo.
func (s *Service) Update(ctx context.Context, current *collection.Request, incoming collection.Request, present dto.PresentFields) (*collection.Request, []shared.Warning, error) {
	apperr.ApplyPresentFields(current, incoming, present, immutableFields)
	var warnings []shared.Warning
	if present.Has("examples") {
		warnings = examplesWarnings(i18n.FromContext(ctx), current.Name, current.Examples)
	}
	if err := s.repo.UpdateRequest(ctx, current); err != nil {
		return nil, nil, apperr.FromRepository(err, i18n.New("atualizar requisição"))
	}
	return current, warnings, nil
}

// Delete remove a requisição.
func (s *Service) Delete(ctx context.Context, id string) error {
	if err := s.repo.DeleteRequest(ctx, id); err != nil {
		return apperr.FromRepository(err, i18n.New("remover requisição"))
	}
	return nil
}

// Move move a requisição para folderID (nil = raiz) na posição dada e relê o
// registro fora de transação.
func (s *Service) Move(ctx context.Context, id string, folderID *string, position int) (*collection.Request, error) {
	if err := s.repo.MoveRequest(ctx, id, folderID, position); err != nil {
		return nil, apperr.FromRepository(err, i18n.New("mover requisição"))
	}
	req, err := s.repo.GetRequest(ctx, id)
	if err != nil {
		return nil, apperr.FromRepository(err, i18n.New("buscar requisição"))
	}
	return req, nil
}

// Duplicate copia a requisição (com exemplos e novos IDs) no mesmo local da
// árvore, evitando trafegar corpos de exemplo pela rede.
func (s *Service) Duplicate(ctx context.Context, id string) (*collection.Request, error) {
	original, err := s.repo.GetRequest(ctx, id)
	if err != nil {
		return nil, apperr.FromRepository(err, i18n.New("buscar requisição"))
	}
	copied := *original
	copied.ID, copied.SourceKey = "", ""
	copied.Name = i18n.Tc(ctx, "%s (cópia)", original.Name)
	// Novos IDs evitam colisão na edição de exemplos entre original e cópia.
	copied.Examples = make([]collection.Example, len(original.Examples))
	for i, e := range original.Examples {
		e.ID = ""
		copied.Examples[i] = e
	}
	if err := s.repo.CreateRequest(ctx, &copied); err != nil {
		return nil, apperr.FromRepository(err, i18n.New("duplicar requisição"))
	}
	return &copied, nil
}

// examplesWarnings relata os cortes que o repositório aplicará em silêncio ao
// gravar. Os avisos saem em header para não poluir o corpo da Request.
func examplesWarnings(l i18n.Locale, name string, examples []collection.Example) []shared.Warning {
	var warnings []shared.Warning
	if len(examples) > collection.MaxExamples {
		warnings = append(warnings, shared.Warning{Code: shared.CodeExamplesTruncated, Path: name, Message: i18n.T(l,
			"só os primeiros %d exemplos foram guardados; vieram %d", collection.MaxExamples, len(examples))})
		examples = examples[:collection.MaxExamples]
	}
	for _, e := range examples {
		if len(e.Body) > collection.MaxExampleBodyBytes {
			warnings = append(warnings, shared.Warning{Code: shared.CodeExamplesTruncated, Path: name, Message: i18n.T(l,
				"o corpo do exemplo %q passou de %d MiB e foi cortado", e.Name, collection.MaxExampleBodyBytes>>20)})
		}
	}
	return warnings
}
