package suiteengine

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

// Regras de conversão CSV compatíveis com csv-parse do Newman.
func TestParseCSVMatchesNewmanRules(t *testing.T) {
	cases := []struct {
		name, csv string
		want      []map[string]any
	}{
		{"exemplo do spike", "nome, idade ,cep,codigo,preco,obs\nAna,31,01310-100,007,1.50,\"diz \"\"oi\"\", e sai\"\n\"Bia\",\"31\",\"007\",0x10,1e5,\n",
			[]map[string]any{
				{"nome": "Ana", "idade": 31.0, "cep": "01310-100", "codigo": 7.0, "preco": 1.5, "obs": `diz "oi", e sai`},
				// 0x10 continua texto (diferente do Number() do JS/Newman).
				{"nome": "Bia", "idade": "31", "cep": "007", "codigo": "0x10", "preco": 100000.0, "obs": ""},
			}},
		{"bom e crlf", "\xEF\xBB\xBFa,b\r\n1,x\r\n", []map[string]any{{"a": 1.0, "b": "x"}}},
		{"quebra de linha entre aspas", "a,b\n\"linha 1\nlinha 2\",2\n", []map[string]any{{"a": "linha 1\nlinha 2", "b": 2.0}}},
		{"linha curta e coluna a mais", "a,b,c\n1\n1,2,3,4\n", []map[string]any{{"a": 1.0}, {"a": 1.0, "b": 2.0, "c": 3.0}}},
		{"tipos", "v\n007\n1e3\n1.50\n12abc\n\ntrue\n-0\n.5\n5.\nInfinity\n0b11\n+7\n",
			[]map[string]any{{"v": 7.0}, {"v": 1000.0}, {"v": 1.5}, {"v": "12abc"}, {"v": "true"}, {"v": 0.0}, {"v": 0.5}, {"v": 5.0}, {"v": "Infinity"}, {"v": "0b11"}, {"v": 7.0}}},
		{"vazio vira texto vazio", "a,b\n,x\n", []map[string]any{{"a": "", "b": "x"}}},
		{"espaços aparados só sem aspas", "a,b\n  x  , \" y \"\n", []map[string]any{{"a": "x", "b": " y "}}},
		{"espaço depois da aspa de fechamento", "a,b\n\"007\" ,z\nw,k\n", []map[string]any{{"a": "007", "b": "z"}, {"a": "w", "b": "k"}}},
		{"só cabeçalho", "a,b\n", []map[string]any{}},
		{"arquivo vazio", "", []map[string]any{}},
		{"aspa solta em campo sem aspas", "a\nx\"y\n", []map[string]any{{"a": `x"y`}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseCSV([]byte(tc.csv))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("ParseCSV =\n%#v\nquer\n%#v", got, tc.want)
			}
		})
	}
}

func TestParseJSONRequiresListOfObjects(t *testing.T) {
	got, err := ParseJSON([]byte("\xEF\xBB\xBF" + `[{"user":"alice","age":30,"tags":["a"],"active":true,"nada":null}]`))
	if err != nil {
		t.Fatal(err)
	}
	want := []map[string]any{{"user": "alice", "age": 30.0, "tags": []any{"a"}, "active": true, "nada": nil}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParseJSON = %#v", got)
	}
	for _, bad := range []string{`{"user":"alice"}`, `null`, `[1,2]`, `[{"a":1}, null]`, `"x"`} {
		if _, err := ParseJSON([]byte(bad)); !errors.Is(err, ErrDataNotList) {
			t.Errorf("ParseJSON(%s) = %v, quer ErrDataNotList", bad, err)
		}
	}
	if _, err := ParseJSON([]byte(`[{"a":`)); err == nil || errors.Is(err, ErrDataNotList) {
		t.Errorf("JSON quebrado deveria ser erro de sintaxe, veio %v", err)
	}
}

func TestParseDataDetectsFormatFromContent(t *testing.T) {
	jsonRows, err := ParseData([]byte(`[{"a":1}]`), "")
	if err != nil || jsonRows[0]["a"] != 1.0 {
		t.Fatalf("detecção de JSON: %v %v", jsonRows, err)
	}
	csvRows, err := ParseData([]byte("a\n1\n"), "")
	if err != nil || csvRows[0]["a"] != 1.0 {
		t.Fatalf("detecção de CSV: %v %v", csvRows, err)
	}
	// Formato explícito vence a detecção: um JSON lido como CSV vira texto.
	forced, err := ParseData([]byte("[1]\nx\n"), DataCSV)
	if err != nil || len(forced) != 1 {
		t.Fatalf("csv forçado: %v %v", forced, err)
	}
	if _, err := ParseData([]byte("a"), "xml"); err == nil {
		t.Error("formato desconhecido deveria ser erro")
	}
	if _, err := ParseData(make([]byte, MaxDataBytes+1), ""); err == nil {
		t.Error("arquivo grande demais deveria ser erro")
	}
}

func FuzzParseCSV(f *testing.F) {
	for _, s := range []string{"a,b\n1,2\n", "\"a\nb\",\"c\"\"d\" ,e\n", "\xEF\xBB\xBFx\r\n\"", ",,,\n\"\"\"\n"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		_, _ = ParseCSV([]byte(s)) // nunca entra em pânico
	})
}

// O teto de linhas e valores é conferido antes de montar qualquer linha.
func TestCheckDataSize(t *testing.T) {
	csvData := func(rows int, ending string) string {
		return "a\n" + strings.Repeat("1\n", rows-1) + "1" + ending
	}
	listData := func(items int) string {
		return "[" + strings.Repeat("{},", items-1) + "{}]"
	}
	cases := []struct {
		name, content, format string
		reject                bool
	}{
		{"CSV no limite, com quebra no fim", csvData(MaxDataRows, "\n"), DataCSV, false},
		{"CSV no limite, sem quebra no fim", csvData(MaxDataRows, ""), DataCSV, false},
		{"CSV com CRLF no limite", strings.ReplaceAll(csvData(MaxDataRows, "\n"), "\n", "\r\n"), DataCSV, false},
		{"CSV uma linha além", csvData(MaxDataRows+1, ""), DataCSV, true},
		{"CSV com quebras só em CR", "a\r" + strings.Repeat("1\r", MaxDataRows+1), "", true},
		{"CSV com valores demais", "a\n" + strings.Repeat(",", MaxDataCells), DataCSV, true},
		{"JSON no limite", listData(MaxDataRows), DataJSON, false},
		{"JSON um item além", listData(MaxDataRows + 1), DataJSON, true},
		{"JSON detectado sem formato", listData(MaxDataRows + 1), "", true},
		{"JSON com valores demais num item", `[{"a":[` + strings.Repeat("0,", MaxDataCells) + `0]}]`, DataJSON, true},
		{"JSON inválido fica para o leitor", `[{"a":`, DataJSON, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := CheckDataSize([]byte(tc.content), tc.format)
			if (err != nil) != tc.reject {
				t.Errorf("erro = %v, quer recusa %v", err, tc.reject)
			}
			if tc.reject && !errors.Is(err, ErrDataTooLarge) {
				t.Errorf("a recusa deveria ser ErrDataTooLarge: %v", err)
			}
		})
	}
}

// ParseData recusa arquivos pequenos em bytes que expandiriam para linhas demais.
func TestParseDataRejectsTooManyRows(t *testing.T) {
	huge := "a\n" + strings.Repeat("1\n", MaxDataRows+1)
	rows, err := ParseData([]byte(huge), "")
	if !errors.Is(err, ErrDataTooLarge) || rows != nil {
		t.Fatalf("ParseData = %d linhas, %v; quer ErrDataTooLarge", len(rows), err)
	}
	if !strings.Contains(err.Error(), "linhas") {
		t.Errorf("a mensagem deveria dizer qual teto passou: %v", err)
	}
}
