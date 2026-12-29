package curl

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Divisor próprio de argumentos para POSIX (sh/bash/zsh), cmd.exe e
// PowerShell. Garante que nada é executado nem lido do disco: `$(...)` e
// crases ficam literais, `$NOME` vira `{{NOME}}` e redirecionamentos não
// abrem arquivos.

// dialect é o shell para o qual o comando foi escrito.
type dialect int

const (
	dialectPOSIX      dialect = iota // sh, bash, zsh
	dialectCmd                       // cmd.exe do Windows
	dialectPowerShell                // PowerShell
)

// word é um argumento do comando, já sem as aspas do shell.
type word struct {
	text string
	// newLine marca a primeira palavra de uma linha que não foi emendada à
	// anterior. É por ela que se reconhece um segundo comando colado junto.
	newLine bool
	// quoted diz que ao menos um trecho veio entre aspas. Serve à releitura
	// das aspas escritas como `\"` no estilo do PowerShell.
	quoted bool
}

// splitResult é o comando dividido em palavras, com o que o divisor notou no
// caminho e que vira aviso para quem importou.
type splitResult struct {
	words   []word
	dialect dialect
	// stdin é o texto de um here-document ou de um here-string: o que o
	// comando receberia pela entrada padrão, e que `-d @-` manda como corpo.
	stdin *string
	// stdinFromFile marca o `< arquivo`: a entrada padrão viria do disco,
	// que o importador não lê.
	stdinFromFile bool
	// vars são as variáveis de shell trocadas por `{{nome}}`.
	vars []string
	// hasCmdSubst marca `$(...)`, crases ou `<(...)`: o shell rodaria um comando
	// ali, e o importador deixou o texto como estava.
	hasCmdSubst bool
	// hasBareAmpersand marca um `&` fora de aspas no meio de uma palavra — quase
	// sempre uma URL com query colada sem aspas.
	hasBareAmpersand bool
	// quotesRewritten marca que algum argumento tinha as aspas duplas escritas
	// como `\"` e foi lido como se elas fossem aspas (ver rewriteQuotes).
	quotesRewritten bool
	// rest é o texto que sobrou depois do fim do comando (um `;`, um `&&`).
	rest string
}

// Erros de quem escreveu o comando. São variáveis para os testes poderem
// distinguir uma aspa aberta de qualquer outra falha.
var (
	errUnclosedSingleQuote = i18n.New("ler o comando: há uma aspa simples (') sem fechar")
	errUnclosedDoubleQuote = i18n.New(`ler o comando: há uma aspa dupla (") sem fechar`)
)

// maxVars limita a lista de variáveis de shell anotadas para o aviso. O
// comando pode ter quantas quiser; a lista é que não precisa crescer junto.
const maxVars = 50

// maxVarLen é o tamanho máximo de um `${...}` reconhecido como variável.
const maxVarLen = 256

// window devolve até n bytes de s a partir de i.
func window(s string, i, n int) string {
	return s[i:min(len(s), i+n)]
}

// splitCommand separa o comando em palavras. Lê primeiro com as regras do POSIX,
// que são as do comando copiado de um navegador, de uma documentação ou de um
// terminal de Linux e de macOS; só quando encontra a marca de outro shell — um
// `^` emendando a linha ou escapando uma aspa, uma crase emendando a linha —
// lê de novo com as regras dele.
func splitCommand(text string) (splitResult, error) {
	d := newSplitter(text, dialectPOSIX)
	err := d.scan()

	if err != nil && !d.hintCmd && !d.hintPowerShell && !d.hintDoubledQuotes {
		// As aspas não fecharam pelas regras do POSIX. Antes de desistir: a
		// marca de outro shell pode estar depois do ponto em que a leitura se
		// perdeu — um `it's` solto, que no cmd é texto, engole o resto.
		d.hintCmd = hasLineContinuation(text, '^')
		d.hintPowerShell = !d.hintCmd && hasLineContinuation(text, '`')
	}

	switch {
	case d.hintCmd:
		d = newSplitter(text, dialectCmd)
		err = d.scanCmd()
	case d.hintPowerShell:
		d = newSplitter(text, dialectPowerShell)
		err = d.scan()
	case d.hintDoubledQuotes:
		// Aspas escritas como `""` sem nenhum `^`: é como o Firefox copia para
		// o Windows. As regras são as do cmd, mais os escapes com crase que ele
		// acrescenta pensando no PowerShell.
		d = newSplitter(text, dialectCmd)
		d.backticksEscape = true
		err = d.scanCmd()
	}
	if err != nil {
		return splitResult{}, err
	}
	d.flushWord()
	d.rewriteQuotes()
	return d.splitResult, nil
}

// hasLineContinuation diz se em algum ponto do texto o caractere dado termina uma linha.
func hasLineContinuation(text string, c byte) bool {
	for i := 0; i < len(text); i++ {
		if text[i] == c && continuationLenAt(text, i+1) > 0 {
			return true
		}
	}
	return false
}

func newSplitter(text string, d dialect) *splitter {
	s := &splitter{src: text}
	s.dialect = d
	return s
}

// splitter percorre o texto uma vez, montando as palavras.
type splitter struct {
	splitResult
	src string
	pos int

	cur    strings.Builder
	open   bool // há palavra em construção, mesmo que vazia (`''` é um argumento)
	quoted bool
	// lineBroken diz que houve quebra de linha sem emenda desde a última palavra.
	lineBroken bool
	// discardNext faz a próxima palavra sumir: é o alvo de um redirecionamento.
	discardNext bool
	// toStdin faz a próxima palavra virar a entrada padrão (here-string).
	toStdin bool
	// heredoc guarda o delimitador de um here-document à espera do fim da linha.
	heredoc *heredoc

	hintCmd        bool
	hintPowerShell bool
	// hintDoubledQuotes: uma aspa dupla fechou e outra abriu em seguida. Em
	// POSIX isso é emendar duas strings, coisa que ninguém escreve; no Windows
	// é a aspa dentro de aspas.
	hintDoubledQuotes bool
	// backticksEscape liga, no dialeto do cmd, os escapes `` `$ `` e duas crases
	// seguidas, do "Copiar como cURL (Windows)" do Firefox.
	backticksEscape bool
	done            bool
}

// heredoc é um `<<FIM` já lido, cujo corpo começa na linha seguinte.
type heredoc struct {
	delimiter string
	// literal: o delimitador veio entre aspas, e o shell não expande nada.
	literal bool
	// stripTabs: `<<-`, que tira os tabs do começo de cada linha.
	stripTabs bool
}

func (s *splitter) eof() bool { return s.pos >= len(s.src) }

// peek devolve o byte n posições à frente, ou zero depois do fim.
func (s *splitter) peek(n int) byte {
	if s.pos+n < len(s.src) {
		return s.src[s.pos+n]
	}
	return 0
}

func (s *splitter) writeByte(b byte) {
	s.cur.WriteByte(b)
	s.open = true
}

func (s *splitter) writeString(str string) {
	s.cur.WriteString(str)
	s.open = true
}

// flushWord encerra a palavra em construção, se houver.
func (s *splitter) flushWord() {
	if !s.open {
		return
	}
	text := s.cur.String()
	s.cur.Reset()
	quoted := s.quoted
	s.open, s.quoted = false, false

	switch {
	case s.discardNext:
		s.discardNext = false
	case s.toStdin:
		s.toStdin = false
		// O here-string entrega a palavra seguida de uma quebra de linha.
		in := text + "\n"
		s.stdin = &in
	default:
		s.words = append(s.words, word{text: text, newLine: s.lineBroken, quoted: quoted})
		s.lineBroken = false
	}
}

// newlineLenAt devolve o tamanho da quebra de linha que começa em i: 2 para CRLF,
// 1 para LF ou CR sozinhos, 0 se ali não há quebra.
func newlineLenAt(s string, i int) int {
	if i >= len(s) {
		return 0
	}
	switch s[i] {
	case '\n':
		return 1
	case '\r':
		if i+1 < len(s) && s[i+1] == '\n' {
			return 2
		}
		return 1
	}
	return 0
}

// continuationLenAt diz se, a partir de i, a linha acaba — tolerando espaços e tabs
// antes da quebra — e devolve quantos bytes pular para chegar à linha
// seguinte. Um caractere de emenda seguido de espaço não emenda nada num shell
// de verdade; aqui emenda, porque é assim que o comando chega depois de passar
// por um editor ou por um e-mail que deixou espaços no fim das linhas.
func continuationLenAt(s string, i int) int {
	j := i
	for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
		j++
	}
	if n := newlineLenAt(s, j); n > 0 {
		return j + n - i
	}
	return 0
}

// scan lê o texto com as regras do POSIX ou do PowerShell, que têm o
// mesmo esqueleto: palavras separadas por espaço, dois tipos de aspas e um
// caractere de escape.
func (s *splitter) scan() error {
	for !s.eof() && !s.done {
		c := s.src[s.pos]

		if c == ' ' || c == '\t' {
			s.flushWord()
			s.pos++
			continue
		}
		if n := newlineLenAt(s.src, s.pos); n > 0 {
			s.flushWord()
			s.pos += n
			s.lineBroken = true
			if s.heredoc != nil {
				s.readHeredoc()
			}
			continue
		}

		var err error
		switch c {
		case '\'':
			err = s.singleQuote()
		case '"':
			s.pos++
			err = s.doubleQuote()
		case '$':
			err = s.dollar(false)
		case '#':
			// Só é comentário no começo de uma palavra: no meio de uma URL é o
			// fragmento.
			if s.open {
				s.writeByte(c)
				s.pos++
			} else {
				s.skipLine()
			}
		case '|', ';':
			s.finish()
		case '&':
			s.bareAmpersand()
		case '>':
			s.skipOutputRedirect()
		case '<':
			err = s.inputRedirect()
		case '\\':
			if s.dialect == dialectPOSIX {
				s.backslash()
			} else {
				// No PowerShell a barra invertida é um caractere qualquer.
				s.writeByte(c)
				s.pos++
			}
		case '`':
			err = s.backtick(false)
		case '^':
			// Um `^` antes de aspa ou no fim da linha é a assinatura do cmd.
			if s.dialect == dialectPOSIX && (s.peek(1) == '"' || continuationLenAt(s.src, s.pos+1) > 0) {
				s.hintCmd = true
			}
			s.writeByte(c)
			s.pos++
		default:
			s.writeByte(c)
			s.pos++
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// finish encerra o comando: o que vem depois é outro comando do shell.
func (s *splitter) finish() {
	s.flushWord()
	s.rest = s.src[s.pos:]
	s.done = true
}

// skipLine avança até a quebra de linha, sem consumi-la.
func (s *splitter) skipLine() {
	for !s.eof() && newlineLenAt(s.src, s.pos) == 0 {
		s.pos++
	}
}

// backslash trata a barra invertida fora de aspas: emenda de linha, ou escape do
// caractere seguinte.
func (s *splitter) backslash() {
	if n := continuationLenAt(s.src, s.pos+1); n > 0 {
		s.pos += 1 + n
		return
	}
	s.pos++
	if s.eof() {
		return // barra solta no fim: não escapa nada
	}
	s.writeByte(s.src[s.pos])
	s.pos++
}

// singleQuote lê um trecho entre aspas simples. No POSIX é literal até a
// próxima aspa; no PowerShell, duas aspas seguidas são uma aspa.
func (s *splitter) singleQuote() error {
	s.pos++
	s.open, s.quoted = true, true
	for !s.eof() {
		c := s.src[s.pos]
		if c != '\'' {
			s.cur.WriteByte(c)
			s.pos++
			continue
		}
		if s.dialect == dialectPowerShell && s.peek(1) == '\'' {
			s.cur.WriteByte('\'')
			s.pos += 2
			continue
		}
		s.pos++
		return nil
	}
	return errUnclosedSingleQuote
}

// doubleQuote lê um trecho entre aspas duplas, já depois da aspa de abertura.
func (s *splitter) doubleQuote() error {
	s.open, s.quoted = true, true
	for !s.eof() {
		c := s.src[s.pos]
		switch {
		case c == '"':
			if s.peek(1) == '"' {
				if s.dialect == dialectPowerShell {
					s.cur.WriteByte('"')
					s.pos += 2
					continue
				}
				s.hintDoubledQuotes = true
			}
			s.pos++
			return nil

		case c == '\\' && s.dialect == dialectPOSIX:
			next := s.peek(1)
			switch {
			case next == '"' || next == '\\' || next == '$' || next == '`':
				s.cur.WriteByte(next)
				s.pos += 2
			case newlineLenAt(s.src, s.pos+1) > 0:
				s.pos += 1 + newlineLenAt(s.src, s.pos+1)
			default:
				// Dentro de aspas duplas a barra só escapa aqueles quatro; antes
				// de qualquer outra coisa ela é ela mesma.
				s.cur.WriteByte(c)
				s.pos++
			}

		case c == '$':
			if err := s.dollar(true); err != nil {
				return err
			}

		case c == '`':
			if err := s.backtick(true); err != nil {
				return err
			}

		default:
			s.cur.WriteByte(c)
			s.pos++
		}
	}
	return errUnclosedDoubleQuote
}

// dollar trata o `$`: as aspas `$'...'` e `$"..."` do bash, a substituição de
// comando (que fica como texto) e a variável (que vira `{{nome}}`).
func (s *splitter) dollar(inQuotes bool) error {
	next := s.peek(1)
	switch {
	case next == '\'' && !inQuotes && s.dialect == dialectPOSIX:
		s.pos += 2
		return s.ansiQuote()

	case next == '"' && !inQuotes && s.dialect == dialectPOSIX:
		// `$"..."` pede tradução pelo idioma do sistema; sem catálogo, é uma
		// string de aspas duplas comum.
		s.pos += 2
		return s.doubleQuote()

	case next == '(':
		s.copyParens()
		return nil

	case next == '{':
		// A chave que fecha é procurada só por perto: um nome de variável é
		// curto, e sem a janela um texto feito de `${` custaria uma varredura
		// até o fim para cada ocorrência.
		closeIdx := strings.IndexByte(window(s.src, s.pos, maxVarLen), '}')
		if closeIdx < 0 {
			break
		}
		inner := s.src[s.pos+2 : s.pos+closeIdx]
		name := inner[:varNameLen(inner)]
		if s.dialect == dialectPowerShell {
			// `${env:NOME}` é a forma longa de `$env:NOME`.
			if rest, ok := cutPrefixFold(inner, "env:"); ok {
				name = rest[:varNameLen(rest)]
			}
		}
		if name == "" {
			break
		}
		// O que vier depois do nome (`:-padrão`, `%%sufixo`) é operação do
		// shell sobre o valor, e não tem como ser reproduzida numa variável.
		s.emitVar(name)
		s.pos += closeIdx + 1
		return nil

	default:
		rest := s.src[s.pos+1:]
		if s.dialect == dialectPowerShell {
			if after, ok := cutPrefixFold(rest, "env:"); ok {
				if n := varNameLen(after); n > 0 {
					s.emitVar(after[:n])
					s.pos += 1 + len("env:") + n
					return nil
				}
			}
		}
		if n := varNameLen(rest); n > 0 {
			s.emitVar(rest[:n])
			s.pos += 1 + n
			return nil
		}
	}

	// `$` seguido de qualquer outra coisa (`$5`, `$?`, fim do texto) é só um
	// cifrão: num corpo JSON ele costuma ser preço, não parâmetro posicional.
	s.writeByte('$')
	s.pos++
	return nil
}

// emitVar escreve `{{nome}}` no lugar de uma variável de shell. O shell a
// trocaria pelo valor que só existe no terminal de quem escreveu o comando; a
// variável do Resqui guarda o lugar, e o aviso diz quais precisam ser criadas.
func (s *splitter) emitVar(name string) {
	s.writeString("{{" + name + "}}")
	s.recordVar(name)
}

// recordVar guarda o nome para o aviso, sem repetir.
func (s *splitter) recordVar(name string) {
	if slices.Contains(s.vars, name) {
		return
	}
	if len(s.vars) < maxVars {
		s.vars = append(s.vars, name)
	}
}

// varNameLen mede o nome de variável no começo de str: letra ou sublinhado,
// seguido de letras, dígitos e sublinhados.
func varNameLen(str string) int {
	n := 0
	for n < len(str) {
		c := str[n]
		isLetter := c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		if !isLetter && (n == 0 || c < '0' || c > '9') {
			break
		}
		n++
	}
	return n
}

// cutPrefixFold é strings.CutPrefix sem distinguir maiúsculas.
func cutPrefixFold(str, prefix string) (string, bool) {
	if len(str) >= len(prefix) && strings.EqualFold(str[:len(prefix)], prefix) {
		return str[len(prefix):], true
	}
	return str, false
}

// copyParens copia como texto um `$(...)` ou `<(...)` inteiro, casando
// os parênteses. O shell rodaria o comando de dentro; aqui ele nunca roda.
func (s *splitter) copyParens() {
	s.hasCmdSubst = true
	start := s.pos
	s.pos++ // o `$` ou o `<`
	depth := 0
	for !s.eof() {
		c := s.src[s.pos]
		s.pos++
		if c == '(' {
			depth++
		} else if c == ')' {
			depth--
			if depth == 0 {
				break
			}
		}
	}
	s.writeString(s.src[start:s.pos])
}

// backtick trata o acento grave. No POSIX abre uma substituição de comando, que
// fica como texto; no PowerShell é o caractere de escape.
func (s *splitter) backtick(inQuotes bool) error {
	if n := continuationLenAt(s.src, s.pos+1); n > 0 && !inQuotes {
		// Crase no fim da linha: é a emenda do PowerShell. Lendo como POSIX,
		// é a pista para ler de novo com as regras dele.
		if s.dialect == dialectPOSIX {
			s.hintPowerShell = true
		}
		s.pos += 1 + n
		return nil
	}

	if s.dialect == dialectPowerShell {
		s.pos++
		if s.eof() {
			return nil
		}
		s.powerShellEscape()
		return nil
	}

	s.hasCmdSubst = true
	closeIdx := strings.IndexByte(s.src[s.pos+1:], '`')
	if closeIdx < 0 {
		s.writeString(s.src[s.pos:])
		s.pos = len(s.src)
		return nil
	}
	s.writeString(s.src[s.pos : s.pos+closeIdx+2])
	s.pos += closeIdx + 2
	return nil
}

// powerShellEscape traduz o caractere depois de uma crase.
func (s *splitter) powerShellEscape() {
	c := s.src[s.pos]
	s.pos++
	s.open = true
	switch c {
	case 'n':
		s.cur.WriteByte('\n')
	case 'r':
		s.cur.WriteByte('\r')
	case 't':
		s.cur.WriteByte('\t')
	case '0':
		s.cur.WriteByte(0)
	case 'a':
		s.cur.WriteByte('\a')
	case 'b':
		s.cur.WriteByte('\b')
	case 'e':
		s.cur.WriteByte(0x1b)
	case 'f':
		s.cur.WriteByte('\f')
	case 'v':
		s.cur.WriteByte('\v')
	case 'u':
		// `u{1F600}`: de um a seis dígitos hexadecimais entre chaves.
		if s.peek(0) == '{' {
			if closeIdx := strings.IndexByte(window(s.src, s.pos, 8), '}'); closeIdx > 1 {
				if r, ok := parseHex(s.src[s.pos+1 : s.pos+closeIdx]); ok {
					s.cur.WriteString(runeString(r))
					s.pos += closeIdx + 1
					return
				}
			}
		}
		s.cur.WriteByte('u')
	default:
		s.cur.WriteByte(c)
	}
}

// ansiQuote lê um `$'...'`, já depois da aspa de abertura. É a forma que os
// navegadores usam ao copiar uma requisição cujo corpo tem quebra de linha,
// aspa simples ou caractere de controle.
func (s *splitter) ansiQuote() error {
	s.open, s.quoted = true, true
	for !s.eof() {
		c := s.src[s.pos]
		s.pos++
		if c == '\'' {
			return nil
		}
		if c != '\\' || s.eof() {
			s.cur.WriteByte(c)
			continue
		}

		e := s.src[s.pos]
		s.pos++
		switch e {
		case 'a':
			s.cur.WriteByte('\a')
		case 'b':
			s.cur.WriteByte('\b')
		case 'e', 'E':
			s.cur.WriteByte(0x1b)
		case 'f':
			s.cur.WriteByte('\f')
		case 'n':
			s.cur.WriteByte('\n')
		case 'r':
			s.cur.WriteByte('\r')
		case 't':
			s.cur.WriteByte('\t')
		case 'v':
			s.cur.WriteByte('\v')
		case '\\', '\'', '"', '?':
			s.cur.WriteByte(e)
		case 'x':
			if v, n := s.readDigits(2, 16); n > 0 {
				s.cur.WriteByte(byte(v))
			} else {
				s.cur.WriteString(`\x`)
			}
		case 'u':
			if v, n := s.readDigits(4, 16); n > 0 {
				s.cur.WriteString(runeString(v))
			} else {
				s.cur.WriteString(`\u`)
			}
		case 'U':
			if v, n := s.readDigits(8, 16); n > 0 {
				s.cur.WriteString(runeString(v))
			} else {
				s.cur.WriteString(`\U`)
			}
		case 'c':
			// `\cX` é o caractere de controle: Ctrl+X.
			if !s.eof() {
				s.cur.WriteByte(s.src[s.pos] & 0x1f)
				s.pos++
			}
		case '0', '1', '2', '3', '4', '5', '6', '7':
			s.pos--
			v, _ := s.readDigits(3, 8)
			s.cur.WriteByte(byte(v))
		default:
			// Escape desconhecido fica como foi escrito, barra inclusive.
			s.cur.WriteByte('\\')
			s.cur.WriteByte(e)
		}
	}
	return errUnclosedSingleQuote
}

// readDigits lê até maxLen dígitos na base dada e devolve o valor e quantos leu.
func (s *splitter) readDigits(maxLen int, base uint32) (uint32, int) {
	var v uint32
	n := 0
	for n < maxLen && !s.eof() {
		digit, ok := digitValue(s.src[s.pos])
		if !ok || digit >= base {
			break
		}
		v = v*base + digit
		s.pos++
		n++
	}
	return v, n
}

func digitValue(c byte) (uint32, bool) {
	switch {
	case c >= '0' && c <= '9':
		return uint32(c - '0'), true
	case c >= 'a' && c <= 'f':
		return uint32(c-'a') + 10, true
	case c >= 'A' && c <= 'F':
		return uint32(c-'A') + 10, true
	}
	return 0, false
}

// parseHex converte um texto só de dígitos hexadecimais.
func parseHex(str string) (uint32, bool) {
	if str == "" || len(str) > 8 {
		return 0, false
	}
	var v uint32
	for i := range len(str) {
		digit, ok := digitValue(str[i])
		if !ok {
			return 0, false
		}
		v = v<<4 | digit
	}
	return v, true
}

// runeString devolve o caractere em UTF-8. Um número que não é caractere — acima do
// fim do Unicode, ou metade de um par substituto — vira o sinal de
// substituição, em vez de bytes que não formam texto.
func runeString(v uint32) string {
	r := rune(v)
	if v > utf8.MaxRune || !utf8.ValidRune(r) {
		r = utf8.RuneError
	}
	return string(r)
}

// bareAmpersand decide o que é um `&` fora de aspas. `&&` e o `&` isolado
// encerram o comando, como no shell. Já o `&` colado entre dois pedaços de
// palavra é, quase sempre, a query de uma URL que alguém colou sem aspas: o
// shell mandaria o comando para segundo plano ali, mas quem importa quer a URL
// inteira.
func (s *splitter) bareAmpersand() {
	next := s.peek(1)
	if next == '>' {
		// `&>arquivo` manda as duas saídas para um arquivo.
		s.pos++
		s.skipOutputRedirect()
		return
	}
	glued := s.open && next != 0 && next != '&' && next != ' ' && next != '\t' &&
		newlineLenAt(s.src, s.pos+1) == 0
	if !glued {
		s.finish()
		return
	}
	s.hasBareAmpersand = true
	s.writeByte('&')
	s.pos++
}

// skipOutputRedirect pula um redirecionamento de saída e o seu alvo: para onde
// a resposta iria não muda a requisição.
func (s *splitter) skipOutputRedirect() {
	// Em `2>erro.txt` o dígito colado é o número do descritor, não argumento.
	if s.open && !s.quoted && allDigits(s.cur.String()) {
		s.cur.Reset()
		s.open = false
	}
	s.flushWord()
	for !s.eof() && (s.src[s.pos] == '>' || s.src[s.pos] == '|') {
		s.pos++
	}
	if s.peek(0) == '&' {
		// `>&2`: o alvo é outro descritor, colado no operador.
		s.pos++
	}
	s.discardNext = true
}

func allDigits(str string) bool {
	if str == "" {
		return false
	}
	for i := range len(str) {
		if str[i] < '0' || str[i] > '9' {
			return false
		}
	}
	return true
}

// inputRedirect trata o `<`: o here-document e o here-string trazem o
// corpo dentro do próprio comando, e são lidos; o `< arquivo` viria do disco,
// e não é.
func (s *splitter) inputRedirect() error {
	if s.dialect != dialectPOSIX {
		// Fora do POSIX o `<` não traz corpo nenhum: é só mais um caractere.
		s.writeByte('<')
		s.pos++
		return nil
	}
	switch {
	case strings.HasPrefix(s.src[s.pos:], "<<<"):
		s.flushWord()
		s.pos += 3
		s.toStdin = true

	case strings.HasPrefix(s.src[s.pos:], "<<"):
		s.flushWord()
		s.pos += 2
		h := &heredoc{}
		if s.peek(0) == '-' {
			h.stripTabs = true
			s.pos++
		}
		for !s.eof() && (s.src[s.pos] == ' ' || s.src[s.pos] == '\t') {
			s.pos++
		}
		// O delimitador é uma palavra como outra qualquer; lê-la com o próprio
		// divisor resolve as aspas, e as aspas dizem se o corpo é literal.
		sub := newSplitter(s.src, dialectPOSIX)
		sub.pos = s.pos
		for !sub.eof() && !sub.done {
			c := sub.src[sub.pos]
			if c == ' ' || c == '\t' || newlineLenAt(sub.src, sub.pos) > 0 || strings.IndexByte("|;&<>", c) >= 0 {
				break
			}
			var err error
			switch c {
			case '\'':
				err = sub.singleQuote()
			case '"':
				sub.pos++
				err = sub.doubleQuote()
			case '\\':
				sub.quoted = true
				sub.backslash()
			default:
				sub.writeByte(c)
				sub.pos++
			}
			if err != nil {
				return err
			}
		}
		h.delimiter = sub.cur.String()
		h.literal = sub.quoted
		s.pos = sub.pos
		if h.delimiter != "" {
			s.heredoc = h
		}

	case s.peek(1) == '(':
		s.copyParens()

	default:
		s.flushWord()
		s.pos++
		s.discardNext = true
		s.stdinFromFile = true
	}
	return nil
}

// readHeredoc consome as linhas do here-document, da posição atual até a linha
// que é só o delimitador, e as guarda como entrada padrão do comando.
func (s *splitter) readHeredoc() {
	h := s.heredoc
	s.heredoc = nil

	var body strings.Builder
	for !s.eof() {
		eol := s.pos
		for eol < len(s.src) && newlineLenAt(s.src, eol) == 0 {
			eol++
		}
		line := s.src[s.pos:eol]
		nl := newlineLenAt(s.src, eol)
		s.pos = eol + nl

		if h.stripTabs {
			line = strings.TrimLeft(line, "\t")
		}
		if line == h.delimiter {
			break
		}
		body.WriteString(line)
		body.WriteByte('\n')
	}

	text := body.String()
	if !h.literal {
		text = s.expandHeredoc(text)
	}
	s.stdin = &text
}

// expandHeredoc aplica ao corpo de um here-document de delimitador sem aspas
// o que o shell aplicaria: `$NOME` é variável e a barra escapa `$`, crase e a
// própria barra.
func (s *splitter) expandHeredoc(text string) string {
	sub := newSplitter(text, dialectPOSIX)
	for !sub.eof() {
		c := sub.src[sub.pos]
		switch {
		case c == '\\' && sub.peek(1) != 0 && strings.IndexByte("$`\\", sub.peek(1)) >= 0:
			sub.cur.WriteByte(sub.peek(1))
			sub.pos += 2
		case c == '$':
			// Dentro do here-document valem as regras das aspas duplas.
			_ = sub.dollar(true)
		default:
			sub.cur.WriteByte(c)
			sub.pos++
		}
	}
	for _, v := range sub.vars {
		s.recordVar(v)
	}
	s.hasCmdSubst = s.hasCmdSubst || sub.hasCmdSubst
	return sub.cur.String()
}
