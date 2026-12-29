package script

import (
	"context"
	"io/fs"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dop251/goja"

	"github.com/lasfh/resqui/internal/domain/i18n"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

// testLocales são os três idiomas, na ordem das colunas das tabelas.
var testLocales = [...]i18n.Locale{i18n.PtBR, i18n.En, i18n.Es}

// errorMessage é o texto que o usuário lê de uma execução que parou.
func errorMessage(out *Output) string {
	if out.Err == nil {
		return "<sem erro>"
	}
	return out.Err.Message
}

// consoleMessage é a última linha do console.
func consoleMessage(out *Output) string {
	if len(out.Console) == 0 {
		return "<console vazio>"
	}
	return out.Console[len(out.Console)-1].Message
}

// Cada caminho representativo sai igual ao de hoje em pt-BR e traduzido em en
// e es: as mensagens do lado Go (catálogo) e as do lado JavaScript (o
// dicionário do bootstrap), inclusive a de um erro de Go levado ao script
// (throwErr) e a do laço de eventos, que lê o idioma do contexto.
func TestMessagesInExecutionLocale(t *testing.T) {
	cases := []struct {
		name    string
		code    string
		timeout time.Duration
		read    func(*Output) string
		texts   [3]string // pt-BR, en, es
	}{
		{"limite do bootstrap", `for (let i = 0; i <= 10000; i++) pm.test('t' + i);`, 0, errorMessage, [3]string{
			"pm.test: limite de 10000 testes por script excedido",
			"pm.test: limit of 10000 tests per script exceeded",
			"pm.test: se superó el límite de 10000 pruebas por script",
		}},
		{"recurso não suportado no bootstrap", `require('fs')`, 0, errorMessage, [3]string{
			"o módulo 'fs' do sandbox do Postman ainda não é suportado pelo Resqui",
			"the Postman sandbox module 'fs' is not supported by Resqui yet",
			"el módulo 'fs' del sandbox de Postman aún no es compatible con Resqui",
		}},
		{"argumento inválido com dois valores", `crypto.subtle.digest('MD4', new Uint8Array(1)).catch((e) => console.log(e.message))`, 0, consoleMessage, [3]string{
			`crypto.subtle.digest: o algoritmo "MD4" não é suportado pelo Resqui (use SHA-1, SHA-256, SHA-384 ou SHA-512)`,
			`crypto.subtle.digest: the "MD4" algorithm is not supported by Resqui (use SHA-1, SHA-256, SHA-384 or SHA-512)`,
			`crypto.subtle.digest: el algoritmo "MD4" no es compatible con Resqui (usa SHA-1, SHA-256, SHA-384 o SHA-512)`,
		}},
		{"dado que não é bytes", `crypto.subtle.digest('SHA-256', 'texto').catch((e) => console.log(e.message))`, 0, consoleMessage, [3]string{
			"crypto.subtle.digest: os dados devem ser um ArrayBuffer, um array tipado ou um Buffer",
			"crypto.subtle.digest: the data must be an ArrayBuffer, a typed array or a Buffer",
			"crypto.subtle.digest: los datos deben ser un ArrayBuffer, un array tipado o un Buffer",
		}},
		{"formatação do console", `console.log(new Array(150).fill(0))`, 0, func(out *Output) string {
			m := consoleMessage(out)
			return m[strings.LastIndex(m, ", ")+2:]
		}, [3]string{"... mais 50]", "... 50 more]", "... 50 más]"}},
		{"recurso indisponível do host", `pm.sendRequest('http://exemplo.invalid/', (e) => console.log(e.message))`, 0, consoleMessage, [3]string{
			"pm.sendRequest não está disponível nesta execução",
			"pm.sendRequest is not available in this execution",
			"pm.sendRequest no está disponible en esta ejecución",
		}},
		{"erro de Go levado ao script", `require('csv-parse/lib/sync')('a', {delimiter: 'ab'})`, 0, errorMessage, [3]string{
			"ler csv: o delimitador deve ter um caractere",
			"read csv: the delimiter must be one character",
			"leer csv: el delimitador debe tener un carácter",
		}},
		{"laço de eventos", `setTimeout('1 + 1', 1)`, 0, errorMessage, [3]string{
			"o primeiro argumento do temporizador deve ser uma função",
			"the first argument of the timer must be a function",
			"el primer argumento del temporizador debe ser una función",
		}},
		{"promise que nunca resolve", `await new Promise(() => {})`, 0, errorMessage, [3]string{
			"o script terminou esperando (await) uma promise que nunca é resolvida",
			"the script ended while waiting (await) for a promise that never resolves",
			"el script terminó esperando (await) una promesa que nunca se resuelve",
		}},
		{"prazo estourado", `for (;;) {}`, 50 * time.Millisecond, errorMessage, [3]string{
			"o script não terminou em 50ms e foi interrompido",
			"the script did not finish within 50ms and was interrupted",
			"el script no terminó en 50ms y se interrumpió",
		}},
		{"parte do resultado perdida", `pm.test('antes', () => {}); Array.prototype.toJSON = () => 1; Object.freeze(Array.prototype);`, 0, errorMessage, [3]string{
			"o script deixou o sandbox num estado em que não dá para recolher: os objetos embutidos do JavaScript (o script os congelou depois de alterá-los); os testes; as variáveis",
			"the script left the sandbox in a state where these cannot be collected: the JavaScript built-in objects (the script froze them after changing them); the tests; the variables",
			"el script dejó el sandbox en un estado en el que no se puede recoger: los objetos integrados de JavaScript (el script los congeló después de modificarlos); las pruebas; las variables",
		}},
	}
	for _, c := range cases {
		for i, l := range testLocales {
			t.Run(c.name+"/"+string(l), func(t *testing.T) {
				in := testInput(c.code)
				in.Locale = l
				if c.timeout > 0 {
					in.Timeout = c.timeout
				}
				if got := c.read(testEngine.Run(context.Background(), in)); got != c.texts[i] {
					t.Errorf("mensagem:\n obtida   %q\n esperada %q", got, c.texts[i])
				}
			})
		}
	}
}

// Sem Locale, vale o idioma do contexto: é o caminho de quem só repassa o
// contexto do pedido. Sem nada nos dois, pt-BR — o que mantém os testes de
// hoje. Um Locale fora dos suportados é lido como preferência declarada.
func TestLocaleFallsBackToContext(t *testing.T) {
	cases := []struct {
		name     string
		ctxLoc   i18n.Locale
		inputLoc i18n.Locale
		expected string
	}{
		{"nada em lugar nenhum", "", "", "promise rejeitada sem motivo"},
		{"só o contexto", i18n.Es, "", "promesa rechazada sin motivo"},
		{"Input vence o contexto", i18n.Es, i18n.En, "promise rejected without a reason"},
		{"preferência com região", "", "es-MX", "promesa rechazada sin motivo"},
		{"idioma não suportado", "", "fr", "promise rejected without a reason"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			if c.ctxLoc != "" {
				ctx = i18n.WithLocale(ctx, c.ctxLoc)
			}
			in := testInput(`pm.test('rejeita', () => Promise.reject(null))`)
			in.Locale = c.inputLoc
			out := testEngine.Run(ctx, in)
			if len(out.Tests) != 1 || out.Tests[0].Error == nil {
				t.Fatalf("testes: %+v (erro %v)", out.Tests, out.Err)
			}
			if got := out.Tests[0].Error.Message; got != c.expected {
				t.Errorf("mensagem %q, esperava %q", got, c.expected)
			}
		})
	}
}

// rejectingSender devolve um erro do i18n e guarda o idioma que chegou no
// contexto de Send.
type rejectingSender struct {
	mu     sync.Mutex
	locale i18n.Locale
}

func (s *rejectingSender) Send(ctx context.Context, _ Request) (*Response, error) {
	s.mu.Lock()
	s.locale = i18n.FromContext(ctx)
	s.mu.Unlock()
	return nil, i18n.New("a execução foi cancelada")
}

// O idioma chega a quem atende pm.sendRequest pelo contexto, e o erro que ele
// devolve é traduzido antes de chegar ao script.
func TestSendRequestReceivesLocaleAndTranslatesError(t *testing.T) {
	expected := [3]string{"a execução foi cancelada", "the execution was canceled", "la ejecución se canceló"}
	for i, l := range testLocales {
		t.Run(string(l), func(t *testing.T) {
			s := &rejectingSender{}
			e := New(Options{Sender: s})
			in := testInput(`pm.sendRequest('http://exemplo.invalid/', (e) => console.log(e.message))`)
			in.Locale = l
			out := e.Run(context.Background(), in)
			if got := consoleMessage(out); got != expected[i] {
				t.Errorf("mensagem %q, esperava %q", got, expected[i])
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.locale != l {
				t.Errorf("o Sender recebeu o idioma %q, esperava %q", s.locale, l)
			}
		})
	}
}

// A cadeia leva Chain.Locale a cada script, inclusive à mensagem de quem não
// chegou a rodar.
func TestChainInRequestedLocale(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	out := testEngine.RunChain(ctx, Chain{Event: EventTest, Locale: i18n.Es, Scripts: []Script{{Name: "s", Code: `1`}}})
	if len(out.Results) != 1 || out.Results[0].Err == nil {
		t.Fatalf("resultado: %+v", out.Results)
	}
	if got, want := out.Results[0].Err.Message, "la ejecución se canceló antes de que se ejecutara este script"; got != want {
		t.Errorf("mensagem %q, esperava %q", got, want)
	}

	out = testEngine.RunChain(context.Background(), Chain{Event: EventTest, Locale: i18n.En, Request: testInput("").Request,
		Scripts: []Script{{Name: "a", Code: `require('fs')`}}})
	if got, want := out.Err().Message, "the Postman sandbox module 'fs' is not supported by Resqui yet"; got != want {
		t.Errorf("mensagem %q, esperava %q", got, want)
	}
}

// CheckContext usa o idioma do contexto; Check continua em pt-BR. E
// ScriptError.Localize troca só a moldura da posição.
func TestCheckAndScriptErrorLocale(t *testing.T) {
	tooBig := strings.Repeat("x", MaxCodeSize+1)
	expected := [3]string{
		"o script tem 1048577 bytes; o limite é 1048576",
		"the script has 1048577 bytes; the limit is 1048576",
		"el script tiene 1048577 bytes; el límite es 1048576",
	}
	if e := Check(tooBig); e == nil || e.Message != expected[0] {
		t.Errorf("Check: %+v", e)
	}
	for i, l := range testLocales {
		if e := CheckContext(i18n.WithLocale(context.Background(), l), tooBig); e == nil || e.Message != expected[i] {
			t.Errorf("CheckContext em %s: %+v", l, e)
		}
	}

	e := &ScriptError{Name: "TypeError", Message: "x is not a function", Line: 3, Column: 7}
	positions := [3]string{
		"TypeError: x is not a function (linha 3, coluna 7)",
		"TypeError: x is not a function (line 3, column 7)",
		"TypeError: x is not a function (línea 3, columna 7)",
	}
	for i, l := range testLocales {
		if got := e.Localize(l); got != positions[i] {
			t.Errorf("Localize(%s) = %q, esperava %q", l, got, positions[i])
		}
	}
	if e.Error() != positions[0] {
		t.Errorf("Error() = %q", e.Error())
	}
}

// placeholderPattern é o {0}, {1}... de uma mensagem do bootstrap.
var placeholderPattern = regexp.MustCompile(`\{\d\}`)

// O dicionário do bootstrap tem as mesmas chaves, com as mesmas marcas, nos
// três idiomas; toda chave pedida em traduzir('...') existe, e toda chave do
// dicionário é usada em algum arquivo do bootstrap. É o teste de cobertura do
// lado JavaScript, que o de internal/domain/i18n (go/parser) não enxerga.
func TestBootstrapDictionary(t *testing.T) {
	source, err := bootstrapFS.ReadFile("js/01-textos.js")
	if err != nil {
		t.Fatal(err)
	}
	vm := goja.New()
	v, err := vm.RunString("(function () { const dados = {};\n" + string(source) +
		"\nreturn [dicionario('pt-BR'), dicionario('en'), dicionario('es'), dicionario('xx')]; })()")
	if err != nil {
		t.Fatalf("avaliar o dicionário: %v", err)
	}
	var dicts []map[string]string
	if err := vm.ExportTo(v, &dicts); err != nil {
		t.Fatal(err)
	}
	pt := dicts[0]
	if !maps.Equal(dicts[3], pt) {
		t.Error("idioma desconhecido devia cair no pt-BR")
	}
	for i, l := range testLocales[1:] {
		dict := dicts[i+1]
		for key, original := range pt {
			translation, ok := dict[key]
			if !ok || translation == "" {
				t.Errorf("%s: falta %q", l, key)
				continue
			}
			a := slices.Sorted(slices.Values(placeholderPattern.FindAllString(original, -1)))
			b := slices.Sorted(slices.Values(placeholderPattern.FindAllString(translation, -1)))
			if !slices.Equal(a, b) {
				t.Errorf("%s: %q tem as marcas %v; o pt-BR tem %v", l, key, b, a)
			}
		}
		for key := range dict {
			if _, ok := pt[key]; !ok {
				t.Errorf("%s: %q não existe no pt-BR", l, key)
			}
		}
	}

	callPattern := regexp.MustCompile(`traduzir\('([^']+)'`)
	var rest strings.Builder
	err = fs.WalkDir(bootstrapFS, "js", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || path == "js/01-textos.js" {
			return err
		}
		b, err := bootstrapFS.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range callPattern.FindAllStringSubmatch(string(b), -1) {
			if _, ok := pt[m[1]]; !ok {
				t.Errorf("%s pede a chave %q, que o dicionário não tem", path, m[1])
			}
		}
		rest.Write(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// As chaves de janela() e de parte() chegam a traduzir por variável: basta
	// que apareçam entre aspas em algum arquivo.
	for key := range pt {
		if !strings.Contains(rest.String(), "'"+key+"'") {
			t.Errorf("a chave %q não é usada em nenhum arquivo do bootstrap", key)
		}
	}
}

// traduzir não depende de método de protótipo: um script que trocou os de
// String e Array ainda recebe a mensagem do limite, no idioma pedido.
func TestTranslationResistsTamperedPrototypes(t *testing.T) {
	in := testInput(`
		String.prototype.replace = String.prototype.slice = String.prototype.charAt = function () { throw new Error('não'); };
		Array.prototype.join = function () { throw new Error('não'); };
		for (let i = 0; i <= 10000; i++) pm.environment.set('k', i);`)
	in.Locale = i18n.En
	out := testEngine.Run(context.Background(), in)
	if got, want := errorMessage(out), "pm.environment: limit of 10000 variable changes per script exceeded"; got != want {
		t.Errorf("mensagem %q, esperava %q", got, want)
	}
}
