package transfer

import (
	"context"
	"slices"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
)

// callerMarkKey é a chave de um valor que só o contexto entregue à
// operação leva (o idioma do pedido viaja assim).
type callerMarkKey struct{}

// Garante que todas as chamadas ao repositório propagam o contexto do chamador
// (inclusive a leitura de nomes de arquivo feita dentro do exportador Postman).
func TestContextPropagationPerCall(t *testing.T) {
	col := &collection.Collection{ID: "c1"}
	reads := []string{"GetCollection", "ListFolders", "ListRequests", "ListEnvironments", "ListMocks", "ListFlows", "GetMockConfig", "ListServices"}
	cases := []struct {
		name string
		call func(ctx context.Context, s *Service) error
		want []string // os métodos do repositório que a operação chama, na ordem
	}{
		{
			"detectar",
			func(ctx context.Context, s *Service) error {
				_, err := s.DetectImport(ctx, []byte(`{"foo":"bar"}`))
				return err
			},
			nil,
		},
		{
			"ler o comando cURL",
			func(ctx context.Context, s *Service) error {
				_, err := s.ImportCurl(ctx, "curl https://api.exemplo.com")
				return err
			},
			nil,
		},
		{
			"buscar a coleção do ambiente",
			func(ctx context.Context, s *Service) error { _, err := s.GetCollection(ctx, "c1"); return err },
			[]string{"GetCollection"},
		},
		{
			"importar o ambiente",
			func(ctx context.Context, s *Service) error {
				_, err := s.ImportEnvironment(ctx, col, []byte(postmanEnvironmentJSON))
				return err
			},
			[]string{"CreateEnvironment"},
		},
		{
			"exportar o ambiente",
			func(ctx context.Context, s *Service) error { _, err := s.ExportEnvironment(ctx, "e1"); return err },
			[]string{"GetEnvironment"},
		},
		{
			"importar as globais",
			func(ctx context.Context, s *Service) error {
				_, err := s.ImportGlobals(ctx, []byte(postmanGlobalsJSON))
				return err
			},
			[]string{"MergeGlobalVariables", "GetGlobals"},
		},
		{
			"exportar as globais",
			func(ctx context.Context, s *Service) error { _, err := s.ExportGlobals(ctx); return err },
			[]string{"GetGlobals"},
		},
		{
			"exportar a coleção no formato do Resqui",
			func(ctx context.Context, s *Service) error {
				_, err := s.ExportCollection(ctx, "c1", "", false)
				return err
			},
			reads,
		},
		{
			"exportar a coleção para o Postman",
			func(ctx context.Context, s *Service) error {
				_, err := s.ExportCollection(ctx, "c1", "postman", false)
				return err
			},
			append(slices.Clone(reads), "GetFile", "GetFile"),
		},
		{
			"importar a coleção",
			func(ctx context.Context, s *Service) error {
				_, err := s.ImportCollection(ctx, []byte(resquiFileJSON), "", "", false)
				return err
			},
			[]string{"ImportCollection"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := storeFixture()
			ctx, cancel := context.WithCancel(context.WithValue(t.Context(), callerMarkKey{}, tc.name))
			cancel()
			if err := tc.call(ctx, NewService(repo)); err != nil {
				t.Fatal(err)
			}
			if methods := repo.methods(); !slices.Equal(methods, tc.want) {
				t.Fatalf("o repositório foi chamado em %q, quer %q", methods, tc.want)
			}
			for i, got := range repo.contexts {
				if got.Value(callerMarkKey{}) != tc.name {
					t.Errorf("%s recebeu um contexto que não saiu do de quem pediu", repo.methods()[i])
				}
				if got.Err() == nil {
					t.Errorf("%s recebeu um contexto que não cai com o de quem pediu", repo.methods()[i])
				}
			}
		})
	}
}
