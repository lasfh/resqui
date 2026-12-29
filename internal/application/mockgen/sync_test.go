package mockgen

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// Garante que os nomes prometidos pelo prompt existem em
// internal/adapter/outbound/mockjs/preludio.js (lido como texto para evitar
// acoplamento ao sandbox).

const preludePath = "../../adapter/outbound/mockjs/preludio.js"

var streamNames = []string{"ctx.sse", "ctx.websocket", "ctx.connections", "onMessage", "onClose", "lastEventId", "comment",
	"setTimeout", "setInterval", "clearTimeout", "clearInterval"}

// promptDeniedAPIs são definidas no prelúdio apenas para lançar TypeError orientativo.
var promptDeniedAPIs = []string{"ws.on", "ws.addEventListener", "ws.onmessage", "stream.write", "res.write"}

func readPrelude(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(preludePath)
	if err != nil {
		t.Fatalf("ler o prelúdio do trabalhador: %v", err)
	}
	// As linhas de comentário saem: um nome citado só num comentário não
	// está definido.
	var lines []string
	for line := range strings.Lines(string(b)) {
		if !strings.HasPrefix(strings.TrimSpace(line), "//") {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "")
}

// isDefined diz se o prelúdio define o nome de alguma das formas com que um
// membro ou uma global nasce em JavaScript: a chave em texto de um
// defineProperty ou de um ajudante ('nome'), a função com nome, a atribuição
// a uma propriedade (.nome =), a chave de um objeto literal (nome:) ou um
// acessor (get nome()).
func isDefined(prelude, name string) bool {
	n := regexp.QuoteMeta(name)
	return regexp.MustCompile(`['"]` + n + `['"]` +
		`|\bfunction\s+` + n + `\s*\(` +
		`|\.` + n + `\s*=[^=]` +
		`|[{,]\s*` + n + `\s*:` +
		`|\bget\s+` + n + `\s*\(`).MatchString(prelude)
}

// memberName é o nome depois do último ponto: ctx.sse → sse.
func memberName(name string) string {
	return name[strings.LastIndexByte(name, '.')+1:]
}

// streamingSection é a seção "Streaming handlers" do prompt.
func streamingSection(t *testing.T, p string) string {
	t.Helper()
	i := strings.Index(p, "# Streaming handlers")
	j := strings.Index(p, "# What the sandbox does not have")
	if i < 0 || j < i {
		t.Fatal("o prompt de sistema não tem a seção dos fluxos antes da do que não existe")
	}
	return p[i:j]
}

func TestPromptAndPreludeShareSameNames(t *testing.T) {
	p := SystemPrompt()
	prelude := readPrelude(t)
	for _, name := range streamNames {
		if !strings.Contains(p, name) {
			t.Errorf("o prompt de sistema não fala de %s", name)
		}
		if !isDefined(prelude, memberName(name)) {
			t.Errorf("o prompt de sistema diz que %s existe, e o prelúdio do trabalhador (%s) não o define", name, preludePath)
		}
	}

	// E todo membro de stream, ws e ctx que a seção dos fluxos cita — nos
	// textos e nos exemplos —, menos os que ela diz não existir: um membro
	// novo escrito no prompt entra na conferência sem ninguém lembrar desta
	// lista.
	denied := map[string]bool{}
	for _, f := range promptDeniedAPIs {
		denied[f] = true
	}
	section := streamingSection(t, p)
	seen := map[string]bool{}
	for _, m := range regexp.MustCompile(`\b(stream|ws|ctx)\.([A-Za-z_$][\w$]*)`).FindAllStringSubmatch(section, -1) {
		name := m[1] + "." + m[2]
		if denied[name] || seen[name] {
			continue
		}
		seen[name] = true
		if !isDefined(prelude, m[2]) {
			t.Errorf("a seção dos fluxos do prompt usa %s, e o prelúdio do trabalhador (%s) não define %q", name, preludePath, m[2])
		}
	}
	if len(seen) < 15 {
		t.Errorf("a seção dos fluxos cita só %d membros de stream, ws e ctx: a leitura dela quebrou", len(seen))
	}
}

// As formas que não existem estão na frase que diz isso, e não soltas pelo
// prompt como se existissem; e as listas do que não existe não voltaram a
// negar o que agora existe.
func TestPromptDeniesMissingAPIs(t *testing.T) {
	p := SystemPrompt()
	i := strings.Index(p, "There is no ws.")
	if i < 0 {
		t.Fatal(`o prompt não tem a frase "There is no …" das formas que não existem`)
	}
	sentence := p[i : i+strings.IndexByte(p[i:], ':')]
	for _, f := range promptDeniedAPIs {
		if !strings.Contains(sentence, f) {
			t.Errorf("a frase das formas que não existem não cita %s: %q", f, sentence)
		}
	}
	missing := p[strings.Index(p, "These do not exist:"):]
	missing = missing[:strings.Index(missing, ". ")]
	for _, exists := range []string{"setTimeout", "setInterval", "WebSocket,"} {
		if strings.Contains(missing, exists) {
			t.Errorf("a lista do que não existe ainda nega %q: %q", exists, missing)
		}
	}
	for _, want := range []string{"a WebSocket or HTTP client", "queueMicrotask", "fetch"} {
		if !strings.Contains(missing, want) {
			t.Errorf("a lista do que não existe perdeu %q: %q", want, missing)
		}
	}
	if strings.Contains(p, "no timers") || strings.Contains(p, "nothing to wait for") {
		t.Error("o prompt ainda diz que não há temporizador")
	}
}

// O prompt de sistema descreve as três formas e o que vem no contexto, sem o
// tipo de um alvo: os exemplos do contrato (1, 3, 5 e 6) estão nele, com as
// regras que o modelo erraria sem elas.
func TestPromptIncludesStreaming(t *testing.T) {
	p := SystemPrompt()
	for _, want := range []string{
		"# Streaming handlers (server-sent events and WebSocket)",
		"before the first await",
		"{ status: 204 }",
		"transport: server-sent events", "transport: websocket",
		"stream.send({ event: 'tick', id: String(n), data: { n } })", // exemplo 1
		"ws.onMessage((msg) => ws.send(msg))",                        // exemplo 3
		"for (const c of ctx.connections())",                         // exemplo 5
		"readyAt: Date.now() + 5000",                                 // exemplo 6
		"store a deadline taken from Date.now() in ctx.state",
		"await new Promise((r) => setTimeout(r, ms))",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("o prompt de sistema não tem %q", want)
		}
	}
	// A seção dos fluxos vem depois do objeto devolvido e antes do que não
	// existe.
	if a, b := strings.Index(p, "The returned object:"), strings.Index(p, "# Streaming handlers"); a < 0 || b < a {
		t.Error("a seção dos fluxos não vem depois do objeto devolvido")
	}
}

// promptExamples são os blocos ```js do prompt que começam com um
// comentário: os exemplos de mock, e não a forma do manipulador.
func promptExamples(p string) []string {
	var examples []string
	for _, m := range regexp.MustCompile("(?s)```js\n(.*?)```").FindAllStringSubmatch(p, -1) {
		if strings.HasPrefix(m[1], "//") {
			examples = append(examples, m[1])
		}
	}
	return examples
}

// Um mock tem método e caminho fixos (internal/adapter/outbound/mockserver/rota.go),
// então exemplos que ramificam por req.method precisam documentar as rotas.
func TestPromptExamplesDeclareTheirRoutes(t *testing.T) {
	examples := promptExamples(SystemPrompt())
	if len(examples) < 4 {
		t.Fatalf("o prompt tem %d exemplos comentados; a leitura dos blocos quebrou", len(examples))
	}
	route := regexp.MustCompile(`\b(GET|POST|PUT|PATCH|DELETE) /[^\s,.:;]*`)
	branches := 0
	for _, ex := range examples {
		firstLine, _, _ := strings.Cut(ex, "\n")
		methods := regexp.MustCompile(`req\.method === '([A-Z]+)'`).FindAllStringSubmatch(ex, -1)
		if len(methods) > 0 {
			branches++
			routes := route.FindAllStringSubmatch(firstLine, -1)
			if len(routes) < 2 || !strings.Contains(firstLine, "same handle") {
				t.Errorf("o exemplo ramifica por req.method e a primeira linha não diz as duas rotas com o mesmo handle: %q", firstLine)
			}
			for _, m := range methods {
				if !strings.Contains(firstLine, m[1]+" /") {
					t.Errorf("o exemplo trata %s e a primeira linha não diz a rota dele: %q", m[1], firstLine)
				}
			}
		}
		for _, m := range regexp.MustCompile(`req\.params\.(\w+)`).FindAllStringSubmatch(ex, -1) {
			if !strings.Contains(firstLine, "{{"+m[1]+"}}") {
				t.Errorf("o exemplo lê req.params.%s e a primeira linha não diz a rota com {{%s}}: %q", m[1], m[1], firstLine)
			}
		}
	}
	if branches == 0 {
		t.Error("nenhum exemplo ramifica por req.method: o do processamento demorado sumiu ou a leitura quebrou")
	}
}

// Na recarga o cliente recebe 1012, mas onClose não roda porque o runtime é
// recriado (internal/adapter/outbound/mockjs).
func TestPromptDoesNotPromiseOnCloseOnReload(t *testing.T) {
	p := SystemPrompt()
	line := func(prefix string) string {
		i := strings.Index(p, prefix)
		if i < 0 {
			t.Fatalf("o prompt não tem a linha %q", prefix)
		}
		l, _, _ := strings.Cut(p[i:], "\n")
		return l
	}
	ws := line("- ws.onClose(fn)")
	if strings.Contains(ws, "1012") {
		t.Errorf("a linha do ws.onClose ainda diz que ele recebe 1012: %q", ws)
	}
	for _, l := range []string{ws, line("- stream.onClose(fn)")} {
		if !strings.Contains(l, "except when the code changes or the mock restarts") &&
			!strings.Contains(l, "does not run when the code changes or the mock restarts") {
			t.Errorf("a linha não diz que o onClose não roda quando o código muda: %q", l)
		}
	}
	limits := line("Limits:")
	for _, want := range []string{"1012", "without calling their onClose", "the state is reset"} {
		if !strings.Contains(limits, want) {
			t.Errorf("os limites não dizem %q: %q", want, limits)
		}
	}
}
