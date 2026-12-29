package ai

import (
	"github.com/lasfh/resqui/internal/domain/mock"
	"strings"
	"testing"
)

func TestMockValidateRejectsUnknownKindAndLargeCode(t *testing.T) {
	cases := []struct {
		name string
		mock mock.Mock
		ok   bool
	}{
		{"sem nome", mock.Mock{}, false},
		{"resposta fixa", mock.Mock{Name: "m"}, true},
		{"com código", mock.Mock{Name: "m", Kind: mock.MockKindCode, Code: "function handle(){}"}, true},
		{"código no teto", mock.Mock{Name: "m", Kind: mock.MockKindCode, Code: strings.Repeat("a", mock.MaxMockCodeBytes)}, true},
		{"código acima do teto", mock.Mock{Name: "m", Kind: mock.MockKindCode, Code: strings.Repeat("a", mock.MaxMockCodeBytes+1)}, false},
		{"tipo desconhecido", mock.Mock{Name: "m", Kind: "script"}, false},
		{"tipo em maiúsculas", mock.Mock{Name: "m", Kind: "CODE"}, false},
	}
	for _, c := range cases {
		if err := c.mock.Validate(); (err == nil) != c.ok {
			t.Errorf("%s: Validate = %v, quer ok=%v", c.name, err, c.ok)
		}
	}
}

func TestSanitizedStripsCodeFromStaticResponse(t *testing.T) {
	static := mock.Mock{Code: "function handle(){}"}.Sanitized()
	if static.Code != "" {
		t.Errorf("resposta fixa guardou o código: %q", static.Code)
	}
	withCode := mock.Mock{Kind: mock.MockKindCode, Code: "function handle(){}"}.Sanitized()
	if withCode.Code == "" || !withCode.IsCode() {
		t.Errorf("mock com código perdeu o código: %+v", withCode)
	}
}

func TestCodeBytesSumsOnlyCodeMocks(t *testing.T) {
	mocks := []*mock.Mock{
		{Kind: mock.MockKindCode, Code: "abc"},
		{Code: "ignorado"},
		nil,
		{Kind: mock.MockKindCode, Code: "de"},
	}
	if got := mock.CodeBytes(mocks); got != 5 {
		t.Errorf("CodeBytes = %d, quer 5", got)
	}
	if err := mock.ValidateMockCodeTotal(mock.MaxMockCodeTotalBytes); err != nil {
		t.Errorf("total no teto recusado: %v", err)
	}
	if err := mock.ValidateMockCodeTotal(mock.MaxMockCodeTotalBytes + 1); err == nil {
		t.Error("total acima do teto aceito")
	}
}

func TestValidateMockSeedAcceptsOnlyObject(t *testing.T) {
	cases := []struct {
		seed string
		ok   bool
	}{
		{"", true},
		{"{}", true},
		{`{"produtos": [{"id": 1}]}`, true},
		{"[]", false},
		{"null", false},
		{"42", false},
		{`"texto"`, false},
		{"{", false},
		{"{} {}", false},
		{`{"a":"` + strings.Repeat("x", mock.MaxMockSeedBytes) + `"}`, false},
		// O teto de aninhamento é o do sandbox: 64 níveis, contando o objeto
		// de fora; 65 seriam aceitos aqui e recusados ao mostrar o estado.
		{"{\"a\":" + strings.Repeat("[", mock.MaxMockSeedDepth-1) + strings.Repeat("]", mock.MaxMockSeedDepth-1) + "}", true},
		{"{\"a\":" + strings.Repeat("[", mock.MaxMockSeedDepth) + strings.Repeat("]", mock.MaxMockSeedDepth) + "}", false},
		{`{"a":"[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[["}`, true},
	}
	for _, c := range cases {
		if err := mock.ValidateMockSeed(c.seed); (err == nil) != c.ok {
			t.Errorf("ValidateMockSeed(%.30q) = %v, quer ok=%v", c.seed, err, c.ok)
		}
	}
}

func TestValidateAIKey(t *testing.T) {
	cases := []struct {
		name, key string
		ok        bool
	}{
		{"comum", "sk-ant-api03-inventada-para-o-teste", true},
		{"vazia", "", false},
		{"com espaço", "sk-ant inventada", false},
		{"com quebra de linha", "sk-ant-inventada\n", false},
		{"com tabulação", "\tsk-ant-inventada", false},
		{"com controle", "sk-ant-\x00inventada", false},
		{"no teto", strings.Repeat("k", MaxAIKeyBytes), true},
		{"acima do teto", strings.Repeat("k", MaxAIKeyBytes+1), false},
		{"utf-8 inválido", "sk-\xff", false},
	}
	for _, c := range cases {
		err := ValidateAIKey(c.key)
		if (err == nil) != c.ok {
			t.Errorf("%s: ValidateAIKey = %v, quer ok=%v", c.name, err, c.ok)
		}
		// A mensagem nunca repete a chave.
		if err != nil && c.key != "" && strings.Contains(err.Error(), strings.TrimSpace(c.key)) {
			t.Errorf("%s: a mensagem repete a chave: %v", c.name, err)
		}
	}
}

func TestAIKeyHintShowsOnlySuffix(t *testing.T) {
	if got := AIKeyHint("sk-ant-api03-inventada-abcd"); got != "…abcd" {
		t.Errorf("hint = %q", got)
	}
	// Chave curta não mostra nada: quatro caracteres seriam metade dela.
	if got := AIKeyHint("curta-1234"); got != "…" {
		t.Errorf("hint de chave curta = %q", got)
	}
}

func TestAISettingsUpdateMissingFieldUnchanged(t *testing.T) {
	current := DefaultAISettings()
	effort := AIEffortHigh
	got, err := AISettingsUpdate{Effort: &effort}.Apply(current)
	if err != nil || got.Model != DefaultAIModel || got.Effort != AIEffortHigh {
		t.Errorf("Apply = %+v, %v", got, err)
	}
	for _, bad := range []string{"", "Claude-Opus", "claude opus", "-claude", strings.Repeat("a", 101), "claude/../x"} {
		m := bad
		if _, err := (AISettingsUpdate{Model: &m}).Apply(current); err == nil {
			t.Errorf("modelo %q aceito", bad)
		}
	}
	for _, bad := range []string{"", "max", "xhigh", "MEDIUM"} {
		e := bad
		if _, err := (AISettingsUpdate{Effort: &e}).Apply(current); err == nil {
			t.Errorf("esforço %q aceito", bad)
		}
	}
	if !ValidAIModelID(strings.Repeat("a", 100)) {
		t.Error("id de 100 caracteres recusado")
	}
}

func TestMockGenerationRequestValidate(t *testing.T) {
	ok := MockGenerationRequest{Prompt: "CRUD de produtos", RequestIDs: []string{"r1"}}
	if err := ok.Validate(); err != nil {
		t.Fatalf("pedido válido recusado: %v", err)
	}
	tooMany := make([]string, MaxMockGenerationTargets+1)
	cases := map[string]MockGenerationRequest{
		"sem pedido":       {RequestIDs: []string{"r1"}},
		"pedido grande":    {Prompt: strings.Repeat("a", MaxMockGenerationPromptBytes+1), RequestIDs: []string{"r1"}},
		"sem alvo":         {Prompt: "x"},
		"alvos demais":     {Prompt: "x", RequestIDs: tooMany},
		"turnos demais":    {Prompt: "x", MockIDs: []string{"m1"}, Turns: make([]MockGenerationTurn, MaxMockGenerationTurns+1)},
		"turno sem pedido": {Prompt: "x", MockIDs: []string{"m1"}, Turns: []MockGenerationTurn{{Output: "{}"}}},
		"turno com pedido grande": {Prompt: "x", MockIDs: []string{"m1"},
			Turns: []MockGenerationTurn{{Prompt: strings.Repeat("a", MaxMockGenerationPromptBytes+1)}}},
	}
	for name, c := range cases {
		if err := c.Validate(); err == nil {
			t.Errorf("%s: aceito", name)
		}
	}
}

func TestMockTryRequestValidate(t *testing.T) {
	if err := (mock.MockTryRequest{Code: "function handle(){}", Seed: `{"a":1}`}).Validate(); err != nil {
		t.Errorf("teste válido recusado: %v", err)
	}
	cases := map[string]mock.MockTryRequest{
		"código grande": {Code: strings.Repeat("a", mock.MaxMockCodeBytes+1)},
		"estado lista":  {Code: "x", Seed: "[]"},
		"corpo grande":  {Code: "x", Request: mock.MockHTTPRequest{Body: strings.Repeat("a", mock.MaxMockRequestBodyBytes+1)}},
	}
	for name, c := range cases {
		if err := c.Validate(); err == nil {
			t.Errorf("%s: aceito", name)
		}
	}
}
