package collection

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/application/dto"
	domcol "github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Garante que apenas a limpeza de tokens OAuth 2.0 pós-remoção usa
// context.WithoutCancel ("vale"); as demais chamadas propagam o cancelamento ("caiu").
func TestContextPropagation(t *testing.T) {
	marked := func(f *fixture) {
		f.repo.existing = savedCollection()
		f.repo.existing.Origin = domcol.OriginMCP
	}
	cases := []struct {
		name     string
		failures map[string]error
		setup    func(*fixture)
		call     func(ctx context.Context, s *Service) error
		want     []string
	}{
		{
			name: "listar",
			call: func(ctx context.Context, s *Service) error { _, err := s.List(ctx); return err },
			want: []string{"repo.ListCollections: caiu"},
		},
		{
			name: "criar",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.Create(ctx, domcol.Collection{Name: "Loja"}, false)
				return err
			},
			want: []string{"repo.CreateCollection: caiu"},
		},
		{
			name: "buscar",
			call: func(ctx context.Context, s *Service) error { _, err := s.Get(ctx, "c1"); return err },
			want: []string{"repo.GetCollection: caiu"},
		},
		{
			name: "atualizar",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.Update(ctx, savedCollection(), domcol.Collection{Name: "Outra"}, dto.PresentFields{"name": true}, false)
				return err
			},
			want: []string{"repo.UpdateCollection: caiu"},
		},
		{
			name: "remover",
			call: func(ctx context.Context, s *Service) error { return s.Delete(ctx, "c1") },
			want: []string{"repo.DeleteCollection: caiu", "mocks.EncerrarDaColecao: caiu", "repo.DeleteOAuthTokensByPrefix: vale"},
		},
		{
			name:     "remover, com os tokens ficando",
			failures: map[string]error{"repo.DeleteOAuthTokensByPrefix": errors.New("disco cheio")},
			call:     func(ctx context.Context, s *Service) error { return s.Delete(ctx, "c1") },
			want:     []string{"repo.DeleteCollection: caiu", "mocks.EncerrarDaColecao: caiu", "repo.DeleteOAuthTokensByPrefix: vale", "log: vale"},
		},
		{
			name: "árvore",
			call: func(ctx context.Context, s *Service) error { _, err := s.Tree(ctx, "c1"); return err },
			want: []string{"repo.GetCollection: caiu", "repo.ListFolders: caiu", "repo.ListRequests: caiu"},
		},
		{
			name: "definir variáveis",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.PatchVariables(ctx, "c1", []shared.VariablePatch{{Key: "a", Value: "1"}}, false)
				return err
			},
			want: []string{"repo.MesclarVariaveisColecao: caiu"},
		},
		{
			name:  "confiar",
			setup: marked,
			call:  func(ctx context.Context, s *Service) error { _, err := s.Trust(ctx, "c1", false); return err },
			want:  []string{"repo.GetCollection: caiu", "repo.UpdateCollection: caiu"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(tc.failures)
			if tc.setup != nil {
				tc.setup(f)
			}
			ctx, cancel := context.WithCancel(callerCtx(t))
			cancel()
			if err := tc.call(ctx, f.svc); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(f.contexts, tc.want) {
				t.Errorf("os contextos recebidos foram\n  %s\nquer\n  %s", strings.Join(f.contexts, "\n  "), strings.Join(tc.want, "\n  "))
			}
		})
	}
}
