package folder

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
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
)

type fakeRepo struct {
	failures map[string]error
	calls    []string
	contexts []context.Context
	written  *collection.Folder
}

func (r *fakeRepo) record(ctx context.Context, format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	r.calls = append(r.calls, call)
	r.contexts = append(r.contexts, ctx)
	method, _, _ := strings.Cut(call, " ")
	return r.failures[method]
}

var createdAt = shared.NewTimestamp(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))

func savedFolder() *collection.Folder {
	return &collection.Folder{
		ID: "p1", CollectionID: "c1", ParentID: new("p0"), Name: "v1", Description: "a de sempre",
		Headers:  []shared.KeyValue{{Key: "X-A", Value: "1", Enabled: true}, {Key: "X-B", Value: "2", Enabled: true}},
		Auth:     collection.Auth{Type: collection.AuthBasic, Username: "ana", Password: "segredo", Params: map[string]string{"realm": "r"}},
		Scripts:  script.Scripts{PreRequest: "antes()", Test: "depois()"},
		Position: 4, CreatedAt: createdAt, UpdatedAt: createdAt,
	}
}

func parentLabel(id *string) string {
	if id == nil {
		return "<raiz>"
	}
	return *id
}

func (r *fakeRepo) GetCollection(ctx context.Context, id string) (*collection.Collection, error) {
	if err := r.record(ctx, "GetCollection %s", id); err != nil {
		return nil, err
	}
	return &collection.Collection{ID: id, Name: "Demo"}, nil
}

func (r *fakeRepo) CreateFolder(ctx context.Context, f *collection.Folder) error {
	if err := r.record(ctx, "CreateFolder %s %q pai=%s", f.CollectionID, f.Name, parentLabel(f.ParentID)); err != nil {
		return err
	}
	f.ID = "nova"
	r.written = f
	return nil
}

func (r *fakeRepo) GetFolder(ctx context.Context, id string) (*collection.Folder, error) {
	if err := r.record(ctx, "GetFolder %s", id); err != nil {
		return nil, err
	}
	return savedFolder(), nil
}

func (r *fakeRepo) UpdateFolder(ctx context.Context, f *collection.Folder) error {
	if err := r.record(ctx, "UpdateFolder %s", f.ID); err != nil {
		return err
	}
	r.written = f
	return nil
}

func (r *fakeRepo) DeleteFolder(ctx context.Context, id string) error {
	return r.record(ctx, "DeleteFolder %s", id)
}

func (r *fakeRepo) MoveFolder(ctx context.Context, id string, parentID *string, position int) error {
	return r.record(ctx, "MoveFolder %s pai=%s posição=%d", id, parentLabel(parentID), position)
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

func TestGetCollectionGetDelete(t *testing.T) {
	repo := &fakeRepo{}
	s := NewService(repo)

	c, err := s.GetCollection(t.Context(), "c1")
	if err != nil || !reflect.DeepEqual(c, &collection.Collection{ID: "c1", Name: "Demo"}) {
		t.Errorf("GetCollection = %+v, %v", c, err)
	}
	f, err := s.Get(t.Context(), "p1")
	if err != nil || !reflect.DeepEqual(f, savedFolder()) {
		t.Errorf("Get = %+v, %v", f, err)
	}
	if err := s.Delete(t.Context(), "p1"); err != nil {
		t.Errorf("Delete = %v", err)
	}
	if want := []string{"GetCollection c1", "GetFolder p1", "DeleteFolder p1"}; !slices.Equal(repo.calls, want) {
		t.Errorf("o repositório recebeu %q, quer %q", repo.calls, want)
	}
}

func TestCreate(t *testing.T) {
	col := &collection.Collection{ID: "c1", Name: "Demo"}

	repo := &fakeRepo{}
	f, err := NewService(repo).Create(t.Context(), col, collection.Folder{Name: "v1", CollectionID: "outra", ParentID: new("p0"), Position: 9})
	if err != nil {
		t.Fatal(err)
	}
	if f.ID != "nova" || f.CollectionID != "c1" || f.Name != "v1" || f.ParentID == nil || *f.ParentID != "p0" || f.Position != 9 || f != repo.written {
		t.Errorf("criada = %+v, gravada = %+v", f, repo.written)
	}
	// Uma gravação, e nenhuma leitura.
	if want := []string{`CreateFolder c1 "v1" pai=p0`}; !slices.Equal(repo.calls, want) {
		t.Errorf("o repositório recebeu %q, quer %q", repo.calls, want)
	}

	for _, unnamed := range []collection.Folder{{}, {Description: "só a descrição", ParentID: new("p0")}} {
		repo = &fakeRepo{}
		_, err = NewService(repo).Create(t.Context(), col, unnamed)
		assertFailure(t, err, apperr.InvalidInput, "o nome da pasta é obrigatório")
		if len(repo.calls) != 0 {
			t.Errorf("sem nome, o repositório foi chamado: %q", repo.calls)
		}
	}

	// O nome só de espaços é um nome: a regra é o campo vazio, e não o texto
	// aparado. E basta uma letra, ou um espaço: não há tamanho mínimo.
	for _, name := range []string{"  ", " ", "x"} {
		repo = &fakeRepo{}
		if f, err := NewService(repo).Create(t.Context(), col, collection.Folder{Name: name}); err != nil || f.Name != name {
			t.Errorf("o nome %q = %+v, %v; quer a pasta criada", name, f, err)
		}
	}
}

func TestUpdate(t *testing.T) {
	otherDate := shared.NewTimestamp(time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC))
	newHeaders := []shared.KeyValue{{Key: "X-C", Value: "3", Enabled: true}}
	cases := []struct {
		name     string
		incoming collection.Folder
		present  dto.PresentFields
		want     func(*collection.Folder)
	}{
		{
			"só o nome: o resto fica", collection.Folder{Name: "v2"}, dto.PresentFields{"name": true},
			func(f *collection.Folder) { f.Name = "v2" },
		},
		{
			"a descrição vazia que veio apaga a gravada", collection.Folder{}, dto.PresentFields{"description": true},
			func(f *collection.Folder) { f.Description = "" },
		},
		{
			"a lista de headers que vem substitui a gravada por inteiro",
			collection.Folder{Headers: newHeaders}, dto.PresentFields{"headers": true},
			func(f *collection.Folder) { f.Headers = newHeaders },
		},
		{
			// O repositório normaliza ao gravar; o serviço entrega o que veio.
			`"headers": null chega ao repositório como veio`, collection.Folder{}, dto.PresentFields{"headers": true},
			func(f *collection.Folder) { f.Headers = nil },
		},
		{
			// O segredo do tipo de autenticação anterior não sobrevive à troca.
			"a autenticação que vem substitui a gravada por inteiro",
			collection.Folder{Auth: collection.Auth{Type: collection.AuthBearer, Token: "t"}}, dto.PresentFields{"auth": true},
			func(f *collection.Folder) { f.Auth = collection.Auth{Type: collection.AuthBearer, Token: "t"} },
		},
		{
			// A fase de script que não vier fica vazia.
			"os scripts que vêm substituem os gravados por inteiro",
			collection.Folder{Scripts: script.Scripts{Test: "só o teste()"}}, dto.PresentFields{"scripts": true},
			func(f *collection.Folder) { f.Scripts = script.Scripts{Test: "só o teste()"} },
		},
		{
			"identidade, coleção, pai, posição e datas são aceitos no corpo e ignorados",
			collection.Folder{ID: "outro", CollectionID: "outra", ParentID: new("p9"), Position: 99, Name: "v2", CreatedAt: otherDate, UpdatedAt: otherDate},
			dto.PresentFields{"id": true, "collectionId": true, "parentId": true, "position": true, "name": true, "createdAt": true, "updatedAt": true},
			func(f *collection.Folder) { f.Name = "v2" },
		},
		{
			// O pai nulo que vem no corpo não leva a pasta para a raiz: mover é
			// de outra rota.
			`"parentId": null não move a pasta`, collection.Folder{}, dto.PresentFields{"parentId": true},
			func(*collection.Folder) {},
		},
		{
			"o que não veio não muda, tenha o valor que tiver",
			collection.Folder{Name: "ignorado", Description: "ignorada", Headers: newHeaders, Auth: collection.Auth{Type: collection.AuthNone}, Scripts: script.Scripts{Test: "x"}},
			dto.PresentFields{}, func(*collection.Folder) {},
		},
		{
			// A presença casa como o decodificador casa as chaves.
			"a chave em outra caixa conta como presente", collection.Folder{Name: "caixa"}, dto.PresentFields{"NAME": true},
			func(f *collection.Folder) { f.Name = "caixa" },
		},
		{
			// O PUT não exige nome: só a criação.
			"o nome vazio que veio é gravado", collection.Folder{}, dto.PresentFields{"name": true},
			func(f *collection.Folder) { f.Name = "" },
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := &fakeRepo{}
			current := savedFolder()
			f, err := NewService(repo).Update(t.Context(), current, c.incoming, c.present)
			if err != nil {
				t.Fatal(err)
			}
			want := savedFolder()
			c.want(want)
			if !reflect.DeepEqual(f, want) {
				t.Errorf("devolveu %+v\nquer     %+v", f, want)
			}
			if f != current || f != repo.written {
				t.Errorf("o que foi devolvido não é o registro recebido, ou não é o que foi gravado: %+v", repo.written)
			}
			if wantCalls := []string{"UpdateFolder p1"}; !slices.Equal(repo.calls, wantCalls) {
				t.Errorf("o repositório recebeu %q, quer %q", repo.calls, wantCalls)
			}
		})
	}
}

func TestMove(t *testing.T) {
	cases := []struct {
		name     string
		parentID *string
		position int
		calls    []string
	}{
		{"para dentro de outra pasta", new("p9"), 3, []string{"MoveFolder p1 pai=p9 posição=3", "GetFolder p1"}},
		{"para a raiz", nil, 7, []string{"MoveFolder p1 pai=<raiz> posição=7", "GetFolder p1"}},
		{"para a posição zero", new("p9"), 0, []string{"MoveFolder p1 pai=p9 posição=0", "GetFolder p1"}},
		{"para uma posição negativa", nil, -2, []string{"MoveFolder p1 pai=<raiz> posição=-2", "GetFolder p1"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := &fakeRepo{}
			f, err := NewService(repo).Move(t.Context(), "p1", c.parentID, c.position)
			if err != nil {
				t.Fatal(err)
			}
			// A resposta é a pasta como a busca a devolveu.
			if !reflect.DeepEqual(f, savedFolder()) {
				t.Errorf("devolveu %+v, quer a pasta relida", f)
			}
			if !slices.Equal(repo.calls, c.calls) {
				t.Errorf("o repositório recebeu %q, quer %q", repo.calls, c.calls)
			}
		})
	}
}

func TestDestinationRejections(t *testing.T) {
	foreignErr := i18n.Errorf("pasta-pai pertence a outra coleção")

	repo := &fakeRepo{failures: map[string]error{"MoveFolder": shared.ErrCycle}}
	_, err := NewService(repo).Move(t.Context(), "p1", new("p1"), 0)
	assertFailure(t, err, apperr.InvalidInput, "movimento criaria um ciclo na árvore")
	if !errors.Is(err, shared.ErrCycle) {
		t.Errorf("o ciclo deixou de ser a sentinela: %v", err)
	}
	if want := []string{"MoveFolder p1 pai=p1 posição=0"}; !slices.Equal(repo.calls, want) {
		t.Errorf("depois do ciclo o repositório recebeu %q, quer %q", repo.calls, want)
	}

	repo = &fakeRepo{failures: map[string]error{"MoveFolder": foreignErr}}
	_, err = NewService(repo).Move(t.Context(), "p1", new("alheia"), 0)
	assertFailure(t, err, apperr.Internal, "mover pasta: pasta-pai pertence a outra coleção")

	repo = &fakeRepo{failures: map[string]error{"CreateFolder": foreignErr}}
	_, err = NewService(repo).Create(t.Context(), &collection.Collection{ID: "c1"}, collection.Folder{Name: "v1", ParentID: new("alheia")})
	assertFailure(t, err, apperr.Internal, "criar pasta: pasta-pai pertence a outra coleção")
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
			"GetCollection", "GetCollection", "buscar coleção",
			func(s *Service) error { _, err := s.GetCollection(ctx, "c1"); return err },
			[]string{"GetCollection c1"},
		},
		{
			// A pasta-pai que não existe é o não encontrado da criação.
			"Create", "CreateFolder", "criar pasta",
			func(s *Service) error {
				_, err := s.Create(ctx, &collection.Collection{ID: "c1"}, collection.Folder{Name: "v1"})
				return err
			},
			[]string{`CreateFolder c1 "v1" pai=<raiz>`},
		},
		{
			"Get", "GetFolder", "buscar pasta",
			func(s *Service) error { _, err := s.Get(ctx, "p1"); return err },
			[]string{"GetFolder p1"},
		},
		{
			// A pasta apagada entre a busca do handler e a gravação é o não
			// encontrado da gravação, com o contexto dela.
			"Update", "UpdateFolder", "atualizar pasta",
			func(s *Service) error { _, err := s.Update(ctx, savedFolder(), collection.Folder{}, nil); return err },
			[]string{"UpdateFolder p1"},
		},
		{
			"Delete", "DeleteFolder", "remover pasta",
			func(s *Service) error { return s.Delete(ctx, "p1") },
			[]string{"DeleteFolder p1"},
		},
		{
			// A pasta e a pasta-pai que não existem dão o mesmo não encontrado.
			"Move, ao mover", "MoveFolder", "mover pasta",
			func(s *Service) error { _, err := s.Move(ctx, "p1", nil, 1); return err },
			[]string{"MoveFolder p1 pai=<raiz> posição=1"},
		},
		{
			// A pasta apagada entre o mover e a busca que responde.
			"Move, ao reler", "GetFolder", "buscar pasta",
			func(s *Service) error { _, err := s.Move(ctx, "p1", nil, 1); return err },
			[]string{"MoveFolder p1 pai=<raiz> posição=1", "GetFolder p1"},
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

func TestImmutablePUTFields(t *testing.T) {
	want := []string{"id", "collectionId", "parentId", "position", "createdAt", "updatedAt"}
	if !slices.Equal(immutableFields, want) {
		t.Errorf("immutableFields = %q, quer %q", immutableFields, want)
	}
}
