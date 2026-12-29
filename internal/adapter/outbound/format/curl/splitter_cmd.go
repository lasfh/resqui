package curl

import (
	"encoding/json"
	"strings"
)

// Dialeto do cmd.exe e releitura de aspas para Windows. Desfaz as duas etapas
// (cmd: `^`, `&`, `|`, aspas; runtime de C: `\"` e `""`) usadas pelo "Copiar
// como cURL (cmd)" dos navegadores. Por ser aproximado, emite aviso ao usuário.

// cmdChar é um caractere do comando depois de passar pelo cmd.exe.
type cmdChar struct {
	c byte
	// literal marca o caractere que já é dado: nem aspa, nem separador.
	literal bool
	// escaped marca o caractere que veio depois de um `^`.
	escaped bool
}

// scanCmd lê o texto com as regras do cmd.exe e do runtime de C.
func (s *splitter) scanCmd() error {
	items := s.cmdPhase()
	s.argsPhase(items)
	return nil
}

// cmdPhase aplica o que o cmd.exe faria: tira os `^`, emenda as linhas, corta o
// comando no primeiro `&` ou `|` e troca `%NOME%` por `{{NOME}}`.
func (s *splitter) cmdPhase() []cmdChar {
	src := s.src
	items := make([]cmdChar, 0, len(src))
	inQuotes := false // o modo de aspas do cmd, que não é o do runtime de C

	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == '^' && !inQuotes:
			if n := continuationLenAt(src, i+1); n > 0 {
				i += 1 + n
				// O `^` do fim da linha escapa também o primeiro caractere da
				// linha seguinte. É assim que os navegadores escrevem uma
				// quebra de linha dentro de um valor: `^`, quebra, quebra.
				if m := newlineLenAt(src, i); m > 0 {
					items = append(items, cmdChar{c: '\n', literal: true})
					i += m
				}
				continue
			}
			i++
			if i < len(src) {
				items = append(items, cmdChar{c: src[i], escaped: true})
				i++
			}

		case c == '"':
			inQuotes = !inQuotes
			items = append(items, cmdChar{c: c})
			i++

		case newlineLenAt(src, i) > 0:
			// Fim da linha sem emenda: o cmd esquece as aspas que ficaram
			// abertas. Quem decide se a quebra separa argumentos é a fase
			// seguinte, que sabe se está dentro de aspas.
			inQuotes = false
			items = append(items, cmdChar{c: '\n'})
			i += newlineLenAt(src, i)

		case !inQuotes && (c == '&' || c == '|'):
			glued := c == '&' && i > 0 && i+1 < len(src) &&
				!isSpace(src[i-1]) && !isSpace(src[i+1]) && src[i+1] != '&' && src[i-1] != '&'
			if !glued {
				s.rest = src[i:]
				return items
			}
			// Como no POSIX: um `&` colado é a query de uma URL sem aspas.
			s.hasBareAmpersand = true
			items = append(items, cmdChar{c: c})
			i++

		case !inQuotes && (c == '>' || c == '<'):
			// Redirecionamento: daqui em diante é destino da saída.
			return items

		case c == '`' && s.backticksEscape && i+1 < len(src) && (src[i+1] == '`' || src[i+1] == '$'):
			items = append(items, cmdChar{c: src[i+1], literal: true})
			i += 2

		case c == '%':
			if name, n := cmdVar(src[i:]); n > 0 {
				s.recordVar(name)
				for _, b := range []byte("{{" + name + "}}") {
					items = append(items, cmdChar{c: b, literal: true})
				}
				i += n
				continue
			}
			items = append(items, cmdChar{c: c})
			i++

		default:
			items = append(items, cmdChar{c: c})
			i++
		}
	}
	return items
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

// cmdVar reconhece `%NOME%` no começo de str e devolve o nome e o tamanho
// do trecho. O cuidado é não confundir com uma URL codificada: `%E2%80%99` tem
// a mesma cara de uma variável chamada E2, e trocá-la corromperia o endereço.
// Por isso o trecho só conta como variável quando o que vem depois do segundo
// `%` não é o começo de outro código `%XX`.
func cmdVar(str string) (string, int) {
	n := varNameLen(str[1:])
	if n == 0 || 1+n >= len(str) || str[1+n] != '%' {
		return "", 0
	}
	after := str[2+n:]
	if len(after) >= 2 {
		_, h1 := digitValue(after[0])
		_, h2 := digitValue(after[1])
		if h1 && h2 {
			return "", 0
		}
	}
	return str[1 : 1+n], n + 2
}

// argsPhase separa os argumentos como o runtime de C do Windows.
func (s *splitter) argsPhase(items []cmdChar) {
	reduce := hasDoubledBackslashes(items, s.backticksEscape)
	inQuotes := false

	isQuote := func(k int) bool { return k < len(items) && !items[k].literal && items[k].c == '"' }

	for k := 0; k < len(items); {
		it := items[k]
		if it.literal {
			// Uma quebra de linha escapada só é dado quando há um valor em
			// andamento; solta entre dois argumentos, é só uma linha em branco.
			if it.c != '\n' || inQuotes || s.open {
				s.writeByte(it.c)
			}
			k++
			continue
		}

		switch c := it.c; {
		case (c == ' ' || c == '\t') && !inQuotes:
			s.flushWord()
			k++

		case c == '\n' && !inQuotes:
			s.flushWord()
			s.lineBroken = true
			k++

		case c == '\\':
			n := 0
			for k+n < len(items) && !items[k+n].literal && items[k+n].c == '\\' {
				n++
			}
			if isQuote(k + n) {
				// Antes de uma aspa, cada par de barras é uma barra; sobrando
				// uma, ela escapa a aspa.
				s.writeString(strings.Repeat(`\`, n/2))
				if n%2 == 1 {
					s.writeByte('"')
					k++
				}
			} else if reduce {
				s.writeString(strings.Repeat(`\`, n/2+n%2))
			} else {
				s.writeString(strings.Repeat(`\`, n))
			}
			k += n

		case c == '"':
			if inQuotes && isQuote(k+1) {
				// Duas aspas seguidas dentro de aspas são uma aspa.
				s.writeByte('"')
				k += 2
				continue
			}
			inQuotes = !inQuotes
			s.open, s.quoted = true, true
			k++

		case c == '\'' && !inQuotes && !s.open:
			// Para o cmd a aspa simples é um caractere comum. Mas um comando
			// escrito para o bash e adaptado às pressas — só as barras do fim
			// das linhas trocadas por `^` — chega cheio delas, e ler cada
			// `'Nome: valor'` como um argumento só é o que a pessoa quis dizer.
			closeIdx := -1
			for j := k + 1; j < len(items); j++ {
				if !items[j].literal && items[j].c == '\'' {
					closeIdx = j
					break
				}
			}
			if closeIdx < 0 {
				s.writeByte(c)
				k++
				continue
			}
			s.open, s.quoted = true, true
			for j := k + 1; j < closeIdx; j++ {
				s.cur.WriteByte(items[j].c)
			}
			k = closeIdx + 1

		default:
			s.writeByte(c)
			k++
		}
	}
}

// hasDoubledBackslashes diz se o comando escreve toda barra invertida em dobro, como
// fazem os navegadores ao copiar para o Windows. O runtime de C só desfaz a
// dobra antes de uma aspa; nas outras posições um `\\` chega ao curl como duas
// barras, e o `\n` de um corpo JSON sairia errado — é um defeito dos dois
// navegadores, e desfazê-lo aqui devolve o corpo que a página de fato enviou.
//
// O que denuncia o navegador: o Chrome escapa cada barra com `^` (ninguém
// escreve `^\` à mão), e o Firefox é reconhecido pelas aspas dobradas sem `^`
// nenhum. Fora disso o comando é lido ao pé da letra, que é o certo para um
// `"C:\\dados"` escrito por uma pessoa. E basta uma sequência ímpar de barras
// que não preceda aspa para a dobra não ser a regra do comando.
func hasDoubledBackslashes(items []cmdChar, firefox bool) bool {
	found := false
	allEscaped := true
	for k := 0; k < len(items); {
		if items[k].literal || items[k].c != '\\' {
			k++
			continue
		}
		n := 0
		for k+n < len(items) && !items[k+n].literal && items[k+n].c == '\\' {
			allEscaped = allEscaped && items[k+n].escaped
			n++
		}
		beforeQuote := k+n < len(items) && !items[k+n].literal && items[k+n].c == '"'
		k += n
		if beforeQuote {
			continue
		}
		if n%2 == 1 {
			return false
		}
		found = true
	}
	return found && (firefox || allEscaped)
}

// rewriteQuotes relê os argumentos em que toda aspa dupla aparece escrita
// como `\"`. É a forma que o Windows PowerShell exige para uma aspa chegar
// inteira a um programa de fora: `-d '{\"a\":1}'`. Lido ao pé da letra, o
// corpo teria barras que ninguém quis mandar.
//
// Num comando reconhecido como PowerShell, vale para todo argumento entre
// aspas. Nos outros, só quando a releitura transforma em JSON válido um texto
// que não era: é o caso inconfundível, e o que mais aparece — um comando de
// uma linha só, copiado de uma documentação escrita para Windows.
func (s *splitter) rewriteQuotes() {
	if s.dialect == dialectCmd {
		return // no cmd, `\"` já foi lido pelas regras do runtime de C
	}
	for i := range s.words {
		w := &s.words[i]
		if !w.quoted {
			continue
		}
		reread, ok := unescapeCQuotes(w.text)
		if !ok {
			continue
		}
		if s.dialect != dialectPowerShell {
			if json.Valid([]byte(w.text)) || !json.Valid([]byte(reread)) {
				continue
			}
		}
		w.text = reread
		s.quotesRewritten = true
	}
}

// unescapeCQuotes desfaz o escape de aspas do runtime de C: antes de uma
// aspa, cada par de barras vira uma barra e a barra que sobra some. Só devolve
// ok quando o texto tem aspas e todas estão escapadas — uma aspa solta mostra
// que o texto não foi escrito nessa convenção.
func unescapeCQuotes(str string) (string, bool) {
	if !strings.Contains(str, `\"`) {
		return str, false
	}
	var b strings.Builder
	b.Grow(len(str))
	for i := 0; i < len(str); {
		if str[i] != '\\' {
			if str[i] == '"' {
				return str, false
			}
			b.WriteByte(str[i])
			i++
			continue
		}
		n := 0
		for i+n < len(str) && str[i+n] == '\\' {
			n++
		}
		if i+n < len(str) && str[i+n] == '"' {
			if n%2 == 0 {
				return str, false
			}
			b.WriteString(strings.Repeat(`\`, n/2))
			b.WriteByte('"')
			i += n + 1
			continue
		}
		b.WriteString(str[i : i+n])
		i += n
	}
	return b.String(), true
}
