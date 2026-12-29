package openai

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
)

// Testes de credencial, destino e segredos usando apenas Getenv em mapa.

const testAPIKey = "sk-proj-inventada-0123456789abcdef"

// clearEnv zera as variáveis da OpenAI do processo: mesmo que o código
// escorregue para os.Getenv, não acha a chave de quem roda o teste.
func clearEnv(t *testing.T) {
	t.Helper()
	for _, v := range []string{"OPENAI_API_KEY", "OPENAI_BASE_URL", "OPENAI_ORG_ID", "OPENAI_PROJECT_ID", "OPENAI_ADMIN_KEY",
		"OPENAI_CUSTOM_HEADERS", "OPENAI_WEBHOOK_SECRET", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "OLLAMA_HOST", "OLLAMA_API_KEY", "LM_API_TOKEN"} {
		t.Setenv(v, "")
	}
}

func mapEnv(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

func TestCredentialOrder(t *testing.T) {
	clearEnv(t)
	saved := func(k string) func(context.Context) (string, error) {
		return func(context.Context) (string, error) { return k, nil }
	}
	cases := []struct {
		name     string
		read     func(context.Context) (string, error)
		env      map[string]string
		source   string
		variable string
		secrets  []string
	}{
		{"salva primeiro", saved(testAPIKey), map[string]string{"OPENAI_API_KEY": "sk-do-ambiente-inventada-1"}, ai.AICredentialSaved, "", []string{testAPIKey, "sk-do-ambiente-inventada-1"}},
		{"do ambiente", saved(""), map[string]string{"OPENAI_API_KEY": "sk-do-ambiente-inventada-1"}, ai.AICredentialEnvAPIKey, "OPENAI_API_KEY", []string{"sk-do-ambiente-inventada-1"}},
		{"sem leitura", nil, map[string]string{"OPENAI_API_KEY": "sk-do-ambiente-inventada-1"}, ai.AICredentialEnvAPIKey, "OPENAI_API_KEY", []string{"sk-do-ambiente-inventada-1"}},
		{"nenhuma", saved(""), nil, ai.AICredentialNone, "", nil},
		// Falha ao ler a salva não cai para o ambiente.
		{"falha fechada", func(context.Context) (string, error) { return "", errors.New("banco fechado") },
			map[string]string{"OPENAI_API_KEY": "sk-do-ambiente-inventada-1"}, ai.AICredentialNone, "", []string{"sk-do-ambiente-inventada-1"}},
		// As outras variáveis da OpenAI não valem.
		{"só OPENAI_API_KEY", saved(""), map[string]string{"OPENAI_ADMIN_KEY": "sk-admin-inventada", "OPENAI_PROJECT_ID": "proj"}, ai.AICredentialNone, "", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var log bytes.Buffer
			c := New(Config{ReadKey: tc.read, Getenv: mapEnv(tc.env), Log: slog.New(slog.NewTextHandler(&log, nil))})
			cred := c.Credential(context.Background(), ai.DefaultAIProviderSettings(ai.AIProviderOpenAI))
			if cred.Source != tc.source || cred.Variable != tc.variable {
				t.Errorf("credencial = %+v", cred)
			}
			if tc.source == ai.AICredentialSaved && cred.Hint != "…cdef" {
				t.Errorf("dica = %q", cred.Hint)
			}
			if tc.source == ai.AICredentialNone && cred.Detail == "" {
				t.Error("sem chave e sem motivo")
			}
			if strings.Contains(cred.Hint+cred.Detail+log.String(), "inventada") {
				t.Errorf("a chave vazou: %+v %s", cred, log.String())
			}
			if got := c.Secrets(context.Background()); !slices.Equal(got, tc.secrets) {
				t.Errorf("segredos = %q", got)
			}
		})
	}
	// Sem chave, o motivo fala da assinatura do ChatGPT.
	c := New(Config{Getenv: mapEnv(nil)})
	if d := c.Credential(context.Background(), ai.AIProviderSettings{}).Detail; !strings.Contains(d, "ChatGPT") || !strings.Contains(d, "OPENAI_API_KEY") {
		t.Errorf("motivo = %q", d)
	}
}

// O destino é fixo: OPENAI_BASE_URL e a BaseURL da configuração não contam;
// só a base de teste em loopback troca, e a tela é avisada.
func TestFixedEndpointIgnoresOpenAIBaseURL(t *testing.T) {
	clearEnv(t)
	t.Setenv("OPENAI_BASE_URL", "http://127.0.0.1:9/")
	cfg := ai.AIProviderSettings{Provider: ai.AIProviderOpenAI, Model: "gpt-6.2-sol", BaseURL: "http://127.0.0.1:9"}
	c := New(Config{Getenv: mapEnv(map[string]string{"OPENAI_BASE_URL": "http://127.0.0.1:9/"})})
	if e := c.Endpoint(cfg); e != (llm.Endpoint{URL: "api.openai.com", Destination: ai.AIDestinationInternet}) || c.base() != "https://api.openai.com/v1/" {
		t.Errorf("destino = %+v, base %q", e, c.base())
	}
	cases := []struct {
		base  string
		valid bool
	}{
		{"http://127.0.0.1:8080/v1/", true},
		{"http://localhost:8080/", true},
		{"https://[::1]:8443/", true},
		{"http://127.0.0.2:8080/", false},
		{"http://api.openai.com.example/", false},
		{"http://usuario:senha@127.0.0.1:8080/", false},
		{"http://127.0.0.1:8080/?k=v", false},
		{"http://[::ffff:127.0.0.1]:8080/", false},
		{"127.0.0.1:8080", false},
	}
	for _, tc := range cases {
		var log bytes.Buffer
		c := New(Config{TestBaseURL: tc.base, Getenv: mapEnv(nil), Log: slog.New(slog.NewTextHandler(&log, nil))})
		e := c.Endpoint(cfg)
		if tc.valid && (e.URL != tc.base || !e.Test || e.Destination != ai.AIDestinationInternet) {
			t.Errorf("%q: destino = %+v", tc.base, e)
		}
		if !tc.valid && (e.URL != "api.openai.com" || e.Test || !strings.Contains(log.String(), "ignorada") || strings.Contains(log.String(), tc.base)) {
			t.Errorf("%q: destino = %+v, log = %s", tc.base, e, log.String())
		}
	}
}
