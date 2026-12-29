package openai

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// modelListHandler responde GET /v1/models na forma da referência:
// {"object":"list","data":[{id, object, created, owned_by, shutdown_date}]}.
func modelListHandler(items ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"object":"list","data":[`+strings.Join(items, ",")+`]}`)
	}
}

func modelListItem(id, shutdownDate string) string {
	if shutdownDate == "" {
		shutdownDate = "null"
	} else {
		shutdownDate = `"` + shutdownDate + `"`
	}
	return fmt.Sprintf(`{"id":%s,"object":"model","created":1700000000,"owned_by":"system","shutdown_date":%s}`, jsonString(id), shutdownDate)
}

func ids(l ai.AIModelList) []string {
	var out []string
	for _, m := range l.Models {
		out = append(out, m.ID)
	}
	return out
}

// A lista viva é filtrada para os modelos de conversa e raciocínio, com os
// conhecidos primeiro, e guardada para KnownModels (só para a mesma chave).
func TestModelsFilteredAndCached(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	f.models = modelListHandler(
		modelListItem("text-embedding-3-large", ""),
		modelListItem("gpt-6-luna", ""),
		modelListItem("gpt-image-2", ""),
		modelListItem("gpt-realtime-2", ""),
		modelListItem("omni-moderation-latest", ""),
		modelListItem("whisper-1", ""),
		modelListItem("dall-e-3", ""),
		modelListItem("gpt-6.2-sol-2026-11-04", ""),
		modelListItem("gpt-6.3-astra", ""),
		modelListItem("gpt-6.2-sol", ""),
		modelListItem("gpt-6.2-sol", ""),
		modelListItem("o9-mini", ""),
		modelListItem("ft:gpt-6-luna:org-x::abc123", ""),
		modelListItem("gpt-4.5-preview", "2020-01-01"),
		modelListItem("gpt-6‮-invertido", ""),
		modelListItem("gpt-6\nquebra", ""),
		modelListItem(strings.Repeat("g", 300), ""),
		modelListItem("babbage-002", ""),
	)
	var log logBuffer
	c := f.client(&log)
	c.now = func() time.Time { return time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC) }
	ctx := i18n.WithLocale(context.Background(), i18n.En)
	l := c.Models(ctx, testSettings())
	want := []string{"gpt-6.3-astra", "gpt-6.2-sol", "gpt-6-luna", "ft:gpt-6-luna:org-x::abc123", "gpt-6.2-sol-2026-11-04", "o9-mini"}
	if !l.Live || l.Detail != "" || l.Provider != ai.AIProviderOpenAI || !slices.Equal(ids(l), want) {
		t.Fatalf("Models = %+v (%q)", l, ids(l))
	}
	if l.Models[0].Name != "GPT-6.3 Astra" || l.Models[0].ContextLength != 1_050_000 || l.Models[4].ContextLength != 1_050_000 {
		t.Errorf("modelos = %+v", l.Models)
	}
	p := f.seen("/v1/models")[0]
	if p.method != http.MethodGet || p.header.Get("Authorization") != "Bearer "+testAPIKey {
		t.Errorf("pedido = %+v", p)
	}
	// KnownModels devolve a guardada, sem rede.
	if k := c.KnownModels(ctx, testSettings()); !k.Live || !slices.Equal(ids(k), want) {
		t.Errorf("KnownModels = %+v", k)
	}
	if n := len(f.seen("/v1/models")); n != 1 {
		t.Errorf("%d pedidos", n)
	}
	// Com outra chave, a guardada não vale.
	c.cfg.ReadKey = func(context.Context) (string, error) { return "sk-outra-0123456789abcdef", nil }
	if k := c.KnownModels(ctx, testSettings()); k.Live || k.Detail != "" || len(k.Models) != 4 {
		t.Errorf("KnownModels com outra chave = %+v", k)
	}
	// Vencida, também não.
	c.cfg.ReadKey = func(context.Context) (string, error) { return testAPIKey, nil }
	c.now = func() time.Time { return time.Date(2026, 12, 16, 1, 0, 0, 0, time.UTC) }
	if k := c.KnownModels(ctx, testSettings()); k.Live {
		t.Errorf("KnownModels vencida = %+v", k)
	}
}

// Sem chave ou com falha, a fixa, com o motivo no idioma do pedido; o 403
// de api.model.read diz que a chave vale, e Test passa.
func TestModelsWithFailure(t *testing.T) {
	clearEnv(t)
	ctx := i18n.WithLocale(context.Background(), i18n.En)
	t.Run("sem chave", func(t *testing.T) {
		c := New(Config{Getenv: mapEnv(nil)})
		l := c.Models(ctx, testSettings())
		if l.Live || !strings.Contains(l.Detail, "no OpenAI key") || len(l.Models) != 4 {
			t.Errorf("Models = %+v", l)
		}
		if k := c.KnownModels(ctx, testSettings()); k.Live || k.Detail != "" || len(k.Models) != 4 || k.Provider != ai.AIProviderOpenAI {
			t.Errorf("KnownModels = %+v", k)
		}
	})
	cases := []struct {
		name   string
		h      http.HandlerFunc
		detail string
		kind   string // o tipo do erro de Test; "" é sem erro
	}{
		{"403 sem api.model.read", httpErrorHandler(403, `{"error":{"message":"You have insufficient permissions for this operation. Missing scopes: api.model.read.","type":"invalid_request_error","param":null,"code":null}}`),
			"api.model.read", ""},
		{"403 de país", httpErrorHandler(403, `{"error":{"message":"Country, region, or territory not supported","type":"request_forbidden","param":null,"code":"unsupported_country_region_territory"}}`),
			"not allowed", ai.AIErrorPermission},
		{"401", httpErrorHandler(401, `{"error":{"message":"Incorrect API key provided: sk-proj-********cdef.","type":"invalid_request_error","param":null,"code":"invalid_api_key"}}`),
			"rejected the API key", ai.AIErrorAuth},
		{"lista sem nenhum de conversa", modelListHandler(modelListItem("text-embedding-3-small", "")), "no chat model", ""},
		{"lista de 100 mil", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"object":"list","data":[`)
			for i := range 100_000 {
				if i > 0 {
					io.WriteString(w, ",")
				}
				io.WriteString(w, modelListItem(fmt.Sprintf("gpt-6-n%06d", i), ""))
			}
			io.WriteString(w, `]}`)
		}, "size", ai.AIErrorUpstream},
		{"JSON quebrado", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"object":"list","data":[{"id":`)
		}, "", ai.AIErrorUpstream},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeServer(t)
			f.models = tc.h
			var log logBuffer
			c := f.client(&log)
			l := c.Models(ctx, testSettings())
			if l.Live || l.Detail == "" || !strings.Contains(l.Detail, tc.detail) || len(l.Models) != 4 {
				t.Errorf("Models = %+v", l)
			}
			err := c.Test(ctx, testSettings())
			if tc.kind == "" && err != nil && tc.name != "lista sem nenhum de conversa" || tc.kind != "" && llm.KindOf(err) != tc.kind {
				t.Errorf("Test = %v (%s), quer %q", err, llm.KindOf(err), tc.kind)
			}
			assertNoLeak(t, "detalhe e log", l.Detail, log.String())
			if err != nil {
				assertNoLeak(t, "erro", i18n.Localize(err, i18n.En))
			}
		})
	}
}

// Uma lista grande dentro do teto é cortada: no máximo maxModelsListed.
func TestLargeListIsCapped(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	var items []string
	for i := range 5000 {
		items = append(items, modelListItem(fmt.Sprintf("gpt-6-x%04d", i), ""))
	}
	f.models = modelListHandler(items...)
	var log logBuffer
	l := f.client(&log).Models(context.Background(), testSettings())
	if !l.Live || len(l.Models) != maxModelsListed {
		t.Errorf("Live %v, %d modelos", l.Live, len(l.Models))
	}
}

// A janela vem da tabela estática, sem rede; zero para modelos desconhecidos.
func TestWindowFromTable(t *testing.T) {
	clearEnv(t)
	c := New(Config{Getenv: mapEnv(nil)})
	cases := map[string]llm.Window{
		"gpt-6.2-sol":            {ContextTokens: 1_050_000, MaxOutputTokens: 128_000},
		"gpt-6.3-astra":          {ContextTokens: 1_050_000, MaxOutputTokens: 128_000},
		"gpt-6.2-sol-2026-11-04": {ContextTokens: 1_050_000, MaxOutputTokens: 128_000},
		"gpt-5.4-mini":           {ContextTokens: 400_000, MaxOutputTokens: 128_000},
		"chat-latest":            {ContextTokens: 400_000, MaxOutputTokens: 128_000},
		"gpt-9-desconhecido":     {},
		"":                       {},
	}
	for id, want := range cases {
		if w := c.Window(context.Background(), ai.AIProviderSettings{Provider: ai.AIProviderOpenAI, Model: id}); w != want {
			t.Errorf("%q: %+v, quer %+v", id, w, want)
		}
	}
}

// O teste da chave é o GET da lista, e não gasta tokens.
func TestTestUsesModelList(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	f.models = modelListHandler(modelListItem("gpt-6.2-sol", ""))
	var log logBuffer
	if err := f.client(&log).Test(context.Background(), testSettings()); err != nil {
		t.Fatalf("Test: %v", err)
	}
	if n := len(f.seen("/v1/responses")); n != 0 {
		t.Errorf("o teste gerou (%d)", n)
	}
	if n := len(f.seen("/v1/models")); n != 1 {
		t.Errorf("%d listas", n)
	}
}
