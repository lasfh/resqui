package aihttp

import (
	"errors"
	"io"
	"runtime"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/i18n"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

// readEvents lê todos os eventos até o fim ou o erro.
func readEvents(s *SSE) ([]Event, error) {
	var evs []Event
	for {
		ev, err := s.Next()
		if err != nil {
			return evs, err
		}
		evs = append(evs, ev)
	}
}

func TestSSEReadsStandardEvents(t *testing.T) {
	stream := "\xef\xbb\xbf: comentário de abertura\n" +
		"event: response.created\n" +
		"data: {\"type\":\"response.created\"}\n" +
		"\n" +
		"id: 7\nretry: 1000\n" +
		"data:sem espaço\n" +
		"data:  dois espaços\n" +
		"data\n" +
		"\n" +
		"event: so-nome\n" +
		"\n" +
		"event: crlf\r\ndata: a\r\n\r\n" +
		"event: cr\rdata: b\r\r" +
		"desconhecido: x\n" +
		"data: [DONE]\n\n" +
		"event: error\ndata: {\"error\":{\"message\":\"m\"}}\n" // sem linha em branco: o corpo acaba
	evs, err := readEvents(NewSSE(strings.NewReader(stream), Limits{}))
	if err != io.EOF {
		t.Fatalf("erro = %v, queria io.EOF", err)
	}
	want := []Event{
		{Name: "response.created", Data: []byte(`{"type":"response.created"}`)},
		{Data: []byte("sem espaço\n dois espaços\n")},
		{Name: "crlf", Data: []byte("a")},
		{Name: "cr", Data: []byte("b")},
		{Data: []byte("[DONE]")},
		{Name: "error", Data: []byte(`{"error":{"message":"m"}}`)},
	}
	if len(evs) != len(want) {
		t.Fatalf("eventos = %q, queria %q", evs, want)
	}
	for i := range want {
		if evs[i].Name != want[i].Name || string(evs[i].Data) != string(want[i].Data) {
			t.Errorf("evento %d = %q %q, queria %q %q", i, evs[i].Name, evs[i].Data, want[i].Name, want[i].Data)
		}
	}
	if !evs[4].Done() || evs[0].Done() {
		t.Error("Done não reconhece o [DONE]")
	}
}

func TestSSEErrorEventInStream(t *testing.T) {
	// Sequência do LM Studio com prompt maior que a janela: HTTP 200 e event: error sem [DONE].
	stream := "data: {\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"reasoning_content\":\"\\n\"}}]}\n\n" +
		"event: error\n" +
		"data: {\"error\":{\"message\":\"The number of tokens to keep from the initial prompt is greater than the context length.\"},\"message\":\"The number of tokens to keep from the initial prompt is greater than the context length.\"}\n\n"
	s := NewSSE(strings.NewReader(stream), Limits{})
	ev, err := s.Next()
	if err != nil || ev.Name != "" {
		t.Fatalf("primeiro evento = %q, %v", ev.Name, err)
	}
	if _, ok := ParseError(ev.Data); ok {
		t.Error("um pedaço normal foi lido como erro")
	}
	ev, err = s.Next()
	if err != nil || ev.Name != "error" {
		t.Fatalf("segundo evento = %q, %v", ev.Name, err)
	}
	e, ok := ParseError(ev.Data)
	if !ok || !strings.Contains(e.Message, "greater than the context length") {
		t.Errorf("ParseError = %+v, %v", e, ok)
	}
	if _, err := s.Next(); err != io.EOF {
		t.Errorf("depois do erro: %v, queria io.EOF", err)
	}
}

func TestLineTooLarge(t *testing.T) {
	lim := Limits{Line: 1024}
	cases := map[string]string{
		"uma linha data":        "data: " + strings.Repeat("x", 2000) + "\n\n",
		"várias linhas somadas": strings.Repeat("data: "+strings.Repeat("x", 300)+"\n", 4) + "\n",
		"linha sem fim":         "data: " + strings.Repeat("x", 100<<10),
	}
	for name, stream := range cases {
		s := NewSSE(strings.NewReader(stream), lim)
		_, err := s.Next()
		var tl *TooLargeError
		if !errors.As(err, &tl) || tl.Scope != ScopeLine || !errors.Is(err, ErrTooLarge) {
			t.Errorf("%s: erro = %v, queria TooLargeError de linha", name, err)
		}
		if _, err2 := s.Next(); err2 != err {
			t.Errorf("%s: o erro não ficou: %v", name, err2)
		}
	}
	// NDJSON também.
	l := NewLines(strings.NewReader(`{"ok":1}`+"\n"+strings.Repeat("y", 4096)+"\n"), lim)
	if _, err := l.Next(); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Next(); !errors.Is(err, ErrTooLarge) {
		t.Errorf("NDJSON: erro = %v, queria ErrTooLarge", err)
	}
	// No limite exato, passa (\r\n não conta).
	exact := strings.Repeat("z", 1024)
	l = NewLines(strings.NewReader(exact+"\r\n"), lim)
	if line, err := l.Next(); err != nil || string(line) != exact {
		t.Errorf("linha no limite: %d bytes, %v", len(line), err)
	}
	// "data: " + 1018 = 1024 bytes de linha; os dados têm 1018.
	s := NewSSE(strings.NewReader("data: "+strings.Repeat("z", 1018)+"\n\n"), Limits{Line: 1024})
	if _, err := s.Next(); err != nil {
		t.Errorf("evento no limite: %v", err)
	}
}

func TestStreamTooLarge(t *testing.T) {
	lim := Limits{Total: 4096}
	stream := strings.Repeat("data: {\"delta\":\"x\"}\n\n", 1000)
	evs, err := readEvents(NewSSE(strings.NewReader(stream), lim))
	var tl *TooLargeError
	if !errors.As(err, &tl) || tl.Scope != ScopeStream || tl.Limit != 4096 {
		t.Fatalf("erro = %v, queria TooLargeError do total", err)
	}
	if len(evs) == 0 || len(evs) > 4096/21 {
		t.Errorf("%d eventos lidos antes do teto", len(evs))
	}

	lines := strings.Repeat(`{"message":{"content":"x"},"done":false}`+"\n", 1000)
	l := NewLines(strings.NewReader(lines), lim)
	var n int
	for {
		_, err = l.Next()
		if err != nil {
			break
		}
		n++
	}
	if !errors.As(err, &tl) || tl.Scope != ScopeStream {
		t.Fatalf("NDJSON: erro = %v depois de %d linhas", err, n)
	}

	// No total exato, passa.
	exact := strings.Repeat("a", 4095) + "\n"
	l = NewLines(strings.NewReader(exact), lim)
	if _, err := l.Next(); err != nil {
		t.Errorf("total no limite: %v", err)
	}
	if _, err := l.Next(); err != io.EOF {
		t.Errorf("depois do total no limite: %v", err)
	}
}

func TestNDJSONLines(t *testing.T) {
	// Linhas NDJSON do /api/chat do Ollama com linha em branco, \r\n e última sem \n.
	body := `{"message":{"role":"assistant","content":"","thinking":"Okay"},"done":false}` + "\n" +
		"\n   \n" +
		`{"message":{"role":"assistant","content":"Hi"},"done":false}` + "\r\n" +
		`{"error":"an error was encountered while running the model: unexpected EOF"}`
	l := NewLines(strings.NewReader(body), Limits{})
	var lines []string
	for {
		b, err := l.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, string(b))
	}
	if len(lines) != 3 || !strings.HasSuffix(lines[1], `"done":false}`) {
		t.Fatalf("linhas = %q", lines)
	}
	e, ok := ParseError([]byte(lines[2]))
	if !ok || !strings.Contains(e.Message, "unexpected EOF") {
		t.Errorf("a linha de erro não foi reconhecida: %+v", e)
	}
	if _, ok := ParseError([]byte(lines[0])); ok {
		t.Error("uma linha normal foi lida como erro")
	}
}

// failingReader devolve um pedaço e depois um erro.
type failingReader struct {
	done bool
	err  error
}

func (l *failingReader) Read(p []byte) (int, error) {
	if !l.done {
		l.done = true
		return copy(p, "data: a\n\ndata: b"), nil
	}
	return 0, l.err
}

func TestReadErrorPropagatesAsIs(t *testing.T) {
	cause := errors.New("leitura caiu")
	s := NewSSE(&failingReader{err: cause}, Limits{})
	if ev, err := s.Next(); err != nil || string(ev.Data) != "a" {
		t.Fatalf("primeiro = %q, %v", ev.Data, err)
	}
	// O evento "b" ficou pela metade: não sai, e o erro é o da leitura.
	if _, err := s.Next(); !errors.Is(err, cause) {
		t.Errorf("erro = %v, queria a causa da leitura", err)
	}
}

func TestBudgetCountsText(t *testing.T) {
	b := Budget{Max: 10}
	if err := b.Add(6); err != nil {
		t.Fatal(err)
	}
	if err := b.Add(4); err != nil {
		t.Fatalf("no limite exato: %v", err)
	}
	err := b.Add(1)
	var tl *TooLargeError
	if !errors.As(err, &tl) || tl.Scope != ScopeText || tl.Limit != 10 || b.Used() != 11 {
		t.Errorf("Add além do teto = %v (usado %d)", err, b.Used())
	}
	var def Budget
	if err := def.Add(DefaultMaxText); err != nil {
		t.Errorf("o padrão não aceita DefaultMaxText: %v", err)
	}
	if err := def.Add(1); !errors.Is(err, ErrTooLarge) {
		t.Errorf("o padrão aceitou além de DefaultMaxText: %v", err)
	}
}

func TestTooLargeErrorLocalized(t *testing.T) {
	cases := map[string]error{
		"linha": &TooLargeError{Scope: ScopeLine, Limit: 5},
		"total": &TooLargeError{Scope: ScopeStream, Limit: 5},
		"texto": &TooLargeError{Scope: ScopeText, Limit: 5},
	}
	for name, err := range cases {
		pt := err.Error()
		en := i18n.Localize(err, i18n.En)
		es := i18n.Localize(err, i18n.Es)
		if pt == en || pt == es || en == es || !strings.Contains(en, "5 bytes") {
			t.Errorf("%s: pt %q, en %q, es %q", name, pt, en, es)
		}
	}
}

// Uma linha de 1 MiB só de \r solto (cada um é um fim de linha no padrão do
// SSE) é um milhão de linhas vazias: lidas uma a uma, custam a cópia da
// linha, e não uma lista de um milhão de fatias montada de uma vez — o que
// fazia 1 MiB de um servidor na porta local virar ~150 MiB alocados.
func TestBareCRDoesNotMultiplyMemory(t *testing.T) {
	body := "event: a\rdata: 1" + strings.Repeat("\r", DefaultMaxLine-32) + "data: 2\n\n"
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	evs, err := readEvents(NewSSE(strings.NewReader(body), Limits{}))
	runtime.ReadMemStats(&after)
	if err != io.EOF {
		t.Fatalf("erro = %v", err)
	}
	// O primeiro \r depois de "data: 1" fecha o evento; o "data: 2" sai no fim.
	if len(evs) != 2 || evs[0].Name != "a" || string(evs[0].Data) != "1" || string(evs[1].Data) != "2" {
		t.Errorf("eventos = %+v", evs)
	}
	if alloc := after.TotalAlloc - before.TotalAlloc; alloc > 16<<20 {
		t.Errorf("%d MiB alocados para ler 1 MiB", alloc>>20)
	}
}
