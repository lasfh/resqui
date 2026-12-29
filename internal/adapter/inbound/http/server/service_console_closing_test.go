package server

import (
	"bufio"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
)

// O aviso de encerramento interrompe apenas o laço do fluxo SSE: a busca do
// serviço ainda usa o contexto do pedido (404 para inexistente), e o fluxo
// existente envia o estado e encerra imediatamente.
func TestServiceConsoleRequestedWhileServerShuttingDown(t *testing.T) {
	srvInstance := serverWith(t, func(_ *sqlite.Repository, deps *Deps) { deps.Services = newFakeServiceManager() })
	h := harnessDe(t, srvInstance)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	svc := createService(t, h, col, testService("api", "/api"))

	srvInstance.vida.Shutdown()

	for locale, want := range map[string]string{
		"":   `{"error":"buscar serviço: não encontrado"}`,
		"en": `{"error":"get service: not found"}`,
		"es": `{"error":"obtener el servicio: no encontrado"}`,
	} {
		code, raw := h.rawSyncRequest(http.MethodGet, "/api/services/nao-existe/events", nil, map[string]string{"Accept-Language": locale})
		if got := strings.TrimSpace(string(raw)); code != http.StatusNotFound || got != want {
			t.Errorf("console do serviço que não existe, com o servidor encerrando (%q) = %d %s; quer 404 %s", locale, code, got, want)
		}
	}

	// O fluxo tem de terminar sozinho: o prazo é só para o teste não ficar
	// preso se ele não terminar.
	client := *h.srv.Client()
	client.Timeout = 10 * time.Second
	resp, err := client.Get(h.srv.URL + "/api/services/" + svc.ID + "/events")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if contentType := resp.Header.Get("Content-Type"); resp.StatusCode != http.StatusOK || !strings.HasPrefix(contentType, "text/event-stream") {
		t.Fatalf("console com o servidor encerrando = %d (%s); quer 200 e o fluxo", resp.StatusCode, contentType)
	}
	reader := bufio.NewReader(resp.Body)
	if ev := readEvents(t, reader, 1); len(ev) != 1 || ev[0].nome != "state" || !strings.Contains(ev[0].dado, `"serviceId":"`+svc.ID+`"`) {
		t.Fatalf("primeiro evento = %+v; quer o estado do serviço", ev)
	}
	if _, err := io.ReadAll(reader); err != nil {
		t.Errorf("o console pedido com o servidor encerrando não terminou: %v", err)
	}
}
