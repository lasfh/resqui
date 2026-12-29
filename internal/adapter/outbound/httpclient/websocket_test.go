package httpclient

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// wsEchoServer devolve cada mensagem recebida, e guarda o que veio no aperto
// de mão para o teste conferir.
func wsEchoServer(t *testing.T, handshake *http.Header) *httptest.Server {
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
			msgType, data, err := c.Read(r.Context())
			if err != nil {
				return
			}
			if err := c.Write(r.Context(), msgType, data); err != nil {
				return
			}
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// wsURL troca o esquema http do httptest pelo ws de um socket.
func wsURL(srv *httptest.Server) string { return "ws" + strings.TrimPrefix(srv.URL, "http") }

func TestSocketExchangesMessages(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var handshake http.Header
	srv := wsEchoServer(t, &handshake)

	session, opened, err := New().OpenSocket(ctx, Spec{
		URL:              "{{base}}/sala",
		Vars:             Vars{"base": wsURL(srv), "tok": "abc"},
		Query:            []shared.KeyValue{kv("sala", "1", true)},
		InheritedHeaders: []shared.KeyValue{kv("X-Da-Colecao", "1", true)},
		Headers:          []shared.KeyValue{kv("X-Proprio", "2", true)},
		Cookies:          []shared.KeyValue{kv("sessao", "{{tok}}", true)},
		Auth:             collection.Auth{Type: collection.AuthBearer, Token: "{{tok}}"},
	})
	if err != nil {
		t.Fatalf("abrir socket: %v (%+v)", err, opened)
	}
	defer session.Shutdown()

	// O aperto de mão leva tudo que uma execução comum levaria: heranças,
	// variáveis resolvidas, cookies e autenticação.
	if handshake.Get("X-Da-Colecao") != "1" || handshake.Get("X-Proprio") != "2" {
		t.Errorf("headers do aperto de mão = %v", handshake)
	}
	if handshake.Get("Authorization") != "Bearer abc" {
		t.Errorf("auth = %q", handshake.Get("Authorization"))
	}
	if handshake.Get("Cookie") != "sessao=abc" {
		t.Errorf("cookie = %q", handshake.Get("Cookie"))
	}
	if !opened.WebSocket || opened.Status != http.StatusSwitchingProtocols {
		t.Errorf("resposta do aperto de mão = %+v", opened)
	}
	if opened.Network == nil || opened.Network.RemoteAddress == "" {
		t.Errorf("a conexão deveria estar descrita: %+v", opened.Network)
	}
	if !strings.Contains(opened.Request.URL, "sala=1") {
		t.Errorf("query não entrou na URL: %q", opened.Request.URL)
	}

	sent, err := session.Send(ctx, "oi")
	if err != nil {
		t.Fatal(err)
	}
	if sent.Direction != execution.WSSent || sent.Index != 1 || sent.Size != 2 {
		t.Errorf("mensagem enviada = %+v", sent)
	}

	received, err := session.Receive(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if received.Direction != execution.WSReceived || received.Data != "oi" || received.Index != 2 {
		t.Errorf("mensagem recebida = %+v", received)
	}
	if received.Binary {
		t.Error("texto não deveria vir marcado como binário")
	}
}

// O socket abre sempre em HTTP/1.1: a versão fixada na coleção, inclusive o
// HTTP/3, que nem por TCP vai, não pode impedi-lo de conectar.
func TestSocketIgnoresHTTP3Version(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	srv := wsEchoServer(t, nil)

	session, opened, err := New().OpenSocket(ctx, Spec{URL: wsURL(srv), Options: Options{HTTPVersion: HTTP3}})
	if err != nil {
		t.Fatalf("abrir socket: %v (%+v)", err, opened)
	}
	defer session.Shutdown()
	if opened.Network == nil || opened.Network.HTTPVersion != "HTTP/1.1" {
		t.Errorf("rede = %+v, quer HTTP/1.1", opened.Network)
	}
	if _, err := session.Send(ctx, "oi"); err != nil {
		t.Fatal(err)
	}
	if m, err := session.Receive(ctx); err != nil || m.Data != "oi" {
		t.Errorf("eco = %+v, err = %v", m, err)
	}
}

func TestSocketSendsAndReceivesBinary(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	srv := wsEchoServer(t, nil)

	session, _, err := New().OpenSocket(ctx, Spec{URL: wsURL(srv)})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Shutdown()

	data := []byte{0x00, 0xff, 0x10}
	if _, err := session.SendBinary(ctx, data); err != nil {
		t.Fatal(err)
	}
	received, err := session.Receive(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Nem toda sequência de bytes é texto: ela vai em base64, marcada.
	if !received.Binary || received.Data != base64.StdEncoding.EncodeToString(data) {
		t.Errorf("binário = %+v", received)
	}
	if received.Size != 3 {
		t.Errorf("tamanho = %d, quer 3", received.Size)
	}
}

func TestSocketReportsClose(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		c.Close(websocket.StatusGoingAway, "servidor de saída")
	}))
	t.Cleanup(srv.Close)

	session, _, err := New().OpenSocket(ctx, Spec{URL: wsURL(srv)})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Shutdown()

	_, err = session.Receive(ctx)
	if err == nil {
		t.Fatal("a sessão deveria ter terminado")
	}
	// Toda leitura termina em erro; o normal é que o erro seja a despedida.
	closeInfo := EndOfSession(err)
	if closeInfo.Code != int(websocket.StatusGoingAway) || closeInfo.Reason != "servidor de saída" {
		t.Errorf("fim da sessão = %+v", closeInfo)
	}
}

func TestSocketRejectedByNonWebSocketServer(t *testing.T) {
	var got captured
	srv := serverEcho(t, &got)

	_, resp, err := New().OpenSocket(context.Background(), Spec{URL: wsURL(srv)})
	if err == nil {
		t.Fatal("um servidor HTTP comum não deveria virar socket")
	}
	if resp == nil || !strings.Contains(resp.Error, "upgrade") {
		t.Errorf("erro = %+v", resp)
	}
	// Mesmo falhando, o que se descobriu da conexão continua valendo.
	if resp.Network == nil {
		t.Error("a tentativa deveria descrever a conexão")
	}
}

func TestEhWebSocket(t *testing.T) {
	cases := map[string]bool{
		"ws://localhost:8080/sala": true,
		"WSS://exemplo.com":        true,
		" ws://com-espaco ":        true,
		"http://exemplo.com":       false,
		"https://exemplo.com/ws":   false,
		"{{base}}/sala":            false,
	}
	for in, want := range cases {
		if got := EhWebSocket(in); got != want {
			t.Errorf("EhWebSocket(%q) = %v, quer %v", in, got, want)
		}
	}
}

// As duas pontas numeram pela mesma sequência, cada uma na sua goroutine: quem
// lê do destino e quem envia para ele. O teste só diz alguma coisa sob -race,
// que é como o CI roda — sem ele, uma corrida no contador passa calada.
func TestSocketSequencesBothSidesWithoutRace(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	srv := wsEchoServer(t, nil)
	session, _, err := New().OpenSocket(ctx, Spec{URL: wsURL(srv)})
	if err != nil {
		t.Fatalf("abrir: %v", err)
	}
	defer session.Shutdown()

	const exchanges = 100
	indices := make(chan int, 2*exchanges)
	doneRead := make(chan error, 1)
	go func() {
		for range exchanges {
			m, err := session.Receive(ctx)
			if err != nil {
				doneRead <- err
				return
			}
			indices <- m.Index
		}
		doneRead <- nil
	}()
	for range exchanges {
		m, err := session.Send(ctx, "oi")
		if err != nil {
			t.Fatalf("enviar: %v", err)
		}
		indices <- m.Index
	}
	if err := <-doneRead; err != nil {
		t.Fatalf("receber: %v", err)
	}
	close(indices)

	// Numeração repetida faria duas mensagens disputarem a mesma linha na tela.
	seen := map[int]bool{}
	for i := range indices {
		if seen[i] {
			t.Fatalf("o índice %d saiu em duas mensagens", i)
		}
		seen[i] = true
	}
	if len(seen) != 2*exchanges {
		t.Errorf("numeradas = %d, quer %d", len(seen), 2*exchanges)
	}
}
