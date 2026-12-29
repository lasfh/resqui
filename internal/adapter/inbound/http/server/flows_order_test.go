package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/lasfh/resqui/internal/domain/flow"
)

// recordingTarget é um destino que responde "ok" a tudo e guarda os caminhos
// pedidos. A função devolvida entrega os que chegaram desde a última chamada,
// e os esquece.
func recordingTarget(t *testing.T) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var paths []string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		_, _ = io.WriteString(w, "ok")
	}))
	t.Cleanup(target.Close)
	return target, func() []string {
		mu.Lock()
		defer mu.Unlock()
		seen := paths
		paths = nil
		return seen
	}
}

// As recusas das rotas de fluxo vêm na ordem de sempre, com o texto de
// sempre: o fluxo que não existe (404) antes de o corpo de um PUT ou de uma
// execução ser lido; os passos (400) antes da coleção que não existe (404), na
// criação; e, na execução, o corpo antes do fluxo sem passos, e este antes do
// passo de destino.
func TestFlowRejectsInOrder(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "r", "method": "GET", "url": "http://127.0.0.1:1"})
	other := h.mustCreate("/api/collections", map[string]any{"name": "Outra"})
	foreignReq := h.mustCreate("/api/collections/"+other+"/requests", map[string]any{"name": "alheia", "method": "GET", "url": "http://127.0.0.1:1"})
	step := func(id string) map[string]any { return map[string]any{"requestId": id} }
	flowID := h.mustCreate("/api/collections/"+col+"/flows", map[string]any{"name": "F", "steps": []any{step(req)}})
	emptyFlow := h.mustCreate("/api/collections/"+col+"/flows", map[string]any{"name": "Vazio"})

	cases := []struct {
		name   string
		method string
		path   string
		body   string
		status int
		errMsg string
	}{
		{"buscar o que não existe", "GET", "/api/flows/nao-existe", "", 404, "buscar fluxo: não encontrado"},
		{"remover o que não existe", "DELETE", "/api/flows/nao-existe", "", 404, "remover fluxo: não encontrado"},

		// O PUT: a busca vem antes do corpo, e os passos, antes da gravação.
		{"atualizar o que não existe, com corpo malformado", "PUT", "/api/flows/nao-existe", `{"name":`, 404, "buscar fluxo: não encontrado"},
		{"atualizar o que não existe, com campo desconhecido", "PUT", "/api/flows/nao-existe", `{"nome":"x"}`, 404, "buscar fluxo: não encontrado"},
		{"atualizar o que não existe, com passo ruim", "PUT", "/api/flows/nao-existe", `{"steps":[{}]}`, 404, "buscar fluxo: não encontrado"},
		{"atualizar com corpo malformado", "PUT", "/api/flows/" + flowID, `{"name":`, 400, "corpo inválido: unexpected EOF"},
		{"atualizar com passo sem requisição", "PUT", "/api/flows/" + flowID, `{"name":"não fica","steps":[{}]}`, 400, "escolha a requisição do passo 1"},
		{"atualizar com passo de outra coleção", "PUT", "/api/flows/" + flowID, `{"steps":[{"requestId":"` + req + `"},{"requestId":"` + foreignReq + `"}]}`, 400, "o passo 2 usa uma requisição de outra coleção"},
		{
			// A coleção do corpo não vale: o passo é conferido contra a do fluxo.
			"atualizar com passo de outra coleção, e a coleção dela no corpo", "PUT", "/api/flows/" + flowID,
			`{"collectionId":"` + other + `","steps":[{"requestId":"` + foreignReq + `"}]}`, 400, "o passo 1 usa uma requisição de outra coleção",
		},

		// A criação: o corpo, depois os passos, depois a coleção.
		{"criar com corpo malformado, em coleção que não existe", "POST", "/api/collections/nao-existe/flows", `{"name":`, 400, "corpo inválido: unexpected EOF"},
		{"criar com passo ruim, em coleção que não existe", "POST", "/api/collections/nao-existe/flows", `{"steps":[{}]}`, 400, "escolha a requisição do passo 1"},
		{"criar com passo que não existe, em coleção que não existe", "POST", "/api/collections/nao-existe/flows", `{"steps":[{"requestId":"nao-existe"}]}`, 400, "o passo 1 aponta para uma requisição que não existe"},
		{"criar em coleção que não existe", "POST", "/api/collections/nao-existe/flows", `{"name":"F"}`, 404, "criar fluxo: não encontrado"},
		{
			// O primeiro passo que não serve decide a mensagem.
			"criar com três passos ruins", "POST", "/api/collections/" + col + "/flows",
			`{"steps":[{"requestId":"` + req + `"},{"requestId":"nao-existe"},{},{"requestId":"` + foreignReq + `"}]}`, 400, "o passo 2 aponta para uma requisição que não existe",
		},

		// A execução: a busca, o corpo, o fluxo sem passos, o passo de destino.
		{"executar o que não existe, com corpo malformado", "POST", "/api/flows/nao-existe/run", `{"environmentId":`, 404, "buscar fluxo: não encontrado"},
		{"executar o que não existe, com passo de destino", "POST", "/api/flows/nao-existe/run", `{"untilStepId":"x"}`, 404, "buscar fluxo: não encontrado"},
		{"executar o fluxo sem passos, com corpo malformado", "POST", "/api/flows/" + emptyFlow + "/run", `{"environmentId":`, 400, "corpo inválido: unexpected EOF"},
		{"executar o fluxo sem passos, com passo de destino", "POST", "/api/flows/" + emptyFlow + "/run", `{"untilStepId":"x"}`, 400, "este fluxo não tem nenhum passo"},
		{"executar o fluxo sem passos", "POST", "/api/flows/" + emptyFlow + "/run", ``, 400, "este fluxo não tem nenhum passo"},
		{"executar até um passo de outro fluxo", "POST", "/api/flows/" + flowID + "/run", `{"untilStepId":"x","environmentId":"nao-existe"}`, 400, "o passo informado não é deste fluxo"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, raw := h.rawHTTPRequestBytes(tc.method, tc.path, []byte(tc.body), nil)
			var failure map[string]string
			_ = json.Unmarshal(raw, &failure)
			if code != tc.status || failure["error"] != tc.errMsg {
				t.Errorf("%s %s = %d %s\nquer %d %q", tc.method, tc.path, code, raw, tc.status, tc.errMsg)
			}
		})
	}

	// Nenhuma das recusas mexeu no fluxo, e nenhuma criou outro.
	var f flow.Flow
	if code := h.do(http.MethodGet, "/api/flows/"+flowID, nil, &f); code != http.StatusOK || f.Name != "F" || len(f.Steps) != 1 || f.Steps[0].RequestID != req {
		t.Errorf("depois das recusas o fluxo = %d %+v, quer como era", code, f)
	}
	var flows []flow.Flow
	if h.do(http.MethodGet, "/api/collections/"+col+"/flows", nil, &flows); len(flows) != 2 {
		t.Errorf("depois das recusas a coleção tem %d fluxos, quer os 2 de antes", len(flows))
	}
}

// O PUT do fluxo lê o registro UMA vez, antes do corpo — é a busca que dá o
// 404 —, e é sobre o que leu que aplica o corpo e grava. O que outro pedido
// fizer enquanto o corpo ainda está chegando não é relido: o fluxo apagado
// nesse meio-tempo é o não encontrado da gravação, e o que outro PUT gravou é
// sobrescrito por inteiro (a última gravação vence, com o que leu).
func TestFlowPUTUsesRecordReadBeforeBody(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	oldReq := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "antiga", "method": "GET", "url": "http://127.0.0.1:1"})
	fromB := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "do B", "method": "GET", "url": "http://127.0.0.1:1"})
	steps := func(id string) []any { return []any{map[string]any{"requestId": id}} }

	deleted := map[string]string{
		"":   "atualizar fluxo: não encontrado",
		"en": "update flow: not found",
		"es": "actualizar el flujo: no encontrado",
	}
	for lang, want := range deleted {
		t.Run("apagado enquanto o corpo chegava "+lang, func(t *testing.T) {
			flowID := h.mustCreate("/api/collections/"+col+"/flows", map[string]any{"name": "alvo", "steps": steps(oldReq)})
			put := h.startPUT("/api/flows/"+flowID, lang)
			if code := h.do(http.MethodDelete, "/api/flows/"+flowID, nil, nil); code != http.StatusNoContent {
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
		flowID := h.mustCreate("/api/collections/"+col+"/flows", map[string]any{"name": "original", "description": "de antes", "steps": steps(oldReq)})
		// O PUT A só muda o nome; o B, que entra e termina no meio, muda os
		// passos e a descrição.
		a := h.startPUT("/api/flows/"+flowID, "")
		if code := h.do(http.MethodPut, "/api/flows/"+flowID, map[string]any{"description": "do B", "steps": steps(fromB)}, nil); code != http.StatusOK {
			t.Fatalf("PUT B = %d", code)
		}
		code, raw := a.terminar(t, `{"name":"nome do A"}`)
		var responded, saved flow.Flow
		if err := json.Unmarshal(raw, &responded); err != nil || code != http.StatusOK {
			t.Fatalf("PUT A = %d %s (%v)", code, raw, err)
		}
		h.do(http.MethodGet, "/api/flows/"+flowID, nil, &saved)
		// O A gravou o que leu antes do corpo, com o nome dele por cima: os
		// passos e a descrição do B não foram relidos, e se perderam.
		for where, f := range map[string]flow.Flow{"a resposta do PUT A": responded, "o que ficou gravado": saved} {
			if f.Name != "nome do A" || f.Description != "de antes" || len(f.Steps) != 1 || f.Steps[0].RequestID != oldReq {
				t.Errorf("%s = %q, %q, com %+v; quer \"nome do A\", \"de antes\" e o passo antigo", where, f.Name, f.Description, f.Steps)
			}
		}
	})
}

// A execução de um fluxo lê o fluxo UMA vez, antes do corpo — é a busca que
// dá o 404 —, e é o que leu que ela roda. O que outro pedido fizer com o
// fluxo enquanto o corpo ainda está chegando não é relido: o que foi apagado
// nesse meio-tempo roda mesmo assim, e o que teve os passos trocados roda
// como era. (A requisição de cada passo, essa sim, é lida na hora do passo.)
func TestFlowRunUsesRecordReadBeforeBody(t *testing.T) {
	target, called := recordingTarget(t)
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	before := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "antes", "method": "GET", "url": target.URL + "/antes"})
	after := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "depois", "method": "GET", "url": target.URL + "/depois"})
	steps := func(id string) []any { return []any{map[string]any{"requestId": id}} }
	createFlow := func() string {
		return h.mustCreate("/api/collections/"+col+"/flows", map[string]any{"name": "lido antes", "steps": steps(before)})
	}
	// check exige o relato de um fluxo que rodou o passo de antes.
	check := func(t *testing.T, code int, raw []byte) {
		t.Helper()
		var run flow.FlowRun
		if err := json.Unmarshal(raw, &run); err != nil || code != http.StatusOK || run.Error != "" || run.Name != "lido antes" || len(run.Steps) != 1 {
			t.Fatalf("execução = %d %s (%v), quer 200 com o relato de um passo", code, raw, err)
		}
		if seen := called(); !slices.Equal(seen, []string{"/antes"}) {
			t.Errorf("o destino recebeu %q, quer só /antes: o fluxo como foi lido antes do corpo", seen)
		}
	}

	t.Run("apagado enquanto o corpo chegava", func(t *testing.T) {
		flowID := createFlow()
		execRun := h.startRun("/api/flows/"+flowID+"/run", `{}`)
		if code := h.do(http.MethodDelete, "/api/flows/"+flowID, nil, nil); code != http.StatusNoContent {
			t.Fatalf("DELETE = %d", code)
		}
		code, raw := execRun.terminar(t)
		check(t, code, raw)
	})

	t.Run("alterado enquanto o corpo chegava", func(t *testing.T) {
		flowID := createFlow()
		execRun := h.startRun("/api/flows/"+flowID+"/run", `{}`)
		if code := h.do(http.MethodPut, "/api/flows/"+flowID, map[string]any{"name": "alterado", "steps": steps(after)}, nil); code != http.StatusOK {
			t.Fatalf("PUT = %d", code)
		}
		code, raw := execRun.terminar(t)
		check(t, code, raw)
		// A execução seguinte, essa sim, lê o alterado.
		var run flow.FlowRun
		if code := h.do(http.MethodPost, "/api/flows/"+flowID+"/run", nil, &run); code != http.StatusOK || run.Name != "alterado" {
			t.Fatalf("execução seguinte = %d %+v", code, run)
		}
		if seen := called(); !slices.Equal(seen, []string{"/depois"}) {
			t.Errorf("a execução seguinte foi para %q, quer /depois", seen)
		}
	})

	t.Run("esvaziado enquanto o corpo chegava", func(t *testing.T) {
		// O fluxo que ficou sem passos no meio não é o "sem nenhum passo" da
		// execução: ela roda os que leu.
		flowID := createFlow()
		execRun := h.startRun("/api/flows/"+flowID+"/run", `{}`)
		if code := h.do(http.MethodPut, "/api/flows/"+flowID, map[string]any{"steps": []any{}}, nil); code != http.StatusOK {
			t.Fatalf("PUT = %d", code)
		}
		code, raw := execRun.terminar(t)
		check(t, code, raw)
	})
}

// Na execução de um fluxo o corpo é opcional, e só é lido o que declara o
// tamanho: o que chega em pedaços (sem Content-Length) vale como ausente — o
// fluxo roda inteiro, e nem o corpo malformado nem o passo de destino que não
// é dele são recusados. Criar e atualizar leem o corpo que vier.
func TestFlowRunOnlyReadsBodyWithContentLength(t *testing.T) {
	target, called := recordingTarget(t)
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	a := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "a", "method": "GET", "url": target.URL + "/a"})
	b := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "b", "method": "GET", "url": target.URL + "/b"})
	var f flow.Flow
	if code := h.do(http.MethodPost, "/api/collections/"+col+"/flows", map[string]any{"name": "F",
		"steps": []any{map[string]any{"requestId": a}, map[string]any{"requestId": b}}}, &f); code != http.StatusCreated {
		t.Fatalf("criar fluxo = %d", code)
	}
	untilFirst := `{"untilStepId":"` + f.Steps[0].ID + `"}`

	// send manda o corpo sem declarar o tamanho (em pedaços) ou declarando.
	send := func(t *testing.T, method, path, body string, chunked bool) (int, []byte) {
		t.Helper()
		var reader io.Reader = strings.NewReader(body)
		if chunked {
			// Um leitor que o cliente não conhece: ele não sabe o tamanho, e
			// manda em pedaços.
			reader = io.MultiReader(reader)
		}
		r, err := http.NewRequest(method, h.srv.URL+path, reader)
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		resp, err := h.srv.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(resp.Body)
		return resp.StatusCode, buf.Bytes()
	}

	runPath := "/api/flows/" + f.ID + "/run"
	cases := []struct {
		name    string
		body    string
		chunked bool
		status  int
		target  []string // os caminhos que o destino recebeu
	}{
		{"com o tamanho: roda até o passo pedido", untilFirst, false, http.StatusOK, []string{"/a"}},
		{"em pedaços: roda o fluxo inteiro", untilFirst, true, http.StatusOK, []string{"/a", "/b"}},
		{"passo de outro fluxo, em pedaços: roda o fluxo inteiro", `{"untilStepId":"de-outro-fluxo"}`, true, http.StatusOK, []string{"/a", "/b"}},
		{"passo de outro fluxo, com o tamanho: recusa", `{"untilStepId":"de-outro-fluxo"}`, false, http.StatusBadRequest, nil},
		{"malformado e em pedaços: roda o fluxo inteiro", `{"untilStepId":`, true, http.StatusOK, []string{"/a", "/b"}},
		{"malformado com o tamanho: recusa", `{"untilStepId":`, false, http.StatusBadRequest, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, raw := send(t, http.MethodPost, runPath, tc.body, tc.chunked)
			if code != tc.status {
				t.Errorf("status = %d %s, quer %d", code, raw, tc.status)
			}
			if seen := called(); !slices.Equal(seen, tc.target) {
				t.Errorf("o destino recebeu %q, quer %q", seen, tc.target)
			}
		})
	}

	// Criar e atualizar leem o corpo em pedaços como qualquer outro.
	code, raw := send(t, http.MethodPost, "/api/collections/"+col+"/flows", `{"name":"em pedaços"}`, true)
	var created flow.Flow
	if err := json.Unmarshal(raw, &created); err != nil || code != http.StatusCreated || created.Name != "em pedaços" {
		t.Fatalf("criar em pedaços = %d %s (%v)", code, raw, err)
	}
	if code, raw := send(t, http.MethodPost, "/api/collections/"+col+"/flows", `{"name":`, true); code != http.StatusBadRequest {
		t.Errorf("criar com corpo malformado em pedaços = %d %s, quer 400", code, raw)
	}
	code, raw = send(t, http.MethodPut, "/api/flows/"+created.ID, `{"name":"renomeado em pedaços"}`, true)
	if err := json.Unmarshal(raw, &created); err != nil || code != http.StatusOK || created.Name != "renomeado em pedaços" {
		t.Errorf("atualizar em pedaços = %d %s (%v)", code, raw, err)
	}
}

// As rotas de fluxo respondem o que a criação e a edição gravaram, cada uma a
// sua: a lista é da coleção pedida, na ordem da posição; a busca devolve o
// fluxo do id; o PUT devolve o fluxo como ficou gravado; e o DELETE responde
// 204 sem corpo e só apaga o fluxo dele.
func TestFlowRoutesReturnOwnState(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	other := h.mustCreate("/api/collections", map[string]any{"name": "Outra"})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "r", "method": "GET", "url": "http://127.0.0.1:1"})

	var first, second flow.Flow
	if code := h.do(http.MethodPost, "/api/collections/"+col+"/flows", map[string]any{"name": "primeiro",
		"steps": []any{map[string]any{"requestId": req}}}, &first); code != http.StatusCreated {
		t.Fatalf("criar = %d", code)
	}
	if code := h.do(http.MethodPost, "/api/collections/"+col+"/flows", map[string]any{"name": "segundo"}, &second); code != http.StatusCreated {
		t.Fatalf("criar = %d", code)
	}
	// A criação devolve o fluxo gravado: com id, na coleção da rota, com os
	// passos identificados e a posição seguinte.
	if first.ID == "" || first.CollectionID != col || first.Position != 1 || len(first.Steps) != 1 || first.Steps[0].ID == "" || first.CreatedAt.IsZero() {
		t.Errorf("criado = %+v", first)
	}
	if second.Position != 2 || second.Steps == nil || len(second.Steps) != 0 {
		t.Errorf("segundo = %+v, quer na posição 2 e com a lista de passos vazia", second)
	}
	h.mustCreate("/api/collections/"+other+"/flows", map[string]any{"name": "da outra"})
	// A coleção é sempre a da rota: a que o corpo diz não vale, nem para o
	// fluxo nascer nela nem para os passos serem conferidos contra ela.
	var withOtherInBody flow.Flow
	if code := h.do(http.MethodPost, "/api/collections/"+col+"/flows", map[string]any{"name": "com outra no corpo", "collectionId": other,
		"steps": []any{map[string]any{"requestId": req}}}, &withOtherInBody); code != http.StatusCreated || withOtherInBody.CollectionID != col {
		t.Fatalf("criar com outra coleção no corpo = %d, na coleção %q; quer 201 na coleção da rota", code, withOtherInBody.CollectionID)
	}
	if code := h.do(http.MethodDelete, "/api/flows/"+withOtherInBody.ID, nil, nil); code != http.StatusNoContent {
		t.Fatalf("remover = %d", code)
	}
	var otherFlows []flow.Flow
	if h.do(http.MethodGet, "/api/collections/"+other+"/flows", nil, &otherFlows); len(otherFlows) != 1 || otherFlows[0].Name != "da outra" {
		t.Errorf("fluxos da outra coleção = %+v, quer só o dela", otherFlows)
	}

	// A lista é só da coleção pedida, na ordem da posição.
	var list []flow.Flow
	if code := h.do(http.MethodGet, "/api/collections/"+col+"/flows", nil, &list); code != http.StatusOK || len(list) != 2 || list[0].ID != first.ID || list[1].ID != second.ID {
		t.Fatalf("lista = %d %+v, quer os dois fluxos da coleção, na ordem", code, list)
	}
	// A coleção que não existe não tem fluxo nenhum: a lista vem vazia, [] e
	// não null.
	if raw := strings.TrimSpace(string(h.cru(http.MethodGet, "/api/collections/nao-existe/flows"))); raw != "[]" {
		t.Errorf("fluxos da coleção que não existe = %s, quer []", raw)
	}

	// A busca devolve o fluxo do id.
	var read flow.Flow
	if code := h.do(http.MethodGet, "/api/flows/"+second.ID, nil, &read); code != http.StatusOK || read.ID != second.ID || read.Name != "segundo" {
		t.Errorf("buscar = %d %+v", code, read)
	}

	// O PUT devolve o fluxo como ficou, e é o que fica gravado: a posição
	// muda por ele, e a lista acompanha.
	var updated flow.Flow
	if code := h.do(http.MethodPut, "/api/flows/"+second.ID, map[string]any{"name": "agora o primeiro", "position": 0}, &updated); code != http.StatusOK {
		t.Fatalf("PUT = %d", code)
	}
	if updated.ID != second.ID || updated.Name != "agora o primeiro" || updated.Position != 0 || updated.CollectionID != col {
		t.Errorf("PUT devolveu %+v", updated)
	}
	if h.do(http.MethodGet, "/api/collections/"+col+"/flows", nil, &list); len(list) != 2 || list[0].ID != second.ID || list[0].Name != "agora o primeiro" {
		t.Errorf("lista depois do PUT = %+v, quer o fluxo mudado na frente", list)
	}

	// O DELETE responde 204, sem corpo, e só apaga o fluxo dele.
	if code, body := h.rawSyncRequest(http.MethodDelete, "/api/flows/"+second.ID, nil, nil); code != http.StatusNoContent || len(body) != 0 {
		t.Fatalf("DELETE = %d %q, quer 204 sem corpo", code, body)
	}
	if h.do(http.MethodGet, "/api/collections/"+col+"/flows", nil, &list); len(list) != 1 || list[0].ID != first.ID {
		t.Errorf("lista depois do DELETE = %+v, quer só o primeiro", list)
	}
	var failure map[string]string
	if code := h.do(http.MethodDelete, "/api/flows/"+second.ID, nil, &failure); code != http.StatusNotFound || failure["error"] != "remover fluxo: não encontrado" {
		t.Errorf("remover de novo = %d %q", code, failure["error"])
	}
}

// O rascunho do corpo substitui a requisição salva só no passo de destino: a
// mesma requisição aparece antes no fluxo, e ali o que roda é o que está
// salvo. Sem passo de destino, o rascunho não vale em passo nenhum.
func TestFlowDraftOnlyAppliesAtTargetStep(t *testing.T) {
	target, called := recordingTarget(t)
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "salva", "method": "GET", "url": target.URL + "/salva"})
	var f flow.Flow
	if code := h.do(http.MethodPost, "/api/collections/"+col+"/flows", map[string]any{"name": "F",
		"steps": []any{map[string]any{"requestId": req}, map[string]any{"requestId": req}}}, &f); code != http.StatusCreated {
		t.Fatalf("criar fluxo = %d", code)
	}
	draft := map[string]any{"name": "rascunho", "method": "GET", "url": target.URL + "/rascunho"}

	var run flow.FlowRun
	if code := h.do(http.MethodPost, "/api/flows/"+f.ID+"/run", map[string]any{"untilStepId": f.Steps[1].ID, "request": draft}, &run); code != http.StatusOK || run.Error != "" {
		t.Fatalf("executar até o segundo passo = %d %+v", code, run)
	}
	if seen := called(); !slices.Equal(seen, []string{"/salva", "/rascunho"}) {
		t.Errorf("o destino recebeu %q, quer /salva e depois /rascunho: o rascunho só no passo de destino", seen)
	}
	// O passo do rascunho leva o nome dele; o outro, o da salva.
	if len(run.Steps) != 2 || run.Steps[0].Name != "salva" || run.Steps[1].Name != "rascunho" {
		t.Errorf("passos do relato = %+v", run.Steps)
	}

	// Até o primeiro passo, o rascunho roda nele — e só ele roda.
	if code := h.do(http.MethodPost, "/api/flows/"+f.ID+"/run", map[string]any{"untilStepId": f.Steps[0].ID, "request": draft}, &run); code != http.StatusOK {
		t.Fatalf("executar até o primeiro passo = %d", code)
	}
	if seen := called(); !slices.Equal(seen, []string{"/rascunho"}) {
		t.Errorf("até o primeiro passo o destino recebeu %q, quer só /rascunho", seen)
	}

	// Sem passo de destino, roda o fluxo inteiro com o que está salvo.
	if code := h.do(http.MethodPost, "/api/flows/"+f.ID+"/run", map[string]any{"request": draft}, &run); code != http.StatusOK {
		t.Fatalf("executar sem passo de destino = %d", code)
	}
	if seen := called(); !slices.Equal(seen, []string{"/salva", "/salva"}) {
		t.Errorf("sem passo de destino o destino recebeu %q, quer /salva duas vezes", seen)
	}
}

// O contador de execuções do servidor — o que a bandeja mostra — conta também
// o que os fluxos e as rodadas mandam: cada passo e cada requisição de rodada
// soma o que pôs no transporte, o pm.sendRequest inclusive. O que não saiu —
// a requisição que o pré-script pulou ou barrou, o passo cuja requisição
// sumiu, o fluxo e a rodada recusados — não conta.
func TestActiveRunsCountsFlowAndSuiteRequests(t *testing.T) {
	target, _ := recordingTarget(t)
	h, s := harnessWithServer(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	createReq := func(name, url string, scripts map[string]any) string {
		return h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": name, "method": "GET", "url": url, "scripts": scripts})
	}
	// Cinco requisições, que põem na rede, na ordem: uma, duas (a dela e a
	// que o script envia), nenhuma (pulada), nenhuma (barrada) e uma (a que
	// sai e não chega a lugar nenhum).
	ids := []string{
		createReq("comum", target.URL+"/a", nil),
		createReq("com envio do script", target.URL+"/b", map[string]any{"test": `pm.sendRequest('` + target.URL + `/aux', function () {});`}),
		createReq("pulada", target.URL+"/c", map[string]any{"preRequest": `pm.execution.skipRequest();`}),
		createReq("barrada", target.URL+"/d", map[string]any{"preRequest": `throw new Error('sem assinatura');`}),
		createReq("sem destino", "http://127.0.0.1:1", nil),
	}
	const perPass = 4
	steps := make([]any, len(ids))
	for i, id := range ids {
		// Seguindo no erro, para a barrada e a sem destino não pararem o fluxo.
		steps[i] = map[string]any{"requestId": id, "continueOnError": true}
	}
	flowID := h.mustCreate("/api/collections/"+col+"/flows", map[string]any{"name": "F", "steps": steps})
	if n := s.ActiveRuns(); n != 0 {
		t.Fatalf("antes de qualquer execução o contador está em %d", n)
	}

	stages := []struct {
		name   string
		path   string
		body   map[string]any
		status int
		total  int64 // o contador depois da etapa
	}{
		{"o fluxo", "/api/flows/" + flowID + "/run", nil, http.StatusOK, perPass},
		{"o fluxo sem guardar no histórico também conta", "/api/flows/" + flowID + "/run", map[string]any{"saveHistory": false}, http.StatusOK, 2 * perPass},
		{"o fluxo que não existe não conta", "/api/flows/nao-existe/run", nil, http.StatusNotFound, 2 * perPass},
		{"o fluxo recusado não conta", "/api/flows/" + flowID + "/run", map[string]any{"untilStepId": "de-outro-fluxo"}, http.StatusBadRequest, 2 * perPass},
		{"a rodada", "/api/collections/" + col + "/run", nil, http.StatusOK, 3 * perPass},
		{"a rodada de duas iterações", "/api/collections/" + col + "/run", map[string]any{"iterations": 2}, http.StatusOK, 5 * perPass},
		{"a rodada de uma requisição", "/api/collections/" + col + "/run", map[string]any{"requestIds": []string{ids[1]}}, http.StatusOK, 5*perPass + 2},
		{"a rodada da coleção que não existe não conta", "/api/collections/nao-existe/run", nil, http.StatusNotFound, 5*perPass + 2},
		{"a rodada recusada não conta", "/api/collections/" + col + "/run", map[string]any{"iterations": 0}, http.StatusBadRequest, 5*perPass + 2},
	}
	for _, stage := range stages {
		// A resposta é lida até o fim: a rodada responde em fluxo, e só
		// acaba de contar quando o fluxo acaba.
		code, _ := h.rawSyncRequest(http.MethodPost, stage.path, stage.body, nil)
		if code != stage.status {
			t.Fatalf("%s: %d, quer %d", stage.name, code, stage.status)
		}
		if n := s.ActiveRuns(); n != stage.total {
			t.Errorf("%s: %d execuções contadas, quer %d", stage.name, n, stage.total)
		}
	}
}

// O PUT confere os passos que FICAM no fluxo, e não só os que vieram no
// corpo: o fluxo cujo passo ficou órfão — a requisição dele foi apagada, e o
// passo, que a guarda sem chave estrangeira, continuou lá — não se grava de
// novo, nem para mudar só o nome, até o passo ser trocado. O corpo que não se
// lê é recusado antes disso.
func TestFlowPUTValidatesRemainingSteps(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	kept := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "fica", "method": "GET", "url": "http://127.0.0.1:1"})
	deleted := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "some", "method": "GET", "url": "http://127.0.0.1:1"})
	step := func(id string) map[string]any { return map[string]any{"requestId": id} }
	flowID := h.mustCreate("/api/collections/"+col+"/flows", map[string]any{"name": "F", "steps": []any{step(kept), step(deleted)}})
	if code := h.do(http.MethodDelete, "/api/requests/"+deleted, nil, nil); code != http.StatusNoContent {
		t.Fatalf("apagar a requisição = %d", code)
	}

	const orphanErr = "o passo 2 aponta para uma requisição que não existe"
	rejections := []struct {
		name   string
		body   string
		errMsg string
	}{
		{"só o nome", `{"name":"não fica"}`, orphanErr},
		{"a descrição e a posição", `{"description":"não fica","position":7}`, orphanErr},
		{"objeto vazio", `{}`, orphanErr},
		{"corpo malformado", `{"name":`, "corpo inválido: unexpected EOF"},
	}
	for _, tc := range rejections {
		code, raw := h.rawHTTPRequestBytes(http.MethodPut, "/api/flows/"+flowID, []byte(tc.body), nil)
		var failure map[string]string
		_ = json.Unmarshal(raw, &failure)
		if code != http.StatusBadRequest || failure["error"] != tc.errMsg {
			t.Errorf("PUT com %s = %d %s\nquer 400 %q", tc.name, code, raw, tc.errMsg)
		}
	}
	// Nenhuma das recusas mexeu no fluxo: o nome é o de antes, e o passo órfão
	// continua lá.
	var f flow.Flow
	if code := h.do(http.MethodGet, "/api/flows/"+flowID, nil, &f); code != http.StatusOK || f.Name != "F" || f.Description != "" || len(f.Steps) != 2 || f.Steps[1].RequestID != deleted {
		t.Fatalf("depois das recusas o fluxo = %d %+v, quer como era", code, f)
	}

	// Trocado o passo, o fluxo volta a se gravar — e daí em diante também só
	// pelo nome.
	if code := h.do(http.MethodPut, "/api/flows/"+flowID, map[string]any{"steps": []any{step(kept)}}, &f); code != http.StatusOK || len(f.Steps) != 1 {
		t.Fatalf("PUT trocando os passos = %d %+v", code, f)
	}
	if code := h.do(http.MethodPut, "/api/flows/"+flowID, map[string]any{"name": "agora sim"}, &f); code != http.StatusOK || f.Name != "agora sim" || len(f.Steps) != 1 {
		t.Errorf("PUT só com o nome, depois do conserto = %d %+v", code, f)
	}
}

// Cada rota de fluxo lê o corpo ao seu modo, como sempre leu. Criar e executar
// decodificam o primeiro valor e param: o enchimento que leva o corpo para
// além do teto de 5 MiB não é lido, e o pedido vale. O PUT lê o corpo inteiro,
// para saber as chaves que vieram, e recusa o mesmo enchimento pelo tamanho.
// Trocar uma leitura pela outra não muda o que acontece com o corpo que não
// fecha, que é o que os testes do teto mandam.
func TestFlowRoutesReadBodyInOwnMode(t *testing.T) {
	target, called := recordingTarget(t)
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "a", "method": "GET", "url": target.URL + "/a"})
	// withPadding devolve o JSON seguido de espaços até passar do teto.
	withPadding := func(value string) []byte {
		return append([]byte(value), bytes.Repeat([]byte(" "), 5<<20)...)
	}

	code, raw := h.rawHTTPRequestBytes(http.MethodPost, "/api/collections/"+col+"/flows",
		withPadding(`{"name":"com enchimento","steps":[{"requestId":"`+req+`"}]}`), nil)
	var created flow.Flow
	if err := json.Unmarshal(raw, &created); err != nil || code != http.StatusCreated || created.Name != "com enchimento" || len(created.Steps) != 1 {
		t.Fatalf("criar com enchimento além do teto = %d %.200s (%v), quer 201 com o fluxo", code, raw, err)
	}

	code, raw = h.rawHTTPRequestBytes(http.MethodPost, "/api/flows/"+created.ID+"/run", withPadding(`{"saveHistory":false}`), nil)
	var run flow.FlowRun
	if err := json.Unmarshal(raw, &run); err != nil || code != http.StatusOK || run.Error != "" || len(run.Steps) != 1 {
		t.Errorf("executar com enchimento além do teto = %d %.200s (%v), quer 200 com o relato", code, raw, err)
	}
	if seen := called(); !slices.Equal(seen, []string{"/a"}) {
		t.Errorf("o destino recebeu %q, quer /a: o fluxo rodou", seen)
	}

	code, raw = h.rawHTTPRequestBytes(http.MethodPut, "/api/flows/"+created.ID, withPadding(`{"name":"não fica"}`), nil)
	var failure map[string]string
	_ = json.Unmarshal(raw, &failure)
	if code != http.StatusRequestEntityTooLarge || failure["error"] != "o corpo passa do limite de 5 MiB" {
		t.Errorf("atualizar com enchimento além do teto = %d %.200s, quer 413 com o limite de 5 MiB", code, raw)
	}
	var f flow.Flow
	if h.do(http.MethodGet, "/api/flows/"+created.ID, nil, &f); f.Name != "com enchimento" {
		t.Errorf("depois do PUT recusado o fluxo se chama %q, quer o nome de antes", f.Name)
	}
}

// O arquivo do corpo de uma requisição vai junto quando ela roda num fluxo e
// numa rodada: os dois carregam, pelo serviço dos arquivos, o que o corpo
// referencia. Montados sobre um serviço que não carregasse nada, mandariam a
// requisição sem o arquivo — e nenhum outro teste de fluxo ou de rodada tem
// requisição com arquivo no corpo.
func TestFlowAndSuiteSendBodyFile(t *testing.T) {
	var mu sync.Mutex
	var bodies []string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(b))
		mu.Unlock()
		_, _ = io.WriteString(w, "ok")
	}))
	t.Cleanup(target.Close)
	// received entrega os corpos que chegaram ao destino desde a última
	// chamada, e os esquece.
	received := func() []string {
		mu.Lock()
		defer mu.Unlock()
		seen := bodies
		bodies = nil
		return seen
	}

	h := newHarness(t)
	const content = "conteúdo do arquivo"
	fileID := h.uploadArquivo("nota.txt", "text/plain", content)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "com arquivo", "method": "POST", "url": target.URL,
		"body": map[string]any{"mode": "binary", "fileId": fileID}})
	flowID := h.mustCreate("/api/collections/"+col+"/flows", map[string]any{"name": "F", "steps": []any{map[string]any{"requestId": req}}})

	var run flow.FlowRun
	if code := h.do(http.MethodPost, "/api/flows/"+flowID+"/run", nil, &run); code != http.StatusOK || run.Error != "" {
		t.Fatalf("executar o fluxo = %d, com o erro %q", code, run.Error)
	}
	if seen := received(); !slices.Equal(seen, []string{content}) {
		t.Errorf("no fluxo o destino recebeu %q, quer o conteúdo do arquivo", seen)
	}

	// Na rodada os arquivos do plano são carregados uma vez, e vão a cada
	// iteração.
	code, events, errMsg := runCollection(h, col, map[string]any{"iterations": 2})
	if code != http.StatusOK || len(doTipo(events, "done")) != 1 {
		t.Fatalf("a rodada = %d %q, com %d eventos; quer o fluxo até o done", code, errMsg, len(events))
	}
	if seen := received(); !slices.Equal(seen, []string{content, content}) {
		t.Errorf("na rodada o destino recebeu %q, quer o conteúdo do arquivo nas duas iterações", seen)
	}
}
