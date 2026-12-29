package workspace

import (
	"context"
	"slices"
	"strings"
	"testing"

	domws "github.com/lasfh/resqui/internal/domain/workspace"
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

// Garante que leitura, gravação e releitura propagam o contexto do chamador.
func TestContextPropagation(t *testing.T) {
	cases := []struct {
		name string
		call func(ctx context.Context, s *Service) error
		want []string
	}{
		{
			name: "buscar",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.Get(ctx)
				return err
			},
			want: []string{"GetWorkspace: caiu"},
		},
		{
			name: "gravar",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.Save(ctx, domws.Workspace{})
				return err
			},
			want: []string{"SaveWorkspace: caiu", "GetWorkspace: caiu"},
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
