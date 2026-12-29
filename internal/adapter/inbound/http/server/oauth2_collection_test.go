package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/lasfh/resqui/internal/domain/flow"
)

// A chave de token OAuth 2.0 usa o prefixo "<collectionId>:" (ou "avulsa:")
// para isolar coleções e permitir remoção em cascata. Mudar esse formato
// deixaria órfãos os tokens já gravados no banco.
func TestTokenIsStoredUnderItsCollection(t *testing.T) {
	prov := newFakeProvider(t)
	h, st := harnessComStore(t)
	auth := map[string]any{"type": "oauth2", "params": map[string]string{
		"grant_type": "client_credentials", "accessTokenUrl": prov.srv.URL + "/token",
		"clientId": "cliente", "clientSecret": segredoDoClient,
	}}
	a := h.mustCreate("/api/collections", map[string]any{"name": "A"})
	b := h.mustCreate("/api/collections", map[string]any{"name": "B"})

	// Coleção vazia representa requisição avulsa.
	fetch := func(col string) {
		t.Helper()
		if code := h.do(http.MethodPost, "/api/oauth2/token", map[string]any{"auth": auth, "collectionId": col}, nil); code != http.StatusOK {
			t.Fatalf("obter o token de %q = %d", col, code)
		}
	}
	cached := func(col string) bool {
		t.Helper()
		var state struct {
			Cached bool `json:"cached"`
		}
		if code := h.do(http.MethodPost, "/api/oauth2/token/status", map[string]any{"auth": auth, "collectionId": col}, &state); code != http.StatusOK {
			t.Fatalf("estado do token de %q = %d", col, code)
		}
		return state.Cached
	}
	deleteByPrefix := func(prefix string) int64 {
		t.Helper()
		n, err := st.DeleteOAuthTokensByPrefix(t.Context(), prefix)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}

	fetch(a)
	if !cached(a) || cached(b) || cached("") {
		t.Errorf("obtido na coleção A: guardado em A=%v, em B=%v, na avulsa=%v; quer só em A", cached(a), cached(b), cached(""))
	}
	if n := deleteByPrefix(a + ":"); n != 1 {
		t.Errorf("%d tokens sob o prefixo da coleção A, quer 1", n)
	}
	if cached(a) {
		t.Error("apagado pelo prefixo da coleção, o token de A continuou guardado")
	}

	fetch("")
	if !cached("") || cached(a) || cached(b) {
		t.Errorf("obtido na avulsa: guardado na avulsa=%v, em A=%v, em B=%v; quer só na avulsa", cached(""), cached(a), cached(b))
	}
	if n := deleteByPrefix("avulsa:"); n != 1 {
		t.Errorf("%d tokens sob o prefixo da avulsa, quer 1", n)
	}
}

// Fluxo e rodada executam com a coleção no contexto e reaproveitam o token
// guardado pela tela, sem pedir outro ao provedor.
func TestFlowAndRunReuseStoredCollectionToken(t *testing.T) {
	prov := newFakeProvider(t)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.Header.Get("Authorization"))
	}))
	defer target.Close()

	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{
		"name": "Demo", "auth": authCliente(),
		"variables": []map[string]any{{"key": "base", "value": prov.srv.URL, "enabled": true}},
	})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "r", "method": "GET", "url": target.URL})
	if code := h.do(http.MethodPost, "/api/oauth2/token", map[string]any{"auth": authCliente(), "collectionId": col}, nil); code != http.StatusOK {
		t.Fatalf("obter o token = %d", code)
	}
	if n := prov.pedidos.Load(); n != 1 {
		t.Fatalf("pedidos de token ao obter = %d, quer 1", n)
	}

	flowID := h.mustCreate("/api/collections/"+col+"/flows", map[string]any{"name": "f", "steps": []map[string]any{{"requestId": req}}})
	var report flow.FlowRun
	if code := h.do(http.MethodPost, "/api/flows/"+flowID+"/run", nil, &report); code != http.StatusOK || report.Error != "" || len(report.Steps) != 1 {
		t.Fatalf("fluxo = %d %+v", code, report)
	}
	if resp := report.Steps[0].Response; resp == nil || resp.Body != "Bearer "+tokenDoCliente {
		t.Errorf("o passo do fluxo levou %+v, quer o token guardado", resp)
	}
	if n := prov.pedidos.Load(); n != 1 {
		t.Errorf("pedidos de token depois do fluxo = %d, quer 1: ele deveria ter usado o guardado", n)
	}

	status, events, failure := runCollection(h, col, map[string]any{"saveResponses": true})
	requests := doTipo(events, "request")
	if status != http.StatusOK || len(requests) != 1 {
		t.Fatalf("rodada = %d %q, com %d requisições", status, failure, len(requests))
	}
	if full, _ := requests[0].Dados["full"].(map[string]any); full["body"] != "Bearer "+tokenDoCliente {
		t.Errorf("a requisição da rodada levou %v, quer o token guardado", full["body"])
	}
	if n := prov.pedidos.Load(); n != 1 {
		t.Errorf("pedidos de token depois da rodada = %d, quer 1: ela deveria ter usado o guardado", n)
	}
}
