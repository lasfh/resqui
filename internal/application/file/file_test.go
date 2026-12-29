package file

import (
	"context"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/shared"
)

type fakeRepo struct {
	failures     map[string]error
	failuresByID map[string]error
	calls        []string
	contexts     []context.Context
}

func (r *fakeRepo) record(ctx context.Context, format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	r.calls = append(r.calls, call)
	r.contexts = append(r.contexts, ctx)
	method, _, _ := strings.Cut(call, " ")
	return r.failures[method]
}

func (r *fakeRepo) SaveFile(ctx context.Context, name, contentType string, content io.Reader) (*environment.UploadedFile, error) {
	read, err := io.ReadAll(content)
	if err != nil {
		return nil, err
	}
	if err := r.record(ctx, "SaveFile %q %q %q", name, contentType, read); err != nil {
		return nil, err
	}
	return &environment.UploadedFile{ID: "novo", Name: name, ContentType: contentType, Size: int64(len(read))}, nil
}

func (r *fakeRepo) GetFile(ctx context.Context, id string) (*environment.UploadedFile, error) {
	if err := r.record(ctx, "GetFile %s", id); err != nil {
		return nil, err
	}
	return &environment.UploadedFile{ID: id, Name: id + ".bin", ContentType: "application/pdf", Size: 3}, nil
}

func (r *fakeRepo) ReadFile(ctx context.Context, id string) (*environment.UploadedFile, []byte, error) {
	if err := r.record(ctx, "ReadFile %s", id); err != nil {
		return nil, nil, err
	}
	if err := r.failuresByID[id]; err != nil {
		return nil, nil, err
	}
	return &environment.UploadedFile{ID: id, Name: id + ".bin", ContentType: "tipo/" + id}, []byte("conteúdo de " + id), nil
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

func TestSave(t *testing.T) {
	repo := &fakeRepo{}
	saved, err := NewService(repo).Save(t.Context(), "dados.bin", "application/pdf", strings.NewReader("%PDF"))
	if err != nil {
		t.Fatal(err)
	}
	if want := (&environment.UploadedFile{ID: "novo", Name: "dados.bin", ContentType: "application/pdf", Size: 4}); !reflect.DeepEqual(saved, want) {
		t.Errorf("salvo = %+v, quer %+v", saved, want)
	}
	if want := []string{`SaveFile "dados.bin" "application/pdf" "%PDF"`}; !slices.Equal(repo.calls, want) {
		t.Errorf("o repositório recebeu %q, quer %q", repo.calls, want)
	}

	// O nome e o tipo vão como vieram, vazios inclusive: o padrão do tipo é
	// do repositório.
	repo = &fakeRepo{}
	if _, err := NewService(repo).Save(t.Context(), "", "", strings.NewReader("")); err != nil {
		t.Fatal(err)
	}
	if want := []string{`SaveFile "" "" ""`}; !slices.Equal(repo.calls, want) {
		t.Errorf("o repositório recebeu %q, quer %q", repo.calls, want)
	}

	wrapped := fmt.Errorf("gravar: %w", shared.ErrFileTooLarge)
	for _, cause := range []error{shared.ErrFileTooLarge, wrapped} {
		repo = &fakeRepo{failures: map[string]error{"SaveFile": cause}}
		saved, err := NewService(repo).Save(t.Context(), "grande.bin", "", strings.NewReader("x"))
		assertFailure(t, err, apperr.TooLarge, cause.Error())
		if !errors.Is(err, shared.ErrFileTooLarge) {
			t.Errorf("a sentinela se perdeu: %v", err)
		}
		if saved != nil {
			t.Errorf("recusado, e devolveu %+v", saved)
		}
	}
}

func TestGet(t *testing.T) {
	repo := &fakeRepo{}
	f, err := NewService(repo).Get(t.Context(), "a1")
	if err != nil {
		t.Fatal(err)
	}
	if want := (&environment.UploadedFile{ID: "a1", Name: "a1.bin", ContentType: "application/pdf", Size: 3}); !reflect.DeepEqual(f, want) {
		t.Errorf("arquivo = %+v, quer %+v", f, want)
	}
	if want := []string{"GetFile a1"}; !slices.Equal(repo.calls, want) {
		t.Errorf("o repositório recebeu %q, quer %q", repo.calls, want)
	}
}

func TestResolve(t *testing.T) {
	file := func(id string) httpclient.File {
		return httpclient.File{Name: id + ".bin", ContentType: "tipo/" + id, Content: []byte("conteúdo de " + id)}
	}
	cases := []struct {
		name  string
		body  collection.Body
		want  map[string]httpclient.File
		calls []string
	}{
		{name: "corpo vazio", body: collection.Body{}},
		{name: "corpo de texto", body: collection.Body{Mode: collection.BodyRaw, Raw: `{"a":1}`}},
		{
			// O campo de texto não é arquivo, mesmo trazendo um id.
			name: "formulário só de texto",
			body: collection.Body{Mode: collection.BodyMultipart, Fields: []collection.BodyField{{Key: "nome", Value: "ana", FileID: "a9", Enabled: true}}},
		},
		{
			name: "corpo binário", body: collection.Body{Mode: collection.BodyBinary, FileID: "a1"},
			want: map[string]httpclient.File{"a1": file("a1")}, calls: []string{"ReadFile a1"},
		},
		{
			name: "campos de arquivo, com um repetido",
			body: collection.Body{Mode: collection.BodyMultipart, Fields: []collection.BodyField{
				{Key: "nome", Value: "ana", Enabled: true},
				{Key: "foto", Type: "file", FileID: "a2", Enabled: true},
				{Key: "anexo", Type: "file", FileID: "a3"},
				{Key: "de novo", Type: "file", FileID: "a2", Enabled: true},
			}},
			want:  map[string]httpclient.File{"a2": file("a2"), "a3": file("a3")},
			calls: []string{"ReadFile a2", "ReadFile a3"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := &fakeRepo{}
			got, err := NewService(repo).Resolve(t.Context(), c.body)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("arquivos = %+v, quer %+v", got, c.want)
			}
			// Sem arquivo é nil, e não um mapa vazio: é o que quem chama põe
			// no pedido ao engine.
			if c.want == nil && got != nil {
				t.Errorf("sem arquivo nenhum devolveu %+v, quer nil", got)
			}
			if !slices.Equal(repo.calls, c.calls) {
				t.Errorf("o repositório recebeu %q, quer %q", repo.calls, c.calls)
			}
		})
	}
}

func TestResolveReturnsRawRepositoryError(t *testing.T) {
	body := collection.Body{Mode: collection.BodyMultipart, Fields: []collection.BodyField{
		{Key: "um", Type: "file", FileID: "a1"},
		{Key: "dois", Type: "file", FileID: "a2"},
		{Key: "três", Type: "file", FileID: "a3"},
	}}
	disk := errors.New("disco cheio")
	for _, cause := range []error{shared.ErrNotFound, disk} {
		repo := &fakeRepo{failuresByID: map[string]error{"a2": cause}}
		got, err := NewService(repo).Resolve(t.Context(), body)
		if err != cause {
			t.Errorf("erro = %v, quer o próprio %v", err, cause)
		}
		if typed, ok := errors.AsType[*apperr.Error](err); ok {
			t.Errorf("o erro veio classificado (%d): quem classifica é quem chama", typed.Kind)
		}
		if got != nil {
			t.Errorf("com erro, devolveu %+v", got)
		}
		if want := []string{"ReadFile a1", "ReadFile a2"}; !slices.Equal(repo.calls, want) {
			t.Errorf("o repositório recebeu %q, quer %q", repo.calls, want)
		}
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
			"Save", "SaveFile", "salvar arquivo",
			func(s *Service) error { _, err := s.Save(ctx, "n", "t", strings.NewReader("c")); return err },
			[]string{`SaveFile "n" "t" "c"`},
		},
		{
			"Get", "GetFile", "buscar arquivo",
			func(s *Service) error { _, err := s.Get(ctx, "a1"); return err },
			[]string{"GetFile a1"},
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
