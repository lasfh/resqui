package codegen

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Os escritores de literais de string, um por linguagem. Todos seguem a mesma
// política: o texto imprimível vai como está (inclusive acentos e emojis, que
// todas estas linguagens aceitam no fonte em UTF-8), e o resto — controles,
// caracteres invisíveis do Unicode, a aspa e a barra — vai escapado na forma
// que a linguagem garante. Cada função documenta a armadilha da sua linguagem.
//
// O texto que chega aqui é sempre UTF-8 válido: prepare recusa o que não é.

// quoteFor escolhe a aspa de um literal de JavaScript ou de Python: a dupla
// e, quando o texto tem aspas duplas e não tem simples (um JSON, quase
// sempre), a simples — o literal fica legível sem um `\"` a cada chave. A
// escolha é feita sobre o texto inteiro, para um corpo quebrado em linhas não
// alternar de aspa de uma linha para outra.
func quoteFor(all string) byte {
	if strings.Contains(all, `"`) && !strings.Contains(all, "'") {
		return '\''
	}
	return '"'
}

// jsString escreve um literal de JavaScript, com a aspa de quoteFor.
func jsString(s string) string { return jsWithQuote(quoteFor(s))(s) }

// jsWithQuote devolve o escritor de literais de JavaScript com a aspa dada.
func jsWithQuote(quote byte) func(string) string {
	return func(s string) string { return jsLiteral(s, quote) }
}

func jsLiteral(s string, quote byte) string {
	var b strings.Builder
	b.WriteByte(quote)
	for _, r := range s {
		switch {
		case r == rune(quote) || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\u2028' || r == '\u2029':
			// Válidos em string desde o ES2019, mas terminam a linha em
			// motores antigos e em quem lê.
			fmt.Fprintf(&b, `\u%04X`, r)
		case !isVisible(r):
			fmt.Fprintf(&b, `\u{%X}`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte(quote)
	return b.String()
}

// jsHeaderValue escreve o valor de um header para o JavaScript.
//
// O fetch e o http do Node tratam o valor de um header como uma sequência de
// bytes escrita em Latin-1: cada caractere vira um byte, e um caractere acima
// de U+00FF é erro. O Resqui manda o valor em UTF-8; para o código gerado
// mandar os mesmos bytes, cada byte do UTF-8 de um caractere fora do ASCII vai
// como `\xHH`. Fica menos legível que o texto, mas um "São Paulo" escrito como
// está chegaria ao servidor como "S\xE3o Paulo", ou nem sairia.
func jsHeaderValue(s string) string {
	if isASCII(s) {
		return jsString(s)
	}
	quote := quoteFor(s)
	var b strings.Builder
	b.WriteByte(quote)
	for _, r := range s {
		if r < 0x80 {
			// jsLiteral de um caractere só, sem as aspas.
			lit := jsLiteral(string(r), quote)
			b.WriteString(lit[1 : len(lit)-1])
			continue
		}
		for _, c := range []byte(string(r)) {
			fmt.Fprintf(&b, `\x%02X`, c)
		}
	}
	b.WriteByte(quote)
	return b.String()
}

// pyHeaderValue escreve o valor de um header para o Requests do Python, que
// codifica um str em Latin-1 (e falha acima de U+00FF): fora do ASCII o valor
// vai em bytes UTF-8, que é o que o Resqui manda, e o Requests aceita bytes
// como estão.
func pyHeaderValue(s string) string {
	if isASCII(s) {
		return pyString(s)
	}
	return pyString(s) + `.encode("utf-8")`
}

// pyString escreve um literal de Python 3, com a aspa de quoteFor.
func pyString(s string) string { return pyWithQuote(quoteFor(s))(s) }

// pyWithQuote devolve o escritor de literais de Python com a aspa dada.
func pyWithQuote(quote byte) func(string) string {
	return func(s string) string { return pyLiteral(s, quote) }
}

func pyLiteral(s string, quote byte) string {
	var b strings.Builder
	b.WriteByte(quote)
	for _, r := range s {
		switch {
		case r == rune(quote) || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x100 && !isVisible(r):
			fmt.Fprintf(&b, `\x%02x`, r)
		case r < 0x10000 && !isVisible(r):
			fmt.Fprintf(&b, `\u%04x`, r)
		case !isVisible(r):
			fmt.Fprintf(&b, `\U%08x`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte(quote)
	return b.String()
}

// goString escreve um literal de Go: strconv.Quote já é a regra da
// linguagem.
func goString(s string) string { return strconv.Quote(s) }

// goText escreve um texto que pode ter várias linhas (um corpo): numa
// string crua (entre crases) quando ela consegue carregá-lo, que é como
// alguém escreveria um JSON à mão; senão, uma concatenação de literais, um
// por linha.
func goText(s string) string {
	if strings.Contains(s, "\n") && canBeRaw(s) {
		return "`" + s + "`"
	}
	return inLines(s, goString, "+", "\t")
}

// canBeRaw diz se s cabe numa string crua de Go: sem crase (que a
// terminaria), sem retorno de carro (que o compilador descarta da string crua)
// e sem caractere invisível (que ninguém veria no fonte).
func canBeRaw(s string) bool {
	for _, r := range s {
		if r == '`' || r == '\r' || (r != '\n' && r != '\t' && !isVisible(r)) {
			return false
		}
	}
	return true
}

// javaString escreve um literal de Java.
//
// A armadilha do Java é que `\uXXXX` é traduzido ANTES da análise do código:
// `"\u000a"` vira uma quebra de linha de verdade no meio da string e o
// arquivo não compila, e o escape da aspa dupla (u0022) fecha a aspa. Por
// isso os controles saem em octal (`\001`, sempre com três dígitos para o
// seguinte não ser engolido) e `\u` só aparece para os invisíveis acima do
// ASCII, que não são nem aspa nem barra nem quebra.
func javaString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x80 && !isVisible(r):
			fmt.Fprintf(&b, `\%03o`, r)
		case !isVisible(r):
			writeUTF16(&b, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// csString escreve um literal comum de C#. O `\x` do C# aceita de um a quatro
// dígitos e engoliria o caractere seguinte se ele fosse hexadecimal; por isso
// todo escape numérico sai como `\u` de quatro dígitos.
func csString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case !isVisible(r):
			writeUTF16(&b, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// writeUTF16 escreve r como `\uXXXX`, em par de substitutos quando ele
// passa do plano básico — a forma que Java e C# entendem.
func writeUTF16(b *strings.Builder, r rune) {
	if r < 0x10000 {
		fmt.Fprintf(b, `\u%04X`, r)
		return
	}
	r -= 0x10000
	fmt.Fprintf(b, `\u%04X\u%04X`, 0xD800+(r>>10), 0xDC00+(r&0x3FF))
}

// phpText escreve um texto que pode ter várias linhas (um corpo). Na aspa
// simples a quebra de linha vai crua, e o literal fica com a cara do texto;
// só quando é preciso a aspa dupla (por um controle) o texto é quebrado numa
// concatenação, uma linha por literal — e aí cada linha vai na aspa dupla,
// com o `\n` escrito, para nenhum literal atravessar a quebra.
func phpText(s, indent string) string {
	if !needsEscape(s, true) {
		return phpString(s)
	}
	return inLines(s, phpDoubleQuoted, ".", indent)
}

// phpString escreve um literal de PHP. Na aspa simples só `\\` e `\'` são
// escapes, e nada se expande; é a forma preferida. Quando o texto tem um
// controle (que a aspa simples não sabe escrever), vai na aspa dupla.
func phpString(s string) string {
	if !needsEscape(s, true) {
		r := strings.NewReplacer(`\`, `\\`, `'`, `\'`)
		return "'" + r.Replace(s) + "'"
	}
	return phpDoubleQuoted(s)
}

// phpDoubleQuoted escreve um literal de PHP na aspa dupla, onde o `$` precisa de
// escape para não virar interpolação de variável.
func phpDoubleQuoted(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == '"' || r == '\\' || r == '$':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case !isVisible(r):
			// A string do PHP é de bytes: `\xHH` em cada byte do UTF-8.
			for _, c := range []byte(s[i : i+n]) {
				fmt.Fprintf(&b, `\x%02X`, c)
			}
		default:
			b.WriteRune(r)
		}
		i += n
	}
	b.WriteByte('"')
	return b.String()
}

// inLines escreve um texto de várias linhas como uma concatenação de
// literais, um por linha, para que um corpo JSON continue legível no código
// gerado. op é o operador de concatenação da linguagem (`+`, `.`; vazio para
// a justaposição do Python, dentro de parênteses) e indent é o que vem antes de
// cada linha a partir da segunda. Texto de uma linha sai num literal só.
func inLines(s string, literal func(string) string, op, indent string) string {
	parts := strings.SplitAfter(s, "\n")
	if parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	if len(parts) <= 1 {
		return literal(s)
	}
	var b strings.Builder
	for i, part := range parts {
		if i > 0 {
			if op != "" {
				b.WriteString(" " + op)
			}
			b.WriteString("\n" + indent)
		}
		b.WriteString(literal(part))
	}
	return b.String()
}
