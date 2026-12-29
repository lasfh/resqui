package assets

import (
	"io/fs"
	"testing"
)

// TestDist verifica a coerência entre o que foi embutido e o que é anunciado:
// ou há um index.html servível, ou Dist avisa que o frontend não está presente.
func TestDist(t *testing.T) {
	dist, ok := Dist()
	if !ok {
		if _, err := fs.Stat(embedded, "dist/index.html"); err == nil {
			t.Error("há um index.html embutido, mas Dist() diz que não")
		}
		t.Skip("binário compilado sem build do frontend")
	}
	if _, err := fs.Stat(dist, "index.html"); err != nil {
		t.Errorf("Dist() disse ok, mas index.html não abre: %v", err)
	}
}
