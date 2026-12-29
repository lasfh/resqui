package dto

import (
	"testing"

	"github.com/lasfh/resqui/internal/domain/shared"
)

// Fixa nomes e ordem das chaves JSON (testes de rota decodificam no mesmo tipo).
func TestVariablesMergeResponseJSON(t *testing.T) {
	cases := []struct {
		name string
		v    VariablesMergeResponse
		want string
	}{
		{
			"tudo o que a resposta pode trazer",
			VariablesMergeResponse{
				Name:      "Loja",
				Variables: []shared.KeyValue{{Key: "baseUrl", Value: "http://x", Enabled: true}},
				Created:   []string{"a"}, Filled: []string{"b"}, Overwritten: []string{"c"},
				Unchanged: []string{"d"}, Removed: []string{"e"},
			},
			`{"name":"Loja","variables":[{"key":"baseUrl","value":"http://x","enabled":true}],` +
				`"created":["a"],"filled":["b"],"overwritten":["c"],"unchanged":["d"],"removed":["e"]}`,
		},
		{
			"sem nome, sem variável e sem nada no relato",
			VariablesMergeResponse{Variables: []shared.KeyValue{}},
			`{"name":"","variables":[]}`,
		},
		{
			"o valor zero",
			VariablesMergeResponse{},
			`{"name":"","variables":null}`,
		},
		{
			"o relato com as listas vazias",
			VariablesMergeResponse{
				Name: "dev", Variables: []shared.KeyValue{},
				Created: []string{}, Filled: []string{}, Overwritten: []string{}, Unchanged: []string{}, Removed: []string{},
			},
			`{"name":"dev","variables":[]}`,
		},
	}
	for _, c := range cases {
		if got := toJSON(t, c.v); got != c.want {
			t.Errorf("%s:\n     %s\nquer %s", c.name, got, c.want)
		}
	}
}
