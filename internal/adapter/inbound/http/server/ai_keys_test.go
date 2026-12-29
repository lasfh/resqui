package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/keyring"
	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	domai "github.com/lasfh/resqui/internal/domain/ai"
)

type serverTestKeyring struct {
	mu   sync.Mutex
	data map[string]string
}

func newServerTestKeyring() *serverTestKeyring {
	return &serverTestKeyring{data: map[string]string{}}
}

func (c *serverTestKeyring) Get(_ context.Context, service, account string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.data[service+":"+account]
	if !ok {
		return "", keyring.ErrNotFound
	}
	return v, nil
}

func (c *serverTestKeyring) Set(_ context.Context, service, account, secret string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.data[service+":"+account] = secret
	return nil
}

func (c *serverTestKeyring) Delete(_ context.Context, service, account string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	k := service + ":" + account
	if _, ok := c.data[k]; !ok {
		return keyring.ErrNotFound
	}
	delete(c.data, k)
	return nil
}

func TestAIKeysUseKeyringAndRemoveOnLMStudioURLChange(t *testing.T) {
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "resqui.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	kr := newServerTestKeyring()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	keys := keyring.NewProviderKeyStore(kr, st, "db-test-1", log)
	srv := New(Config{}, Deps{Repository: st, AIKeys: keys}, log)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	call := func(method, path string, body any) (int, map[string]any) {
		t.Helper()
		var reader io.Reader
		if body != nil {
			b, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			reader = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, ts.URL+path, reader)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}

	const token = "lmstudio-token-chaveiro-1234"
	if code, out := call(http.MethodPut, "/api/ai/key", map[string]any{
		"provider": domai.AIProviderLMStudio,
		"apiKey":   token,
	}); code != http.StatusOK {
		t.Fatalf("PUT /api/ai/key = %d %v", code, out)
	}
	if got, err := st.ReadAIProviderKey(t.Context(), domai.AIProviderLMStudio); err != nil || got != "" {
		t.Fatalf("chave não deveria estar no SQLite: %q (%v)", got, err)
	}
	if got, err := keys.ReadAIProviderKey(t.Context(), domai.AIProviderLMStudio); err != nil || got != token {
		t.Fatalf("chave não encontrada no chaveiro: %q (%v)", got, err)
	}

	// Trocar a baseUrl do LM Studio deve remover o token do chaveiro e avisar tokenRemoved.
	code, out := call(http.MethodPut, "/api/ai", map[string]any{
		"provider": domai.AIProviderLMStudio,
		"baseUrl":  "http://127.0.0.1:4321",
	})
	if code != http.StatusOK {
		t.Fatalf("PUT /api/ai = %d %v", code, out)
	}
	if removed, _ := out["tokenRemoved"].(bool); !removed {
		t.Fatalf("esperava tokenRemoved=true, obteve %v", out)
	}
	if got, err := keys.ReadAIProviderKey(t.Context(), domai.AIProviderLMStudio); err != nil || got != "" {
		t.Fatalf("token do LM Studio deveria ter sido removido do chaveiro: %q (%v)", got, err)
	}

	// Salvar e apagar chave da Anthropic pelo endpoint HTTP.
	if code, out := call(http.MethodPut, "/api/ai/key", map[string]any{
		"provider": domai.AIProviderAnthropic,
		"apiKey":   "sk-ant-api03-TESTE-HTTP-0001",
	}); code != http.StatusOK {
		t.Fatalf("PUT /api/ai/key anthropic = %d %v", code, out)
	}
	if code, out := call(http.MethodDelete, "/api/ai/key?provider=anthropic", nil); code != http.StatusOK {
		t.Fatalf("DELETE /api/ai/key anthropic = %d %v", code, out)
	}
	if got, err := keys.ReadAIKey(t.Context()); err != nil || got != "" {
		t.Fatalf("chave da Anthropic deveria ter sido removida: %q (%v)", got, err)
	}
}
