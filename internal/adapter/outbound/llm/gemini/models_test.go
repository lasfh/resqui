package gemini

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
)

func TestModelsPaginationFilteringAndCache(t *testing.T) {
	t.Parallel()
	const key = "AIzaSyTestModelsKey-0123456789abcdef"

	var hits int
	var seenQueryKey bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.URL.Query().Has("key") {
			seenQueryKey = true
		}
		if r.Header.Get(apiKeyHeader) != key {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": 401, "status": "UNAUTHENTICATED", "message": "bad key " + key}})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("pageToken") == "" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"models": []map[string]any{
					{"name": "models/gemini-3.8-flash", "displayName": "Gemini 3.8 Flash", "inputTokenLimit": 1048576, "outputTokenLimit": 65536, "supportedGenerationMethods": []string{"generateContent"}},
					{"name": "models/gemini-embedding-001", "displayName": "Embedding", "supportedGenerationMethods": []string{"embedContent"}},
					{"name": "models/gemini-2.5-flash-tts", "displayName": "TTS", "supportedGenerationMethods": []string{"generateContent"}},
					{"name": "models/gemini-custom-model", "displayName": "Custom\u202E Model", "inputTokenLimit": 524288, "outputTokenLimit": 32768, "supportedGenerationMethods": []string{"generateContent"}},
					{"name": "models/bad..id", "displayName": "Bad", "supportedGenerationMethods": []string{"generateContent"}},
				},
				"nextPageToken": "page-2",
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"models": []map[string]any{
				{"name": "models/gemini-4-neon", "displayName": "Gemini 4 Neon", "inputTokenLimit": 2000000, "outputTokenLimit": 65536, "supportedGenerationMethods": []string{"generateContent"}},
			},
		})
	}))
	t.Cleanup(srv.Close)

	c := New(Config{
		ReadKey:     func(context.Context) (string, error) { return key, nil },
		TestBaseURL: srv.URL,
		Getenv:      mapEnv(nil),
		HTTPClient:  srv.Client(),
		Log:         slog.New(slog.DiscardHandler),
	})

	cfg := ai.DefaultAIProviderSettings(ai.AIProviderGemini)
	got := c.Models(t.Context(), cfg)
	if !got.Live || got.Provider != ai.AIProviderGemini {
		t.Fatalf("Models() = %+v, want live gemini list", got)
	}
	if seenQueryKey {
		t.Fatal("API key must not be sent in query string")
	}
	if hits != 2 {
		t.Fatalf("hits = %d, want 2 pages", hits)
	}
	ids := make([]string, len(got.Models))
	for i, m := range got.Models {
		ids[i] = m.ID
	}
	wantIDs := []string{"gemini-4-neon", "gemini-3.8-flash", "gemini-custom-model"}
	if !slices.Equal(ids, wantIDs) {
		t.Fatalf("ids = %v, want %v", ids, wantIDs)
	}
	if strings.ContainsRune(got.Models[2].Name, '\u202E') {
		t.Errorf("display name was not sanitized: %q", got.Models[2].Name)
	}

	// KnownModels serves cache without extra network call.
	cached := c.KnownModels(t.Context(), cfg)
	if !cached.Live || hits != 2 {
		t.Fatalf("KnownModels() hit network or missed cache: live=%v hits=%d", cached.Live, hits)
	}

	// Window prefers live cached limit.
	w := c.Window(t.Context(), ai.AIProviderSettings{Provider: ai.AIProviderGemini, Model: "gemini-4-neon"})
	if w != (llm.Window{ContextTokens: 2000000, MaxOutputTokens: 65536}) {
		t.Errorf("Window() = %+v, want cached 2000000/65536", w)
	}
}

func TestTestValidatesKeyWithoutLeaking(t *testing.T) {
	t.Parallel()
	const key = "AIzaSyBadKeyTest-0123456789abcdef"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]any{
				"code":    400,
				"status":  "INVALID_ARGUMENT",
				"message": "API key not valid: " + key,
				"details": []map[string]any{{"reason": "API_KEY_INVALID"}},
			},
		})
	}))
	t.Cleanup(srv.Close)

	c := New(Config{
		ReadKey:     func(context.Context) (string, error) { return key, nil },
		TestBaseURL: srv.URL,
		Getenv:      mapEnv(nil),
		HTTPClient:  srv.Client(),
		Log:         slog.New(slog.DiscardHandler),
	})
	err := c.Test(t.Context(), ai.DefaultAIProviderSettings(ai.AIProviderGemini))
	if llm.KindOf(err) != ai.AIErrorAuth {
		t.Fatalf("Test() kind = %s, err = %v; want %s", llm.KindOf(err), err, ai.AIErrorAuth)
	}
	if strings.Contains(err.Error(), key) {
		t.Errorf("error leaked API key: %v", err)
	}
}
