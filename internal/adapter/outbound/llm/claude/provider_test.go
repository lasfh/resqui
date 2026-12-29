package claude

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
)

// Testes do adaptador para llm.Provider. O destino é sempre o servidor falso
// (TestBaseURL), e o ambiente, o do mapa.

func TestAdapterReportsEndpointAndCredential(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	cfg := ai.DefaultAIProviderSettings(ai.AIProviderAnthropic)
	// Com a base de teste, a tela vê o servidor de teste e o aviso.
	p := newTestClient(f, "", &logBuffer{}).AsProvider()
	if e := p.Endpoint(cfg); e.URL != f.URL || !e.Test || e.Destination != ai.AIDestinationInternet {
		t.Errorf("destino de teste = %+v", e)
	}
	// Sem ela, a API de produção, pela internet; a BaseURL de cfg não conta.
	prod := New(Config{Getenv: mapEnv(map[string]string{"ANTHROPIC_API_KEY": "chave-do-ambiente-1"})}).AsProvider()
	cfg.BaseURL = "http://127.0.0.1:9"
	if e := prod.Endpoint(cfg); e != (llm.Endpoint{URL: "api.anthropic.com", Destination: ai.AIDestinationInternet}) {
		t.Errorf("destino de produção = %+v", e)
	}
	// A variável de onde veio a credencial vai junto, sem o valor.
	if c := prod.Credential(context.Background(), cfg); c.Source != ai.AICredentialEnvAPIKey || c.Variable != "ANTHROPIC_API_KEY" || strings.Contains(c.Hint+c.Detail, "chave-do-ambiente") {
		t.Errorf("credencial = %+v", c)
	}
	token := New(Config{Getenv: mapEnv(map[string]string{"ANTHROPIC_AUTH_TOKEN": "token-do-ambiente-1"})}).AsProvider()
	if c := token.Credential(context.Background(), cfg); c.Source != ai.AICredentialEnvAuthToken || c.Variable != "ANTHROPIC_AUTH_TOKEN" {
		t.Errorf("credencial do token = %+v", c)
	}
	if got := prod.Secrets(context.Background()); !slices.Equal(got, []string{"chave-do-ambiente-1"}) {
		t.Errorf("segredos = %q", got)
	}
	if len(f.seen("/v1/models"))+len(f.seen("/v1/messages")) != 0 {
		t.Error("o destino e a credencial chamaram a Anthropic")
	}
}

// A janela vem da lista viva guardada, sem chamar a Anthropic: antes de
// listar é desconhecida; depois do clique em listar, é a do modelo.
func TestAdapterWindowWithoutNetwork(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	p := newTestClient(f, testKey, &logBuffer{}).AsProvider()
	cfg := ai.DefaultAIProviderSettings(ai.AIProviderAnthropic)
	ctx := context.Background()
	if w := p.Window(ctx, cfg); w != (llm.Window{}) {
		t.Errorf("janela antes de listar = %+v", w)
	}
	if n := len(f.seen("/v1/models")); n != 0 {
		t.Fatalf("a janela chamou a Anthropic %d vezes", n)
	}
	if l := p.Models(ctx, cfg); !l.Live {
		t.Fatalf("lista = %+v", l)
	}
	if w := p.Window(ctx, cfg); w != (llm.Window{ContextTokens: 1000000, MaxOutputTokens: 128000}) {
		t.Errorf("janela depois de listar = %+v", w)
	}
	cfg.Model = "claude-que-nao-esta-na-lista"
	if w := p.Window(ctx, cfg); w != (llm.Window{}) {
		t.Errorf("janela de modelo fora da lista = %+v", w)
	}
	if n := len(f.seen("/v1/models")); n != 1 {
		t.Errorf("pedidos de lista = %d, quer só o do clique", n)
	}
}

// O esquema deve seguir exatamente a ordem das chaves enviada (json.RawMessage).
func TestAdapterPreservesSchemaKeyOrder(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	f.message = sseStream(goodResponse("claude-opus-5-5"), 0)
	p := newTestClient(f, testKey, &logBuffer{}).AsProvider()
	req := sampleGenRequest()
	req.Schema = json.RawMessage(`{"type":"object","properties":{"target":{"type":"string"},"code":{"type":"string"}},"required":["target","code"],"additionalProperties":false}`)
	res, err := p.Generate(context.Background(), ai.DefaultAIProviderSettings(ai.AIProviderAnthropic), req, nil)
	if err != nil || res.Text != sampleOutputJSON {
		t.Fatalf("Generate = %+v, %v", res, err)
	}
	seen := f.seen("/v1/messages")
	if len(seen) != 1 {
		t.Fatalf("pedidos = %d", len(seen))
	}
	raw := seen[0].raw
	target, code := strings.Index(raw, `"target"`), strings.Index(raw, `"code"`)
	if target < 0 || code < 0 || target > code {
		t.Errorf("o esquema não foi na ordem: %s", raw)
	}
	if !strings.Contains(raw, `"max_tokens":64000`) {
		t.Errorf("MaxTokens 0 não virou o padrão da Anthropic: %s", raw)
	}
}
