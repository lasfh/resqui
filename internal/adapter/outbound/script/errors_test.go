package script

import (
	"context"
	"strings"
	"testing"
)

// Todo erro chega com a posição no código do usuário (não no embrulho). As
// colunas são as atribuídas pelo goja na versão do go.mod.

func TestErrorsWithPosition(t *testing.T) {
	cases := []struct {
		name, code    string
		kind, errName string
		msg           string
		line, col     int
	}{
		{"sintaxe na linha 1", "let x = ;", ErrSyntax, "SyntaxError", "Unexpected token ;", 1, 9},
		{"sintaxe na linha 3", "const a = 1;\nconst b = 2;\nif (a {", ErrSyntax, "SyntaxError", "Unexpected token {", 3, 7},
		{"throw na linha 1", "throw new Error('na primeira')", ErrRuntime, "Error", "na primeira", 1, 7},
		{"TypeError na linha 2", "const o = undefined;\n  o.campo.outro;", ErrRuntime, "TypeError", "Cannot read property 'campo' of undefined", 2, 5},
		{"ReferenceError dentro de função", "function f() {\n  return naoExiste + 1;\n}\nf();", ErrRuntime, "ReferenceError", "naoExiste is not defined", 2, 10},
		{"depois de um await", "await null;\n\nnull.x;", ErrRuntime, "TypeError", "Cannot read property 'x' of undefined", 3, 6},
		{"throw de não-Error", "throw 'só um texto'", ErrRuntime, "Error", "só um texto", 0, 0},
		{"dentro de callback de temporizador", "setTimeout(() => {\n  throw new RangeError('no timer');\n}, 1);", ErrRuntime, "RangeError", "no timer", 2, 9},
		{"promise rejeitada sem tratamento", "Promise.reject(new Error('órfã'));", ErrRuntime, "Error", "promise rejeitada sem tratamento: órfã", 1, 16},
		{"estouro de pilha", "function r() { return r() + 1; }\nr();", ErrRuntime, "RangeError", "Maximum call stack size exceeded", 1, 24},
		{"await que nunca resolve", "await new Promise(() => {});", ErrRuntime, "Error", "o script terminou esperando (await) uma promise que nunca é resolvida", 0, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := testInput(c.code)
			in.Name = "pós-resposta · requisição"
			out := testEngine.Run(context.Background(), in)
			if out.Err == nil {
				t.Fatal("esperava erro")
			}
			e := out.Err
			if e.Kind != c.kind || e.Name != c.errName || e.Message != c.msg || e.Line != c.line || e.Column != c.col {
				t.Errorf("\n got: kind=%s name=%s msg=%q linha=%d coluna=%d\nwant: kind=%s name=%s msg=%q linha=%d coluna=%d\nstack: %s",
					e.Kind, e.Name, e.Message, e.Line, e.Column, c.kind, c.errName, c.msg, c.line, c.col, e.Stack)
			}
		})
	}
}

// A posição continua certa num script longo e quando a primeira linha é
// comprida (é nela que o prefixo do embrulho desloca a coluna).
func TestPositionInLongScript(t *testing.T) {
	var b strings.Builder
	for range 499 {
		b.WriteString("pm.variables.set('x', 1);\n")
	}
	b.WriteString("    naoExiste();")
	out := runScript(b.String())
	if out.Err == nil || out.Err.Name != "ReferenceError" || out.Err.Line != 500 || out.Err.Column != 14 {
		t.Errorf("linha 500: %+v", out.Err)
	}

	firstLine := strings.Repeat(" ", 200) + "naoExiste();"
	out = runScript(firstLine)
	if out.Err == nil || out.Err.Line != 1 || out.Err.Column != 210 {
		t.Errorf("primeira linha longa: %+v", out.Err)
	}
	// O rastro mostra a mesma coluna que Column, e não a do código embrulhado.
	if !strings.Contains(out.Err.Stack, "teste:1:210(") {
		t.Errorf("rastro sem a correção da coluna: %s", out.Err.Stack)
	}
}

// Um nome de script com os sinais que separam os campos do rastro não pode
// confundir a leitura da posição.
func TestNameWithStackDelimiters(t *testing.T) {
	in := testInput("\nthrow new Error('x');")
	in.Name = "pre:(coleção)\nlinha"
	out := testEngine.Run(context.Background(), in)
	if out.Err == nil || out.Err.Line != 2 || out.Err.Column != 7 {
		t.Errorf("posição: %+v", out.Err)
	}
}

// Erro de script não apaga o que veio antes dele: os testes já feitos, o
// console e as variáveis já gravadas continuam no resultado.
func TestErrorPreservesPartialResult(t *testing.T) {
	out := runScript(`
		pm.test('rodou antes', () => {});
		pm.environment.set('gravada', 'sim');
		console.log('visto');
		naoExiste();
		pm.test('não roda', () => {});
	`)
	if out.Err == nil || out.Err.Name != "ReferenceError" || out.Err.Line != 5 {
		t.Fatalf("erro: %+v", out.Err)
	}
	if len(out.Tests) != 1 || len(out.Console) != 1 || len(out.Mutations.Environment) != 1 {
		t.Errorf("parcial: testes=%d console=%d mutações=%d", len(out.Tests), len(out.Console), len(out.Mutations.Environment))
	}
}

// Check valida sem rodar: é o que a importação usa para avisar de script
// quebrado sem executar nada.
func TestCheck(t *testing.T) {
	if e := Check(""); e != nil {
		t.Errorf("vazio: %v", e)
	}
	if e := Check("await pm.sendRequest('x'); return;"); e != nil {
		t.Errorf("await e return no topo são válidos: %v", e)
	}
	e := Check("const a = 1;\nif (a {")
	if e == nil || e.Kind != ErrSyntax || e.Line != 2 {
		t.Errorf("sintaxe: %+v", e)
	}
	if e := Check(strings.Repeat("x", MaxCodeSize+1)); e == nil || !strings.Contains(e.Message, "limite") {
		t.Errorf("script grande demais: %+v", e)
	}
	// Check não executa: um laço infinito só é compilado.
	if e := Check("for (;;) {}"); e != nil {
		t.Errorf("laço: %v", e)
	}
}

// ScriptError.Error é a forma de log.
func TestScriptErrorAsError(t *testing.T) {
	e := &ScriptError{Name: "TypeError", Message: "x", Line: 3, Column: 4}
	if e.Error() != "TypeError: x (linha 3, coluna 4)" {
		t.Errorf("com posição: %s", e.Error())
	}
	e.Line = 0
	if e.Error() != "TypeError: x" {
		t.Errorf("sem posição: %s", e.Error())
	}
}
