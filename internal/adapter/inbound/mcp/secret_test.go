package mcp

import (
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/shared"
)

func TestRedactValue(t *testing.T) {
	cases := []struct {
		name string
		val  string
		want string
	}{
		{"referência sozinha passa", "{{token}}", "{{token}}"},
		{"duas referências passam", "{{a}}{{b}}", "{{a}}{{b}}"},
		{"referência com espaços passa", "  {{token}} ", "  {{token}} "},
		{"vazio continua vazio", "", ""},
		{"literal é ocultado", "eyJhbGciOiJIUzI1NiJ9", redactedMark},
		{"prefixo literal basta para ocultar", "Bearer {{token}}", redactedMark},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := redactValue(c.val); got != c.want {
				t.Fatalf("redactValue(%q) = %q, queria %q", c.val, got, c.want)
			}
		})
	}
}

func TestSensitiveName(t *testing.T) {
	sensitive := []string{"Authorization", "x-api-key", "Cookie", "Set-Cookie", "senha", "X-Empresa-Auth", "sessionId"}
	for _, n := range sensitive {
		if !sensitiveName(n) {
			t.Errorf("%q devia ser tratado como sensível", n)
		}
	}
	common := []string{"Content-Type", "Accept", "User-Agent", "baseUrl", "pagina"}
	for _, n := range common {
		if sensitiveName(n) {
			t.Errorf("%q não devia ser tratado como sensível", n)
		}
	}
}

func TestToPairsRedactsOnlySensitive(t *testing.T) {
	out := toPairs([]shared.KeyValue{
		{Key: "Accept", Value: "application/json", Enabled: true},
		{Key: "Authorization", Value: "Bearer abc123", Enabled: true},
		{Key: "X-Token", Value: "{{token}}", Enabled: false},
	})
	if out[0].Value != "application/json" {
		t.Errorf("um header comum devia passar inteiro, veio %q", out[0].Value)
	}
	if out[1].Value != redactedMark {
		t.Errorf("credencial literal devia ser ocultada, veio %q", out[1].Value)
	}
	if out[2].Value != "{{token}}" {
		t.Errorf("referência devia passar, veio %q", out[2].Value)
	}
	if out[2].Enabled {
		t.Error("a linha desligada devia continuar desligada")
	}
}

func TestRedactAuth(t *testing.T) {
	v := redactAuth(collection.Auth{Type: collection.AuthBasic, Username: "ana", Password: "s3nh4"})
	if v.Username != "ana" {
		t.Errorf("o usuário identifica sem abrir a porta e devia passar, veio %q", v.Username)
	}
	if v.Credential != redactedMark {
		t.Errorf("a senha devia ser ocultada, veio %q", v.Credential)
	}

	v = redactAuth(collection.Auth{Type: collection.AuthBearer, Token: "{{token}}"})
	if v.Credential != "{{token}}" {
		t.Errorf("a referência devia passar, veio %q", v.Credential)
	}

	// Um bearer com senha preenchida por engano não vaza pelo campo do outro tipo.
	v = redactAuth(collection.Auth{Type: collection.AuthBearer, Token: "{{token}}", Password: "s3nh4"})
	if strings.Contains(shared.JSONOr(v, ""), "s3nh4") {
		t.Error("nenhum campo fora do tipo em vigor devia aparecer")
	}
}

func TestRedactHeaders(t *testing.T) {
	out := redactHeaders(map[string][]string{
		"Content-Type":  {"application/json"},
		"Authorization": {"Bearer valor-resolvido"},
		"Set-Cookie":    {"sessao=abc; Path=/"},
	})
	if out["Content-Type"][0] != "application/json" {
		t.Error("o content-type devia passar")
	}
	if out["Authorization"][0] != redactedMark || out["Set-Cookie"][0] != redactedMark {
		t.Errorf("credenciais resolvidas deviam ser ocultadas: %v", out)
	}
}

func TestRedactURL(t *testing.T) {
	got := redactURL("https://api.exemplo.com/pedidos?pagina=2&api_key=segredo")
	if strings.Contains(got, "segredo") {
		t.Fatalf("a api key não devia sobrar na URL: %q", got)
	}
	if !strings.Contains(got, "pagina=2") {
		t.Fatalf("os parâmetros comuns deviam continuar: %q", got)
	}

	// Uma URL que não faz parse volta como está, em vez de sumir.
	raw := "http://[::1 nao fecha"
	if got := redactURL(raw); got != raw {
		t.Fatalf("redactURL(%q) = %q", raw, got)
	}
}

func TestTruncate(t *testing.T) {
	text, cut := truncate("abcdefghij", 4)
	if !cut || !strings.HasPrefix(text, "abcd") {
		t.Fatalf("truncate devia cortar em 4: %q", text)
	}
	if !strings.Contains(text, "de 10 bytes") {
		t.Errorf("o aviso devia dizer o tamanho original: %q", text)
	}

	if _, cut := truncate("curto", 100); cut {
		t.Error("um texto abaixo do limite não devia ser cortado")
	}

	// O corte não pode partir um caractere de vários bytes ao meio.
	text, _ = truncate("açaí açaí", 2)
	if !strings.HasPrefix(text, "a") || strings.Contains(text, "\ufffd") {
		t.Fatalf("o corte respeitou os limites das runes? %q", text)
	}
}
