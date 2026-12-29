package sync

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// ReadOnlyLock retorna apperr.Forbidden para coleções sincronizadas.
func ReadOnlyLock(c *collection.Collection) error {
	if c == nil || !c.ReadOnly() {
		return nil
	}
	return apperr.Fail(apperr.Forbidden, i18n.Errorf(
		"a coleção %q é sincronizada com %s e é somente leitura: altere o arquivo de origem ou desvincule a coleção",
		c.Name, c.Source.Path))
}

type lockTarget int

const (
	lockByCollection lockTarget = iota
	lockByFolder
	lockByRequest
)

// CheckCollection recusa edição se a coleção for sincronizada (nil se ausente, para o handler retornar 404).
func (s *Service) CheckCollection(ctx context.Context, id string) error {
	return s.checkEdit(ctx, lockByCollection, id)
}

// CheckFolder recusa edição se a coleção da pasta for sincronizada (nil se ausente).
func (s *Service) CheckFolder(ctx context.Context, id string) error {
	return s.checkEdit(ctx, lockByFolder, id)
}

// CheckRequest recusa edição se a coleção da requisição for sincronizada (nil se ausente).
func (s *Service) CheckRequest(ctx context.Context, id string) error {
	return s.checkEdit(ctx, lockByRequest, id)
}

func (s *Service) checkEdit(ctx context.Context, target lockTarget, id string) error {
	collectionID := id
	switch target {
	case lockByFolder:
		f, err := s.repo.GetFolder(ctx, id)
		if errors.Is(err, shared.ErrNotFound) {
			return nil
		}
		if err != nil {
			return apperr.FromRepository(err, i18n.New("buscar pasta"))
		}
		collectionID = f.CollectionID
	case lockByRequest:
		req, err := s.repo.GetRequest(ctx, id)
		if errors.Is(err, shared.ErrNotFound) {
			return nil
		}
		if err != nil {
			return apperr.FromRepository(err, i18n.New("buscar requisição"))
		}
		collectionID = req.CollectionID
	}
	c, err := s.repo.GetCollection(ctx, collectionID)
	if errors.Is(err, shared.ErrNotFound) {
		return nil
	}
	if err != nil {
		return apperr.FromRepository(err, i18n.New("buscar coleção"))
	}
	return ReadOnlyLock(c)
}

// MutatesSyncedFields diz se o PUT da coleção mexe no que é do arquivo: nome,
// descrição ou autenticação. Repetir os valores atuais — a interface manda o
// objeto inteiro de volta ao salvar os headers — não é mudar.
func MutatesSyncedFields(before, after *collection.Collection) bool {
	return before.Name != after.Name || before.Description != after.Description ||
		!sameAuth(before.Auth, after.Auth)
}

// sameAuth compara duas autenticações pelo JSON, que é como elas são
// gravadas: params vazio e ausente são o mesmo, e a ordem do mapa não conta.
func sameAuth(a, b collection.Auth) bool {
	ja, errA := json.Marshal(a)
	jb, errB := json.Marshal(b)
	return errA == nil && errB == nil && string(ja) == string(jb)
}
