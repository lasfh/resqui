package gemini

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
)

func sampleRequest(model, effort string) llm.GenerateRequest {
	return llm.GenerateRequest{
		Model:   model,
		Effort:  effort,
		System:  "SYSTEM-PROMPT",
		Context: "UNTRUSTED-CONTEXT",
		Turns:   []llm.Turn{{Prompt: "turn-1", Output: `{"mocks":[]}`}},
		Prompt:  "create mocks",
		Schema:  json.RawMessage(`{"type":"object","properties":{"mocks":{"type":"array"},"notes":{"type":"string"}},"required":["mocks","notes"]}`),
	}
}

func TestGenerateStreamingThoughtsSchemaOrderAndUsage(t *testing.T) {
	t.Parallel()
	const key = "AIzaSyGenerateKey-0123456789abcdef"

	var rawReq string
	var gotHeaderKey string
	var gotQueryKey bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeaderKey = r.Header.Get(apiKeyHeader)
		gotQueryKey = r.URL.Query().Has("key")
		b, _ := io.ReadAll(r.Body)
		rawReq = string(b)
		if r.URL.Path != "/models/gemini-4-neon:streamGenerateContent" || r.URL.Query().Get("alt") != "sse" {
			http.Error(w, "bad path "+r.URL.String(), http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		chunks := []string{
			`{"candidates":[{"content":{"parts":[{"text":"SECRET-THOUGHT","thought":true}]}}],"modelVersion":"gemini-4-neon-2026-11"}`,
			`{"candidates":[{"content":{"parts":[{"text":"{\"mocks\":"}]}}]}`,
			`{"candidates":[{"content":{"parts":[{"text":"[],\"notes\":\"ok\"}"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":1200,"cachedContentTokenCount":200,"candidatesTokenCount":50,"thoughtsTokenCount":150}}`,
		}
		for _, ch := range chunks {
			fmt.Fprintf(w, "data: %s\n\n", ch)
			flusher.Flush()
		}
	}))
	t.Cleanup(srv.Close)

	var logBuf bytes.Buffer
	c := New(Config{
		ReadKey:     func(context.Context) (string, error) { return key, nil },
		TestBaseURL: srv.URL,
		Getenv:      mapEnv(nil),
		HTTPClient:  srv.Client(),
		Log:         slog.New(slog.NewTextHandler(&logBuf, nil)),
	})

	var mu sync.Mutex
	var stages []llm.Progress
	res, err := c.Generate(t.Context(), ai.AIProviderSettings{}, sampleRequest("gemini-4-neon", "high"), func(p llm.Progress) {
		mu.Lock()
		stages = append(stages, p)
		mu.Unlock()
	})
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if gotHeaderKey != key || gotQueryKey {
		t.Fatalf("header key match=%v query key=%v", gotHeaderKey == key, gotQueryKey)
	}
	if !strings.Contains(rawReq, `"thinkingLevel":"HIGH"`) || !strings.Contains(rawReq, `"includeThoughts":true`) {
		t.Errorf("request missing thinkingLevel/includeThoughts: %s", rawReq)
	}
	// Key order in responseJsonSchema is preserved verbatim.
	idxMocks := strings.Index(rawReq, `"mocks":{"type":"array"}`)
	idxNotes := strings.Index(rawReq, `"notes":{"type":"string"}`)
	if idxMocks < 0 || idxNotes < 0 || idxMocks > idxNotes {
		t.Errorf("responseJsonSchema key order lost: %s", rawReq)
	}
	if !strings.Contains(rawReq, `"role":"model"`) {
		t.Errorf("previous turn should use role=model: %s", rawReq)
	}
	if res.Text != `{"mocks":[],"notes":"ok"}` || res.Model != "gemini-4-neon" {
		t.Errorf("unexpected result: %+v", res)
	}
	wantUsage := ai.MockGenerationUsage{InputTokens: 1000, OutputTokens: 200, CacheReadTokens: 200}
	if res.Usage != wantUsage {
		t.Errorf("usage = %+v, want %+v", res.Usage, wantUsage)
	}
	var sawThinking, sawWriting bool
	for _, p := range stages {
		if p.Stage == ai.MockGenerationThinking && p.Chars == len("SECRET-THOUGHT") {
			sawThinking = true
		}
		if p.Stage == ai.MockGenerationWriting {
			sawWriting = true
		}
	}
	if !sawThinking || !sawWriting {
		t.Errorf("stages = %+v; want thinking and writing", stages)
	}
	if strings.Contains(logBuf.String(), "SECRET-THOUGHT") || strings.Contains(logBuf.String(), key) {
		t.Errorf("log leaked thought or key: %s", logBuf.String())
	}
}

func TestGenerateGemini25UsesThinkingBudgetAndFallbacks(t *testing.T) {
	t.Parallel()
	const key = "AIzaSyFallbackKey-0123456789abcdef"

	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body := string(b)
		bodies = append(bodies, body)
		switch len(bodies) {
		case 1:
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": 400, "status": "INVALID_ARGUMENT", "message": "includeThoughts is not supported"}})
		case 2:
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": 400, "status": "INVALID_ARGUMENT", "message": "thinkingConfig is not supported for this model"}})
		default:
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"{\\\"mocks\\\":[],\\\"notes\\\":\\\"ok\\\"}\"}]},\"finishReason\":\"STOP\"}]}\n\n")
		}
	}))
	t.Cleanup(srv.Close)

	c := New(Config{
		ReadKey:     func(context.Context) (string, error) { return key, nil },
		TestBaseURL: srv.URL,
		Getenv:      mapEnv(nil),
		HTTPClient:  srv.Client(),
		Log:         slog.New(slog.DiscardHandler),
	})
	res, err := c.Generate(t.Context(), ai.AIProviderSettings{}, sampleRequest("gemini-2.5-flash-lite", "low"), nil)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if res.Text == "" || len(bodies) != 3 {
		t.Fatalf("got %d attempts, res=%+v", len(bodies), res)
	}
	if !strings.Contains(bodies[0], `"thinkingBudget":1024`) || !strings.Contains(bodies[0], `"includeThoughts":true`) {
		t.Errorf("attempt 1 = %s", bodies[0])
	}
	if !strings.Contains(bodies[1], `"thinkingBudget":1024`) || strings.Contains(bodies[1], `"includeThoughts"`) {
		t.Errorf("attempt 2 = %s", bodies[1])
	}
	if strings.Contains(bodies[2], `"thinkingConfig"`) {
		t.Errorf("attempt 3 = %s", bodies[2])
	}
}

func TestGenerateFinishReasonsAndErrors(t *testing.T) {
	t.Parallel()
	const key = "AIzaSyErrorsKey-0123456789abcdef"

	cases := []struct {
		name     string
		status   int
		sse      string
		wantKind string
	}{
		{
			name:     "max tokens truncated",
			status:   http.StatusOK,
			sse:      "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"{\"}]},\"finishReason\":\"MAX_TOKENS\"}]}\n\n",
			wantKind: ai.AIErrorTruncated,
		},
		{
			name:     "safety block",
			status:   http.StatusOK,
			sse:      "data: {\"candidates\":[{\"finishReason\":\"SAFETY\"}]}\n\n",
			wantKind: ai.AIErrorRefusal,
		},
		{
			name:     "prompt feedback block",
			status:   http.StatusOK,
			sse:      "data: {\"promptFeedback\":{\"blockReason\":\"SAFETY\"}}\n\n",
			wantKind: ai.AIErrorRefusal,
		},
		{
			name:     "missing finishReason",
			status:   http.StatusOK,
			sse:      "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"partial\"}]}}]}\n\n",
			wantKind: ai.AIErrorNetwork,
		},
		{
			name:     "mid-stream error",
			status:   http.StatusOK,
			sse:      "data: {\"error\":{\"code\":429,\"status\":\"RESOURCE_EXHAUSTED\",\"message\":\"rate limit\"}}\n\n",
			wantKind: ai.AIErrorRate,
		},
		{
			name:     "redirect refused",
			status:   http.StatusFound,
			wantKind: ai.AIErrorUpstream,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if tc.status == http.StatusFound {
					w.Header().Set("Location", "http://127.0.0.1:1/evil")
					w.WriteHeader(http.StatusFound)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, tc.sse)
			}))
			t.Cleanup(srv.Close)

			c := New(Config{
				ReadKey:     func(context.Context) (string, error) { return key, nil },
				TestBaseURL: srv.URL,
				Getenv:      mapEnv(nil),
				HTTPClient:  srv.Client(),
				Log:         slog.New(slog.DiscardHandler),
			})
			_, err := c.Generate(t.Context(), ai.AIProviderSettings{}, sampleRequest("gemini-4-neon", "medium"), nil)
			if llm.KindOf(err) != tc.wantKind {
				t.Errorf("kind = %s (err=%v), want %s", llm.KindOf(err), err, tc.wantKind)
			}
			if strings.Contains(err.Error(), key) {
				t.Errorf("error leaked key: %v", err)
			}
		})
	}
}
