package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/execution"
)

// Execuções simultâneas gravam variáveis via mesclagem em transação, sem
// perder atualizações concorrentes.
func TestConcurrentRunsDoNotOverwriteVariables(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	defer target.Close()
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	env := h.mustCreate("/api/collections/"+col+"/environments", map[string]any{
		"name": "local", "variables": []map[string]any{{"key": "fixa", "value": "1", "enabled": true}},
	})
	const n = 8
	ids := make([]string, n)
	for i := range n {
		ids[i] = h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
			"name": fmt.Sprintf("r%d", i), "method": "GET", "url": target.URL,
			"scripts": map[string]any{"test": fmt.Sprintf(
				`pm.environment.set('k%d', 'v%d'); pm.collectionVariables.set('c%d', '%d');`, i, i, i, i)},
		})
	}

	var wg sync.WaitGroup
	codes := make([]int, n)
	for i := range n {
		wg.Go(func() {
			codes[i] = h.do(http.MethodPost, "/api/requests/"+ids[i]+"/run", map[string]any{"environmentId": env}, nil)
		})
	}
	wg.Wait()
	for i, c := range codes {
		if c != http.StatusOK {
			t.Fatalf("execução %d = %d", i, c)
		}
	}

	var envOut environment.Environment
	h.do(http.MethodGet, "/api/environments/"+env, nil, &envOut)
	var colOut collection.Collection
	h.do(http.MethodGet, "/api/collections/"+col, nil, &colOut)
	envVals, colVals := valuesOf(envOut.Variables), valuesOf(colOut.Variables)
	if envVals["fixa"] != "1" {
		t.Errorf("a variável que ninguém tocou sumiu: %v", envVals)
	}
	for i := range n {
		if envVals[fmt.Sprintf("k%d", i)] != fmt.Sprintf("v%d", i) || colVals[fmt.Sprintf("c%d", i)] != fmt.Sprint(i) {
			t.Errorf("execução %d perdeu a gravação: ambiente %v, coleção %v", i, envVals, colVals)
		}
	}
}

// As mutações se gravam na ordem: definir e apagar a mesma chave apaga, e
// apagar e definir de novo deixa o último valor.
func TestVariableMutationsPersistedInOrder(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer target.Close()
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	env := h.mustCreate("/api/collections/"+col+"/environments", map[string]any{
		"name": "local", "variables": []map[string]any{{"key": "volta", "value": "antigo", "enabled": true}},
	})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "r", "method": "GET", "url": target.URL,
		"scripts": map[string]any{
			"preRequest": `pm.environment.set('some', 'x'); pm.environment.unset('volta');`,
			"test":       `pm.environment.unset('some'); pm.environment.set('volta', 'novo');`,
		},
	})
	var resp execution.Response
	if code := h.do(http.MethodPost, "/api/requests/"+req+"/run", map[string]any{"environmentId": env}, &resp); code != http.StatusOK {
		t.Fatalf("run = %d", code)
	}
	var envOut environment.Environment
	h.do(http.MethodGet, "/api/environments/"+env, nil, &envOut)
	envVals := valuesOf(envOut.Variables)
	if _, exists := envVals["some"]; exists || envVals["volta"] != "novo" {
		t.Errorf("ambiente = %v", envVals)
	}
	// O relato traz cada variável uma vez, com a última operação.
	if resp.Script == nil || len(resp.Script.Changes) != 2 {
		t.Fatalf("relato = %+v", resp.Script)
	}
	for _, c := range resp.Script.Changes {
		if (c.Key == "some") != c.Unset {
			t.Errorf("mudança = %+v", c)
		}
	}
}

// Com stream, os scripts de pré-requisição rodam antes de o fluxo começar: o
// header que eles põem chega ao servidor, e o erro deles ainda volta num JSON
// comum, porque nada do SSE foi escrito.
func TestPreScriptRunsBeforeSSEStream(t *testing.T) {
	var received atomic.Value
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received.Store(r.Header.Get("X-Pre"))
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: um\n\n")
	}))
	defer target.Close()
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	okReq := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "ok", "method": "GET", "url": target.URL,
		"scripts": map[string]any{"preRequest": `pm.request.headers.add({key: 'X-Pre', value: 'antes'});`},
	})
	brokenReq := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "quebra", "method": "GET", "url": target.URL,
		"scripts": map[string]any{"preRequest": `throw new Error('quebrou antes');`},
	})

	resp, err := http.Post(h.srv.URL+"/api/requests/"+okReq+"/run", "application/json", strings.NewReader(`{"stream":true}`))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") || received.Load() != "antes" {
		t.Errorf("content-type %q, header recebido %v", resp.Header.Get("Content-Type"), received.Load())
	}

	resp, err = http.Post(h.srv.URL+"/api/requests/"+brokenReq+"/run", "application/json", strings.NewReader(`{"stream":true}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var r execution.Response
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		t.Fatalf("o erro do pré-script devia vir em JSON (%s): %v", resp.Header.Get("Content-Type"), err)
	}
	if resp.StatusCode != http.StatusOK || r.Script == nil || !strings.Contains(r.Script.PreRequestError, "quebrou antes") {
		t.Errorf("status %d, relato %+v", resp.StatusCode, r.Script)
	}
}
