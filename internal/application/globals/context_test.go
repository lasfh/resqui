package globals

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Garante que nenhuma chamada ao repositório solta o contexto do pedido.
func TestContextPropagation(t *testing.T) {
	cases := []struct {
		name string
		call func(ctx context.Context, s *Service) error
		want []string
	}{
		{
			"buscar",
			func(ctx context.Context, s *Service) error { _, err := s.Get(ctx); return err },
			[]string{"GetGlobals: caiu"},
		},
		{
			"substituir",
			func(ctx context.Context, s *Service) error {
				_, err := s.Update(ctx, dto.GlobalsPayload{}, dto.PresentFields{"variables": true})
				return err
			},
			[]string{"SaveGlobals: caiu"},
		},
		{
			"substituir sem variables no corpo",
			func(ctx context.Context, s *Service) error {
				_, err := s.Update(ctx, dto.GlobalsPayload{}, dto.PresentFields{})
				return err
			},
			[]string{"GetGlobals: caiu"},
		},
		{
			"definir variáveis",
			func(ctx context.Context, s *Service) error {
				_, err := s.PatchVariables(ctx, []shared.VariablePatch{{Key: "a", Value: "1"}}, false)
				return err
			},
			[]string{"MesclarVariaveisGlobais: caiu"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := &fakeRepo{}
			ctx, cancel := context.WithCancel(callerCtx(t))
			cancel()
			if err := c.call(ctx, NewService(repo)); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(repo.contexts, c.want) {
				t.Errorf("os contextos recebidos foram\n  %s\nquer\n  %s", strings.Join(repo.contexts, "\n  "), strings.Join(c.want, "\n  "))
			}
		})
	}
}
