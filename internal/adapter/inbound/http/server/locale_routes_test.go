package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/adapter/outbound/script"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// portugueseWords são palavras que só o português usa entre as três
// línguas: achar uma delas numa resposta em inglês ou espanhol é texto que
// escapou da tradução. Palavras que o espanhol também tem (paso, encontrado,
// está, buscar, ambiente) ficam de fora, para não acusar uma tradução certa.
var portugueseWords = map[string]bool{
	"não": true, "um": true, "uma": true, "em": true, "ou": true, "do": true, "dos": true,
	"das": true, "ao": true, "pelo": true, "pela": true, "já": true, "nenhum": true,
	"nenhuma": true, "informe": true, "requisição": true, "requisições": true, "coleção": true,
	"coleções": true, "obrigatório": true, "passo": true, "arquivo": true, "pasta": true,
	"fluxo": true, "corpo": true, "aviso": true, "avisos": true, "autorização": true,
	"você": true, "seu": true, "sua": true, "rodada": true, "rodadas": true,
}

// portugueseLetters não existem no espanhol nem no inglês.
const portugueseLetters = "ãõçêôâà"

// looksLikePortuguese procura, palavra por palavra, sinais do português.
func looksLikePortuguese(text string) (string, bool) {
	if i := strings.IndexAny(strings.ToLower(text), portugueseLetters); i >= 0 {
		return text[i:min(len(text), i+12)], true
	}
	for w := range strings.FieldsFuncSeq(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if portugueseWords[w] {
			return w, true
		}
	}
	return "", false
}

// looksLikePortuguese acusa as frases em português e deixa passar as em
// inglês e em espanhol: é o detector que os testes de idioma usam.
func TestLooksLikePortuguese(t *testing.T) {
	for text, want := range map[string]bool{
		"buscar coleção: não encontrado":                true,
		"o nome da pasta é obrigatório":                 true,
		"get collection: not found":                     false,
		"obtener la colección: no encontrado":           false,
		"el paso 1 usa una solicitud de otra colección": false,
		`invalid body: json: unknown field "outro"`:     false,
		"escolha a requisição do passo 1":               true,
	} {
		if _, got := looksLikePortuguese(text); got != want {
			t.Errorf("looksLikePortuguese(%q) = %v, quer %v", text, got, want)
		}
	}
}

// routeCase é uma chamada que a API recusa.
type routeCase struct {
	name   string
	method string
	path   string
	// body vai como está; vazio manda o pedido sem corpo.
	body    string
	headers map[string]string
	status  int
	// want, quando preenchido, é a mensagem exata em cada idioma.
	want map[i18n.Locale]string
	// cause nomeia o pacote de onde vem a causa da mensagem, quando não é a
	// API: a resposta só sai inteira no idioma se ele também traduzir, e o
	// nome está aqui para quem ler uma falha saber onde procurar.
	cause string
}

// requestWithLocale faz a chamada com o Accept-Language dado (vazio: sem header).
func (h *harness) requestWithLocale(t *testing.T, c routeCase, locale string) *http.Response {
	t.Helper()
	var body io.Reader
	if c.body != "" {
		body = strings.NewReader(c.body)
	}
	req, err := http.NewRequest(c.method, h.srv.URL+c.path, body)
	if err != nil {
		t.Fatal(err)
	}
	if c.body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if locale != "" {
		req.Header.Set("Accept-Language", locale)
	}
	for k, v := range c.headers {
		req.Header.Set(k, v)
	}
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", c.method, c.path, err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

// localeScenario é o banco mínimo para cada rota ter o que recusar: duas
// coleções com pasta, requisição e ambiente, uma coleção vazia e dois fluxos.
type localeScenario struct {
	collection, folder, request, env        string
	otherFolder, otherRequest, otherEnv     string
	emptyCollection, flow, flowWithoutSteps string
}

// buildLocaleScenario cria, pela API, o banco mínimo do localeScenario.
func buildLocaleScenario(h *harness) localeScenario {
	var c localeScenario
	c.collection = h.mustCreate("/api/collections", map[string]any{"name": "C"})
	c.folder = h.mustCreate("/api/collections/"+c.collection+"/folders", map[string]any{"name": "F"})
	c.request = h.mustCreate("/api/collections/"+c.collection+"/requests",
		map[string]any{"name": "R", "method": "GET", "url": "http://127.0.0.1:1/"})
	c.env = h.mustCreate("/api/collections/"+c.collection+"/environments", map[string]any{"name": "E"})

	other := h.mustCreate("/api/collections", map[string]any{"name": "C2"})
	c.otherFolder = h.mustCreate("/api/collections/"+other+"/folders", map[string]any{"name": "F2"})
	c.otherRequest = h.mustCreate("/api/collections/"+other+"/requests",
		map[string]any{"name": "R2", "method": "GET", "url": "http://127.0.0.1:1/"})
	c.otherEnv = h.mustCreate("/api/collections/"+other+"/environments", map[string]any{"name": "E2"})

	c.emptyCollection = h.mustCreate("/api/collections", map[string]any{"name": "vazia"})
	c.flow = h.mustCreate("/api/collections/"+c.collection+"/flows",
		map[string]any{"name": "FL", "steps": []map[string]any{{"requestId": c.request}}})
	c.flowWithoutSteps = h.mustCreate("/api/collections/"+c.collection+"/flows",
		map[string]any{"name": "vazio", "steps": []map[string]any{}})
	return c
}

// routeCases percorre as rotas com entradas inválidas: corpo malformado, o
// que não existe, o que é de outra coleção e cada validação própria da API.
func routeCases(c localeScenario) []routeCase {
	col, req := "/api/collections/"+c.collection, "/api/requests/"+c.request
	missing := "nao-existe"
	largeScript := `{"code":"` + strings.Repeat("a", script.MaxCodeSize+1) + `"}`
	return []routeCase{
		// Coleções
		{name: "criar coleção sem nome", method: "POST", path: "/api/collections", body: `{}`, status: 400,
			want: map[i18n.Locale]string{
				i18n.PtBR: "o nome da coleção é obrigatório",
				i18n.En:   "the collection name is required",
				i18n.Es:   "el nombre de la colección es obligatorio",
			}},
		{name: "criar coleção com origin inválida", method: "POST", path: "/api/collections", body: `{"name":"x","origin":"zzz"}`, status: 400},
		{name: "criar coleção com corpo malformado", method: "POST", path: "/api/collections", body: `{`, status: 400,
			want: map[i18n.Locale]string{
				i18n.PtBR: "corpo inválido: unexpected EOF",
				i18n.En:   "invalid body: unexpected EOF",
				i18n.Es:   "cuerpo no válido: unexpected EOF",
			}},
		{name: "buscar coleção que não existe", method: "GET", path: "/api/collections/" + missing, status: 404,
			want: map[i18n.Locale]string{
				i18n.PtBR: "buscar coleção: não encontrado",
				i18n.En:   "get collection: not found",
				i18n.Es:   "obtener la colección: no encontrado",
			}},
		{name: "atualizar coleção que não existe", method: "PUT", path: "/api/collections/" + missing, body: `{"name":"x"}`, status: 404},
		{name: "atualizar coleção com origin inválida", method: "PUT", path: col, body: `{"name":"x","origin":"zzz"}`, status: 400},
		{name: "remover coleção que não existe", method: "DELETE", path: "/api/collections/" + missing, status: 404},
		{name: "árvore de coleção que não existe", method: "GET", path: "/api/collections/" + missing + "/tree", status: 404},
		{name: "exportar coleção que não existe", method: "GET", path: "/api/collections/" + missing + "/export", status: 404},
		{name: "exportar em formato desconhecido", method: "GET", path: col + "/export?format=xml", status: 400,
			want: map[i18n.Locale]string{
				i18n.PtBR: `formato de exportação desconhecido: use "resqui" ou "postman"`,
				i18n.En:   `unknown export format: use "resqui" or "postman"`,
				i18n.Es:   `formato de exportación desconocido: usa "resqui" o "postman"`,
			}},
		{name: "importar arquivo vazio", method: "POST", path: "/api/collections/import", body: " ", status: 400},
		{name: "importar arquivo que não é coleção", method: "POST", path: "/api/collections/import", body: "lixo", status: 400, cause: "importer"},
		{name: "variáveis da coleção sem nenhuma", method: "PATCH", path: col + "/variables", body: `{"variables":[]}`, status: 400},
		{name: "variável da coleção sem nome", method: "PATCH", path: col + "/variables", body: `{"variables":[{"key":""}]}`, status: 400},
		{name: "MCP tirando a marca de segredo", method: "PATCH", path: col + "/variables",
			body: `{"variables":[{"key":"a","secret":false}]}`, headers: map[string]string{handler.ClientHeader: handler.ClientMCP}, status: 403},
		{name: "variáveis de coleção que não existe", method: "PATCH", path: "/api/collections/" + missing + "/variables", body: `{"variables":[{"key":"a"}]}`, status: 404},
		{name: "confiar em coleção que não existe", method: "POST", path: "/api/collections/" + missing + "/trust", status: 404},
		{name: "MCP confiando na coleção", method: "POST", path: col + "/trust", headers: map[string]string{handler.ClientHeader: handler.ClientMCP}, status: 403},

		// Rodada de coleção
		{name: "rodar coleção que não existe", method: "POST", path: "/api/collections/" + missing + "/run", status: 404},
		{name: "rodada com iterations fora da faixa", method: "POST", path: col + "/run", body: `{"iterations":0}`, status: 400},
		{name: "rodada com delayMs negativo", method: "POST", path: col + "/run", body: `{"delayMs":-1}`, status: 400},
		{name: "rodada com formato de dados desconhecido", method: "POST", path: col + "/run", body: `{"data":{"format":"xml","content":"a"}}`, status: 400},
		{name: "rodada com pasta de outra coleção", method: "POST", path: col + "/run", body: `{"folderId":"` + c.otherFolder + `"}`, status: 400},
		{name: "rodada com pasta que não existe", method: "POST", path: col + "/run", body: `{"folderId":"` + missing + `"}`, status: 404},
		{name: "rodada com ambiente que não existe", method: "POST", path: col + "/run", body: `{"environmentId":"` + missing + `"}`, status: 404},
		{name: "rodada com ambiente de outra coleção", method: "POST", path: col + "/run", body: `{"environmentId":"` + c.otherEnv + `"}`, status: 400, cause: "engine"},
		{name: "rodada com arquivo de dados ilegível", method: "POST", path: col + "/run", body: `{"data":{"format":"json","content":"{"}}`, status: 400, cause: "suite"},
		{name: "rodada com requisição que não existe", method: "POST", path: col + "/run", body: `{"requestIds":["` + missing + `"]}`, status: 400, cause: "suite"},
		{name: "rodada sem requisições", method: "POST", path: "/api/collections/" + c.emptyCollection + "/run", body: `{}`, status: 400},

		// Pastas
		{name: "criar pasta sem nome", method: "POST", path: col + "/folders", body: `{}`, status: 400},
		{name: "criar pasta em coleção que não existe", method: "POST", path: "/api/collections/" + missing + "/folders", body: `{"name":"x"}`, status: 404},
		{name: "buscar pasta que não existe", method: "GET", path: "/api/folders/" + missing, status: 404},
		{name: "atualizar pasta que não existe", method: "PUT", path: "/api/folders/" + missing, body: `{"name":"x"}`, status: 404},
		{name: "remover pasta que não existe", method: "DELETE", path: "/api/folders/" + missing, status: 404},
		{name: "mover pasta com corpo malformado", method: "POST", path: "/api/folders/" + c.folder + "/move", body: `[`, status: 400},

		// Requisições
		{name: "criar requisição sem nome", method: "POST", path: col + "/requests", body: `{}`, status: 400},
		{name: "criar requisição em coleção que não existe", method: "POST", path: "/api/collections/" + missing + "/requests", body: `{"name":"x"}`, status: 404},
		{name: "buscar requisição que não existe", method: "GET", path: "/api/requests/" + missing, status: 404},
		{name: "atualizar requisição que não existe", method: "PUT", path: "/api/requests/" + missing, body: `{"name":"x"}`, status: 404},
		{name: "remover requisição que não existe", method: "DELETE", path: "/api/requests/" + missing, status: 404},
		{name: "duplicar requisição que não existe", method: "POST", path: "/api/requests/" + missing + "/duplicate", status: 404},
		{name: "executar requisição que não existe", method: "POST", path: "/api/requests/" + missing + "/run", status: 404},
		{name: "cURL de requisição que não existe", method: "POST", path: "/api/requests/" + missing + "/curl", status: 404},
		{name: "executar sem requisição", method: "POST", path: "/api/run", body: `{}`, status: 400,
			want: map[i18n.Locale]string{
				i18n.PtBR: "informe a requisição a executar",
				i18n.En:   "provide the request to run",
				i18n.Es:   "indica la solicitud que se va a ejecutar",
			}},
		{name: "executar em coleção que não existe", method: "POST", path: "/api/run",
			body: `{"request":{"method":"GET","url":"http://127.0.0.1:1/"},"collectionId":"` + missing + `"}`, status: 404},
		{name: "executar com ambiente que não existe", method: "POST", path: "/api/run",
			body: `{"request":{"method":"GET","url":"http://127.0.0.1:1/"},"environmentId":"` + missing + `"}`, status: 404},
		{name: "executar com opção desconhecida", method: "POST", path: req + "/run", body: `{"options":{"bogus":1}}`, status: 400, cause: "engine"},

		// Fluxos
		{name: "fluxo com passo sem requisição", method: "POST", path: col + "/flows", body: `{"name":"f","steps":[{}]}`, status: 400,
			want: map[i18n.Locale]string{
				i18n.PtBR: "escolha a requisição do passo 1",
				i18n.En:   "choose the request for step 1",
				i18n.Es:   "elige la solicitud del paso 1",
			}},
		{name: "fluxo com requisição que não existe", method: "POST", path: col + "/flows", body: `{"name":"f","steps":[{"requestId":"` + missing + `"}]}`, status: 400},
		{name: "fluxo com requisição de outra coleção", method: "POST", path: col + "/flows", body: `{"name":"f","steps":[{"requestId":"` + c.otherRequest + `"}]}`, status: 400},
		{name: "buscar fluxo que não existe", method: "GET", path: "/api/flows/" + missing, status: 404},
		{name: "atualizar fluxo que não existe", method: "PUT", path: "/api/flows/" + missing, body: `{"name":"x"}`, status: 404},
		{name: "rodar fluxo sem passo", method: "POST", path: "/api/flows/" + c.flowWithoutSteps + "/run", status: 400},
		{name: "rodar fluxo até passo alheio", method: "POST", path: "/api/flows/" + c.flow + "/run", body: `{"untilStepId":"x"}`, status: 400},

		// Mocks e cookies
		{name: "mock de coleção que não existe", method: "GET", path: "/api/collections/" + missing + "/mock", status: 404},
		{name: "buscar mock que não existe", method: "GET", path: "/api/mocks/" + missing, status: 404},
		{name: "atualizar mock que não existe", method: "PUT", path: "/api/mocks/" + missing, body: `{}`, status: 404},
		{name: "criar mock com corpo malformado", method: "POST", path: col + "/mocks", body: `{`, status: 400},
		{name: "cookies de coleção que não existe", method: "GET", path: "/api/collections/" + missing + "/cookies", status: 404},
		{name: "remover cookie sem domínio", method: "POST", path: col + "/cookies/remove", body: `{}`, status: 400},

		// Bancada, arquivos, ambientes, globais e scripts
		{name: "bancada com corpo malformado", method: "PUT", path: "/api/workspace", body: `{`, status: 400},
		{name: "envio sem multipart", method: "POST", path: "/api/files", body: `{}`, status: 400},
		{name: "buscar arquivo que não existe", method: "GET", path: "/api/files/" + missing, status: 404},
		{name: "criar ambiente sem nome", method: "POST", path: col + "/environments", body: `{}`, status: 400},
		{name: "buscar ambiente que não existe", method: "GET", path: "/api/environments/" + missing, status: 404},
		{name: "variáveis de ambiente que não existe", method: "PATCH", path: "/api/environments/" + missing + "/variables", body: `{"variables":[{"key":"a"}]}`, status: 404},
		{name: "exportar ambiente que não existe", method: "GET", path: "/api/environments/" + missing + "/export", status: 404},
		{name: "importar ambiente vazio", method: "POST", path: col + "/environments/import", body: " ", status: 400},
		{name: "importar ambiente em coleção que não existe", method: "POST", path: "/api/collections/" + missing + "/environments/import", body: "{}", status: 404},
		{name: "importar ambiente que não é do Postman", method: "POST", path: col + "/environments/import", body: `{}`, status: 400, cause: "postman"},
		{name: "globais com corpo malformado", method: "PUT", path: "/api/globals", body: `{`, status: 400},
		{name: "variáveis globais sem nenhuma", method: "PATCH", path: "/api/globals/variables", body: `{"variables":[]}`, status: 400},
		{name: "importar globais que não são do Postman", method: "POST", path: "/api/globals/import", body: `{}`, status: 400, cause: "postman"},
		{name: "script grande demais", method: "POST", path: "/api/scripts/check", body: largeScript, status: 413},

		// OAuth 2.0
		{name: "token de auth que não é OAuth 2.0", method: "POST", path: "/api/oauth2/token/status", body: `{"auth":{"type":"bearer"}}`, status: 400},
		{name: "token em coleção que não existe", method: "POST", path: "/api/oauth2/token", body: `{"auth":{"type":"oauth2"},"collectionId":"` + missing + `"}`, status: 404},
		{name: "token com ambiente de outra coleção", method: "POST", path: "/api/oauth2/token",
			body: `{"auth":{"type":"oauth2"},"collectionId":"` + c.collection + `","environmentId":"` + c.otherEnv + `"}`, status: 400},
		{name: "token com configuração incompleta", method: "POST", path: "/api/oauth2/token", body: `{"auth":{"type":"oauth2"}}`, status: 400, cause: "auth"},
		{name: "esquecer token com corpo malformado", method: "DELETE", path: "/api/oauth2/token", body: `{`, status: 400},
		{name: "pendência que não existe", method: "GET", path: "/api/oauth2/pending/" + missing, status: 404},
		{name: "colar em pendência que não existe", method: "POST", path: "/api/oauth2/pending/" + missing + "/paste", body: `{"url":"x"}`, status: 404},

		// Transferência e código
		{name: "detectar arquivo vazio", method: "POST", path: "/api/import/detect", body: " ", status: 400},
		{name: "cURL vazio", method: "POST", path: "/api/import/curl", body: `{"command":" "}`, status: 400},
		{name: "cURL que não é comando", method: "POST", path: "/api/import/curl", body: `{"command":"wget x"}`, status: 400, cause: "curl"},
		{name: "alvo de código desconhecido", method: "POST", path: "/api/codegen", body: `{"target":"zzz"}`, status: 400},
		{name: "código sem requisição", method: "POST", path: "/api/codegen", body: `{"target":"curl"}`, status: 400},
		{name: "código de requisição que não existe", method: "POST", path: "/api/codegen", body: `{"target":"curl","requestId":"` + missing + `"}`, status: 404},
		{name: "exemplo com status inválido", method: "POST", path: req + "/examples", body: `{"status":1}`, status: 400},
		{name: "exemplo de requisição que não existe", method: "POST", path: "/api/requests/" + missing + "/examples", body: `{"status":200}`, status: 404},
		{name: "exemplo que não existe", method: "PUT", path: req + "/examples/" + missing, body: `{"status":200}`, status: 404},
		{name: "mock de exemplo que não existe", method: "POST", path: req + "/examples/" + missing + "/mock", status: 404},
	}
}

// Toda rota responde a erro no idioma do pedido: sem header, o texto de
// sempre em português (o mesmo com pt-BR declarado); em inglês e espanhol,
// nenhuma palavra nem letra que só o português tem.
func TestRoutesRespondInRequestLocale(t *testing.T) {
	h := newHarness(t)
	scenario := buildLocaleScenario(h)
	for _, c := range routeCases(scenario) {
		t.Run(c.name, func(t *testing.T) {
			pt := h.requestWithLocale(t, c, "")
			if pt.StatusCode != c.status {
				t.Fatalf("%s %s = %d, quer %d", c.method, c.path, pt.StatusCode, c.status)
			}
			inPortuguese := responseError(t, pt, i18n.PtBR)
			if got := responseError(t, h.requestWithLocale(t, c, "pt-BR,pt;q=0.9"), i18n.PtBR); got != inPortuguese {
				t.Errorf("com pt-BR declarado = %q, sem header = %q", got, inPortuguese)
			}
			if want := c.want[i18n.PtBR]; want != "" && inPortuguese != want {
				t.Errorf("pt-BR = %q, quer %q", inPortuguese, want)
			}

			for _, l := range []i18n.Locale{i18n.En, i18n.Es} {
				resp := h.requestWithLocale(t, c, string(l))
				if resp.StatusCode != c.status {
					t.Errorf("%s: status = %d, quer %d", l, resp.StatusCode, c.status)
					continue
				}
				got := responseError(t, resp, l)
				if want := c.want[l]; want != "" && got != want {
					t.Errorf("%s = %q, quer %q", l, got, want)
				}
				word, leaked := looksLikePortuguese(got)
				switch {
				case leaked && c.cause != "":
					t.Errorf("%s tem português (%q), vindo de internal/%s: %q", l, word, c.cause, got)
				case leaked:
					t.Errorf("%s tem português (%q): %q", l, word, got)
				case got == inPortuguese:
					t.Errorf("%s saiu igual ao português: %q", l, got)
				}
			}
		})
	}
}

// Os avisos do header X-Resqui-Warnings saem no idioma do pedido; o código e
// o caminho, que são para máquina, não mudam.
func TestHeaderWarningsUseRequestLocale(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "C"})
	examples := make([]map[string]any, collection.MaxExamples+1)
	for i := range examples {
		examples[i] = map[string]any{"name": "e", "status": 200}
	}
	body, err := json.Marshal(map[string]any{"name": "R", "method": "GET", "url": "http://x", "examples": examples})
	if err != nil {
		t.Fatal(err)
	}
	want := map[i18n.Locale]string{
		i18n.PtBR: "só os primeiros 50 exemplos foram guardados; vieram 51",
		i18n.En:   "only the first 50 examples were saved; 51 were sent",
		i18n.Es:   "solo se guardaron los primeros 50 ejemplos; llegaron 51",
	}
	for l, text := range want {
		t.Run(string(l), func(t *testing.T) {
			resp := h.requestWithLocale(t, routeCase{method: "POST", path: "/api/collections/" + col + "/requests", body: string(body)}, string(l))
			if resp.StatusCode != http.StatusCreated {
				t.Fatalf("status = %d, quer 201", resp.StatusCode)
			}
			var warnings []portable.Warning
			if err := json.Unmarshal([]byte(resp.Header.Get(handler.WarningsHeader)), &warnings); err != nil {
				t.Fatalf("header de avisos ilegível: %v", err)
			}
			if len(warnings) != 1 || warnings[0].Message != text || warnings[0].Code != portable.CodeExamplesTruncated || warnings[0].Path != "R" {
				t.Errorf("avisos = %+v, quer a mensagem %q com o código %q", warnings, text, portable.CodeExamplesTruncated)
			}
		})
	}
}

// A página de retorno do OAuth 2.0 sai no idioma do navegador que a abriu,
// com o <html lang> certo e a mesma CSP de antes.
func TestOAuthCallbackPageUsesBrowserLocale(t *testing.T) {
	h := newHarness(t)
	cases := []struct {
		header string
		lang   string
		title  string
	}{
		{"", "pt-BR", "Autorização não reconhecida"},
		{"pt-BR,pt;q=0.9", "pt-BR", "Autorização não reconhecida"},
		{"en-US,en;q=0.9", "en", "Authorization not recognized"},
		{"es-MX,es;q=0.9", "es", "Autorización no reconocida"},
		{"fr", "en", "Authorization not recognized"},
	}
	for _, c := range cases {
		t.Run(c.lang+"/"+c.header, func(t *testing.T) {
			resp := h.requestWithLocale(t, routeCase{method: "GET", path: "/oauth2/callback?state=desconhecido"}, c.header)
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("status = %d, quer 400", resp.StatusCode)
			}
			if csp := resp.Header.Get("Content-Security-Policy"); csp != "default-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'" {
				t.Errorf("CSP mudou: %q", csp)
			}
			if got := resp.Header.Get("Content-Language"); got != c.lang {
				t.Errorf("Content-Language = %q, quer %q", got, c.lang)
			}
			data, _ := io.ReadAll(resp.Body)
			page := string(data)
			if !strings.Contains(page, `<html lang="`+c.lang+`">`) {
				t.Errorf("página sem <html lang=%q>: %s", c.lang, page)
			}
			if !strings.Contains(page, "<h1>"+c.title+"</h1>") {
				t.Errorf("página sem o título %q: %s", c.title, page)
			}
			if c.lang != "pt-BR" {
				if word, ok := looksLikePortuguese(page); ok {
					t.Errorf("página em %s com português (%q): %s", c.lang, word, page)
				}
			}
		})
	}
}

// O socket de controle conta o problema no idioma do ?lang= do aperto de mão.
func TestControlSocketUsesLangParam(t *testing.T) {
	h := newHarness(t)
	cases := []struct {
		lang  string
		first any
		want  string
	}{
		{"", map[string]any{"type": "send"}, "a primeira mensagem precisa ser um start"},
		{"en", map[string]any{"type": "send"}, "the first message must be a start"},
		{"es", map[string]any{"type": "send"}, "el primer mensaje debe ser un start"},
		{"", map[string]any{"type": "start"}, "informe a requisição a conectar"},
		{"en", map[string]any{"type": "start"}, "provide the request to connect"},
		{"es", map[string]any{"type": "start"}, "indica la solicitud que se va a conectar"},
	}
	for _, c := range cases {
		t.Run(c.lang+"/"+c.want, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			addr := "ws" + strings.TrimPrefix(h.srv.URL, "http") + "/api/ws"
			if c.lang != "" {
				addr += "?lang=" + c.lang
			}
			conn, _, err := websocket.Dial(ctx, addr, nil)
			if err != nil {
				t.Fatalf("conectar: %v", err)
			}
			defer conn.CloseNow()
			if err := wsjson.Write(ctx, conn, c.first); err != nil {
				t.Fatal(err)
			}
			var out dto.WSServerFrame
			if err := wsjson.Read(ctx, conn, &out); err != nil {
				t.Fatalf("ler: %v", err)
			}
			if out.Type != "error" || out.Error != c.want {
				t.Errorf("saída = %+v, quer o erro %q", out, c.want)
			}
		})
	}
}
