package i18n

import (
	"fmt"
	"slices"
	"strings"
)

// message é o que um erro deste pacote guarda para ser remontado em outra
// língua: o formato (a chave do catálogo) e os argumentos. O texto em
// português é calculado uma vez, na criação, pelo próprio fmt.
type message struct {
	format string
	args   []any
	text   string
	// literal marca o texto de New: não é formato, e sai como está.
	literal bool
}

// Os três tipos espelham os três jeitos de fmt.Errorf devolver um erro: sem
// %w, com um %w (Unwrap() error) e com mais de um (Unwrap() []error). Um tipo
// só não daria — errors.Unwrap só segue o primeiro método, e errors.Is
// enxerga os dois —, e o resultado tem de ser o mesmo de fmt.Errorf.
type (
	// simpleError é o erro sem causa: o de New e o de Errorf sem %w.
	simpleError struct{ message }
	// wrappedError é o de Errorf com um %w.
	wrappedError struct {
		message
		cause error
	}
	// multiError é o de Errorf com mais de um %w.
	multiError struct {
		message
		causes []error
	}
)

func (e *simpleError) Error() string  { return e.text }
func (e *wrappedError) Error() string { return e.text }
func (e *multiError) Error() string   { return e.text }

func (e *wrappedError) Unwrap() error { return e.cause }
func (e *multiError) Unwrap() []error { return e.causes }

// msg dá acesso à mensagem sem saber qual dos três tipos é o erro.
func (e *simpleError) msg() *message  { return &e.message }
func (e *wrappedError) msg() *message { return &e.message }
func (e *multiError) msg() *message   { return &e.message }

// localizable é o que os três tipos têm em comum: é como Localize reconhece um erro
// criado por este pacote.
type localizable interface{ msg() *message }

// Errorf é o fmt.Errorf que se deixa traduzir: Error() devolve exatamente o
// texto que fmt.Errorf(format, args...) devolveria, e errors.Is, errors.As e
// errors.Unwrap dão o mesmo resultado (um %w, vários ou nenhum). O formato é a
// chave do catálogo, por isso tem de ser um texto constante — o teste de
// cobertura o encontra no código e exige a tradução.
func Errorf(format string, args ...any) error {
	// O próprio fmt monta o texto e decide o que é causa: é o que garante
	// o comportamento idêntico, inclusive nos casos estranhos (%w com
	// argumento que não é erro, o mesmo erro em dois %w, %[n]w).
	base := fmt.Errorf(format, args...)
	m := message{format: format, args: slices.Clone(args), text: base.Error()}
	switch u := base.(type) {
	case interface{ Unwrap() []error }:
		return &multiError{message: m, causes: u.Unwrap()}
	case interface{ Unwrap() error }:
		return &wrappedError{message: m, cause: u.Unwrap()}
	}
	return &simpleError{message: m}
}

// New é o errors.New que se deixa traduzir. Cada chamada devolve um erro
// distinto, como errors.New: serve de sentinela, comparada com errors.Is ou
// com ==. O texto não é formato (um % sai como está em português), mas é a
// chave do catálogo do mesmo jeito; para ter um % na mensagem, prefira
// Errorf com %%, que o teste de cobertura sabe conferir.
func New(text string) error {
	return &simpleError{message{format: text, text: text, literal: true}}
}

// maxDepth limita a descida pela cadeia de erros em Localize: uma
// cadeia legítima tem uma dezena de elos, e um Unwrap que dá voltas não pode
// prender quem só queria a mensagem.
const maxDepth = 64

// Localize devolve a mensagem de err no idioma l.
//
// Percorre a cadeia: cada elo criado por Errorf ou New é traduzido pelo
// catálogo e remontado com os argumentos dele, e o argumento que é erro sai
// localizado também. O que não é deste pacote — erro da biblioteca padrão, do
// sistema, de terceiros — fica como está, mas os elos deste pacote que ele
// embrulha ainda são traduzidos dentro do texto dele: é o caso de um
// fmt.Errorf("...: %w", err) de um pacote ainda não convertido, ou de um
// errors.Join. Tradução ausente cai no português; err nil dá "".
func Localize(err error, l Locale) (text string) {
	if err == nil {
		return ""
	}
	if l == PtBR || !defaultCatalog.hasLocale(l) {
		return err.Error()
	}
	defer func() {
		// Um Error() que entra em pânico (o ponteiro nil de um tipo de
		// fora, numa causa) não pode derrubar quem só queria a mensagem: o
		// fmt.Sprint mostra o erro como o fmt.Errorf o mostrou na criação.
		if recover() != nil {
			text = fmt.Sprint(err)
		}
	}()
	return localize(err, l, 0)
}

func localize(err error, l Locale, depth int) string {
	if depth > maxDepth {
		return err.Error()
	}
	if d, ok := err.(localizable); ok {
		m := d.msg()
		return render(l, m.format, m.args, m.literal, depth+1)
	}

	// Um erro de fora: o texto dele é o que é, e só os trechos que vieram de
	// erros embrulhados podem mudar.
	text := err.Error()
	switch u := err.(type) {
	case interface{ Unwrap() []error }:
		causes := slices.DeleteFunc(slices.Clone(u.Unwrap()), func(e error) bool { return e == nil })
		if isJoin(text, causes) {
			parts := make([]string, len(causes))
			for i, c := range causes {
				parts[i] = localize(c, l, depth+1)
			}
			return strings.Join(parts, "\n")
		}
		// Do fim para o começo, cada causa procurada antes da anterior: é a
		// ordem em que fmt.Errorf("%w: %w", a, b) as escreve.
		limit := len(text)
		for _, c := range slices.Backward(causes) {
			text, limit = replaceCause(text, limit, c, l, depth)
		}
	case interface{ Unwrap() error }:
		if c := u.Unwrap(); c != nil {
			text, _ = replaceCause(text, len(text), c, l, depth)
		}
	}
	return text
}

// isJoin reconhece o errors.Join pelo que ele faz: o texto é o das causas,
// uma por linha.
func isJoin(text string, causes []error) bool {
	if len(causes) == 0 {
		return false
	}
	parts := make([]string, len(causes))
	for i, c := range causes {
		parts[i] = c.Error()
	}
	return text == strings.Join(parts, "\n")
}

// replaceCause troca, em text[:limit], a última ocorrência do texto da
// causa pela versão localizada dela. Devolve o texto novo e onde a busca da
// causa anterior deve parar. Se o texto da causa não aparece (o erro de fora
// não o repete), nada muda.
func replaceCause(text string, limit int, cause error, l Locale, depth int) (string, int) {
	original := cause.Error()
	if original == "" {
		return text, limit
	}
	i := strings.LastIndex(text[:limit], original)
	if i < 0 {
		return text, limit
	}
	translated := localize(cause, l, depth+1)
	return text[:i] + translated + text[i+len(original):], i
}

// localizedText é um erro já traduzido, posto no lugar do argumento
// original ao remontar a frase. Continua sendo um error para o %w do formato
// aceitá-lo.
type localizedText string

func (t localizedText) Error() string { return string(t) }

// textVerbs são os verbos com que um erro sai pelo texto do Error(): só
// nesses a troca pela mensagem traduzida dá o que o fmt daria. Num %T ou %p o
// que aparece é o próprio valor, e a troca o mudaria.
const textVerbs = "vsqxXw"

// localizeArgs devolve args com cada erro trocado pela mensagem dele em
// l, olhando como format (o que vai ser renderizado) consome cada um. Só troca
// quando o texto muda: um erro de fora com Format próprio (o %+v com pilha de
// algumas bibliotecas) continua sendo formatado por ele mesmo.
func localizeArgs(format string, args []any, l Locale, depth int) []any {
	// Formato malformado não chega aqui pelo catálogo (Register o recusa); o
	// do código, se for, troca todos, como antes de saber dos verbos.
	uses, _ := argUses(format)
	var out []any
	for i, a := range args {
		err, ok := a.(error)
		if !ok || err == nil || !textOnly(uses[i]) {
			continue
		}
		translated, ok := localizeArg(err, l, depth)
		if !ok {
			continue
		}
		if out == nil {
			out = slices.Clone(args)
		}
		out[i] = localizedText(translated)
	}
	if out == nil {
		return args
	}
	return out
}

// textOnly diz se todo verbo que consome o argumento o mostra pelo texto.
// Argumento que nenhum verbo consome (o que sobra, e sai no %!(EXTRA ...))
// também é trocado: o fmt o mostra pelo Error().
func textOnly(verbs map[rune]bool) bool {
	for v := range verbs {
		if !strings.ContainsRune(textVerbs, v) {
			return false
		}
	}
	return true
}

// localizeArg localiza um argumento que é erro e diz se o texto mudou.
// Um Error() que entra em pânico (o ponteiro nil de um tipo de erro) deixa o
// argumento como está: o fmt já o tratou na criação e o trata de novo agora.
func localizeArg(err error, l Locale, depth int) (translated string, changed bool) {
	defer func() {
		if recover() != nil {
			translated, changed = "", false
		}
	}()
	translated = localize(err, l, depth+1)
	return translated, translated != err.Error()
}

// Garante, na compilação, que os três tipos são erros deste pacote.
var (
	_ localizable = (*simpleError)(nil)
	_ localizable = (*wrappedError)(nil)
	_ localizable = (*multiError)(nil)
)
