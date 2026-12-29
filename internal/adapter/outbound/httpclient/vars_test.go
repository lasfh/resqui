package httpclient

import (
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/shared"
)

func kv(k, v string, enabled bool) shared.KeyValue {
	return shared.KeyValue{Key: k, Value: v, Enabled: enabled}
}

// field é o equivalente de kv para os campos de um corpo de formulário.
func field(k, v string, enabled bool) collection.BodyField {
	return collection.BodyField{Key: k, Value: v, Enabled: enabled}
}

func TestBuildVarsEnvOverridesCollection(t *testing.T) {
	vars := BuildVars(
		[]shared.KeyValue{kv("host", "prod.example.com", true), kv("token", "col", true), kv("off", "x", false)},
		[]shared.KeyValue{kv("host", "localhost", true)},
	)
	if got := vars["host"]; got != "localhost" {
		t.Errorf("ambiente deveria sobrescrever a coleção: got %q", got)
	}
	if got := vars["token"]; got != "col" {
		t.Errorf("variável só da coleção deveria persistir: got %q", got)
	}
	if _, ok := vars["off"]; ok {
		t.Error("variável desabilitada não deveria entrar")
	}
}

func TestExpand(t *testing.T) {
	vars := Vars{"host": "api.local", "v": "2"}
	cases := []struct{ in, want string }{
		{"https://{{host}}/v{{v}}/users", "https://api.local/v2/users"},
		{"{{ host }}", "api.local"},
		{"sem placeholder", "sem placeholder"},
		{"{{desconhecida}}", "{{desconhecida}}"},
		{"{{host}}{{host}}", "api.localapi.local"},
	}
	for _, c := range cases {
		if got := vars.Expand(c.in); got != c.want {
			t.Errorf("Expand(%q) = %q, quer %q", c.in, got, c.want)
		}
	}
}

func TestExpandKVIgnoresDisabledAndBlankKeys(t *testing.T) {
	vars := Vars{"a": "1"}
	out := vars.ExpandKV([]shared.KeyValue{
		kv("x", "{{a}}", true),
		kv("y", "2", false),
		kv("   ", "3", true),
	})
	if len(out) != 1 {
		t.Fatalf("esperava 1 par, veio %d: %+v", len(out), out)
	}
	if out[0].Key != "x" || out[0].Value != "1" {
		t.Errorf("par resolvido incorreto: %+v", out[0])
	}
}

func TestMissing(t *testing.T) {
	vars := Vars{"a": "1"}
	got := vars.Missing("{{a}}/{{b}}", "{{c}}{{b}}")
	want := map[string]bool{"b": true, "c": true}
	if len(got) != 2 {
		t.Fatalf("esperava 2 faltantes, veio %v", got)
	}
	for _, name := range got {
		if !want[name] {
			t.Errorf("faltante inesperada: %q", name)
		}
	}
}
