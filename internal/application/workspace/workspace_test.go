package workspace

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/application/apperr"
	domws "github.com/lasfh/resqui/internal/domain/workspace"
)

type fakeRepo struct {
	failures map[string]error
	calls    []string
	contexts []context.Context
	written  *domws.Workspace
}

func (r *fakeRepo) record(ctx context.Context, format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	r.calls = append(r.calls, call)
	r.contexts = append(r.contexts, ctx)
	method, _, _ := strings.Cut(call, " ")
	return r.failures[method]
}

func loadedWorkspace() domws.Workspace {
	return domws.Workspace{Tabs: []domws.OpenTab{{ID: "draft:1"}}, ActiveTabID: "draft:1"}
}

func (r *fakeRepo) GetWorkspace(ctx context.Context) (domws.Workspace, error) {
	if err := r.record(ctx, "GetWorkspace"); err != nil {
		return domws.Workspace{}, err
	}
	return loadedWorkspace(), nil
}

func (r *fakeRepo) SaveWorkspace(ctx context.Context, w domws.Workspace) error {
	if err := r.record(ctx, "SaveWorkspace"); err != nil {
		return err
	}
	r.written = &w
	return nil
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

func TestGet(t *testing.T) {
	repo := &fakeRepo{}
	ws, err := NewService(repo).Get(t.Context())
	if err != nil || !reflect.DeepEqual(ws, loadedWorkspace()) {
		t.Errorf("Get = %+v, %v", ws, err)
	}
	if want := []string{"GetWorkspace"}; !slices.Equal(repo.calls, want) {
		t.Errorf("o repositório recebeu %q, quer %q", repo.calls, want)
	}
}

func TestSave(t *testing.T) {
	cases := []struct {
		name string
		in   domws.Workspace
		save domws.Workspace
	}{
		{
			"as abas que vieram",
			domws.Workspace{Tabs: []domws.OpenTab{{ID: "draft:7"}}, ActiveTabID: "draft:7"},
			domws.Workspace{Tabs: []domws.OpenTab{{ID: "draft:7"}}, ActiveTabID: "draft:7"},
		},
		{"sem abas no corpo: grava a lista vazia, e não null", domws.Workspace{}, domws.Workspace{Tabs: []domws.OpenTab{}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := &fakeRepo{}
			ws, err := NewService(repo).Save(t.Context(), c.in)
			if err != nil {
				t.Fatal(err)
			}
			if repo.written == nil || !reflect.DeepEqual(*repo.written, c.save) {
				t.Errorf("gravou %+v, quer %+v", repo.written, c.save)
			}
			if !reflect.DeepEqual(ws, loadedWorkspace()) {
				t.Errorf("devolveu %+v, quer a releitura %+v", ws, loadedWorkspace())
			}
			if want := []string{"SaveWorkspace", "GetWorkspace"}; !slices.Equal(repo.calls, want) {
				t.Errorf("o repositório recebeu %q, quer %q", repo.calls, want)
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
			"Get", "GetWorkspace", "buscar bancada",
			func(s *Service) error { _, err := s.Get(ctx); return err },
			[]string{"GetWorkspace"},
		},
		{
			"Save, na gravação", "SaveWorkspace", "salvar bancada",
			func(s *Service) error { _, err := s.Save(ctx, domws.Workspace{}); return err },
			[]string{"SaveWorkspace"},
		},
		{
			"Save, na releitura", "GetWorkspace", "buscar bancada",
			func(s *Service) error { _, err := s.Save(ctx, domws.Workspace{}); return err },
			[]string{"SaveWorkspace", "GetWorkspace"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := &fakeRepo{failures: map[string]error{c.method: disk}}
			err := c.call(NewService(repo))
			assertFailure(t, err, apperr.Internal, c.ctxMsg+": disco cheio")
			if !errors.Is(err, disk) {
				t.Errorf("a causa se perdeu: %v", err)
			}
			if !slices.Equal(repo.calls, c.calls) {
				t.Errorf("o repositório recebeu %q, quer %q", repo.calls, c.calls)
			}
		})
	}
}
