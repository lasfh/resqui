package gemini

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/ai"
)

func mapEnv(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestCredentialPrecedenceAndFailClosed(t *testing.T) {
	t.Parallel()
	const (
		savedKey  = "AIzaSySavedKey-0123456789abcdef-0001"
		googleKey = "AIzaSyGoogleKey-0123456789abcdef-0002"
		geminiKey = "AIzaSyGeminiKey-0123456789abcdef-0003"
	)

	cases := []struct {
		name string
		read func(context.Context) (string, error)
		env  map[string]string
		want ai.AICredential
	}{
		{
			name: "saved key wins over env",
			read: func(context.Context) (string, error) { return savedKey, nil },
			env:  map[string]string{"GOOGLE_API_KEY": googleKey, "GEMINI_API_KEY": geminiKey},
			want: ai.AICredential{Source: ai.AICredentialSaved, Hint: "…0001"},
		},
		{
			name: "GOOGLE_API_KEY wins over GEMINI_API_KEY",
			env:  map[string]string{"GOOGLE_API_KEY": googleKey, "GEMINI_API_KEY": geminiKey},
			want: ai.AICredential{Source: ai.AICredentialEnvAPIKey, Variable: "GOOGLE_API_KEY"},
		},
		{
			name: "GEMINI_API_KEY used when GOOGLE_API_KEY unset",
			env:  map[string]string{"GEMINI_API_KEY": geminiKey},
			want: ai.AICredential{Source: ai.AICredentialEnvAPIKey, Variable: "GEMINI_API_KEY"},
		},
		{
			name: "none when nothing configured",
			env:  map[string]string{},
			want: ai.AICredential{Source: ai.AICredentialNone, Detail: "nenhuma chave do Gemini: salve uma chave de API aqui ou defina GEMINI_API_KEY (crie uma chave em aistudio.google.com)"},
		},
		{
			name: "read error fails closed without env fallback",
			read: func(context.Context) (string, error) { return "", errors.New("keyring offline " + savedKey) },
			env:  map[string]string{"GEMINI_API_KEY": geminiKey},
			want: ai.AICredential{Source: ai.AICredentialNone, Detail: "não foi possível ler a chave de API salva no Resqui"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var logBuf bytes.Buffer
			c := New(Config{
				ReadKey: tc.read,
				Getenv:  mapEnv(tc.env),
				Log:     slog.New(slog.NewTextHandler(&logBuf, nil)),
			})
			got := c.Credential(t.Context(), ai.DefaultAIProviderSettings(ai.AIProviderGemini))
			if got != tc.want {
				t.Errorf("Credential() = %+v, want %+v", got, tc.want)
			}
			for _, secret := range []string{savedKey, googleKey, geminiKey} {
				if strings.Contains(got.Hint+got.Detail, secret) {
					t.Errorf("credential leaked secret")
				}
			}
		})
	}
}

func TestSecretsCollectsAllKnownWithoutDuplicates(t *testing.T) {
	t.Parallel()
	const (
		savedKey  = "AIzaSySavedKey-0123456789abcdef-0001"
		googleKey = "AIzaSyGoogleKey-0123456789abcdef-0002"
	)
	c := New(Config{
		ReadKey: func(context.Context) (string, error) { return savedKey, nil },
		Getenv:  mapEnv(map[string]string{"GOOGLE_API_KEY": googleKey, "GEMINI_API_KEY": googleKey}),
		Log:     slog.New(slog.DiscardHandler),
	})
	got := c.Secrets(t.Context())
	want := []string{savedKey, googleKey}
	if !slices.Equal(got, want) {
		t.Errorf("Secrets() = %v, want %v", got, want)
	}
}

func TestTestBaseURLValidation(t *testing.T) {
	t.Parallel()
	cases := []struct {
		raw   string
		valid bool
	}{
		{"http://127.0.0.1:9000/v1beta", true},
		{"http://localhost:9000", true},
		{"http://[::1]:9000", true},
		{"https://evil.example/v1beta", false},
		{"http://user:pass@127.0.0.1:9000", false},
		{"http://127.0.0.1:9000?key=abc", false},
		{"http://127.0.0.1:9000#frag", false},
		{"http://127.0.0.2:9000", false},
	}
	for _, tc := range cases {
		var logBuf bytes.Buffer
		c := New(Config{TestBaseURL: tc.raw, Log: slog.New(slog.NewTextHandler(&logBuf, nil))})
		ep := c.Endpoint(ai.DefaultAIProviderSettings(ai.AIProviderGemini))
		if ep.Test != tc.valid {
			t.Errorf("%q: Endpoint.Test = %v, want %v", tc.raw, ep.Test, tc.valid)
		}
		if !tc.valid && ep.URL != productionHost {
			t.Errorf("%q: invalid URL should fall back to %s, got %s", tc.raw, productionHost, ep.URL)
		}
		if strings.Contains(logBuf.String(), tc.raw) {
			t.Errorf("%q: log leaked raw URL: %s", tc.raw, logBuf.String())
		}
	}
}
