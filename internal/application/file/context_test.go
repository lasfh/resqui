package file

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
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

// Nenhuma chamada ao repositório deve soltar o contexto do pedido.
func TestContextPropagation(t *testing.T) {
	cases := []struct {
		name string
		call func(ctx context.Context, s *Service) error
		want []string
	}{
		{
			name: "enviar",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.Save(ctx, "dados.bin", "application/pdf", strings.NewReader("%PDF"))
				return err
			},
			want: []string{"SaveFile: caiu"},
		},
		{
			name: "buscar",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.Get(ctx, "a1")
				return err
			},
			want: []string{"GetFile: caiu"},
		},
		{
			// Uma leitura por arquivo, todas com o contexto de quem pediu.
			name: "carregar os arquivos de um corpo",
			call: func(ctx context.Context, s *Service) error {
				_, err := s.Resolve(ctx, collection.Body{Mode: collection.BodyMultipart, Fields: []collection.BodyField{
					{Key: "foto", Type: "file", FileID: "a1", Enabled: true},
					{Key: "anexo", Type: "file", FileID: "a2", Enabled: true},
				}})
				return err
			},
			want: []string{"ReadFile: caiu", "ReadFile: caiu"},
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
