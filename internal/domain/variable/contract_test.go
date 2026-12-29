package variable_test

import (
	"math/rand/v2"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/domain/variable"
)

// Fixa em tempo de compilação as assinaturas consumidas pelos outros pacotes
// (httpclient, engine e sandbox de scripts em pm.variables.replaceIn).
var (
	_ func(string, variable.Lookup) string                       = variable.Expand
	_ func(string) []string                                      = variable.References
	_ func(any) string                                           = variable.Stringify
	_ func() []string                                            = variable.DynamicNames
	_ func(variable.Lookup, *variable.Generator) variable.Lookup = variable.WithDynamic
	_ func(*variable.Generator, string) (string, bool)           = (*variable.Generator).Generate
	_ variable.Lookup                                            = func(name string) (value string, ok bool) { return "", false }
	_                                                            = variable.Generator{Rand: (*rand.Rand)(nil), Now: (func() time.Time)(nil)}
	_ interface{ Generate(string) (string, bool) }               = (*variable.Generator)(nil) // o DynamicVars do sandbox
	_ [variable.MaxPasses]struct{}                               = [19]struct{}{}             // o limite é o do Postman
)

func TestZeroGeneratorSatisfiesGeneratorInterface(t *testing.T) {
	// Quem consome declara a interface; o valor zero tem de servir nela sem
	// construtor nenhum.
	var gen interface {
		Generate(name string) (value string, ok bool)
	} = new(variable.Generator)
	if v, ok := gen.Generate("$randomBoolean"); !ok || (v != "true" && v != "false") {
		t.Errorf("Generate($randomBoolean) = %q, %v", v, ok)
	}
}
