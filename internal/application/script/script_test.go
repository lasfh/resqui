package script

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/script"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/variable"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

func TestCheck(t *testing.T) {
	cases := []struct {
		name string
		code string
		want dto.CheckResult
	}{
		{"vazio é válido", "", dto.CheckResult{OK: true}},
		{"só espaços e quebras de linha é válido", "  \n\t ", dto.CheckResult{OK: true}},
		{"válido", "pm.test('x', () => pm.expect(1).to.eql(1))", dto.CheckResult{OK: true}},
		{"return e await no nível de cima valem, como no Postman", "await 1\nreturn 2", dto.CheckResult{OK: true}},
		{
			"erro de sintaxe, com a posição", "\n\n   )",
			dto.CheckResult{Error: &dto.ScriptError{Name: "SyntaxError", Message: "Unexpected token )", Line: 3, Column: 4}},
		},
		{
			"erro de sintaxe na primeira linha", "let x = ;",
			dto.CheckResult{Error: &dto.ScriptError{Name: "SyntaxError", Message: "Unexpected token ;", Line: 1, Column: 9}},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			result, err := NewService().Check(t.Context(), c.code)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(result, c.want) {
				t.Errorf("resultado = %+v (erro %+v)\nquer        %+v (erro %+v)", result, result.Error, c.want, c.want.Error)
			}
		})
	}
}

func TestCheckReturnsSandboxError(t *testing.T) {
	const code = "const a = 1\nconst b = (\n"
	fromSandbox := script.CheckContext(t.Context(), code)
	if fromSandbox == nil {
		t.Fatal("o sandbox aceitou o script que não compila")
	}
	result, err := NewService().Check(t.Context(), code)
	if err != nil {
		t.Fatal(err)
	}
	want := dto.ScriptError{Name: fromSandbox.Name, Message: fromSandbox.Message, Line: fromSandbox.Line, Column: fromSandbox.Column}
	if result.OK || result.Error == nil || *result.Error != want {
		t.Errorf("resultado = %+v (erro %+v), quer ok falso com %+v", result, result.Error, want)
	}
}

// Recusa scripts acima do teto do sandbox antes de compilar, no idioma do pedido.
func TestCheckRejectsOversizedScript(t *testing.T) {
	atLimit := "//" + strings.Repeat("a", script.MaxCodeSize-2)
	result, err := NewService().Check(t.Context(), atLimit)
	if err != nil || !result.OK || result.Error != nil {
		t.Errorf("o script do tamanho do teto = %+v, %v; quer ok", result, err)
	}

	for _, code := range []string{atLimit + "a", strings.Repeat(" ", script.MaxCodeSize+1)} {
		result, err = NewService().Check(t.Context(), code)
		if err == nil {
			t.Fatalf("o script de %d bytes passou: %+v", len(code), result)
		}
		if got := apperr.KindOf(err); got != apperr.TooLarge {
			t.Errorf("tipo = %d, quer TooLarge", got)
		}
		if result.OK || result.Error != nil {
			t.Errorf("recusado, e devolveu %+v", result)
		}
		for locale, want := range map[i18n.Locale]string{
			i18n.PtBR: "o script passa do limite de 1 MiB",
			i18n.En:   "the script exceeds the 1 MiB limit",
			i18n.Es:   "el script supera el límite de 1 MiB",
		} {
			if got := i18n.Localize(err, locale); got != want {
				t.Errorf("em %s = %q, quer %q", locale, got, want)
			}
		}
	}
}

// O limite é contado em bytes (como no sandbox), não em runas.
func TestCheckCountsLimitInBytes(t *testing.T) {
	atLimit := "//" + strings.Repeat("é", (script.MaxCodeSize-2)/2)
	if len(atLimit) != script.MaxCodeSize {
		t.Fatalf("o script de letras de dois bytes tem %d bytes, quer os %d do teto", len(atLimit), script.MaxCodeSize)
	}
	result, err := NewService().Check(t.Context(), atLimit)
	if err != nil || !result.OK || result.Error != nil {
		t.Errorf("o script de letras de dois bytes do tamanho do teto = %+v, %v; quer ok", result, err)
	}

	over := atLimit + "é"
	result, err = NewService().Check(t.Context(), over)
	if err == nil {
		t.Fatalf("o script de %d bytes passou, com %d letras: %+v (erro %+v)", len(over), len([]rune(over)), result, result.Error)
	}
	if got := apperr.KindOf(err); got != apperr.TooLarge {
		t.Errorf("tipo = %d, quer TooLarge", got)
	}
	if result.OK || result.Error != nil {
		t.Errorf("recusado, e devolveu %+v", result)
	}
}

// Cada chamada retorna uma cópia independente da lista de variáveis dinâmicas.
func TestDynamicVariables(t *testing.T) {
	names, err := NewService().DynamicVariables(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(names, variable.DynamicNames()) {
		t.Errorf("as dinâmicas não são as da expansão: %q", names)
	}
	if !slices.Contains(names, "$guid") || !slices.Contains(names, "$timestamp") || !slices.IsSorted(names) {
		t.Errorf("faltam $guid e $timestamp, ou a lista saiu fora de ordem: %q", names)
	}
	names[0] = "mexida"
	if other, _ := NewService().DynamicVariables(t.Context()); other[0] == "mexida" {
		t.Error("a lista entregue é a mesma a cada chamada: quem mexe nela mexe na de todos")
	}
}
