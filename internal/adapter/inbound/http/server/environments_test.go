package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Remover um ambiente responde 204, sem corpo, e ele deixa de existir: a
// busca e a segunda remoção dão 404, cada uma com o contexto dela, e os
// outros ambientes da coleção ficam.
func TestDeleteEnvironment(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	kept := h.mustCreate("/api/collections/"+col+"/environments", map[string]any{"name": "fica"})
	removed := h.mustCreate("/api/collections/"+col+"/environments", map[string]any{"name": "sai"})

	if code, body := h.rawSyncRequest(http.MethodDelete, "/api/environments/"+removed, nil, nil); code != http.StatusNoContent || len(body) != 0 {
		t.Fatalf("DELETE = %d %q, quer 204 sem corpo", code, body)
	}
	var failure map[string]string
	if code := h.do(http.MethodGet, "/api/environments/"+removed, nil, &failure); code != http.StatusNotFound || failure["error"] != "buscar ambiente: não encontrado" {
		t.Errorf("buscar o removido = %d %q", code, failure["error"])
	}
	if code := h.do(http.MethodDelete, "/api/environments/"+removed, nil, &failure); code != http.StatusNotFound || failure["error"] != "remover ambiente: não encontrado" {
		t.Errorf("remover de novo = %d %q", code, failure["error"])
	}
	var envs []environment.Environment
	h.do(http.MethodGet, "/api/collections/"+col+"/environments", nil, &envs)
	if len(envs) != 1 || envs[0].ID != kept {
		t.Errorf("ambientes depois da remoção = %+v, quer só o que ficou", envs)
	}
}

// Limpar o histórico responde 204, sem corpo, e a lista volta vazia — [], e
// não null. Limpar o que já está vazio dá no mesmo.
func TestClearHistory(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	defer target.Close()

	h := newHarness(t)
	for range 3 {
		if code := h.do(http.MethodPost, "/api/run", map[string]any{
			"request": map[string]any{"name": "r", "method": "GET", "url": target.URL},
		}, nil); code != http.StatusOK {
			t.Fatalf("run = %d", code)
		}
	}
	var history []execution.HistoryEntry
	if h.do(http.MethodGet, "/api/history", nil, &history); len(history) != 3 {
		t.Fatalf("%d execuções no histórico, quer 3", len(history))
	}
	if h.do(http.MethodGet, "/api/history?limit=2", nil, &history); len(history) != 2 {
		t.Errorf("com limit=2 vieram %d execuções", len(history))
	}

	for _, phase := range []string{"com execuções", "já vazio"} {
		if code, body := h.rawSyncRequest(http.MethodDelete, "/api/history", nil, nil); code != http.StatusNoContent || len(body) != 0 {
			t.Fatalf("DELETE (%s) = %d %q, quer 204 sem corpo", phase, code, body)
		}
		if raw := strings.TrimSpace(string(h.cru(http.MethodGet, "/api/history"))); raw != "[]" {
			t.Errorf("histórico depois de limpar (%s) = %s, quer []", phase, raw)
		}
	}
}

// heldPUT é um PUT cujo corpo o teste segura. O pedido vai com
// "Expect: 100-continue", e o servidor só responde o 100 quando o handler
// começa a ler o corpo — depois, portanto, de tudo o que ele confere antes (a
// busca que dá o 404). É o sinal, sem relógio, de que o handler já leu o
// registro e está parado na leitura do corpo.
type heldPUT struct {
	// lendoOCorpo fecha quando o servidor responde 100 Continue.
	lendoOCorpo chan struct{}
	// corpo é por onde o teste manda o corpo, quando quiser.
	corpo *io.PipeWriter
	// resposta recebe o que o servidor respondeu.
	resposta chan putResponse
}

// putResponse é a resposta de um heldPUT, ou o erro do pedido.
type putResponse struct {
	status int
	corpo  []byte
	err    error
}

// startPUT manda o PUT e só volta quando o handler dele chegou à leitura do
// corpo. lang, quando há, vai no Accept-Language.
func (h *harness) startPUT(path, lang string) *heldPUT {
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
	if lang != "" {
		r.Header.Set("Accept-Language", lang)
	}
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

// terminar manda o corpo que faltava e devolve a resposta do PUT.
func (p *heldPUT) terminar(t *testing.T, body string) (int, []byte) {
	t.Helper()
	if _, err := io.WriteString(p.corpo, body); err != nil {
		t.Fatalf("enviar o corpo: %v", err)
	}
	if err := p.corpo.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case done := <-p.resposta:
		if done.err != nil {
			t.Fatalf("o PUT falhou: %v", done.err)
		}
		return done.status, done.corpo
	case <-time.After(10 * time.Second):
		t.Fatal("o PUT não respondeu depois de o corpo chegar")
		return 0, nil
	}
}

// O PUT do ambiente lê o registro UMA vez, antes do corpo — é a busca que dá
// o 404 —, e é sobre o que leu que aplica o corpo e grava. O que outro pedido
// fizer enquanto o corpo ainda está chegando não é relido: o ambiente apagado
// nesse meio-tempo é o não encontrado da gravação, e o que outro PUT gravou é
// sobrescrito por inteiro (a última gravação vence, com o que leu).
func TestEnvironmentPUTUsesRecordReadBeforeBody(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})

	deleted := map[string]string{
		"":   "atualizar ambiente: não encontrado",
		"en": "update environment: not found",
		"es": "actualizar el entorno: no encontrado",
	}
	for lang, want := range deleted {
		t.Run("apagado enquanto o corpo chegava "+lang, func(t *testing.T) {
			env := h.mustCreate("/api/collections/"+col+"/environments", map[string]any{"name": "alvo"})
			put := h.startPUT("/api/environments/"+env, lang)
			if code := h.do(http.MethodDelete, "/api/environments/"+env, nil, nil); code != http.StatusNoContent {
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
		oldVars := []shared.KeyValue{{Key: "antiga", Value: "1", Enabled: true}}
		env := h.mustCreate("/api/collections/"+col+"/environments", map[string]any{"name": "original", "variables": oldVars})
		// O PUT A só muda o nome; o B, que entra e termina no meio, só as
		// variáveis.
		a := h.startPUT("/api/environments/"+env, "")
		if code := h.do(http.MethodPut, "/api/environments/"+env, map[string]any{
			"variables": []shared.KeyValue{{Key: "nova-do-B", Value: "2", Enabled: true}},
		}, nil); code != http.StatusOK {
			t.Fatalf("PUT B = %d", code)
		}
		code, raw := a.terminar(t, `{"name":"nome do A"}`)
		var responded, saved environment.Environment
		if err := json.Unmarshal(raw, &responded); err != nil || code != http.StatusOK {
			t.Fatalf("PUT A = %d %s (%v)", code, raw, err)
		}
		h.do(http.MethodGet, "/api/environments/"+env, nil, &saved)
		// O A gravou o que leu antes do corpo, com o nome dele por cima: as
		// variáveis do B não foram relidas, e se perderam.
		for where, e := range map[string]environment.Environment{"a resposta do PUT A": responded, "o que ficou gravado": saved} {
			if e.Name != "nome do A" || len(e.Variables) != 1 || e.Variables[0].Key != "antiga" {
				t.Errorf("%s = %q com %+v, quer \"nome do A\" com a variável antiga", where, e.Name, e.Variables)
			}
		}
	})
}
