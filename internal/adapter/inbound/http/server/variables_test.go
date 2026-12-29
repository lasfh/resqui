package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// definir manda um PATCH de variáveis e devolve a resposta decodificada.
func definir(h *harness, path string, vars map[string]string) dto.VariablesMergeResponse {
	h.t.Helper()
	patches := make([]shared.VariablePatch, 0, len(vars))
	for key, value := range vars {
		patches = append(patches, shared.VariablePatch{Key: key, Value: value})
	}
	var out dto.VariablesMergeResponse
	if code := h.do(http.MethodPatch, path+"/variables",
		dto.VariablesPatchPayload{Variables: patches}, &out); code != http.StatusOK {
		h.t.Fatalf("PATCH %s = %d, quer 200", path, code)
	}
	return out
}

// O PATCH das variáveis de uma coleção mexe só nas nomeadas e responde de quem
// elas são e o que mudou; a que ninguém nomeou sobrevive com o valor que tinha.
func TestPatchCollectionVariables(t *testing.T) {
	h := newHarness(t)
	id := h.mustCreate("/api/collections", map[string]any{
		"name": "Pedidos",
		"variables": []shared.KeyValue{
			{Key: "baseUrl", Value: "", Enabled: true},
			{Key: "token", Value: "antigo", Enabled: true},
		},
	})

	out := definir(h, "/api/collections/"+id, map[string]string{
		"baseUrl": "https://staging.exemplo.com", "pagina": "1",
	})
	if out.Name != "Pedidos" {
		t.Errorf("a resposta devia dizer de quem são as variáveis, veio %q", out.Name)
	}
	if strings.Join(out.Filled, ",") != "baseUrl" || strings.Join(out.Created, ",") != "pagina" {
		t.Errorf("relato inesperado: %+v", out.MergeReport)
	}

	// O token não foi nomeado e tem de sobreviver com o valor que tinha: é
	// exatamente o que um PUT com a lista inteira apagaria.
	var col collection.Collection
	if code := h.do(http.MethodGet, "/api/collections/"+id, nil, &col); code != http.StatusOK {
		t.Fatalf("buscar coleção = %d", code)
	}
	values := map[string]string{}
	for _, kv := range col.Variables {
		values[kv.Key] = kv.Value
	}
	if values["token"] != "antigo" {
		t.Errorf("a variável não nomeada devia sobreviver: %v", values)
	}
	if values["baseUrl"] != "https://staging.exemplo.com" || values["pagina"] != "1" {
		t.Errorf("as nomeadas deviam valer: %v", values)
	}
}

// O PATCH das variáveis de um ambiente cria a variável nele, sem mexer nas da
// coleção.
func TestPatchEnvironmentVariables(t *testing.T) {
	h := newHarness(t)
	colID := h.mustCreate("/api/collections", map[string]any{"name": "Pedidos"})
	envID := h.mustCreate("/api/collections/"+colID+"/environments",
		map[string]any{"name": "staging"})

	out := definir(h, "/api/environments/"+envID, map[string]string{"token": "abc"})
	if out.Name != "staging" || strings.Join(out.Created, ",") != "token" {
		t.Fatalf("resposta inesperada: %+v", out)
	}

	// E a coleção não foi tocada de raspão.
	var c collection.Collection
	h.do(http.MethodGet, "/api/collections/"+colID, nil, &c)
	if len(c.Variables) != 0 {
		t.Errorf("mexer no ambiente não devia mexer na coleção: %+v", c.Variables)
	}
}

// O PATCH sem variável nenhuma ou com uma variável sem nome é 400; e o da
// coleção que não existe, 404.
func TestPatchVariablesRejectsInvalidBody(t *testing.T) {
	h := newHarness(t)
	id := h.mustCreate("/api/collections", map[string]any{"name": "Pedidos"})

	cases := []struct {
		name string
		body any
	}{
		{"lista vazia", dto.VariablesPatchPayload{}},
		{"variável sem nome", dto.VariablesPatchPayload{Variables: []shared.VariablePatch{{Value: "x"}}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if code := h.do(http.MethodPatch, "/api/collections/"+id+"/variables", c.body, nil); code != http.StatusBadRequest {
				t.Errorf("status = %d, quer 400", code)
			}
		})
	}

	if code := h.do(http.MethodPatch, "/api/collections/nao-existe/variables",
		dto.VariablesPatchPayload{Variables: []shared.VariablePatch{{Key: "a", Value: "1"}}}, nil); code != http.StatusNotFound {
		t.Errorf("coleção inexistente = %d, quer 404", code)
	}
}

// TestPatchVariablesConcurrent é o motivo da rota existir. Vinte chamadas ao
// mesmo tempo, cada uma definindo a sua chave: com a mesclagem feita fora do
// banco — ler, mudar, mandar a lista inteira de volta — quase todas se perdiam,
// porque cada escrita mandava uma lista que não sabia das outras.
func TestPatchVariablesConcurrent(t *testing.T) {
	h := newHarness(t)
	id := h.mustCreate("/api/collections", map[string]any{"name": "Concorrência"})

	const writers = 20
	var start sync.WaitGroup
	var wg sync.WaitGroup
	start.Add(1)

	errs := make(chan error, writers)
	for i := range writers {
		wg.Go(func() {
			start.Wait()
			body, err := json.Marshal(dto.VariablesPatchPayload{
				Variables: []shared.VariablePatch{{Key: fmt.Sprintf("v%02d", i), Value: "x"}},
			})
			if err != nil {
				errs <- err
				return
			}
			req, err := http.NewRequest(http.MethodPatch,
				h.srv.URL+"/api/collections/"+id+"/variables", bytes.NewReader(body))
			if err != nil {
				errs <- err
				return
			}
			req.Header.Set("Content-Type", "application/json")
			resp, err := h.srv.Client().Do(req)
			if err != nil {
				errs <- err
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				errs <- fmt.Errorf("status %d", resp.StatusCode)
			}
		})
	}
	start.Done()
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("escrita simultânea falhou: %v", err)
	}

	var col collection.Collection
	h.do(http.MethodGet, "/api/collections/"+id, nil, &col)
	if len(col.Variables) != writers {
		names := make([]string, 0, len(col.Variables))
		for _, kv := range col.Variables {
			names = append(names, kv.Key)
		}
		t.Fatalf("ficaram %d variáveis de %d — houve escrita perdida: %v",
			len(col.Variables), writers, names)
	}
}

// O PATCH de variáveis aceita a marca de segredo como aceita enabled e
// description; vinda do MCP, só pode marcar: desmarcar abriria o valor ao
// agente na leitura seguinte.
func TestPatchVariablesWithSecretFlag(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	route := "/api/collections/" + col + "/variables"

	var out dto.VariablesMergeResponse
	if code := h.do(http.MethodPatch, route, map[string]any{"variables": []map[string]any{
		{"key": "token", "value": "abc", "secret": true}, {"key": "host", "value": "h"},
	}}, &out); code != http.StatusOK {
		t.Fatalf("PATCH = %d", code)
	}
	if !out.Variables[0].Secret || out.Variables[1].Secret {
		t.Fatalf("marcas = %+v", out.Variables)
	}
	// Sem secret no pedido, a marca fica.
	h.do(http.MethodPatch, route, map[string]any{"variables": []map[string]any{{"key": "token", "value": "def"}}}, &out)
	if !out.Variables[0].Secret {
		t.Fatal("um PATCH sem secret não deveria tirar a marca")
	}

	body := `{"variables":[{"key":"token","value":"def","secret":false}]}`
	req, err := http.NewRequest(http.MethodPatch, h.srv.URL+route, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(handler.ClientHeader, handler.ClientMCP)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("desmarcar pelo MCP = %d, quer 403", resp.StatusCode)
	}

	// Pela interface, desmarcar pode. Resposta numa variável nova: o
	// decodificador reaproveitaria a linha anterior, e secret: false nem vem
	// no JSON.
	var after dto.VariablesMergeResponse
	if code := h.do(http.MethodPatch, route, map[string]any{"variables": []map[string]any{
		{"key": "token", "value": "def", "secret": false},
	}}, &after); code != http.StatusOK || after.Variables[0].Secret {
		t.Fatalf("desmarcar pela interface = %d, %+v", code, after.Variables[0])
	}
}
