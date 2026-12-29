package ai

import (
	"slices"
	"strings"
	"testing"
)

func TestProvidersOrderAndKnownOnly(t *testing.T) {
	if got := AIProviders(); !slices.Equal(got, []string{"anthropic", "openai", "gemini", "lmstudio", "ollama"}) {
		t.Fatalf("AIProviders = %v", got)
	}
	// Mudar a lista devolvida não muda a de todos.
	l := AIProviders()
	l[0] = "outro"
	if AIProviders()[0] != AIProviderAnthropic {
		t.Error("a lista de provedores é compartilhada")
	}
	for _, p := range []string{"", "Anthropic", "openai ", "mistral", "claude"} {
		if ValidAIProvider(p) {
			t.Errorf("%q passou como provedor", p)
		}
	}
	local := map[string]bool{"lmstudio": true, "ollama": true}
	for _, p := range AIProviders() {
		if AIProviderIsLocal(p) != local[p] || AIProviderHasEffort(p) == local[p] {
			t.Errorf("%s: local=%v esforço=%v", p, AIProviderIsLocal(p), AIProviderHasEffort(p))
		}
	}
	if AIProviderKeyAllowed(AIProviderOllama) || !AIProviderKeyAllowed(AIProviderLMStudio) ||
		!AIProviderKeyAllowed(AIProviderGemini) || AIProviderKeyRequired(AIProviderLMStudio) ||
		!AIProviderKeyRequired(AIProviderOpenAI) || !AIProviderKeyRequired(AIProviderGemini) {
		t.Error("regras de chave por provedor erradas")
	}
}

func TestDefaultsByProvider(t *testing.T) {
	want := map[string]AIProviderSettings{
		"anthropic": {Provider: "anthropic", Model: "claude-opus-5-5", Effort: "medium"},
		"openai":    {Provider: "openai", Model: "gpt-6.2-sol", Effort: "medium"},
		"gemini":    {Provider: "gemini", Model: "gemini-4-neon", Effort: "medium"},
		"lmstudio":  {Provider: "lmstudio", BaseURL: "http://127.0.0.1:1234"},
		"ollama":    {Provider: "ollama", BaseURL: "http://127.0.0.1:11434"},
	}
	for p, w := range want {
		got := DefaultAIProviderSettings(p)
		if got != w {
			t.Errorf("%s: padrão = %+v", p, got)
		}
		if err := got.Validate(); err != nil {
			t.Errorf("%s: o padrão não passa em Validate: %v", p, err)
		}
	}
	// O padrão da Anthropic é o de antes dos outros provedores.
	if d := DefaultAISettings(); d.Model != want["anthropic"].Model || d.Effort != want["anthropic"].Effort {
		t.Errorf("a Anthropic mudou de padrão: %+v", d)
	}
}

func TestModelIDByProvider(t *testing.T) {
	cases := []struct {
		provider, id string
		valid        bool
	}{
		// A Anthropic fica como estava.
		{"anthropic", "claude-opus-5-5", true},
		{"anthropic", "Claude-Opus", false},
		{"anthropic", "qwen3:0.6b", false},
		{"anthropic", "", false},
		// OpenAI: os da página de modelos e os ajustados (ft:…).
		{"openai", "gpt-6.2-sol", true},
		{"openai", "gpt-5.5", true},
		{"openai", "ft:gpt-6-luna:minha-org::AbC123_x", true},
		{"openai", "", false},
		{"openai", "gpt/5", false},
		{"openai", "gpt 5", false},
		{"openai", strings.Repeat("a", 129), false},
		// LM Studio: os ids medidos nesta máquina.
		{"lmstudio", "", true},
		{"lmstudio", "google/gemma-4-e2b", true},
		{"lmstudio", "google/gemma-4-e2b@4bit", true},
		{"lmstudio", "google/gemma-4-e2b:2", true},
		{"lmstudio", "qwen/qwen3.8-27b", true},
		{"lmstudio", "text-embedding-nomic-embed-text-v1.5", true},
		{"lmstudio", "mistralai/devstral-small-2-2512", true},
		// Ollama: os do contêiner e as formas da documentação.
		{"ollama", "", true},
		{"ollama", "qwen3:0.6b", true},
		{"ollama", "qwen2.5:0.5b", true},
		{"ollama", "gpt-oss:20b", true},
		{"ollama", "gemma4:cloud", true}, // a forma vale; quem recusa a nuvem é o cliente
		{"ollama", "hf.co/org/Repo:Q4_K_M", true},
		{"ollama", "google/gemma@4bit", false},
		// O que parece caminho ou carrega outra coisa não vale em nenhum.
		{"lmstudio", "../etc/passwd", false},
		{"lmstudio", "a/../b", false},
		{"ollama", "org//modelo", false},
		{"ollama", "modelo/", false},
		{"lmstudio", "modelo?x=1", false},
		{"lmstudio", "modelo#x", false},
		{"ollama", "modelo%2f", false},
		{"ollama", "modelo com espaço", false},
		{"lmstudio", "modelo\n", false},
		{"lmstudio", "/modelo", false},
		{"lmstudio", strings.Repeat("a", 201), false},
		{"gemini", "gemini-4-neon", true},
		{"gemini", "gemini-3.8-flash", true},
		{"gemini", "Gemini-4", false},
		{"gemini", "gemini..4", false},
		{"gemini", "gemini/4", false},
		{"gemini", "", false},
		{"mistral", "mistral-large", false},
	}
	for _, c := range cases {
		if got := ValidAIModelIDFor(c.provider, c.id); got != c.valid {
			t.Errorf("%s %q = %v, quer %v", c.provider, c.id, got, c.valid)
		}
	}
}

// Cobre formas que url.Parse aceita mas não são loopback estrito.
func TestLocalBaseOnlyThisMachine(t *testing.T) {
	cases := []struct {
		raw, want string // want "" e erro esperado quando ok é falso
		ok        bool
	}{
		{"", "", true},
		{"   ", "", true},
		{"http://127.0.0.1:11434", "http://127.0.0.1:11434", true},
		{"http://127.0.0.1:1234/", "http://127.0.0.1:1234", true},
		{"  https://localhost:8443  ", "https://localhost:8443", true},
		{"HTTP://LOCALHOST:1234", "http://localhost:1234", true},
		{"http://[::1]:11434", "http://[::1]:11434", true},
		{"http://[::1]:1", "http://[::1]:1", true},
		{"http://127.0.0.1:65535", "http://127.0.0.1:65535", true},

		{"http://127.0.0.1", "", false},       // sem porta
		{"http://127.0.0.1:", "", false},      // porta vazia
		{"http://127.0.0.1:0", "", false},     // url.Parse aceita
		{"http://127.0.0.1:65536", "", false}, // idem
		{"http://127.0.0.1:99999", "", false}, // idem
		{"http://127.0.0.1:01234", "", false}, // zero à esquerda
		{"http://127.0.0.1:+80", "", false},   // url.Parse recusa
		{"http://127.1:1234", "", false},      // parece loopback
		{"http://0x7f.0.0.1:1234", "", false}, // idem
		{"http://2130706433:1234", "", false}, // idem
		{"http://127.0.0.2:1234", "", false},  // outro loopback
		{"http://localhost.:1234", "", false}, // ponto no fim
		{"http://[::ffff:127.0.0.1]:1234", "", false},
		{"http://[::1%25lo0]:1234", "", false}, // zona
		{"http://[fe80::1%25en0]:1234", "", false},
		{"http://0.0.0.0:11434", "", false},
		{"http://192.168.0.10:11434", "", false},
		{"http://meu-pc.local:1234", "", false},
		{"http://127.0.0.1:1234@evil.example", "", false}, // o host é evil.example
		{"http://evil.example#@127.0.0.1", "", false},     // idem
		{"http://usuario:senha@127.0.0.1:1234", "", false},
		{"http://usuario@127.0.0.1:1234", "", false},
		{"http://127.0.0.1:1234/v1", "", false},
		{"http://127.0.0.1:1234/api/", "", false},
		{"http://127.0.0.1:1234?x=1", "", false},
		{"http://127.0.0.1:1234/?", "", false},
		{"http://127.0.0.1:1234#f", "", false},
		{"http://%31%32%37.0.0.1:1234", "", false},
		{"http://127.0.0.1:1234\n", "http://127.0.0.1:1234", true}, // o espaço em volta sai
		{"http://127.0.0.1\n:1234", "", false},
		{"127.0.0.1:11434", "", false}, // sem esquema
		{"//127.0.0.1:11434", "", false},
		{"ftp://127.0.0.1:21", "", false},
		{"file:///tmp/x", "", false},
		{"http:127.0.0.1:1234", "", false}, // opaque
		{"http://localhost:1234/" + strings.Repeat("a", 200), "", false},
	}
	for _, c := range cases {
		got, err := NormalizeAILocalBaseURL(c.raw)
		if (err == nil) != c.ok || got != c.want {
			t.Errorf("%q = %q, %v; quer %q (ok=%v)", c.raw, got, err, c.want, c.ok)
		}
		if err != nil && strings.Contains(err.Error(), "senha@") {
			t.Errorf("%q: a recusa repete o valor: %v", c.raw, err)
		}
	}
}

func TestProviderSettingsValidate(t *testing.T) {
	cases := []struct {
		name  string
		cfg   AIProviderSettings
		valid bool
	}{
		{"anthropic", AIProviderSettings{Provider: "anthropic", Model: "claude-sonnet-5-5", Effort: "high"}, true},
		{"anthropic com esforço fora da lista", AIProviderSettings{Provider: "anthropic", Model: "claude-sonnet-5-5", Effort: "max"}, false},
		{"anthropic com endereço", AIProviderSettings{Provider: "anthropic", Model: "claude-sonnet-5-5", Effort: "high", BaseURL: "http://127.0.0.1:1"}, false},
		{"openai", AIProviderSettings{Provider: "openai", Model: "gpt-6.3-astra", Effort: "low"}, true},
		{"openai sem modelo", AIProviderSettings{Provider: "openai", Effort: "low"}, false},
		{"lmstudio sem modelo", AIProviderSettings{Provider: "lmstudio", BaseURL: "http://127.0.0.1:1234"}, true},
		{"lmstudio com modelo", AIProviderSettings{Provider: "lmstudio", Model: "google/gemma-4-e2b", BaseURL: "http://localhost:1234"}, true},
		{"lmstudio com esforço", AIProviderSettings{Provider: "lmstudio", Effort: "high", BaseURL: "http://127.0.0.1:1234"}, false},
		{"ollama fora da máquina", AIProviderSettings{Provider: "ollama", BaseURL: "http://192.168.0.10:11434"}, false},
		{"ollama não normalizado", AIProviderSettings{Provider: "ollama", BaseURL: "http://127.0.0.1:11434/"}, false},
		{"gemini", AIProviderSettings{Provider: "gemini", Model: "gemini-4-neon", Effort: "medium"}, true},
		{"gemini com endereço", AIProviderSettings{Provider: "gemini", Model: "gemini-4-neon", Effort: "medium", BaseURL: "http://127.0.0.1:1"}, false},
		{"provedor desconhecido", AIProviderSettings{Provider: "mistral", Model: "x"}, false},
	}
	for _, c := range cases {
		if err := c.cfg.Validate(); (err == nil) != c.valid {
			t.Errorf("%s: Validate = %v", c.name, err)
		}
	}
}

func TestProviderSettingsUpdate(t *testing.T) {
	// Campo ausente não mexe; o modelo de um local pode ser escolhido.
	current := DefaultAIProviderSettings(AIProviderOllama)
	got, err := AISettingsUpdate{Model: new("qwen3:0.6b")}.ApplyTo(current)
	if err != nil || got.Model != "qwen3:0.6b" || got.BaseURL != DefaultOllamaBaseURL || got.Effort != "" {
		t.Fatalf("modelo no Ollama = %+v, %v", got, err)
	}
	// O endereço sai normalizado; vazio volta ao padrão.
	got, err = AISettingsUpdate{BaseURL: new(" http://LOCALHOST:11500/ ")}.ApplyTo(got)
	if err != nil || got.BaseURL != "http://localhost:11500" || got.Model != "qwen3:0.6b" {
		t.Fatalf("endereço = %+v, %v", got, err)
	}
	if got, err = (AISettingsUpdate{BaseURL: new("")}).ApplyTo(got); err != nil || got.BaseURL != DefaultOllamaBaseURL {
		t.Fatalf("endereço vazio = %+v, %v", got, err)
	}
	// Esforço num local e endereço num de destino fixo são recusados; o
	// texto vazio passa.
	if _, err := (AISettingsUpdate{Effort: new("high")}).ApplyTo(got); err == nil {
		t.Error("esforço aceito num provedor local")
	}
	if _, err := (AISettingsUpdate{Effort: new("")}).ApplyTo(got); err != nil {
		t.Errorf("esforço vazio num local = %v", err)
	}
	openai := DefaultAIProviderSettings(AIProviderOpenAI)
	if _, err := (AISettingsUpdate{BaseURL: new("http://127.0.0.1:1234")}).ApplyTo(openai); err == nil {
		t.Error("endereço aceito na OpenAI")
	}
	if got, err := (AISettingsUpdate{BaseURL: new(""), Effort: new("high")}).ApplyTo(openai); err != nil || got.Effort != "high" || got.BaseURL != "" {
		t.Errorf("OpenAI = %+v, %v", got, err)
	}
	if _, err := (AISettingsUpdate{BaseURL: new("http://usuario:segredo-inventado@127.0.0.1:1")}).ApplyTo(DefaultAIProviderSettings(AIProviderLMStudio)); err == nil ||
		strings.Contains(err.Error(), "segredo-inventado") {
		t.Errorf("endereço com senha = %v", err)
	}
	// Apply (o da Anthropic) continua ignorando os campos novos.
	if a, err := (AISettingsUpdate{Provider: new("ollama"), BaseURL: new("x"), Effort: new("low")}).Apply(DefaultAISettings()); err != nil ||
		a != (AISettings{Model: DefaultAIModel, Effort: "low"}) {
		t.Errorf("Apply = %+v, %v", a, err)
	}
}

func TestFallbackModelsByProvider(t *testing.T) {
	if got := AIFallbackModelsFor(AIProviderAnthropic); !slices.Equal(got, AIFallbackModels()) {
		t.Errorf("Anthropic = %v", got)
	}
	openai := AIFallbackModelsFor(AIProviderOpenAI)
	ids := make([]string, len(openai))
	for i, m := range openai {
		ids[i] = m.ID
		if !ValidAIModelIDFor(AIProviderOpenAI, m.ID) {
			t.Errorf("%q não passa na regra da OpenAI", m.ID)
		}
	}
	if !slices.Contains(ids, DefaultOpenAIModel) {
		t.Errorf("a lista da OpenAI não tem o padrão: %v", ids)
	}
	gemini := AIFallbackModelsFor(AIProviderGemini)
	geminiIDs := make([]string, len(gemini))
	for i, m := range gemini {
		geminiIDs[i] = m.ID
		if !ValidAIModelIDFor(AIProviderGemini, m.ID) {
			t.Errorf("%q não passa na regra do Gemini", m.ID)
		}
	}
	if !slices.Contains(geminiIDs, DefaultGeminiModel) {
		t.Errorf("a lista do Gemini não tem o padrão: %v", geminiIDs)
	}
	for _, p := range []string{AIProviderLMStudio, AIProviderOllama, "mistral"} {
		if got := AIFallbackModelsFor(p); got == nil || len(got) != 0 {
			t.Errorf("%s = %#v, quer lista vazia e não nula", p, got)
		}
	}
}
