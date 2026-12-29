package dto

import "testing"

func TestScriptCheckJSON(t *testing.T) {
	cases := []struct {
		name string
		v    any
		want string
	}{
		{"o script válido", CheckResult{OK: true}, `{"ok":true}`},
		{"o resultado sem nada", CheckResult{}, `{"ok":false}`},
		{
			"o script com erro",
			CheckResult{Error: &ScriptError{Name: "SyntaxError", Message: "Unexpected token )", Line: 3, Column: 4}},
			`{"ok":false,"error":{"name":"SyntaxError","message":"Unexpected token )","line":3,"column":4}}`,
		},
		{
			"o erro sem nada", CheckResult{Error: &ScriptError{}},
			`{"ok":false,"error":{"name":"","message":"","line":0,"column":0}}`,
		},
		{"o erro sozinho", ScriptError{Name: "SyntaxError", Message: "m", Line: 1, Column: 2}, `{"name":"SyntaxError","message":"m","line":1,"column":2}`},
	}
	for _, c := range cases {
		if got := toJSON(t, c.v); got != c.want {
			t.Errorf("%s:\n     %s\nquer %s", c.name, got, c.want)
		}
	}
}
