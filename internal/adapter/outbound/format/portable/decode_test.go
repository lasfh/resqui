package portable

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
)

func TestDecodeValidatesFormat(t *testing.T) {
	cases := []struct {
		name, doc, wantErr string
	}{
		{"versão 3", `{"format":"resqui/collection@3","name":"X","items":[]}`, ""},
		{"versão 2", `{"format":"resqui/collection@2","name":"X","items":[]}`, ""},
		{"versão 1", `{"format":"resqui/collection@1","name":"X","items":[]}`, ""},
		{"sem format", `{"name":"X","items":[]}`, ""},
		{"versão mais nova", `{"format":"resqui/collection@4","name":"X","items":[]}`, "versão mais nova do Resqui"},
		{"versão que não é número", `{"format":"resqui/collection@dois","name":"X","items":[]}`, "formato de arquivo desconhecido"},
		{"versão zero", `{"format":"resqui/collection@0","name":"X","items":[]}`, "formato de arquivo desconhecido"},
		{"outro formato", `{"format":"insomnia","name":"X","items":[]}`, "formato de arquivo desconhecido"},
		{"sem nome", `{"format":"resqui/collection@2","name":"  ","items":[]}`, "não tem nome"},
		{"json quebrado", `{"format":`, "ler a coleção do Resqui"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Decode([]byte(tc.doc))
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("erro inesperado: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("erro = %v, quer conter %q", err, tc.wantErr)
			}
		})
	}
}

// TestDecodePartialOptionsStartFromDefaults: um "options" com só o timeout não
// pode desligar o followRedirects que não veio no arquivo.
func TestDecodePartialOptionsStartFromDefaults(t *testing.T) {
	c, err := Decode([]byte(`{"format":"resqui/collection@2","name":"X","options":{"timeoutSeconds":5},"items":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	want := collection.DefaultRunOptions()
	want.TimeoutSeconds = 5
	if got := c.ToCollection().Options; got != want {
		t.Errorf("opções = %+v, quer %+v", got, want)
	}

	withoutOpts, err := Decode([]byte(`{"format":"resqui/collection@2","name":"X","items":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := withoutOpts.ToCollection().Options; got != collection.DefaultRunOptions() {
		t.Errorf("sem options = %+v, quer os padrões", got)
	}
}

// TestDecodeReadsVersion1File usa a forma de um arquivo exportado pela
// versão anterior: os campos novos ficam vazios, e a pasta sem auth herda.
func TestDecodeReadsVersion1File(t *testing.T) {
	c, err := Decode([]byte(`{
	  "format": "resqui/collection@1",
	  "name": "Forma",
	  "auth": {"type": "basic", "username": "u", "password": "p"},
	  "items": [
	    {"type": "folder", "name": "p", "description": "dp", "headers": [{"key": "X-P", "value": "1", "enabled": true}], "children": [
	      {"type": "request", "name": "r", "method": "POST", "url": "http://x/{{id}}",
	       "body": {"mode": "binary", "fileId": "abc"}, "auth": {"type": "inherit"}}
	    ]}
	  ]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if warnings, err := Validate(c); err != nil || len(warnings) != 0 {
		t.Fatalf("Validate = %v, %v", warnings, err)
	}
	folder := c.Items[0].ToFolder()
	if folder.Auth.Type != collection.AuthInherit || !folder.Scripts.Empty() || len(folder.Headers) != 1 {
		t.Errorf("pasta = %+v", folder)
	}
	req := c.Items[0].Children[0].ToRequest()
	if req.Body.Mode != collection.BodyBinary || req.Body.FileID != "abc" || req.Auth.Type != collection.AuthInherit {
		t.Errorf("requisição = %+v", req)
	}
	if req.PathVariables == nil || req.Examples == nil || req.Headers == nil {
		t.Errorf("listas deveriam vir vazias, não nulas: %+v", req)
	}
}

func TestValidateRejectsUnknownTypeWithPath(t *testing.T) {
	c := Collection{Name: "X", Items: []Node{
		{Type: TypeFolder, Name: "Pasta", Children: []Node{{Type: "coisa", Name: "Item"}}},
	}}
	_, err := Validate(c)
	if err == nil || !strings.Contains(err.Error(), `"Pasta/Item"`) || !strings.Contains(err.Error(), `"coisa"`) {
		t.Errorf("erro = %v", err)
	}
}

func TestValidateLimitsDepth(t *testing.T) {
	node := Node{Type: TypeRequest, Name: "fundo"}
	for i := range MaxDepth + 1 {
		node = Node{Type: TypeFolder, Name: fmt.Sprint("p", i), Children: []Node{node}}
	}
	if _, err := Validate(Collection{Name: "X", Items: []Node{node}}); err == nil || !strings.Contains(err.Error(), "níveis") {
		t.Errorf("erro = %v, quer recusa por profundidade", err)
	}

	shallow := Node{Type: TypeRequest, Name: "fundo"}
	for i := range MaxDepth - 1 {
		shallow = Node{Type: TypeFolder, Name: fmt.Sprint("p", i), Children: []Node{shallow}}
	}
	if _, err := Validate(Collection{Name: "X", Items: []Node{shallow}}); err != nil {
		t.Errorf("profundidade no limite deveria passar: %v", err)
	}
}

// TestValidateWarnsOnExamplesOverLimit: o corte é do modelo, o aviso é daqui;
// os dois precisam concordar.
func TestValidateWarnsOnExamplesOverLimit(t *testing.T) {
	examples := make([]collection.Example, collection.MaxExamples+3)
	for i := range examples {
		examples[i] = collection.Example{Name: fmt.Sprint("e", i), Status: 200}
	}
	examples[0].Body = strings.Repeat("a", collection.MaxExampleBodyBytes+1)
	c := Collection{Name: "X", Items: []Node{
		{Type: TypeFolder, Name: "P", Children: []Node{{Type: TypeRequest, Name: "R", Examples: examples}}},
		{Type: TypeRequest, Name: "Ok", Examples: examples[1:2]},
	}}
	warnings, err := Validate(c)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 {
		t.Fatalf("avisos = %+v, quer um só", warnings)
	}
	w := warnings[0]
	if w.Code != CodeExamplesTruncated || w.Path != "P/R" || !strings.Contains(w.Message, "50") {
		t.Errorf("aviso = %+v", w)
	}
	req := c.Items[0].Children[0].ToRequest()
	if len(req.Examples) != collection.MaxExamples || len(req.Examples[0].Body) > collection.MaxExampleBodyBytes {
		t.Errorf("a gravação deveria cortar: %d exemplos, corpo de %d bytes", len(req.Examples), len(req.Examples[0].Body))
	}
	if len(c.Items[0].Children[0].Examples[0].Body) != collection.MaxExampleBodyBytes+1 {
		t.Error("ToRequest não pode alterar o nó de origem")
	}
}

func TestMessagesNeverNil(t *testing.T) {
	if got, _ := json.Marshal(Messages(nil)); string(got) != "[]" {
		t.Errorf("Messages(nil) = %s, quer []", got)
	}
	ws := []Warning{{Code: "a", Message: "um"}, {Code: "b", Message: "dois"}}
	if got := strings.Join(Messages(ws), "|"); got != "um|dois" {
		t.Errorf("Messages = %q", got)
	}
}
