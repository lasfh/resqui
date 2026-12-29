package suiteengine

import (
	"context"
	"errors"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

// O evento done e os avisos da rodada vão para a tela de quem a pediu: saem
// no idioma do contexto. Outcome.Err continua o erro de sempre, em português
// no Error(), para quem o compara com errors.Is.
func TestSuiteUsesContextLocale(t *testing.T) {
	cases := []struct {
		locale         i18n.Locale
		limit, warning string
	}{
		{i18n.PtBR,
			"a rodada passou do teto de execuções (um setNextRequest em laço?): 2",
			`setNextRequest("Fantasma"): nenhuma requisição desta rodada tem esse nome ou id; a iteração terminou aqui`},
		{i18n.En,
			"the collection run exceeded the execution limit (a setNextRequest loop?): 2",
			`setNextRequest("Fantasma"): no request in this collection run has that name or id; the iteration ended here`},
		{i18n.Es,
			"la ejecución de colección superó el límite de ejecuciones (¿un setNextRequest en bucle?): 2",
			`setNextRequest("Fantasma"): ninguna solicitud de esta ejecución de colección tiene ese nombre o id; la iteración terminó aquí`},
	}
	for _, tc := range cases {
		t.Run(string(tc.locale), func(t *testing.T) {
			ctx := i18n.WithLocale(context.Background(), tc.locale)

			loop := newReq("L", "GET", "http://x/")
			loop.Scripts.PreRequest = "next:L"
			out, events := runSuiteCtx(t, ctx, &fakeExecutor{}, Config{Collection: &collection.Collection{Name: "c"}, Tree: []Node{reqNode(loop)}, MaxExecutions: 2})
			if done := events[len(events)-1]; done.Error != tc.limit {
				t.Errorf("done.error = %q, quer %q", done.Error, tc.limit)
			}
			if !errors.Is(out.Err, ErrMaxExecutions) || out.Err.Error() != cases[0].limit {
				t.Errorf("Outcome.Err devia continuar o mesmo: %v", out.Err)
			}

			ghost := newReq("A", "GET", "http://x/")
			ghost.Scripts.PreRequest = "next:Fantasma"
			out, events = runSuiteCtx(t, ctx, &fakeExecutor{}, Config{Collection: &collection.Collection{Name: "c"}, Tree: []Node{reqNode(ghost)}})
			if len(out.Warnings) != 1 || out.Warnings[0] != tc.warning {
				t.Errorf("avisos = %q, quer %q", out.Warnings, tc.warning)
			}
			if s := events[len(events)-2].Script; s == nil || len(s.Warnings) != 1 || s.Warnings[0] != tc.warning {
				t.Errorf("o relato do script devia trazer o aviso no idioma: %+v", s)
			}
		})
	}
}

// A seleção que não existe é um tipo próprio (quem chama a procura com
// errors.As), e ainda assim se traduz inteira por i18n.Localize.
func TestSelectionErrorTranslates(t *testing.T) {
	tree := []Node{reqNode(newReq("A", "GET", "http://x/"))}
	_, folderErr := BuildPlan(tree, []string{"Nenhuma"}, nil)
	_, reqErr := BuildPlan(tree, nil, []string{"r9"})
	cases := []struct {
		err    error
		locale i18n.Locale
		want   string
	}{
		{folderErr, i18n.PtBR, `nenhuma pasta ou requisição encontrada com o nome ou id "Nenhuma"`},
		{folderErr, i18n.En, `no folder or request found with the name or id "Nenhuma"`},
		{folderErr, i18n.Es, `no se encontró ninguna carpeta o solicitud con el nombre o id "Nenhuma"`},
		{reqErr, i18n.PtBR, `requisição fora da rodada: "r9"`},
		{reqErr, i18n.En, `request not in the collection run: "r9"`},
		{reqErr, i18n.Es, `solicitud fuera de la ejecución de colección: "r9"`},
	}
	for _, tc := range cases {
		if _, ok := errors.AsType[*SelectionError](tc.err); !ok {
			t.Fatalf("erro = %T, quer *SelectionError", tc.err)
		}
		if got := i18n.Localize(tc.err, tc.locale); got != tc.want {
			t.Errorf("%s: %q, quer %q", tc.locale, got, tc.want)
		}
		if tc.err.Error() != i18n.Localize(tc.err, i18n.PtBR) {
			t.Errorf("Error() mudou: %q", tc.err.Error())
		}
	}
}

// Os erros do arquivo de dados chegam à tela e ao terminal: a cadeia inteira
// se traduz, e o sentinela continua reconhecível.
func TestDataErrorsTranslate(t *testing.T) {
	_, formatErr := ParseData([]byte("a\n1\n"), "xml")
	_, listErr := ParseData([]byte(`[{"a":1}, 2]`), DataJSON)
	cases := []struct {
		err    error
		locale i18n.Locale
		want   string
	}{
		{formatErr, i18n.PtBR, `ler arquivo de dados: formato "xml" desconhecido (use csv ou json)`},
		{formatErr, i18n.En, `read data file: unknown format "xml" (use csv or json)`},
		{formatErr, i18n.Es, `leer el archivo de datos: formato "xml" desconocido (usa csv o json)`},
		{listErr, i18n.PtBR, "o arquivo de dados precisa ser uma lista de objetos: o item 2 não é um objeto"},
		{listErr, i18n.En, "the data file must be a list of objects: item 2 is not an object"},
		{listErr, i18n.Es, "el archivo de datos debe ser una lista de objetos: el elemento 2 no es un objeto"},
	}
	for _, tc := range cases {
		if got := i18n.Localize(tc.err, tc.locale); got != tc.want {
			t.Errorf("%s: %q, quer %q", tc.locale, got, tc.want)
		}
	}
	if !errors.Is(listErr, ErrDataNotList) {
		t.Errorf("o sentinela se perdeu: %v", listErr)
	}
}
