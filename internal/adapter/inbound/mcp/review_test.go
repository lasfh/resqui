package mcp

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/script"
)

// Testes da revisão adversarial: cada um fixa um defeito encontrado e
// corrigido, ou um limite da ocultação por valor que precisa estar escrito.

// A ocultação por valor não mascara texto inocente: valor curto não é padrão
// de busca, e o que não é segredo conhecido fica.
func TestValueRedactionSkipsHarmlessText(t *testing.T) {
	red := newRedactor()
	red.add("x", "ab", "12345", "{{token}}", "   ", "segredo-de-verdade")
	text := "x ab 12345 {{token}} status 200 ok"
	if got := cleanText(text, red); got != text {
		t.Errorf("texto inocente mudou: %q", got)
	}
	if got := red.redact("antes segredo-de-verdade depois"); got != "antes "+redactedMark+" depois" {
		t.Errorf("o segredo conhecido devia sumir: %q", got)
	}
}

// O limite do que a ocultação por valor reconhece, escrito como teste para
// quem melhorar a regra saber o que muda: o valor transformado por um script
// (invertido, separado, em hexadecimal) não se reconhece. É por isso que a
// coleção que um agente escreve não roda script (ver
// TestAttackImportedCollectionCannotReadGlobalsOrRunScript).
func TestValueRedactionDocumentedLimit(t *testing.T) {
	const s = "segredo-de-verdade"
	red := newRedactor()
	red.add(s)
	reverse := func(x string) string {
		r := []rune(x)
		for i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {
			r[i], r[j] = r[j], r[i]
		}
		return string(r)
	}
	for _, transformed := range []string{reverse(s), strings.Join(strings.Split(s, ""), " "), fmt.Sprintf("%x", s)} {
		if got := red.redact(transformed); got != transformed {
			t.Errorf("a regra passou a reconhecer %q — atualize este teste e a documentação de add", transformed)
		}
	}
	// As formas reconhecidas: crua, em URL, em base64 e escapada como JSON.
	for _, form := range secretForms("s&nh<a>-com-sinais") {
		red := newRedactor()
		red.add("s&nh<a>-com-sinais")
		if got := red.redact("[" + form + "]"); got != "["+redactedMark+"]" {
			t.Errorf("a forma %q devia ser reconhecida: %q", form, got)
		}
	}
}

// Defeito: o runtime dos scripts encurta o nome de um teste com "…", e o corte
// partia o segredo ao meio — o começo dele saía em claro, porque o valor
// inteiro já não estava ali para ser trocado.
func TestCutInMiddleOfSecret(t *testing.T) {
	red := newRedactor()
	red.add("gmarcada-Q7w9e2r4")
	cases := map[string]string{
		`corpo {"x":"gmar…`:                     `corpo {"x":"` + redactedMark + `…`,
		`expected 'gmarcada-Q7…' to equal 'a'`:  `expected '` + redactedMark + `…' to equal 'a'`,
		`gm… fica (duas letras não dizem nada)`: `gm… fica (duas letras não dizem nada)`,
		`nada a ver…`:                           `nada a ver…`,
	}
	for input, want := range cases {
		if got := red.redact(input); got != want {
			t.Errorf("redact(%q) = %q, queria %q", input, got, want)
		}
	}
	// O corpo que a execução cortou no teto termina no meio do segredo.
	if got := red.redactCut(`{"token":"gmarcad`); got != `{"token":"`+redactedMark {
		t.Errorf("o fim cortado devia sumir: %q", got)
	}
	if got := red.redact(`{"token":"gmarcad`); got != `{"token":"gmarcad` {
		t.Errorf("sem saber do corte, o fim fica: %q", got)
	}
}

// Defeito: get_request devolvia o corpo como escrito, com a senha de um
// login digitada no JSON.
func TestRedactWrittenBody(t *testing.T) {
	cases := map[string]string{
		`{"senha": "hunter22", "usuario": "ana"}`:        `{"senha": "` + redactedMark + `", "usuario": "ana"}`,
		`{"password":"{{senha}}"}`:                       `{"password":"{{senha}}"}`,
		`{"pin": 1234, "qtd": 3}`:                        `{"pin": "` + redactedMark + `", "qtd": 3}`,
		`mutation { login(password: "abc", user: "a") }`: `mutation { login(password: "` + redactedMark + `", user: "a") }`,
		`{"client_secret": "x\"y", "url": "https://a"}`:  `{"client_secret": "` + redactedMark + `", "url": "https://a"}`,
		`texto livre sem pares`:                          `texto livre sem pares`,
	}
	for input, want := range cases {
		if got := redactWrittenBody(input); got != want {
			t.Errorf("redactWrittenBody(%q) = %q, queria %q", input, got, want)
		}
	}
}

// Defeito: sem esquema (`usuario:senha@host`, que o envio completa com
// http://) ou relativa ao esquema, a senha da URL passava.
func TestRedactURLWithoutScheme(t *testing.T) {
	cases := map[string]string{
		"admin:senha123@api.local/x?y=1":   redactedMark + ":" + redactedMark + "@api.local/x?y=1",
		"//admin:senha123@api.local/x":     "//" + redactedMark + ":" + redactedMark + "@api.local/x",
		"https://{{usuario}}:senha@h/x":    "https://{{usuario}}:" + redactedMark + "@h/x",
		"{{usuario}}:{{senha}}@api.local/": "{{usuario}}:{{senha}}@api.local/",
		"/usuarios/@eu":                    "/usuarios/@eu",
		"api.local/perfil/@eu":             "api.local/perfil/@eu",
	}
	for input, want := range cases {
		if got := redactURL(input); got != want {
			t.Errorf("redactURL(%q) = %q, queria %q", input, got, want)
		}
	}
}

// Defeito: o erro de uma execução saía da tool como a API o escreveu, e a
// recusa pode citar o que já foi resolvido.
func TestCleanErrorPreservesStatus(t *testing.T) {
	red := newRedactor()
	red.add("valor-resolvido-1")
	err := cleanError(i18n.PtBR, &apiError{Status: http.StatusBadRequest, Message: "montar a URL http://x/valor-resolvido-1?token=abc"}, red)
	if strings.Contains(err.Error(), "valor-resolvido-1") || strings.Contains(err.Error(), "abc") {
		t.Errorf("o erro devia sair limpo: %v", err)
	}
	if statusOf(err) != http.StatusBadRequest {
		t.Errorf("o status devia continuar legível: %v", statusOf(err))
	}
	if got := cleanError(i18n.PtBR, errors.New("rede caiu"), red); got.Error() != "rede caiu" || statusOf(got) != 0 {
		t.Errorf("erro sem status: %v", got)
	}
	if cleanError(i18n.PtBR, nil, red) != nil {
		t.Error("nil continua nil")
	}
}

// Defeito: a credencial escrita à mão num script só seria escondida se também
// estivesse numa variável; o teste que a citava a entregava ao agente.
func TestScriptLiteralsBecomeSecrets(t *testing.T) {
	c := newCollector(varScopes{}, nil)
	c.script(script.Scripts{
		PreRequest: `pm.environment.set("token", "literal-do-set-1");
pm.request.headers.upsert({ key: "X-Outro", value: "nao-e-segredo-1" });
const corpo = { password: 'senha-do-objeto-2', nome: "fulano-comum" };
pm.collectionVariables.set("tpl", ` + "`prefixo-${x}`" + `);`,
		Test: `pm.test("Status code is 200 sempre", () => {});`,
	})
	got := c.red.redact("literal-do-set-1 senha-do-objeto-2 fulano-comum nao-e-segredo-1 Status code is 200 sempre prefixo-")
	want := redactedMark + " " + redactedMark + " fulano-comum nao-e-segredo-1 Status code is 200 sempre prefixo-"
	if got != want {
		t.Errorf("só os literais de set e de chave sensível viram segredo:\n%q\n%q", got, want)
	}
}

// Defeito: o nome de uma variável alterada saía cru, e é o script quem o
// escolhe — pm.variables.set(pm.environment.get("token"), 1).
func TestChangedVariableNameIsRedacted(t *testing.T) {
	red := newRedactor()
	red.add("token-como-nome-1")
	v := toChangedVariables([]script.VariableRef{{Scope: "local", Key: "token-como-nome-1"}, {Scope: "environment", Key: "id"}}, red)
	if len(v) != 2 || v[0].Name != redactedMark || v[1].Name != "id" {
		t.Errorf("o nome devia passar pela ocultação por valor: %+v", v)
	}
}

// Defeito: os headers da resposta passavam só pelos valores conhecidos; um
// Location com o código de autorização e um header de depuração com Bearer se
// reconhecem pela forma.
func TestResponseHeadersGoThroughCleanText(t *testing.T) {
	h := redactHeaderValues(redactHeaders(map[string][]string{
		"Location":     {"https://app/retorno?code=codigo-de-uso-unico&state=1"},
		"X-Depuracao":  {"recebido Bearer abcdefghijkl123"},
		"Content-Type": {"application/json"},
	}), nil)
	if strings.Contains(h["Location"][0], "codigo-de-uso-unico") || !strings.Contains(h["Location"][0], "state=1") {
		t.Errorf("o code do Location devia sumir: %v", h["Location"])
	}
	if strings.Contains(h["X-Depuracao"][0], "abcdefghijkl123") {
		t.Errorf("o Bearer devia sumir: %v", h["X-Depuracao"])
	}
	if h["Content-Type"][0] != "application/json" {
		t.Errorf("o resto fica: %v", h)
	}
}

// Defeito: a rodada guardava todos os eventos até o fim — dez mil execuções
// com testes e console na memória do MCP para mostrar duzentas linhas.
func TestRunKeepsOnlyDisplayedRows(t *testing.T) {
	acc := newRunAccumulator(newCollector(varScopes{}, nil))
	for i := range 1000 {
		e := runEvent{Type: "request", Iteration: i}
		e.Item.Name = "r"
		e.Console = make([]script.ConsoleEntry, 3)
		e.Script = &scriptReport{ScriptReport: script.ScriptReport{Changes: []script.VariableRef{{Scope: "local", Key: fmt.Sprint("v", i)}}}}
		acc.event(&e)
	}
	acc.event(&runEvent{Type: "done"})
	v := acc.view(nil)
	if len(v.Requests) != maxRunRows || v.OmittedRequests != 1000-maxRunRows {
		t.Errorf("linhas: %d, omitidas: %d", len(v.Requests), v.OmittedRequests)
	}
	if v.ConsoleLines != 3000 || len(v.ChangedVariables) != maxRunFailures || len(acc.changes) != maxRunFailures {
		t.Errorf("console contado e variáveis com teto: %d %d", v.ConsoleLines, len(v.ChangedVariables))
	}
	if v.Aborted {
		t.Error("com o done, a rodada não foi interrompida")
	}
}

// Os ids das tools que vieram depois também ocupam um só segmento da rota.
func TestIDEscapesInNewRoutes(t *testing.T) {
	sess := newSession(t, Options{})
	cases := []struct {
		tool string
		args map[string]any
	}{
		{"run_collection", map[string]any{"collection_id": "c1/../../globals?x="}},
		{"run_collection", map[string]any{"collection_id": ".."}},
		{"execute_flow", map[string]any{"flow_id": "../collections/c1/tree#"}},
		{"list_flows", map[string]any{"collection_id": "../globals?x="}},
		{"execute_request", map[string]any{"request_id": "r1/../../globals#"}},
		{"set_variables", map[string]any{"environment_id": "../collections/c1", "variables": map[string]string{"a": "b"}}},
		{"set_variables", map[string]any{"collection_id": "c1/../../globals", "variables": map[string]string{"a": "b"}}},
		{"create_environment", map[string]any{"collection_id": "../globals?x=", "name": "x"}},
		{"create_mock", map[string]any{"collection_id": "..", "name": "x", "path": "/x"}},
		{"configure_mock", map[string]any{"collection_id": "c1/../../collections/c1", "enabled": true}},
	}
	for _, c := range cases {
		res, err := sess.CallTool(t.Context(), &mcp.CallToolParams{Name: c.tool, Arguments: c.args})
		if err != nil {
			t.Fatalf("chamar %s: %v", c.tool, err)
		}
		if !res.IsError {
			t.Errorf("%s aceitou %v e alcançou outra rota: %s", c.tool, c.args, resultText(t, res))
		}
	}
}
