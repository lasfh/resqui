package main

import (
	"bytes"
	"context"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/keyring"
	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
)

func TestTestBaseURLOnlyAcceptsLoopback(t *testing.T) {
	cases := []struct {
		value string
		valid bool
	}{
		{"", false},
		{"http://127.0.0.1:9", true},
		{"https://127.0.0.1:8443/v1/", true},
		{"http://localhost:1234", true},
		{"http://LOCALHOST:1234", true},
		{"http://[::1]:9", true},
		{"  http://127.0.0.1:9  ", true},
		{"http://127.0.0.2:9", false},
		{"http://0.0.0.0:9", false},
		{"http://api.anthropic.com", false},
		{"https://localhost.atacante.example", false},
		{"http://127.0.0.1.nip.io", false},
		{"http://usuario:senha-inventada@127.0.0.1:9", false},
		{"ftp://127.0.0.1", false},
		{"127.0.0.1:9", false},
		{"http://[::ffff:127.0.0.1]:9", false},
		{"//127.0.0.1:9", false},
	}
	for _, c := range cases {
		var out bytes.Buffer
		log := slog.New(slog.NewTextHandler(&out, nil))
		got := readTestBaseURL(c.value, log)
		if (got != "") != c.valid {
			t.Errorf("%q: base = %q, quer valer=%v", c.value, got, c.valid)
		}
		if c.value != "" && strings.Contains(out.String(), strings.TrimSpace(c.value)) {
			t.Errorf("%q: o valor foi para o log: %s", c.value, out.String())
		}
		if c.value != "" && out.Len() == 0 {
			t.Errorf("%q: nenhum aviso no log", c.value)
		}
	}
}

func TestOpenAITestBaseURLOnlyAcceptsLoopback(t *testing.T) {
	cases := []struct {
		value string
		valid bool
	}{
		{"", false},
		{"http://127.0.0.1:9/v1/", true},
		{"http://localhost:1234", true},
		{"http://[::1]:9", true},
		{"https://api.openai.com/v1/", false},
		{"http://127.0.0.2:9", false},
		{"http://usuario:senha-inventada@127.0.0.1:9", false},
		{"http://[::ffff:127.0.0.1]:9", false},
	}
	for _, c := range cases {
		var out bytes.Buffer
		log := slog.New(slog.NewTextHandler(&out, nil))
		got := openAITestBase.read(c.value, log)
		if (got != "") != c.valid {
			t.Errorf("%q: base = %q, quer valer=%v", c.value, got, c.valid)
		}
		if c.value == "" {
			continue
		}
		if strings.Contains(out.String(), strings.TrimSpace(c.value)) {
			t.Errorf("%q: o valor foi para o log: %s", c.value, out.String())
		}
		if !strings.Contains(out.String(), "RESQUI_OPENAI_BASE_URL") {
			t.Errorf("%q: o aviso não diz a variável: %s", c.value, out.String())
		}
		if c.valid && !strings.Contains(out.String(), "servidor de teste local") {
			t.Errorf("%q: o aviso não diz que é um servidor de teste local: %s", c.value, out.String())
		}
	}
	// Preserva o texto exato do aviso da Anthropic.
	var out bytes.Buffer
	readTestBaseURL("http://127.0.0.1:9", slog.New(slog.NewTextHandler(&out, nil)))
	if !strings.Contains(out.String(), "a API do Claude vai para um servidor de teste local, e não para a Anthropic") ||
		!strings.Contains(out.String(), "RESQUI_ANTHROPIC_BASE_URL") {
		t.Errorf("aviso da Anthropic = %s", out.String())
	}
}

func TestBuildAIWiresAllFourProviders(t *testing.T) {
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "resqui.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := t.Context()
	keys := map[string]string{
		ai.AIProviderAnthropic: "sk-ant-api03-INVENTADA-cmd-0001",
		ai.AIProviderOpenAI:    "sk-proj-INVENTADA-cmd-0002",
		ai.AIProviderGemini:    "AIzaSyINVENTADA-cmd-gemini-0005",
		ai.AIProviderLMStudio:  "token-INVENTADO-cmd-0003",
	}
	for p, k := range keys {
		if err := st.SaveAIProviderKey(ctx, p, k); err != nil {
			t.Fatal(err)
		}
	}
	env := map[string]string{
		"ANTHROPIC_CONFIG_DIR":      t.TempDir(),
		"OPENAI_API_KEY":            "sk-proj-INVENTADA-do-ambiente-0004",
		"GEMINI_API_KEY":            "AIzaSyINVENTADA-do-ambiente-0006",
		"GOOGLE_API_KEY":            "AIzaSyINVENTADA-google-env-0007",
		"RESQUI_OPENAI_BASE_URL":    "http://127.0.0.1:9/v1/",
		"RESQUI_GEMINI_BASE_URL":    "http://127.0.0.1:9/v1beta",
		"RESQUI_ANTHROPIC_BASE_URL": "http://192.168.0.10:9",
		"LM_API_TOKEN":              "token-INVENTADO-do-ambiente-que-nao-vale",
		"OLLAMA_API_KEY":            "chave-INVENTADA-da-nuvem-que-nao-vale",
		"OLLAMA_HOST":               "http://192.168.0.10:11434",
		"OPENAI_BASE_URL":           "http://192.168.0.10:9",
		"ANTHROPIC_API_KEY":         "",
		"ANTHROPIC_AUTH_TOKEN":      "",
	}
	var out bytes.Buffer
	r := buildAI(st, func(k string) string { return env[k] }, slog.New(slog.NewTextHandler(&out, nil)))

	wantCreds := map[string]ai.AICredential{
		ai.AIProviderAnthropic: {Source: ai.AICredentialSaved, Hint: "…0001"},
		ai.AIProviderOpenAI:    {Source: ai.AICredentialSaved, Hint: "…0002"},
		ai.AIProviderGemini:    {Source: ai.AICredentialSaved, Hint: "…0005"},
		ai.AIProviderLMStudio:  {Source: ai.AICredentialSaved, Hint: "…0003"},
		ai.AIProviderOllama:    {Source: ai.AICredentialNotNeeded},
	}
	for _, p := range ai.AIProviders() {
		cfg, err := st.GetAIProviderSettings(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		if c := r.Credential(ctx, cfg); c != wantCreds[p] {
			t.Errorf("%s: credencial = %+v", p, c)
		}
	}
	endpoints := map[string]llm.Endpoint{
		ai.AIProviderAnthropic: {URL: "api.anthropic.com", Destination: ai.AIDestinationInternet},
		ai.AIProviderOpenAI:    {URL: "http://127.0.0.1:9/v1/", Destination: ai.AIDestinationInternet, Test: true},
		ai.AIProviderGemini:    {URL: "http://127.0.0.1:9/v1beta", Destination: ai.AIDestinationInternet, Test: true},
		ai.AIProviderLMStudio:  {URL: ai.DefaultLMStudioBaseURL, Destination: ai.AIDestinationThisMachine},
		ai.AIProviderOllama:    {URL: ai.DefaultOllamaBaseURL, Destination: ai.AIDestinationThisMachine},
	}
	for p, e := range endpoints {
		if got := r.Endpoint(ai.DefaultAIProviderSettings(p)); got != e {
			t.Errorf("%s: destino = %+v", p, got)
		}
	}
	secrets := r.CredentialSecrets(ctx)
	for _, s := range []string{keys[ai.AIProviderAnthropic], keys[ai.AIProviderOpenAI], keys[ai.AIProviderGemini], keys[ai.AIProviderLMStudio], env["OPENAI_API_KEY"], env["GEMINI_API_KEY"], env["GOOGLE_API_KEY"]} {
		if !slices.Contains(secrets, s) {
			t.Errorf("os segredos não têm %q", s[:12])
		}
	}
	// Verifica que RESQUI_GEMINI_BASE_URL só aceita loopback e emite o aviso correto.
	var gemOut bytes.Buffer
	if got := geminiTestBase.read("http://127.0.0.1:9/v1beta", slog.New(slog.NewTextHandler(&gemOut, nil))); got == "" ||
		!strings.Contains(gemOut.String(), "servidor de teste local") || !strings.Contains(gemOut.String(), "RESQUI_GEMINI_BASE_URL") {
		t.Errorf("geminiTestBase válido = %q, log = %s", got, gemOut.String())
	}
	for _, s := range []string{env["LM_API_TOKEN"], env["OLLAMA_API_KEY"]} {
		if slices.Contains(secrets, s) {
			t.Errorf("uma variável que não vale entrou nos segredos: %q", s[:12])
		}
	}
	if strings.Contains(out.String(), "INVENTAD") || strings.Contains(out.String(), "192.168") {
		t.Errorf("o log levou um valor: %s", out.String())
	}
}

type inMemoryAIKeyring struct {
	data    map[string]string
	errFail error
}

func (k *inMemoryAIKeyring) Get(_ context.Context, service, account string) (string, error) {
	if k.errFail != nil {
		return "", k.errFail
	}
	v, ok := k.data[service+":"+account]
	if !ok {
		return "", keyring.ErrNotFound
	}
	return v, nil
}

func (k *inMemoryAIKeyring) Set(_ context.Context, service, account, secret string) error {
	if k.errFail != nil {
		return k.errFail
	}
	k.data[service+":"+account] = secret
	return nil
}

func (k *inMemoryAIKeyring) Delete(_ context.Context, service, account string) error {
	if k.errFail != nil {
		return k.errFail
	}
	delete(k.data, service+":"+account)
	return nil
}

func TestBuildAIReadsKeyringWithSQLiteFallback(t *testing.T) {
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "resqui.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := t.Context()

	kr := &inMemoryAIKeyring{data: map[string]string{}}
	log := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	keys := keyring.NewProviderKeyStore(kr, st, "banco-1", log)

	if err := keys.SaveAIProviderKey(ctx, ai.AIProviderAnthropic, "sk-ant-api03-CHAVEIRO-0001"); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveAIProviderKey(ctx, ai.AIProviderOpenAI, "sk-proj-SQLITE-LEGACY-0002"); err != nil {
		t.Fatal(err)
	}

	r := buildAI(keys, func(string) string { return "" }, log)
	if got := r.Credential(ctx, ai.DefaultAIProviderSettings(ai.AIProviderAnthropic)); got != (ai.AICredential{Source: ai.AICredentialSaved, Hint: "…0001"}) {
		t.Errorf("anthropic do chaveiro = %+v", got)
	}
	if got := r.Credential(ctx, ai.DefaultAIProviderSettings(ai.AIProviderOpenAI)); got != (ai.AICredential{Source: ai.AICredentialSaved, Hint: "…0002"}) {
		t.Errorf("openai fallback sqlite = %+v", got)
	}
}
