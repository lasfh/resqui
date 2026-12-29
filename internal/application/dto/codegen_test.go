package dto

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestCodegenJSON(t *testing.T) {
	cases := []struct {
		name string
		v    any
		want string
	}{
		{"um alvo", CodegenTarget{ID: "curl", Label: "cURL", Language: "shell"}, `{"id":"curl","label":"cURL","language":"shell"}`},
		{"um alvo com tudo vazio", CodegenTarget{}, `{"id":"","label":"","language":""}`},
		{"a lista de alvos", []CodegenTarget{{ID: "curl", Label: "cURL", Language: "shell"}, {ID: "http", Label: "HTTP", Language: "http"}},
			`[{"id":"curl","label":"cURL","language":"shell"},{"id":"http","label":"HTTP","language":"http"}]`},
		{"nenhum alvo é a lista vazia", []CodegenTarget{}, `[]`},

		{"o código, sem aviso", CodegenResult{Code: "curl 'https://x'", Language: "shell"}, `{"code":"curl 'https://x'","language":"shell"}`},
		{"o código, com avisos", CodegenResult{Code: "x", Language: "python", Warnings: []string{"a", "b"}}, `{"code":"x","language":"python","warnings":["a","b"]}`},
		{
			"o código com a lista de avisos vazia",
			CodegenResult{Code: "x", Language: "go", Warnings: []string{}},
			`{"code":"x","language":"go"}`,
		},
		{"o código com tudo vazio", CodegenResult{}, `{"code":"","language":""}`},

		{"o comando do cURL, sem nota", CurlExport{Command: "curl 'https://x'"}, `{"command":"curl 'https://x'"}`},
		{"o comando do cURL, com notas", CurlExport{Command: "curl", Notes: []string{"troque o caminho"}}, `{"command":"curl","notes":["troque o caminho"]}`},
		{"o comando do cURL com a lista de notas vazia", CurlExport{Command: "curl", Notes: []string{}}, `{"command":"curl"}`},
		{"o comando do cURL com tudo vazio", CurlExport{}, `{"command":""}`},
	}
	for _, c := range cases {
		if got := toJSON(t, c.v); got != c.want {
			t.Errorf("%s:\n     %s\nquer %s", c.name, got, c.want)
		}
	}
}

func TestCodegenPayloadJSON(t *testing.T) {
	const full = `{"target":"curl","requestId":"r1","draft":{"name":"rascunho","method":"GET","url":"http://x"},"environmentId":"e1","options":{"shell":"powershell"}}`
	var payload CodegenPayload
	dec := json.NewDecoder(bytes.NewReader([]byte(full)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if payload.Target != "curl" || payload.RequestID != "r1" || payload.EnvironmentID != "e1" || payload.Options.Shell != "powershell" {
		t.Errorf("corpo lido = %+v", payload)
	}
	if payload.Draft == nil || payload.Draft.Name != "rascunho" || payload.Draft.URL != "http://x" {
		t.Errorf("draft = %+v", payload.Draft)
	}

	var empty CodegenPayload
	if err := json.Unmarshal([]byte(`{}`), &empty); err != nil {
		t.Fatal(err)
	}
	if empty.Target != "" || empty.RequestID != "" || empty.Draft != nil || empty.EnvironmentID != "" || empty.Options.Shell != "" {
		t.Errorf("corpo vazio = %+v", empty)
	}

	b, err := json.Marshal(CodegenPayload{Target: "http", RequestID: "r1"})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(b), `{"target":"http","requestId":"r1","draft":null,"environmentId":"","options":{"shell":""}}`; got != want {
		t.Errorf("escrito = %s\n   quer %s", got, want)
	}

	// A mensagem de erro cita a struct anônima de options e vai na resposta da rota.
	err = json.Unmarshal([]byte(`{"options":7}`), &empty)
	const want = `json: cannot unmarshal number into Go struct field CodegenPayload.options of type struct { Shell string "json:\"shell\"" }`
	if err == nil || err.Error() != want {
		t.Errorf("opções de tipo errado = %v\n   quer %s", err, want)
	}
}
