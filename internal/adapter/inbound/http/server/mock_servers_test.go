package server

import (
	"io"
	"net"
	"net/http"
	"strconv"
	"testing"
)

// testMockPayload é o que as rotas de mock devolvem, com o que o teste olha.
type testMockPayload struct {
	CollectionID string `json:"collectionId"`
	Enabled      bool   `json:"enabled"`
	Port         int    `json:"port"`
	Running      bool   `json:"running"`
	URL          string `json:"url"`
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("procurar porta livre: %v", err)
	}
	defer ln.Close()
	_, port, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatalf("ler porta: %v", err)
	}
	n, err := strconv.Atoi(port)
	if err != nil {
		t.Fatalf("porta inesperada %q: %v", port, err)
	}
	return n
}

// comMock cria uma coleção com um mock que devolve body em GET /quem.
func comMock(h *harness, name, body string) string {
	h.t.Helper()
	col := h.mustCreate("/api/collections", map[string]any{"name": name})
	h.mustCreate("/api/collections/"+col+"/mocks", map[string]any{
		"name": "quem", "method": "GET", "path": "/quem", "status": 200, "body": body,
	})
	return col
}

func enableMock(h *harness, collection string, port int) (testMockPayload, int) {
	h.t.Helper()
	var out testMockPayload
	code := h.do(http.MethodPut, "/api/collections/"+collection+"/mock",
		map[string]any{"enabled": true, "port": port}, &out)
	return out, code
}

func bodyOf(t *testing.T, url string) string {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("ler corpo: %v", err)
	}
	return string(b)
}

// Cada coleção tem o próprio servidor de mock; ligar/desligar um não afeta o outro.
func TestTwoCollectionsWithConcurrentMocks(t *testing.T) {
	h := newHarness(t)
	orders := comMock(h, "Pedidos", `{"de":"pedidos"}`)
	customers := comMock(h, "Clientes", `{"de":"clientes"}`)

	firstPort, secondPort := freePort(t), freePort(t)
	first, code := enableMock(h, orders, firstPort)
	if code != http.StatusOK || !first.Running {
		t.Fatalf("ligar o primeiro = %d, %+v", code, first)
	}
	second, code := enableMock(h, customers, secondPort)
	if code != http.StatusOK || !second.Running {
		t.Fatalf("ligar o segundo não devia derrubar o primeiro: %d, %+v", code, second)
	}

	if body := bodyOf(t, first.URL+"/quem"); body != `{"de":"pedidos"}` {
		t.Errorf("a primeira porta devolveu %s", body)
	}
	if body := bodyOf(t, second.URL+"/quem"); body != `{"de":"clientes"}` {
		t.Errorf("a segunda porta devolveu %s", body)
	}

	// A visão geral traz as duas, com o nome da coleção de cada uma.
	var overview []struct {
		CollectionID   string `json:"collectionId"`
		CollectionName string `json:"collectionName"`
		Running        bool   `json:"running"`
	}
	if code := h.do(http.MethodGet, "/api/mock", nil, &overview); code != http.StatusOK {
		t.Fatalf("visão geral = %d", code)
	}
	if len(overview) != 2 {
		t.Fatalf("a visão geral devia trazer os dois: %+v", overview)
	}
	for _, row := range overview {
		if !row.Running || row.CollectionName == "" {
			t.Errorf("linha incompleta na visão geral: %+v", row)
		}
	}

	// Desligar um não encosta no outro.
	var stopped testMockPayload
	if code := h.do(http.MethodPut, "/api/collections/"+orders+"/mock",
		map[string]any{"enabled": false}, &stopped); code != http.StatusOK {
		t.Fatalf("desligar = %d", code)
	}
	if stopped.Running {
		t.Error("o primeiro devia ter desligado")
	}
	if body := bodyOf(t, second.URL+"/quem"); body != `{"de":"clientes"}` {
		t.Errorf("o segundo devia continuar atendendo, veio %s", body)
	}
}

// Ligar o mock de uma coleção na porta que o de outra já ocupa é 409, e o
// primeiro continua no ar como estava.
func TestMockRejectsPortOfAnotherCollection(t *testing.T) {
	h := newHarness(t)
	orders := comMock(h, "Pedidos", "{}")
	customers := comMock(h, "Clientes", "{}")

	port := freePort(t)
	if _, code := enableMock(h, orders, port); code != http.StatusOK {
		t.Fatalf("ligar o primeiro = %d", code)
	}
	if _, code := enableMock(h, customers, port); code != http.StatusConflict {
		t.Fatalf("a porta tomada devia dar 409, veio %d", code)
	}

	// E o primeiro segue no ar: uma tentativa frustrada não custa o que já funcionava.
	var current testMockPayload
	h.do(http.MethodGet, "/api/collections/"+orders+"/mock", nil, &current)
	if !current.Running || current.Port != port {
		t.Errorf("o primeiro devia continuar como estava: %+v", current)
	}
}

func TestMockOfNonExistentCollection(t *testing.T) {
	h := newHarness(t)
	if code := h.do(http.MethodGet, "/api/collections/nao-existe/mock", nil, nil); code != http.StatusNotFound {
		t.Errorf("GET = %d, quer 404", code)
	}
	if code := h.do(http.MethodPut, "/api/collections/nao-existe/mock",
		map[string]any{"enabled": true}, nil); code != http.StatusNotFound {
		t.Errorf("PUT = %d, quer 404", code)
	}
}
