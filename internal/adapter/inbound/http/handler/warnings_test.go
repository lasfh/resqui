package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

func TestWarningsHeaderIsASCIIAndTruncated(t *testing.T) {
	few := []portable.Warning{{Code: "x.y", Path: "Pasta/Requisição 😀", Message: "ação <b>"}}
	text := warningsToASCII(i18n.PtBR, few)
	var back []portable.Warning
	if err := json.Unmarshal([]byte(text), &back); err != nil || len(back) != 1 || back[0] != few[0] {
		t.Fatalf("ida e volta falhou: %v %+v (%s)", err, back, text)
	}
	for _, c := range text {
		if c >= utf8.RuneSelf {
			t.Fatalf("caractere fora do ASCII: %s", text)
		}
	}
	// Acima do BMP, usa par substituto.
	if !strings.Contains(text, `Requisi\u00e7\u00e3o \ud83d\ude00`) {
		t.Errorf("escape fora do esperado: %s", text)
	}
	if warningsToASCII(i18n.PtBR, nil) != "[]" {
		t.Errorf("lista vazia = %q, quer []", warningsToASCII(i18n.PtBR, nil))
	}

	many := make([]portable.Warning, 500)
	for i := range many {
		many[i] = portable.Warning{Code: "a.b", Message: strings.Repeat("ã", 200)}
	}
	text = warningsToASCII(i18n.PtBR, many)
	if len(text) > maxWarningHeaderBytes {
		t.Errorf("header com %d bytes, teto %d", len(text), maxWarningHeaderBytes)
	}
	if err := json.Unmarshal([]byte(text), &back); err != nil {
		t.Fatal(err)
	}
	last := back[len(back)-1]
	if last.Code != codeWarningsTruncated || !strings.Contains(last.Message, "mais") {
		t.Errorf("faltou o resumo do corte: %+v", last)
	}
	// O corte não pode mutar o slice original.
	if len(many) != 500 || many[len(many)-1].Code != "a.b" {
		t.Error("o corte mexeu na lista de quem chamou")
	}
}

func TestWarningsTruncationSummaryAllLocales(t *testing.T) {
	many := make([]portable.Warning, MaxWarningsInHeader+1)
	for i := range many {
		many[i] = portable.Warning{Code: "a.b", Message: "x"}
	}
	for l, want := range map[i18n.Locale]string{
		i18n.PtBR: "mais 1 aviso(s) não couberam na resposta.",
		i18n.En:   "Warnings that did not fit in the response: 1.",
		i18n.Es:   "Advertencias que no cupieron en la respuesta: 1.",
	} {
		var list []portable.Warning
		if err := json.Unmarshal([]byte(warningsToASCII(l, many)), &list); err != nil {
			t.Fatal(err)
		}
		if len(list) != MaxWarningsInHeader+1 {
			t.Fatalf("em %s: %d avisos no header, quer %d e o resumo", l, len(list), MaxWarningsInHeader)
		}
		if last := list[len(list)-1]; last.Code != codeWarningsTruncated || last.Message != want {
			t.Errorf("em %s: resumo = %+v, quer %q", l, last, want)
		}
	}
}

// WriteWarnings sempre grava o header (mesmo vazio) para diferenciar ausência
// de avisos de um servidor antigo.
func TestWriteWarnings(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteWarnings(rec, newRequest(http.MethodPost, "", i18n.PtBR), nil)
	if got, ok := rec.Header()[WarningsHeader]; !ok || len(got) != 1 || got[0] != "[]" {
		t.Errorf("sem avisos, %s = %q (presente: %v), quer []", WarningsHeader, got, ok)
	}

	rec = httptest.NewRecorder()
	WriteWarnings(rec, newRequest(http.MethodPost, "", i18n.En), []portable.Warning{{Code: "x.y", Path: "Pedidos/Criar", Message: "exemplo cortado"}})
	if got, want := rec.Header().Get(WarningsHeader), `[{"code":"x.y","path":"Pedidos/Criar","message":"exemplo cortado"}]`; got != want {
		t.Errorf("%s = %s, quer %s", WarningsHeader, got, want)
	}
	if WarningsHeader != "X-Resqui-Warnings" {
		t.Errorf("o header mudou de nome: %q", WarningsHeader)
	}
}

func TestNonNil(t *testing.T) {
	if got := nonNil(nil); got == nil || len(got) != 0 {
		t.Errorf("nonNil(nil) = %#v, quer a lista vazia", got)
	}
	warnings := []portable.Warning{{Code: "x.y"}}
	if got := nonNil(warnings); len(got) != 1 || &got[0] != &warnings[0] {
		t.Error("nonNil trocou a lista que não era nula")
	}
}

func TestJSONToASCIIUnserializable(t *testing.T) {
	if got := jsonToASCII(make(chan int)); got != "[]" {
		t.Errorf("jsonToASCII = %q, quer []", got)
	}
	if got, want := jsonToASCII("ção 😀"), `"\u00e7\u00e3o \ud83d\ude00"`; got != want {
		t.Errorf("jsonToASCII = %s, quer %s", got, want)
	}
}
