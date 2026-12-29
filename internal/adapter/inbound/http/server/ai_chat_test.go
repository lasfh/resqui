package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/service"
)

// chatOwnersViaAPI cria uma coleção com um serviço (via repositório, pois a
// rota exige o gerente) e um mock, e devolve as duas rotas de ai-chat.
func chatOwnersViaAPI(t *testing.T) (*harness, string, string) {
	t.Helper()
	h, st := harnessComLoja(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	svc := service.MockService{CollectionID: col, Name: "api", PathPrefix: "/", Mode: service.MockServiceModePreset,
		Preset: service.ServicePresetNode, Image: "node:lts-alpine", Port: 8080,
		Files: []service.ServiceFile{{Path: "server.js", Content: "console.log('oi')"}}}
	if err := st.CreateService(t.Context(), &svc); err != nil {
		t.Fatal(err)
	}
	mockID := h.mustCreate("/api/collections/"+col+"/mocks", map[string]any{"name": "m", "method": "GET", "path": "/x", "status": 200})
	return h, "/api/services/" + svc.ID + "/ai-chat", "/api/mocks/" + mockID + "/ai-chat"
}

func chatBody(entries ...map[string]any) map[string]any {
	if entries == nil {
		entries = []map[string]any{}
	}
	return map[string]any{"entries": entries}
}

func chatEntry(id, prompt string) map[string]any {
	return map[string]any{"id": id, "at": "2026-12-21T18:00:00Z", "prompt": prompt, "status": "ok"}
}

// As seis rotas: GET vazio, PUT, GET do gravado, PUT que troca a lista,
// DELETE (204, também sem conversa) e o GET vazio de novo.
func TestAIChatViaRoutes(t *testing.T) {
	h, svcPath, mockPath := chatOwnersViaAPI(t)
	for name, path := range map[string]string{"serviço": svcPath, "mock": mockPath} {
		t.Run(name, func(t *testing.T) {
			code, raw := h.rawSyncRequest(http.MethodGet, path, nil, nil)
			if code != http.StatusOK || strings.TrimSpace(string(raw)) != `{"entries":[]}` {
				t.Fatalf("GET sem conversa = %d %s", code, raw)
			}

			full := chatEntry("e1", "crie o CRUD de "+name)
			full["notes"] = "usei express"
			full["warnings"] = []string{"sem banco"}
			full["provider"], full["model"], full["durationMs"] = "openai", "gpt", 1200
			full["changes"] = []map[string]any{{"path": "server.js", "kind": "new"}}
			full["targets"], full["console"], full["fresh"] = 2, true, true
			var saved ai.AIChat
			if code := h.do(http.MethodPut, path, chatBody(full), &saved); code != http.StatusOK {
				t.Fatalf("PUT = %d", code)
			}
			if len(saved.Entries) != 1 || saved.Entries[0].Notes != "usei express" || saved.Entries[0].Targets != 2 {
				t.Fatalf("resposta do PUT = %+v", saved)
			}
			var read ai.AIChat
			if code := h.do(http.MethodGet, path, nil, &read); code != http.StatusOK || len(read.Entries) != 1 ||
				read.Entries[0].Changes[0].Kind != "new" || !read.Entries[0].Fresh || read.Entries[0].DurationMS != 1200 {
				t.Fatalf("GET = %d %+v", code, read)
			}

			marked := chatEntry("e1", "crie o CRUD de "+name)
			marked["applied"] = true
			if code := h.do(http.MethodPut, path, chatBody(marked, chatEntry("e2", "mais um")), &saved); code != http.StatusOK {
				t.Fatalf("PUT de novo = %d", code)
			}
			if h.do(http.MethodGet, path, nil, &read); len(read.Entries) != 2 || !read.Entries[0].Applied {
				t.Fatalf("regravado = %+v", read)
			}

			for range 2 {
				if code, raw := h.rawSyncRequest(http.MethodDelete, path, nil, nil); code != http.StatusNoContent || len(raw) != 0 {
					t.Fatalf("DELETE = %d %s", code, raw)
				}
			}
			if code, raw := h.rawSyncRequest(http.MethodGet, path, nil, nil); code != http.StatusOK || strings.TrimSpace(string(raw)) != `{"entries":[]}` {
				t.Fatalf("GET depois do DELETE = %d %s", code, raw)
			}
		})
	}
}

// Dono que não existe: 404 nas três, com o "não encontrado" de sempre, no
// idioma do pedido.
func TestAIChatMissingOwner(t *testing.T) {
	h, _, _ := chatOwnersViaAPI(t)
	for _, tc := range []struct{ path, want, wantEn string }{
		{"/api/services/nao-existe/ai-chat", "buscar serviço: não encontrado", "not found"},
		{"/api/mocks/nao-existe/ai-chat", "buscar mock: não encontrado", "not found"},
	} {
		for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
			var body any
			if method == http.MethodPut {
				body = chatBody(chatEntry("e1", "p"))
			}
			code, raw := h.rawSyncRequest(method, tc.path, body, nil)
			if code != http.StatusNotFound || !strings.Contains(string(raw), tc.want) {
				t.Errorf("%s %s = %d %s", method, tc.path, code, raw)
			}
			code, raw = h.rawSyncRequest(method, tc.path, body, map[string]string{"Accept-Language": "en"})
			if code != http.StatusNotFound || !strings.Contains(string(raw), tc.wantEn) {
				t.Errorf("%s %s em inglês = %d %s", method, tc.path, code, raw)
			}
		}
	}
}

// Corpo inválido é 400 com o motivo (e nada gravado); acima de 1 MiB, 413.
func TestAIChatInvalidBody(t *testing.T) {
	h, svcPath, mockPath := chatOwnersViaAPI(t)
	noPrompt := chatEntry("e1", "")
	badStatus := chatEntry("e1", "p")
	badStatus["status"] = "aplicada"
	for _, path := range []string{svcPath, mockPath} {
		for _, tc := range []struct {
			name, body, want string
			wantEn           string
		}{
			{"campo desconhecido", `{"entries":[],"outro":1}`, "corpo inválido", "invalid body"},
			{"campo desconhecido na entrada", `{"entries":[{"id":"e1","at":"2026-12-21T18:00:00Z","prompt":"p","status":"ok","x":1}]}`, "corpo inválido", "invalid body"},
			{"JSON quebrado", `{"entries":`, "corpo inválido", "invalid body"},
			{"data inválida", `{"entries":[{"id":"e1","at":"ontem","prompt":"p","status":"ok"}]}`, "corpo inválido", "invalid body"},
			{"sem pedido", mustJSON(t, chatBody(noPrompt)), "entrada 1: o pedido é obrigatório", "entry 1: the prompt is required"},
			{"estado desconhecido", mustJSON(t, chatBody(badStatus)), `entrada 1: estado desconhecido: \"aplicada\"`, "entry 1: unknown status"},
			{"id repetido", mustJSON(t, chatBody(chatEntry("a", "p"), chatEntry("a", "q"))), `entrada 2: o id \"a\" se repete`, "entry 2: the id"},
		} {
			code, raw := h.rawHTTPRequestBytes(http.MethodPut, path, []byte(tc.body), nil)
			if code != http.StatusBadRequest || !strings.Contains(string(raw), tc.want) {
				t.Errorf("%s %s = %d %s", path, tc.name, code, raw)
			}
			code, raw = h.rawHTTPRequestBytes(http.MethodPut, path, []byte(tc.body), map[string]string{"Accept-Language": "en"})
			if code != http.StatusBadRequest || !strings.Contains(string(raw), tc.wantEn) {
				t.Errorf("%s %s em inglês = %d %s", path, tc.name, code, raw)
			}
		}
		var read ai.AIChat
		if h.do(http.MethodGet, path, nil, &read); len(read.Entries) != 0 {
			t.Errorf("um corpo inválido gravou: %+v", read)
		}

		// Acima de 1 MiB: 413, mesmo que o JSON fosse válido. E 1 MiB de
		// conversa de verdade (200 entradas com notas de 4 KiB) cabe.
		oversized := oversizedBody(ai.MaxAIChatBodyBytes)
		if code, raw := h.rawHTTPRequestBytes(http.MethodPut, path, oversized, nil); code != http.StatusRequestEntityTooLarge ||
			!strings.Contains(string(raw), "o corpo passa do limite de 1 MiB") {
			t.Errorf("%s acima de 1 MiB = %d %s", path, code, raw)
		}
		fullList := make([]map[string]any, ai.MaxAIChatEntries)
		for i := range fullList {
			fullList[i] = chatEntry(fmt.Sprintf("e%d", i), "p")
			fullList[i]["notes"] = strings.Repeat("n", 4<<10)
		}
		if b := mustJSON(t, chatBody(fullList...)); len(b) > ai.MaxAIChatBodyBytes {
			t.Fatalf("o corpo de teste passou de 1 MiB: %d", len(b))
		}
		if code, raw := h.rawSyncRequest(http.MethodPut, path, chatBody(fullList...), nil); code != http.StatusOK {
			t.Errorf("%s com 200 entradas = %d %.200s", path, code, raw)
		}
	}
}

// O cliente MCP recebe 403 nas seis rotas, antes de ler o corpo e antes de
// conferir o dono — e a conversa gravada fica como estava.
func TestAIChatRejectsMCP(t *testing.T) {
	h, svcPath, mockPath := chatOwnersViaAPI(t)
	for _, path := range []string{svcPath, mockPath} {
		if code := h.do(http.MethodPut, path, chatBody(chatEntry("e1", "p")), nil); code != http.StatusOK {
			t.Fatalf("PUT = %d", code)
		}
	}
	mcp := map[string]string{handler.ClientHeader: handler.ClientMCP}
	for _, path := range []string{svcPath, mockPath, "/api/services/nao-existe/ai-chat", "/api/mocks/nao-existe/ai-chat"} {
		for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
			var body []byte
			if method == http.MethodPut {
				body = []byte(`{"entries":`) // malformado: a recusa vem antes da leitura
			}
			code, raw := h.rawHTTPRequestBytes(method, path, body, mcp)
			if code != http.StatusForbidden || !strings.Contains(string(raw), "o cliente MCP não pode usar a integração com a IA") {
				t.Errorf("MCP %s %s = %d %s", method, path, code, raw)
			}
		}
	}
	for _, path := range []string{svcPath, mockPath} {
		var read ai.AIChat
		if h.do(http.MethodGet, path, nil, &read); len(read.Entries) != 1 {
			t.Errorf("o MCP mexeu na conversa de %s: %+v", path, read)
		}
	}
}

// Apagar o serviço ou o mock pela rota leva a conversa: o mesmo id não
// responde mais (404). O serviço é apagado pelo repositório (a rota pede o
// gerente); o mock, pela rota.
func TestAIChatDeletedWithOwner(t *testing.T) {
	h, svcPath, mockPath := chatOwnersViaAPI(t)
	for _, path := range []string{svcPath, mockPath} {
		if code := h.do(http.MethodPut, path, chatBody(chatEntry("e1", "p")), nil); code != http.StatusOK {
			t.Fatalf("PUT = %d", code)
		}
	}
	mockID := strings.TrimSuffix(strings.TrimPrefix(mockPath, "/api/mocks/"), "/ai-chat")
	if code := h.do(http.MethodDelete, "/api/mocks/"+mockID, nil, nil); code != http.StatusNoContent {
		t.Fatalf("apagar mock = %d", code)
	}
	if code, raw := h.rawSyncRequest(http.MethodGet, mockPath, nil, nil); code != http.StatusNotFound {
		t.Errorf("GET do mock apagado = %d %s", code, raw)
	}
}

// O histórico não vai na exportação nem volta na importação: a coleção
// exportada não leva o pedido, e o serviço e o mock reimportados nascem sem
// conversa.
func TestExportExcludesAIChat(t *testing.T) {
	h, st := harnessComLoja(t)
	ctx := t.Context()
	var res dto.ImportResult
	if code := h.do(http.MethodPost, "/api/collections/import", archiveWithServices(), &res); code != http.StatusCreated {
		t.Fatalf("importar = %d", code)
	}
	col := res.Collection.ID
	services, err := st.ListServices(ctx, col, false)
	if err != nil || len(services) == 0 {
		t.Fatalf("serviços = %+v, %v", services, err)
	}
	mockID := h.mustCreate("/api/collections/"+col+"/mocks", map[string]any{"name": "m", "method": "GET", "path": "/x", "status": 200})
	const marker = "pedido-marcado-do-chat"
	for _, path := range []string{"/api/services/" + services[0].ID + "/ai-chat", "/api/mocks/" + mockID + "/ai-chat"} {
		if code := h.do(http.MethodPut, path, chatBody(chatEntry("e1", marker)), nil); code != http.StatusOK {
			t.Fatalf("PUT %s = %d", path, code)
		}
	}

	raw := exportRaw(t, h, col, "")
	if bytes.Contains(raw, []byte(marker)) || bytes.Contains(raw, []byte(`"entries"`)) {
		t.Fatalf("a conversa saiu na exportação:\n%s", raw)
	}
	var doc portable.Collection
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	doc.Name = "De volta"
	var reimported dto.ImportResult
	if code := h.do(http.MethodPost, "/api/collections/import", doc, &reimported); code != http.StatusCreated {
		t.Fatalf("reimportar = %d", code)
	}
	reimportedSvcs, err := st.ListServices(ctx, reimported.Collection.ID, false)
	if err != nil || len(reimportedSvcs) != len(services) {
		t.Fatalf("serviços reimportados = %+v, %v", reimportedSvcs, err)
	}
	for _, svc := range reimportedSvcs {
		if chat, err := st.GetServiceAIChat(ctx, svc.ID); err != nil || len(chat.Entries) != 0 {
			t.Errorf("%s voltou com conversa: %+v, %v", svc.Name, chat, err)
		}
	}
	mocks, err := st.ListMocks(ctx, reimported.Collection.ID)
	if err != nil || len(mocks) == 0 {
		t.Fatalf("mocks reimportados = %+v, %v", mocks, err)
	}
	for _, m := range mocks {
		if chat, err := st.GetMockAIChat(ctx, m.ID); err != nil || len(chat.Entries) != 0 {
			t.Errorf("o mock %s voltou com conversa: %+v, %v", m.Name, chat, err)
		}
	}
}

// rawHTTPRequestBytes é o rawSyncRequest com o corpo já em bytes, mandado como está:
// o JSON malformado e o grande demais não passariam pelo json.Marshal.
func (h *harness) rawHTTPRequestBytes(method, path string, body []byte, headers map[string]string) (int, []byte) {
	h.t.Helper()
	req, err := http.NewRequest(method, h.srv.URL+path, bytes.NewReader(body))
	if err != nil {
		h.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		h.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
