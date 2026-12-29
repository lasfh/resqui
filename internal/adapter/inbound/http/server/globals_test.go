package server

import (
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/script"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/flow"
)

// As variáveis globais pelas três rotas: o GET de um banco novo devolve a lista
// vazia; o PUT substitui a lista inteira, aceita e ignora o updatedAt, e sem
// variables não muda nada; o PATCH define e remove só as chaves nomeadas, com o
// relato, e sem variáveis é 400.
func TestGlobalsGetPutPatch(t *testing.T) {
	h := newHarness(t)

	var g environment.Globals
	if code := h.do(http.MethodGet, "/api/globals", nil, &g); code != http.StatusOK || g.Variables == nil || len(g.Variables) != 0 {
		t.Fatalf("GET = %d, globais = %+v; quer lista vazia", code, g)
	}

	if code, _ := h.putJSON("/api/globals", `{"variables":[{"key":"a","value":"1","enabled":true},{"key":"b","value":"2","enabled":true,"secret":true}]}`, &g); code != http.StatusOK {
		t.Fatalf("PUT = %d", code)
	}
	if len(g.Variables) != 2 || !g.Variables[1].Secret {
		t.Errorf("PUT devolveu %+v", g.Variables)
	}
	// Quem devolve o que leu manda updatedAt junto; aceito e ignorado.
	if code, _ := h.putJSON("/api/globals", `{"variables":[{"key":"b","value":"3","enabled":true}],"updatedAt":"2020-01-01T00:00:00Z"}`, &g); code != http.StatusOK {
		t.Fatalf("PUT com updatedAt = %d", code)
	}
	if len(g.Variables) != 1 || g.Variables[0].Value != "3" {
		t.Errorf("o PUT deveria substituir a lista inteira: %+v", g.Variables)
	}
	// Sem variables, nada muda.
	if code, _ := h.putJSON("/api/globals", `{}`, &g); code != http.StatusOK || len(g.Variables) != 1 {
		t.Errorf("PUT vazio = %d, %+v", code, g.Variables)
	}

	var resp dto.VariablesMergeResponse
	code := h.do(http.MethodPatch, "/api/globals/variables", map[string]any{"variables": []map[string]any{
		{"key": "c", "value": "4"}, {"key": "b", "remove": true},
	}}, &resp)
	if code != http.StatusOK || resp.Name != "Globais" {
		t.Fatalf("PATCH = %d, %+v", code, resp)
	}
	if !slices.Equal(resp.Created, []string{"c"}) || !slices.Equal(resp.Removed, []string{"b"}) {
		t.Errorf("relato = %+v", resp.MergeReport)
	}
	h.do(http.MethodGet, "/api/globals", nil, &g)
	if v := valuesOf(g.Variables); len(v) != 1 || v["c"] != "4" {
		t.Errorf("globais depois do PATCH = %+v", g.Variables)
	}

	if code := h.do(http.MethodPatch, "/api/globals/variables", map[string]any{"variables": []any{}}, nil); code != http.StatusBadRequest {
		t.Errorf("PATCH sem variáveis = %d, quer 400", code)
	}
}

// A conferência de script: o vazio e o válido passam, o erro de sintaxe vem com
// a linha, e o script grande demais é 413.
func TestCheckScript(t *testing.T) {
	h := newHarness(t)
	cases := []struct {
		name string
		code string
		ok   bool
		line int
	}{
		{"vazio é válido", "", true, 0},
		{"só espaços é válido", "  \n ", true, 0},
		{"válido", "pm.test('x', () => pm.expect(1).to.eql(1))", true, 0},
		{"erro de sintaxe com linha", "const a = 1\nconst b = (\n", false, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var r dto.CheckResult
			if code := h.do(http.MethodPost, "/api/scripts/check", map[string]string{"code": tc.code}, &r); code != http.StatusOK {
				t.Fatalf("status = %d", code)
			}
			if r.OK != tc.ok {
				t.Fatalf("ok = %v, quer %v (%+v)", r.OK, tc.ok, r.Error)
			}
			if !tc.ok && (r.Error == nil || r.Error.Name != "SyntaxError" || r.Error.Line < tc.line || r.Error.Message == "") {
				t.Errorf("erro = %+v, quer SyntaxError a partir da linha %d", r.Error, tc.line)
			}
		})
	}
	oversized := strings.Repeat("a", script.MaxCodeSize+1)
	if code := h.do(http.MethodPost, "/api/scripts/check", map[string]string{"code": oversized}, nil); code != http.StatusRequestEntityTooLarge {
		t.Errorf("script grande demais = %d, quer 413", code)
	}
}

// A lista das variáveis dinâmicas vem em ordem e tem as de sempre ($guid,
// $timestamp).
func TestListDynamicVariables(t *testing.T) {
	h := newHarness(t)
	var r struct {
		Names []string `json:"names"`
	}
	if code := h.do(http.MethodGet, "/api/variables/dynamic", nil, &r); code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !slices.Contains(r.Names, "$guid") || !slices.Contains(r.Names, "$timestamp") || !slices.IsSorted(r.Names) {
		t.Errorf("nomes = %v", r.Names)
	}
}

// O GET de uma pasta traz a auth dela — a de uma pasta nova é herdar —, e a
// pasta que não existe é 404.
func TestFolderGetIncludesAuthAndScripts(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	folder := h.mustCreate("/api/collections/"+col+"/folders", map[string]any{"name": "p"})
	var f collection.Folder
	if code := h.do(http.MethodGet, "/api/folders/"+folder, nil, &f); code != http.StatusOK || f.Auth.Type != collection.AuthInherit {
		t.Errorf("GET pasta = %d, %+v", code, f)
	}
	if code := h.do(http.MethodGet, "/api/folders/nao-existe", nil, nil); code != http.StatusNotFound {
		t.Errorf("pasta inexistente = %d", code)
	}
}

// skipScripts também vale nos fluxos: um pré-script que quebra não roda.
func TestFlowAcceptsSkipScripts(t *testing.T) {
	var calls atomic.Int32
	target := echoTarget(t, &calls)
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "a", "url": target.URL,
		"scripts": map[string]any{"preRequest": `throw new Error('quebrado')`}})
	flowID := h.mustCreate("/api/collections/"+col+"/flows", map[string]any{"name": "f",
		"steps": []map[string]any{{"requestId": req}}})

	h.do(http.MethodPost, "/api/flows/"+flowID+"/run", map[string]any{}, nil)
	if calls.Load() != 0 {
		t.Fatalf("com o pré-script quebrado a requisição não deveria sair")
	}
	h.do(http.MethodPost, "/api/flows/"+flowID+"/run", map[string]any{"skipScripts": true}, nil)
	if calls.Load() != 1 {
		t.Errorf("skipScripts no fluxo: chamadas = %d, quer 1", calls.Load())
	}
}

// Um passo pulado por pm.execution.skipRequest() aparece como pulado e o
// fluxo segue quando ele não captura nada; com capturas, é erro do passo com o
// motivo certo, e não um "campo não encontrado".
func TestFlowWithStepSkippedByScript(t *testing.T) {
	var calls atomic.Int32
	target := echoTarget(t, &calls)
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	skipReq := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "pula", "url": target.URL,
		"scripts": map[string]any{"preRequest": `pm.execution.skipRequest()`}})
	nextReq := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "segue", "url": target.URL})

	withoutCapture := h.mustCreate("/api/collections/"+col+"/flows", map[string]any{"name": "f",
		"steps": []map[string]any{{"requestId": skipReq}, {"requestId": nextReq}}})
	var run flow.FlowRun
	h.do(http.MethodPost, "/api/flows/"+withoutCapture+"/run", map[string]any{}, &run)
	if run.Error != "" || len(run.Steps) != 2 || run.Steps[0].Error != "" || calls.Load() != 1 {
		t.Errorf("sem captura: %+v (chamadas %d)", run, calls.Load())
	}
	if len(run.Steps) == 2 && (!run.Steps[0].Skipped || run.Steps[1].Skipped) {
		t.Errorf("só o primeiro passo deveria vir como pulado: %+v", run.Steps)
	}
	if len(run.Steps) == 2 && (run.Steps[0].Response == nil || run.Steps[0].Response.Script == nil ||
		!run.Steps[0].Response.Script.Skipped) {
		t.Errorf("o passo pulado deveria trazer o relato do script que pulou: %+v", run.Steps[0].Response)
	}

	withCapture := h.mustCreate("/api/collections/"+col+"/flows", map[string]any{"name": "g",
		"steps": []map[string]any{{"requestId": skipReq, "captures": []map[string]any{{"var": "x", "from": "status"}}}, {"requestId": nextReq}}})
	run = flow.FlowRun{}
	h.do(http.MethodPost, "/api/flows/"+withCapture+"/run", map[string]any{}, &run)
	if len(run.Steps) != 2 || !strings.Contains(run.Steps[0].Error, "skipRequest") || !run.Steps[0].Skipped {
		t.Fatalf("com captura: %+v", run)
	}
	if !run.Steps[1].Skipped || calls.Load() != 1 {
		t.Errorf("o fluxo deveria parar no passo pulado com captura: %+v (chamadas %d)", run.Steps[1], calls.Load())
	}
}
