package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/domain/execution"
)

// Garante que SSEStream satisfaz httpclient.Stream sem importar aquele pacote.
var _ httpclient.Stream = (*SSEStream)(nil)

type countingWriter struct {
	*httptest.ResponseRecorder
	opens int
}

func (c *countingWriter) WriteHeader(status int) {
	c.opens++
	c.ResponseRecorder.WriteHeader(status)
}

var errConnDropped = errors.New("a conexão caiu")

type brokenWriter struct{ header http.Header }

func (b brokenWriter) Header() http.Header     { return b.header }
func (brokenWriter) Write([]byte) (int, error) { return 0, errConnDropped }
func (brokenWriter) WriteHeader(int)           {}

func sseBlocks(t *testing.T, body string) []string {
	t.Helper()
	if body == "" {
		return nil
	}
	trimmed, ok := strings.CutSuffix(body, "\n\n")
	if !ok {
		t.Fatalf("o fluxo não termina numa linha em branco: %q", body)
	}
	return strings.Split(trimmed, "\n\n")
}

func TestSSEStreamOpensOnceWithHeaders(t *testing.T) {
	w := &countingWriter{ResponseRecorder: httptest.NewRecorder()}
	s := NewSSEStream(w)
	if s.IsOpen() || w.opens != 0 || len(w.Header()) != 0 || w.Body.Len() != 0 {
		t.Fatalf("o fluxo escreveu antes de abrir: iniciado %v, headers %v, corpo %q", s.IsOpen(), w.Header(), w.Body.String())
	}

	s.Open()
	s.Open()
	if !s.IsOpen() {
		t.Error("IsOpen() = false depois do Open")
	}
	if w.opens != 1 || w.Code != http.StatusOK {
		t.Errorf("%d aberturas com status %d, quer uma com 200", w.opens, w.Code)
	}
	for name, want := range map[string]string{
		"Content-Type":      "text/event-stream",
		"Cache-Control":     "no-cache",
		"X-Accel-Buffering": "no",
	} {
		if got := w.Header().Get(name); got != want {
			t.Errorf("%s = %q, quer %q", name, got, want)
		}
	}
	if w.Body.Len() != 0 {
		t.Errorf("abrir escreveu no corpo: %q", w.Body.String())
	}
}

func TestSSEStreamWritesRunEnvelope(t *testing.T) {
	w := &countingWriter{ResponseRecorder: httptest.NewRecorder()}
	s := NewSSEStream(w)
	ev := execution.SSEEvent{Index: 1, Event: "tick", Data: "linha 1\nlinha 2", ElapsedMS: 12.5}
	resp := &execution.Response{Status: 200, StatusText: "200 OK", Stream: true, EventCount: 1, Events: []execution.SSEEvent{ev}}

	if err := s.Started(resp); err != nil {
		t.Fatal(err)
	}
	if !s.IsOpen() || w.opens != 1 || w.Header().Get("Content-Type") != "text/event-stream" {
		t.Fatalf("o Started não abriu o fluxo: %d aberturas, headers %v", w.opens, w.Header())
	}
	if err := s.Event(ev); err != nil {
		t.Fatal(err)
	}
	s.End(resp)

	toJSON := func(v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	summary := *resp
	summary.Events = nil
	want := []string{
		"event: start\ndata: " + toJSON(resp),
		"event: event\ndata: " + toJSON(ev),
		"event: end\ndata: " + toJSON(summary),
	}
	blocks := sseBlocks(t, w.Body.String())
	if len(blocks) != len(want) {
		t.Fatalf("%d blocos, quer %d:\n%s", len(blocks), len(want), w.Body.String())
	}
	for i, block := range blocks {
		if block != want[i] {
			t.Errorf("bloco %d:\n   %q\nquer %q", i, block, want[i])
		}
		// Quebras de linha no dado devem sair escapadas.
		if strings.Count(block, "\n") != 1 {
			t.Errorf("bloco %d não tem o dado numa linha só: %q", i, block)
		}
	}
	if !strings.Contains(blocks[1], `"data":"linha 1\nlinha 2"`) {
		t.Errorf("o evento não leva o dado como veio: %q", blocks[1])
	}
	if strings.Contains(blocks[2], `"events"`) {
		t.Errorf("o end repetiu os eventos: %q", blocks[2])
	}
	if len(resp.Events) != 1 {
		t.Error("o End apagou os eventos da resposta de quem chamou")
	}
	if !w.Flushed {
		t.Error("os eventos não foram entregues na hora (sem flush)")
	}
}

func TestSSEStreamEmit(t *testing.T) {
	rec := httptest.NewRecorder()
	s := NewSSEStream(rec)
	if err := s.Emit("state", map[string]int{"n": 1}); err != nil {
		t.Fatal(err)
	}
	if got, want := rec.Body.String(), "event: state\ndata: {\"n\":1}\n\n"; got != want {
		t.Errorf("evento = %q, quer %q", got, want)
	}
	if s.IsOpen() {
		t.Error("o Emit abriu o fluxo: quem abre é o Open")
	}

	rec = httptest.NewRecorder()
	err := NewSSEStream(rec).Emit("result", make(chan int))
	if err == nil || !strings.HasPrefix(err.Error(), "serializar result: ") {
		t.Errorf("erro = %v, quer o de serialização", err)
	}
	if rec.Body.Len() != 0 {
		t.Errorf("escreveu mesmo sem conseguir serializar: %q", rec.Body.String())
	}
}

func TestSSEStreamComment(t *testing.T) {
	rec := httptest.NewRecorder()
	s := NewSSEStream(rec)
	s.Open()
	if err := s.Comment(); err != nil {
		t.Fatal(err)
	}
	if got := rec.Body.String(); got != ":\n\n" {
		t.Errorf("comentário = %q, quer %q", got, ":\n\n")
	}
	if !rec.Flushed {
		t.Error("o comentário não foi entregue na hora (sem flush)")
	}
}

func TestSSEStreamReturnsWriteError(t *testing.T) {
	s := NewSSEStream(brokenWriter{header: http.Header{}})
	s.Open()
	if err := s.Emit("state", 1); !errors.Is(err, errConnDropped) {
		t.Errorf("Emit = %v, quer o erro de escrita", err)
	}
	if err := s.Event(execution.SSEEvent{Index: 1}); !errors.Is(err, errConnDropped) {
		t.Errorf("Event = %v, quer o erro de escrita", err)
	}
	if err := s.Comment(); !errors.Is(err, errConnDropped) {
		t.Errorf("Comment = %v, quer o erro de escrita", err)
	}
}

func TestSSEStreamOverRealConnection(t *testing.T) {
	deadlineErr := make(chan error, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		s := NewSSEStream(w)
		deadlineErr <- s.SetWriteDeadline(time.Now().Add(time.Minute))
		s.Open()
		_ = s.Comment()
		_ = s.Emit("log", map[string]string{"linha": "subiu"})
	}))
	defer srv.Close()

	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Errorf("resposta = %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if got, want := string(body), ":\n\nevent: log\ndata: {\"linha\":\"subiu\"}\n\n"; got != want {
		t.Errorf("fluxo = %q, quer %q", got, want)
	}
	if err := <-deadlineErr; err != nil {
		t.Errorf("SetWriteDeadline numa conexão = %v", err)
	}

	s := NewSSEStream(httptest.NewRecorder())
	if err := s.SetWriteDeadline(time.Now().Add(time.Minute)); !errors.Is(err, http.ErrNotSupported) {
		t.Errorf("SetWriteDeadline sem conexão = %v, quer http.ErrNotSupported", err)
	}
	if err := s.Emit("state", 1); err != nil {
		t.Errorf("sem o prazo a escrita devia seguir: %v", err)
	}
}
