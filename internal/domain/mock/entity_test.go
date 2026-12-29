package mock

import (
	"strings"
	"testing"
)

func TestUniqueName(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		base     string
		existing []string
		want     string
	}{
		{
			name: "base livre retorna ela mesma aparada",
			base: "  Novo mock  ",
			want: "Novo mock",
		},
		{
			name:     "base ocupada ganha sufixo 2",
			base:     "Novo mock",
			existing: []string{"Novo mock"},
			want:     "Novo mock 2",
		},
		{
			name:     "pula sufixos ja usados com espacos",
			base:     "Novo mock",
			existing: []string{" Novo mock ", "Novo mock 2", "Outro"},
			want:     "Novo mock 3",
		},
		{
			name:     "preenche lacuna no meio",
			base:     "Novo mock",
			existing: []string{"Novo mock", "Novo mock 3"},
			want:     "Novo mock 2",
		},
		{
			name:     "base vazia usa Mock",
			base:     "   ",
			existing: []string{"Mock"},
			want:     "Mock 2",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := UniqueName(c.base, c.existing); got != c.want {
				t.Errorf("UniqueName(%q, %q) = %q, quer %q", c.base, c.existing, got, c.want)
			}
		})
	}
}

func TestMockValidate(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		m       Mock
		errText string
	}{
		{name: "valido fixo", m: Mock{Name: "listar"}},
		{name: "valido codigo", m: Mock{Name: "criar", Kind: MockKindCode, Code: "function handle(){}"}},
		{name: "nome vazio", m: Mock{Name: ""}, errText: "informe o nome do mock"},
		{name: "nome so espacos", m: Mock{Name: "   \t  "}, errText: "informe o nome do mock"},
		{name: "tipo desconhecido tem prioridade", m: Mock{Kind: "lua"}, errText: `tipo de mock desconhecido: "lua"`},
		{
			name:    "codigo acima do teto tem prioridade",
			m:       Mock{Kind: MockKindCode, Code: strings.Repeat("a", MaxMockCodeBytes+1)},
			errText: "o código do mock passa do limite",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			err := c.m.Validate()
			if c.errText == "" {
				if err != nil {
					t.Fatalf("erro inesperado: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.errText) {
				t.Errorf("Validate() = %v, quer conter %q", err, c.errText)
			}
		})
	}
}

func TestMockSanitizedTrimName(t *testing.T) {
	t.Parallel()

	got := Mock{Name: "  Listar pedidos  ", Method: " get "}.Sanitized()
	if got.Name != "Listar pedidos" {
		t.Errorf("Name = %q, quer %q", got.Name, "Listar pedidos")
	}
	if got.Method != "GET" {
		t.Errorf("Method = %q, quer %q", got.Method, "GET")
	}
}
