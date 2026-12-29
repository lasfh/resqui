package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket/wsjson"

	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
)

// A geração de um alvo WebSocket sem ctx.websocket(...) deve emitir aviso: a
// rota usa Validate do contexto, que conhece o transporte de cada alvo.
func TestAIGenerationWarnsWebSocketTargetWithoutCtxWebsocket(t *testing.T) {
	c := newAIScenario(t, true)
	c.raw(http.MethodPut, "/api/ai/key", map[string]any{"apiKey": fakeAIKey}, nil)
	col := c.mustCreate("/api/collections", map[string]any{"name": "Chat"})
	req := c.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "Chat", "method": "GET", "url": "ws://localhost:9999/chat"})
	output := `{"mocks":[{"target":"T1","name":"Chat","code":"function handle(req, ctx) { return { body: 'oi' } }"}],"state":"","notes":"n"}`
	c.anthropic.mu.Lock()
	c.anthropic.respond = sseResponse(output, 0)
	c.anthropic.mu.Unlock()
	code, _, body := c.raw(http.MethodPost, "/api/collections/"+col+"/mocks/generate",
		map[string]any{"prompt": "eco", "requestIds": []string{req}, "language": "en"}, map[string]string{"Accept-Language": "en"})
	if code != http.StatusOK {
		t.Fatalf("geração = %d %s", code, body)
	}
	events := readSSEStream(t, body)
	if len(events) == 0 || events[len(events)-1].name != ai.MockGenerationEventResult {
		t.Fatalf("a geração não terminou com o resultado: %+v", events)
	}
	var res ai.MockGenerationResult
	if err := json.Unmarshal([]byte(events[len(events)-1].data), &res); err != nil {
		t.Fatal(err)
	}
	c.anthropic.mu.Lock()
	sent := c.anthropic.bodies[len(c.anthropic.bodies)-1]
	c.anthropic.mu.Unlock()
	if !strings.Contains(sent, "transport: websocket") {
		t.Errorf("o contexto enviado não diz que o alvo é WebSocket")
	}
	if !strings.Contains(strings.Join(res.Warnings, "\n"), "ctx.websocket") {
		t.Errorf("faltou o aviso do alvo de WebSocket sem ctx.websocket: %q", res.Warnings)
	}
}

// previewWithHistory pede a prévia da geração de um alvo, com ou sem as
// últimas respostas do histórico.
func (c *aiScenario) previewWithHistory(t *testing.T, col, req string, enabled bool) ai.MockGenerationPreview {
	t.Helper()
	body := map[string]any{"prompt": "x", "requestIds": []string{req}, "includeExampleBodies": true, "includeLastResponses": enabled}
	code, _, raw := c.raw(http.MethodPost, "/api/collections/"+col+"/mocks/generate/preview", body, map[string]string{"Accept-Language": "en"})
	if code != http.StatusOK {
		t.Fatalf("prévia = %d %s", code, raw)
	}
	var p ai.MockGenerationPreview
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

// Os primeiros eventos de uma resposta SSE executada pela tela (/run em
// fluxo, que grava os eventos no histórico) entram no contexto da prévia, pela
// mesma limpeza dos corpos: o segredo da coleção e o access_token que vieram
// no evento saem ocultos. Sem as últimas respostas pedidas, nada do histórico.
func TestAIPreviewUsesHistoryEvents(t *testing.T) {
	c := newAIScenario(t, false)
	c.raw(http.MethodPut, "/api/ai/key", map[string]any{"apiKey": fakeAIKey}, nil)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		for i := 1; i <= 3; i++ {
			fmt.Fprintf(w, ": batimento\n\nevent: tick\nid: %d\ndata: {\"n\":%d,\"eco\":\"VAZOU-segredo-da-colecao\",\"access_token\":\"VAZOU-pelo-nome\"}\n\n", i, i)
			w.(http.Flusher).Flush()
		}
	}))
	t.Cleanup(target.Close)
	col := c.mustCreate("/api/collections", map[string]any{"name": "Eventos",
		"variables": []map[string]any{{"key": "token", "value": "VAZOU-segredo-da-colecao", "enabled": true, "secret": true}}})
	req := c.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "Eventos", "method": "GET", "url": target.URL + "/eventos",
		"headers": []map[string]any{{"key": "Accept", "value": "text/event-stream", "enabled": true}}})

	// A execução como a tela faz: em fluxo, que grava os eventos.
	code, _, body := c.raw(http.MethodPost, "/api/requests/"+req+"/run", map[string]any{"stream": true}, nil)
	if code != http.StatusOK || !strings.Contains(body, "event: end") {
		t.Fatalf("run = %d %s", code, body)
	}
	waitHistory(t, c.harness, func(hist []*execution.HistoryEntry) bool {
		return len(hist) == 1 && hist[0].Response != nil && len(hist[0].Response.Events) > 0
	})

	p := c.previewWithHistory(t, col, req, true)
	if i := strings.Index(p.Context, "VAZOU"); i >= 0 {
		t.Errorf("a prévia leva segredo: %q", p.Context[max(0, i-80):min(len(p.Context), i+60)])
	}
	if !strings.Contains(p.Context, "first server-sent events received (from history):\n- event: tick, id: 1") ||
		!strings.Contains(p.Context, `"access_token":"‹oculto›"`) || strings.Contains(p.Context, "batimento") {
		t.Errorf("faltou a amostra dos eventos (sem os batimentos):\n%s", p.Context)
	}
	if warnings := strings.Join(p.Warnings, "\n"); !strings.Contains(warnings, "from history, was used") {
		t.Errorf("avisos = %q", p.Warnings)
	}

	p = c.previewWithHistory(t, col, req, false)
	if strings.Contains(p.Context, "from history") || strings.Contains(p.Context, "tick") {
		t.Errorf("sem as últimas respostas, a prévia leva o histórico:\n%s", p.Context)
	}
}

// Uma requisição ws:// já enviada (a sessão está no histórico, com o método
// WS) não leva a prévia a mandar "envie a requisição": as primeiras mensagens
// entram no contexto, limpas.
func TestAIPreviewUsesHistoryWebSocketMessages(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	c := newAIScenario(t, false)
	c.raw(http.MethodPut, "/api/ai/key", map[string]any{"apiKey": fakeAIKey}, nil)
	target := echoUpstream(t, nil)
	col := c.mustCreate("/api/collections", map[string]any{"name": "Sala",
		"variables": []map[string]any{{"key": "token", "value": "VAZOU-segredo-da-colecao", "enabled": true, "secret": true}}})
	id := c.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "eco", "method": "GET", "url": "ws" + strings.TrimPrefix(target.URL, "http") + "/eco"})

	before := c.previewWithHistory(t, col, id, true)
	if warnings := strings.Join(before.Warnings, "\n"); !strings.Contains(warnings, "send the request or save an example") {
		t.Fatalf("antes de enviar, o aviso devia pedir o envio: %q", before.Warnings)
	}

	var req collection.Request
	c.do(http.MethodGet, "/api/requests/"+id, nil, &req)
	ws := c.controle(t, ctx)
	if err := wsjson.Write(ctx, ws, dto.WSClientFrame{Type: "start", Request: &req, CollectionID: col}); err != nil {
		t.Fatal(err)
	}
	if s := readFrame(t, ctx, ws); s.Type != "open" {
		t.Fatalf("abertura = %+v", s)
	}
	if err := wsjson.Write(ctx, ws, dto.WSClientFrame{Type: "send", Data: `{"tipo":"oi","segredo":"VAZOU-segredo-da-colecao"}`}); err != nil {
		t.Fatal(err)
	}
	readFrame(t, ctx, ws)
	readFrame(t, ctx, ws)
	if err := wsjson.Write(ctx, ws, dto.WSClientFrame{Type: "close", Code: 1000}); err != nil {
		t.Fatal(err)
	}
	readFrame(t, ctx, ws)
	waitHistory(t, c.harness, func(hist []*execution.HistoryEntry) bool {
		return len(hist) == 1 && hist[0].Method == "WS" && hist[0].Response != nil && hist[0].Response.MessageCount == 2
	})

	p := c.previewWithHistory(t, col, id, true)
	if i := strings.Index(p.Context, "VAZOU"); i >= 0 {
		t.Errorf("a prévia leva segredo: %q", p.Context[max(0, i-80):min(len(p.Context), i+60)])
	}
	if !strings.Contains(p.Context, "transport: websocket") || !strings.Contains(p.Context, "first WebSocket messages (from history):\n- from the client") ||
		!strings.Contains(p.Context, `"tipo":"oi"`) || !strings.Contains(p.Context, "- from the server") {
		t.Errorf("faltou a amostra das mensagens:\n%s", p.Context)
	}
	warnings := strings.Join(p.Warnings, "\n")
	if strings.Contains(warnings, "send the request") || !strings.Contains(warnings, "from history, was used") {
		t.Errorf("a prévia ainda manda enviar a requisição já enviada: %q", p.Warnings)
	}
}
