package environment

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	domenv "github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/shared"
)

type fakeRepo struct {
	failures map[string]error
	calls    []string
	contexts []context.Context
	written  *domenv.Environment
}

func (r *fakeRepo) record(ctx context.Context, format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	r.calls = append(r.calls, call)
	r.contexts = append(r.contexts, ctx)
	method, _, _ := strings.Cut(call, " ")
	return r.failures[method]
}

var createdAt = shared.NewTimestamp(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))

func savedEnv() *domenv.Environment {
	return &domenv.Environment{
		ID: "e1", CollectionID: "c1", Name: "dev",
		Variables: []shared.KeyValue{{Key: "a", Value: "1", Enabled: true, Secret: true}, {Key: "b", Value: "2", Enabled: true}},
		CreatedAt: createdAt, UpdatedAt: createdAt,
	}
}

func (r *fakeRepo) ListEnvironments(ctx context.Context, collectionID string) ([]*domenv.Environment, error) {
	if err := r.record(ctx, "ListEnvironments %s", collectionID); err != nil {
		return nil, err
	}
	return []*domenv.Environment{savedEnv()}, nil
}

func (r *fakeRepo) CreateEnvironment(ctx context.Context, e *domenv.Environment) error {
	if err := r.record(ctx, "CreateEnvironment %s %q", e.CollectionID, e.Name); err != nil {
		return err
	}
	e.ID = "novo"
	r.written = e
	return nil
}

func (r *fakeRepo) GetEnvironment(ctx context.Context, id string) (*domenv.Environment, error) {
	if err := r.record(ctx, "GetEnvironment %s", id); err != nil {
		return nil, err
	}
	return savedEnv(), nil
}

func (r *fakeRepo) UpdateEnvironment(ctx context.Context, e *domenv.Environment) error {
	if err := r.record(ctx, "UpdateEnvironment %s", e.ID); err != nil {
		return err
	}
	r.written = e
	return nil
}

func (r *fakeRepo) DeleteEnvironment(ctx context.Context, id string) error {
	return r.record(ctx, "DeleteEnvironment %s", id)
}

func (r *fakeRepo) MergeEnvironmentVariables(ctx context.Context, id string, patches []shared.VariablePatch) (*shared.MergeResult, error) {
	keys := make([]string, len(patches))
	for i, v := range patches {
		keys[i] = v.Key
	}
	if err := r.record(ctx, "MesclarVariaveisAmbiente %s %v", id, keys); err != nil {
		return nil, err
	}
	return &shared.MergeResult{
		Name:      "dev",
		Variables: []shared.KeyValue{{Key: "token", Value: "abc", Enabled: true}},
		Report:    shared.MergeReport{Created: keys},
	}, nil
}

func assertFailure(t *testing.T, err error, kind apperr.Kind, msg string) {
	t.Helper()
	if err == nil {
		t.Fatalf("sem erro; queria %q", msg)
	}
	if err.Error() != msg {
		t.Errorf("mensagem = %q, quer %q", err.Error(), msg)
	}
	if got := apperr.KindOf(err); got != kind {
		t.Errorf("tipo = %d, quer %d", got, kind)
	}
}

func TestListGetDelete(t *testing.T) {
	repo := &fakeRepo{}
	s := NewService(repo)

	list, err := s.List(t.Context(), "c1")
	if err != nil || !reflect.DeepEqual(list, []*domenv.Environment{savedEnv()}) {
		t.Errorf("List = %+v, %v", list, err)
	}
	e, err := s.Get(t.Context(), "e1")
	if err != nil || !reflect.DeepEqual(e, savedEnv()) {
		t.Errorf("Get = %+v, %v", e, err)
	}
	if err := s.Delete(t.Context(), "e1"); err != nil {
		t.Errorf("Delete = %v", err)
	}
	if want := []string{"ListEnvironments c1", "GetEnvironment e1", "DeleteEnvironment e1"}; !slices.Equal(repo.calls, want) {
		t.Errorf("o repositório recebeu %q, quer %q", repo.calls, want)
	}
}

func TestCreate(t *testing.T) {
	repo := &fakeRepo{}
	e, err := NewService(repo).Create(t.Context(), "c1", domenv.Environment{Name: "dev", CollectionID: "outra"})
	if err != nil {
		t.Fatal(err)
	}
	if e.ID != "novo" || e.CollectionID != "c1" || e.Name != "dev" || e != repo.written {
		t.Errorf("criado = %+v, gravado = %+v", e, repo.written)
	}
	if want := []string{`CreateEnvironment c1 "dev"`}; !slices.Equal(repo.calls, want) {
		t.Errorf("o repositório recebeu %q, quer %q", repo.calls, want)
	}

	repo = &fakeRepo{}
	_, err = NewService(repo).Create(t.Context(), "c1", domenv.Environment{})
	assertFailure(t, err, apperr.InvalidInput, "o nome do ambiente é obrigatório")
	if len(repo.calls) != 0 {
		t.Errorf("sem nome, o repositório foi chamado: %q", repo.calls)
	}
}

func TestUpdate(t *testing.T) {
	otherDate := shared.NewTimestamp(time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC))
	newVars := []shared.KeyValue{{Key: "b", Value: "2", Enabled: true}}
	cases := []struct {
		name     string
		incoming domenv.Environment
		present  dto.PresentFields
		wantName string
		wantVars []shared.KeyValue
	}{
		{"só o nome: as variáveis ficam", domenv.Environment{Name: "prod"}, dto.PresentFields{"name": true}, "prod", savedEnv().Variables},
		{
			"a lista de variáveis que vem substitui a gravada por inteiro",
			domenv.Environment{Variables: newVars}, dto.PresentFields{"variables": true}, "dev", newVars,
		},
		{`"variables": null é a lista vazia`, domenv.Environment{}, dto.PresentFields{"variables": true}, "dev", []shared.KeyValue{}},
		{
			"identidade, coleção e datas são aceitas no corpo e ignoradas",
			domenv.Environment{ID: "outro", CollectionID: "outra", Name: "prod", CreatedAt: otherDate, UpdatedAt: otherDate},
			dto.PresentFields{"id": true, "collectionId": true, "name": true, "createdAt": true, "updatedAt": true},
			"prod", savedEnv().Variables,
		},
		{"o que não veio não muda, tenha o valor que tiver", domenv.Environment{Name: "ignorado"}, dto.PresentFields{}, "dev", savedEnv().Variables},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := &fakeRepo{}
			current := savedEnv()
			e, err := NewService(repo).Update(t.Context(), current, c.incoming, c.present)
			if err != nil {
				t.Fatal(err)
			}
			want := savedEnv()
			want.Name, want.Variables = c.wantName, c.wantVars
			if !reflect.DeepEqual(e, want) {
				t.Errorf("devolveu %+v\nquer     %+v", e, want)
			}
			if e != current || e != repo.written {
				t.Errorf("o que foi devolvido não é o registro recebido, ou não é o que foi gravado: %+v", repo.written)
			}
			// Uma gravação e nenhuma releitura.
			if wantCalls := []string{"UpdateEnvironment e1"}; !slices.Equal(repo.calls, wantCalls) {
				t.Errorf("o repositório recebeu %q, quer %q", repo.calls, wantCalls)
			}
		})
	}
}

func TestPatchVariables(t *testing.T) {
	unmarkSecret := []shared.VariablePatch{{Key: "token", Value: "abc", Secret: new(false)}}

	repo := &fakeRepo{}
	resp, err := NewService(repo).PatchVariables(t.Context(), "e1", unmarkSecret, false)
	if err != nil {
		t.Fatal(err)
	}
	want := dto.VariablesMergeResponse{
		Name:      "dev",
		Variables: []shared.KeyValue{{Key: "token", Value: "abc", Enabled: true}},
		Created:   []string{"token"},
	}
	if !reflect.DeepEqual(resp, want) {
		t.Errorf("resposta = %+v\nquer       %+v", resp, want)
	}
	if wantCalls := []string{"MesclarVariaveisAmbiente e1 [token]"}; !slices.Equal(repo.calls, wantCalls) {
		t.Errorf("o repositório recebeu %q, quer %q", repo.calls, wantCalls)
	}

	rejections := []struct {
		name    string
		patches []shared.VariablePatch
		fromMCP bool
		kind    apperr.Kind
		msg     string
	}{
		{"nenhuma variável", nil, false, apperr.InvalidInput, "informe ao menos uma variável"},
		{"variável sem nome", []shared.VariablePatch{{Value: "x"}}, false, apperr.InvalidInput, "toda variável precisa de um nome"},
		{"tirar a marca de segredo pelo MCP", unmarkSecret, true, apperr.Forbidden, "a marca de segredo só pode ser retirada pela interface"},
	}
	for _, c := range rejections {
		t.Run(c.name, func(t *testing.T) {
			repo := &fakeRepo{}
			_, err := NewService(repo).PatchVariables(t.Context(), "e1", c.patches, c.fromMCP)
			assertFailure(t, err, c.kind, c.msg)
			if len(repo.calls) != 0 {
				t.Errorf("recusado, e o repositório foi chamado: %q", repo.calls)
			}
		})
	}
}

func TestRepositoryErrors(t *testing.T) {
	ctx := t.Context()
	disk := errors.New("disco cheio")
	cases := []struct {
		name   string
		method string
		ctxMsg string
		call   func(*Service) error
		calls  []string
	}{
		{
			"List", "ListEnvironments", "listar ambientes",
			func(s *Service) error { _, err := s.List(ctx, "c1"); return err },
			[]string{"ListEnvironments c1"},
		},
		{
			"Create", "CreateEnvironment", "criar ambiente",
			func(s *Service) error { _, err := s.Create(ctx, "c1", domenv.Environment{Name: "dev"}); return err },
			[]string{`CreateEnvironment c1 "dev"`},
		},
		{
			"Get", "GetEnvironment", "buscar ambiente",
			func(s *Service) error { _, err := s.Get(ctx, "e1"); return err },
			[]string{"GetEnvironment e1"},
		},
		{
			// O ambiente apagado entre a busca do handler e a gravação é o não
			// encontrado da gravação, com o contexto dela.
			"Update", "UpdateEnvironment", "atualizar ambiente",
			func(s *Service) error { _, err := s.Update(ctx, savedEnv(), domenv.Environment{}, nil); return err },
			[]string{"UpdateEnvironment e1"},
		},
		{
			"Delete", "DeleteEnvironment", "remover ambiente",
			func(s *Service) error { return s.Delete(ctx, "e1") },
			[]string{"DeleteEnvironment e1"},
		},
		{
			"PatchVariables", "MesclarVariaveisAmbiente", "definir variáveis",
			func(s *Service) error {
				_, err := s.PatchVariables(ctx, "e1", []shared.VariablePatch{{Key: "a"}}, false)
				return err
			},
			[]string{"MesclarVariaveisAmbiente e1 [a]"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := &fakeRepo{failures: map[string]error{c.method: shared.ErrNotFound}}
			assertFailure(t, c.call(NewService(repo)), apperr.NotFound, c.ctxMsg+": não encontrado")
			if !slices.Equal(repo.calls, c.calls) {
				t.Errorf("o repositório recebeu %q, quer %q", repo.calls, c.calls)
			}

			repo = &fakeRepo{failures: map[string]error{c.method: disk}}
			err := c.call(NewService(repo))
			assertFailure(t, err, apperr.Internal, c.ctxMsg+": disco cheio")
			if !errors.Is(err, disk) {
				t.Errorf("a causa se perdeu: %v", err)
			}
		})
	}
}
