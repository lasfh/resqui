package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	hsync "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/sync"
	"github.com/lasfh/resqui/internal/domain/collection"
)

// endlessBody gera um payload infinito até total bytes e contabiliza o que foi lido.
type endlessBody struct {
	prefix []byte
	total  int64
	read   int64
}

// Read entrega o começo e depois letras, e conta o que entregou.
func (c *endlessBody) Read(p []byte) (int, error) {
	if c.read >= c.total {
		return 0, io.EOF
	}
	n := min(int64(len(p)), c.total-c.read)
	for i := range n {
		if pos := c.read + i; pos < int64(len(c.prefix)) {
			p[i] = c.prefix[pos]
		} else {
			p[i] = 'a'
		}
	}
	c.read += n
	return int(n), nil
}

func (c *endlessBody) Close() error { return nil }

// oneOfEach cria, pela API, um recurso de cada tipo que as rotas pedem no
// caminho e devolve os ids pelo nome do segmento, como materializeRoute os espera.
func oneOfEach(t *testing.T, h *harness) map[string]string {
	t.Helper()
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "r", "url": "http://127.0.0.1:1"})
	ids := map[string]string{
		"collections":  col,
		"requests":     req,
		"folders":      h.mustCreate("/api/collections/"+col+"/folders", map[string]any{"name": "p"}),
		"environments": h.mustCreate("/api/collections/"+col+"/environments", map[string]any{"name": "e"}),
		"flows":        h.mustCreate("/api/collections/"+col+"/flows", map[string]any{"name": "f", "steps": []map[string]any{{"requestId": req}}}),
		"mocks":        h.mustCreate("/api/collections/"+col+"/mocks", map[string]any{"name": "m", "method": "GET", "path": "/x", "status": 200}),
		"files":        h.uploadArquivo("nota.txt", "text/plain", "conteúdo"),
	}
	var withExample collection.Request
	if code := h.do(http.MethodPost, "/api/requests/"+req+"/examples", map[string]any{"name": "ok", "status": 200}, &withExample); code != http.StatusCreated {
		t.Fatalf("criar exemplo = %d", code)
	}
	ids["examples"] = withExample.Examples[0].ID
	return ids
}

// Envia um corpo aberto de 80 MiB (JSON ou multipart) direto ao roteador — sem
// rede, para contagem exata — em todas as rotas. Rotas que não leem corpo não
// podem consumir nenhum byte; as demais devem parar no próprio teto com 413.
func TestNoRouteReadsBodyPastLimit(t *testing.T) {
	const total = 80 << 20
	// O maior teto de corpo da API: o do envelope de uma coleção sincronizada
	// (TestTetosDeCorpoTemOValorDeSempre fixa os valores).
	const maxLimit = int64(hsync.MaxEnvelope)
	if maxLimit >= total {
		t.Fatalf("o corpo do teste (%d bytes) não passa do maior teto (%d)", total, maxLimit)
	}
	readers := 0
	for _, route := range packageRoutes(t) {
		t.Run(route.String(), func(t *testing.T) {
			h, srv := harnessWithServer(t)
			path := materializeRoute(route.padrao, oneOfEach(t, h))

			body := &endlessBody{prefix: []byte(`{"name":"`), total: total}
			contentType := "application/json"
			if route.String() == "POST /api/files" {
				body.prefix = []byte("--limite\r\nContent-Disposition: form-data; name=\"file\"; filename=\"x.bin\"\r\n\r\n")
				contentType = "multipart/form-data; boundary=limite"
			}
			r := httptest.NewRequest(route.metodo, path, body)
			r.Host = "127.0.0.1:7378"
			r.ContentLength = total
			r.Header.Set("Content-Type", contentType)
			w := httptest.NewRecorder()
			srv.Handler().ServeHTTP(w, r)

			if body.read > maxLimit+1 {
				t.Errorf("leu %d bytes do corpo: mais que o maior teto da API (%d)", body.read, maxLimit)
			}
			if body.read > 0 {
				readers++
				if w.Code != http.StatusRequestEntityTooLarge {
					t.Errorf("leu %d bytes de um corpo que não acaba e respondeu %d, quer 413", body.read, w.Code)
				}
			}
			// O envio de arquivos está em rotasSemCorpo por ter um teste de
			// tamanho só dele; lê o corpo, e com teto.
			noBody := route.metodo == http.MethodGet || (rotasSemCorpo[route.String()] && route.String() != "POST /api/files")
			if noBody && body.read != 0 {
				t.Errorf("leu %d bytes do corpo, e é uma rota que não lê corpo (GET, ou de rotasSemCorpo)", body.read)
			}
		})
	}
	// Conferência do próprio teste: se o corpo deixasse de chegar às rotas,
	// ele não pode passar sem ter medido nada.
	if readers < 50 {
		t.Errorf("só %d rotas leram o corpo; a medida quebrou", readers)
	}
}
