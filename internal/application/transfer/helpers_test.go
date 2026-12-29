package transfer

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/flow"
	"github.com/lasfh/resqui/internal/domain/mock"
	domsvc "github.com/lasfh/resqui/internal/domain/service"
	"github.com/lasfh/resqui/internal/domain/shared"
	"github.com/lasfh/resqui/internal/domain/transfer"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

// fakeRepo é o transferRepo dos testes: tem uma coleção só,
// com o que a exportação lê dela, devolve a falha combinada para cada método
// e anota cada chamada que recebe, com os argumentos e o contexto, na ordem.
type fakeRepo struct {
	// failures é o erro que cada método devolve, pelo nome do método.
	failures map[string]error
	// calls é o que o serviço pediu: "Método argumentos".
	calls []string
	// contexts é o contexto de cada chamada, na ordem de calls.
	contexts []context.Context

	// collection é a coleção que GetCollection devolve; nil é a de sempre.
	collection *collection.Collection
	// folders, requests, envs, mocks, flows, seed e services são o
	// que as leituras da exportação devolvem.
	folders  []*collection.Folder
	requests []*collection.Request
	envs     []*environment.Environment
	mocks    []*mock.Mock
	flows    []*flow.Flow
	seed     string
	services []domsvc.MockService
	// files são os arquivos enviados que GetFile acha, pelo id.
	files map[string]string
	// env é o que GetEnvironment devolve; nil é o de sempre.
	env *environment.Environment
	// globals é o que GetGlobals devolve.
	globals environment.Globals
	// report é o que MergeGlobalVariables conta ter feito.
	report shared.MergeReport

	// imported é o que ImportCollection recebeu, e missing, os passos que
	// ele diz ter descartado.
	imported *transfer.Import
	missing  []transfer.MissingFlowStep
	// created é o ambiente que CreateEnvironment recebeu, como chegou.
	created environment.Environment
	// patches é o que MergeGlobalVariables recebeu.
	patches []shared.VariablePatch
}

// record guarda a chamada e o contexto dela, e devolve a falha combinada para
// o método (a primeira palavra), se houver.
func (r *fakeRepo) record(ctx context.Context, format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	r.calls = append(r.calls, call)
	r.contexts = append(r.contexts, ctx)
	method, _, _ := strings.Cut(call, " ")
	return r.failures[method]
}

// methods devolve só o nome do método de cada chamada, na ordem.
func (r *fakeRepo) methods() []string {
	names := make([]string, len(r.calls))
	for i, call := range r.calls {
		names[i], _, _ = strings.Cut(call, " ")
	}
	return names
}

// createdAt é a data do que o repositório de mentira grava.
var createdAt = shared.NewTimestamp(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))

// GetCollection devolve a coleção combinada, ou a de sempre com o id pedido.
func (r *fakeRepo) GetCollection(ctx context.Context, id string) (*collection.Collection, error) {
	if err := r.record(ctx, "GetCollection %s", id); err != nil {
		return nil, err
	}
	if r.collection != nil {
		return r.collection, nil
	}
	return &collection.Collection{ID: id, Name: "Loja", Options: collection.DefaultRunOptions()}, nil
}

// ListFolders devolve as pastas combinadas.
func (r *fakeRepo) ListFolders(ctx context.Context, collectionID string) ([]*collection.Folder, error) {
	if err := r.record(ctx, "ListFolders %s", collectionID); err != nil {
		return nil, err
	}
	return r.folders, nil
}

// ListRequests devolve as requisições combinadas.
func (r *fakeRepo) ListRequests(ctx context.Context, collectionID string) ([]*collection.Request, error) {
	if err := r.record(ctx, "ListRequests %s", collectionID); err != nil {
		return nil, err
	}
	return r.requests, nil
}

// ListEnvironments devolve os ambientes combinados.
func (r *fakeRepo) ListEnvironments(ctx context.Context, collectionID string) ([]*environment.Environment, error) {
	if err := r.record(ctx, "ListEnvironments %s", collectionID); err != nil {
		return nil, err
	}
	return r.envs, nil
}

// ListMocks devolve os mocks combinados.
func (r *fakeRepo) ListMocks(ctx context.Context, collectionID string) ([]*mock.Mock, error) {
	if err := r.record(ctx, "ListMocks %s", collectionID); err != nil {
		return nil, err
	}
	return r.mocks, nil
}

// ListFlows devolve os fluxos combinados.
func (r *fakeRepo) ListFlows(ctx context.Context, collectionID string) ([]*flow.Flow, error) {
	if err := r.record(ctx, "ListFlows %s", collectionID); err != nil {
		return nil, err
	}
	return r.flows, nil
}

// GetMockConfig devolve a configuração do mock com o estado inicial
// combinado.
func (r *fakeRepo) GetMockConfig(ctx context.Context, collectionID string) (mock.MockConfig, error) {
	if err := r.record(ctx, "GetMockConfig %s", collectionID); err != nil {
		return mock.MockConfig{}, err
	}
	return mock.MockConfig{CollectionID: collectionID, Seed: r.seed}, nil
}

// ListServices devolve os serviços combinados, e anota se o conteúdo dos
// arquivos foi pedido.
func (r *fakeRepo) ListServices(ctx context.Context, collectionID string, withContent bool) ([]domsvc.MockService, error) {
	if err := r.record(ctx, "ListServices %s content=%t", collectionID, withContent); err != nil {
		return nil, err
	}
	return r.services, nil
}

// GetFile devolve o arquivo enviado de id dado, ou o não encontrado.
func (r *fakeRepo) GetFile(ctx context.Context, id string) (*environment.UploadedFile, error) {
	if err := r.record(ctx, "GetFile %s", id); err != nil {
		return nil, err
	}
	name, ok := r.files[id]
	if !ok {
		return nil, shared.ErrNotFound
	}
	return &environment.UploadedFile{ID: id, Name: name}, nil
}

// ImportCollection guarda o que recebeu e dá um id e as datas à coleção, como
// o banco.
func (r *fakeRepo) ImportCollection(ctx context.Context, imp *transfer.Import) (transfer.ImportResult, error) {
	if err := r.record(ctx, "ImportCollection %q", imp.Collection.Name); err != nil {
		return transfer.ImportResult{}, err
	}
	r.imported = imp
	imp.Collection.ID = "nova"
	imp.Collection.CreatedAt, imp.Collection.UpdatedAt = createdAt, createdAt
	return transfer.ImportResult{MissingSteps: r.missing}, nil
}

// CreateEnvironment guarda o ambiente como chegou e lhe dá um id e as datas,
// como o banco.
func (r *fakeRepo) CreateEnvironment(ctx context.Context, e *environment.Environment) error {
	if err := r.record(ctx, "CreateEnvironment %s %q", e.CollectionID, e.Name); err != nil {
		return err
	}
	r.created = *e
	e.ID = "novo"
	e.CreatedAt, e.UpdatedAt = createdAt, createdAt
	return nil
}

// GetEnvironment devolve o ambiente combinado, ou o de sempre com o id
// pedido.
func (r *fakeRepo) GetEnvironment(ctx context.Context, id string) (*environment.Environment, error) {
	if err := r.record(ctx, "GetEnvironment %s", id); err != nil {
		return nil, err
	}
	if r.env != nil {
		return r.env, nil
	}
	return &environment.Environment{ID: id, CollectionID: "c1", Name: "Produção", Variables: []shared.KeyValue{
		{Key: "host", Value: "https://api.exemplo.com", Enabled: true},
		{Key: "token", Value: "s3gr3d0", Enabled: true, Secret: true},
	}}, nil
}

// MergeGlobalVariables guarda as variáveis que recebeu e devolve o relato
// combinado. As variáveis que ele diz terem ficado não são as que GetGlobals
// devolve: quem responde tem de ler de novo.
func (r *fakeRepo) MergeGlobalVariables(ctx context.Context, patches []shared.VariablePatch) (*shared.MergeResult, error) {
	keys := make([]string, len(patches))
	for i, v := range patches {
		keys[i] = v.Key
	}
	if err := r.record(ctx, "MergeGlobalVariables %v", keys); err != nil {
		return nil, err
	}
	r.patches = patches
	return &shared.MergeResult{
		Name:      "Globais",
		Variables: []shared.KeyValue{{Key: "da-mescla", Value: "não é a resposta", Enabled: true}},
		Report:    r.report,
	}, nil
}

// GetGlobals devolve as globais combinadas.
func (r *fakeRepo) GetGlobals(ctx context.Context) (environment.Globals, error) {
	if err := r.record(ctx, "GetGlobals"); err != nil {
		return environment.Globals{}, err
	}
	return r.globals, nil
}

// assertFailure confere que err é a falha do tipo e com a mensagem dados.
func assertFailure(t *testing.T, err error, kind apperr.Kind, msg string) {
	t.Helper()
	if err == nil {
		t.Fatalf("sem erro; queria %q", msg)
	}
	if err.Error() != msg {
		t.Errorf("mensagem = %q, quer %q", err.Error(), msg)
	}
	if got := apperr.KindOf(err); got != kind {
		t.Errorf("tipo = %v, quer %v (%v)", got, kind, err)
	}
}

// assertGenericError verifica apperr.Internal com frase pública no primeiro
// *apperr.Error e causa encadeada para o log.
func assertGenericError(t *testing.T, err error, msg string, cause error) {
	t.Helper()
	if err == nil {
		t.Fatalf("sem erro; queria %q", msg)
	}
	var appErr *apperr.Error
	if !errors.As(err, &appErr) || appErr.Kind != apperr.Internal || appErr.Err.Error() != msg {
		t.Errorf("a falha classificada = %+v, quer a do servidor com a frase %q", appErr, msg)
	}
	if got, want := err.Error(), msg+": "+cause.Error(); got != want {
		t.Errorf("o erro inteiro = %q, quer %q (é o que vai para o log)", got, want)
	}
	if !errors.Is(err, cause) {
		t.Errorf("a causa não é alcançável em %v", err)
	}
}
