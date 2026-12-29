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
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	"github.com/lasfh/resqui/internal/application/dto"
)

// shutdownTestServer sobe a API numa escuta real. Com register=true usa
// srv.http (com vida.Shutdown no RegisterOnShutdown); com false omite o
// hook para reproduzir o travamento no Shutdown.
func shutdownTestServer(t *testing.T, g *fakeServiceManager, register bool) (*Server, *http.Server, string) {
	t.Helper()
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	s := New(Config{}, Deps{Repository: st, Services: g}, slog.New(slog.DiscardHandler))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ProtectListener(ln.Addr()); err != nil {
		t.Fatal(err)
	}
	srv := s.http
	if !register {
		srv = &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return s, srv, "http://" + ln.Addr().String()
}

func pedirJSON(t *testing.T, method, url string, body, out any) int {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, url, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if out != nil {
		_ = json.NewDecoder(resp.Body).Decode(out)
	}
	return resp.StatusCode
}

// shutdownAndMeasure chama o Shutdown com o prazo do cmd/resqui (10 s, ou o
// dado) e devolve o erro e quanto levou.
func shutdownAndMeasure(srv *http.Server, timeout time.Duration) (error, time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	start := time.Now()
	err := srv.Shutdown(ctx)
	return err, time.Since(start)
}

// Shutdown com console SSE aberto deve cancelar a assinatura e concluir o
// Shutdown em menos de 1 s. Sem vida.Shutdown no RegisterOnShutdown, o net/http
// espera a conexão indefinidamente até estourar o prazo.
func TestShutdownWithOpenServiceConsole(t *testing.T) {
	for _, register := range []bool{true, false} {
		t.Run(fmt.Sprintf("encerrar registrado=%v", register), func(t *testing.T) {
			g := newFakeServiceManager()
			s, srv, base := shutdownTestServer(t, g, register)
			var col struct{ ID string }
			if code := pedirJSON(t, http.MethodPost, base+"/api/collections", map[string]any{"name": "Loja"}, &col); code != http.StatusCreated {
				t.Fatalf("criar coleção = %d", code)
			}
			var created dto.ServiceWithStatus
			if code := pedirJSON(t, http.MethodPost, base+"/api/collections/"+col.ID+"/services", testService("api", "/"), &created); code != http.StatusCreated {
				t.Fatalf("criar serviço = %d", code)
			}

			resp, err := http.Get(base + "/api/services/" + created.Service.ID + "/events")
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			reader := bufio.NewReader(resp.Body)
			if ev := readEvents(t, reader, 1); len(ev) != 1 || ev[0].nome != "state" {
				t.Fatalf("primeiro evento = %+v", ev)
			}

			if !register {
				// O defeito: o console prende o Shutdown até o prazo.
				if err, elapsed := shutdownAndMeasure(srv, 300*time.Millisecond); !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("sem o Encerrar, Shutdown = %v em %v; queria o prazo estourado", err, elapsed)
				}
				s.vida.Shutdown()
				// Com prazo: o console que não ouvisse o Shutdown prenderia
				// a leitura, e o teste ficaria parado em vez de falhar.
				done := make(chan error, 1)
				go func() {
					_, err := io.ReadAll(reader)
					done <- err
				}()
				select {
				case err := <-done:
					if err != nil {
						t.Errorf("o console não terminou depois do Encerrar: %v", err)
					}
				case <-time.After(5 * time.Second):
					t.Error("o console não terminou depois do Encerrar")
				}
				return
			}

			err, elapsed := shutdownAndMeasure(srv, 10*time.Second)
			if err != nil || elapsed >= time.Second {
				t.Fatalf("Shutdown = %v em %v; queria nil em menos de 1 s", err, elapsed)
			}
			if rest, err := io.ReadAll(reader); err != nil || strings.Contains(string(rest), "event:") {
				t.Errorf("fim do console: %q %v", rest, err)
			}
			select {
			case <-g.cancelado:
			case <-time.After(2 * time.Second):
				t.Error("a assinatura do console não foi cancelada no encerramento")
			}
		})
	}
}

// O /run de um SSE que nunca acaba é o outro pedido de vida longa da API: no
// encerramento ele termina como no Parar da tela, com o evento end do
// relato, e o Shutdown não espera o prazo.
func TestShutdownWithOpenRunStream(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		rc := http.NewResponseController(w)
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprint(w, "event: tick\ndata: 0\n\n")
		_ = rc.Flush()
		<-r.Context().Done()
	}))
	defer origin.Close()

	_, srv, base := shutdownTestServer(t, newFakeServiceManager(), true)
	body, _ := json.Marshal(map[string]any{
		"request": map[string]any{"name": "fluxo", "method": "GET", "url": origin.URL},
		"stream":  true, "saveHistory": false,
	})
	resp, err := http.Post(base+"/api/run", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	reader := bufio.NewReader(resp.Body)
	for _, want := range []string{"start", "event"} {
		if name, _ := readSSEBlock(t, reader); name != want {
			t.Fatalf("bloco = %q, queria %q", name, want)
		}
	}

	err, elapsed := shutdownAndMeasure(srv, 10*time.Second)
	if err != nil || elapsed >= time.Second {
		t.Fatalf("Shutdown = %v em %v; queria nil em menos de 1 s", err, elapsed)
	}
	if name, _ := readSSEBlock(t, reader); name != "end" {
		t.Errorf("último bloco = %q, queria end", name)
	}
}

// Shutdown é idempotente e não derruba os pedidos comuns: depois dele, uma
// rota qualquer ainda responde (o Shutdown é quem para de aceitar).
func TestShutdownDoesNotDropRegularRequests(t *testing.T) {
	s, _, base := shutdownTestServer(t, newFakeServiceManager(), false)
	s.vida.Shutdown()
	s.vida.Shutdown()
	if code := pedirJSON(t, http.MethodGet, base+"/api/collections", nil, nil); code != http.StatusOK {
		t.Errorf("GET depois do Encerrar = %d", code)
	}
}
