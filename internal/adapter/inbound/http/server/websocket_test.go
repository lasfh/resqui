package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
)

// echoUpstream é um servidor de WebSocket que devolve o que recebe, com um
// prefixo para o teste saber que a mensagem passou por ele.
func echoUpstream(t *testing.T, handshake *http.Header) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if handshake != nil {
			*handshake = r.Header.Clone()
		}
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer c.CloseNow()
		for {
			_, data, err := c.Read(r.Context())
			if err != nil {
				return
			}
			if err := c.Write(r.Context(), websocket.MessageText, []byte("eco: "+string(data))); err != nil {
				return
			}
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// controle abre o socket de controle do resqui, o mesmo que a interface usa.
func (h *harness) controle(t *testing.T, ctx context.Context) *websocket.Conn {
	t.Helper()
	addr := "ws" + strings.TrimPrefix(h.srv.URL, "http") + "/api/ws"
	if h.token != "" {
		addr += "?token=" + h.token
	}
	c, _, err := websocket.Dial(ctx, addr, nil)
	if err != nil {
		t.Fatalf("conectar no socket de controle: %v", err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	return c
}

// readFrame lê a próxima mensagem do socket de controle.
func readFrame(t *testing.T, ctx context.Context, c *websocket.Conn) dto.WSServerFrame {
	t.Helper()
	var frame dto.WSServerFrame
	if err := wsjson.Read(ctx, c, &frame); err != nil {
		t.Fatalf("ler do socket de controle: %v", err)
	}
	return frame
}

// O socket de controle segue a liberação de desenvolvimento do CORS: só com
// AllowDevOrigins a interface servida pelo Vite, que é de outra origem,
// consegue abri-lo. Sem ela, e para qualquer outra origem sempre, o aperto de
// mão é recusado; quem não manda Origin (não é navegador) passa nos dois
// casos.
func TestControlSocketOnlyAllowsViteInDev(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cases := []struct {
		name    string
		dev     bool
		origin  string
		allowed bool
	}{
		{"o Vite, com a liberação", true, "http://localhost:5173", true},
		{"o Vite pelo IP, com a liberação", true, "http://127.0.0.1:5173", true},
		{"o Vite, sem a liberação", false, "http://localhost:5173", false},
		{"o Vite pelo IP, sem a liberação", false, "http://127.0.0.1:5173", false},
		// A liberação do socket é por host e porta (middleware.DevHosts),
		// e não pela origem inteira, como a do CORS: o esquema não entra na
		// comparação, e o Vite servido por https também passa.
		{"o Vite por https, com a liberação", true, "https://localhost:5173", true},
		{"o Vite por https, sem a liberação", false, "https://localhost:5173", false},
		{"outra origem, com a liberação", true, "https://atacante.example", false},
		{"outra porta do localhost, com a liberação", true, "http://localhost:3000", false},
		{"sem Origin, com a liberação", true, "", true},
		{"sem Origin, sem a liberação", false, "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarnessCom(t, Config{AllowDevOrigins: c.dev}, nil)
			headers := http.Header{}
			if c.origin != "" {
				headers.Set("Origin", c.origin)
			}
			conn, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(h.srv.URL, "http")+"/api/ws",
				&websocket.DialOptions{HTTPHeader: headers})
			if conn != nil {
				defer func() { _ = conn.CloseNow() }()
			}
			if c.allowed {
				if err != nil {
					t.Fatalf("o aperto de mão foi recusado: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("o aperto de mão de outra origem foi aceito")
			}
			if resp == nil || resp.StatusCode != http.StatusForbidden {
				t.Errorf("recusa = %v (%v), quer 403", resp, err)
			}
		})
	}
}

// Uma sessão de WebSocket do começo ao fim: o aperto de mão do destino leva as
// heranças da coleção, a mensagem enviada volta ecoada e numerada pelo Resqui,
// a recebida chega, o fim traz o resumo e o fechamento, e a sessão inteira vira
// uma linha do histórico.
func TestWebSocketConversationAndHistory(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	var handshake http.Header
	target := echoUpstream(t, &handshake)

	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{
		"name":      "Demo",
		"variables": []map[string]any{{"key": "host", "value": "ws" + strings.TrimPrefix(target.URL, "http"), "enabled": true}},
		"headers":   []map[string]any{{"key": "X-Da-Colecao", "value": "1", "enabled": true}},
	})
	id := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "sala", "method": "GET", "url": "{{host}}/sala",
	})

	var req collection.Request
	h.do(http.MethodGet, "/api/requests/"+id, nil, &req)

	c := h.controle(t, ctx)
	if err := wsjson.Write(ctx, c, dto.WSClientFrame{Type: "start", Request: &req, CollectionID: col}); err != nil {
		t.Fatal(err)
	}

	// O aperto de mão do destino leva as heranças da coleção, como numa
	// execução comum — é o resqui que conecta, não o navegador.
	opened := readFrame(t, ctx, c)
	if opened.Type != "open" || opened.Response == nil {
		t.Fatalf("abertura = %+v", opened)
	}
	if !opened.Response.WebSocket || opened.Response.Status != http.StatusSwitchingProtocols {
		t.Errorf("resposta do aperto de mão = %+v", opened.Response)
	}
	if handshake.Get("X-Da-Colecao") != "1" {
		t.Errorf("header herdado não chegou ao destino: %v", handshake)
	}

	if err := wsjson.Write(ctx, c, dto.WSClientFrame{Type: "send", Data: "oi"}); err != nil {
		t.Fatal(err)
	}
	// A ida volta ecoada pelo próprio resqui, já numerada: a tela mostra o que
	// de fato saiu, e não o que se digitou.
	sent := readFrame(t, ctx, c)
	if sent.Type != "message" || sent.Message.Direction != execution.WSSent || sent.Message.Data != "oi" {
		t.Fatalf("ida = %+v", sent)
	}
	received := readFrame(t, ctx, c)
	if received.Type != "message" || received.Message.Direction != execution.WSReceived {
		t.Fatalf("volta = %+v", received)
	}
	if received.Message.Data != "eco: oi" || received.Message.Index != 2 {
		t.Errorf("mensagem de volta = %+v", received.Message)
	}

	if err := wsjson.Write(ctx, c, dto.WSClientFrame{Type: "close", Code: 1000, Reason: "tchau"}); err != nil {
		t.Fatal(err)
	}
	closed := readFrame(t, ctx, c)
	if closed.Type != "closed" || closed.Response == nil {
		t.Fatalf("fim = %+v", closed)
	}
	if closed.Response.MessageCount != 2 || len(closed.Response.Messages) != 2 {
		t.Errorf("resumo da conversa = %+v", closed.Response)
	}
	if closed.Response.Close == nil || closed.Response.Close.Code != 1000 {
		t.Errorf("fechamento = %+v", closed.Response.Close)
	}

	// A sessão inteira vira uma linha do histórico, com a conversa guardada.
	waitHistory(t, h, func(hist []*execution.HistoryEntry) bool {
		return len(hist) == 1 && hist[0].Method == "WS" && hist[0].Response != nil &&
			hist[0].Response.MessageCount == 2
	})
}

// O destino que não sobe para WebSocket vira uma saída de erro que diz isso, e
// a tentativa fica no histórico.
func TestWebSocketReportsRejectedHandshake(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	// Um servidor HTTP comum: responde 200 e não sobe para WebSocket.
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("sou http"))
	}))
	defer plain.Close()

	h := newHarness(t)
	c := h.controle(t, ctx)
	req := collection.Request{Name: "recusado", URL: "ws" + strings.TrimPrefix(plain.URL, "http")}
	if err := wsjson.Write(ctx, c, dto.WSClientFrame{Type: "start", Request: &req}); err != nil {
		t.Fatal(err)
	}

	frame := readFrame(t, ctx, c)
	if frame.Type != "error" || !strings.Contains(frame.Error, "upgrade") {
		t.Fatalf("saída = %+v", frame)
	}
	// Mesmo recusada, a tentativa fica registrada: é isso que se vai reler
	// para entender por que a conexão não subiu.
	waitHistory(t, h, func(hist []*execution.HistoryEntry) bool {
		return len(hist) == 1 && hist[0].Method == "WS" && hist[0].Response != nil &&
			hist[0].Response.Error != ""
	})
}

// Com token configurado e sem ticket/cookie, o aperto de mão exige o token na query.
func TestWebSocketRequiresTokenInQuery(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	h := newHarnessCom(t, Config{Token: "segredo-de-teste"}, nil)
	addr := "ws" + strings.TrimPrefix(h.srv.URL, "http") + "/api/ws"

	if _, _, err := websocket.Dial(ctx, addr, nil); err == nil {
		t.Fatal("uma conexão sem token deveria ser recusada")
	}

	c, _, err := websocket.Dial(ctx, addr+"?token="+h.token, nil)
	if err != nil {
		t.Fatalf("com token na query deveria conectar: %v", err)
	}
	defer c.CloseNow()
}

// O socket de controle aceita ticket descartável (uso único) e cookie de
// sessão HttpOnly (navegador), sem exigir o token mestre na URL.
func TestWebSocketAcceptsTicketAndCookie(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	const master = "segredo-ws"
	h := newHarnessCom(t, Config{Token: master}, paginaFalsa())
	wsURL := "ws" + strings.TrimPrefix(h.srv.URL, "http") + "/api/ws"

	// 1. Ticket descartável: emitido pela API e consumido uma única vez.
	var tk struct {
		Ticket string `json:"ticket"`
	}
	if status := h.do(http.MethodPost, "/api/ws/ticket", nil, &tk); status != http.StatusOK || tk.Ticket == "" {
		t.Fatalf("POST /api/ws/ticket = %d %+v", status, tk)
	}
	cTicket, _, err := websocket.Dial(ctx, wsURL+"?ticket="+tk.Ticket, nil)
	if err != nil {
		t.Fatalf("WS com ticket válido falhou: %v", err)
	}
	_ = cTicket.CloseNow()
	if _, _, err := websocket.Dial(ctx, wsURL+"?ticket="+tk.Ticket, nil); err == nil {
		t.Error("replay do ticket no WS deveria falhar")
	}

	// 2. Cookie HttpOnly emitido em POST /api/auth/session.
	req, _ := http.NewRequest(http.MethodPost, h.srv.URL+"/api/auth/session", strings.NewReader(`{"token":"`+master+`"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	cookies := resp.Cookies()
	if len(cookies) != 1 {
		t.Fatalf("esperava 1 cookie de sessão, veio %+v", cookies)
	}
	opts := &websocket.DialOptions{
		HTTPHeader: http.Header{"Cookie": {cookies[0].Name + "=" + cookies[0].Value}},
	}
	cCookie, _, err := websocket.Dial(ctx, wsURL, opts)
	if err != nil {
		t.Fatalf("WS com cookie de sessão falhou: %v", err)
	}
	_ = cCookie.CloseNow()
}

// O socket de controle aceita a origem da própria interface e recusa a de outro
// site.
func TestWebSocketRejectsCrossOrigin(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	h := newHarness(t)
	addr := "ws" + strings.TrimPrefix(h.srv.URL, "http") + "/api/ws"

	// O navegador manda Origin no aperto de mão. Vindo da própria interface
	// ela bate com o host e passa; vinda de um site qualquer aberto na mesma
	// máquina, não — senão essa página abriria sockets pela API local.
	sameOrigin := &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{h.srv.URL}},
	}
	c, _, err := websocket.Dial(ctx, addr, sameOrigin)
	if err != nil {
		t.Fatalf("a própria interface deveria conectar: %v", err)
	}
	_ = c.CloseNow()

	otherOrigin := &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{"http://site-qualquer.example"}},
	}
	if _, _, err := websocket.Dial(ctx, addr, otherOrigin); err == nil {
		t.Error("uma origem de fora deveria ser recusada")
	}
}

// Mandar uma mensagem antes de conectar ao destino responde uma saída de erro.
func TestWebSocketRequiresStartFirst(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	h := newHarness(t)
	c := h.controle(t, ctx)
	if err := wsjson.Write(ctx, c, dto.WSClientFrame{Type: "send", Data: "sem conectar"}); err != nil {
		t.Fatal(err)
	}
	if frame := readFrame(t, ctx, c); frame.Type != "error" {
		t.Errorf("saída = %+v", frame)
	}
}

// waitHistory dá tempo à gravação, que acontece fora do caminho da
// resposta e por isso pode chegar um instante depois.
func waitHistory(t *testing.T, h *harness, ready func([]*execution.HistoryEntry) bool) {
	t.Helper()
	for range 50 {
		var hist []*execution.HistoryEntry
		h.do(http.MethodGet, "/api/history", nil, &hist)
		if ready(hist) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	var hist []*execution.HistoryEntry
	h.do(http.MethodGet, "/api/history", nil, &hist)
	t.Errorf("o histórico não ficou como esperado: %+v", hist)
}
