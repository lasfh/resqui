package cookie

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/execution"
)

// Garante que cada chamada ao banco propague o contexto recebido (já cancelado
// no teste, com a marca usada pelo dublê).
func TestContextPropagation(t *testing.T) {
	cases := []struct {
		name string
		call func(ctx context.Context, s *Service) error
		want []string
	}{
		{
			"listar",
			func(ctx context.Context, s *Service) error { _, err := s.List(ctx, "c1"); return err },
			[]string{"GetCollection: caiu", "ListJarCookies: caiu"},
		},
		{
			"limpar",
			func(ctx context.Context, s *Service) error { return s.Clear(ctx, "c1") },
			[]string{"ClearJarCookies: caiu"},
		},
		{
			"remover",
			func(ctx context.Context, s *Service) error {
				return s.Remove(ctx, "c1", execution.JarCookie{Domain: "exemplo.test", Name: "sid"})
			},
			[]string{"SaveJarCookies: caiu"},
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
