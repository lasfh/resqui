package example

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
)

type callerMarker struct{}

// Garante que nenhuma chamada ao repositório solta o contexto do pedido.
func TestContextPropagation(t *testing.T) {
	ex := collection.Example{Name: "novo", Status: 200}
	cases := []struct {
		name string
		call func(ctx context.Context, s *Service) error
		want []string
	}{
		{
			"buscar a requisição",
			func(ctx context.Context, s *Service) error { _, err := s.GetRequest(ctx, "r1"); return err },
			[]string{"GetRequest"},
		},
		{
			"guardar",
			func(ctx context.Context, s *Service) error { _, _, err := s.Create(ctx, savedReq(1), ex); return err },
			[]string{"UpdateRequest"},
		},
		{
			"conferir o exemplo",
			func(ctx context.Context, s *Service) error { return s.CheckExample(ctx, savedReq(1), "e1") },
			nil,
		},
		{
			"trocar",
			func(ctx context.Context, s *Service) error {
				_, _, err := s.Update(ctx, savedReq(1), "e1", ex)
				return err
			},
			[]string{"UpdateRequest"},
		},
		{
			"apagar",
			func(ctx context.Context, s *Service) error { _, err := s.Delete(ctx, "r1", "e1"); return err },
			[]string{"GetRequest", "UpdateRequest"},
		},
		{
			"criar o mock",
			func(ctx context.Context, s *Service) error { _, err := s.CreateMock(ctx, "r1", "e1"); return err },
			[]string{"GetRequest", "CreateMock"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := &fakeRepo{}
			ctx, cancel := context.WithCancel(context.WithValue(t.Context(), callerMarker{}, c.name))
			cancel()
			if err := c.call(ctx, newService(repo)); err != nil {
				t.Fatal(err)
			}
			methods := make([]string, len(repo.calls))
			for i, call := range repo.calls {
				methods[i], _, _ = strings.Cut(call, " ")
			}
			if !slices.Equal(methods, c.want) {
				t.Fatalf("o repositório foi chamado em %q, quer %q", methods, c.want)
			}
			for i, gotCtx := range repo.contexts {
				if gotCtx.Value(callerMarker{}) != c.name {
					t.Errorf("%s recebeu um contexto que não saiu do de quem pediu", methods[i])
				}
				if gotCtx.Err() == nil {
					t.Errorf("%s recebeu um contexto que não cai com o de quem pediu", methods[i])
				}
			}
		})
	}
}
