package aihttp

import (
	"bufio"
	"bytes"
	"io"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Tetos dos leitores de fluxo. Um servidor que não para de mandar, ou que
// manda uma linha sem fim, esgotaria a memória do processo; com eles, a
// leitura para com TooLargeError.
const (
	// DefaultMaxLine é o teto de uma linha NDJSON ou dos dados de um evento
	// SSE. O maior evento legítimo medido é o response.completed da OpenAI,
	// que repete a saída inteira (~100 KiB num mock grande); o
	// bufio.Scanner com o buffer padrão de 64 KiB quebraria nele.
	DefaultMaxLine = 1 << 20
	// DefaultMaxStream é o teto de bytes lidos do corpo inteiro de um fluxo.
	// É maior que o do texto (DefaultMaxText) porque cada pedaço traz o
	// envelope JSON: na OpenAI, ~200 bytes de envelope por delta de um
	// token, e uma saída de 16 mil tokens passa de 3 MiB no fio.
	DefaultMaxStream = 32 << 20
	// DefaultMaxText é o teto do texto acumulado (resposta + raciocínio),
	// igual ao limite de claude.
	DefaultMaxText = 8 << 20
)

// Limits são os tetos de um leitor de fluxo. Campo zero vale o padrão.
type Limits struct {
	// Line é o teto, em bytes, de uma linha NDJSON ou dos dados de um evento
	// SSE (as linhas data: somadas). Zero é DefaultMaxLine.
	Line int
	// Total é o teto, em bytes, do que se lê do corpo inteiro, já
	// descomprimido. Zero é DefaultMaxStream.
	Total int64
}

func (l Limits) line() int {
	if l.Line <= 0 {
		return DefaultMaxLine
	}
	return l.Line
}

func (l Limits) total() int64 {
	if l.Total <= 0 {
		return DefaultMaxStream
	}
	return l.Total
}

// ErrTooLarge é o sentinela de todo teto estourado (TooLargeError). Quem
// recebe a falha de um leitor ou de um Budget a reconhece com errors.Is.
var ErrTooLarge = i18n.New("a resposta do servidor de IA passou do tamanho esperado e foi descartada")

// Qual teto estourou, em TooLargeError.Scope.
const (
	ScopeLine   = "line"   // uma linha NDJSON ou os dados de um evento SSE
	ScopeStream = "stream" // o corpo inteiro
	ScopeText   = "text"   // o texto acumulado (Budget)
)

// TooLargeError é a leitura interrompida por um teto. errors.Is(err,
// ErrTooLarge) vale para os três escopos; Scope e Limit dizem qual foi e de
// quanto, para o log.
type TooLargeError struct {
	Scope string
	Limit int64
}

func (e *TooLargeError) Error() string { return e.explanation().Error() }

// Unwrap devolve a explicação como erro do i18n, com o mesmo texto: é por
// ela que i18n.Localize traduz a falha.
func (e *TooLargeError) Unwrap() error { return e.explanation() }

// Is faz errors.Is(err, ErrTooLarge) valer para todo escopo.
func (e *TooLargeError) Is(target error) bool { return target == ErrTooLarge }

// explanation é a frase de cada escopo, uma mensagem inteira por caso.
func (e *TooLargeError) explanation() error {
	switch e.Scope {
	case ScopeLine:
		return i18n.Errorf("a resposta do servidor de IA trouxe uma linha maior que %d bytes e foi descartada", e.Limit)
	case ScopeText:
		return i18n.Errorf("o texto gerado passou de %d bytes e foi descartado", e.Limit)
	}
	return i18n.Errorf("a resposta do servidor de IA passou de %d bytes e foi descartada", e.Limit)
}

// Budget conta o texto que uma geração acumula e acusa quando ele passa do
// teto. O teto vale para a resposta e o raciocínio somados: um modelo que
// pensa sem fim ocupa a mesma memória que um que escreve sem fim. Não é
// seguro para uso concorrente; um por geração.
type Budget struct {
	// Max é o teto em bytes. Zero é DefaultMaxText.
	Max  int
	used int
}

// Add soma n bytes e devolve *TooLargeError (ScopeText) quando a soma passa
// do teto. Depois do primeiro estouro, continua devolvendo o erro.
func (b *Budget) Add(n int) error {
	limit := b.Max
	if limit <= 0 {
		limit = DefaultMaxText
	}
	b.used += max(n, 0)
	if b.used > limit {
		return &TooLargeError{Scope: ScopeText, Limit: int64(limit)}
	}
	return nil
}

// Used devolve quanto já foi somado.
func (b *Budget) Used() int { return b.used }

// countingReader é o io.Reader que conta o que passa e para no teto do total. Fica
// por baixo do bufio, e por isso conta o que foi lido do corpo, inclusive o
// que o bufio leu adiantado.
type countingReader struct {
	r   io.Reader
	max int64
	n   int64
	err error
}

func (c *countingReader) Read(p []byte) (int, error) {
	if c.err != nil {
		return 0, c.err
	}
	// Lê no máximo um byte além do teto: é o byte que prova o estouro.
	if remaining := c.max - c.n + 1; int64(len(p)) > remaining {
		p = p[:remaining]
	}
	n, err := c.r.Read(p)
	c.n += int64(n)
	if c.n > c.max {
		c.err = &TooLargeError{Scope: ScopeStream, Limit: c.max}
		return n - int(c.n-c.max), c.err
	}
	return n, err
}

// lineReader lê linhas com teto, sem bufio.Scanner (que falha sem dizer
// qual teto) e sem guardar mais que uma linha.
type lineReader struct {
	br  *bufio.Reader
	max int
	buf []byte
	err error
}

// bufferSize é o buffer do bufio: o de 4 KiB do padrão faria um
// ReadSlice a cada 4 KiB de uma linha grande.
const bufferSize = 64 << 10

func newLineReader(r io.Reader, lim Limits) *lineReader {
	c := &countingReader{r: r, max: lim.total()}
	return &lineReader{br: bufio.NewReaderSize(c, bufferSize), max: lim.line()}
}

// next devolve a próxima linha, sem o fim de linha (\n ou \r\n). A última
// linha do corpo, sem \n, também vale. A fatia é do leitor e vale até a
// próxima chamada. Depois do primeiro erro, devolve sempre o mesmo.
func (l *lineReader) next() ([]byte, error) {
	if l.err != nil {
		return nil, l.err
	}
	l.buf = l.buf[:0]
	for {
		chunk, err := l.br.ReadSlice('\n')
		// +2: o \r\n do fim não conta no teto da linha.
		if len(l.buf)+len(chunk) > l.max+2 {
			l.err = &TooLargeError{Scope: ScopeLine, Limit: int64(l.max)}
			return nil, l.err
		}
		l.buf = append(l.buf, chunk...)
		switch err {
		case nil:
			return l.finish()
		case bufio.ErrBufferFull:
			continue
		case io.EOF:
			if len(l.buf) > 0 {
				return l.finish()
			}
		}
		l.err = err
		return nil, err
	}
}

// finish tira o fim de linha e confere o teto sem ele.
func (l *lineReader) finish() ([]byte, error) {
	line := bytes.TrimSuffix(l.buf, []byte("\n"))
	line = bytes.TrimSuffix(line, []byte("\r"))
	if len(line) > l.max {
		l.err = &TooLargeError{Scope: ScopeLine, Limit: int64(l.max)}
		return nil, l.err
	}
	return line, nil
}

// Lines lê um fluxo NDJSON (o /api/chat do Ollama): um JSON por linha, com
// teto por linha e no total. Não é seguro para uso concorrente.
type Lines struct{ l *lineReader }

// NewLines começa a ler r. r é o corpo da resposta, de preferência já
// vigiado (Watchdog.Body), para que o silêncio do servidor também pare a
// leitura.
func NewLines(r io.Reader, lim Limits) *Lines { return &Lines{l: newLineReader(r, lim)} }

// Next devolve a próxima linha não vazia, sem os espaços das pontas, numa
// fatia nova (que quem chama pode guardar). No fim do corpo devolve io.EOF; o
// teto estourado é *TooLargeError; outro erro é o da leitura do corpo (o
// TimeoutError da vigia, por exemplo). Depois do primeiro erro, devolve
// sempre o mesmo.
func (s *Lines) Next() ([]byte, error) {
	for {
		line, err := s.l.next()
		if err != nil {
			return nil, err
		}
		if line = bytes.TrimSpace(line); len(line) > 0 {
			return bytes.Clone(line), nil
		}
	}
}

// Event é um evento SSE: o nome (a linha event:, vazio quando não houve) e os
// dados (as linhas data: unidas por \n).
type Event struct {
	Name string
	Data []byte
}

// Done diz se é o "data: [DONE]" com que a API de Chat Completions (LM
// Studio) fecha o fluxo.
func (e Event) Done() bool { return string(e.Data) == "[DONE]" }

// SSE lê um fluxo text/event-stream (a OpenAI e o LM Studio), com teto por
// evento e no total. Não é seguro para uso concorrente.
//
// Segue a gramática do padrão do WHATWG no que importa aqui: linhas
// terminadas em \n, \r\n ou \r; comentários (linhas que começam com ":")
// ignorados; um espaço depois dos dois-pontos tirado; várias linhas data:
// unidas por \n; o evento sai na linha em branco, e só se teve dados;
// id: e retry: ignorados (nenhum cliente reconecta). Uma diferença, de
// propósito: o evento que ficou pendente quando o corpo acaba sem a linha em
// branco final também sai. O LM Studio fecha o fluxo logo depois de um
// "event: error" (sem [DONE]), e perder esse evento trocaria o erro de
// contexto que ele explica por "a resposta terminou antes do fim".
type SSE struct {
	l       *lineReader
	name    string
	data    []byte
	hasData bool
	// rest é o que falta ler de uma linha física que um \r solto dividiu
	// (hasRest diz se há): as linhas lógicas saem dele uma a uma, cortadas
	// na hora, e não numa lista feita de uma vez — um servidor que mande uma
	// linha de 1 MiB só de \r faria a lista ter um milhão de fatias.
	rest    []byte
	hasRest bool
	// first marca a primeira linha, a única em que um BOM é tirado.
	first bool
	err   error
}

// NewSSE começa a ler r. r é o corpo da resposta, de preferência já vigiado
// (Watchdog.Body).
func NewSSE(r io.Reader, lim Limits) *SSE { return &SSE{l: newLineReader(r, lim), first: true} }

// Next devolve o próximo evento com dados. No fim do corpo devolve io.EOF; o
// teto estourado é *TooLargeError; outro erro é o da leitura do corpo.
// Depois do primeiro erro, devolve sempre o mesmo. O "[DONE]" sai como um
// evento comum: confira Event.Done. O evento "error" também: o nome diz, e
// ParseError lê os dados.
func (s *SSE) Next() (Event, error) {
	if s.err != nil {
		return Event{}, s.err
	}
	for {
		line, err := s.line()
		if err == io.EOF {
			if ev, ok := s.dispatch(); ok {
				return ev, nil
			}
			s.err = io.EOF
			return Event{}, io.EOF
		}
		if err != nil {
			s.err = err
			return Event{}, err
		}
		if len(line) == 0 {
			if ev, ok := s.dispatch(); ok {
				return ev, nil
			}
			continue
		}
		if err := s.field(line); err != nil {
			s.err = err
			return Event{}, err
		}
	}
}

// line devolve a próxima linha lógica, separando as que um \r solto
// divide.
func (s *SSE) line() ([]byte, error) {
	if s.hasRest {
		l, after, found := bytes.Cut(s.rest, []byte("\r"))
		s.rest, s.hasRest = after, found
		return l, nil
	}
	l, err := s.l.next()
	if err != nil {
		return nil, err
	}
	if s.first {
		s.first = false
		l = bytes.TrimPrefix(l, []byte("\xef\xbb\xbf"))
	}
	first, after, found := bytes.Cut(l, []byte("\r"))
	if found {
		// A linha física é do leitor e muda na próxima leitura: o resto
		// é copiado, uma vez, inteiro.
		s.rest, s.hasRest = bytes.Clone(after), true
	}
	return first, nil
}

// field trata uma linha não vazia.
func (s *SSE) field(line []byte) error {
	if line[0] == ':' {
		return nil
	}
	name, value, _ := bytes.Cut(line, []byte(":"))
	value = bytes.TrimPrefix(value, []byte(" "))
	switch string(name) {
	case "event":
		s.name = string(value)
	case "data":
		extra := len(value)
		if s.hasData {
			extra++
		}
		if len(s.data)+extra > s.l.max {
			return &TooLargeError{Scope: ScopeLine, Limit: int64(s.l.max)}
		}
		if s.hasData {
			s.data = append(s.data, '\n')
		}
		s.data = append(s.data, value...)
		s.hasData = true
	}
	return nil
}

// dispatch entrega o evento acumulado, se teve dados, e zera o estado. Sem
// dados, o nome se perde, como no padrão.
func (s *SSE) dispatch() (Event, bool) {
	ev := Event{Name: s.name, Data: bytes.Clone(s.data)}
	ok := s.hasData
	s.name, s.data, s.hasData = "", s.data[:0], false
	return ev, ok
}
