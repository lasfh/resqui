package aihttp

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// silentServer manda o que before() mandar e depois fica calado até o
// pedido ser cancelado (ou o teste acabar). Conta quantos pedidos viram o
// cancelamento chegar.
func silentServer(t *testing.T, before func(w http.ResponseWriter)) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var canceled atomic.Int32
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if before != nil {
			before(w)
		}
		select {
		case <-r.Context().Done():
			canceled.Add(1)
		case <-done:
		}
	}))
	t.Cleanup(func() {
		close(done)
		srv.Close()
	})
	return srv, &canceled
}

// headersOnly manda o cabeçalho e nenhum byte de corpo (o LM Studio
// durante a carga do modelo).
func headersOnly(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	w.(http.Flusher).Flush()
}

// oneEvent manda o cabeçalho e um evento, e para.
func oneEvent(w http.ResponseWriter) {
	headersOnly(w)
	io.WriteString(w, "data: {\"delta\":\"a\"}\n\n")
	w.(http.Flusher).Flush()
}

func TestIdleBeforeFirstByte(t *testing.T) {
	t.Run("sem cabeçalho", func(t *testing.T) {
		// O Ollama lendo o prompt: nada sai, nem o status.
		srv, _ := silentServer(t, nil)
		c := NewLocalClient(Options{})
		defer c.CloseIdleConnections()
		ctx, wd := Watch(context.Background(), Timeouts{FirstByte: 150 * time.Millisecond, Idle: 10 * time.Second})
		defer wd.Stop()
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/api/chat", strings.NewReader("{}"))
		start := time.Now()
		resp, err := c.Do(req)
		if err == nil {
			resp.Body.Close()
			t.Fatal("o pedido mudo não falhou")
		}
		if d := time.Since(start); d > 1500*time.Millisecond {
			t.Errorf("a vigia levou %v", d)
		}
		var te *TimeoutError
		if cause := wd.Cause(); !errors.As(cause, &te) || !te.FirstByte || te.Total || te.After != 150*time.Millisecond {
			t.Errorf("Cause = %#v", cause)
		}
		if !errors.Is(wd.Cause(), ErrIdle) {
			t.Error("a causa não é ErrIdle")
		}
	})
	t.Run("cabeçalho sem corpo", func(t *testing.T) {
		srv, _ := silentServer(t, headersOnly)
		c := NewLocalClient(Options{})
		defer c.CloseIdleConnections()
		ctx, wd := Watch(context.Background(), Timeouts{FirstByte: 150 * time.Millisecond, Idle: 10 * time.Second})
		defer wd.Stop()
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/v1/chat/completions", strings.NewReader("{}"))
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		_, err = NewSSE(wd.Body(resp.Body), Limits{}).Next()
		var te *TimeoutError
		if !errors.As(err, &te) || !te.FirstByte {
			t.Errorf("erro = %v, queria o silêncio antes do primeiro byte", err)
		}
	})
}

func TestIdleAfterFirstByte(t *testing.T) {
	srv, canceled := silentServer(t, oneEvent)
	c := NewRemoteClient(Options{})
	defer c.CloseIdleConnections()
	ctx, wd := Watch(context.Background(), Timeouts{FirstByte: 10 * time.Second, Idle: 150 * time.Millisecond})
	defer wd.Stop()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/v1/responses", strings.NewReader("{}"))
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	s := NewSSE(wd.Body(resp.Body), Limits{})
	if _, err := s.Next(); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err = s.Next()
	if d := time.Since(start); d > 1500*time.Millisecond {
		t.Errorf("a vigia levou %v", d)
	}
	var te *TimeoutError
	if !errors.As(err, &te) || te.FirstByte || te.After != 150*time.Millisecond || !errors.Is(err, ErrIdle) {
		t.Fatalf("erro = %#v, queria o silêncio no meio do fluxo", err)
	}
	// O servidor viu a conexão cair: a geração para do lado dele.
	deadline := time.Now().Add(2 * time.Second)
	for canceled.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if canceled.Load() == 0 {
		t.Error("o servidor não viu o cancelamento")
	}
}

func TestIdleResetsOnEachChunk(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		headersOnly(w)
		for range 8 {
			time.Sleep(50 * time.Millisecond)
			io.WriteString(w, "{\"done\":false}\n")
			w.(http.Flusher).Flush()
		}
		io.WriteString(w, "{\"done\":true}\n")
	}))
	defer srv.Close()
	c := NewLocalClient(Options{})
	defer c.CloseIdleConnections()
	// 400 ms de fluxo, com o prazo de silêncio de 250 ms: só passa se cada
	// pedaço reinicia o relógio.
	ctx, wd := Watch(context.Background(), Timeouts{FirstByte: 250 * time.Millisecond, Idle: 250 * time.Millisecond})
	defer wd.Stop()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/api/chat", nil)
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	l := NewLines(wd.Body(resp.Body), Limits{})
	var n int
	for {
		_, err := l.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("depois de %d linhas: %v", n, err)
		}
		n++
	}
	if n != 9 || wd.Cause() != nil {
		t.Errorf("%d linhas, causa %v", n, wd.Cause())
	}
}

func TestTotalTimeoutCutsTrickle(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		headersOnly(w)
		for {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(20 * time.Millisecond):
			}
			io.WriteString(w, ": keepalive\n")
			w.(http.Flusher).Flush()
		}
	}))
	defer srv.Close()
	c := NewRemoteClient(Options{})
	defer c.CloseIdleConnections()
	ctx, wd := Watch(context.Background(), Timeouts{Idle: time.Second, Total: 300 * time.Millisecond})
	defer wd.Stop()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/v1/responses", nil)
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	start := time.Now()
	_, err = NewSSE(wd.Body(resp.Body), Limits{}).Next()
	if d := time.Since(start); d > 1500*time.Millisecond {
		t.Errorf("o prazo total levou %v", d)
	}
	var te *TimeoutError
	if !errors.As(err, &te) || !te.Total || !errors.Is(err, ErrTotal) || errors.Is(err, ErrIdle) {
		t.Fatalf("erro = %#v, queria o prazo total", err)
	}
}

func TestParentCancelReleasesConnection(t *testing.T) {
	before := runtime.NumGoroutine()
	func() {
		srv, canceled := silentServer(t, oneEvent)
		defer srv.Close()
		c := NewLocalClient(Options{})
		defer c.CloseIdleConnections()

		parent, cancel := context.WithCancel(context.Background())
		defer cancel()
		ctx, wd := Watch(parent, LocalTimeouts())
		defer wd.Stop()
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/api/chat", nil)
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		s := NewSSE(wd.Body(resp.Body), Limits{})
		if _, err := s.Next(); err != nil {
			t.Fatal(err)
		}
		go func() {
			time.Sleep(50 * time.Millisecond)
			cancel()
		}()
		start := time.Now()
		_, err = s.Next()
		if err == nil || errors.Is(err, ErrIdle) || errors.Is(err, ErrTotal) {
			t.Fatalf("erro = %v, queria o cancelamento de quem pediu", err)
		}
		if d := time.Since(start); d > 2*time.Second {
			t.Errorf("o cancelamento levou %v", d)
		}
		if wd.Cause() != nil {
			t.Errorf("Cause = %v depois do cancelamento de quem pediu", wd.Cause())
		}
		deadline := time.Now().Add(2 * time.Second)
		for canceled.Load() == 0 && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if canceled.Load() == 0 {
			t.Error("o servidor não viu o cancelamento")
		}
	}()
	waitForGoroutines(t, before)
}

func TestStoppedWatchdogDoesNotCancelWithCause(t *testing.T) {
	before := runtime.NumGoroutine()
	ctx, wd := Watch(context.Background(), Timeouts{FirstByte: 20 * time.Millisecond, Idle: 20 * time.Millisecond, Total: 50 * time.Millisecond})
	wd.Stop()
	wd.Stop()
	time.Sleep(100 * time.Millisecond)
	if ctx.Err() == nil {
		t.Error("Stop não cancelou o contexto da chamada")
	}
	if wd.Cause() != nil {
		t.Errorf("Cause = %v depois de Stop", wd.Cause())
	}
	// Sem prazo nenhum, também.
	_, noTimeout := Watch(context.Background(), Timeouts{})
	noTimeout.Stop()
	waitForGoroutines(t, before)
}

func TestTimeoutErrorLocalized(t *testing.T) {
	for _, err := range []error{&TimeoutError{FirstByte: true}, &TimeoutError{Total: true}} {
		if en := i18n.Localize(err, i18n.En); en == err.Error() || en == "" {
			t.Errorf("%v não foi traduzido: %q", err, en)
		}
	}
}
