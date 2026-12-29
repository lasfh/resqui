package lmstudio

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

// A janela da instância vem de fora e vira max_tokens: um número absurdo
// não pode virar um teto negativo, zero (o LM Studio recusa max_tokens 0,
// medido) nem maior que o padrão.
func TestAbsurdInstanceWindow(t *testing.T) {
	clearEnv(t)
	cases := []struct {
		name, window string
		limit        int
		reject       bool
	}{
		{"zero", "0", outputWithoutWindow, false},
		{"negativa", "-8192", outputWithoutWindow, false},
		{"um trilhão", "1000000000000", outputWithoutWindow, false},
		{"maior que o teto aceito", fmt.Sprint(maxWindow + 1), outputWithoutWindow, false},
		{"no teto aceito", fmt.Sprint(maxWindow), llm.ReservedOutputTokens, false},
		{"pequena demais", "100", 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeServer(t)
			list := strings.Replace(measuredList(8192), `"context_length":8192`, `"context_length":`+tc.window, 1)
			f.use(respondJSON(http.StatusOK, list), streamHandler(sseData(measuredStream(nil, "", testResponse, "stop")), 0))
			c, _ := f.client(t, "")
			_, err := c.Generate(context.Background(), f.testCfg, sampleRequest(), nil)
			v := f.seen("/v1/chat/completions")
			if tc.reject {
				if llm.KindOf(err) != ai.AIErrorContext || len(v) != 0 {
					t.Errorf("err = %v (%s), %d pedidos", err, llm.KindOf(err), len(v))
				}
				return
			}
			if err != nil || len(v) != 1 {
				t.Fatalf("Generate = %v, %d pedidos", err, len(v))
			}
			if got := v[0].body["max_tokens"]; got != float64(tc.limit) {
				t.Errorf("max_tokens = %v, quer %d", got, tc.limit)
			}
		})
	}
}

// 50 MiB de raciocínio não viram 50 MiB na memória: o teto do texto vale
// também para o que só é contado.
func TestGiantReasoningCapped(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	chunk := sseChunk(map[string]any{"reasoning_content": strings.Repeat("pensa ", 150<<10)}, "")
	evs := make([]string, 0, 60)
	for range 60 {
		evs = append(evs, chunk)
	}
	f.use(nil, streamHandler(sseData(evs), 0))
	c, _ := f.client(t, "")
	_, err := c.Generate(context.Background(), f.testCfg, sampleRequest(), nil)
	if llm.KindOf(err) != ai.AIErrorUpstream || !errors.Is(err, aihttp.ErrTooLarge) {
		t.Errorf("err = %v (%s)", err, llm.KindOf(err))
	}
}

// Só as duas rotas do LM Studio que o cliente usa, sem query e sem o id do
// modelo no caminho (os ids têm barra).
func TestOnlyAllowedLMStudioRoutes(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	f.use(respondJSON(http.StatusOK, measuredList(16384)), streamHandler(sseData(measuredStream(nil, "", testResponse, "stop")), 0))
	c, _ := f.client(t, "")
	ctx := context.Background()
	_ = c.Test(ctx, f.testCfg)
	_ = c.Models(ctx, f.testCfg)
	_ = c.Window(ctx, f.testCfg)
	if _, err := c.Generate(ctx, f.testCfg, sampleRequest(), nil); err != nil {
		t.Fatalf("Generate = %v", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.requests {
		route := p.method + " " + p.path
		if (route != "GET /api/v1/models" && route != "POST /v1/chat/completions") || p.query != "" || strings.Contains(p.path, "gemma") {
			t.Errorf("rota fora da lista: %s?%s", route, p.query)
		}
		if p.header.Get("Authorization") != "" || p.header.Get("Origin") != "" {
			t.Errorf("%s levou %v", route, p.header)
		}
	}
}
