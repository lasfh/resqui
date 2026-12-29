package postman

import (
	"bytes"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// TestReadEnvironmentEnabledAndDisabled: as duas marcas desligam a linha —
// enabled: false (o que o aplicativo escreve) e disabled: true (o SDK) —, e
// linha sem marca nenhuma está ligada.
func TestReadEnvironmentEnabledAndDisabled(t *testing.T) {
	env, ws, err := ReadEnvironment(readFixture(t, "exemplo.postman_environment.json"))
	if err != nil {
		t.Fatal(err)
	}
	if env.Name != "Homologação" {
		t.Errorf("nome = %q", env.Name)
	}
	want := []shared.KeyValue{
		{Key: "baseUrl", Value: "https://api.exemplo.test", Enabled: true},
		{Key: "senha", Value: "{{cofre}}", Enabled: true, Secret: true},
		{Key: "contador", Value: "10", Enabled: true},
		{Key: "antiga", Value: "x"},
		{Key: "do-sdk", Value: "y"},
		{Key: "sem-tipo", Value: "z", Enabled: true},
	}
	if !reflect.DeepEqual(env.Variables, want) {
		t.Errorf("variáveis:\n got  %+v\n quer %+v", env.Variables, want)
	}
	// O 42 solto na lista não é variável, e a linha sem chave não tem como ser
	// usada: um aviso para cada, e o resto segue.
	if len(ws) != 2 || ws[0].Code != CodeVariableInvalid || ws[1].Code != CodeRowUnnamed {
		t.Errorf("avisos = %+v", ws)
	}
}

func TestReadGlobals(t *testing.T) {
	vars, ws, err := ReadGlobals(readFixture(t, "exemplo.postman_globals.json"))
	if err != nil {
		t.Fatal(err)
	}
	want := []shared.KeyValue{
		{Key: "empresa", Value: "Exemplo Ltda", Enabled: true},
		{Key: "flag", Value: "true"},
	}
	if !reflect.DeepEqual(vars, want) || len(ws) != 0 {
		t.Errorf("globais = %+v, avisos = %+v", vars, ws)
	}
}

func TestReadScopeForms(t *testing.T) {
	cases := []struct {
		name, raw string
		vars      int
		wantErr   string
	}{
		{"embrulhado pela API", `{"environment":{"name":"E","values":[{"key":"a","value":"1"}]}}`, 1, ""},
		{"lista solta", `[{"key":"a","value":"1"},{"key":"b","value":"2"}]`, 2, ""},
		{"com BOM", "\xEF\xBB\xBF" + `{"name":"E","values":[]}`, 0, ""},
		{"sem marca de escopo", `{"name":"E","values":[{"key":"a","value":"1"}]}`, 1, ""},
		{"globais no lugar de ambiente", `{"name":"G","values":[],"_postman_variable_scope":"globals"}`, 0, "variáveis globais"},
		{"sem values", `{"name":"E"}`, 0, "não traz a lista values"},
		{"não é JSON", `{"name":`, 0, "ler o arquivo de ambiente"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			env, _, err := ReadEnvironment([]byte(c.raw))
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Errorf("erro = %v, quer conter %q", err, c.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(env.Variables) != c.vars {
				t.Errorf("variáveis = %+v", env.Variables)
			}
		})
	}
	if _, _, err := ReadGlobals([]byte(`{"name":"E","values":[],"_postman_variable_scope":"environment"}`)); err == nil ||
		!strings.Contains(err.Error(), "de ambiente") {
		t.Errorf("ambiente lido como globais: %v", err)
	}
}

var fixedTime = time.Date(2026, 12, 11, 16, 18, 11, 521_000_000, time.UTC)

func checkGolden(t *testing.T, file string, got []byte) {
	t.Helper()
	if *updateGolden {
		if err := os.WriteFile(file, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("ler o arquivo dourado (gere com -atualizar): %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s mudou de forma; confira e regrave com -atualizar:\n%s", file, got)
	}
}

func TestWriteEnvironmentGoldenFile(t *testing.T) {
	env := portable.Environment{Name: "Local", Variables: []shared.KeyValue{
		{Key: "baseUrl", Value: "http://localhost:8080", Enabled: true},
		{Key: "token", Value: "{{cofre}}", Enabled: true, Secret: true},
		{Key: "velha", Value: "x", Description: "não usar"},
	}}
	b, err := WriteEnvironment(env, WriteOptions{ID: "e1", ExportedAt: fixedTime})
	if err != nil {
		t.Fatal(err)
	}
	checkGolden(t, "testdata/exportado.postman_environment.json", b)

	// Ida e volta.
	got, _, err := ReadEnvironment(b)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, env) {
		t.Errorf("ida e volta:\nfoi    %+v\nvoltou %+v", env, got)
	}
	if _, err := WriteEnvironment(portable.Environment{}, WriteOptions{}); err == nil {
		t.Error("ambiente sem nome deveria falhar")
	}
}

func TestWriteGlobalsGoldenFile(t *testing.T) {
	vars := []shared.KeyValue{{Key: "empresa", Value: "Exemplo <Ltda> & cia", Enabled: true}}
	b, err := WriteGlobals(vars, WriteOptions{ExportedAt: fixedTime, ExportedUsing: "Resqui/teste"})
	if err != nil {
		t.Fatal(err)
	}
	checkGolden(t, "testdata/exportado.postman_globals.json", b)

	got, _, err := ReadGlobals(b)
	if err != nil || !reflect.DeepEqual(got, vars) {
		t.Errorf("ida e volta = %+v, %v", got, err)
	}
	// E a detecção reconhece o que foi escrito.
	if d, err := portable.Detect(b); err != nil || d.Kind != portable.KindPostmanGlobals {
		t.Errorf("detecção = %+v, %v", d, err)
	}
}
