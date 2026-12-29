package script

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestScriptsEmpty(t *testing.T) {
	cases := []struct {
		name    string
		scripts Scripts
		want    bool
	}{
		{"sem nada", Scripts{}, true},
		{"só o de antes", Scripts{PreRequest: "pm.variables.set('a', 1)"}, false},
		{"só o de depois", Scripts{Test: "pm.test('ok', function () {})"}, false},
		{"os dois", Scripts{PreRequest: "a()", Test: "b()"}, false},
		// O que sobra de um editor que alguém limpou não é script.
		{"só espaços e quebras de linha", Scripts{PreRequest: " \n\t", Test: "\r\n"}, true},
		// Comentário é código: decidir que ele não faz nada é com quem executa.
		{"só um comentário", Scripts{Test: "// depois eu escrevo"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.scripts.Empty(); got != c.want {
				t.Errorf("Empty() = %v, queria %v", got, c.want)
			}
		})
	}
}

func TestScriptPhases(t *testing.T) {
	if PhasePreRequest != "prerequest" || PhaseTest != "test" {
		t.Errorf("fases = %q e %q, queria prerequest e test", PhasePreRequest, PhaseTest)
	}
}

func TestScriptTypesJSON(t *testing.T) {
	t.Run("Scripts", func(t *testing.T) {
		roundTrip(t, Scripts{}, `{}`)
		roundTrip(t,
			Scripts{PreRequest: "pm.variables.set('a', 1)", Test: "pm.test('ok', function () {})"},
			`{"preRequest":"pm.variables.set('a', 1)","test":"pm.test('ok', function () {})"}`)
	})

	t.Run("TestResult", func(t *testing.T) {
		roundTrip(t, TestResult{}, `{"name":"","passed":false}`)
		roundTrip(t,
			TestResult{Name: "status é 200", Passed: true, Phase: PhaseTest},
			`{"name":"status é 200","passed":true,"phase":"test"}`)
		roundTrip(t,
			TestResult{Name: "tem id", Error: "expected undefined to exist", Phase: PhaseTest},
			`{"name":"tem id","passed":false,"error":"expected undefined to exist","phase":"test"}`)
		roundTrip(t,
			TestResult{Name: "fica para depois", Skipped: true, Phase: PhasePreRequest},
			`{"name":"fica para depois","passed":false,"skipped":true,"phase":"prerequest"}`)
	})

	t.Run("ConsoleEntry", func(t *testing.T) {
		// elapsedMs aparece mesmo zerado: a primeira linha de um script pode
		// muito bem ser escrita no instante zero.
		roundTrip(t, ConsoleEntry{}, `{"level":"","message":"","elapsedMs":0}`)
		roundTrip(t,
			ConsoleEntry{Level: "warn", Message: "resposta sem id", Phase: PhaseTest, ElapsedMS: 41.5},
			`{"level":"warn","message":"resposta sem id","phase":"test","elapsedMs":41.5}`)
	})

	t.Run("VariableRef", func(t *testing.T) {
		roundTrip(t, VariableRef{Scope: "environment", Key: "token"}, `{"scope":"environment","key":"token"}`)
		roundTrip(t, VariableRef{Scope: "globals", Key: "antiga", Unset: true}, `{"scope":"globals","key":"antiga","unset":true}`)
	})

	t.Run("ScriptReport", func(t *testing.T) {
		roundTrip(t, ScriptReport{}, `{}`)
		roundTrip(t,
			ScriptReport{
				PreRequestError: "ReferenceError: assinar is not defined",
				TestError:       "tempo esgotado",
				Skipped:         true,
				Changes:         []VariableRef{{Scope: "collection", Key: "pedidoId"}, {Scope: "environment", Key: "token", Unset: true}},
				DurationMS:      3.25,
				Warnings:        []string{"nenhum ambiente selecionado: pm.environment.set não tem onde gravar"},
			},
			`{"preRequestError":"ReferenceError: assinar is not defined","testError":"tempo esgotado","skipped":true,`+
				`"changes":[{"scope":"collection","key":"pedidoId"},{"scope":"environment","key":"token","unset":true}],`+
				`"durationMs":3.25,"warnings":["nenhum ambiente selecionado: pm.environment.set não tem onde gravar"]}`)
	})

	t.Run("ScriptErrorAt", func(t *testing.T) {
		// Linha e coluna aparecem mesmo zeradas: a interface lê sempre as
		// quatro chaves, e zero é "sem posição".
		roundTrip(t, ScriptErrorAt{Level: ScriptLevelFolder, Name: "Pedidos"},
			`{"level":"folder","name":"Pedidos","line":0,"column":0}`)
		roundTrip(t,
			ScriptReport{
				PreRequestError:   "prerequest · pasta Pedidos: TypeError: x (linha 3, coluna 7)",
				PreRequestErrorAt: &ScriptErrorAt{Level: ScriptLevelFolder, Name: "Pedidos", Line: 3, Column: 7},
				TestErrorAt:       &ScriptErrorAt{Level: ScriptLevelRequest, Name: "Criar"},
			},
			`{"preRequestError":"prerequest · pasta Pedidos: TypeError: x (linha 3, coluna 7)",`+
				`"preRequestErrorAt":{"level":"folder","name":"Pedidos","line":3,"column":7},`+
				`"testErrorAt":{"level":"request","name":"Criar","line":0,"column":0}}`)
	})

}

func marshalJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("codificar: %v", err)
	}
	return string(b)
}

func decodeStrict(t *testing.T, raw string, dst any) {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		t.Fatalf("decodificar %s: %v", raw, err)
	}
}

func roundTrip[T any](t *testing.T, value T, want string) {
	t.Helper()
	if got := marshalJSON(t, value); got != want {
		t.Errorf("JSON = %s\nqueria %s", got, want)
	}
	var decoded T
	decodeStrict(t, want, &decoded)
	if !reflect.DeepEqual(decoded, value) {
		t.Errorf("voltou %+v\nqueria %+v", decoded, value)
	}
}
