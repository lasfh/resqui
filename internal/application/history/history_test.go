package history

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/execution"
)

type fakeRepo struct {
	failures map[string]error
	calls    []string
	contexts []context.Context
}

func (r *fakeRepo) record(ctx context.Context, format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	r.calls = append(r.calls, call)
	r.contexts = append(r.contexts, ctx)
	method, _, _ := strings.Cut(call, " ")
	return r.failures[method]
}

func storedEntries() []*execution.HistoryEntry {
	return []*execution.HistoryEntry{{ID: "h1", Name: "Listar", Method: "GET", Status: 200}}
}

func (r *fakeRepo) ListHistory(ctx context.Context, limit int) ([]*execution.HistoryEntry, error) {
	if err := r.record(ctx, "ListHistory %d", limit); err != nil {
		return nil, err
	}
	return storedEntries(), nil
}

func (r *fakeRepo) ClearHistory(ctx context.Context) error {
	return r.record(ctx, "ClearHistory")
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

func TestListAndClear(t *testing.T) {
	repo := &fakeRepo{}
	s := NewService(repo)
	for _, limit := range []int{0, 7, -1, 9999} {
		entries, err := s.List(t.Context(), limit)
		if err != nil || !reflect.DeepEqual(entries, storedEntries()) {
			t.Errorf("List(%d) = %+v, %v", limit, entries, err)
		}
	}
	if err := s.Clear(t.Context()); err != nil {
		t.Errorf("Clear = %v", err)
	}
	want := []string{"ListHistory 0", "ListHistory 7", "ListHistory -1", "ListHistory 9999", "ClearHistory"}
	if !slices.Equal(repo.calls, want) {
		t.Errorf("o repositório recebeu %q, quer %q", repo.calls, want)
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
	}{
		{"List", "ListHistory", "listar histórico", func(s *Service) error { _, err := s.List(ctx, 0); return err }},
		{"Clear", "ClearHistory", "limpar histórico", func(s *Service) error { return s.Clear(ctx) }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := &fakeRepo{failures: map[string]error{c.method: disk}}
			err := c.call(NewService(repo))
			assertFailure(t, err, apperr.Internal, c.ctxMsg+": disco cheio")
			if !errors.Is(err, disk) {
				t.Errorf("a causa se perdeu: %v", err)
			}
		})
	}
}
