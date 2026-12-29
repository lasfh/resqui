package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"sync"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/dto"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
)

// startMCPPUT é o startPUT de environments_test.go com o header do
// cliente MCP: manda o PUT e só volta quando o handler dele chegou à leitura
// do corpo — depois, portanto, de tudo o que ele confere e lê antes.
func (h *harness) startMCPPUT(path string) *heldPUT {
	h.t.Helper()
	reader, writer := io.Pipe()
	p := &heldPUT{lendoOCorpo: make(chan struct{}), corpo: writer, resposta: make(chan putResponse, 1)}
	var once sync.Once
	trace := &httptrace.ClientTrace{Got100Continue: func() { once.Do(func() { close(p.lendoOCorpo) }) }}
	r, err := http.NewRequestWithContext(httptrace.WithClientTrace(h.t.Context(), trace), http.MethodPut, h.srv.URL+path, reader)
	if err != nil {
		h.t.Fatal(err)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Expect", "100-continue")
	r.Header.Set(handler.ClientHeader, handler.ClientMCP)
	go func() {
		resp, err := h.srv.Client().Do(r)
		if err != nil {
			p.resposta <- putResponse{err: err}
			return
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		p.resposta <- putResponse{status: resp.StatusCode, corpo: body, err: err}
	}()
	select {
	case <-p.lendoOCorpo:
	case done := <-p.resposta:
		h.t.Fatalf("o PUT respondeu sem ler o corpo: %d %s (%v)", done.status, done.corpo, done.err)
	case <-time.After(10 * time.Second):
		h.t.Fatal("o servidor não chegou a ler o corpo do PUT")
	}
	return p
}

// PUT de mock lê o registro uma única vez antes do corpo (last-write-wins).
func TestMockPUTUsesStateReadBeforeBody(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	mocks := "/api/collections/" + col + "/mocks"

	deleted := map[string]string{
		"":   "atualizar mock: não encontrado",
		"en": "update mock: not found",
		"es": "actualizar el mock: no encontrado",
	}
	for lang, want := range deleted {
		t.Run("apagado enquanto o corpo chegava "+lang, func(t *testing.T) {
			m := h.mustCreate(mocks, map[string]any{"name": "alvo", "path": "/alvo"})
			put := h.startPUT("/api/mocks/"+m, lang)
			if code := h.do(http.MethodDelete, "/api/mocks/"+m, nil, nil); code != http.StatusNoContent {
				t.Fatalf("DELETE = %d", code)
			}
			code, raw := put.terminar(t, `{"name":"novo nome"}`)
			var failure map[string]string
			_ = json.Unmarshal(raw, &failure)
			if code != http.StatusNotFound || failure["error"] != want {
				t.Errorf("PUT = %d %s, quer 404 %q", code, raw, want)
			}
		})
	}

	t.Run("outro PUT enquanto o corpo chegava", func(t *testing.T) {
		m := h.mustCreate(mocks, map[string]any{"name": "original", "path": "/original", "status": 200})
		// O PUT A só muda o nome; o B, que entra e termina no meio, só o
		// status.
		a := h.startPUT("/api/mocks/"+m, "")
		if code := h.do(http.MethodPut, "/api/mocks/"+m, map[string]any{"status": 404}, nil); code != http.StatusOK {
			t.Fatalf("PUT B = %d", code)
		}
		code, raw := a.terminar(t, `{"name":"nome do A"}`)
		var responded, stored dommock.Mock
		if err := json.Unmarshal(raw, &responded); err != nil || code != http.StatusOK {
			t.Fatalf("PUT A = %d %s (%v)", code, raw, err)
		}
		h.do(http.MethodGet, "/api/mocks/"+m, nil, &stored)
		// O A gravou o que leu antes do corpo, com o nome dele por cima: o
		// status do B não foi relido, e se perdeu.
		for where, mock := range map[string]dommock.Mock{"a resposta do PUT A": responded, "o que ficou gravado": stored} {
			if mock.Name != "nome do A" || mock.Status != 200 {
				t.Errorf("%s = %q com status %d, quer \"nome do A\" com o status de antes (200)", where, mock.Name, mock.Status)
			}
		}
	})
}

// PUT da configuração do mock lê a coleção e a configuração uma única vez antes
// do corpo (last-write-wins; coleção apagada no meio falha na gravação).
func TestMockConfigPUTUsesStateReadBeforeBody(t *testing.T) {
	h := newHarness(t)

	t.Run("outro PUT enquanto o corpo chegava", func(t *testing.T) {
		col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
		route := "/api/collections/" + col + "/mock"
		var before dto.MockPayload
		if code := h.do(http.MethodPut, route, map[string]any{"seed": `{"a":1}`}, &before); code != http.StatusOK {
			t.Fatalf("PUT do estado inicial = %d", code)
		}
		// O PUT A só muda a porta; o B, que entra e termina no meio, só o
		// estado inicial.
		a := h.startPUT(route, "")
		if code := h.do(http.MethodPut, route, map[string]any{"seed": `{"b":2}`}, nil); code != http.StatusOK {
			t.Fatalf("PUT B = %d", code)
		}
		code, raw := a.terminar(t, fmt.Sprintf(`{"port":%d}`, before.Port+1))
		var responded, stored dto.MockPayload
		if err := json.Unmarshal(raw, &responded); err != nil || code != http.StatusOK {
			t.Fatalf("PUT A = %d %s (%v)", code, raw, err)
		}
		h.do(http.MethodGet, route, nil, &stored)
		// O A gravou a configuração que leu antes do corpo, com a porta dele
		// por cima: o estado inicial do B não foi relido, e se perdeu.
		for where, cfg := range map[string]dto.MockPayload{"a resposta do PUT A": responded, "o que ficou gravado": stored} {
			if cfg.Port != before.Port+1 || cfg.Seed != `{"a":1}` {
				t.Errorf("%s = porta %d com o estado inicial %s; quer a porta %d com o estado inicial de antes", where, cfg.Port, cfg.Seed, before.Port+1)
			}
		}
	})

	// O cliente MCP não muda o estado inicial, e o que conta como mudança é a
	// diferença para o que o PUT dele leu antes do corpo — não para o que
	// outro pedido gravou enquanto o corpo chegava. O corpo que não fala do
	// estado inicial passa, e o estado inicial volta a ser o que foi lido.
	t.Run("o estado inicial trocado enquanto o corpo do MCP chegava", func(t *testing.T) {
		col := h.mustCreate("/api/collections", map[string]any{"name": "Loja do agente"})
		route := "/api/collections/" + col + "/mock"
		var before dto.MockPayload
		if code := h.do(http.MethodPut, route, map[string]any{"seed": `{"a":1}`}, &before); code != http.StatusOK {
			t.Fatalf("PUT do estado inicial = %d", code)
		}
		a := h.startMCPPUT(route)
		if code := h.do(http.MethodPut, route, map[string]any{"seed": `{"b":2}`}, nil); code != http.StatusOK {
			t.Fatalf("PUT B = %d", code)
		}
		code, raw := a.terminar(t, fmt.Sprintf(`{"port":%d}`, before.Port+1))
		var stored dto.MockPayload
		h.do(http.MethodGet, route, nil, &stored)
		if code != http.StatusOK || stored.Port != before.Port+1 || stored.Seed != `{"a":1}` {
			t.Errorf("PUT do MCP = %d %s; ficou a porta %d com o estado inicial %s; quer 200, a porta %d e o estado inicial de antes",
				code, raw, stored.Port, stored.Seed, before.Port+1)
		}
	})

	writes := map[string]string{
		"":   "erro interno do servidor",
		"en": "internal server error",
		"es": "error interno del servidor",
	}
	for lang, want := range writes {
		t.Run("coleção apagada enquanto o corpo chegava "+lang, func(t *testing.T) {
			col := h.mustCreate("/api/collections", map[string]any{"name": "Efêmera"})
			put := h.startPUT("/api/collections/"+col+"/mock", lang)
			if code := h.do(http.MethodDelete, "/api/collections/"+col, nil, nil); code != http.StatusNoContent {
				t.Fatalf("DELETE = %d", code)
			}
			code, raw := put.terminar(t, `{"enabled":false}`)
			var failure map[string]string
			_ = json.Unmarshal(raw, &failure)
			// A coleção não é buscada de novo: quem a dá por falta é o banco,
			// ao gravar a configuração de uma coleção que não existe mais; a
			// resposta HTTP 500 não expõe a mensagem interna.
			if code != http.StatusInternalServerError || failure["error"] != want {
				t.Errorf("PUT = %d %s, quer 500 %q", code, raw, want)
			}
		})
	}
}
