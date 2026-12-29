package environment

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/application/dto"
	domenv "github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/shared"
)

type callerMarker struct{}

func (r *fakeRepo) seen() []string {
	out := make([]string, len(r.calls))
	for i, call := range r.calls {
		method, _, _ := strings.Cut(call, " ")
		state := "vale"
		if r.contexts[i].Err() != nil {
			state = "caiu"
		}
		if r.contexts[i].Value(callerMarker{}) == nil {
			state += ", e não saiu do contexto de quem pediu"
		}
		out[i] = method + ": " + state
	}
	return out
}

// Nenhuma operação dos ambientes deve soltar o contexto (context.WithoutCancel).
// O contexto chega já cancelado: "caiu" confirma que ele foi repassado.
func TestContextPropagation(t *testing.T) {
	cases := []struct {
		name string
		call func(ctx context.Context, s *Service) error
		want []string
	}{
		{
			name: "listar",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.List(ctx, "c1")
				return err
			},
			want: []string{"ListEnvironments: caiu"},
		},
		{
			name: "criar",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.Create(ctx, "c1", domenv.Environment{Name: "dev"})
				return err
			},
			want: []string{"CreateEnvironment: caiu"},
		},
		{
			name: "buscar",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.Get(ctx, "e1")
				return err
			},
			want: []string{"GetEnvironment: caiu"},
		},
		{
			name: "atualizar",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.Update(ctx, savedEnv(), domenv.Environment{Name: "prod"}, dto.PresentFields{"name": true})
				return err
			},
			want: []string{"UpdateEnvironment: caiu"},
		},
		{
			name: "remover",
			call: func(ctx context.Context, s *Service) error { return s.Delete(ctx, "e1") },
			want: []string{"DeleteEnvironment: caiu"},
		},
		{
			name: "definir variáveis",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.PatchVariables(ctx, "e1", []shared.VariablePatch{{Key: "a", Value: "1"}}, false)
				return err
			},
			want: []string{"MesclarVariaveisAmbiente: caiu"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepo{}
			ctx, cancel := context.WithCancel(context.WithValue(t.Context(), callerMarker{}, tc.name))
			cancel()
			if err := tc.call(ctx, NewService(repo)); err != nil {
				t.Fatal(err)
			}
			if got := repo.seen(); !slices.Equal(got, tc.want) {
				t.Errorf("os contextos recebidos foram\n  %s\nquer\n  %s", strings.Join(got, "\n  "), strings.Join(tc.want, "\n  "))
			}
		})
	}
}
