package history

import (
	"context"
	"slices"
	"strings"
	"testing"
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

// Nenhuma operação do histórico deve soltar o contexto do pedido.
func TestContextPropagation(t *testing.T) {
	cases := []struct {
		name string
		call func(ctx context.Context, s *Service) error
		want []string
	}{
		{
			name: "listar",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.List(ctx, 0)
				return err
			},
			want: []string{"ListHistory: caiu"},
		},
		{
			name: "limpar",
			call: func(ctx context.Context, s *Service) error { return s.Clear(ctx) },
			want: []string{"ClearHistory: caiu"},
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
