package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/adapter/outbound/mockserver"
	"github.com/lasfh/resqui/internal/domain/collection"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
)

// newExample é o corpo que a interface manda ao salvar uma resposta.
func newExample(name string) map[string]any {
	return map[string]any{
		"name": name, "status": 200, "statusText": "200 OK",
		"headers": []map[string]any{
			{"key": "Content-Type", "value": "application/json", "enabled": true},
			{"key": "Content-Length", "value": "999", "enabled": true},
		},
		"body": `{"id":42}`, "language": "json", "method": "GET", "url": "https://api.exemplo.com/users/42",
	}
}

// TestExamplesFullLifecycle: criar, renomear e apagar devolvem a requisição
// gravada, com o id do exemplo sempre dado pelo servidor.
func TestExamplesFullLifecycle(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "buscar", "method": "GET", "url": "{{host}}/users/:id?campos=todos",
	})
	base := "/api/requests/" + req + "/examples"

	body := newExample("Achado")
	body["id"] = "id-do-cliente"
	var r1 collection.Request
	if code := h.do(http.MethodPost, base, body, &r1); code != http.StatusCreated {
		t.Fatalf("criar = %d", code)
	}
	if len(r1.Examples) != 1 || r1.Examples[0].ID == "" || r1.Examples[0].ID == "id-do-cliente" {
		t.Fatalf("exemplos = %+v", r1.Examples)
	}
	eid := r1.Examples[0].ID

	// Sem nome, o exemplo leva o status, como no Postman.
	unnamed := newExample("")
	unnamed["status"], unnamed["statusText"] = 404, ""
	var r2 collection.Request
	h.do(http.MethodPost, base, unnamed, &r2)
	if len(r2.Examples) != 2 || r2.Examples[1].Name != "404 Not Found" {
		t.Errorf("exemplo sem nome = %+v", r2.Examples)
	}

	renamed := newExample("Usuário achado")
	renamed["id"] = "outro"
	var r3 collection.Request
	if code := h.do(http.MethodPut, base+"/"+eid, renamed, &r3); code != http.StatusOK {
		t.Fatalf("atualizar = %d", code)
	}
	if r3.Examples[0].ID != eid || r3.Examples[0].Name != "Usuário achado" {
		t.Errorf("exemplo atualizado = %+v", r3.Examples[0])
	}

	var r4 collection.Request
	if code := h.do(http.MethodDelete, base+"/"+eid, nil, &r4); code != http.StatusOK {
		t.Fatalf("apagar = %d", code)
	}
	if len(r4.Examples) != 1 || r4.Examples[0].Name != "404 Not Found" {
		t.Errorf("depois de apagar = %+v", r4.Examples)
	}
	var saved collection.Request
	h.do(http.MethodGet, "/api/requests/"+req, nil, &saved)
	if len(saved.Examples) != 1 {
		t.Errorf("o banco ficou com %d exemplos, quer 1", len(saved.Examples))
	}
	if code := h.do(http.MethodDelete, base+"/"+eid, nil, nil); code != http.StatusNotFound {
		t.Errorf("apagar de novo = %d, quer 404", code)
	}
}

// TestExampleBecomesMock: o mock responde no método e no caminho da requisição,
// com `:id` valendo por qualquer valor, e sem os headers de transmissão da
// resposta original.
func TestExampleBecomesMock(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "buscar", "method": "GET", "url": "{{host}}/users/:id?campos=todos",
	})
	var r collection.Request
	h.do(http.MethodPost, "/api/requests/"+req+"/examples", newExample("Achado"), &r)
	eid := r.Examples[0].ID

	var m dommock.Mock
	if code := h.do(http.MethodPost, "/api/requests/"+req+"/examples/"+eid+"/mock", nil, &m); code != http.StatusCreated {
		t.Fatalf("criar mock = %d", code)
	}
	if m.ID == "" || m.CollectionID != col || m.Method != "GET" || m.Path != "/users/:id" ||
		m.Status != 200 || m.Body != `{"id":42}` || m.ContentType != "application/json" || !m.Enabled {
		t.Errorf("mock = %+v", m)
	}
	if !strings.Contains(m.Name, "buscar") || !strings.Contains(m.Name, "Achado") {
		t.Errorf("nome do mock = %q", m.Name)
	}
	for _, h := range m.Headers {
		if strings.EqualFold(h.Key, "Content-Length") {
			t.Errorf("Content-Length da resposta original não serve ao mock: %+v", m.Headers)
		}
	}
	if mockserver.Match(mockserver.RoutesOf([]*dommock.Mock{&m}), "GET", "/users/7") == nil {
		t.Error("o mock deveria atender /users/7")
	}

	var mocks []*dommock.Mock
	h.do(http.MethodGet, "/api/collections/"+col+"/mocks", nil, &mocks)
	if len(mocks) != 1 || mocks[0].ID != m.ID {
		t.Errorf("mocks da coleção = %+v", mocks)
	}

	// Criar mock novamente do mesmo exemplo desambigua o nome em vez de duplicar.
	var m2 dommock.Mock
	if code := h.do(http.MethodPost, "/api/requests/"+req+"/examples/"+eid+"/mock", nil, &m2); code != http.StatusCreated {
		t.Fatalf("segundo mock do mesmo exemplo = %d", code)
	}
	if m2.Name != m.Name+" 2" {
		t.Errorf("nome do segundo mock = %q, quer %q", m2.Name, m.Name+" 2")
	}

	if code := h.do(http.MethodPost, "/api/requests/"+req+"/examples/nada/mock", nil, nil); code != http.StatusNotFound {
		t.Errorf("exemplo inexistente = %d, quer 404", code)
	}
}

// TestExampleLimits: o corpo grande é cortado com aviso no header; passado o
// número máximo, o exemplo novo é recusado em vez de cortado em silêncio.
func TestExampleLimits(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "r", "url": "http://x"})
	base := "/api/requests/" + req + "/examples"

	large := newExample("Grande")
	large["body"] = strings.Repeat("a", collection.MaxExampleBodyBytes+10)
	raw, _ := json.Marshal(large)
	resp, body := transferFile(h, http.MethodPost, base, raw)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d: %.200s", resp.StatusCode, body)
	}
	var r collection.Request
	decodeJSON(t, body, &r)
	if len(r.Examples[0].Body) != collection.MaxExampleBodyBytes {
		t.Errorf("corpo com %d bytes, quer %d", len(r.Examples[0].Body), collection.MaxExampleBodyBytes)
	}
	warnings := headerWarnings(t, resp)
	if len(warnings) != 1 || warnings[0].Code != portable.CodeExamplesTruncated {
		t.Errorf("avisos = %+v", warnings)
	}

	for i := 1; i < collection.MaxExamples; i++ {
		if code := h.do(http.MethodPost, base, newExample("e"), nil); code != http.StatusCreated {
			t.Fatalf("exemplo %d = %d", i, code)
		}
	}
	var errResp map[string]string
	if code := h.do(http.MethodPost, base, newExample("demais"), &errResp); code != http.StatusUnprocessableEntity {
		t.Errorf("exemplo além do teto = %d, quer 422", code)
	}
	if !strings.Contains(errResp["error"], "50") {
		t.Errorf("a recusa deveria dizer o teto: %v", errResp)
	}
}

// As recusas das rotas de exemplo: 404 para a requisição e para o exemplo que
// não existem, 400 para o status fora da faixa, o campo desconhecido e a falta
// de corpo.
func TestExampleRejections(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "r", "url": "http://x"})
	var r collection.Request
	h.do(http.MethodPost, "/api/requests/"+req+"/examples", newExample("ok"), &r)
	eid := r.Examples[0].ID

	badStatus := newExample("x")
	badStatus["status"] = 42
	extra := newExample("x")
	extra["inventado"] = true

	cases := []struct {
		name, method, route string
		body                any
		status              int
	}{
		{"requisição inexistente", http.MethodPost, "/api/requests/nada/examples", newExample("x"), http.StatusNotFound},
		{"status fora da faixa", http.MethodPost, "/api/requests/" + req + "/examples", badStatus, http.StatusBadRequest},
		{"campo desconhecido", http.MethodPost, "/api/requests/" + req + "/examples", extra, http.StatusBadRequest},
		{"sem corpo", http.MethodPost, "/api/requests/" + req + "/examples", nil, http.StatusBadRequest},
		{"atualizar exemplo inexistente", http.MethodPut, "/api/requests/" + req + "/examples/nada", newExample("x"), http.StatusNotFound},
		{"atualizar com status ruim", http.MethodPut, "/api/requests/" + req + "/examples/" + eid, badStatus, http.StatusBadRequest},
		{"apagar de requisição inexistente", http.MethodDelete, "/api/requests/nada/examples/" + eid, nil, http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if code := h.do(tc.method, tc.route, tc.body, nil); code != tc.status {
				t.Errorf("status = %d, quer %d", code, tc.status)
			}
		})
	}
}

// Uma requisição com exemplos passa com facilidade do teto geral de 5 MiB:
// criar e salvar de volta (PUT) têm teto próprio, as outras rotas não; e a
// duplicação é feita no servidor, sem a requisição atravessar a rede de novo.
func TestRequestWithLargeExamples(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	folder := h.mustCreate("/api/collections/"+col+"/folders", map[string]any{"name": "p"})

	// Oito exemplos de quase 1 MiB: 8 MiB de corpo, acima do teto geral e
	// dentro do que o modelo guarda.
	body := strings.Repeat("a", collection.MaxExampleBodyBytes-1)
	examples := make([]map[string]any, 8)
	for i := range examples {
		e := newExample("ex")
		e["body"] = body
		examples[i] = e
	}
	if total := len(body) * len(examples); total <= handler.MaxRequestBody {
		t.Fatalf("o teste precisa passar do teto geral: %d", total)
	}

	id := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "grande", "method": "GET", "url": "/x", "folderId": folder, "examples": examples,
	})
	var saved collection.Request
	if code := h.do(http.MethodPut, "/api/requests/"+id, map[string]any{"name": "grande", "examples": examples}, &saved); code != http.StatusOK {
		t.Fatalf("PUT com exemplos = %d, quer 200", code)
	}
	if len(saved.Examples) != len(examples) {
		t.Fatalf("exemplos gravados = %d", len(saved.Examples))
	}

	// O teto próprio é só dessas rotas: a pasta continua no geral.
	if code := h.do(http.MethodPut, "/api/folders/"+folder, map[string]any{"name": "p", "description": strings.Repeat("d", handler.MaxRequestBody)}, nil); code != http.StatusRequestEntityTooLarge {
		t.Errorf("PUT de pasta acima do teto geral = %d, quer 413", code)
	}

	var copyReq collection.Request
	if code := h.do(http.MethodPost, "/api/requests/"+id+"/duplicate", nil, &copyReq); code != http.StatusCreated {
		t.Fatalf("duplicar = %d, quer 201", code)
	}
	if copyReq.ID == "" || copyReq.ID == id || copyReq.Name != "grande (cópia)" {
		t.Errorf("cópia = id %q, nome %q", copyReq.ID, copyReq.Name)
	}
	if copyReq.FolderID == nil || *copyReq.FolderID != folder || copyReq.CollectionID != col {
		t.Errorf("a cópia deveria ficar no mesmo lugar: pasta %v, coleção %q", copyReq.FolderID, copyReq.CollectionID)
	}
	if len(copyReq.Examples) != len(examples) || copyReq.Examples[0].Body != body {
		t.Fatalf("a cópia deveria levar os exemplos inteiros: %d", len(copyReq.Examples))
	}
	ids := map[string]bool{}
	for _, e := range saved.Examples {
		ids[e.ID] = true
	}
	for _, e := range copyReq.Examples {
		if e.ID == "" || ids[e.ID] {
			t.Errorf("o exemplo copiado deveria ter id próprio: %q", e.ID)
		}
	}
	if code := h.do(http.MethodPost, "/api/requests/nada/duplicate", nil, nil); code != http.StatusNotFound {
		t.Errorf("duplicar o que não existe = %d, quer 404", code)
	}
}
