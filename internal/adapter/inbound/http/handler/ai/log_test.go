package ai

import (
	"errors"
	"net/http"
	"testing"
)

// Planta uma falha não classificada em cada chamada de serviço de cada rota
// para garantir resposta 500 e exatamente um registro no log.
func TestEveryUntypedServiceErrorIsLogged(t *testing.T) {
	const untyped = "erro que ninguém classificou"
	calls := map[string][]string{
		"ler a configuração":   {"Get fromMCP=false"},
		"mudar a configuração": {"CheckClient fromMCP=false", "Update provider=<absent> model=<absent> effort=<absent> baseURL=<absent> fromMCP=false"},
		"gravar a chave":       {"CheckClient fromMCP=false", `SaveKey provider="" apiKey="k" fromMCP=false`},
		"apagar a chave":       {`DeleteKey "" fromMCP=false`},
		"listar os modelos":    {`ListModels "" live=false fromMCP=false`},
		"testar":               {`Test "" fromMCP=false`},
		"a prévia":             {"CheckClient fromMCP=false", previewCallText},
		"a geração":            {"CheckClient fromMCP=false", genCallText},
		"gerar corpo":          {"CheckClient fromMCP=false", `GenerateBody c1 mediaType="" prompt="" fromMCP=false`},

		"ler a conversa de um serviço":    {"GetServiceChat c1 fromMCP=false"},
		"gravar a conversa de um serviço": {"CheckClient fromMCP=false", `SaveServiceChat c1 ["e1" "e2"] fromMCP=false`},
		"apagar a conversa de um serviço": {"DeleteServiceChat c1 fromMCP=false"},
		"ler a conversa de um mock":       {"GetMockChat c1 fromMCP=false"},
		"gravar a conversa de um mock":    {"CheckClient fromMCP=false", `SaveMockChat c1 ["e1" "e2"] fromMCP=false`},
		"apagar a conversa de um mock":    {"DeleteMockChat c1 fromMCP=false"},
	}

	var cases []testCase
	for _, r := range aiRoutes() {
		made, ok := calls[r.name]
		if !ok || len(made) != len(r.want) {
			t.Fatalf("a rota %q faz %d chamada(s), e a tabela daqui tem %d", r.name, len(r.want), len(made))
		}
		for i, method := range r.want {
			cases = append(cases, testCase{
				name: r.name + ": " + method + " falha", handle: r.handle, method: r.method, id: "c1", body: r.body,
				errs:   map[string]error{method: errors.New(untyped)},
				status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`,
				wantCalls: made[:i+1],
			})
		}
	}
	if len(cases) != 22 {
		t.Fatalf("%d casos montados, quer 22: uma rota ou uma chamada ficou de fora", len(cases))
	}
	runCases(t, cases)
}
