package lmstudio

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

func TestModelsReturnsOnlyChatModels(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	c, log := f.client(t, "")
	for _, known := range []bool{false, true} {
		var l ai.AIModelList
		if known {
			l = c.KnownModels(context.Background(), f.testCfg)
		} else {
			l = c.Models(context.Background(), f.testCfg)
		}
		if !l.Live || l.Detail != "" || l.Provider != ai.AIProviderLMStudio {
			t.Fatalf("lista = %+v", l)
		}
		want := []ai.AIModel{
			{ID: "google/gemma-4-e2b", Name: "Gemma 4 E2B", Detail: "2B · 4bit", ContextLength: 131072},
			{ID: "qwen/qwen3.8-27b", Name: "Qwen3.8 27B", Detail: "27B · 4bit", ContextLength: 262144},
			{ID: "mistralai/devstral-small-2-2512", Name: "Devstral Small 2", Detail: "24B · 4bit", ContextLength: 393216},
		}
		if fmt.Sprint(l.Models) != fmt.Sprint(want) {
			t.Errorf("modelos = %+v", l.Models)
		}
	}
	seen := f.seen("/api/v1/models")
	if len(seen) != 2 || seen[0].method != http.MethodGet || seen[0].query != "" || seen[0].header.Get("Authorization") != "" {
		t.Errorf("pedidos = %+v", seen)
	}
	assertNoSecret(t, "", log.String())
}

func TestLoadedInstanceShowsItsWindow(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	f.use(respondJSON(http.StatusOK, measuredList(16384)), nil)
	c, _ := f.client(t, testToken)
	l := c.Models(context.Background(), f.testCfg)
	if !l.Live || len(l.Models) != 3 || !l.Models[0].Loaded || l.Models[0].ContextLength != 16384 || l.Models[1].Loaded {
		t.Fatalf("lista = %+v", l)
	}
	// Com token salvo, ele vai no header (a autenticação pode estar ligada).
	if got := f.seen("/api/v1/models")[0].header.Get("Authorization"); got != "Bearer "+testToken {
		t.Errorf("Authorization = %q", got)
	}
}

func TestEmptyListRemainsLive(t *testing.T) {
	// O servidor respondeu, só não há modelo de conversa: a tela diz "nenhum
	// modelo" e ensina a baixar um, em vez de "não respondeu".
	clearEnv(t)
	f := newFakeServer(t)
	f.use(respondJSON(http.StatusOK, `{"models":[{"type":"embedding","key":"text-embedding-nomic-embed-text-v1.5"}]}`), nil)
	c, _ := f.client(t, "")
	l := c.Models(context.Background(), f.testCfg)
	if !l.Live || l.Models == nil || len(l.Models) != 0 || l.Detail != "" {
		t.Errorf("lista = %#v", l)
	}
	if err := c.Test(context.Background(), ai.AIProviderSettings{Provider: ai.AIProviderLMStudio, BaseURL: f.URL}); err != nil {
		t.Errorf("Test sem modelo escolhido = %v", err)
	}
}

func TestUnreachableServerSuggestsHowToStart(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	c, _ := f.client(t, "")
	cfg := f.testCfg
	f.Close() // a porta fica sem ninguém: conexão recusada, como o LM Studio fechado
	l := c.Models(i18n.WithLocale(context.Background(), i18n.En), cfg)
	if l.Live || l.Models == nil || len(l.Models) != 0 || l.Provider != ai.AIProviderLMStudio ||
		!strings.Contains(l.Detail, "lms server start") || !strings.Contains(l.Detail, cfg.BaseURL) || !strings.HasPrefix(l.Detail, "LM Studio did not answer") {
		t.Errorf("lista = %#v", l)
	}
	err := c.Test(context.Background(), cfg)
	if llm.KindOf(err) != ai.AIErrorNetwork || !strings.Contains(err.Error(), "abra o aplicativo e ligue o servidor local") {
		t.Errorf("Test = %v", err)
	}
	_, err = c.Generate(context.Background(), cfg, sampleRequest(), nil)
	if llm.KindOf(err) != ai.AIErrorNetwork {
		t.Errorf("Generate = %v", err)
	}
	if w := c.Window(context.Background(), cfg); w != (llm.Window{}) {
		t.Errorf("Window = %+v", w)
	}
}

func TestLegacyLMStudioAsksForNewerVersion(t *testing.T) {
	clearEnv(t)
	cases := map[string]http.HandlerFunc{
		// O LM Studio de antes do 0.4.0 responde 200 com o erro (medido).
		"rota desconhecida com 200": respondJSON(http.StatusOK, `{"error":"Unexpected endpoint or method. (GET /api/v1/models)"}`),
		"outro programa com 404":    http.NotFound,
		"JSON sem models":           respondJSON(http.StatusOK, `{"data":[{"id":"google/gemma-4-e2b"}]}`),
		"não é JSON":                respondJSON(http.StatusOK, `<html>oi</html>`),
		"models não é lista":        respondJSON(http.StatusOK, `{"models":{"a":1}}`),
	}
	for name, h := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFakeServer(t)
			f.use(h, nil)
			c, _ := f.client(t, "")
			l := c.Models(context.Background(), f.testCfg)
			if l.Live || !strings.Contains(l.Detail, "LM Studio 0.4.0 ou mais novo") {
				t.Errorf("lista = %+v", l)
			}
			if err := c.Test(context.Background(), f.testCfg); llm.KindOf(err) != ai.AIErrorUpstream || !strings.Contains(err.Error(), "0.4.0") {
				t.Errorf("Test = %v", err)
			}
		})
	}
}

func TestHostileModelList(t *testing.T) {
	clearEnv(t)
	t.Run("cem mil modelos", func(t *testing.T) {
		var b strings.Builder
		b.WriteString(`{"models":[`)
		for i := range 100_000 {
			if i > 0 {
				b.WriteByte(',')
			}
			fmt.Fprintf(&b, `{"type":"llm","key":"m/modelo-%d","display_name":"Modelo %d"}`, i, i)
		}
		b.WriteString(`]}`)
		f := newFakeServer(t)
		f.use(respondJSON(http.StatusOK, b.String()), nil)
		c, _ := f.client(t, "")
		start := time.Now()
		l := c.Models(context.Background(), f.testCfg)
		if !l.Live || len(l.Models) != maxModels || time.Since(start) > 3*time.Second {
			t.Errorf("lista com %d modelos em %s", len(l.Models), time.Since(start))
		}
	})
	t.Run("corpo sem fim", func(t *testing.T) {
		// Um corpo que não termina nunca: o teto de bytes para a leitura.
		f := newFakeServer(t)
		f.use(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"models":[{"type":"llm","key":"a/b","display_name":"`))
			chunk := []byte(strings.Repeat("x", 64<<10))
			for range (maxListBytes >> 16) + 4 {
				if _, err := w.Write(chunk); err != nil {
					return
				}
			}
		}, nil)
		c, _ := f.client(t, "")
		if l := c.Models(context.Background(), f.testCfg); l.Live {
			t.Errorf("lista = %d modelos", len(l.Models))
		}
	})
	t.Run("nomes e ids hostis", func(t *testing.T) {
		f := newFakeServer(t)
		f.use(respondJSON(http.StatusOK, `{"models":[`+
			`{"type":"llm","key":"bom/modelo","display_name":"Nome‮ com\u0007 controle\nE quebra","params_string":"7B​","quantization":"Q4_K_M","max_context_length":99999999999},`+
			`{"type":"llm","key":"ruim\u0000id","display_name":"x"},`+
			`{"type":"llm","key":"../../etc/passwd","display_name":"x"},`+
			`{"type":"llm","key":"com espaço","display_name":"x"},`+
			`{"type":"llm","key":"bom/modelo","display_name":"repetido"},`+
			`{"type":"llm","key":"`+strings.Repeat("a", 300)+`"},`+
			`{"type":"llm","key":42},`+
			`"não é objeto",`+
			`{"type":"llm","key":"sem-nome","display_name":"`+strings.Repeat("ç", 500)+`","loaded_instances":[{"config":{"context_length":-5}}]}`+
			`]}`), nil)
		c, _ := f.client(t, "")
		l := c.Models(context.Background(), f.testCfg)
		if !l.Live || len(l.Models) != 2 {
			t.Fatalf("lista = %+v", l)
		}
		m := l.Models[0]
		if m.ID != "bom/modelo" || m.Name != "Nome com controle E quebra" || m.Detail != "7B · Q4_K_M" || m.ContextLength != 0 {
			t.Errorf("modelo = %+v", m)
		}
		if n := l.Models[1]; n.ID != "sem-nome" || len([]rune(n.Name)) > 101 || !n.Loaded || n.ContextLength != 0 {
			t.Errorf("modelo = %+v", n)
		}
	})
}

func TestLMStudioAuthentication(t *testing.T) {
	clearEnv(t)
	// O corpo do erro com a autenticação ligada não foi medido: o falso ecoa
	// o token na mensagem, o pior caso, e nada pode repeti-lo.
	echo := `{"error":{"message":"invalid token ` + testToken + `","type":"invalid_request_error","code":"unauthorized"}}`
	cases := []struct {
		name   string
		status int
		token  string
		kind   string
		substr string
	}{
		{"token recusado", http.StatusUnauthorized, testToken, ai.AIErrorAuth, "recusou o token salvo"},
		{"sem token", http.StatusUnauthorized, "", ai.AIErrorAuth, "pede um token"},
		{"sem permissão", http.StatusForbidden, testToken, ai.AIErrorPermission, "permissão"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeServer(t)
			f.use(respondJSON(tc.status, echo), nil)
			c, log := f.client(t, tc.token)
			err := c.Test(context.Background(), f.testCfg)
			if llm.KindOf(err) != tc.kind || !strings.Contains(err.Error(), tc.substr) {
				t.Errorf("Test = %v (%s)", err, llm.KindOf(err))
			}
			l := c.Models(context.Background(), f.testCfg)
			_, gerr := c.Generate(context.Background(), f.testCfg, sampleRequest(), nil)
			if llm.KindOf(gerr) != tc.kind {
				t.Errorf("Generate = %v", gerr)
			}
			assertNoSecret(t, testToken, append(append(errorTexts(err), errorTexts(gerr)...), l.Detail, log.String())...)
		})
	}
}

func TestTestVerifiesSelectedModel(t *testing.T) {
	clearEnv(t)
	f := newFakeServer(t)
	c, _ := f.client(t, "")
	cases := []struct {
		model, kind, substr string
	}{
		{"google/gemma-4-e2b", "", ""},
		{"", "", ""},
		{"nao-existe/xyz", ai.AIErrorModel, `"nao-existe/xyz" não está no LM Studio em ` + f.URL},
		{"text-embedding-nomic-embed-text-v1.5", ai.AIErrorModel, "não é de conversa (tipo embedding)"},
	}
	for _, tc := range cases {
		cfg := f.testCfg
		cfg.Model = tc.model
		err := c.Test(context.Background(), cfg)
		if tc.kind == "" && err != nil || tc.kind != "" && (llm.KindOf(err) != tc.kind || !strings.Contains(err.Error(), tc.substr)) {
			t.Errorf("%q: Test = %v", tc.model, err)
		}
	}
	if n := len(f.seen("/v1/chat/completions")); n != 0 {
		t.Errorf("o teste gerou %d vezes", n)
	}
}

func TestLoadedModelWindow(t *testing.T) {
	clearEnv(t)
	cases := []struct {
		name   string
		window int
		model  string
		want   llm.Window
	}{
		{"carregado com 16384", 16384, "google/gemma-4-e2b", llm.Window{ContextTokens: 16384, MaxOutputTokens: 16384}},
		{"carregado com 8192", 8192, "google/gemma-4-e2b", llm.Window{ContextTokens: 8192, MaxOutputTokens: 8192}},
		{"carregado com 131072", 131072, "google/gemma-4-e2b", llm.Window{ContextTokens: 131072, MaxOutputTokens: llm.ReservedOutputTokens}},
		{"sem instância", 0, "google/gemma-4-e2b", llm.Window{MaxOutputTokens: outputWithoutWindow}},
		{"outro modelo carregado", 16384, "qwen/qwen3.8-27b", llm.Window{MaxOutputTokens: outputWithoutWindow}},
		{"modelo que não existe", 16384, "nao/existe", llm.Window{}},
		{"sem modelo", 16384, "", llm.Window{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeServer(t)
			f.use(respondJSON(http.StatusOK, measuredList(tc.window)), nil)
			c, _ := f.client(t, "")
			cfg := f.testCfg
			cfg.Model = tc.model
			if w := c.Window(context.Background(), cfg); w != tc.want {
				t.Errorf("Window = %+v", w)
			}
		})
	}
}

func TestSlowListTimesOutQuickly(t *testing.T) {
	clearEnv(t)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })
	c := New(Config{HTTPClient: srv.Client()})
	c.quick = 150 * time.Millisecond
	cfg := ai.AIProviderSettings{Provider: ai.AIProviderLMStudio, Model: "google/gemma-4-e2b", BaseURL: srv.URL}
	start := time.Now()
	l := c.Models(context.Background(), cfg)
	if l.Live || !strings.Contains(l.Detail, "demorou demais") || time.Since(start) > 2*time.Second {
		t.Errorf("lista = %+v em %s", l, time.Since(start))
	}
	if err := c.Test(context.Background(), cfg); llm.KindOf(err) != ai.AIErrorNetwork {
		t.Errorf("Test = %v", err)
	}
}
