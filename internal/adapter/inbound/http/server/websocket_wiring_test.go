package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
)

// A sessão de WebSocket soma no contador de execuções do servidor quando o
// aperto de mão sai (mesmo se recusado pelo destino), e ignora recusas prévias.
func TestWebSocketSessionCountsAsRun(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	target := echoUpstream(t, nil)
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "sou http")
	}))
	defer plain.Close()

	h, srvInstance := harnessWithServer(t)
	if n := srvInstance.ActiveRuns(); n != 0 {
		t.Fatalf("servidor novo com %d execuções", n)
	}
	steps := []struct {
		name  string
		start dto.WSClientFrame
		want  string // o tipo da primeira resposta
		total int64  // o contador depois do passo
	}{
		{"a sessão que abre conta", dto.WSClientFrame{Type: "start", Request: &collection.Request{Name: "sala", URL: "ws" + strings.TrimPrefix(target.URL, "http")}, SaveHistory: new(false)}, "open", 1},
		{"o start sem requisição não conta", dto.WSClientFrame{Type: "start"}, "error", 1},
		{"a coleção que não existe não conta", dto.WSClientFrame{Type: "start", Request: &collection.Request{Name: "sala", URL: "ws://127.0.0.1:1"}, CollectionID: "nao-existe"}, "error", 1},
		{"a primeira mensagem que não é um start não conta", dto.WSClientFrame{Type: "send", Data: "x"}, "error", 1},
		{"a que o destino recusa conta: o aperto de mão saiu", dto.WSClientFrame{Type: "start", Request: &collection.Request{Name: "recusada", URL: "ws" + strings.TrimPrefix(plain.URL, "http")}, SaveHistory: new(false)}, "error", 2},
		{"outra sessão que abre", dto.WSClientFrame{Type: "start", Request: &collection.Request{Name: "sala", URL: "ws" + strings.TrimPrefix(target.URL, "http")}, SaveHistory: new(false)}, "open", 3},
	}
	for _, p := range steps {
		c := h.controle(t, ctx)
		if err := wsjson.Write(ctx, c, p.start); err != nil {
			t.Fatal(err)
		}
		if frame := readFrame(t, ctx, c); frame.Type != p.want {
			t.Fatalf("%s: saída = %+v, quer %s", p.name, frame, p.want)
		}
		// A resposta vem depois de a sessão ter sido contada.
		if n := srvInstance.ActiveRuns(); n != p.total {
			t.Errorf("%s: %d execuções contadas, quer %d", p.name, n, p.total)
		}
		_ = c.CloseNow()
	}
}

// O aperto de mão do socket de controle que é recusado fica registrado no
// log do servidor, no nível de depuração — a recusa em si quem responde é a
// biblioteca. É o único registro da rota, e é pelo log do servidor que se
// procura por que a interface não conectou.
func TestRejectedHandshakeIsLoggedToServerLog(t *testing.T) {
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatalf("abrir store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	var log safeBuffer
	srvInstance := New(Config{}, Deps{Repository: st}, slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	srv := httptest.NewServer(srvInstance.Handler())
	t.Cleanup(srv.Close)
	const logEntry = `msg="aperto de mão do socket de controle recusado"`

	// O pedido comum, que não pede a troca de protocolo.
	resp, err := http.Get(srv.URL + "/api/ws")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUpgradeRequired {
		t.Fatalf("GET comum = %d, quer 426", resp.StatusCode)
	}
	if n := strings.Count(log.String(), logEntry); n != 1 {
		t.Fatalf("%d registros do aperto de mão recusado no log do servidor, quer 1:\n%s", n, log.String())
	}
	for line := range strings.SplitSeq(log.String(), "\n") {
		if strings.Contains(line, logEntry) && (!strings.Contains(line, "level=DEBUG") || !strings.Contains(line, "error=")) {
			t.Errorf("o registro não é de depuração, ou não leva a causa: %s", line)
		}
	}

	// A origem de outro site: mais um registro.
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	_, resp, err = websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/api/ws",
		&websocket.DialOptions{HTTPHeader: http.Header{"Origin": []string{"http://site-qualquer.example"}}})
	if err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("origem de outro site = %v (%v), quer 403", resp, err)
	}
	if n := strings.Count(log.String(), logEntry); n != 2 {
		t.Errorf("%d registros do aperto de mão recusado no log do servidor, quer 2:\n%s", n, log.String())
	}

	// O aperto de mão aceito não deixa esse registro.
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/api/ws", nil)
	if err != nil {
		t.Fatalf("o aperto de mão foi recusado: %v", err)
	}
	_ = c.CloseNow()
	if n := strings.Count(log.String(), logEntry); n != 2 {
		t.Errorf("o aperto de mão aceito deixou o registro da recusa (%d no total)", n)
	}
}

// Os cookies que o destino manda guardar no aperto de mão ficam no jar da
// coleção, abra a sessão ou não, e voltam no aperto de mão seguinte.
func TestWebSocketSavesHandshakeCookies(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	// lastCookie guarda o Cookie do último aperto de mão que chegou ao destino.
	var lastCookie atomic.Value
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastCookie.Store(r.Header.Get("Cookie"))
		http.SetCookie(w, &http.Cookie{Name: "sessao", Value: "abc", Path: "/"})
		if r.URL.Path == "/recusa" {
			// Guarda o cookie e não sobe para WebSocket.
			_, _ = io.WriteString(w, "sou http")
			return
		}
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer c.CloseNow()
		_, _, _ = c.Read(r.Context())
	}))
	defer target.Close()
	url := "ws" + strings.TrimPrefix(target.URL, "http")

	h := newHarness(t)
	for _, path := range []string{"/sala", "/recusa"} {
		col := h.mustCreate("/api/collections", map[string]any{
			"name": "Demo " + path, "options": map[string]any{"timeoutSeconds": 30, "followRedirects": true, "cookieJar": true},
		})
		// connect abre uma sessão na coleção e devolve a primeira resposta.
		connect := func() dto.WSServerFrame {
			c := h.controle(t, ctx)
			defer func() { _ = c.CloseNow() }()
			if err := wsjson.Write(ctx, c, dto.WSClientFrame{Type: "start", CollectionID: col, SaveHistory: new(false),
				Request: &collection.Request{Name: "sala", URL: url + path}}); err != nil {
				t.Fatal(err)
			}
			return readFrame(t, ctx, c)
		}
		want := map[string]string{"/sala": "open", "/recusa": "error"}[path]
		if frame := connect(); frame.Type != want {
			t.Fatalf("%s: saída = %+v, quer %s", path, frame, want)
		}
		// O cookie é guardado logo depois da abertura (ou da recusa).
		var stored []execution.JarCookie
		for range 100 {
			h.do(http.MethodGet, "/api/collections/"+col+"/cookies", nil, &stored)
			if len(stored) > 0 {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if len(stored) != 1 || stored[0].Name != "sessao" || stored[0].Value != "abc" {
			t.Fatalf("%s: cookies da coleção = %+v, quer o do aperto de mão", path, stored)
		}
		// E volta no aperto de mão seguinte da mesma coleção.
		connect()
		if got := lastCookie.Load(); got != "sessao=abc" {
			t.Errorf("%s: o aperto de mão seguinte levou o Cookie %q, quer o guardado", path, got)
		}
	}
}
