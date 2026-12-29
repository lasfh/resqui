package dto

import (
	"encoding/json"
	"testing"

	"github.com/lasfh/resqui/internal/domain/shared"
)

// PresentFields.Has deve seguir encoding/json (exata ou EqualFold) para não
// descartar chaves aceitas pelo decoder no PUT.
func TestPresentFieldsHas(t *testing.T) {
	cases := []struct {
		name    string
		present PresentFields
		field   string
		want    bool
	}{
		{"exata", PresentFields{"name": true}, "name", true},
		{"outra caixa no corpo", PresentFields{"NAME": true}, "name", true},
		{"outra caixa no campo", PresentFields{"createdat": true}, "createdAt", true},
		{"dobra Unicode do decodificador", PresentFields{"ſource": true}, "source", true},
		{"ausente", PresentFields{"name": true}, "description", false},
		{"prefixo não é presença", PresentFields{"names": true}, "name", false},
		{"sem chave nenhuma", PresentFields{}, "name", false},
		{"nil", nil, "name", false},
	}
	for _, c := range cases {
		if got := c.present.Has(c.field); got != c.want {
			t.Errorf("%s: Has(%q) = %v, quer %v", c.name, c.field, got, c.want)
		}
	}
}

func TestErrorResponseShape(t *testing.T) {
	b, err := json.Marshal(ErrorResponse{Error: "buscar coleção: não encontrado"})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(b), `{"error":"buscar coleção: não encontrado"}`; got != want {
		t.Errorf("ErrorResponse = %s, quer %s", got, want)
	}
}

func TestVariablesPatchJSON(t *testing.T) {
	var payload VariablesPatchPayload
	if err := json.Unmarshal([]byte(`{"variables":[{"key":"baseUrl","value":"http://x","secret":false},{"key":"velha","remove":true}]}`), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Variables) != 2 || payload.Variables[0].Key != "baseUrl" || payload.Variables[0].Value != "http://x" ||
		payload.Variables[0].Secret == nil || *payload.Variables[0].Secret || !payload.Variables[1].Remove {
		t.Errorf("corpo lido = %+v", payload.Variables)
	}

	b, err := json.Marshal(VariablesMergeResponse{
		Name:      "Loja",
		Variables: []shared.KeyValue{},
		Created:   []string{"baseUrl"},
		Removed:   []string{"velha"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(b), `{"name":"Loja","variables":[],"created":["baseUrl"],"removed":["velha"]}`; got != want {
		t.Errorf("resposta = %s\n   quer %s", got, want)
	}
}
