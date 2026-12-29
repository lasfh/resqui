package cookie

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
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

type callerMarker struct{}

type fakeRepo struct {
	failures map[string]error
	calls    []string
	contexts []string
}

func (r *fakeRepo) record(ctx context.Context, format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	r.calls = append(r.calls, call)
	method, _, _ := strings.Cut(call, " ")
	state := "vale"
	if ctx.Err() != nil {
		state = "caiu"
	}
	if ctx.Value(callerMarker{}) == nil {
		state += ", e não saiu do contexto de quem pediu"
	}
	r.contexts = append(r.contexts, method+": "+state)
	return r.failures[method]
}

func storedCookies() []execution.JarCookie {
	ts := shared.NewTimestamp(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	return []execution.JarCookie{{Domain: "exemplo.test", Path: "/", Name: "sid", Value: "abc", HostOnly: true, UpdatedAt: ts}}
}

func cookieKeys(cookies []execution.JarCookie) []string {
	out := make([]string, len(cookies))
	for i, c := range cookies {
		out[i] = c.Domain + "|" + c.Path + "|" + c.Name
	}
	return out
}

func (r *fakeRepo) GetCollection(ctx context.Context, id string) (*collection.Collection, error) {
	if err := r.record(ctx, "GetCollection %s", id); err != nil {
		return nil, err
	}
	if id != "c1" {
		return nil, shared.ErrNotFound
	}
	return &collection.Collection{ID: "c1", Name: "Loja"}, nil
}

func (r *fakeRepo) ListJarCookies(ctx context.Context, collectionID string) ([]execution.JarCookie, error) {
	if err := r.record(ctx, "ListJarCookies %s", collectionID); err != nil {
		return nil, err
	}
	return storedCookies(), nil
}

func (r *fakeRepo) ClearJarCookies(ctx context.Context, collectionID string) error {
	return r.record(ctx, "ClearJarCookies %s", collectionID)
}

func (r *fakeRepo) SaveJarCookies(ctx context.Context, collectionID string, save, remove []execution.JarCookie) error {
	return r.record(ctx, "SaveJarCookies %s gravar=%q apagar=%q", collectionID, cookieKeys(save), cookieKeys(remove))
}

func callerCtx(t *testing.T) context.Context {
	t.Helper()
	return context.WithValue(t.Context(), callerMarker{}, t.Name())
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

func TestList(t *testing.T) {
	repo := &fakeRepo{}
	cookies, err := NewService(repo).List(callerCtx(t), "c1")
	if err != nil || !reflect.DeepEqual(cookies, storedCookies()) {
		t.Errorf("List = %+v, %v", cookies, err)
	}
	if want := []string{"GetCollection c1", "ListJarCookies c1"}; !slices.Equal(repo.calls, want) {
		t.Errorf("o repositório recebeu %q, quer %q", repo.calls, want)
	}

	repo = &fakeRepo{}
	cookies, err = NewService(repo).List(callerCtx(t), "nada")
	assertFailure(t, err, apperr.NotFound, "buscar coleção: não encontrado")
	if cookies != nil {
		t.Errorf("não encontrada, e devolveu %+v", cookies)
	}
	if want := []string{"GetCollection nada"}; !slices.Equal(repo.calls, want) {
		t.Errorf("o repositório recebeu %q, quer %q", repo.calls, want)
	}
}

func TestClear(t *testing.T) {
	for _, id := range []string{"c1", "nada"} {
		repo := &fakeRepo{}
		if err := NewService(repo).Clear(callerCtx(t), id); err != nil {
			t.Errorf("Clear(%s) = %v", id, err)
		}
		if want := []string{"ClearJarCookies " + id}; !slices.Equal(repo.calls, want) {
			t.Errorf("o repositório recebeu %q, quer %q", repo.calls, want)
		}
	}
}

func TestRemove(t *testing.T) {
	cases := []struct {
		name   string
		id     string
		target execution.JarCookie
		want   string
	}{
		{"o trio", "c1", execution.JarCookie{Domain: "exemplo.test", Path: "/api", Name: "sid"}, `SaveJarCookies c1 gravar=[] apagar=["exemplo.test|/api|sid"]`},
		{"sem caminho", "c1", execution.JarCookie{Domain: "exemplo.test", Name: "sid"}, `SaveJarCookies c1 gravar=[] apagar=["exemplo.test||sid"]`},
		{
			"o resto do cookie não conta", "c1",
			execution.JarCookie{Domain: "exemplo.test", Path: "/", Name: "sid", Value: "abc", Secure: true, HostOnly: true},
			`SaveJarCookies c1 gravar=[] apagar=["exemplo.test|/|sid"]`,
		},
		{"de uma coleção que não existe", "nada", execution.JarCookie{Domain: "exemplo.test", Path: "/", Name: "sid"}, `SaveJarCookies nada gravar=[] apagar=["exemplo.test|/|sid"]`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := &fakeRepo{}
			if err := NewService(repo).Remove(callerCtx(t), c.id, c.target); err != nil {
				t.Fatal(err)
			}
			if want := []string{c.want}; !slices.Equal(repo.calls, want) {
				t.Errorf("o repositório recebeu %q, quer %q", repo.calls, want)
			}
		})
	}

	const missingKey = "informe o domínio e o nome do cookie"
	rejections := map[string]execution.JarCookie{
		"sem nada":             {},
		"sem o nome":           {Domain: "exemplo.test", Path: "/"},
		"sem o domínio":        {Path: "/", Name: "sid"},
		"só o caminho e valor": {Path: "/", Value: "abc"},
	}
	for name, target := range rejections {
		t.Run(name, func(t *testing.T) {
			repo := &fakeRepo{}
			err := NewService(repo).Remove(callerCtx(t), "c1", target)
			assertFailure(t, err, apperr.InvalidInput, missingKey)
			if len(repo.calls) != 0 {
				t.Errorf("recusado, e o repositório foi chamado: %q", repo.calls)
			}
			for locale, want := range map[i18n.Locale]string{i18n.En: "provide the cookie domain and name", i18n.Es: "indica el dominio y el nombre de la cookie"} {
				if got := i18n.Localize(err, locale); got != want {
					t.Errorf("em %s = %q, quer %q", locale, got, want)
				}
			}
		})
	}
}

func TestRepositoryErrors(t *testing.T) {
	disk := errors.New("disco cheio")
	target := execution.JarCookie{Domain: "exemplo.test", Path: "/", Name: "sid"}
	cases := []struct {
		name   string
		method string
		ctxMsg string
		call   func(context.Context, *Service) error
		calls  []string
	}{
		{
			"List, na busca da coleção", "GetCollection", "buscar coleção",
			func(ctx context.Context, s *Service) error { _, err := s.List(ctx, "c1"); return err },
			[]string{"GetCollection c1"},
		},
		{
			"List, na lista", "ListJarCookies", "listar cookies",
			func(ctx context.Context, s *Service) error { _, err := s.List(ctx, "c1"); return err },
			[]string{"GetCollection c1", "ListJarCookies c1"},
		},
		{
			"Clear", "ClearJarCookies", "limpar cookies",
			func(ctx context.Context, s *Service) error { return s.Clear(ctx, "c1") },
			[]string{"ClearJarCookies c1"},
		},
		{
			"Remove", "SaveJarCookies", "remover cookie",
			func(ctx context.Context, s *Service) error { return s.Remove(ctx, "c1", target) },
			[]string{`SaveJarCookies c1 gravar=[] apagar=["exemplo.test|/|sid"]`},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := &fakeRepo{failures: map[string]error{c.method: shared.ErrNotFound}}
			assertFailure(t, c.call(callerCtx(t), NewService(repo)), apperr.NotFound, c.ctxMsg+": não encontrado")
			if !slices.Equal(repo.calls, c.calls) {
				t.Errorf("o repositório recebeu %q, quer %q", repo.calls, c.calls)
			}

			repo = &fakeRepo{failures: map[string]error{c.method: disk}}
			err := c.call(callerCtx(t), NewService(repo))
			assertFailure(t, err, apperr.Internal, c.ctxMsg+": disco cheio")
			if !errors.Is(err, disk) {
				t.Errorf("a causa se perdeu: %v", err)
			}
		})
	}
}
