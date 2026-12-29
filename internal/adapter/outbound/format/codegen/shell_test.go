package codegen

import (
	"bytes"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// shellTestValues são os textos que todo escritor de aspas de shell tem de
// devolver intactos.
var shellTestValues = []string{
	"",
	"simples",
	"com espaço",
	"'",
	"''",
	`"`,
	`\`,
	`\\"`,
	`a\`,
	`a\\`,
	`"\"`,
	"$HOME ${HOME} $(id) `id`",
	"!x !! !$",
	"%PATH% %X ^ & | < > ( ) %%",
	"linha 1\nlinha 2",
	"tab\taqui",
	"cr\r\nlf",
	"\x01\x1b[31m\x7f",
	"çã ü 😀 汉字",
	"\u202Eoculto\u200B",
	"‘tipográficas’ “duplas” „",
	hostileValue,
}

// TestQuoteBashInRealShell passa cada valor citado pelo bash (e pelo zsh,
// se houver) e confere que o programa recebe exatamente o valor.
func TestQuoteBashInRealShell(t *testing.T) {
	for _, sh := range []string{"bash", "zsh"} {
		if _, err := exec.LookPath(sh); err != nil {
			t.Logf("%s não está instalado; pulando", sh)
			continue
		}
		var script strings.Builder
		script.WriteString(`printf '%s\0'`)
		for _, v := range shellTestValues {
			q, err := quoteBash(v)
			if err != nil {
				t.Fatalf("quoteBash(%q): %v", v, err)
			}
			script.WriteString(" " + q)
		}
		out, err := exec.Command(sh, "-c", script.String()).Output()
		if err != nil {
			t.Fatalf("%s: %v", sh, err)
		}
		got := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
		if !slices.Equal(got, shellTestValues) {
			for i := range min(len(got), len(shellTestValues)) {
				if got[i] != shellTestValues[i] {
					t.Errorf("%s: recebeu %q, esperava %q", sh, got[i], shellTestValues[i])
				}
			}
			t.Fatalf("%s: %d valores recebidos, %d esperados", sh, len(got), len(shellTestValues))
		}
	}
}

// TestQuoteBashNoInvisibleChar garante que nada de controle ou de
// direção vai cru para o terminal.
func TestQuoteBashNoInvisibleChar(t *testing.T) {
	for _, v := range shellTestValues {
		q, _ := quoteBash(v)
		for _, r := range q {
			if r != '\n' && !isVisible(r) {
				t.Errorf("quoteBash(%q) = %q: tem o caractere invisível %U", v, q, r)
			}
		}
	}
}

func TestQuoteRejectsNullByte(t *testing.T) {
	for name, quote := range map[string]func(string) (string, error){
		"bash": quoteBash, "cmd": quoteCmd, "powershell": quotePowerShell,
	} {
		if _, err := quote("a\x00b"); !errors.Is(err, ErrUnsupported) {
			t.Errorf("%s: erro = %v, esperava ErrUnsupported", name, err)
		}
	}
}

// parseWindowsArgv separa uma linha de comando pela regra do runtime do C da
// Microsoft (a documentada em "Parsing C++ command-line arguments"): aspas
// agrupam; 2n barras antes de uma aspa viram n barras e a aspa delimita;
// 2n+1 barras viram n barras e uma aspa literal; barras sem aspa depois são
// literais; dentro de aspas, `""` é uma aspa literal.
func parseWindowsArgv(line string) []string {
	var args []string
	var cur strings.Builder
	inQuotes, hasArg := false, false
	for i := 0; i < len(line); {
		c := line[i]
		switch {
		case c == '\\':
			n := 0
			for i < len(line) && line[i] == '\\' {
				n++
				i++
			}
			if i < len(line) && line[i] == '"' {
				cur.WriteString(strings.Repeat(`\`, n/2))
				if n%2 == 1 {
					cur.WriteByte('"')
					i++
				}
			} else {
				cur.WriteString(strings.Repeat(`\`, n))
			}
			hasArg = true
			continue
		case c == '"':
			if inQuotes && i+1 < len(line) && line[i+1] == '"' {
				cur.WriteByte('"')
				i += 2
				continue
			}
			inQuotes = !inQuotes
			hasArg = true
		case (c == ' ' || c == '\t') && !inQuotes:
			if hasArg {
				args = append(args, cur.String())
				cur.Reset()
				hasArg = false
			}
		default:
			cur.WriteByte(c)
			hasArg = true
		}
		i++
	}
	if hasArg {
		args = append(args, cur.String())
	}
	return args
}

func TestQuoteArgv(t *testing.T) {
	for _, v := range shellTestValues {
		got := parseWindowsArgv(quoteArgv(v))
		if len(got) != 1 || got[0] != v {
			t.Errorf("quoteArgv(%q) = %q, que o programa lê como %q", v, quoteArgv(v), got)
		}
	}
}

// simulateCmd faz o que o cmd.exe faz com a linha antes de passá-la ao
// programa, para a forma que quoteCmd produz (sem modo de aspas do cmd): `^`
// escapa o caractere seguinte e, antes de uma quebra de linha, a engole e
// escapa o caractere da linha seguinte. Um caractere especial sem `^` é erro:
// o cmd o interpretaria (redirecionamento, encadeamento, variável).
func simulateCmd(t *testing.T, line string) string {
	t.Helper()
	var b strings.Builder
	for i := 0; i < len(line); i++ {
		c := line[i]
		if c == '^' {
			i++
			if i < len(line) && line[i] == '\n' {
				i++
			}
			if i < len(line) {
				b.WriteByte(line[i])
			}
			continue
		}
		if strings.IndexByte("&|<>()\"%!\n", c) >= 0 {
			t.Fatalf("o cmd interpretaria o %q sem escape em %q", c, line)
		}
		b.WriteByte(c)
	}
	return b.String()
}

func TestQuoteCmd(t *testing.T) {
	for _, v := range shellTestValues {
		q, err := quoteCmd(v)
		if strings.ContainsAny(v, "\r\x01") {
			if !errors.Is(err, ErrUnsupported) {
				t.Errorf("quoteCmd(%q): erro = %v, esperava ErrUnsupported", v, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("quoteCmd(%q): %v", v, err)
		}
		got := parseWindowsArgv(simulateCmd(t, q))
		if len(got) != 1 || got[0] != v {
			t.Errorf("quoteCmd(%q) = %q, que chega ao programa como %q", v, q, got)
		}
	}
	// O `%` seguido de letra ganha um `^` depois, para não ser lido como o
	// começo de uma variável.
	q, _ := quoteCmd("%PATH%")
	if strings.Contains(q, "%P") {
		t.Errorf("quoteCmd(%%PATH%%) = %q: o cmd expandiria a variável", q)
	}
}

// parsePowerShellLiteral lê um literal de string do PowerShell, simples ou duplo, pelas
// regras da linguagem (about_Quoting_Rules e about_Special_Characters).
func parsePowerShellLiteral(t *testing.T, lit string) string {
	t.Helper()
	r := []rune(lit)
	isSingle := func(c rune) bool { return strings.ContainsRune("'‘’‚‛", c) }
	isDouble := func(c rune) bool { return strings.ContainsRune("\"“”„", c) }
	var b strings.Builder
	switch {
	case isSingle(r[0]):
		for i := 1; i < len(r); i++ {
			if isSingle(r[i]) {
				if i+1 < len(r) && isSingle(r[i+1]) {
					b.WriteRune(r[i])
					i++
					continue
				}
				if i != len(r)-1 {
					t.Fatalf("o literal %q termina antes do fim", lit)
				}
				return b.String()
			}
			b.WriteRune(r[i])
		}
	case isDouble(r[0]):
		escapes := map[rune]string{'n': "\n", 'r': "\r", 't': "\t", '0': "\x00", 'a': "\a", 'b': "\b", 'e': "\x1b", 'f': "\f", 'v': "\v"}
		for i := 1; i < len(r); i++ {
			switch {
			case r[i] == '`':
				i++
				if r[i] == 'u' && r[i+1] == '{' {
					end := i + 2
					for r[end] != '}' {
						end++
					}
					var v rune
					for _, d := range r[i+2 : end] {
						v = v*16 + rune(strings.IndexRune("0123456789ABCDEF", d))
					}
					b.WriteRune(v)
					i = end
				} else if e, ok := escapes[r[i]]; ok {
					b.WriteString(e)
				} else {
					b.WriteRune(r[i])
				}
			case r[i] == '$':
				t.Fatalf("o literal %q tem um $ sem escape", lit)
			case isDouble(r[i]):
				if i != len(r)-1 {
					t.Fatalf("o literal %q termina antes do fim", lit)
				}
				return b.String()
			default:
				b.WriteRune(r[i])
			}
		}
	}
	t.Fatalf("o literal %q não fecha", lit)
	return ""
}

func TestQuotePowerShell(t *testing.T) {
	for _, v := range shellTestValues {
		q, err := quotePowerShell(v)
		if err != nil {
			t.Fatalf("quotePowerShell(%q): %v", v, err)
		}
		if got := parsePowerShellLiteral(t, q); got != v {
			t.Errorf("quotePowerShell(%q) = %q, lido como %q", v, q, got)
		}
		for _, r := range q {
			if r != '\n' && !isVisible(r) {
				t.Errorf("quotePowerShell(%q) = %q: tem o caractere invisível %U", v, q, r)
			}
		}
	}
}

func TestSelectShell(t *testing.T) {
	for _, name := range []string{"", ShellBash, ShellCmd, ShellPowerShell} {
		if _, err := selectShell(name); err != nil {
			t.Errorf("selectShell(%q): %v", name, err)
		}
	}
	if _, err := Generate("curl", Request{URL: "http://x"}, Options{Shell: "fish"}); err == nil {
		t.Error("um shell desconhecido deveria dar erro")
	}
}

// TestCommandInBashArrivesIntact roda o comando de cada alvo de terminal no
// bash, com o programa trocado por um printf, e confere que cada argumento
// chega como uma palavra só — uma aspa mal fechada partiria um valor em dois
// ou juntaria duas opções.
func TestCommandInBashArrivesIntact(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash não está instalado")
	}
	c := findCase(t, "raw-hostil")
	out, err := Generate("curl", c.req, c.opts)
	if err != nil {
		t.Fatal(err)
	}
	script := "printf '%s\\0'" + strings.TrimPrefix(out, "curl")
	got, err := exec.Command("bash", "-c", script).Output()
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Split(strings.TrimSuffix(string(got), "\x00"), "\x00")
	want := []string{
		"--request", "PUT", c.req.URL,
		"--header", "X-Hostil: " + c.req.Headers[0].Value,
		"--header", "Content-Type: text/plain",
		"--data-raw", c.req.Body.Raw,
	}
	if !slices.Equal(args, want) {
		t.Errorf("argumentos = %q\nesperado   = %q", args, want)
	}
	if !bytes.Contains([]byte(out), []byte(`\xE2\x80\xAE`)) {
		t.Error("o caractere de direção deveria sair escapado")
	}
}

// FuzzQuote confere, para qualquer texto, que as citações do cmd (com a
// camada do runtime do C por baixo) e do PowerShell devolvem o texto intacto
// pelos simuladores acima. O bash é conferido no shell de verdade, em
// TestQuoteBashInRealShell.
func FuzzQuote(f *testing.F) {
	for _, v := range shellTestValues {
		f.Add(v)
	}
	f.Fuzz(func(t *testing.T, v string) {
		if !utf8.ValidString(v) || strings.IndexByte(v, 0) >= 0 {
			return // prepare recusa antes de chegar aqui
		}
		if got := parseWindowsArgv(quoteArgv(v)); len(got) != 1 || got[0] != v {
			t.Fatalf("quoteArgv(%q) lido como %q", v, got)
		}
		if q, err := quoteCmd(v); err == nil {
			if got := parseWindowsArgv(simulateCmd(t, q)); len(got) != 1 || got[0] != v {
				t.Fatalf("quoteCmd(%q) = %q chega como %q", v, q, got)
			}
		}
		q, err := quotePowerShell(v)
		if err != nil {
			t.Fatal(err)
		}
		if got := parsePowerShellLiteral(t, q); got != v {
			t.Fatalf("quotePowerShell(%q) = %q, lido como %q", v, q, got)
		}
	})
}
