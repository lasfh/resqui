package i18n

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// testError é um tipo próprio, para conferir errors.As pela cadeia.
type testError struct{ code int }

func (e *testError) Error() string { return fmt.Sprintf("erro de teste %d", e.code) }

// formatter é um erro de fora com Format próprio, como o das bibliotecas
// que imprimem a pilha no %+v.
type formatter struct{}

func (formatter) Error() string { return "formatador" }
func (formatter) Format(s fmt.State, _ rune) {
	if s.Flag('+') {
		_, _ = io.WriteString(s, "formatador com pilha")
		return
	}
	_, _ = io.WriteString(s, "formatador")
}

// panickingStringer e panickingError entram em pânico ao virar texto: o fmt
// mostra o pânico no lugar do valor, e Errorf e Localize têm de fazer igual.
type (
	panickingStringer struct{}
	panickingError    struct{}
)

func (panickingStringer) String() string { panic("String em pânico") }
func (panickingError) Error() string     { panic("Error em pânico") }

// unwrapCauses devolve o que um erro embrulha, pelos dois métodos que errors.Is
// conhece, para comparar a forma da cadeia e não só o texto.
func unwrapCauses(err error) (single error, hasSingle bool, multi []error, hasMulti bool) {
	if u, ok := err.(interface{ Unwrap() error }); ok {
		single, hasSingle = u.Unwrap(), true
	}
	if u, ok := err.(interface{ Unwrap() []error }); ok {
		multi, hasMulti = u.Unwrap(), true
	}
	return
}

// Errorf tem de ser indistinguível de fmt.Errorf para quem só usa o erro: o
// mesmo texto, byte a byte, e a mesma cadeia para errors.Is, errors.As e
// errors.Unwrap. A tabela cobre os jeitos de fmt.Errorf decidir o que é causa.
func TestErrorfMatchesFmtErrorf(t *testing.T) {
	custom := &testError{7}
	other := errors.New("outro")
	var nilCustom *testError
	targets := []error{io.EOF, fs.ErrNotExist, custom, other, os.ErrPermission}

	cases := []struct {
		name   string
		format string
		args   []any
	}{
		{"sem verbo", "abrir banco", nil},
		{"sem %w", "ler %q: %d bytes", []any{"a.txt", 3}},
		{"um %w", "ler %q: %w", []any{"a.txt", io.EOF}},
		{"%w de tipo próprio", "assinar requisição: %w", []any{custom}},
		{"%w de erro embrulhado", "carregar: %w", []any{fmt.Errorf("abrir: %w", fs.ErrNotExist)}},
		{"dois %w", "%w em %s: %w", []any{io.EOF, "x", custom}},
		{"três %w", "%w; %w; %w", []any{io.EOF, other, custom}},
		{"%w reordenado", "%[2]w depois de %[1]w", []any{io.EOF, custom}},
		{"o mesmo erro em dois %w", "%[1]w e %[1]w", []any{io.EOF}},
		{"%w com nil", "falhou: %w", []any{nil}},
		{"%w com ponteiro nil de erro", "falhou: %w", []any{nilCustom}},
		{"%w com argumento que não é erro", "falhou: %w", []any{"texto"}},
		{"%w e %w sem erro", "%w e %w", []any{"a", io.EOF}},
		{"erro em %v não embrulha", "falhou: %v", []any{io.EOF}},
		{"erro em %s não embrulha", "falhou: %s", []any{custom}},
		{"erro em %q", "falhou: %q", []any{other}},
		{"argumento faltando", "faltou %d e %s", []any{1}},
		{"argumento sobrando", "sobrou %d", []any{1, 2}},
		{"porcento literal", "100%% pronto", nil},
		{"porcento sem verbo", "100%", nil},
		{"verbo inválido", "x %z", []any{1}},
		{"índice inválido", "%[3]d", []any{1}},
		{"largura com asterisco", "%*d|%-*s|", []any{5, 42, 3, "a"}},
		{"verbos de número", "%x %o %b %e %.2f %t %c %U", []any{255, 8, 5, 1.5, 3.14159, true, 'á', 'á'}},
		{"%+v e %#v", "%+v %#v", []any{struct{ A int }{1}, []string{"a"}}},
		{"texto acentuado", "não foi possível ler a coleção %q: %w", []any{"Ação", io.ErrUnexpectedEOF}},
		{"%T de erro", "%T e %T: %w", []any{io.EOF, custom, io.EOF}},
		{"%x e %X de texto e de erro", "%x %X %x", []any{"abc", []byte("z"), other}},
		{"largura e precisão em texto", "%5.2s|%-8q|%08.3f|%+d", []any{"abcdef", "x", 3.14159, 4}},
		{"largura por índice", "%[2]*[1]d|%[1]d", []any{7, 5}},
		{"erro que implementa Format", "%v %+v %s: %w", []any{formatter{}, formatter{}, formatter{}, formatter{}}},
		{"Format dentro de fmt.Errorf", "%+v", []any{fmt.Errorf("a: %w", formatter{})}},
		{"nil em %v e %d", "%v %d %s", []any{nil, nil, nil}},
		{"dois %w com nil", "%w %w", []any{nil, nil}},
		{"%w com nil e com erro", "%w %w", []any{nil, io.EOF}},
		{"String que entra em pânico", "%s", []any{panickingStringer{}}},
		{"Error que entra em pânico em %v", "%v", []any{panickingError{}}},
		{"Error que entra em pânico em %w", "x: %w", []any{panickingError{}}},
		{"o mesmo erro em %w e %v", "%[1]w %[1]v %[2]w", []any{io.EOF, os.ErrPermission}},
		{"%w e o mesmo por índice", "%w %[1]w", []any{custom}},
		{"verbo estranho", "%!", nil},
		{"porcento com largura", "%5%|%-3%", nil},
		{"índice zero e sem fecho", "%[0]d %[1d", []any{1}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			want := fmt.Errorf(c.format, c.args...)
			got := Errorf(c.format, c.args...)

			if got.Error() != want.Error() {
				t.Errorf("Error() = %q, fmt.Errorf dá %q", got.Error(), want.Error())
			}
			if g, q := fmt.Sprintf("%v|%s|%q|%+v", got, got, got, got), fmt.Sprintf("%v|%s|%q|%+v", want, want, want, want); g != q {
				t.Errorf("formatado = %q, fmt.Errorf dá %q", g, q)
			}
			if g, q := errors.Unwrap(got), errors.Unwrap(want); g != q {
				t.Errorf("errors.Unwrap = %v, fmt.Errorf dá %v", g, q)
			}
			gSingle, gHasSingle, gMulti, gHasMulti := unwrapCauses(got)
			qSingle, qHasSingle, qMulti, qHasMulti := unwrapCauses(want)
			if gSingle != qSingle || gHasSingle != qHasSingle || gHasMulti != qHasMulti || !slices.Equal(gMulti, qMulti) {
				t.Errorf("cadeia = (%v, %v, %v, %v), fmt.Errorf dá (%v, %v, %v, %v)",
					gSingle, gHasSingle, gMulti, gHasMulti, qSingle, qHasSingle, qMulti, qHasMulti)
			}
			for _, target := range targets {
				if g, q := errors.Is(got, target), errors.Is(want, target); g != q {
					t.Errorf("errors.Is(_, %v) = %v, fmt.Errorf dá %v", target, g, q)
				}
			}
			var gAs, qAs *testError
			if g, q := errors.As(got, &gAs), errors.As(want, &qAs); g != q || gAs != qAs {
				t.Errorf("errors.As = %v (%v), fmt.Errorf dá %v (%v)", g, gAs, q, qAs)
			}
		})
	}
}

// Errorf copia os argumentos: quem passou uma fatia com ... e a reaproveita
// não muda a mensagem que Localize remontará depois.
func TestErrorfCopiesArgs(t *testing.T) {
	registerTestTranslations()
	args := []any{"a.txt"}
	err := Errorf("teste i18n: abrir %q", args...)
	args[0] = "b.txt"
	if got, want := Localize(err, En), `test i18n: open "a.txt"`; got != want {
		t.Errorf("Localize = %q, quer %q", got, want)
	}
}

func TestNewMatchesErrorsNew(t *testing.T) {
	for _, text := range []string{"", "fluxo interrompido", "100% pronto", "não encontrado\ncom quebra"} {
		got, want := New(text), errors.New(text)
		if got.Error() != want.Error() {
			t.Errorf("New(%q).Error() = %q, errors.New dá %q", text, got.Error(), want.Error())
		}
		if errors.Unwrap(got) != nil {
			t.Errorf("errors.Unwrap(New(%q)) = %v, quer nil", text, errors.Unwrap(got))
		}
	}
}

// New serve de sentinela: cada chamada é um erro distinto, igual só a si
// mesmo, e reconhecido por errors.Is pela cadeia — inclusive embrulhado por
// Errorf ou por fmt.Errorf.
func TestNewHasUniqueIdentity(t *testing.T) {
	a, b := New("teste i18n: interrompido"), New("teste i18n: interrompido")
	if a == b || errors.Is(a, b) || errors.Is(b, a) {
		t.Error("dois New com o mesmo texto são o mesmo erro")
	}
	if !errors.Is(a, a) {
		t.Error("errors.Is(a, a) = false")
	}
	var copied error = a
	if copied != a {
		t.Error("a cópia da interface não é == ao original")
	}
	for _, wrapped := range []error{
		Errorf("rodar: %w", a),
		fmt.Errorf("rodar: %w", a),
		Errorf("%w e %w", io.EOF, a),
		errors.Join(io.EOF, Errorf("x: %w", a)),
	} {
		if !errors.Is(wrapped, a) {
			t.Errorf("errors.Is(%q, sentinela) = false", wrapped)
		}
		if errors.Is(wrapped, b) {
			t.Errorf("errors.Is(%q, outra sentinela de mesmo texto) = true", wrapped)
		}
	}
}

var registerTestOnce sync.Once

// registerTestTranslations põe no catálogo as traduções dos testes deste arquivo. As
// chaves começam com "teste i18n:" para não colidir com as do catálogo de
// verdade, que o teste de cobertura carrega no mesmo binário.
func registerTestTranslations() {
	registerTestOnce.Do(func() {
		Register(En, map[string]string{
			"teste i18n: abrir %q":           "test i18n: open %q",
			"teste i18n: abrir %q: %w":       "test i18n: open %q: %w",
			"teste i18n: ler %d bytes: %w":   "test i18n: read %d bytes: %w",
			"teste i18n: interrompido":       "test i18n: interrupted",
			"teste i18n: falhou com %v":      "test i18n: failed with %v",
			"teste i18n: %s de %s":           "test i18n: %[2]s's %[1]s",
			"teste i18n: %w; depois %w":      "test i18n: %w; then %w",
			"teste i18n: %d resultados":      "test i18n: %d results",
			"teste i18n: 100%% pronto":       "test i18n: 100%% done",
			"teste i18n: sem tradução em es": "test i18n: no Spanish translation",
			"teste i18n: falhou com %v (%T)": "test i18n: failed with %v (%T)",
			"teste i18n: %w ao abrir %q":     "test i18n: opening %[2]q: %[1]w",
		})
		Register(Es, map[string]string{
			"teste i18n: abrir %q":         "prueba i18n: abrir %q",
			"teste i18n: abrir %q: %w":     "prueba i18n: abrir %q: %w",
			"teste i18n: ler %d bytes: %w": "prueba i18n: leer %d bytes: %w",
			"teste i18n: interrompido":     "prueba i18n: interrumpido",
			"teste i18n: %d resultados":    "prueba i18n: %d resultados",
		})
	})
}

// nilPanicError é um erro de fora que entra em pânico no Error() quando nil, como
// tantos tipos de ponteiro.
type nilPanicError struct{ s string }

func (e *nilPanicError) Error() string { return e.s }

// cycleError é um erro de fora cujo Unwrap dá voltas.
type cycleError struct{}

func (c *cycleError) Error() string { return "ciclo" }
func (c *cycleError) Unwrap() error { return c }

func TestLocalizeTranslatesChain(t *testing.T) {
	registerTestTranslations()
	sentinel := New("teste i18n: interrompido")
	var nilPtr *nilPanicError
	inner := Errorf("teste i18n: ler %d bytes: %w", 3, io.EOF)

	cases := []struct {
		name string
		err  error
		en   string
		es   string
	}{
		{"nil", nil, "", ""},
		{"de fora fica como está", io.EOF, "EOF", "EOF"},
		{"sentinela", sentinel, "test i18n: interrupted", "prueba i18n: interrumpido"},
		{
			"cadeia de dois elos",
			Errorf("teste i18n: abrir %q: %w", "a.txt", inner),
			`test i18n: open "a.txt": test i18n: read 3 bytes: EOF`,
			`prueba i18n: abrir "a.txt": prueba i18n: leer 3 bytes: EOF`,
		},
		{
			"erro em %v é traduzido também",
			Errorf("teste i18n: falhou com %v", sentinel),
			"test i18n: failed with test i18n: interrupted",
			// Sem a frase de fora em es, só a de dentro muda.
			"teste i18n: falhou com prueba i18n: interrumpido",
		},
		{
			"ordem das palavras muda com %[n]",
			Errorf("teste i18n: %s de %s", "corpo", "pedido"),
			"test i18n: pedido's corpo",
			"teste i18n: corpo de pedido",
		},
		{
			"dois %w",
			Errorf("teste i18n: %w; depois %w", sentinel, inner),
			"test i18n: test i18n: interrupted; then test i18n: read 3 bytes: EOF",
			"teste i18n: prueba i18n: interrumpido; depois prueba i18n: leer 3 bytes: EOF",
		},
		{
			"fmt.Errorf de fora embrulhando um deste pacote",
			fmt.Errorf("pacote antigo: %w", inner),
			"pacote antigo: test i18n: read 3 bytes: EOF",
			"pacote antigo: prueba i18n: leer 3 bytes: EOF",
		},
		{
			"fmt.Errorf de fora com dois %w",
			fmt.Errorf("%w | %w", sentinel, inner),
			"test i18n: interrupted | test i18n: read 3 bytes: EOF",
			"prueba i18n: interrumpido | prueba i18n: leer 3 bytes: EOF",
		},
		{
			// O erro de fora não diz onde pôs a causa: a troca é pelo texto,
			// na última ocorrência, que é onde o "contexto: %w" de sempre a
			// põe. Com o texto repetido ela pode errar o lugar — o preço de
			// não converter o pacote, que Errorf resolveria.
			"fmt.Errorf de fora com o texto da causa repetido",
			fmt.Errorf("%s: %w", "teste i18n: interrompido", sentinel),
			"teste i18n: interrompido: test i18n: interrupted",
			"teste i18n: interrompido: prueba i18n: interrumpido",
		},
		{
			"errors.Join",
			errors.Join(sentinel, io.EOF, nil, inner),
			"test i18n: interrupted\nEOF\ntest i18n: read 3 bytes: EOF",
			"prueba i18n: interrumpido\nEOF\nprueba i18n: leer 3 bytes: EOF",
		},
		{
			"errors.Join dentro de Errorf",
			Errorf("teste i18n: falhou com %v", errors.Join(sentinel, io.EOF)),
			"test i18n: failed with test i18n: interrupted\nEOF",
			"teste i18n: falhou com prueba i18n: interrumpido\nEOF",
		},
		{
			"tradução ausente cai no português",
			Errorf("teste i18n: sem catálogo nenhum: %w", sentinel),
			"teste i18n: sem catálogo nenhum: test i18n: interrupted",
			"teste i18n: sem catálogo nenhum: prueba i18n: interrumpido",
		},
		{
			"tradução só em um idioma",
			New("teste i18n: sem tradução em es"),
			"test i18n: no Spanish translation",
			"teste i18n: sem tradução em es",
		},
		{"porcento", Errorf("teste i18n: 100%% pronto"), "test i18n: 100% done", "teste i18n: 100% pronto"},
		{
			"ponteiro nil de erro como argumento",
			Errorf("teste i18n: falhou com %v", nilPtr),
			"test i18n: failed with <nil>",
			"teste i18n: falhou com <nil>",
		},
		{"cadeia que dá voltas", fmt.Errorf("x: %w", &cycleError{}), "x: ciclo", "x: ciclo"},
		{
			// %T mostra o tipo do erro, que a tradução não pode trocar.
			"%T de um erro traduzido",
			Errorf("teste i18n: falhou com %v (%T)", sentinel, sentinel),
			"test i18n: failed with test i18n: interrupted (*i18n.simpleError)",
			"teste i18n: falhou com prueba i18n: interrumpido (*i18n.simpleError)",
		},
		{
			"%w trocado de lugar por índice",
			Errorf("teste i18n: %w ao abrir %q", sentinel, "a.txt"),
			`test i18n: opening "a.txt": test i18n: interrupted`,
			`teste i18n: prueba i18n: interrumpido ao abrir "a.txt"`,
		},
		{
			"elo de fora no meio da cadeia",
			Errorf("teste i18n: abrir %q: %w", "a.txt", fmt.Errorf("pacote antigo: %w", sentinel)),
			`test i18n: open "a.txt": pacote antigo: test i18n: interrupted`,
			`prueba i18n: abrir "a.txt": pacote antigo: prueba i18n: interrumpido`,
		},
		{
			"argumento que entra em pânico ao formatar",
			Errorf("teste i18n: falhou com %v", panickingError{}),
			"test i18n: failed with %!v(PANIC=Error method: Error em pânico)",
			"teste i18n: falhou com %!v(PANIC=Error method: Error em pânico)",
		},
		{
			"erro de fora com Format próprio",
			Errorf("teste i18n: falhou com %v", formatter{}),
			"test i18n: failed with formatador",
			"teste i18n: falhou com formatador",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Localize(c.err, En); got != c.en {
				t.Errorf("Localize(en) = %q, quer %q", got, c.en)
			}
			if got := Localize(c.err, Es); got != c.es {
				t.Errorf("Localize(es) = %q, quer %q", got, c.es)
			}
			// Em português, e num idioma sem catálogo, é o Error() de sempre.
			want := ""
			if c.err != nil {
				want = c.err.Error()
			}
			for _, l := range []Locale{PtBR, "fr", ""} {
				if got := Localize(c.err, l); got != want {
					t.Errorf("Localize(%q) = %q, quer o Error() %q", l, got, want)
				}
			}
		})
	}
}

// Um Error() que entra em pânico numa causa de fora não derruba Localize.
func TestLocalizeDoesNotPanic(t *testing.T) {
	registerTestTranslations()
	var nilPtr *nilPanicError
	err := errors.Join(New("teste i18n: interrompido"), nilPtr)
	got := Localize(err, En)
	if got == "" {
		t.Error("Localize devolveu vazio")
	}
}

// Uma cadeia de mil elos — deste pacote, de fora ou de um tipo que devolve a
// si mesmo — não estoura a pilha nem trava: os primeiros elos saem
// traduzidos, e o que passa do limite de profundidade sai em português.
func TestLocalizeHandlesDeepChain(t *testing.T) {
	registerTestTranslations()
	sentinel := New("teste i18n: interrompido")
	local, external := sentinel, sentinel
	for i := range 1000 {
		local = Errorf("teste i18n: abrir %q: %w", strconv.Itoa(i), local)
		external = fmt.Errorf("elo %d: %w", i, external)
	}
	start := time.Now()
	if got := Localize(local, En); !strings.HasPrefix(got, `test i18n: open "999": test i18n: open "998"`) ||
		!strings.HasSuffix(got, "teste i18n: interrompido") {
		t.Errorf("Localize(mil elos daqui) = %.80q…", got)
	}
	if got := Localize(external, Es); !strings.HasPrefix(got, "elo 999: elo 998") {
		t.Errorf("Localize(mil elos de fora) = %.80q…", got)
	}
	if got := Localize(Errorf("teste i18n: falhou com %v", &cycleError{}), En); got != "test i18n: failed with ciclo" {
		t.Errorf("Localize(ciclo) = %q", got)
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("Localize levou %v nas cadeias profundas", d)
	}
	if !errors.Is(local, sentinel) || !errors.Is(external, sentinel) {
		t.Error("errors.Is não acha a sentinela no fundo da cadeia de mil elos")
	}
}

func TestTTranslatesAndFormats(t *testing.T) {
	registerTestTranslations()
	cases := []struct {
		l      Locale
		format string
		args   []any
		want   string
	}{
		{PtBR, "teste i18n: %d resultados", []any{3}, "teste i18n: 3 resultados"},
		{En, "teste i18n: %d resultados", []any{3}, "test i18n: 3 results"},
		{Es, "teste i18n: %d resultados", []any{3}, "prueba i18n: 3 resultados"},
		{PtBR, "teste i18n: 100%% pronto", nil, "teste i18n: 100% pronto"},
		{En, "teste i18n: 100%% pronto", nil, "test i18n: 100% done"},
		{En, "teste i18n: falhou com %v", []any{New("teste i18n: interrompido")}, "test i18n: failed with test i18n: interrupted"},
		{En, "teste i18n: sem catálogo %s", []any{"x"}, "teste i18n: sem catálogo x"},
		{"fr", "teste i18n: %d resultados", []any{3}, "teste i18n: 3 resultados"},
		{En, "sem verbo e sem tradução", nil, "sem verbo e sem tradução"},
	}
	for _, c := range cases {
		if got := T(c.l, c.format, c.args...); got != c.want {
			t.Errorf("T(%q, %q) = %q, quer %q", c.l, c.format, got, c.want)
		}
	}
	ctx := WithLocale(t.Context(), Es)
	if got, want := Tc(ctx, "teste i18n: %d resultados", 2), "prueba i18n: 2 resultados"; got != want {
		t.Errorf("Tc(es) = %q, quer %q", got, want)
	}
	if got, want := Tc(t.Context(), "teste i18n: %d resultados", 2), "teste i18n: 2 resultados"; got != want {
		t.Errorf("Tc(sem idioma) = %q, quer %q", got, want)
	}
}

// O texto de New não é formato: um % sai como está em português e na
// tradução, sem %!(NOVERB).
func TestNewDoesNotFormat(t *testing.T) {
	err := New("teste i18n: 50% de %s")
	if got := Localize(err, En); got != "teste i18n: 50% de %s" {
		t.Errorf("Localize = %q", got)
	}
	if strings.Contains(err.Error(), "!") {
		t.Errorf("Error() = %q", err.Error())
	}
}
