package portable

import (
	"encoding/json"
	"strings"
	"testing"
)

// A chave da operação viaja do conversor até o modelo, e não entra nem sai
// por arquivo: nem na exportação, nem num arquivo do Resqui que a traga.
func TestSourceKeyNotSerializedInFile(t *testing.T) {
	n := Node{Type: TypeRequest, Name: "r", Method: "GET", URL: "/x", SourceKey: "GET /x"}
	r := n.ToRequest()
	if r.SourceKey != "GET /x" {
		t.Errorf("ToRequest perdeu a chave: %q", r.SourceKey)
	}
	b, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "GET /x") {
		t.Errorf("a chave saiu no JSON: %s", b)
	}
	if exported := RequestNode(&r); exported.SourceKey != "" {
		t.Errorf("RequestNode levou a chave: %q", exported.SourceKey)
	}
	doc, err := Decode([]byte(`{"format":"` + Format + `","name":"c","items":[{"type":"request","name":"r","sourceKey":"GET /forjada","SourceKey":"GET /forjada"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if doc.Items[0].SourceKey != "" {
		t.Errorf("o arquivo escreveu a chave: %q", doc.Items[0].SourceKey)
	}
}
