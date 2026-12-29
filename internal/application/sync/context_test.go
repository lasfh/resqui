package sync

import (
	"context"
	"errors"
	"slices"
	"testing"
)

// O contexto do pedido chega a todas as chamadas do repositório (cancelar
// desfaz a transação da sincronização; nada usa context.WithoutCancel).
func TestRequestCancellationReachesRepository(t *testing.T) {
	cases := []struct {
		name  string // o método do serviço
		call  func(*Service, context.Context) error
		calls []string // o que o repositório recebeu, na ordem
	}{
		{
			"Sync",
			func(s *Service, ctx context.Context) error {
				_, err := s.Sync(ctx, syncRequestOf(docPets), false)
				return err
			},
			[]string{"SyncCollection " + petsKey},
		},
		{
			"Unlink",
			func(s *Service, ctx context.Context) error { _, err := s.Unlink(ctx, "comum"); return err },
			[]string{"UnlinkCollection comum"},
		},
		{
			"CheckCollection",
			func(s *Service, ctx context.Context) error { return s.CheckCollection(ctx, "comum") },
			[]string{"GetCollection comum"},
		},
		{
			"CheckFolder",
			func(s *Service, ctx context.Context) error { return s.CheckFolder(ctx, "p-comum") },
			[]string{"GetFolder p-comum", "GetCollection comum"},
		},
		{
			"CheckRequest",
			func(s *Service, ctx context.Context) error { return s.CheckRequest(ctx, "r-comum") },
			[]string{"GetRequest r-comum", "GetCollection comum"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			repo := withTree()
			if err := c.call(NewService(repo), ctx); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(repo.calls, c.calls) {
				t.Fatalf("o repositório recebeu %q, quer %q", repo.calls, c.calls)
			}
			for i, gotCtx := range repo.contexts {
				if !errors.Is(gotCtx.Err(), context.Canceled) {
					t.Errorf("%s: o contexto chegou sem o cancelamento do pedido", repo.calls[i])
				}
			}
		})
	}
}
