package mockgen

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/service"
)

// previousSchema é a referência estrutural para validar que o esquema em texto
// preserva exatamente o mesmo conteúdo.
func previousSchema(targets []ai.MockGenerationTarget) map[string]any {
	ids := make([]any, len(targets))
	for i, t := range targets {
		ids[i] = t.ID
	}
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"mocks": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"target": map[string]any{"type": "string", "enum": ids, "description": "the id of the target this mock is for"},
						"name":   map[string]any{"type": "string", "description": "a short name for the mock, in the requested language"},
						"code":   map[string]any{"type": "string", "description": "the complete JavaScript source that defines function handle(req, ctx)"},
					},
					"required":             []any{"target", "name", "code"},
					"additionalProperties": false,
				},
			},
			"state": map[string]any{"type": "string", "description": "the initial state as the text of a JSON object, or an empty string to keep the current one"},
			"notes": map[string]any{"type": "string", "description": "a short note for the developer, in the requested language"},
		},
		"required":             []any{"mocks", "state", "notes"},
		"additionalProperties": false,
	}
}

// O esquema em texto tem o mesmo conteúdo do mapa de antes, para qualquer
// lista de alvos — inclusive vazia e com id que precisa de escape.
func TestTextSchemaHasSameContent(t *testing.T) {
	for _, targets := range [][]ai.MockGenerationTarget{
		nil,
		{{ID: "T1"}},
		{{ID: "T1"}, {ID: "T2"}, {ID: "T20"}},
		{{ID: `T"1\` + "\n"}},
	} {
		raw := OutputSchema(targets)
		if !json.Valid(raw) {
			t.Fatalf("%v: esquema inválido: %s", targets, raw)
		}
		var current any
		if err := json.Unmarshal(raw, &current); err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(previousSchema(targets))
		var previous any
		_ = json.Unmarshal(b, &previous)
		if !reflect.DeepEqual(current, previous) {
			t.Errorf("%v: o conteúdo mudou:\nnovo  %s\nantes %s", targets, raw, b)
		}
	}
}

// A ordem é a do prompt: alvo, nome e código; mocks, estado e notas.
func TestSchemaMatchesPromptOrder(t *testing.T) {
	s := string(OutputSchema([]ai.MockGenerationTarget{{ID: "T1"}}))
	order := func(keys ...string) {
		t.Helper()
		last := -1
		for _, k := range keys {
			i := strings.Index(s, `"`+k+`":{`)
			if i < 0 || i < last {
				t.Errorf("%q fora da ordem %v: %s", k, keys, s)
			}
			last = i
		}
	}
	order("mocks", "target", "name", "code", "state", "notes")
	// Duas chamadas não dividem memória: o texto é novo a cada uma.
	a := OutputSchema([]ai.MockGenerationTarget{{ID: "T1"}})
	a[0] = 'X'
	if b := OutputSchema([]ai.MockGenerationTarget{{ID: "T1"}}); b[0] != '{' {
		t.Error("OutputSchema devolve memória compartilhada")
	}
}

// O esquema do serviço segue a ordem do prompt — runtime, name, files (path
// antes de content), remove e notes — e o enum de runtime é a lista
// permitida em cada caso: as cinco na linguagem automática, a escolhida, e a
// do serviço na revisão.
func TestServiceSchemaMatchesPromptOrder(t *testing.T) {
	enumOf := func(raw json.RawMessage) []string {
		t.Helper()
		var e struct {
			Properties struct {
				Runtime struct {
					Enum []string `json:"enum"`
				} `json:"runtime"`
			} `json:"properties"`
			Required             []string `json:"required"`
			AdditionalProperties *bool    `json:"additionalProperties"`
		}
		if err := json.Unmarshal(raw, &e); err != nil {
			t.Fatalf("esquema inválido: %v: %s", err, raw)
		}
		if !reflect.DeepEqual(e.Required, []string{"runtime", "name", "files", "remove", "notes"}) || e.AdditionalProperties == nil || *e.AdditionalProperties {
			t.Errorf("required/additionalProperties: %s", raw)
		}
		return e.Properties.Runtime.Enum
	}
	s := string(serviceOutputSchema([]string{"node"}))
	last := -1
	for _, k := range []string{"runtime", "name", "files", "path", "content", "remove", "notes"} {
		i := strings.Index(s, `"`+k+`":{`)
		if i < 0 || i < last {
			t.Errorf("%q fora da ordem: %s", k, s)
		}
		last = i
	}
	auto := buildContext(t, newServiceInput(""))
	if got := enumOf(auto.OutputSchema()); !reflect.DeepEqual(got, []string{"node", "python", "bun", "php", "go"}) {
		t.Errorf("automática = %v", got)
	}
	chosen := buildContext(t, newServiceInput("php"))
	if got := enumOf(chosen.OutputSchema()); !reflect.DeepEqual(got, []string{"php"}) {
		t.Errorf("escolhida = %v", got)
	}
	revision := buildContext(t, revisionInput(savedService("s1", "loja", "go", "/", service.ServiceFile{Path: "main.go", Content: "package main\n"}), ""))
	if got := enumOf(revision.OutputSchema()); !reflect.DeepEqual(got, []string{"go"}) {
		t.Errorf("revisão = %v", got)
	}
	// Duas chamadas não dividem memória.
	a := serviceOutputSchema([]string{"node"})
	a[0] = 'X'
	if b := serviceOutputSchema([]string{"node"}); b[0] != '{' {
		t.Error("serviceOutputSchema devolve memória compartilhada")
	}
}
