package mockgen

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/mock"
)

// Testa as tolerâncias de envoltório da saída do modelo mantendo a saída como
// entrada não confiável (mesmos tetos e validações).

var toleranceTargets = []ai.MockGenerationTarget{
	{ID: "T1", Method: "GET", Path: "/a", RequestID: "r1"},
	{ID: "T2", Method: "POST", Path: "/b", MockID: "m9"},
}

const cleanJSON = `{"mocks":[{"target":"T1","name":"Lista","code":"function handle(req, ctx) { return {body: []}; }"}],"state":"","notes":"ok"}`

func validateInEnglish(output string, targets []ai.MockGenerationTarget, checker SyntaxChecker) (ai.MockGenerationResult, error) {
	return Validate(i18n.WithLocale(context.Background(), i18n.En), output, targets, checker)
}

func TestWrapperTolerances(t *testing.T) {
	base, err := validateInEnglish(cleanJSON, toleranceTargets, nil)
	if err != nil {
		t.Fatal(err)
	}
	accepted := []struct {
		name   string
		output string
		warns  []string // os avisos a mais que os do JSON limpo
	}{
		{"JSON limpo", cleanJSON, nil},
		// Espaço nas pontas o JSON já admite: não é tolerância e não avisa.
		{"espaços nas pontas", "\n\t  " + cleanJSON + "\n\n", nil},
		{"BOM e espaços", "\uFEFF  \n" + cleanJSON + " \n", []string{"byte order mark (BOM)"}},
		{"espaço antes do BOM", " \uFEFF" + cleanJSON, []string{"byte order mark (BOM)"}},
		{"cerca json", "```json\n" + cleanJSON + "\n```", []string{"inside a code fence"}},
		{"cerca sem língua", "```\n" + cleanJSON + "\n```\n", []string{"inside a code fence"}},
		{"cerca JSON com CRLF", "```JSON\r\n" + cleanJSON + "\r\n```\r\n", []string{"inside a code fence"}},
		{"think no começo", "<think>\nO pedido é {um CRUD}.\n</think>\n\n" + cleanJSON, []string{"started with its reasoning"}},
		{"think e cerca", "<think>pensando</think>\n```json\n" + cleanJSON + "\n```", []string{"started with its reasoning", "inside a code fence"}},
		{"texto depois", cleanJSON + "\n\nEspero que ajude. O handle devolve {status, body}.", []string{"text outside the JSON"}},
		{"cerca de fechamento sobrando", cleanJSON + "\n```", []string{"text outside the JSON"}},
	}
	for _, c := range accepted {
		res, err := validateInEnglish(c.output, toleranceTargets, nil)
		if err != nil {
			t.Errorf("%s: recusado: %v", c.name, err)
			continue
		}
		// O que volta ao modelo no próximo turno é o JSON limpo, sem o
		// envoltório.
		if res.Output != cleanJSON {
			t.Errorf("%s: Output = %q", c.name, res.Output)
		}
		if len(res.Mocks) != 1 || res.Mocks[0].Target != "T1" {
			t.Errorf("%s: mocks = %+v", c.name, res.Mocks)
		}
		if len(res.Warnings) != len(base.Warnings)+len(c.warns) {
			t.Errorf("%s: avisos = %q", c.name, res.Warnings)
		}
		joined := strings.Join(res.Warnings, "\n")
		for _, want := range c.warns {
			if !strings.Contains(joined, want) {
				t.Errorf("%s: faltou o aviso %q em %q", c.name, want, res.Warnings)
			}
		}
	}

	rejected := []struct{ name, output string }{
		{"vazio", ""},
		{"só espaços", " \n\t"},
		{"texto antes", "Aqui está o JSON:\n" + cleanJSON},
		{"cortado", cleanJSON[:60]},
		{"lista na raiz", "[" + cleanJSON + "]"},
		{"duas cercas", "```json\n" + cleanJSON + "\n```\n\n```json\n" + cleanJSON + "\n```"},
		{"cerca com texto depois", "```json\n" + cleanJSON + "\n```\nEspero que ajude."},
		{"cerca sem fechar", "```json\n" + cleanJSON},
		{"cerca de outra língua", "```js\n" + cleanJSON + "\n```"},
		{"cerca na mesma linha", "```json\n" + cleanJSON + "```"},
		{"cerca numa linha só", "```" + cleanJSON + "```"},
		{"think no meio", "Resposta:\n<think>pensando</think>\n" + cleanJSON},
		{"dois think", "<think>a</think> texto <think>b</think>\n" + cleanJSON},
		{"think sem fechar", "<think>pensando\n" + cleanJSON},
		{"só think", "<think>pensando</think>"},
		{"dois objetos", cleanJSON + "\n" + cleanJSON},
		{"outro objeto depois do texto", cleanJSON + "\nOutra versão: " + cleanJSON},
		{"objeto vazio depois", cleanJSON + " e {}"},
		{"chaves demais na sobra", cleanJSON + strings.Repeat(" {x}", maxTrailingBraces+1)},
	}
	for _, c := range rejected {
		if res, err := validateInEnglish(c.output, toleranceTargets, nil); err == nil {
			t.Errorf("%s: passou: %+v", c.name, res)
		} else if got := i18n.Localize(err, i18n.En); got != "the model's response is not the expected JSON" {
			t.Errorf("%s: erro %q", c.name, got)
		}
	}
}

// Os tetos de tamanho valem antes das tolerâncias: um texto acima de
// maxOutput é recusado inteiro, sem varredura atrás de cerca ou objeto,
// mesmo que o JSON dentro dele fosse válido.
func TestSizeLimitBeforeTolerances(t *testing.T) {
	rejected := map[string]string{
		"espaços depois":    cleanJSON + strings.Repeat(" ", 10<<20),
		"cerca de 10 MiB":   "```json\n" + cleanJSON + strings.Repeat("\n", 10<<20) + "```",
		"think de 10 MiB":   "<think>" + strings.Repeat("x", 10<<20) + "</think>" + cleanJSON,
		"texto depois":      cleanJSON + strings.Repeat("Espero que ajude. ", 600_000),
		"um byte acima":     cleanJSON + strings.Repeat(" ", maxOutput-len(cleanJSON)+1),
		"BOM acima do teto": "\uFEFF" + cleanJSON + strings.Repeat(" ", maxOutput-len(cleanJSON)),
	}
	for name, output := range rejected {
		if _, err := validateInEnglish(output, toleranceTargets, nil); err == nil {
			t.Errorf("%s: %d bytes passaram", name, len(output))
		}
	}
	// No teto exato ainda se lê.
	if res, err := validateInEnglish(cleanJSON+strings.Repeat(" ", maxOutput-len(cleanJSON)), toleranceTargets, nil); err != nil || res.Output != cleanJSON {
		t.Errorf("no teto: %v, Output de %d bytes", err, len(res.Output))
	}
}

func TestStateAsObject(t *testing.T) {
	deep := strings.Repeat(`{"a":`, mock.MaxMockSeedDepth+5) + "1" + strings.Repeat("}", mock.MaxMockSeedDepth+5)
	cases := []struct {
		name, state, want string
		warns             []string
	}{
		{"texto de objeto", `"{\"itens\":[]}"`, `{"itens":[]}`, nil},
		{"objeto", `{"itens": [], "proximoId": 1}`, `{"itens": [], "proximoId": 1}`, []string{"initial state as an object"}},
		{"objeto vazio", `{}`, `{}`, []string{"initial state as an object"}},
		{"texto vazio", `""`, "", nil},
		{"texto só de espaços", `"  "`, "", nil},
		{"null", `null`, "", nil},
		// Os vizinhos que continuam de fora: só o estado cai, os mocks ficam.
		{"lista", `[1, 2]`, "", []string{"initial state the model proposed is not the JSON of an object"}},
		{"número", `5`, "", []string{"initial state the model proposed is not the JSON of an object"}},
		{"booleano", `true`, "", []string{"initial state the model proposed is not the JSON of an object"}},
		{"texto de lista", `"[1]"`, "", []string{"initial state the model proposed is not the JSON of an object"}},
		{"objeto fundo demais", deep, "", []string{"initial state as an object", "initial state the model proposed is not the JSON of an object"}},
	}
	for _, c := range cases {
		output := `{"mocks":[{"target":"T1","name":"a","code":"function handle() {}"},{"target":"T2","name":"b","code":"function handle() {}"}],"state":` + c.state + `,"notes":""}`
		res, err := validateInEnglish(output, toleranceTargets, nil)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if res.State != c.want || len(res.Mocks) != 2 {
			t.Errorf("%s: estado %q, %d mocks", c.name, res.State, len(res.Mocks))
		}
		// O aviso de sempre: a sintaxe não foi conferida.
		if len(res.Warnings) != 1+len(c.warns) {
			t.Errorf("%s: avisos = %q", c.name, res.Warnings)
		}
		joined := strings.Join(res.Warnings, "\n")
		for _, want := range c.warns {
			if !strings.Contains(joined, want) {
				t.Errorf("%s: faltou o aviso %q em %q", c.name, want, res.Warnings)
			}
		}
	}
	// Um estado de outro tipo que não decodifica derruba a saída como antes:
	// os mocks continuam exigindo o formato.
	if _, err := validateInEnglish(`{"mocks":{"T1":"x"},"state":{},"notes":""}`, toleranceTargets, nil); err == nil {
		t.Error("mocks como mapa passou")
	}
}

func TestTargetWithDifferentCase(t *testing.T) {
	code := "function handle(req, ctx) { return {}; }"
	cases := []struct {
		name    string
		targets []string
		want    []string // os alvos dos mocks que ficam
		warns   []string
	}{
		{"minúscula", []string{"t1"}, []string{"T1"}, []string{"wrote the target of GET /a as t1, with different capitalization"}},
		{"as duas", []string{"t2", "t1"}, []string{"T1", "T2"}, []string{"as t1,", "of POST /b as t2,"}},
		{"exato e minúscula", []string{"T1", "t1"}, []string{"T1"}, []string{"more than one mock for GET /a", "as t1,"}},
		// Os vizinhos: alvo que não existe, nem com outra caixa.
		{"desconhecido", []string{"x1"}, nil, []string{"a target that does not exist (x1)"}},
		{"com espaço", []string{"t 1"}, nil, []string{"does not exist (t 1)"}},
		{"zero à esquerda", []string{"T01"}, nil, []string{"does not exist (T01)"}},
		{"letra larga", []string{"ｔ1"}, nil, []string{"does not exist (ｔ1)"}},
	}
	for _, c := range cases {
		var mocks []string
		for _, tgt := range c.targets {
			mocks = append(mocks, `{"target":"`+tgt+`","name":"m","code":"`+code+`"}`)
		}
		res, err := validateInEnglish(`{"mocks":[`+strings.Join(mocks, ",")+`],"state":"","notes":""}`, toleranceTargets, nil)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		var got []string
		for _, m := range res.Mocks {
			got = append(got, m.Target)
			if (m.Target == "T1") != (m.Path == "/a") {
				t.Errorf("%s: mock com a rota trocada: %+v", c.name, m)
			}
		}
		if strings.Join(got, ",") != strings.Join(c.want, ",") {
			t.Errorf("%s: alvos %v, quer %v", c.name, got, c.want)
		}
		joined := strings.Join(res.Warnings, "\n")
		for _, want := range c.warns {
			if !strings.Contains(joined, want) {
				t.Errorf("%s: faltou o aviso %q em %q", c.name, want, res.Warnings)
			}
		}
	}
}

// recordingChecker é o dublê do trabalhador que só anota o que recebeu:
// o código que sai do rascunho não pode nem chegar à conferência.
type recordingChecker struct{ seen []string }

func (c *recordingChecker) CheckSyntax(_ context.Context, codes []string) ([]*ai.MockSyntaxError, error) {
	c.seen = append(c.seen, codes...)
	return make([]*ai.MockSyntaxError, len(codes)), nil
}

func TestEmptyOrHandlelessCode(t *testing.T) {
	const didNotWrite = "did not write the mock for GET /a"
	const noHandle = "the code the model wrote for GET /a does not define the handle(req, ctx) function and was left out"
	const valid = "function handle(req, ctx) { return {status: 200}; }"
	cases := []struct {
		name    string
		codes   []string // todos para T1, nesta ordem
		want    string   // o código que fica; "" = nenhum
		warning string
		absent  string // o aviso que não pode aparecer
	}{
		{"vazio", []string{""}, "", didNotWrite, noHandle},
		{"só espaços", []string{" \n\t "}, "", didNotWrite, noHandle},
		{"comentário", []string{"// TODO: escrever o mock"}, "", noHandle, didNotWrite},
		{"reticências", []string{"..."}, "", noHandle, didNotWrite},
		{"objeto solto", []string{"return {status: 200, body: {}}"}, "", noHandle, didNotWrite},
		// Vazio e depois o de verdade: o vazio não conta como o primeiro.
		{"vazio e depois válido", []string{"", valid}, valid, "", didNotWrite},
		{"sem handle e depois válido", []string{"x", valid}, valid, noHandle, "more than one mock"},
		{"válido e depois vazio", []string{valid, ""}, valid, "more than one mock for GET /a", didNotWrite},
		// Os vizinhos que passam: na dúvida, o código segue, e a conferência
		// de sintaxe e o Testar dizem o resto. Nenhum código válido cai aqui.
		{"função", []string{valid}, valid, "", noHandle},
		{"arrow", []string{"const handle = (req, ctx) => ({status: 200})"}, "const handle = (req, ctx) => ({status: 200})", "", noHandle},
		{"async", []string{"async function handle(req, ctx) { return {}; }"}, "async function handle(req, ctx) { return {}; }", "", noHandle},
		{"escape no nome", []string{`function handle(req, ctx) { return {}; }`}, `function handle(req, ctx) { return {}; }`, "", noHandle},
		{"nome montado", []string{"globalThis['hand' + 'le'] = function (req, ctx) { return {}; }"}, "globalThis['hand' + 'le'] = function (req, ctx) { return {}; }", "", noHandle},
		{"template com tag", []string{"String.raw`x`"}, "String.raw`x`", "", noHandle},
		{"outro formato", []string{"module.exports = (req, res) => res.json({})"}, "module.exports = (req, res) => res.json({})", "", noHandle},
		{"handler", []string{"function handler() {}"}, "function handler() {}", "", noHandle},
	}
	for _, c := range cases {
		var mocks []map[string]string
		for _, cod := range c.codes {
			mocks = append(mocks, map[string]string{"target": "T1", "name": "m", "code": cod})
		}
		mocks = append(mocks, map[string]string{"target": "T2", "name": "b", "code": valid})
		output := marshalJSON(t, map[string]any{"mocks": mocks, "state": "", "notes": ""})
		ch := &recordingChecker{}
		res, err := validateInEnglish(output, toleranceTargets, ch)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		var got string
		for _, m := range res.Mocks {
			if m.Target == "T1" {
				got = m.Code
			}
		}
		if got != c.want {
			t.Errorf("%s: código de T1 %q, quer %q", c.name, got, c.want)
		}
		if len(ch.seen) != len(res.Mocks) {
			t.Errorf("%s: o conferidor viu %q", c.name, ch.seen)
		}
		joined := strings.Join(res.Warnings, "\n")
		if c.warning != "" && !strings.Contains(joined, c.warning) {
			t.Errorf("%s: faltou o aviso %q em %q", c.name, c.warning, res.Warnings)
		}
		if strings.Contains(joined, c.absent) {
			t.Errorf("%s: aviso a mais %q em %q", c.name, c.absent, res.Warnings)
		}
	}
}

// Amostras reais de saída de modelo local (google/gemma-4-e2b no LM Studio);
// ´ substitui crase dentro do raw string literal.
func TestRealLocalModelOutputs(t *testing.T) {
	targets := []ai.MockGenerationTarget{{ID: "T1", Method: "GET", Path: "/recurso0", RequestID: "r1"}}

	// p2, sem esquema: o JSON veio dentro de uma cerca ```json, e hoje a
	// saída inteira era recusada.
	res, err := validateInEnglish(strings.ReplaceAll(realFencedOutput, "´", "`"), targets, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Mocks) != 1 || res.Mocks[0].Name != "GET recurso 0" || !strings.HasPrefix(res.Mocks[0].Code, "function handle(req, ctx) {") {
		t.Errorf("mocks = %+v", res.Mocks)
	}
	if !strings.HasPrefix(res.State, `{"produtos":[{"id":"1"`) || !strings.HasSuffix(res.State, `"proximoId":3}`) {
		t.Errorf("estado = %q", res.State)
	}
	if !strings.HasPrefix(res.Output, "{\n") || !strings.HasSuffix(res.Output, "\n}") || strings.Contains(res.Output, "```") {
		t.Errorf("Output não é o JSON limpo: %q…%q", res.Output[:20], res.Output[len(res.Output)-20:])
	}
	if !strings.Contains(strings.Join(res.Warnings, "\n"), "inside a code fence") {
		t.Errorf("avisos = %q", res.Warnings)
	}

	// p1, com esquema: cinco mocks, todos marcados T1 (o único id do enum).
	// A regra fica: o primeiro entra, os outros saem, e o aviso é um só.
	fiveT1 := strings.ReplaceAll(realFiveT1Output, "´", "`")
	res, err = validateInEnglish(fiveT1, targets, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Mocks) != 1 || !strings.Contains(res.Mocks[0].Code, "// Mock para GET /recurso0\n") {
		t.Errorf("mocks = %+v", res.Mocks)
	}
	dups := 0
	for _, w := range res.Warnings {
		if w == "the model returned more than one mock for GET /recurso0; only the first one was kept" {
			dups++
		}
	}
	if dups != 1 || len(res.Warnings) != 2 {
		t.Errorf("avisos = %q", res.Warnings)
	}
	if res.State != `{"produtos":[], "proximoId":1}` || res.Output != fiveT1 {
		t.Errorf("estado %q; Output mudou", res.State)
	}
}

// Os avisos novos saem no idioma do pedido.
func TestToleranceWarningsInThreeLanguages(t *testing.T) {
	output := "<think>x</think>\n```json\n" + `{"mocks":[{"target":"t1","name":"a","code":"// TODO"}],"state":{},"notes":""}` + "\n```"
	want := map[i18n.Locale][]string{
		i18n.PtBR: {"a resposta do modelo começava com o raciocínio dele", "veio dentro de uma cerca de código", "o modelo escreveu o alvo de GET /a como t1",
			"não define a função handle(req, ctx) e ficou de fora", "o estado inicial como objeto"},
		i18n.En: {"started with its reasoning", "inside a code fence", "wrote the target of GET /a as t1", "does not define the handle(req, ctx) function", "initial state as an object"},
		i18n.Es: {"empezaba con su razonamiento", "dentro de un bloque de código", "escribió el destino de GET /a como t1", "no define la función handle(req, ctx) y quedó fuera", "estado inicial como objeto"},
	}
	for locale, phrases := range want {
		res, err := Validate(i18n.WithLocale(context.Background(), locale), output, toleranceTargets[:1], nil)
		if err != nil {
			t.Fatalf("%s: %v", locale, err)
		}
		joined := strings.Join(res.Warnings, "\n")
		for _, p := range phrases {
			if !strings.Contains(joined, p) {
				t.Errorf("%s: faltou %q em %q", locale, p, res.Warnings)
			}
		}
	}
}

func marshalJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const realFencedOutput = `´´´json
{
  "mocks": [
    {
      "target": "T1",
      "name": "GET recurso 0",
      "code": "function handle(req, ctx) {\n  // Simula a busca de produtos paginados do estado.\n  const { produtos, proximoId } = ctx.state;\n\n  // Validação básica da requisição (embora seja GET, verificamos se a página é um número válido).\n  const pagina = parseInt(req.query.pagina, 10);\n  if (isNaN(pagina) || pagina < 1) {\n    return { status: 422, headers: {}, body: {\"error\": \"Parâmetro 'pagina' inválido. Deve ser um número positivo.\"}}, delayMs: 0;\n  }\n\n  // Simulação de paginação (assumindo que a lista total é o tamanho do array).\n  const totalItens = produtos.length;\n  const pageSize = 10; // Definindo um tamanho de página padrão para simulação.\n  const paginaAtual = Math.max(1, Math.min(pagina, Math.ceil(totalItens / pageSize)));\n\n  // Extrai a fatia da lista para a página solicitada.\n  const startIndex = (paginaAtual - 1) * pageSize;\n  const endIndex = startIndex + pageSize;\n\n  let itensParaResposta = [];\n  if (totalItens > 0) {\n    itensParaResposta = produtos.slice(startIndex, endIndex);\n  }\n\n  // Monta a resposta no formato esperado.\n  const responseBody = {\n    \"itens\": itensParaResposta,\n    \"total\": totalItens,\n    \"pagina\": paginaAtual\n  };\n\n  return {\n    status: 200,\n    headers: { \"Accept\": \"application/json\" },\n    body: responseBody,\n    delayMs: 100\n  };\n}"
    }
  ],
  "state": "{\"produtos\":[{\"id\":\"1\",\"nome\":\"Produto 1\",\"preco\":10.90,\"estoque\":0,\"categoria\":\"casa\",\"criadoEm\":\"2026-01-01T10:00:00Z\"},{\"id\":\"2\",\"nome\":\"Produto 2\",\"preco\":11.90,\"estoque\":3,\"categoria\":\"casa\",\"criadoEm\":\"2026-01-02T10:00:00Z\"}],\"proximoId\":3}",
  "notes": "Mock para GET /recurso0. Este handler simula a recuperação de produtos, aplicando paginação com base no parâmetro 'pagina'.\nAssumi que a lista de produtos estaria disponível em ctx.state.produtos.\nEle retorna 200 OK com a estrutura de resposta esperada (itens, total, pagina).\nEle valida se o parâmetro 'pagina' é um número válido; caso contrário, retorna 422.\nPara testar o 404 (ID desconhecido), você precisará de um mock PUT/DELETE, pois este é um GET."
}
´´´`

const realFiveT1Output = `{"mocks": [{"code": "function handle(req, ctx) {\n  // Mock para GET /recurso0\n  ctx.log(´Mock T1: GET recurso0 - Path: ${req.path}, Query: ${JSON.stringify(req.query)}´);\n\n  const pagina = req.query.pagina || 1;\n\n  if (pagina < 1) {\n    return { status: 400, headers: {}, body: {\"error\": \"Pagina deve ser maior ou igual a 1\"}, delayMs: 0 };\n  }\n\n  const state = ctx.state;\n\n  if (!state.produtos || state.produtos.length === 0) {\n    return { status: 200, headers: { \"X-Total\": \"1\" }, body: {\"itens\":[], \"total\":0, \"pagina\":1} };\n  }\n\n  const totalItens = state.produtos.length;\n  const paginaSize = 10;\n  const startIndex = (pagina - 1) * paginaSize;\n  const endIndex = startIndex + paginaSize;\n\n  const itensParaRetornar = state.produtos.slice(startIndex, endIndex);\n\n  const response = {\n    itens: itensParaRetornar,\n    total: totalItens,\n    pagina: pagina\n  };\n\n  return { status: 200, headers: { \"X-Total\": \"1\" }, body: response, delayMs: 0 };\n}", "name": "GET recurso 0", "target": "T1"}, {"code": "function handle(req, ctx) {\n  // Mock para POST /recurso0\n  ctx.log(´Mock T2: POST recurso0 - Body: ${JSON.stringify(req.body)}´);\n\n  if (!req.body || typeof req.body !== 'object') {\n    return { status: 422, headers: {}, body: {\"error\": \"Corpo inválido. Deve ser um objeto JSON.\" }, delayMs: 0 };\n  }\n\n  // Simula a criação de um novo produto\n  const newId = ctx.fake(\"guid\");\n  const novoProduto = {\n    id: newId,\n    nome: req.body.nome || ctx.fake(\"randomProductName\"),\n    preco: req.body.preco || ctx.fake(\"randomPrice\"),\n    estoque: req.body.estoque || 0,\n    categoria: req.body.categoria || ctx.fake(\"randomCategory\"),\n    criadoEm: ctx.fake(\"randomDateFuture\")\n  };\n\n  ctx.state.produtos.push(novoProduto);\n  ctx.state.proximoId = (typeof newId === 'string') ? parseInt(newId.substring(0, 8), 16) + 1 : ctx.fake(\"randomInt\") + 1;\n\n  return { status: 201, headers: { \"X-Total\": \"1\" }, body: { id: novoProduto.id }, delayMs: 0 };\n}", "name": "POST recurso 0", "target": "T1"}, {"code": "function handle(req, ctx) {\n  // Mock para PUT /recurso0/{{id}}\n  const id = req.params.id;\n\n  if (!id || typeof id !== 'string') {\n    return { status: 400, headers: {}, body: {\"error\": \"ID inválido fornecido.\" }, delayMs: 0 };\n  }\n\n  // Simula a atualização de um produto existente\n  const produtoIndex = ctx.state.produtos.findIndex(p => p.id === id);\n\n  if (produtoIndex === -1) {\n    return { status: 404, headers: {}, body: {\"error\": \"Produto não encontrado.\" }, delayMs: 0 };\n  }\n\n  // Simula a atualização (usando dados fornecidos ou mantendo o existente)\n  const updatedData = req.body;\n\n  if (updatedData && typeof updatedData === 'object') {\n    ctx.state.produtos[produtoIndex] = {\n      ...ctx.state.produtos[produtoIndex], \n      ...updatedData\n    };\n  }\n\n  return { status: 200, headers: { \"X-Total\": \"1\" }, body: { id: id }, delayMs: 0 };\n}", "name": "PUT recurso 0/{{id}}", "target": "T1"}, {"code": "function handle(req, ctx) {\n  // Mock para DELETE /recurso0/{{id}}\n  const id = req.params.id;\n\n  if (!id || typeof id !== 'string') {\n    return { status: 400, headers: {}, body: {\"error\": \"ID inválido fornecido.\" }, delayMs: 0 };\n  }\n\n  // Simula a exclusão de um produto\n  const initialLength = ctx.state.produtos.length;\n  ctx.state.produtos = ctx.state.produtos.filter(p => p.id !== id);\n\n  if (ctx.state.produtos.length === initialLength) {\n    return { status: 404, headers: {}, body: {\"error\": \"Produto não encontrado.\" }, delayMs: 0 };\n  }\n\n  return { status: 204, headers: { \"X-Total\": \"1\" }, body: null, delayMs: 0 };\n}", "name": "DELETE recurso 0/{{id}}", "target": "T1"}, {"code": "function handle(req, ctx) {\n  // Mock para GET /recurso0/{{id}}\n  const id = req.params.id;\n\n  if (!id || typeof id !== 'string') {\n    return { status: 400, headers: {}, body: {\"error\": \"ID inválido fornecido.\" }, delayMs: 0 };\n  }\n\n  const produto = ctx.state.produtos.find(p => p.id === id);\n\n  if (!produto) {\n    return { status: 404, headers: {}, body: {\"error\": \"Produto não encontrado.\" }, delayMs: 0 };\n  }\n\n  return { status: 200, headers: { \"X-Total\": \"1\" }, body: { id: produto.id }, delayMs: 0 };\n}", "name": "GET recurso 0/{{id}}", "target": "T1"}], "notes": "Mocks para o CRUD de produtos. O estado compartilhado (ctx.state) deve conter a lista de produtos e o próximo ID para persistir os dados entre as chamadas. O mock T1 (GET) implementa paginação básica. Os mocks de criação (POST) adicionam novos produtos ao estado e atualizam o próximoId. Os mocks de atualização (PUT) modificam os produtos existentes. O mock de exclusão (DELETE) remove o produto do estado. Para testes, certifique-se de usar IDs válidos para PUT/DELETE e verifique os status 404 para IDs inexistentes. Para testes, use IDs válidos para POST e verifique os dados retornados.", "state": "{\"produtos\":[], \"proximoId\":1}"}`
