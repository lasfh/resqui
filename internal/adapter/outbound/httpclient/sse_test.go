package httpclient

import (
	"compress/gzip"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/domain/execution"
)

// sseCollector guarda o que o fluxo entregou, como faria a interface.
type sseCollector struct {
	started *execution.Response
	events  []execution.SSEEvent
	// stopAt interrompe a leitura ao chegar neste evento, como quem desiste.
	stopAt int
}

func (c *sseCollector) Started(resp *execution.Response) error {
	c.started = resp
	return nil
}

func (c *sseCollector) Event(e execution.SSEEvent) error {
	c.events = append(c.events, e)
	if c.stopAt > 0 && len(c.events) >= c.stopAt {
		return fmt.Errorf("chega")
	}
	return nil
}

// sseServer serve o corpo dado como text/event-stream, empurrando tudo de uma vez.
func sseServer(t *testing.T, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestStreamDeliversServerEvents(t *testing.T) {
	srv := sseServer(t, strings.Join([]string{
		": ping\n",
		"event: criado\ndata: {\"id\":1}\nid: 7\n\n",
		"data: primeira\ndata: segunda\n\n",
		"retry: 3000\ndata: com retry\n\n",
		// Quebra em \r\n, que o protocolo também aceita.
		"data: crlf\r\n\r\n",
		":\n",
		// Event sem linha em branco no fim: o servidor fechou no meio.
		"data: cortado\n",
	}, ""))

	c := &sseCollector{}
	resp := New().Run(context.Background(), Spec{Method: "GET", URL: srv.URL, Stream: c})

	if resp.Error != "" {
		t.Fatalf("erro inesperado: %s", resp.Error)
	}
	if !resp.Stream || resp.EventCount != 7 {
		t.Fatalf("resposta = stream %v, %d eventos", resp.Stream, resp.EventCount)
	}
	if c.started == nil || c.started.Status != http.StatusOK || !c.started.Stream {
		t.Fatalf("o começo do fluxo deveria trazer os metadados: %+v", c.started)
	}
	if len(c.events) != 7 {
		t.Fatalf("eventos entregues = %d, quer 7", len(c.events))
	}

	if e := c.events[0]; e.Comment == nil || *e.Comment != "ping" || e.Index != 1 {
		t.Errorf("comentário = %+v", e)
	}
	// Um `:` sozinho é batimento sem texto: comentário vazio, não evento vazio.
	if e := c.events[5]; e.Comment == nil || *e.Comment != "" {
		t.Errorf("batimento sem texto = %+v", e)
	}
	if e := c.events[1]; e.Event != "criado" || e.Data != `{"id":1}` || e.ID != "7" {
		t.Errorf("evento nomeado = %+v", e)
	}
	// Duas linhas `data` viram um dado só, separadas por quebra de linha.
	if e := c.events[2]; e.Data != "primeira\nsegunda" || e.Event != "" {
		t.Errorf("dado de várias linhas = %+v", e)
	}
	if e := c.events[3]; e.Retry != 3000 || e.Data != "com retry" {
		t.Errorf("retry = %+v", e)
	}
	if e := c.events[4]; e.Data != "crlf" {
		t.Errorf("quebra \\r\\n = %+v", e)
	}
	if e := c.events[6]; e.Data != "cortado" {
		t.Errorf("evento sem linha em branco no fim = %+v", e)
	}
	if resp.Events[0].ElapsedMS < 0 {
		t.Errorf("o tempo de cada evento deveria estar preenchido: %+v", resp.Events[0])
	}
}

func TestStreamDoesNotHitTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		rc := http.NewResponseController(w)
		w.WriteHeader(http.StatusOK)
		for i := range 3 {
			_, _ = fmt.Fprintf(w, "data: %d\n\n", i)
			_ = rc.Flush()
			time.Sleep(60 * time.Millisecond)
		}
	}))
	t.Cleanup(srv.Close)

	// O prazo vale até a resposta começar; depois dele o fluxo continua, que é
	// o ponto de um SSE. Um corpo comum com esse prazo seria cortado.
	c := &sseCollector{}
	resp := New().Run(context.Background(), Spec{
		Method: "GET", URL: srv.URL, Stream: c, Options: Options{TimeoutSeconds: 1},
	})
	if resp.Error != "" {
		t.Fatalf("o fluxo não deveria ter sido cortado: %s", resp.Error)
	}
	if resp.EventCount != 3 {
		t.Errorf("eventos = %d, quer 3", resp.EventCount)
	}
	if resp.DurationMS < 180 {
		t.Errorf("a duração deveria cobrir o fluxo inteiro: %v ms", resp.DurationMS)
	}
}

func TestCancelStreamStopsReading(t *testing.T) {
	srv := sseServer(t, strings.Repeat("data: x\n\n", 50))

	c := &sseCollector{stopAt: 2}
	resp := New().Run(context.Background(), Spec{Method: "GET", URL: srv.URL, Stream: c})

	if len(c.events) != 2 {
		t.Errorf("a leitura deveria ter parado no segundo evento, veio %d", len(c.events))
	}
	// Desistir é o fim normal de um fluxo, e não uma falha a mostrar em vermelho.
	if resp.Error != "chega" {
		t.Errorf("erro = %q", resp.Error)
	}
}

func TestWithoutStreamEventStreamIsPlainBody(t *testing.T) {
	body := "data: um\n\ndata: dois\n\n"
	srv := sseServer(t, body)

	// Quem não sabe consumir fluxo continua recebendo o corpo inteiro, como
	// antes de existir SSE por aqui.
	resp := New().Run(context.Background(), Spec{Method: "GET", URL: srv.URL})
	if resp.Stream || resp.EventCount != 0 {
		t.Errorf("não deveria virar fluxo: %+v", resp)
	}
	if resp.Body != body {
		t.Errorf("corpo = %q", resp.Body)
	}
}

func TestIsEventStream(t *testing.T) {
	cases := map[string]bool{
		"text/event-stream":                true,
		"text/event-stream; charset=utf-8": true,
		"Text/Event-Stream":                true,
		"application/json":                 false,
		"":                                 false,
	}
	for in, want := range cases {
		if got := isEventStream(in); got != want {
			t.Errorf("isEventStream(%q) = %v, quer %v", in, got, want)
		}
	}
}

// Um fluxo em gzip é descomprimido evento a evento, e o começo do fluxo não
// espera o primeiro byte comprimido.
func TestGzipStream(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Content-Encoding", "gzip")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-release
		gz := gzip.NewWriter(w)
		_, _ = gz.Write([]byte("data: um\n\ndata: dois\n\n"))
		_ = gz.Close()
	}))
	t.Cleanup(srv.Close)

	c := &releasingCollector{release: release}
	resp := New().Run(context.Background(), Spec{Method: "GET", URL: srv.URL, Stream: c})
	if resp.Error != "" {
		t.Fatalf("erro inesperado: %s", resp.Error)
	}
	if len(c.events) != 2 || c.events[0].Data != "um" || c.events[1].Data != "dois" {
		t.Errorf("eventos = %+v", c.events)
	}
}

// releasingCollector só deixa o servidor mandar o corpo depois que o começo do
// fluxo chegou: se o começo esperasse o corpo, o teste travaria.
type releasingCollector struct {
	sseCollector
	release chan struct{}
}

func (c *releasingCollector) Started(resp *execution.Response) error {
	close(c.release)
	return c.sseCollector.Started(resp)
}
