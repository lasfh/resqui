package codegen

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// shell sabe escrever um comando para um interpretador de comandos: como citar
// um argumento, como emendar uma linha na seguinte e como se chama o programa.
//
// Os três shells discordam em tudo o que importa — no bash a aspa simples
// protege tudo, no cmd quem separa os argumentos é o próprio programa e o `^`
// é o escape, no PowerShell a aspa simples se escapa dobrando —, e um único
// escritor de aspas acertaria um e erraria os outros dois. Por isso cada um tem
// o seu.
type shell struct {
	name string
	// lineCont é o que fecha uma linha que continua na seguinte.
	lineCont string
	// exe acrescenta ao nome do programa o que o shell precisa para achá-lo:
	// no PowerShell 5.1, `curl` é um apelido do Invoke-WebRequest, e só
	// `curl.exe` chama o programa de verdade.
	exe string
	// quote devolve o argumento pronto para entrar na linha de comando.
	quote func(string) (string, error)
}

// selectShell devolve o shell pedido em Options.Shell.
func selectShell(name string) (shell, error) {
	switch name {
	case "", ShellBash:
		return shell{name: ShellBash, lineCont: ` \`, quote: quoteBash}, nil
	case ShellCmd:
		return shell{name: ShellCmd, lineCont: ` ^`, exe: ".exe", quote: quoteCmd}, nil
	case ShellPowerShell:
		return shell{name: ShellPowerShell, lineCont: " `", exe: ".exe", quote: quotePowerShell}, nil
	}
	return shell{}, i18n.Errorf("gerar código: shell desconhecido: %q", truncate(name, 40))
}

// errNullByte é o caso que nenhum shell resolve: o byte nulo termina o argumento
// na passagem do shell para o programa, então ele não tem como chegar lá.
var errNullByte = i18n.Errorf("%w: um valor tem o caractere nulo, que não passa por linha de comando", ErrUnsupported)

// isSafeWord diz se s pode ir sem aspas em qualquer um dos três shells.
// A lista é curta de propósito: só o que nenhum deles trata de modo especial.
func isSafeWord(s string) bool {
	if s == "" || s[0] == '-' {
		return false
	}
	for i := range len(s) {
		c := s[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			c == '_' || c == '-' || c == '.' || c == '/' || c == ':'
		if !ok {
			return false
		}
	}
	return true
}

// quoteIfNeeded cita s só quando ele não é uma palavra segura — para o
// método e para números, que ficam mais legíveis sem aspas.
func (sh shell) quoteIfNeeded(s string) (string, error) {
	if isSafeWord(s) {
		return s, nil
	}
	return sh.quote(s)
}

// quoteBash cita para sh, bash e zsh. Aspas simples protegem tudo — cifrão,
// crase, barra, `!` —, menos a própria aspa, que se escreve fechando a
// citação, escapando a aspa e reabrindo. A quebra de linha fica como está
// (um corpo JSON em várias linhas continua legível). Tab, retorno de carro e
// os demais caracteres invisíveis vão para `$'...'`, com escapes: colados
// crus num terminal, um tab dispara o autocompletar e um caractere de
// direção do Unicode esconde o que o comando faz de verdade.
func quoteBash(s string) (string, error) {
	if strings.IndexByte(s, 0) >= 0 {
		return "", errNullByte
	}
	if !needsEscape(s, true) {
		return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'", nil
	}
	var b strings.Builder
	b.WriteString("$'")
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\'':
			b.WriteString(`\'`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '!':
			// Dentro de `$'...'` o bash interativo ainda pode tentar a
			// expansão do histórico; em hexadecimal a dúvida some.
			b.WriteString(`\x21`)
		case r == utf8.RuneError && n == 1, !isVisible(r):
			for _, c := range []byte(s[i : i+n]) {
				fmt.Fprintf(&b, `\x%02X`, c)
			}
		default:
			b.WriteString(s[i : i+n])
		}
		i += n
	}
	b.WriteByte('\'')
	return b.String(), nil
}

// needsEscape diz se s tem algum caractere que não deve ir cru: de
// controle (a quebra de linha só conta se allowNewline for falso), invisível
// ou byte que não forma UTF-8.
func needsEscape(s string, allowNewline bool) bool {
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		i += n
		if r == '\n' && allowNewline {
			continue
		}
		if (r == utf8.RuneError && n == 1) || !isVisible(r) {
			return true
		}
	}
	return false
}

// isVisible diz se r pode ir cru para dentro de um literal: tem de ser
// imprimível e não pode ser um dos caracteres de formatação do Unicode (os de
// direção, os de largura zero), que o editor não mostra e que servem para
// disfarçar código.
func isVisible(r rune) bool {
	return r == ' ' || strconv.IsPrint(r)
}

// quoteCmd cita para o cmd.exe do Windows, com a técnica do "Copiar como cURL
// (cmd)" dos navegadores.
//
// São duas camadas. Por baixo, quem separa os argumentos é o programa (pela
// regra do runtime do C da Microsoft): o argumento vai entre aspas, a aspa
// interna vira `\"` e as barras que vêm antes de uma aspa se dobram. Por cima,
// o cmd: escrita como `^"`, a aspa não liga o modo de citação do cmd, e por
// isso todo caractere que ele trataria (`& | < > ( ) ^ % !`) leva um `^` na
// frente. Um `%` seguido de letra ganha também um `^` depois, para o cmd não
// achar que é uma variável. A quebra de linha vira `^` + duas quebras: a
// primeira o `^` engole, a segunda chega ao programa.
func quoteCmd(s string) (string, error) {
	if strings.IndexByte(s, 0) >= 0 {
		return "", errNullByte
	}
	if strings.ContainsFunc(s, func(r rune) bool { return r != '\n' && r != '\t' && (r < 0x20 || r == 0x7f) }) {
		return "", i18n.Errorf("%w: um valor tem retorno de carro ou outro caractere de controle, "+
			"que o cmd não consegue passar; use o bash ou o PowerShell", ErrUnsupported)
	}

	argv := quoteArgv(s)
	var b strings.Builder
	for i := 0; i < len(argv); i++ {
		c := argv[i]
		switch {
		case c == '\n':
			b.WriteString("^\n\n")
		case c >= 0x80 || isSafeInCmd(c):
			b.WriteByte(c)
		default:
			b.WriteByte('^')
			b.WriteByte(c)
			if c == '%' && i+1 < len(argv) && isAlnumOrUnderscore(argv[i+1]) {
				b.WriteByte('^')
			}
		}
	}
	return b.String(), nil
}

// quoteArgv cita um argumento pela regra do runtime do C da Microsoft
// (a de CommandLineToArgvW): barras só são especiais antes de uma aspa.
func quoteArgv(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	backslashes := 0
	for i := range len(s) {
		c := s[i]
		switch c {
		case '\\':
			backslashes++
			continue
		case '"':
			b.WriteString(strings.Repeat(`\`, 2*backslashes+1))
		default:
			b.WriteString(strings.Repeat(`\`, backslashes))
		}
		backslashes = 0
		b.WriteByte(c)
	}
	b.WriteString(strings.Repeat(`\`, 2*backslashes))
	b.WriteByte('"')
	return b.String()
}

// isSafeInCmd diz se o byte passa pelo cmd sem `^`.
func isSafeInCmd(c byte) bool {
	return isAlnumOrUnderscore(c) || strings.IndexByte(" \t-:=+~'/.,?;*`", c) >= 0
}

func isAlnumOrUnderscore(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_'
}

// quotePowerShell cita para o PowerShell. Na aspa simples nada se expande —
// nem `$`, nem crase —, e a única coisa a escapar é a própria aspa, dobrada.
// O PowerShell aceita também as aspas tipográficas (‘ ’ ‚ ‛) como aspa
// simples; elas são dobradas do mesmo jeito, senão fechariam a citação.
//
// A aspa simples não tem escapes, e um tab ou um caractere de direção iriam
// crus e invisíveis; nesses casos o valor vai em aspa dupla, onde a crase é o
// escape (crase e t é o tab; crase, u e o código entre chaves, um caractere
// qualquer) e onde `$`, crase e as aspas duplas, inclusive as tipográficas
// (“ ” „), levam crase na frente para não serem lidos como variável, escape
// ou fim da citação.
//
// A passagem para o programa é com o PowerShell: desde a 7.3 ele cita cada
// argumento pela regra do runtime do C, inclusive as aspas duplas internas.
func quotePowerShell(s string) (string, error) {
	if strings.IndexByte(s, 0) >= 0 {
		return "", errNullByte
	}
	var b strings.Builder
	if !needsEscape(s, true) {
		b.WriteByte('\'')
		for _, r := range s {
			switch r {
			case '\'', '\u2018', '\u2019', '\u201A', '\u201B':
				b.WriteRune(r)
			}
			b.WriteRune(r)
		}
		b.WriteByte('\'')
		return b.String(), nil
	}
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '`' || r == '$' || r == '"' || r == '\u201C' || r == '\u201D' || r == '\u201E':
			b.WriteByte('`')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString("`n")
		case r == '\r':
			b.WriteString("`r")
		case r == '\t':
			b.WriteString("`t")
		case !isVisible(r):
			fmt.Fprintf(&b, "`u{%X}", r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String(), nil
}

// commandBuilder monta um comando de terminal em várias linhas: a primeira com o
// programa, as seguintes recuadas, cada uma com uma opção e o seu argumento.
type commandBuilder struct {
	sh    shell
	lines [][]string
	err   error
}

func newCommand(sh shell, program string) *commandBuilder {
	return &commandBuilder{sh: sh, lines: [][]string{{program + sh.exe}}}
}

// raw acrescenta palavras já prontas (opções) à linha atual.
func (c *commandBuilder) raw(words ...string) {
	last := len(c.lines) - 1
	c.lines[last] = append(c.lines[last], words...)
}

// arg acrescenta à linha atual um valor citado.
func (c *commandBuilder) arg(value string) {
	c.raw(c.quoted(value))
}

// argIfNeeded acrescenta um valor, citado só se preciso.
func (c *commandBuilder) argIfNeeded(value string) {
	if c.err != nil {
		return
	}
	v, err := c.sh.quoteIfNeeded(value)
	if err != nil {
		c.err = err
		return
	}
	c.raw(v)
}

func (c *commandBuilder) quoted(value string) string {
	if c.err != nil {
		return ""
	}
	v, err := c.sh.quote(value)
	if err != nil {
		c.err = err
	}
	return v
}

// line começa uma linha nova com a opção e, se houver, o valor citado.
func (c *commandBuilder) line(flag string, values ...string) {
	c.lines = append(c.lines, []string{flag})
	for _, v := range values {
		c.arg(v)
	}
}

func (c *commandBuilder) String() (string, error) {
	if c.err != nil {
		return "", c.err
	}
	var b strings.Builder
	for i, l := range c.lines {
		if i > 0 {
			b.WriteString(c.sh.lineCont)
			b.WriteString("\n  ")
		}
		b.WriteString(strings.Join(l, " "))
	}
	b.WriteByte('\n')
	return b.String(), nil
}
