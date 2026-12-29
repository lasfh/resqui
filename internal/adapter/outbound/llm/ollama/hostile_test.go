package ollama

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/llm/aihttp"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
)

// Um servidor na porta do Ollama pode dizer qualquer janela. A janela vira
// num_ctx, e num_ctx vira memória reservada no Ollama de verdade (~112 KiB
// por token num modelo de 0,6B, medido): um número absurdo não pode virar um
// pedido de dezenas de GiB, nem estourar a conta.
func TestAbsurdWindowDoesNotAllocateTooMuchMemory(t *testing.T) {
	clearEnv(t)
	cases := []struct {
		name      string
		window    string
		ctx       int
		reject    bool
		windowOut string // o que Window diz da janela
	}{
		{"zero", "0", 16384, false, "0"},
		{"negativa", "-5", 16384, false, "0"},
		{"um trilhão", "1000000000000", 16384, false, "0"},
		{"no teto aceito", fmt.Sprint(1 << 24), 16384, false, fmt.Sprint(1 << 24)},
		{"pequena demais", "100", 0, true, "100"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeServer(t)
			f.route("GET /api/tags", fixedJSON(http.StatusOK, `{"models":[{"name":"absurdo:1b","details":{"context_length":`+tc.window+`},"capabilities":["completion"]}]}`))
			f.route("POST /api/show", fixedJSON(http.StatusOK, `{"capabilities":["completion"],"model_info":{"general.architecture":"x","x.context_length":`+tc.window+`}}`))
			f.route("POST /api/chat", ndjsonHandler(plainResponse("absurdo:1b"), 0))
			c := newTestClient(&logBuffer{})
			cfg := configFor(f, "absurdo:1b")
			if w := c.Window(context.Background(), cfg); fmt.Sprint(w.ContextTokens) != tc.windowOut {
				t.Errorf("Window = %+v", w)
			}
			_, err := c.Generate(context.Background(), cfg, sampleGenerateRequest("absurdo:1b"), nil)
			if tc.reject {
				if llm.KindOf(err) != ai.AIErrorContext || len(f.seen("/api/chat")) != 0 {
					t.Errorf("err = %v (%s)", err, llm.KindOf(err))
				}
				return
			}
			if err != nil {
				t.Fatalf("Generate = %v", err)
			}
			v := f.seen("/api/chat")
			if len(v) != 1 {
				t.Fatalf("%d pedidos ao chat", len(v))
			}
			if got := fmt.Sprint(v[0].body["options"]); got != fmt.Sprintf("map[num_ctx:%d num_predict:%d]", tc.ctx, defaultNumPredict) {
				t.Errorf("options = %s", got)
			}
		})
	}

	// Um item fora da forma (janela maior que int64) é pulado, e não derruba
	// a lista: os outros modelos continuam listados e gerando.
	f := newFakeServer(t)
	f.route("GET /api/tags", fixedJSON(http.StatusOK, `{"models":[{"name":"absurdo:1b","details":{"context_length":99999999999999999999999},"capabilities":["completion"]},`+qwen3+`]}`))
	f.route("POST /api/chat", ndjsonHandler(plainResponse("qwen3:0.6b"), 0))
	c := newTestClient(&logBuffer{})
	if l := c.Models(context.Background(), configFor(f, "")); !l.Live || len(l.Models) != 1 || l.Models[0].ID != "qwen3:0.6b" {
		t.Errorf("Models com um item fora da forma = %+v", l)
	}
	if _, err := c.Generate(context.Background(), configFor(f, "qwen3:0.6b"), sampleGenerateRequest("qwen3:0.6b"), nil); err != nil {
		t.Errorf("Generate com um item fora da forma na lista = %v", err)
	}
	if _, err := c.Generate(context.Background(), configFor(f, "absurdo:1b"), sampleGenerateRequest("absurdo:1b"), nil); llm.KindOf(err) != ai.AIErrorModel {
		t.Errorf("Generate do item fora da forma = %v (%s)", err, llm.KindOf(err))
	}

	// O contexto inteiro (200 KiB) com uma janela desconhecida: o num_ctx sai
	// da estimativa, num degrau, e não de um número de fora.
	p, err := buildPlan(llm.GenerateRequest{System: strings.Repeat("x", 200<<10)}, validWindow(1_000_000_000_000))
	if err != nil || p.numCtx != 131072 || p.numPredict != defaultNumPredict {
		t.Errorf("contexto cheio, janela absurda: %+v, %v", p, err)
	}
}

// O raciocínio também tem teto: 50 MiB de message.thinking não viram 50 MiB
// na memória — a leitura para no teto do texto, com erro.
func TestHugeThinkingIsCapped(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	piece := chunkLine("qwen3:0.6b", "", strings.Repeat("pensa ", 150<<10))
	lines := make([]string, 0, 60)
	for range 60 { // ~54 MiB
		lines = append(lines, piece)
	}
	f.route("POST /api/chat", ndjsonHandler(lines, 0))
	c := newTestClient(&logBuffer{})
	var p progressLog
	_, err := c.Generate(context.Background(), configFor(f, "qwen3:0.6b"), sampleGenerateRequest("qwen3:0.6b"), p.record)
	if llm.KindOf(err) != ai.AIErrorUpstream || !errors.Is(err, aihttp.ErrTooLarge) {
		t.Errorf("err = %v (%s)", err, llm.KindOf(err))
	}
	for _, x := range p.list() {
		if x.Stage == ai.MockGenerationThinking && x.Chars > 9<<20 {
			t.Errorf("contagem passou do teto: %d", x.Chars)
		}
	}
}

// Só as rotas da API nativa que o cliente usa são chamadas, sempre sem query
// e sem o id do modelo no caminho (um id com barra, como os do Hugging Face,
// viraria outro caminho), e nunca com Authorization nem Origin.
func TestOnlyKnownRoutesWithoutIDInPath(t *testing.T) {
	clearEnv(t)
	const id = "hf.co/Org/Repo-GGUF:Q4_K_M"
	f := newFakeServer(t)
	f.route("GET /api/tags", fixedJSON(http.StatusOK, `{"models":[{"name":"`+id+`","size":1}]}`))
	f.route("POST /api/show", fixedJSON(http.StatusOK, `{"capabilities":["completion"],"model_info":{"general.architecture":"llama","llama.context_length":8192}}`))
	f.route("POST /api/chat", ndjsonHandler(plainResponse(id), 0))
	c := newTestClient(&logBuffer{})
	cfg := configFor(f, id)
	ctx := context.Background()
	if err := c.Test(ctx, cfg); err != nil {
		t.Fatalf("Test = %v", err)
	}
	if l := c.Models(ctx, cfg); !l.Live || len(l.Models) != 1 || l.Models[0].ContextLength != 8192 {
		t.Errorf("Models = %+v", l)
	}
	_ = c.Window(ctx, cfg)
	if _, err := c.Generate(ctx, cfg, sampleGenerateRequest(id), nil); err != nil {
		t.Fatalf("Generate = %v", err)
	}
	allowed := map[string]bool{"GET /api/version": true, "GET /api/tags": true, "POST /api/show": true, "GET /api/ps": true, "POST /api/chat": true}
	for _, p := range f.seen("") {
		if !allowed[p.method+" "+p.path] || p.query != "" || strings.Contains(p.path, "Repo") {
			t.Errorf("rota fora da lista: %s %s?%s", p.method, p.path, p.query)
		}
		if p.header.Get("Authorization") != "" || p.header.Get("Origin") != "" || p.header.Get("Cookie") != "" {
			t.Errorf("%s %s levou %v", p.method, p.path, p.header)
		}
		if p.path == "/api/show" && p.body["model"] != id {
			t.Errorf("o id não foi no corpo do /api/show: %s", p.raw)
		}
	}
}
