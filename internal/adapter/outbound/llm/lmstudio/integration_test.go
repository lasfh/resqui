package lmstudio

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/application/mockgen"
	"github.com/lasfh/resqui/internal/domain/ai"
)

// realTestEnvVar liga o teste contra um LM Studio de verdade nesta
// máquina, com o endereço dele (por exemplo http://127.0.0.1:1234). Sem ela,
// o teste é pulado: go test nunca chama um servidor que ninguém pediu.
const realTestEnvVar = "RESQUI_TESTE_LMSTUDIO"

// realTestModel é o único modelo que o teste usa: o menor dos baixados
// nesta máquina (2B, 4,4 GB), que carrega sozinho no primeiro pedido.
const realTestModel = "google/gemma-4-e2b"

// TestRealLMStudio confere, contra o servidor real, a lista, o teste, a
// janela e uma geração pequena de ponta a ponta com o esquema real de
// mockgen. Só texto inventado vai ao servidor. Não carrega, descarrega nem
// baixa modelo pelo Resqui: a carga é a automática do próprio LM Studio.
//
//	RESQUI_TESTE_LMSTUDIO=http://127.0.0.1:1234 go test ./internal/adapter/outbound/llm/lmstudio -run TestRealLMStudio -v
func TestRealLMStudio(t *testing.T) {
	base := os.Getenv(realTestEnvVar)
	if base == "" {
		t.Skipf("defina %s com o endereço do LM Studio desta máquina para rodar", realTestEnvVar)
	}
	clearEnv(t)
	log := &logBuffer{}
	c := New(Config{Log: slog.New(slog.NewTextHandler(log, nil))})
	cfg := ai.AIProviderSettings{Provider: ai.AIProviderLMStudio, Model: realTestModel, BaseURL: base}
	ctx := context.Background()

	start := time.Now()
	list := c.Models(ctx, cfg)
	t.Logf("Models: %s, live=%v, %d modelos, detalhe=%q", time.Since(start), list.Live, len(list.Models), list.Detail)
	if !list.Live {
		t.Fatalf("a lista não veio: %s", list.Detail)
	}
	found := false
	for _, m := range list.Models {
		t.Logf("  %s (%s) detalhe=%q janela=%d carregado=%v", m.ID, m.Name, m.Detail, m.ContextLength, m.Loaded)
		found = found || m.ID == realTestModel
		if strings.Contains(m.ID, "embed") {
			t.Errorf("modelo de embeddings na lista: %s", m.ID)
		}
	}
	if !found {
		t.Fatalf("%s não está na lista", realTestModel)
	}

	start = time.Now()
	if err := c.Test(ctx, cfg); err != nil {
		t.Fatalf("Test: %v", err)
	}
	t.Logf("Test: %s", time.Since(start))
	missingModel := cfg
	missingModel.Model = "nao-existe/modelo-inventado"
	if err := c.Test(ctx, missingModel); llm.KindOf(err) != ai.AIErrorModel {
		t.Errorf("Test com modelo inventado = %v", err)
	}
	embed := cfg
	embed.Model = "text-embedding-nomic-embed-text-v1.5"
	t.Logf("Test com o de embeddings: %v", c.Test(ctx, embed))
	t.Logf("Window antes: %+v", c.Window(ctx, cfg))

	targets := []ai.MockGenerationTarget{{ID: "T1", Method: "GET", Path: "/tarefas"}}
	req := llm.GenerateRequest{
		Model:  realTestModel,
		System: mockgen.SystemPrompt(),
		Context: "<collection_context>\nTarget T1: GET /tarefas — lista as tarefas de um quadro inventado.\n" +
			"Example response 200: [{\"id\": 1, \"titulo\": \"Comprar pão\", \"feita\": false}]\n</collection_context>",
		Prompt: mockgen.UserPrompt("pt-BR", "Um mock que devolve duas tarefas inventadas."),
		Schema: mockgen.OutputSchema(targets),
	}
	cons, opt := llm.EstimateTokens(llm.RequestBytes(req))
	t.Logf("pedido: %d bytes, estimativa %d (conservadora) / %d (otimista) tokens", llm.RequestBytes(req), cons, opt)

	var pr progressLog
	start = time.Now()
	var firstSeen = map[string]time.Duration{}
	res, err := c.Generate(ctx, cfg, req, func(p llm.Progress) {
		if _, ok := firstSeen[p.Stage]; !ok {
			firstSeen[p.Stage] = time.Since(start)
		}
		pr.record(p)
	})
	t.Logf("Generate: %s; primeira vez de cada etapa: %v; etapas: %v", time.Since(start), firstSeen, pr.stages())
	if err != nil {
		t.Fatalf("Generate: %v (%s); log: %s", err, llm.KindOf(err), log.String())
	}
	thought := 0
	for _, p := range pr.snapshot() {
		if p.Stage == ai.MockGenerationThinking {
			thought = max(thought, p.Chars)
		}
	}
	t.Logf("modelo=%q uso=%+v raciocínio=%d caracteres texto=%d bytes", res.Model, res.Usage, thought, len(res.Text))
	if res.Model != realTestModel || res.Usage.InputTokens == 0 || res.Usage.OutputTokens == 0 {
		t.Errorf("resultado = %+v", res)
	}
	validated, err := mockgen.Validate(ctx, res.Text, targets, nil)
	if err != nil {
		t.Errorf("a saída não passou em mockgen.Validate: %v\n%s", err, res.Text)
	} else {
		t.Logf("mocks=%d avisos=%q", len(validated.Mocks), validated.Warnings)
	}
	t.Logf("Window depois: %+v", c.Window(ctx, cfg))
}
