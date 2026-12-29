package aihttp

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCleanMessageStripsKeysAndMasks(t *testing.T) {
	// Mensagem típica de 401 da OpenAI com chave mascarada.
	raw := "Incorrect API key provided: sk-inval********este. You can find your API key at https://platform.openai.com/account/api-keys."
	want := "Incorrect API key provided: •••. You can find your API key at https://platform.openai.com/account/api-keys."
	if got := CleanMessage(raw); got != want {
		t.Errorf("sem o segredo:\n %q\nqueria\n %q", got, want)
	}
	if got := CleanMessage(raw, "sk-invalida-de-teste"); got != want {
		t.Errorf("com o segredo:\n %q\nqueria\n %q", got, want)
	}

	cases := []struct{ name, msg, want string }{
		{"segredo exato", "token tok-inventado-42 recusado", "token ••• recusado"},
		{"segredo curto ignorado", "abc recusado", "abc recusado"},
		{"quatro asteriscos", "chave abcd****wxyz recusada", "chave ••• recusada"},
		{"só asteriscos", "chave **** recusada", "chave ••• recusada"},
		{"três asteriscos ficam", "nota *** e a**b e **negrito**", "nota *** e a**b e **negrito**"},
		{"sk- com um asterisco", "chave sk-proj-ab*cd recusada", "chave ••• recusada"},
		{"chave da Anthropic", "veja sk-ant-api03-AbCdEfGh123_-xyz aqui", "veja ••• aqui"},
		{"chave da OpenAI", "chave sk-proj-AbC123def456GhI789jkl0 recusada", "chave ••• recusada"},
		{"chave do Gemini", "chave AIzaSyD-AbCdEfGh1234567890_xyz99 recusada", "chave ••• recusada"},
		{"nome que parece chave fica", "use sk-learn-compatible-models-and-tools", "use sk-learn-compatible-models-and-tools"},
		{"controle e quebra", "linha 1\nlinha\t2\r\n\x1b[31mvermelho\x00", "linha 1 linha 2 [31mvermelho"},
		{"direção e largura zero", "ok \u202Eosrevni\u202C e\u200B\u2066x\u2069\uFEFF", "ok osrevni ex"},
		{"separador de linha", "a\u2028b\u2029c\u0085d", "a b c d"},
		{"UTF-8 inválido", "a\xffb", "a\uFFFDb"},
		{"vazia", " \n\t ", ""},
	}
	for _, c := range cases {
		if got := CleanMessage(c.msg, "tok-inventado-42", "abc"); got != c.want {
			t.Errorf("%s: CleanMessage(%q) = %q, queria %q", c.name, c.msg, got, c.want)
		}
	}

	// A chave ecoada com um caractere de largura zero no meio não escapa.
	echo := "chave sk-teste-\u200Binventada-0123456789abcdef recusada"
	if got := CleanMessage(echo, fakeAPIKey); strings.Contains(got, "inventada") {
		t.Errorf("a chave intercalada escapou: %q", got)
	}
}

func TestCleanMessageTruncatedAt300Runes(t *testing.T) {
	long := strings.Repeat("é", 1000)
	got := CleanMessage(long)
	if n := utf8.RuneCountInString(got); n != MaxMessageRunes+1 || !strings.HasSuffix(got, "…") {
		t.Errorf("%d runas: %q…", n, got[:20])
	}
	exact := strings.Repeat("a", MaxMessageRunes)
	if got := CleanMessage(exact); got != exact {
		t.Error("a mensagem de exatamente 300 runas foi cortada")
	}
}

func TestCleanDisplayText(t *testing.T) {
	cases := []struct {
		s    string
		max  int
		want string
	}{
		{"qwen3:8b", 0, "qwen3:8b"},
		{"Qwen3 8B\u202E (Q4_K_M)", 0, "Qwen3 8B (Q4_K_M)"},
		{"gemma\n4\u200B\x1b[0m", 0, "gemma 4 [0m"},
		{strings.Repeat("m", 150), 0, strings.Repeat("m", MaxDisplayRunes) + "…"},
		{"abcdef", 3, "abc…"},
	}
	for _, c := range cases {
		if got := CleanDisplayText(c.s, c.max); got != c.want {
			t.Errorf("CleanDisplayText(%q, %d) = %q, queria %q", c.s, c.max, got, c.want)
		}
	}
}

func TestCleanID(t *testing.T) {
	cases := map[string]string{
		"req_abc-123":             "req_abc-123",
		"text.format.schema[0]":   "text.format.schema[0]",
		"abc\n<script>x</script>": "abcscriptxscript",
		"çódigo é":                "digo",
		strings.Repeat("a", 150):  strings.Repeat("a", 100),
	}
	for in, want := range cases {
		if got := CleanID(in); got != want {
			t.Errorf("CleanID(%q) = %q, queria %q", in, got, want)
		}
	}
}

func TestClampTokens(t *testing.T) {
	cases := map[int64]int64{-5: 0, 0: 0, 1234: 1234, 1 << 62: 1_000_000_000}
	for in, want := range cases {
		if got := ClampTokens(in); got != want {
			t.Errorf("ClampTokens(%d) = %d, queria %d", in, got, want)
		}
	}
}
