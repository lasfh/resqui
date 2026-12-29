package portable

import (
	"fmt"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/mock"
)

// Os mocks com código do arquivo passam pelos mesmos tetos do mock gravado
// pela interface; acima deles o arquivo inteiro é recusado.
func TestValidateAppliesCodeMockLimits(t *testing.T) {
	large := strings.Repeat("a", mock.MaxMockCodeBytes)
	var heavy []Mock
	for i := range mock.MaxMockCodeTotalBytes/mock.MaxMockCodeBytes + 1 {
		heavy = append(heavy, Mock{Name: fmt.Sprintf("m-%d", i), Kind: mock.MockKindCode, Code: large})
	}
	cases := []struct {
		name string
		col  Collection
		ok   bool
	}{
		{"código no teto", Collection{Mocks: []Mock{{Name: "m", Kind: mock.MockKindCode, Code: large}}, MockSeed: `{"a":[]}`}, true},
		{"tipo desconhecido", Collection{Mocks: []Mock{{Name: "x", Kind: "lua"}}}, false},
		{"código acima do teto", Collection{Mocks: []Mock{{Name: "m", Kind: mock.MockKindCode, Code: large + "a"}}}, false},
		{"soma acima do teto", Collection{Mocks: heavy}, false},
		{"estado que não é objeto", Collection{MockSeed: "[1]"}, false},
		// Código num mock de resposta fixa não conta: a gravação o descarta.
		{"código em resposta fixa", Collection{Mocks: []Mock{{Name: "m", Code: large + large}}}, true},
		{"mock sem nome", Collection{Mocks: []Mock{{Name: "  "}}}, false},
		{"mocks com nome repetido", Collection{Mocks: []Mock{{Name: "dup"}, {Name: " dup "}}}, false},
	}
	for _, tc := range cases {
		_, err := Validate(tc.col)
		if (err == nil) != tc.ok {
			t.Errorf("%s: Validate = %v, quer ok=%v", tc.name, err, tc.ok)
		}
	}
}
