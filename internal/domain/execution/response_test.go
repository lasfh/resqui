package execution

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestResponseWarningsJSON(t *testing.T) {
	t.Parallel()

	var empty Response
	b, err := json.Marshal(empty)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "warnings") {
		t.Errorf("sem aviso, a chave não devia aparecer: %s", b)
	}
	b, err = json.Marshal(Response{Warnings: []string{"codificação br não suportada"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"warnings":["codificação br não suportada"]`) {
		t.Errorf("o aviso do transporte devia ir em warnings: %s", b)
	}
}
