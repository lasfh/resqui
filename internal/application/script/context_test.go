package script

import (
	"context"
	"testing"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Garante que contexto cancelado ou em outro idioma não altera Check nem
// DynamicVariables: a compilação é rápida e o teto é checado antes do sandbox.
func TestContextDoesNotChangeResult(t *testing.T) {
	canceled, cancel := context.WithCancel(i18n.WithLocale(t.Context(), i18n.Es))
	cancel()

	for _, code := range []string{"pm.test('x', () => {})", "let x = ;"} {
		normal, err := NewService().Check(t.Context(), code)
		if err != nil {
			t.Fatal(err)
		}
		withCanceled, err := NewService().Check(canceled, code)
		if err != nil {
			t.Fatalf("com o contexto caído a conferência falhou: %v", err)
		}
		if normal.OK != withCanceled.OK || (normal.Error == nil) != (withCanceled.Error == nil) ||
			(normal.Error != nil && *normal.Error != *withCanceled.Error) {
			t.Errorf("%q: com o contexto caído = %+v (erro %+v), sem ele = %+v (erro %+v)", code, withCanceled, withCanceled.Error, normal, normal.Error)
		}
	}

	names, err := NewService().DynamicVariables(canceled)
	if err != nil || len(names) == 0 {
		t.Errorf("com o contexto caído as dinâmicas = %d nomes, %v", len(names), err)
	}
}
