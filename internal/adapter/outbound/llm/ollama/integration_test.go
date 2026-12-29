package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/llm/aihttp"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/application/mockgen"
	"github.com/lasfh/resqui/internal/domain/ai"
)

// testOllamaEnvVar habilita o teste contra um Ollama local (ex.:
// RESQUI_TESTE_OLLAMA=http://127.0.0.1:11434 go test ./internal/adapter/outbound/llm/ollama -run Integration -v -timeout 15m).
// Sem ela, o teste é pulado.
const testOllamaEnvVar = "RESQUI_TESTE_OLLAMA"

func TestIntegrationWithRealOllama(t *testing.T) {
	addr := os.Getenv(testOllamaEnvVar)
	if addr == "" {
		t.Skip(testOllamaEnvVar + " não definida: o teste contra um Ollama de verdade não roda")
	}
	if b, err := ai.NormalizeAILocalBaseURL(addr); err != nil || b != addr {
		t.Fatalf("%s não é um endereço desta máquina na forma gravada (%q, %v)", testOllamaEnvVar, b, err)
	}
	log := &logBuffer{}
	c := New(Config{Getenv: func(string) string { return "" }, Log: slog.New(slog.NewTextHandler(log, nil))})
	ctx := context.Background()
	cfg := func(model string) ai.AIProviderSettings {
		return ai.AIProviderSettings{Provider: ai.AIProviderOllama, Model: model, BaseURL: addr}
	}

	start := time.Now()
	if err := c.Test(ctx, cfg("")); err != nil {
		t.Fatalf("Test = %v", err)
	}
	t.Logf("Test: %v", time.Since(start))

	start = time.Now()
	l := c.Models(ctx, cfg(""))
	t.Logf("Models (%v): live=%v detalhe=%q", time.Since(start), l.Live, l.Detail)
	if !l.Live {
		t.Fatalf("Models = %+v", l)
	}
	byID := map[string]ai.AIModel{}
	for _, m := range l.Models {
		t.Logf("  %s janela=%d carregado=%v detalhe=%q indisponível=%q", m.ID, m.ContextLength, m.Loaded, m.Detail, m.Unavailable)
		byID[m.ID] = m
	}
	for id, window := range map[string]int{"qwen3:0.6b": 40960, "qwen2.5:0.5b": 32768} {
		if m, ok := byID[id]; !ok || m.ContextLength != window || m.Unavailable != "" {
			t.Errorf("%s = %+v", id, m)
		}
		if w := c.Window(ctx, cfg(id)); w != (llm.Window{ContextTokens: window, MaxOutputTokens: defaultNumPredict}) {
			t.Errorf("Window(%s) = %+v", id, w)
		}
	}

	targets := []ai.MockGenerationTarget{{ID: "T1", Method: "GET", Path: "/users/{id}"}}
	for _, id := range []string{"qwen2.5:0.5b", "qwen3:0.6b"} {
		t.Run("gera com "+id, func(t *testing.T) {
			req := llm.GenerateRequest{
				Model:   id,
				System:  mockgen.SystemPrompt(),
				Context: "<collection_context>\nT1: GET /users/{id} returns {\"id\": number, \"name\": string}.\n</collection_context>",
				Prompt:  mockgen.UserPrompt("en", "Create one mock for T1 that returns the user with the id from the path."),
				Schema:  mockgen.OutputSchema(targets),
				// Teto curto: só CPU. A geração real pede defaultNumPredict.
				MaxTokens: 3072,
			}
			var p progressLog
			start := time.Now()
			res, err := c.Generate(ctx, cfg(id), req, p.record)
			dur := time.Since(start)
			counts := map[string]int{}
			last := map[string]int{}
			for _, x := range p.list() {
				counts[x.Stage]++
				last[x.Stage] = x.Chars
			}
			t.Logf("%s: %v, etapas %s, eventos %v, chars %v, uso %+v, err %v", id, dur, p.stages(), counts, last, res.Usage, err)
			if err != nil {
				t.Fatalf("Generate = %v (%s)", err, llm.KindOf(err))
			}
			if res.Model != id || res.Usage.InputTokens == 0 || res.Usage.OutputTokens == 0 {
				t.Errorf("resultado = %+v", res)
			}
			out, err := mockgen.Validate(ctx, res.Text, targets, nil)
			if err != nil {
				t.Fatalf("Validate = %v; texto %q", err, res.Text)
			}
			t.Logf("%s: %d mocks, avisos %q", id, len(out.Mocks), out.Warnings)
			if !strings.HasPrefix(p.stages(), "sending,waiting,") {
				t.Errorf("etapas = %s", p.stages())
			}
		})
	}

	// Com num_predict 8192, um pedido pequeno deve cair no degrau num_ctx 16384.
	t.Run("gera com o teto padrão", func(t *testing.T) {
		req := llm.GenerateRequest{
			Model:   "qwen2.5:0.5b",
			System:  mockgen.SystemPrompt(),
			Context: "<collection_context>\nT1: GET /users/{id} returns {\"id\": number, \"name\": string}.\n</collection_context>",
			Prompt:  mockgen.UserPrompt("en", "Create one mock for T1."),
			Schema:  mockgen.OutputSchema(targets),
		}
		start := time.Now()
		res, err := c.Generate(ctx, cfg("qwen2.5:0.5b"), req, nil)
		t.Logf("teto padrão: %v, uso %+v, err %v", time.Since(start), res.Usage, err)
		if err != nil {
			t.Fatalf("Generate = %v (%s)", err, llm.KindOf(err))
		}
		if !strings.Contains(log.String(), "num_ctx=16384 num_predict=8192") {
			t.Errorf("o pedido pequeno com o teto padrão não pediu o degrau de 16384: %s", log.String())
		}
	})

	t.Run("modelo inexistente", func(t *testing.T) {
		_, err := c.Generate(ctx, cfg("nao-existe:1b"), sampleGenerateRequest("nao-existe:1b"), nil)
		if llm.KindOf(err) != ai.AIErrorModel || !strings.Contains(err.Error(), "ollama pull nao-existe:1b") {
			t.Errorf("err = %v (%s)", err, llm.KindOf(err))
		}
	})

	t.Run("contexto maior que a janela, antes de mandar", func(t *testing.T) {
		req := sampleGenerateRequest("qwen2.5:0.5b")
		req.Context = "<collection_context>\n" + strings.Repeat("GET /items/{id} returns an item. ", 6000) + "\n</collection_context>"
		start := time.Now()
		_, err := c.Generate(ctx, cfg("qwen2.5:0.5b"), req, nil)
		t.Logf("recusa antes de mandar: %v, %v", time.Since(start), err)
		if llm.KindOf(err) != ai.AIErrorContext {
			t.Errorf("err = %v (%s)", err, llm.KindOf(err))
		}
	})

	// O 400 do próprio servidor (a rede de segurança da estimativa): uma
	// janela pequena de propósito, mandada direto, e a mensagem real passa
	// pela classificação do cliente.
	t.Run("contexto maior que a janela, pelo servidor", func(t *testing.T) {
		body, _ := json.Marshal(chatRequest{
			Model: "qwen2.5:0.5b", Stream: true, Format: json.RawMessage(`{"type":"object"}`),
			Messages: []chatMessage{{Role: "user", Content: strings.Repeat("palavra inventada ", 2000)}},
			Options:  chatOptions{NumCtx: 1024, NumPredict: 16},
		})
		u, _ := aihttp.LocalURL(addr, "/api/chat")
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
		start := time.Now()
		resp, err := c.http.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			t.Fatalf("o servidor aceitou um prompt maior que a janela (truncate: false)")
		}
		e := aihttp.ReadError(resp)
		got := c.byStatus(e, addr, "qwen2.5:0.5b", 1024)
		t.Logf("servidor: %v, status %d, mensagem %q → %s: %v", time.Since(start), e.Status, e.Message, got.Kind, got)
		if got.Kind != ai.AIErrorContext || !strings.Contains(got.Error(), "janela de 1024 tokens") {
			t.Errorf("classificado como %s: %v", got.Kind, got)
		}
	})

	for _, line := range strings.Split(log.String(), "\n") {
		if strings.Contains(line, "num_ctx") {
			t.Log(line)
		}
	}
	l = c.Models(ctx, cfg(""))
	for _, m := range l.Models {
		t.Logf("depois: %s carregado=%v", m.ID, m.Loaded)
	}
}
