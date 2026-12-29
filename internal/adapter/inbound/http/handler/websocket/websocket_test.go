package websocket

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	svcwebsocket "github.com/lasfh/resqui/internal/application/websocket"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

func TestProxyBridgesBrowserConn(t *testing.T) {
	opened := &execution.Response{WebSocket: true, Status: 101, Request: execution.ExecutedRequest{Method: "GET", URL: "ws://destino.test/sala"}}
	var readFrames []dto.WSClientFrame
	svc := newFakeService(func(ctx context.Context, control svcwebsocket.ConnControl) error {
		for range 3 {
			in, err := control.Read(ctx)
			if err != nil {
				t.Errorf("Ler: %v", err)
				return nil
			}
			readFrames = append(readFrames, in)
		}
		for _, out := range []dto.WSServerFrame{
			{Type: "open", Response: opened},
			{Type: "message", Message: &execution.WSMessage{Index: 1, Direction: execution.WSSent, Data: "oi", Size: 2}},
			{Type: "error", Error: "conteúdo binário inválido"},
			{Type: "closed", Response: &execution.Response{WebSocket: true, Status: 101, MessageCount: 1, Close: &execution.WSClose{Code: 1000}}},
		} {
			if err := control.Write(ctx, out); err != nil {
				t.Errorf("Escrever %s: %v", out.Type, err)
			}
		}
		control.Close()
		return nil
	})
	conn := dialWS(t, startServer(t, NewHandler(svc, discardLog, nil), nil), nil)

	sendFrame(t, conn, `{"type":"start","request":{"name":"sala","method":"GET","url":"ws://destino.test/sala"},"collectionId":"c1","environmentId":"e1","saveHistory":false,"campoQueNaoExiste":1}`)
	sendFrame(t, conn, `{"type":"send","data":"AAEC","binary":true}`)
	sendFrame(t, conn, `{"type":"close","code":4000,"reason":"tchau"}`)

	// Cada mensagem é um quadro de texto com o JSON dela e a quebra de linha
	// do fim, na ordem em que o serviço as escreveu.
	const respPrefix = `{"status":101,"statusText":"","headers":null,"body":"","bodyBase64":false,"size":0,"durationMs":0,"contentType":"","webSocket":true,`
	for _, want := range []string{
		`{"type":"open","response":` + respPrefix + `"request":{"method":"GET","url":"ws://destino.test/sala","headers":null}}}`,
		`{"type":"message","message":{"index":1,"direction":"out","data":"oi","size":2,"elapsedMs":0}}`,
		`{"type":"error","error":"conteúdo binário inválido"}`,
		`{"type":"closed","response":` + respPrefix + `"messageCount":1,"close":{"code":1000},"request":{"method":"","url":"","headers":null}}}`,
	} {
		if got := readFrame(t, conn); got != want+"\n" {
			t.Errorf("quadro = %q\nquer     %q", got, want+"\n")
		}
	}
	// E a despedida é a normal, sem motivo.
	if closeMsg := readClose(t, conn); closeMsg != normalClose {
		t.Errorf("fim = %v, quer o fechamento normal (1000) sem motivo", closeMsg)
	}

	svc.wait(t)
	dontSave := false
	if len(readFrames) != 3 {
		t.Fatalf("o serviço leu %d mensagens, quer 3", len(readFrames))
	}
	start := readFrames[0]
	if start.Type != "start" || start.Request == nil || start.Request.Name != "sala" || start.Request.URL != "ws://destino.test/sala" ||
		start.CollectionID != "c1" || start.EnvironmentID != "e1" || start.SaveHistory == nil || *start.SaveHistory != dontSave {
		t.Errorf("start lido = %+v (requisição %+v)", start, start.Request)
	}
	if readFrames[1] != (dto.WSClientFrame{Type: "send", Data: "AAEC", Binary: true}) {
		t.Errorf("send lido = %+v", readFrames[1])
	}
	if readFrames[2] != (dto.WSClientFrame{Type: "close", Code: 4000, Reason: "tchau"}) {
		t.Errorf("close lido = %+v", readFrames[2])
	}
	if n := svc.calls.Load(); n != 1 {
		t.Errorf("o serviço foi chamado %d vezes, quer 1", n)
	}
}

func TestProxySendsServiceErrorOverSocket(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want map[i18n.Locale]string
	}{
		{
			"a recusa de quem não mandou o start", i18n.New("a primeira mensagem precisa ser um start"),
			map[i18n.Locale]string{
				i18n.PtBR: "a primeira mensagem precisa ser um start", i18n.En: "the first message must be a start", i18n.Es: "el primer mensaje debe ser un start",
			},
		},
		{
			// O erro com tipo — o do preparo — sai sem o envelope: a mensagem
			// é a da causa, traduzida elo a elo.
			"a recusa com tipo", apperr.FromRepository(shared.ErrNotFound, i18n.New("buscar coleção")),
			map[i18n.Locale]string{
				i18n.PtBR: "buscar coleção: não encontrado", i18n.En: "get collection: not found", i18n.Es: "obtener la colección: no encontrado",
			},
		},
		{
			"a falha do banco, com a causa", apperr.FromRepository(errors.New("disco cheio"), i18n.New("buscar coleção")),
			map[i18n.Locale]string{i18n.PtBR: "buscar coleção: disco cheio", i18n.En: "get collection: disco cheio"},
		},
		{
			"o erro que ninguém classificou nem traduziu", errors.New("o engine quebrou"),
			map[i18n.Locale]string{i18n.PtBR: "o engine quebrou", i18n.Es: "o engine quebrou"},
		},
	}
	for _, tc := range cases {
		for locale, message := range tc.want {
			t.Run(tc.name+"/"+string(locale), func(t *testing.T) {
				svc := newFakeService(func(context.Context, svcwebsocket.ConnControl) error { return tc.err })
				conn := dialWS(t, startServer(t, NewHandler(svc, discardLog, nil), func(r *http.Request) *http.Request {
					return r.WithContext(i18n.WithLocale(r.Context(), locale))
				}), nil)

				if got, want := readFrame(t, conn), fmt.Sprintf(`{"type":"error","error":%q}`+"\n", message); got != want {
					t.Errorf("quadro = %q\nquer     %q", got, want)
				}
				if closeMsg := readClose(t, conn); closeMsg != normalClose {
					t.Errorf("fim = %v, quer o fechamento normal (1000)", closeMsg)
				}
			})
		}
	}
}

func TestProxyDropsConnectionWhenServiceReturns(t *testing.T) {
	svc := newFakeService(func(context.Context, svcwebsocket.ConnControl) error { return nil })
	conn := dialWS(t, startServer(t, NewHandler(svc, discardLog, nil), nil), nil)
	if closeMsg := readClose(t, conn); closeMsg != noClose {
		t.Errorf("fim = %v, quer a conexão derrubada sem despedida", closeMsg)
	}
}

func TestProxyRejectsHandshake(t *testing.T) {
	svc := newFakeService(func(context.Context, svcwebsocket.ConnControl) error {
		t.Error("o serviço foi chamado num aperto de mão recusado")
		return nil
	})
	addr := startServer(t, NewHandler(svc, discardLog, nil), nil)

	resp, err := http.Get("http" + strings.TrimPrefix(addr, "ws"))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUpgradeRequired || string(body) != "WebSocket protocol violation: Connection header \"\" does not contain Upgrade\n" {
		t.Errorf("GET comum = %d %q, quer 426 com a frase do protocolo", resp.StatusCode, body)
	}
	if resp.Header.Get("Upgrade") != "websocket" || resp.Header.Get("Connection") != "Upgrade" || resp.Header.Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Errorf("cabeçalhos do 426 = %v", resp.Header)
	}

	_, resp, err = websocket.Dial(t.Context(), addr, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": []string{"http://site-qualquer.example"}}})
	if err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("origem de outro site = %v (%v), quer 403", resp, err)
	}
	body, _ = io.ReadAll(resp.Body)
	if want := fmt.Sprintf("request Origin %q is not authorized for Host %q\n", "site-qualquer.example", strings.TrimPrefix(addr, "ws://")); string(body) != want {
		t.Errorf("corpo do 403 = %q, quer %q", body, want)
	}
	if n := svc.calls.Load(); n != 0 {
		t.Errorf("o serviço foi chamado %d vezes", n)
	}
}

func TestProxyAcceptsConfiguredOrigins(t *testing.T) {
	viteOrigins := []string{"localhost:5173", "127.0.0.1:5173"}
	cases := []struct {
		name     string
		origins  []string
		origin   string // vazia é pedido sem Origin; "a própria" é a do servidor
		accepted bool
	}{
		{"o Vite, com a liberação", viteOrigins, "http://localhost:5173", true},
		{"o Vite pelo IP, com a liberação", viteOrigins, "http://127.0.0.1:5173", true},
		{"o Vite por https, com a liberação", viteOrigins, "https://localhost:5173", true},
		{"o Vite, sem a liberação", nil, "http://localhost:5173", false},
		{"o Vite por https, sem a liberação", nil, "https://localhost:5173", false},
		{"outra porta do localhost, com a liberação", viteOrigins, "http://localhost:3000", false},
		{"outro site, com a liberação", viteOrigins, "https://atacante.example", false},
		{"a própria origem, sem a liberação", nil, "a própria", true},
		{"a própria origem, com a liberação", viteOrigins, "a própria", true},
		{"sem Origin, sem a liberação", nil, "", true},
		{"sem Origin, com a liberação", viteOrigins, "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := newFakeService(func(context.Context, svcwebsocket.ConnControl) error { return nil })
			addr := startServer(t, NewHandler(svc, discardLog, c.origins), nil)
			headers := http.Header{}
			switch c.origin {
			case "":
			case "a própria":
				headers.Set("Origin", "http"+strings.TrimPrefix(addr, "ws"))
			default:
				headers.Set("Origin", c.origin)
			}
			conn, resp, err := websocket.Dial(t.Context(), addr, &websocket.DialOptions{HTTPHeader: headers})
			if conn != nil {
				defer func() { _ = conn.CloseNow() }()
			}
			if c.accepted {
				if err != nil {
					t.Fatalf("o aperto de mão foi recusado: %v", err)
				}
				svc.wait(t)
				return
			}
			if err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
				t.Errorf("recusa = %v (%v), quer 403", resp, err)
			}
			if n := svc.calls.Load(); n != 0 {
				t.Errorf("o serviço foi chamado %d vezes num aperto de mão recusado", n)
			}
		})
	}
}

func TestProxyDoesNotNegotiateCompressionOrSubprotocol(t *testing.T) {
	svc := newFakeService(func(ctx context.Context, control svcwebsocket.ConnControl) error {
		if err := control.Write(ctx, dto.WSServerFrame{Type: "open"}); err != nil {
			t.Errorf("Escrever: %v", err)
		}
		control.Close()
		return nil
	})
	addr := startServer(t, NewHandler(svc, discardLog, nil), nil)
	conn, resp, err := websocket.Dial(t.Context(), addr, &websocket.DialOptions{
		Subprotocols:    []string{"resqui.v1", "graphql-ws"},
		CompressionMode: websocket.CompressionContextTakeover,
	})
	if err != nil {
		t.Fatalf("o aperto de mão de quem oferece compressão e subprotocolo foi recusado: %v", err)
	}
	defer func() { _ = conn.CloseNow() }()

	if resp.StatusCode != http.StatusSwitchingProtocols || resp.Header.Get("Upgrade") != "websocket" || resp.Header.Get("Connection") != "Upgrade" {
		t.Errorf("aperto de mão = %d, com os cabeçalhos %v; quer a troca para WebSocket", resp.StatusCode, resp.Header)
	}
	if got := resp.Header.Values("Sec-WebSocket-Extensions"); len(got) != 0 {
		t.Errorf("o aperto de mão combinou a extensão %q; quer nenhuma", got)
	}
	if got := resp.Header.Values("Sec-WebSocket-Protocol"); len(got) != 0 || conn.Subprotocol() != "" {
		t.Errorf("o aperto de mão combinou o subprotocolo %q (%q na conexão); quer nenhum", got, conn.Subprotocol())
	}
	// E a conversa segue como a de quem não ofereceu nada.
	if got := readFrame(t, conn); got != `{"type":"open"}`+"\n" {
		t.Errorf("quadro = %q", got)
	}
	if closeMsg := readClose(t, conn); closeMsg != normalClose {
		t.Errorf("fim = %v, quer o fechamento normal", closeMsg)
	}
}

func TestProxyLimitsClientMessageSize(t *testing.T) {
	const limit = 1 << 20
	sized := func(n int) string {
		const tmpl = `{"type":"send","data":""}`
		return `{"type":"send","data":"` + strings.Repeat("a", n-len(tmpl)) + `"}`
	}
	var readMsg dto.WSClientFrame
	var secondErr error
	svc := newFakeService(func(ctx context.Context, control svcwebsocket.ConnControl) error {
		var err error
		if readMsg, err = control.Read(ctx); err != nil {
			t.Errorf("a mensagem do tamanho do teto não foi lida: %v", err)
			return nil
		}
		_, secondErr = control.Read(ctx)
		return nil
	})
	conn := dialWS(t, startServer(t, NewHandler(svc, discardLog, nil), nil), nil)
	sendFrame(t, conn, sized(limit))
	sendFrame(t, conn, sized(limit+1))
	if closeMsg := readClose(t, conn); closeMsg != `1009 "read limited at 1048577 bytes"` {
		t.Errorf("fim = %v, quer 1009 (mensagem grande demais), com o teto no motivo", closeMsg)
	}
	svc.wait(t)
	if readMsg.Type != "send" || len(readMsg.Data) != limit-len(`{"type":"send","data":""}`) {
		t.Errorf("a mensagem do tamanho do teto chegou com %d bytes de conteúdo", len(readMsg.Data))
	}
	if secondErr == nil {
		t.Error("a mensagem um byte além do teto foi lida")
	}
}

func TestProxyRejectsUnreadableMessage(t *testing.T) {
	for name, frame := range map[string]string{"malformada": `{"type":`, "vazia": ``, "de tipo errado": `{"type":7}`, "uma lista": `[1]`} {
		t.Run(name, func(t *testing.T) {
			var readErr error
			svc := newFakeService(func(ctx context.Context, control svcwebsocket.ConnControl) error {
				_, readErr = control.Read(ctx)
				return nil
			})
			conn := dialWS(t, startServer(t, NewHandler(svc, discardLog, nil), nil), nil)
			sendFrame(t, conn, frame)
			if closeMsg := readClose(t, conn); closeMsg != `1007 "failed to unmarshal JSON"` {
				t.Errorf("fim = %v, quer 1007 (conteúdo inválido)", closeMsg)
			}
			svc.wait(t)
			if readErr == nil {
				t.Error("a mensagem que não se lê foi entregue ao serviço sem erro")
			}
		})
	}
}

func TestCanceledReadClosesConnection(t *testing.T) {
	reading := make(chan struct{})
	var readErr, writeErr error
	svc := newFakeService(func(ctx context.Context, control svcwebsocket.ConnControl) error {
		convCtx, cancel := context.WithCancel(ctx)
		go func() {
			<-reading
			// Um instante para a leitura estar mesmo de pé.
			time.Sleep(50 * time.Millisecond)
			cancel()
		}()
		close(reading)
		_, readErr = control.Read(convCtx)
		writeErr = control.Write(context.WithoutCancel(ctx), dto.WSServerFrame{Type: "closed"})
		control.Close()
		return nil
	})
	conn := dialWS(t, startServer(t, NewHandler(svc, discardLog, nil), nil), nil)
	if closeMsg := readClose(t, conn); closeMsg != noClose {
		t.Errorf("fim = %v, quer a conexão derrubada sem despedida", closeMsg)
	}
	svc.wait(t)
	if !errors.Is(readErr, context.Canceled) {
		t.Errorf("a leitura interrompida voltou com %v, quer o cancelamento", readErr)
	}
	if writeErr == nil {
		t.Error("a escrita depois da leitura interrompida não falhou")
	}
}

func TestCompletedReadSurvivesTimeoutCancel(t *testing.T) {
	svc := newFakeService(func(ctx context.Context, control svcwebsocket.ConnControl) error {
		timeoutCtx, cancel := context.WithTimeout(ctx, time.Minute)
		if _, err := control.Read(timeoutCtx); err != nil {
			t.Errorf("Ler: %v", err)
		}
		cancel()
		if err := control.Write(ctx, dto.WSServerFrame{Type: "open"}); err != nil {
			t.Errorf("a escrita depois de o prazo da leitura ser solto falhou: %v", err)
		}
		control.Close()
		return nil
	})
	conn := dialWS(t, startServer(t, NewHandler(svc, discardLog, nil), nil), nil)
	sendFrame(t, conn, `{"type":"start"}`)
	if got := readFrame(t, conn); got != `{"type":"open"}`+"\n" {
		t.Errorf("quadro = %q", got)
	}
	if closeMsg := readClose(t, conn); closeMsg != normalClose {
		t.Errorf("fim = %v, quer o fechamento normal", closeMsg)
	}
}

func TestBlockedWriteReturnsOnContextCancel(t *testing.T) {
	var writes int
	var lastErr error
	svc := newFakeService(func(ctx context.Context, control svcwebsocket.ConnControl) error {
		convCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		timer := time.AfterFunc(300*time.Millisecond, cancel)
		defer timer.Stop()
		large := execution.WSMessage{Direction: execution.WSReceived, Data: strings.Repeat("x", 1<<20)}
		// A interface não lê nada: as mensagens enchem a conexão, e uma
		// escrita fica presa até o contexto cair.
		for writes = range 10_000 {
			if lastErr = control.Write(convCtx, dto.WSServerFrame{Type: "message", Message: &large}); lastErr != nil {
				break
			}
		}
		return nil
	})
	conn := dialWS(t, startServer(t, NewHandler(svc, discardLog, nil), nil), nil)
	svc.wait(t)
	_ = conn.CloseNow()
	if lastErr == nil {
		t.Errorf("as %d escritas passaram todas; quer a que parou com o contexto", writes+1)
	}
}

func TestConcurrentWrites(t *testing.T) {
	const messages = 200
	svc := newFakeService(func(ctx context.Context, control svcwebsocket.ConnControl) error {
		var wg sync.WaitGroup
		for i := range messages {
			wg.Go(func() {
				m := execution.WSMessage{Index: i + 1, Direction: execution.WSReceived, Data: strings.Repeat("x", 100+i)}
				if err := control.Write(ctx, dto.WSServerFrame{Type: "message", Message: &m}); err != nil {
					t.Errorf("Escrever %d: %v", i, err)
				}
			})
		}
		wg.Wait()
		control.Close()
		return nil
	})
	conn := dialWS(t, startServer(t, NewHandler(svc, discardLog, nil), nil), nil)
	var seen []int
	for range messages {
		frame := readFrame(t, conn)
		var idx int
		var content string
		if _, err := fmt.Sscanf(frame, `{"type":"message","message":{"index":%d,"direction":"in","data":%q`, &idx, &content); err != nil {
			t.Fatalf("quadro que não é uma mensagem inteira (%v): %.80q", err, frame)
		}
		if content != strings.Repeat("x", 100+idx-1) {
			t.Errorf("a mensagem %d chegou com %d bytes de conteúdo", idx, len(content))
		}
		seen = append(seen, idx)
	}
	slices.Sort(seen)
	for i, idx := range seen {
		if idx != i+1 {
			t.Fatalf("mensagens recebidas = %v; quer cada uma das %d, uma vez", seen, messages)
		}
	}
	if closeMsg := readClose(t, conn); closeMsg != normalClose {
		t.Errorf("fim = %v, quer o fechamento normal", closeMsg)
	}
}

func TestWriteWaitsForLock(t *testing.T) {
	wrote := make(chan error, 1)
	svc := newFakeService(func(ctx context.Context, c svcwebsocket.ConnControl) error {
		ctrl := c.(*connControl)
		ctrl.writeMu.Lock()
		go func() { wrote <- ctrl.Write(ctx, dto.WSServerFrame{Type: "open"}) }()
		select {
		case err := <-wrote:
			t.Errorf("a mensagem saiu com a trava de escrita tomada (%v)", err)
		case <-time.After(100 * time.Millisecond):
		}
		ctrl.writeMu.Unlock()
		if err := <-wrote; err != nil {
			t.Errorf("Escrever: %v", err)
		}
		ctrl.Close()
		return nil
	})
	conn := dialWS(t, startServer(t, NewHandler(svc, discardLog, nil), nil), nil)
	if got := readFrame(t, conn); got != `{"type":"open"}`+"\n" {
		t.Errorf("quadro = %q", got)
	}
	if closeMsg := readClose(t, conn); closeMsg != normalClose {
		t.Errorf("fim = %v, quer o fechamento normal", closeMsg)
	}
}
