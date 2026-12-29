package codegen

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

type callerMarker struct{}

// Garante que cada chamada propague o contexto recebido (marca, idioma e cancelamento).
func TestContextPropagation(t *testing.T) {
	cases := []struct {
		name string
		call func(ctx context.Context, c *scenario) error
		want []string
	}{
		{
			name: "os alvos não chamam ninguém",
			call: func(ctx context.Context, c *scenario) error {
				_, err := c.svc.Targets(ctx)
				return err
			},
		},
		{
			name: "o código de uma requisição salva",
			call: func(ctx context.Context, c *scenario) error {
				_, err := c.svc.Generate(ctx, dto.CodegenPayload{Target: "curl", RequestID: "r1"})
				return err
			},
			want: []string{"repo.GetRequest", "execucao.Preparar", "arquivos.Resolve", "runner.Resolve"},
		},
		{
			name: "o código de um rascunho",
			call: func(ctx context.Context, c *scenario) error {
				_, err := c.svc.Generate(ctx, dto.CodegenPayload{Target: "curl", Draft: &collection.Request{Name: "r", Method: "GET", URL: "https://x"}})
				return err
			},
			want: []string{"execucao.Preparar", "arquivos.Resolve", "runner.Resolve"},
		},
		{
			name: "a busca de antes do corpo da exportação",
			call: func(ctx context.Context, c *scenario) error {
				_, err := c.svc.GetRequest(ctx, "r1")
				return err
			},
			want: []string{"repo.GetRequest"},
		},
		{
			name: "a exportação para cURL",
			call: func(ctx context.Context, c *scenario) error {
				_, err := c.svc.ExportCurl(ctx, c.repo.saved, dto.RunPayload{})
				return err
			},
			want: []string{"execucao.Preparar", "arquivos.Resolve", "runner.Resolve"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newScenario(nil)
			callerCtx, cancel := context.WithCancel(context.WithValue(i18n.WithLocale(t.Context(), i18n.Es), callerMarker{}, tc.name))
			defer cancel()
			if err := tc.call(callerCtx, c); err != nil {
				t.Fatal(err)
			}

			var calls []string
			for _, call := range c.calls {
				name, _, _ := strings.Cut(call, " ")
				calls = append(calls, name)
			}
			if !slices.Equal(calls, tc.want) {
				t.Fatalf("os dublês foram chamados em %q, quer %q", calls, tc.want)
			}
			for i, ctx := range c.contexts {
				if ctx.Value(callerMarker{}) != tc.name || i18n.FromContext(ctx) != i18n.Es {
					t.Errorf("%s recebeu um contexto que não é o de quem pediu: sem a marca dele, ou com o idioma %s", calls[i], i18n.FromContext(ctx))
				}
				if err := ctx.Err(); err != nil {
					t.Errorf("%s recebeu um contexto que já caiu (%v)", calls[i], err)
				}
			}
			cancel()
			for i, ctx := range c.contexts {
				if ctx.Err() == nil {
					t.Errorf("%s recebeu um contexto que não cai com quem pediu", calls[i])
				}
			}
		})
	}
}
