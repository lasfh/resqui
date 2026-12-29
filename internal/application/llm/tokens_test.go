package llm

import (
	"math"
	"testing"

	"github.com/lasfh/resqui/internal/domain/ai"
)

func TestEstimateTokens(t *testing.T) {
	cases := []struct{ bytes, conservative, optimistic int }{
		{-1, 0, 0},
		{0, 0, 0},
		{1, 1, 1},
		{3, 1, 1},
		{4, 2, 1},
		{9, 3, 2},
		{10, 4, 3},
		{11358, 3786, 2524},
		{10542, 3514, 2343},
		{210 << 10, 71680, 47787},
	}
	for _, c := range cases {
		con, opt := EstimateTokens(c.bytes)
		if con != c.conservative || opt != c.optimistic {
			t.Errorf("EstimateTokens(%d) = %d, %d; quer %d, %d", c.bytes, con, opt, c.conservative, c.optimistic)
		}
		if con < opt {
			t.Errorf("EstimateTokens(%d): a conservadora ficou abaixo da otimista", c.bytes)
		}
	}
	for b := 1; b <= 10000; b++ {
		con, opt := EstimateTokens(b)
		if con != (b+2)/3 || opt != (b*2+8)/9 {
			t.Fatalf("EstimateTokens(%d) = %d, %d", b, con, opt)
		}
	}
	// Perto de math.MaxInt não deve haver overflow.
	for _, b := range []int{math.MaxInt, math.MaxInt - 1, math.MaxInt / 2, math.MaxInt/2 + 1} {
		con, opt := EstimateTokens(b)
		if con <= 0 || opt <= 0 || con < opt || con > b/2 {
			t.Errorf("EstimateTokens(%d) = %d, %d: estourou", b, con, opt)
		}
	}
}

func TestRequestBytes(t *testing.T) {
	req := GenerateRequest{System: "abc", Context: "de", Prompt: "f", Schema: []byte(`{"type":"object"}`),
		Turns: []Turn{{Prompt: "gh", Output: "ijk"}}}
	if n := RequestBytes(req); n != 11 {
		t.Errorf("RequestBytes = %d", n)
	}
}

func TestFitInWindow(t *testing.T) {
	cases := []struct {
		name                     string
		conservative, optimistic int
		window                   Window
		want                     string
	}{
		{"janela desconhecida", 100000, 70000, Window{}, ai.MockGenerationFitUnknown},
		{"folga", 5000, 3400, Window{ContextTokens: 32768}, ai.MockGenerationFitOK},
		{"apertado: a resposta reservada passa", 5000, 3400, Window{ContextTokens: 16384}, ai.MockGenerationFitTight},
		{"não cabe nem a otimista com a saída mínima", 9000, 6200, Window{ContextTokens: 8192}, ai.MockGenerationFitTooBig},
		{"a otimista cabe por pouco", 8000, 6144, Window{ContextTokens: 8192}, ai.MockGenerationFitTight},
		{"teto de saída do modelo menor que o reservado", 5000, 3400, Window{ContextTokens: 16384, MaxOutputTokens: 4096}, ai.MockGenerationFitOK},
		{"nuvem com janela enorme", 71680, 47787, Window{ContextTokens: 1000000, MaxOutputTokens: 128000}, ai.MockGenerationFitOK},
	}
	for _, c := range cases {
		if got := Fit(c.conservative, c.optimistic, c.window); got != c.want {
			t.Errorf("%s: Fit = %s, quer %s", c.name, got, c.want)
		}
	}
}
