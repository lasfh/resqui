package request

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
)

type callerMarker struct{}

// Garante que toda chamada ao repositório propaga o contexto do chamador.
func TestContextPropagation(t *testing.T) {
	col := &collection.Collection{ID: "c1"}
	cases := []struct {
		name string
		call func(ctx context.Context, s *Service) error
		want []string
	}{
		{
			"buscar a coleção",
			func(ctx context.Context, s *Service) error { _, err := s.GetCollection(ctx, "c1"); return err },
			[]string{"GetCollection"},
		},
		{
			"criar",
			func(ctx context.Context, s *Service) error {
				_, _, err := s.Create(ctx, col, collection.Request{Name: "listar"})
				return err
			},
			[]string{"CreateRequest"},
		},
		{
			"buscar",
			func(ctx context.Context, s *Service) error { _, err := s.Get(ctx, "r1"); return err },
			[]string{"GetRequest"},
		},
		{
			"atualizar",
			func(ctx context.Context, s *Service) error {
				_, _, err := s.Update(ctx, savedReq(), collection.Request{}, dto.PresentFields{"examples": true})
				return err
			},
			[]string{"UpdateRequest"},
		},
		{
			"remover",
			func(ctx context.Context, s *Service) error { return s.Delete(ctx, "r1") },
			[]string{"DeleteRequest"},
		},
		{
			"mover",
			func(ctx context.Context, s *Service) error { _, err := s.Move(ctx, "r1", nil, 1); return err },
			[]string{"MoveRequest", "GetRequest"},
		},
		{
			"duplicar",
			func(ctx context.Context, s *Service) error { _, err := s.Duplicate(ctx, "r1"); return err },
			[]string{"GetRequest", "CreateRequest"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := &fakeRepo{}
			ctx, cancel := context.WithCancel(context.WithValue(t.Context(), callerMarker{}, c.name))
			cancel()
			if err := c.call(ctx, NewService(repo)); err != nil {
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
