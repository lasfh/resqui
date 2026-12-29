package portable

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

// O aviso montado com NewWarning guarda a frase em português no Message e a
// devolve no idioma pedido por Localized e Localize, sem mexer em Code e Path
// nem no JSON.
func TestNewWarningLocalized(t *testing.T) {
	w := NewWarning(CodeFlowStepMissing, "A/B", i18n.Errorf("tipo de item desconhecido em %q: %q", "A/B", "x"))
	if w.Message != `tipo de item desconhecido em "A/B": "x"` {
		t.Fatalf("Message = %q", w.Message)
	}
	want := map[i18n.Locale]string{
		i18n.PtBR: `tipo de item desconhecido em "A/B": "x"`,
		i18n.En:   `unknown item type in "A/B": "x"`,
		i18n.Es:   `tipo de elemento desconocido en "A/B": "x"`,
	}
	for l, expected := range want {
		got := w.Localized(l)
		if got.Message != expected || got.Code != w.Code || got.Path != w.Path {
			t.Errorf("%s: %+v", l, got)
		}
	}
	// O original não muda: Localized trabalha numa cópia.
	if w.Message != want[i18n.PtBR] {
		t.Errorf("o aviso original mudou: %q", w.Message)
	}
	b, err := json.Marshal(w.Localized(i18n.En))
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `{"code":"flow.step-missing","path":"A/B","message":"unknown item type in \"A/B\": \"x\""}` {
		t.Errorf("JSON = %s", b)
	}
}

// O aviso montado à mão não tem o que traduzir e sai como está; a lista nula
// continua nula e a vazia, vazia.
func TestLocalizePreservesListAndLiteralWarning(t *testing.T) {
	if Localize(nil, i18n.En) != nil {
		t.Error("lista nula virou não nula")
	}
	if got := Localize([]Warning{}, i18n.En); got == nil || len(got) != 0 {
		t.Errorf("lista vazia = %#v", got)
	}
	literal := Warning{Code: "a", Message: "um"}
	if got := Localize([]Warning{literal}, i18n.Es); got[0] != literal {
		t.Errorf("aviso literal mudou: %+v", got[0])
	}
}

// O aviso de exemplos cortados tem uma frase inteira para cada combinação, com
// o português idêntico ao de antes.
func TestValidateExamplesWarningLocalized(t *testing.T) {
	examples := make([]collection.Example, collection.MaxExamples+2)
	examples[0].Body = strings.Repeat("x", collection.MaxExampleBodyBytes+1)
	c := Collection{Name: "C", Items: []Node{{Type: TypeRequest, Name: "R", Examples: examples}}}
	ws, err := Validate(c)
	if err != nil || len(ws) != 1 {
		t.Fatalf("avisos = %+v, err = %v", ws, err)
	}
	want := map[i18n.Locale]string{
		i18n.PtBR: `Em "R", só os primeiros 50 de 52 exemplos foram guardados e 1 corpo(s) de exemplo foram cortados em 1024 KiB.`,
		i18n.En:   `In "R", only the first 50 of 52 examples were kept; example bodies truncated to 1024 KiB: 1.`,
		i18n.Es:   `En "R", solo se guardaron los primeros 50 de 52 ejemplos; cuerpos de ejemplo truncados a 1024 KiB: 1.`,
	}
	for l, expected := range want {
		if got := ws[0].Localized(l).Message; got != expected {
			t.Errorf("%s:\n got %q\nquer %q", l, got, expected)
		}
	}
}

// Os erros do formato continuam com o mesmo Error() e saem traduzidos.
func TestFormatErrorsLocalized(t *testing.T) {
	_, err := Decode([]byte(`{"format":"resqui/collection@99","name":"C"}`))
	if err == nil {
		t.Fatal("sem erro")
	}
	want := map[i18n.Locale]string{
		i18n.PtBR: err.Error(),
		i18n.En:   "the file is from a newer version of Resqui (format resqui/collection@99); update Resqui to import it",
		i18n.Es:   "el archivo es de una versión más reciente de Resqui (formato resqui/collection@99); actualiza Resqui para importarlo",
	}
	if !strings.HasPrefix(want[i18n.PtBR], "o arquivo é de uma versão mais nova do Resqui") {
		t.Fatalf("Error() = %q", err)
	}
	for l, expected := range want {
		if got := i18n.Localize(err, l); got != expected {
			t.Errorf("%s: %q", l, got)
		}
	}

	_, err = Detect([]byte("\x00\x01 não é nada"))
	if !errors.Is(err, ErrNotStructured) {
		t.Fatalf("Detect: %v", err)
	}
	if got := i18n.Localize(err, i18n.En); got != "the file is not valid JSON or YAML" {
		t.Errorf("en: %q", got)
	}
}
