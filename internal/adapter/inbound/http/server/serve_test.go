package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func nextEvent(reader *bufio.Reader) (string, error) {
	name := ""
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return name, err
		}
		line = strings.TrimRight(line, "\r\n")
		if rest, ok := strings.CutPrefix(line, "event:"); ok {
			name = strings.TrimSpace(rest)
		}
		if line == "" && name != "" {
			return name, nil
		}
	}
}

func serveLive(t *testing.T, c *assemblyCollaborators) (*Server, string, <-chan error) {
	t.Helper()
	deps := c.deps("")
	deps.Repository = assemblyDB(t)
	s := New(Config{}, deps, slog.New(slog.DiscardHandler))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ProtectListener(ln.Addr()); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- s.Serve(ln) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.Shutdown(ctx)
	})
	return s, "http://" + ln.Addr().String(), done
}

// Shutdown deve encerrar fluxos SSE abertos (console de serviço e /run) sem
// esperar pelo prazo do contexto.
func TestShutdownWithOpenStreamsDoesNotWaitForTimeout(t *testing.T) {
	c := newAssemblyCollaborators()
	s, base, done := serveLive(t, c)
	a := &assemblyAPI{t: t, servidor: s, base: base}

	col := a.criar("/api/collections", map[string]any{"name": "Loja"})
	status, response := a.pedir(http.MethodPost, "/api/collections/"+col+"/services",
		map[string]any{"name": "api", "mode": "image", "image": "resqui-teste:1", "port": 8080})
	var created struct {
		Service struct {
			ID string `json:"id"`
		} `json:"service"`
	}
	if status != http.StatusCreated || json.Unmarshal([]byte(response), &created) != nil || created.Service.ID == "" {
		t.Fatalf("criar o serviço = %d %s", status, response)
	}
	console, err := http.Get(base + "/api/services/" + created.Service.ID + "/events")
	if err != nil {
		t.Fatal(err)
	}
	defer console.Body.Close()
	consoleReader := bufio.NewReader(console.Body)
	if name, err := nextEvent(consoleReader); name != "state" || err != nil {
		t.Fatalf("primeiro evento do console = %q (%v); quer state", name, err)
	}

	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprint(w, "event: tick\ndata: 0\n\n")
		_ = http.NewResponseController(w).Flush()
		<-r.Context().Done()
	}))
	defer origin.Close()
	body, _ := json.Marshal(map[string]any{
		"request": map[string]any{"name": "fluxo", "method": "GET", "url": origin.URL},
		"stream":  true, "saveHistory": false,
	})
	runResp, err := http.Post(base+"/api/run", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer runResp.Body.Close()
	runReader := bufio.NewReader(runResp.Body)
	for _, want := range []string{"start", "event"} {
		if name, err := nextEvent(runReader); name != want || err != nil {
			t.Fatalf("evento da execução = %q (%v); quer %s", name, err, want)
		}
	}

	// O prazo é o de cmd/resqui; o que se confere é que o desligamento não
	// chega perto dele.
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	start := time.Now()
	err = s.Shutdown(ctx)
	if elapsed := time.Since(start); err != nil || elapsed >= 5*time.Second {
		t.Fatalf("Shutdown com os fluxos abertos = %v em %v; quer nil, sem esperar o prazo de 10 s", err, elapsed)
	}
	// A execução termina como no Parar da tela, com o evento end; o console,
	// sem mais nenhum evento, e com a assinatura cancelada.
	if name, err := nextEvent(runReader); name != "end" || err != nil {
		t.Errorf("último evento da execução = %q (%v); quer end", name, err)
	}
	if rest, err := io.ReadAll(consoleReader); err != nil || strings.Contains(string(rest), "event:") {
		t.Errorf("fim do console = %q (%v); quer o fim do fluxo, sem outro evento", rest, err)
	}
	select {
	case <-c.servicos.cancelada:
	case <-time.After(5 * time.Second):
		t.Error("a assinatura do console não foi cancelada no desligamento")
	}
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Serve depois do Shutdown = %v; quer nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("Serve não voltou depois do Shutdown")
	}
	// Desligado, Serve não volta a atender: devolve nil na hora.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if err := s.Serve(ln); err != nil {
		t.Errorf("Serve num servidor já desligado = %v; quer nil", err)
	}
}

func TestServeUsesSameHandler(t *testing.T) {
	s, base, _ := serveLive(t, newAssemblyCollaborators())

	r := httptest.NewRequest(http.MethodPost, "/api/collections", strings.NewReader(`{"name":"Loja"}`))
	r.Host = "127.0.0.1"
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	var created struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &created) != nil || created.ID == "" {
		t.Fatalf("criar coleção pelo Handler = %d %s", w.Code, w.Body)
	}

	resp, err := http.Get(base + "/api/collections/" + created.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var read struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&read); err != nil || resp.StatusCode != http.StatusOK || read != created {
		t.Errorf("coleção pela escuta = %d %+v (%v); quer 200 %+v", resp.StatusCode, read, err, created)
	}
}

func TestServeReturnsListenerError(t *testing.T) {
	s := New(Config{}, Deps{Repository: assemblyDB(t)}, slog.New(slog.DiscardHandler))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_ = ln.Close()
	if err := s.Serve(ln); err == nil || errors.Is(err, http.ErrServerClosed) {
		t.Errorf("Serve numa escuta fechada = %v; quer o erro da escuta", err)
	}
}

// Confere os prazos do http.Server (ReadHeaderTimeout, IdleTimeout, sem
// Read/WriteTimeout) e redirecionamento do ErrorLog para o slog do servidor.
func TestHTTPServerHasTimeoutsAndLogger(t *testing.T) {
	var buf bytes.Buffer
	s := New(Config{}, Deps{Repository: assemblyDB(t)}, slog.New(slog.NewTextHandler(&buf, nil)))

	h := s.http
	if h.ReadHeaderTimeout != 10*time.Second || h.IdleTimeout != 120*time.Second || h.WriteTimeout != 0 || h.ReadTimeout != 0 {
		t.Errorf("prazos do http.Server: cabeçalhos %v, ociosa %v, escrita %v, leitura %v; quer 10 s, 120 s e as duas últimas sem prazo",
			h.ReadHeaderTimeout, h.IdleTimeout, h.WriteTimeout, h.ReadTimeout)
	}
	if h.ErrorLog == nil {
		t.Fatal("http.Server sem ErrorLog: o que o net/http registra iria para o log padrão do processo")
	}
	h.ErrorLog.Print("http: aviso do net/http")
	if logged := buf.String(); !strings.Contains(logged, "level=WARN") || !strings.Contains(logged, `msg="http: aviso do net/http"`) {
		t.Errorf("o aviso do net/http saiu no log do servidor como %q; quer um registro de nível WARN com a mensagem", logged)
	}
}
