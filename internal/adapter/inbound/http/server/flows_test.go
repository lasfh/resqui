package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/flow"
)

// chainedAPI é uma API de mentira que só entrega o recurso a quem chega com
// o token que ela mesma deu no login — o caso que justifica um fluxo existir.
func chainedAPI(t *testing.T) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()

		switch r.URL.Path {
		case "/login":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"dados":{"token":"tk-123","usuario":{"id":7}}}`))
		case "/perfil":
			if r.Header.Get("Authorization") != "Bearer tk-123" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"erro":"sem token"}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"nome":"Ana"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), paths...)
	}
}

// flowCollection monta a coleção com as duas requisições do caminho.
func flowCollection(h *harness, baseURL string) (col, login, profile string) {
	col = h.mustCreate("/api/collections", map[string]any{
		"name":      "Demo",
		"variables": []map[string]any{{"key": "host", "value": baseURL, "enabled": true}},
	})
	login = h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "Login", "method": "POST", "url": "{{host}}/login",
	})
	profile = h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "Perfil", "method": "GET", "url": "{{host}}/perfil",
		// O token só existe durante a execução: é o passo anterior que o define.
		"headers": []map[string]any{{"key": "Authorization", "value": "Bearer {{token}}", "enabled": true}},
	})
	return col, login, profile
}

// O que um passo captura da resposta vira variável dos seguintes: o token do
// login autentica o passo do perfil. O relato traz as variáveis e os passos com
// o nome da requisição, e cada passo vira uma linha do histórico.
func TestFlowUsesPreviousStepResponse(t *testing.T) {
	target, calls := chainedAPI(t)
	h := newHarness(t)
	col, login, profile := flowCollection(h, target.URL)

	flowID := h.mustCreate("/api/collections/"+col+"/flows", map[string]any{
		"name": "Entrar e ver o perfil",
		"steps": []map[string]any{
			{
				"requestId": login,
				"captures": []map[string]any{
					{"var": "token", "from": "body", "path": "dados.token"},
					{"var": "usuarioId", "from": "body", "path": "dados.usuario.id"},
				},
			},
			{"requestId": profile},
		},
	})

	var run flow.FlowRun
	if code := h.do(http.MethodPost, "/api/flows/"+flowID+"/run", map[string]any{}, &run); code != http.StatusOK {
		t.Fatalf("run = %d", code)
	}
	if run.Error != "" {
		t.Fatalf("fluxo parou: %s", run.Error)
	}
	if got := calls(); len(got) != 2 || got[0] != "/login" || got[1] != "/perfil" {
		t.Fatalf("chamadas = %v", got)
	}
	if run.Variables["token"] != "tk-123" || run.Variables["usuarioId"] != "7" {
		t.Errorf("variáveis = %v", run.Variables)
	}
	if run.Steps[1].Response.Status != http.StatusOK {
		t.Errorf("o passo do perfil não passou pela autenticação: %+v", run.Steps[1].Response)
	}
	// O nome do passo sem apelido é o da requisição, para o relato ser legível.
	if run.Steps[0].Name != "Login" || run.Steps[1].Name != "Perfil" {
		t.Errorf("nomes dos passos = %q e %q", run.Steps[0].Name, run.Steps[1].Name)
	}

	// Cada passo vira uma linha do histórico, como qualquer execução.
	var hist []*execution.HistoryEntry
	if code := h.do(http.MethodGet, "/api/history", nil, &hist); code != http.StatusOK {
		t.Fatalf("histórico = %d", code)
	}
	if len(hist) != 2 {
		t.Errorf("entradas no histórico = %d, quer 2", len(hist))
	}
}

// A captura que não acha o valor para o fluxo: o relato diz o erro, o passo
// seguinte aparece como pulado e nada mais é enviado.
func TestFlowStopsWhenCaptureFails(t *testing.T) {
	target, calls := chainedAPI(t)
	h := newHarness(t)
	col, login, profile := flowCollection(h, target.URL)

	flowID := h.mustCreate("/api/collections/"+col+"/flows", map[string]any{
		"name": "Caminho quebrado",
		"steps": []map[string]any{
			{"requestId": login, "captures": []map[string]any{
				{"var": "token", "from": "body", "path": "dados.naoExiste"},
			}},
			{"requestId": profile},
		},
	})

	var run flow.FlowRun
	if code := h.do(http.MethodPost, "/api/flows/"+flowID+"/run", nil, &run); code != http.StatusOK {
		t.Fatalf("run = %d", code)
	}
	if run.Error == "" {
		t.Fatal("o fluxo deveria ter parado")
	}
	if got := calls(); len(got) != 1 {
		t.Errorf("chamadas = %v, quer só o login", got)
	}
	if !run.Steps[1].Skipped {
		t.Error("o segundo passo deveria aparecer como pulado")
	}
}

// As variáveis mandadas no corpo do /run valem para os passos do fluxo.
func TestFlowSeededByBodyVariables(t *testing.T) {
	var received string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = r.URL.Path
		_, _ = w.Write([]byte(`{}`))
	}))
	defer target.Close()

	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{
		"name":      "Demo",
		"variables": []map[string]any{{"key": "host", "value": target.URL, "enabled": true}},
	})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "Obter", "method": "GET", "url": "{{host}}/pedidos/{{pedidoId}}",
	})
	flowID := h.mustCreate("/api/collections/"+col+"/flows", map[string]any{
		"name": "Consultar um pedido", "steps": []map[string]any{{"requestId": req}},
	})

	var run flow.FlowRun
	if code := h.do(http.MethodPost, "/api/flows/"+flowID+"/run", map[string]any{
		"variables": []map[string]any{{"key": "pedidoId", "value": "99", "enabled": true}},
	}, &run); code != http.StatusOK {
		t.Fatalf("run = %d", code)
	}
	if received != "/pedidos/99" {
		t.Errorf("caminho chamado = %q", received)
	}
}

// O fluxo com um passo sem requisição, com uma que não existe ou com uma de
// outra coleção é recusado com 400.
func TestFlowRejectsInvalidStep(t *testing.T) {
	h := newHarness(t)
	other := h.mustCreate("/api/collections", map[string]any{"name": "Outra"})
	fromOther := h.mustCreate("/api/collections/"+other+"/requests", map[string]any{
		"name": "Alheia", "method": "GET", "url": "http://exemplo",
	})
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})

	cases := []struct {
		name string
		step map[string]any
	}{
		{"sem requisição", map[string]any{"requestId": ""}},
		{"requisição inexistente", map[string]any{"requestId": "nao-existe"}},
		{"requisição de outra coleção", map[string]any{"requestId": fromOther}},
	}
	for _, tc := range cases {
		code := h.do(http.MethodPost, "/api/collections/"+col+"/flows",
			map[string]any{"name": "F", "steps": []map[string]any{tc.step}}, nil)
		if code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, quer 400", tc.name, code)
		}
	}
}

// Execute um fluxo sem passos responde 400.
func TestFlowWithoutStepsDoesNotRun(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	flowID := h.mustCreate("/api/collections/"+col+"/flows", map[string]any{"name": "Vazio"})

	if code := h.do(http.MethodPost, "/api/flows/"+flowID+"/run", nil, nil); code != http.StatusBadRequest {
		t.Errorf("status = %d, quer 400", code)
	}
}

// Um passo cuja requisição foi apagada só aparece na execução: o vínculo não
// tem chave estrangeira, e a mensagem precisa dizer isso em vez de estourar.
func TestFlowWithDeletedRequest(t *testing.T) {
	target, _ := chainedAPI(t)
	h := newHarness(t)
	col, login, _ := flowCollection(h, target.URL)

	flowID := h.mustCreate("/api/collections/"+col+"/flows", map[string]any{
		"name": "F", "steps": []map[string]any{{"requestId": login}},
	})
	if code := h.do(http.MethodDelete, "/api/requests/"+login, nil, nil); code != http.StatusNoContent {
		t.Fatalf("remover requisição = %d", code)
	}

	var run flow.FlowRun
	if code := h.do(http.MethodPost, "/api/flows/"+flowID+"/run", nil, &run); code != http.StatusOK {
		t.Fatalf("run = %d", code)
	}
	if !strings.Contains(run.Steps[0].Error, "não existe mais") {
		t.Errorf("erro do passo = %q", run.Steps[0].Error)
	}
}

// O CRUD de um fluxo pela API: criar, ler, alterar — sem mudar de coleção,
// venha a que vier no corpo —, listar e apagar.
func TestFlowCRUDViaAPI(t *testing.T) {
	target, _ := chainedAPI(t)
	h := newHarness(t)
	col, login, profile := flowCollection(h, target.URL)

	flowID := h.mustCreate("/api/collections/"+col+"/flows", map[string]any{
		"name": "Caminho", "steps": []map[string]any{{"requestId": login}},
	})

	var read flow.Flow
	if code := h.do(http.MethodGet, "/api/flows/"+flowID, nil, &read); code != http.StatusOK {
		t.Fatalf("get = %d", code)
	}
	read.Steps = append(read.Steps, flow.FlowStep{RequestID: profile})
	// A coleção não muda por vir outra no corpo: um fluxo é de onde nasceu.
	read.CollectionID = "outra"
	var saved flow.Flow
	if code := h.do(http.MethodPut, "/api/flows/"+flowID, read, &saved); code != http.StatusOK {
		t.Fatalf("put = %d", code)
	}
	if saved.CollectionID != col || len(saved.Steps) != 2 {
		t.Errorf("fluxo salvo = %+v", saved)
	}

	var list []flow.Flow
	if code := h.do(http.MethodGet, "/api/collections/"+col+"/flows", nil, &list); code != http.StatusOK {
		t.Fatalf("list = %d", code)
	}
	if len(list) != 1 {
		t.Fatalf("fluxos = %d", len(list))
	}

	if code := h.do(http.MethodDelete, "/api/flows/"+flowID, nil, nil); code != http.StatusNoContent {
		t.Fatalf("delete = %d", code)
	}
	if code := h.do(http.MethodGet, "/api/flows/"+flowID, nil, nil); code != http.StatusNotFound {
		t.Errorf("get após remoção = %d, quer 404", code)
	}
}

// Um fluxo viaja com a coleção: do outro lado os passos religam nas requisições
// pelo caminho na árvore, já que os ids são outros.
func TestFlowExportAndImport(t *testing.T) {
	target, _ := chainedAPI(t)
	h := newHarness(t)
	col, login, profile := flowCollection(h, target.URL)
	h.mustCreate("/api/collections/"+col+"/flows", map[string]any{
		"name": "Entrar e ver o perfil",
		"steps": []map[string]any{
			{"requestId": login, "captures": []map[string]any{
				{"var": "token", "from": "body", "path": "dados.token"},
			}},
			{"requestId": profile, "name": "Conferir", "delayMs": 5},
		},
	})

	var doc json.RawMessage
	if code := h.do(http.MethodGet, "/api/collections/"+col+"/export", nil, &doc); code != http.StatusOK {
		t.Fatalf("export = %d", code)
	}

	var result struct {
		Collection collection.Collection `json:"collection"`
		Warnings   []string              `json:"warnings"`
	}
	if code := h.doRaw(http.MethodPost, "/api/collections/import", doc, &result); code != http.StatusCreated {
		t.Fatalf("import = %d", code)
	}
	if len(result.Warnings) != 0 {
		t.Errorf("avisos = %v, quer nenhum", result.Warnings)
	}

	var flows []flow.Flow
	if code := h.do(http.MethodGet, "/api/collections/"+result.Collection.ID+"/flows", nil, &flows); code != http.StatusOK {
		t.Fatalf("listar fluxos = %d", code)
	}
	if len(flows) != 1 || len(flows[0].Steps) != 2 {
		t.Fatalf("fluxos importados = %+v", flows)
	}
	imported := flows[0]
	if imported.Steps[0].Captures[0].Var != "token" || imported.Steps[1].Name != "Conferir" {
		t.Errorf("passos importados = %+v", imported.Steps)
	}
	// Religado: os passos apontam para as requisições novas, não para as antigas.
	if imported.Steps[0].RequestID == login || imported.Steps[1].RequestID == profile {
		t.Error("os passos deveriam apontar para as requisições da coleção importada")
	}

	// E o fluxo importado roda como o original.
	var run flow.FlowRun
	if code := h.do(http.MethodPost, "/api/flows/"+imported.ID+"/run", nil, &run); code != http.StatusOK {
		t.Fatalf("run = %d", code)
	}
	if run.Error != "" || run.Variables["token"] != "tk-123" {
		t.Errorf("relato = %+v", run)
	}
}

// O caso do OAuth, ponta a ponta: a autorização devolve para onde redirecionar,
// o `code` sai de dentro dessa URL e vai no corpo do passo seguinte.
func TestFlowExtractsQueryParamFromResponseURL(t *testing.T) {
	var tokenBody string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/autorizar":
			_, _ = w.Write([]byte(`{"redirect":"https://app.exemplo/callback?code=abc-123&state=xyz"}`))
		case "/token":
			body, _ := io.ReadAll(r.Body)
			tokenBody = string(body)
			_, _ = w.Write([]byte(`{"access_token":"tk-final"}`))
		}
	}))
	defer target.Close()

	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{
		"name":      "Capacidades",
		"variables": []map[string]any{{"key": "host", "value": target.URL, "enabled": true}},
	})
	authorize := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "Autorizar", "method": "POST", "url": "{{host}}/autorizar",
	})
	exchange := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "Trocar por token", "method": "POST", "url": "{{host}}/token",
		"body": map[string]any{"mode": "raw", "rawType": "json", "raw": `{"code":"{{code}}"}`},
	})

	flowID := h.mustCreate("/api/collections/"+col+"/flows", map[string]any{
		"name": "Autorizar e trocar por token",
		"steps": []map[string]any{
			{"requestId": authorize, "captures": []map[string]any{
				{"var": "code", "from": "body", "path": "redirect", "queryParam": "code"},
			}},
			{"requestId": exchange},
		},
	})

	var run flow.FlowRun
	if code := h.do(http.MethodPost, "/api/flows/"+flowID+"/run", nil, &run); code != http.StatusOK {
		t.Fatalf("run = %d", code)
	}
	if run.Error != "" {
		t.Fatalf("fluxo parou: %s", run.Error)
	}
	// A variável guarda só o parâmetro, e não a URL inteira.
	if run.Variables["code"] != "abc-123" {
		t.Errorf("code capturado = %q", run.Variables["code"])
	}
	if tokenBody != `{"code":"abc-123"}` {
		t.Errorf("corpo enviado ao /token = %q", tokenBody)
	}
}

// "Execute até aqui": quem abre no meio do caminho uma requisição que só
// funciona depois do login roda o pedaço que a alimenta, e não o fluxo inteiro.
func TestFlowRunsUntilStep(t *testing.T) {
	target, calls := chainedAPI(t)
	h := newHarness(t)
	col, login, profile := flowCollection(h, target.URL)

	var created flow.Flow
	if code := h.do(http.MethodPost, "/api/collections/"+col+"/flows", map[string]any{
		"name": "Entrar, ver o perfil e sair",
		"steps": []map[string]any{
			{"requestId": login, "captures": []map[string]any{
				{"var": "token", "from": "body", "path": "dados.token"},
			}},
			{"requestId": profile},
			// Um terceiro passo, que não deve rodar.
			{"requestId": profile, "name": "Conferir de novo"},
		},
	}, &created); code != http.StatusCreated {
		t.Fatalf("criar fluxo = %d", code)
	}

	var run flow.FlowRun
	if code := h.do(http.MethodPost, "/api/flows/"+created.ID+"/run",
		map[string]any{"untilStepId": created.Steps[1].ID}, &run); code != http.StatusOK {
		t.Fatalf("run = %d", code)
	}
	if run.Error != "" {
		t.Fatalf("fluxo parou: %s", run.Error)
	}
	// O relato tem só o que rodou: o passo de destino inclusive, e nada depois.
	if len(run.Steps) != 2 {
		t.Fatalf("passos no relato = %d, quer 2", len(run.Steps))
	}
	if got := calls(); len(got) != 2 || got[1] != "/perfil" {
		t.Errorf("chamadas = %v", got)
	}
	if run.Steps[1].Response.Status != http.StatusOK {
		t.Errorf("o passo de destino não passou pela autenticação: %+v", run.Steps[1].Response)
	}
}

// O botão manda o que está na tela, como o Enviar: o rascunho substitui a
// requisição salva, e só no passo de destino.
func TestFlowUntilStepUsesDraft(t *testing.T) {
	target, calls := chainedAPI(t)
	h := newHarness(t)
	col, login, profile := flowCollection(h, target.URL)

	var created flow.Flow
	if code := h.do(http.MethodPost, "/api/collections/"+col+"/flows", map[string]any{
		"name":  "Entrar e ver o perfil",
		"steps": []map[string]any{{"requestId": login}, {"requestId": profile}},
	}, &created); code != http.StatusCreated {
		t.Fatalf("criar fluxo = %d", code)
	}

	var run flow.FlowRun
	if code := h.do(http.MethodPost, "/api/flows/"+created.ID+"/run", map[string]any{
		"untilStepId": created.Steps[1].ID,
		"request": map[string]any{
			"name": "Perfil", "method": "GET", "url": "{{host}}/perfil?rascunho=1",
			"headers": []map[string]any{
				{"key": "Authorization", "value": "Bearer {{token}}", "enabled": true},
			},
		},
	}, &run); code != http.StatusOK {
		t.Fatalf("run = %d", code)
	}
	if got := calls(); len(got) != 2 {
		t.Fatalf("chamadas = %v", got)
	}
	// A URL do rascunho é a que foi para a rede; o primeiro passo continuou
	// sendo o que está salvo.
	if !strings.Contains(run.Steps[1].Response.Request.URL, "rascunho=1") {
		t.Errorf("URL enviada = %q", run.Steps[1].Response.Request.URL)
	}
}

// O untilStepId que não é de um passo do fluxo é recusado com 400.
func TestFlowUntilStepFromAnotherFlow(t *testing.T) {
	target, _ := chainedAPI(t)
	h := newHarness(t)
	col, login, _ := flowCollection(h, target.URL)
	flowID := h.mustCreate("/api/collections/"+col+"/flows", map[string]any{
		"name": "F", "steps": []map[string]any{{"requestId": login}},
	})

	if code := h.do(http.MethodPost, "/api/flows/"+flowID+"/run",
		map[string]any{"untilStepId": "de-outro-fluxo"}, nil); code != http.StatusBadRequest {
		t.Errorf("status = %d, quer 400", code)
	}
}
