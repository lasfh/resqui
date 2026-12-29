package codegen

import (
	"encoding/hex"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// literalTestValues são os textos que todo escritor de literais tem de
// preservar. Além dos de shell, os que pegam as armadilhas de cada linguagem:
// `\u000a` escrito como texto (que o Java traduziria antes de compilar), um
// nulo seguido de dígito (que um escape octal curto engoliria), `\x` seguido
// de letra hexadecimal (o \x do C# é guloso), o separador de linha do
// JavaScript, `{$` (interpolação do PHP) e caracteres fora do plano básico.
var literalTestValues = append(append([]string(nil), shellTestValues...),
	"\\u000a \\u"+"0022 \\\\u0041",
	"\x00"+"1\x001x",
	"\x1bA \x01F",
	"sep\u2028arador\u2029",
	"{$x} ${y} #{z}",
	"\U0001F600\U0001D11E",
	"\u00A0nbsp \u00ADsoft",
)

// TestGoStringValidInCompiler confere goString e goText pelo analisador do
// próprio Go: o literal (ou a concatenação) é avaliado e tem de dar o valor.
func TestGoStringValidInCompiler(t *testing.T) {
	for _, v := range literalTestValues {
		for name, lit := range map[string]string{"goString": goString(v), "goText": goText(v)} {
			expr, err := parser.ParseExpr(lit)
			if err != nil {
				t.Fatalf("%s(%q) = %s: não é Go válido: %v", name, v, lit, err)
			}
			if got := evalConcat(t, expr); got != v {
				t.Errorf("%s(%q) = %s, que vale %q", name, v, lit, got)
			}
		}
	}
}

func evalConcat(t *testing.T, e ast.Expr) string {
	t.Helper()
	switch e := e.(type) {
	case *ast.BasicLit:
		s, err := strconv.Unquote(e.Value)
		if err != nil {
			t.Fatal(err)
		}
		return s
	case *ast.BinaryExpr:
		if e.Op != token.ADD {
			t.Fatalf("operador inesperado %s", e.Op)
		}
		return evalConcat(t, e.X) + evalConcat(t, e.Y)
	}
	t.Fatalf("expressão inesperada %T", e)
	return ""
}

// runTool executa um programa e devolve a saída, ou pula o teste se o
// interpretador não está instalado.
func runTool(t *testing.T, program string, args ...string) []byte {
	t.Helper()
	if _, err := exec.LookPath(program); err != nil {
		t.Skipf("%s não está instalado", program)
	}
	cmd := exec.Command(program, args...)
	cmd.Dir = t.TempDir()
	out, err := cmd.Output()
	if err != nil {
		var stderr string
		if e, ok := err.(*exec.ExitError); ok {
			stderr = string(e.Stderr)
		}
		t.Fatalf("%s: %v\n%s", program, err, stderr)
	}
	return out
}

// assertJSONSlice compara a lista JSON que o interpretador escreveu com os
// valores esperados.
func assertJSONSlice(t *testing.T, out []byte, want []string) {
	t.Helper()
	var got []string
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("saída do interpretador não é JSON: %v\n%s", err, out)
	}
	if len(got) != len(want) {
		t.Fatalf("%d valores, esperava %d", len(got), len(want))
	}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("valor %d: obtido %q, esperado %q", i, got[i], want[i])
		}
	}
}

// literalsInLines devolve, para cada valor, o literal simples e a
// concatenação por linhas — os dois formatos que os geradores usam.
func literalsInLines(lit func(string) string, op, indent string, byValue func(string) func(string) string) ([]string, []string) {
	var lits, want []string
	for _, v := range literalTestValues {
		lits = append(lits, lit(v))
		want = append(want, v)
		f := lit
		if byValue != nil {
			f = byValue(v)
		}
		lits = append(lits, inLines(v, f, op, indent))
		want = append(want, v)
	}
	return lits, want
}

func TestJSStringInNode(t *testing.T) {
	lits, want := literalsInLines(jsString, "+", "  ", func(v string) func(string) string { return jsWithQuote(quoteFor(v)) })
	program := "process.stdout.write(JSON.stringify([\n" + strings.Join(lits, ",\n") + "\n]));"
	assertJSONSlice(t, runTool(t, "node", "-e", program), want)
}

func TestPyStringInPython(t *testing.T) {
	lits, want := literalsInLines(pyString, "", "    ", func(v string) func(string) string { return pyWithQuote(quoteFor(v)) })
	for i, l := range lits {
		lits[i] = "(" + l + ")"
	}
	program := "import json, sys\nsys.stdout.write(json.dumps([\n" + strings.Join(lits, ",\n") + "\n]))"
	assertJSONSlice(t, runTool(t, "python3", "-I", "-c", program), want)
}

// TestJavaStringInJava compila e roda um programa Java com os literais (o
// lançador de arquivo único do Java 11+). Os valores saem em hexadecimal do
// UTF-8, para a codificação do terminal não atrapalhar.
func TestJavaStringInJava(t *testing.T) {
	if testing.Short() {
		t.Skip("compila Java")
	}
	if _, err := exec.LookPath("java"); err != nil {
		t.Skip("java não está instalado")
	}
	lits, want := literalsInLines(javaString, "+", "    ", nil)
	var b strings.Builder
	b.WriteString("public class Literais {\n  public static void main(String[] a) throws Exception {\n    String[] v = {\n")
	b.WriteString(strings.Join(lits, ",\n"))
	b.WriteString("\n    };\n    for (String s : v) {\n      StringBuilder h = new StringBuilder();\n")
	b.WriteString("      for (byte x : s.getBytes(java.nio.charset.StandardCharsets.UTF_8)) h.append(String.format(\"%02x\", x));\n")
	b.WriteString("      System.out.println(h);\n    }\n  }\n}\n")
	dir := t.TempDir()
	file := filepath.Join(dir, "Literais.java")
	if err := os.WriteFile(file, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("java", file)
	out, err := cmd.Output()
	if err != nil {
		var stderr string
		if e, ok := err.(*exec.ExitError); ok {
			stderr = string(e.Stderr)
		}
		if strings.Contains(stderr, "Unable to locate a Java Runtime") {
			t.Skip("java não está instalado")
		}
		t.Fatalf("java: %v\n%s", err, stderr)
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines) != len(want) {
		t.Fatalf("%d valores, esperava %d", len(lines), len(want))
	}
	for i, l := range lines {
		got, _ := hex.DecodeString(l)
		if string(got) != want[i] {
			t.Errorf("valor %d: obtido %q, esperado %q (literal %s)", i, got, want[i], lits[i])
		}
	}
}

// TestJavaStringNoDangerousUnicodeEscape garante a regra que o compilador do
// Java não perdoa: nenhum `\u` que vire quebra, aspa ou barra.
func TestJavaStringNoDangerousUnicodeEscape(t *testing.T) {
	for _, v := range literalTestValues {
		lit := javaString(v)
		for _, code := range []string{"000a", "000A", "000d", "000D", "0022", "005c", "005C"} {
			bad := `\u` + code
			// Só conta o `\u` precedido de um número par de barras.
			for i := strings.Index(lit, bad); i >= 0; {
				backslashes := 0
				for j := i - 1; j >= 0 && lit[j] == '\\'; j-- {
					backslashes++
				}
				if backslashes%2 == 0 {
					t.Errorf("javaString(%q) = %s tem %s", v, lit, bad)
				}
				next := strings.Index(lit[i+1:], bad)
				if next < 0 {
					break
				}
				i += 1 + next
			}
		}
	}
}

// parseCSharpLiteral lê um literal comum de C# pela especificação da linguagem
// (simple-escape-sequence e unicode-escape-sequence).
func parseCSharpLiteral(t *testing.T, lit string) string {
	t.Helper()
	if len(lit) < 2 || lit[0] != '"' || lit[len(lit)-1] != '"' {
		t.Fatalf("literal %q sem aspas", lit)
	}
	simple := map[byte]string{'\'': "'", '"': `"`, '\\': `\`, '0': "\x00", 'a': "\a", 'b': "\b", 'f': "\f", 'n': "\n", 'r': "\r", 't': "\t", 'v': "\v"}
	var u16 []uint16
	body := lit[1 : len(lit)-1]
	for i := 0; i < len(body); {
		c := body[i]
		switch {
		case c == '"' || c == '\n' || c == '\r':
			t.Fatalf("literal %q tem %q sem escape", lit, c)
		case c == '\\' && body[i+1] == 'u':
			v, err := strconv.ParseUint(body[i+2:i+6], 16, 16)
			if err != nil {
				t.Fatal(err)
			}
			u16 = append(u16, uint16(v))
			i += 6
			continue
		case c == '\\':
			e, ok := simple[body[i+1]]
			if !ok {
				t.Fatalf("escape desconhecido em %q", lit)
			}
			for _, r := range e {
				u16 = append(u16, uint16(r))
			}
			i += 2
			continue
		}
		r, n := utf8.DecodeRuneInString(body[i:])
		if r >= 0x10000 {
			r -= 0x10000
			u16 = append(u16, uint16(0xD800+(r>>10)), uint16(0xDC00+(r&0x3FF)))
		} else {
			u16 = append(u16, uint16(r))
		}
		i += n
	}
	return decodeUTF16(u16)
}

func decodeUTF16(u []uint16) string {
	var b strings.Builder
	for i := 0; i < len(u); i++ {
		r := rune(u[i])
		if r >= 0xD800 && r < 0xDC00 && i+1 < len(u) {
			r = 0x10000 + (r-0xD800)<<10 + (rune(u[i+1]) - 0xDC00)
			i++
		}
		b.WriteRune(r)
	}
	return b.String()
}

func TestCSString(t *testing.T) {
	for _, v := range literalTestValues {
		if got := parseCSharpLiteral(t, csString(v)); got != v {
			t.Errorf("csString(%q) = %s, lido como %q", v, csString(v), got)
		}
	}
}

// parsePHPLiteral lê um literal de PHP pela documentação da linguagem: na aspa simples
// só `\\` e `\'`; na dupla, os escapes de controle, `\$`, `\"`, `\\` e `\xHH`,
// e um `$` sem escape seria interpolação.
func parsePHPLiteral(t *testing.T, lit string) string {
	t.Helper()
	quote := lit[0]
	if (quote != '\'' && quote != '"') || lit[len(lit)-1] != quote {
		t.Fatalf("literal %q sem aspas", lit)
	}
	body := lit[1 : len(lit)-1]
	var b strings.Builder
	for i := 0; i < len(body); i++ {
		c := body[i]
		if c == quote {
			t.Fatalf("literal %q fecha antes do fim", lit)
		}
		if quote == '"' && c == '$' {
			t.Fatalf("literal %q tem $ sem escape", lit)
		}
		if c != '\\' || i+1 == len(body) {
			b.WriteByte(c)
			continue
		}
		p := body[i+1]
		if quote == '\'' {
			if p == '\\' || p == '\'' {
				b.WriteByte(p)
				i++
			} else {
				b.WriteByte(c)
			}
			continue
		}
		escapes := map[byte]byte{'n': '\n', 'r': '\r', 't': '\t', 'v': '\v', 'e': 0x1b, 'f': '\f', '\\': '\\', '$': '$', '"': '"'}
		if e, ok := escapes[p]; ok {
			b.WriteByte(e)
			i++
			continue
		}
		if p == 'x' {
			v, err := strconv.ParseUint(body[i+2:i+4], 16, 8)
			if err != nil {
				t.Fatal(err)
			}
			b.WriteByte(byte(v))
			i += 3
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

func TestPHPString(t *testing.T) {
	for _, v := range literalTestValues {
		if got := parsePHPLiteral(t, phpString(v)); got != v {
			t.Errorf("phpString(%q) = %s, lido como %q", v, phpString(v), got)
		}
	}
}

// TestLiteralsNoInvisibleChar garante que nenhum literal leva cru um
// caractere que o editor não mostra (a quebra de linha só na aspa simples do
// PHP e na string crua do Go, onde ela é o texto; o tab só no Go, como recuo
// ou dentro da string crua).
func TestLiteralsNoInvisibleChar(t *testing.T) {
	writers := map[string]func(string) string{
		"js": jsString, "py": pyString, "go": goString, "goText": goText,
		"java": javaString, "cs": csString, "php": phpString,
	}
	for name, write := range writers {
		for _, v := range literalTestValues {
			for _, r := range write(v) {
				// No Go, o tab é o recuo das linhas da concatenação.
				if r != '\n' && !(name == "goText" && r == '\t') && !isVisible(r) {
					t.Errorf("%s(%q) tem o caractere invisível %U", name, v, r)
				}
			}
		}
	}
}
