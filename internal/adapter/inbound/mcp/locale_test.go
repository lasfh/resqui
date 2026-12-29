package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/mock"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

// asMap normaliza um valor JSON qualquer (schema do SDK, mapa montado
// aqui) para comparar pelo conteúdo.
func asMap(t *testing.T, v any) map[string]any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// listTools devolve as tools anunciadas pela sessão, por nome.
func listTools(t *testing.T, sess *mcp.ClientSession) map[string]*mcp.Tool {
	t.Helper()
	res, err := sess.ListTools(t.Context(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("listar tools: %v", err)
	}
	out := map[string]*mcp.Tool{}
	for _, tool := range res.Tools {
		out[tool.Name] = tool
	}
	return out
}

// O schema montado aqui tem de ser o que o SDK derivaria do mesmo tipo: o
// contrato com o agente (nomes, tipos, obrigatórios, objeto fechado) não muda
// por as descrições passarem a sair do catálogo.
func TestSchemaMatchesSDK(t *testing.T) {
	type withMap struct {
		Name      string            `json:"name"`
		Variables map[string]string `json:"variables,omitempty"`
		Remove    []string          `json:"remove,omitempty"`
		Global    bool              `json:"global,omitempty"`
		Port      int               `json:"port,omitempty"`
	}
	cases := []struct {
		name   string
		derive func(*mcp.Server)
		ours   map[string]any
	}{
		{"runArgs", func(s *mcp.Server) {
			mcp.AddTool(s, &mcp.Tool{Name: "runArgs"}, func(context.Context, *mcp.CallToolRequest, runArgs) (*mcp.CallToolResult, any, error) {
				return nil, nil, nil
			})
		}, schemaOf[runArgs](nil)},
		{"withMap", func(s *mcp.Server) {
			mcp.AddTool(s, &mcp.Tool{Name: "withMap"}, func(context.Context, *mcp.CallToolRequest, withMap) (*mcp.CallToolResult, any, error) {
				return nil, nil, nil
			})
		}, schemaOf[withMap](nil)},
		{"noArgs", func(s *mcp.Server) {
			mcp.AddTool(s, &mcp.Tool{Name: "noArgs"}, func(context.Context, *mcp.CallToolRequest, noArgs) (*mcp.CallToolResult, any, error) {
				return nil, nil, nil
			})
		}, schemaOf[noArgs](nil)},
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "referencia", Version: "1"}, nil)
	for _, c := range cases {
		c.derive(s)
	}
	srvTransport, cliTransport := mcp.NewInMemoryTransports()
	go func() { _ = s.Run(t.Context(), srvTransport) }()
	sess, err := mcp.NewClient(&mcp.Implementation{Name: "teste", Version: "1"}, nil).Connect(t.Context(), cliTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	tools := listTools(t, sess)
	for _, c := range cases {
		sdk := asMap(t, tools[c.name].InputSchema)
		if ours := asMap(t, c.ours); !reflect.DeepEqual(sdk, ours) {
			t.Errorf("%s:\n sdk   %v\n ours  %v", c.name, sdk, ours)
		}
	}
}

// Com -lang, as instruções, os títulos, as descrições das tools e as dos
// parâmetros saem no idioma; os nomes (o contrato) não mudam. Todo parâmetro
// tem descrição, em todo idioma.
func TestDescriptionsInLocale(t *testing.T) {
	want := map[i18n.Locale]struct{ instructions, title, param string }{
		i18n.PtBR: {"O Resqui é um cliente de APIs HTTP", "Listar coleções", "id da coleção, como vem de list_collections"},
		i18n.En:   {"Resqui is an HTTP API client", "List collections", "collection id, as returned by list_collections"},
		i18n.Es:   {"Resqui es un cliente de APIs HTTP", "Listar colecciones", "id de la colección, tal como viene de list_collections"},
	}
	var names []string
	for _, l := range i18n.Supported() {
		t.Run(string(l), func(t *testing.T) {
			sess := newSession(t, Options{Locale: l})
			if got := sess.InitializeResult().Instructions; !strings.HasPrefix(got, want[l].instructions) {
				t.Errorf("instruções: %.50q, quer %q", got, want[l].instructions)
			}
			tools := listTools(t, sess)
			if got := tools["list_collections"].Title; got != want[l].title {
				t.Errorf("título = %q, quer %q", got, want[l].title)
			}
			var current []string
			for name, tool := range tools {
				current = append(current, name)
				if tool.Description == "" || tool.Title == "" {
					t.Errorf("%s sem título ou descrição", name)
				}
				props, _ := asMap(t, tool.InputSchema)["properties"].(map[string]any)
				for p, v := range props {
					if d, _ := v.(map[string]any)["description"].(string); d == "" {
						t.Errorf("%s.%s sem descrição", name, p)
					}
				}
			}
			props := asMap(t, tools["collection_tree"].InputSchema)["properties"].(map[string]any)
			if got := props["collection_id"].(map[string]any)["description"]; got != want[l].param {
				t.Errorf("descrição de collection_id = %q, quer %q", got, want[l].param)
			}
			if names == nil {
				names = current
			} else if len(current) != len(names) {
				t.Errorf("as tools mudaram com o idioma: %v e %v", names, current)
			}
		})
	}
}

// O cliente manda o idioma à API em todo pedido, e o que o próprio MCP
// escreve — erro de argumento, a frase de reserva para um erro sem corpo —
// sai no mesmo idioma.
func TestClientSendsLocaleToAPI(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Header.Get("Accept-Language"))
		mu.Unlock()
		switch r.URL.Path {
		case "/api/health":
			_, _ = w.Write([]byte(`{"service":"resqui"}`))
		default:
			// Um erro sem o corpo {"error": ...}: a mensagem é a de reserva.
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	defer api.Close()

	cases := map[i18n.Locale]struct{ argErr, fallback string }{
		i18n.En: {"provide the collection", "the API responded 418 I'm a teapot"},
		i18n.Es: {"indica la colección", "la API respondió 418 I'm a teapot"},
	}
	for l, want := range cases {
		cli := NewClient(strings.TrimPrefix(api.URL, "http://"), "")
		srvTransport, cliTransport := mcp.NewInMemoryTransports()
		go func() { _ = BuildServer(cli, Options{Locale: l}).Run(t.Context(), srvTransport) }()
		sess, err := mcp.NewClient(&mcp.Implementation{Name: "teste", Version: "1"}, nil).Connect(t.Context(), cliTransport, nil)
		if err != nil {
			t.Fatal(err)
		}
		if out, isErr := callToolRaw(t, sess, "collection_tree", map[string]string{"collection_id": ""}); !isErr || out != want.argErr {
			t.Errorf("%s: erro de argumento = %q, quer %q", l, out, want.argErr)
		}
		if out, isErr := callToolRaw(t, sess, "list_collections", nil); !isErr || out != want.fallback {
			t.Errorf("%s: erro da API = %q, quer %q", l, out, want.fallback)
		}
		_ = sess.Close()

		mu.Lock()
		last := seen[len(seen)-1]
		mu.Unlock()
		if last != string(l) {
			t.Errorf("%s: Accept-Language = %q", l, last)
		}
	}
}

// A mensagem de uma captura que falha chega no idioma que o MCP pediu, e a
// ocultação do valor citado vale em qualquer um: a frase sai do catálogo de
// internal/domain/flow, a mesma que a API mandaria.
func TestRedactQuotesInEveryLocale(t *testing.T) {
	seen := strconv.Quote("https://app/retorno?token=" + quotedSecret)
	for _, l := range i18n.Supported() {
		errs := []error{
			i18n.Errorf("captura %q: %s não traz o parâmetro %s", "code", seen, "code"),
			i18n.Errorf("captura %q: %s não é uma URL: %w", "id", seen, i18n.New("parse")),
		}
		for _, err := range errs {
			msg := i18n.Localize(err, l)
			got := redactQuotes(msg)
			if strings.Contains(got, quotedSecret) {
				t.Errorf("%s: a captura citou o valor: %q", l, got)
			}
			if !strings.Contains(got, `"code"`) && !strings.Contains(got, `"id"`) {
				t.Errorf("%s: o nome da captura devia ficar: %q", l, got)
			}
		}
	}
}

// Os testes que sustentam a integração — nenhuma tool entrega um segredo —
// rodam em cada idioma: a tradução muda as frases, e a ocultação não pode
// depender delas.
func TestRedactionDoesNotDependOnLocale(t *testing.T) {
	for _, l := range []i18n.Locale{i18n.En, i18n.Es} {
		t.Run(string(l), func(t *testing.T) {
			assertNoToolLeaksCredential(t, Options{Locale: l})
			attackNoToolLeaksSecret(t, Options{Locale: l})
		})
	}
}

// Os textos que a visão escreve por conta própria saem no idioma; os valores
// de enumeração (passed, request...) são contrato e não mudam.
func TestViewTextsInLocale(t *testing.T) {
	r := &executionResponse{}
	r.BodyBase64, r.Size = true, 12
	for l, want := range map[i18n.Locale]string{
		i18n.PtBR: "(corpo binário, 12 bytes)",
		i18n.En:   "(binary body, 12 bytes)",
		i18n.Es:   "(cuerpo binario, 12 bytes)",
	} {
		if got := toExecutionView(l, r, 100, nil).Body; got != want {
			t.Errorf("%s: %q, quer %q", l, got, want)
		}
	}
	acc := newRunAccumulator(newCollector(varScopes{}, nil))
	acc.locale = i18n.Es
	if got := acc.view(errors.New("conexão caiu")).Error; !strings.HasPrefix(got, "la ejecución de la colección terminó sin el resumen final: ") {
		t.Errorf("rodada sem fim em es: %q", got)
	}
}

// O aviso de corte de um texto longo é lido pelo agente junto da saída, e
// sai no idioma do servidor: no corpo da execução, no corpo do mock, na
// descrição da árvore e no texto resumido por cleanSummary.
func TestTruncationNoticeInLocale(t *testing.T) {
	longText := strings.Repeat("a", 50)
	want := map[i18n.Locale]string{
		i18n.PtBR: "\n… (truncado: 10 de 50 bytes)",
		i18n.En:   "\n… (truncated: 10 of 50 bytes)",
		i18n.Es:   "\n… (truncado: 10 de 50 bytes)",
	}
	for l, notice := range want {
		red := newRedactor()
		red.locale = l
		r := &executionResponse{}
		r.Body = longText
		texts := map[string]string{
			"corpo da execução": toExecutionView(l, r, 10, red).Body,
			"corpo do mock":     toMockView(l, &mock.Mock{Body: longText}, 10).Body,
			"texto resumido":    cleanSummary(longText, red, 10),
		}
		for where, text := range texts {
			if !strings.HasSuffix(text, notice) {
				t.Errorf("%s, %s: %q, quer o fim %q", l, where, text, notice)
			}
		}
		// A descrição da árvore corta no próprio teto: confere só a frase.
		desc := strings.Repeat("d", maxDescription+5)
		tree := toTreeView(l, []*collection.TreeNode{{Name: "n", Description: desc}})
		prefix, _, _ := strings.Cut(notice, ":")
		if len(tree) != 1 || !strings.Contains(tree[0].Description, prefix+":") {
			t.Errorf("%s, descrição da árvore: %+v, quer o aviso %q", l, tree, prefix)
		}
	}
	// O truncate de antes, sem idioma, é o pt-BR.
	if text, _ := truncate(longText, 10); !strings.HasSuffix(text, want[i18n.PtBR]) {
		t.Errorf("truncate: %q", text)
	}
}
