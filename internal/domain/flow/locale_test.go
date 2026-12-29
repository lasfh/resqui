package flow

import (
	"context"
	"github.com/lasfh/resqui/internal/domain/execution"
	"testing"

	"github.com/lasfh/resqui/internal/domain/i18n"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

func TestReportInContextLocale(t *testing.T) {
	f := &Flow{Steps: []FlowStep{{
		ID: "p1", RequestID: "r1",
		Captures: []FlowCapture{{Var: "id", From: CaptureBody, Path: "dados.id"}},
	}}}
	cases := []struct {
		locale          i18n.Locale
		name, step, all string
	}{
		{i18n.PtBR, "passo sem nome",
			`captura "id": dados é uma lista: use um índice, como [0]`,
			`o passo "passo sem nome" falhou: captura "id": dados é uma lista: use um índice, como [0]`},
		{i18n.En, "unnamed step",
			`capture "id": dados is a list: use an index, such as [0]`,
			`step "unnamed step" failed: capture "id": dados is a list: use an index, such as [0]`},
		{i18n.Es, "paso sin nombre",
			`captura "id": dados es una lista: usa un índice, como [0]`,
			`el paso "paso sin nombre" falló: captura "id": dados es una lista: usa un índice, como [0]`},
	}
	for _, c := range cases {
		report := Execute(i18n.WithLocale(context.Background(), c.locale), f, nil,
			func(context.Context, FlowStep, map[string]string) (Result, error) {
				return Result{Response: jsonResponse(200, `{"dados":[1]}`)}, nil
			})
		s := report.Steps[0]
		if s.Name != c.name || s.Error != c.step || report.Error != c.all {
			t.Errorf("%s:\n nome  %q, quer %q\n passo %q, quer %q\n fluxo %q, quer %q",
				c.locale, s.Name, c.name, s.Error, c.step, report.Error, c.all)
		}
	}
}

func TestMidSentenceDescriptionLocalizes(t *testing.T) {
	_, err := Extract(FlowCapture{Var: "x", From: CaptureBody, Path: "[0]"},
		jsonResponse(200, `{"a":1}`))
	if err == nil {
		t.Fatal("esperava erro")
	}
	want := map[i18n.Locale]string{
		i18n.PtBR: `captura "x": o corpo da resposta é um objeto, e não uma lista`,
		i18n.En:   `capture "x": the response body is an object, not a list`,
		i18n.Es:   `captura "x": el cuerpo de la respuesta es un objeto, no una lista`,
	}
	if err.Error() != want[i18n.PtBR] {
		t.Errorf("Error() = %q", err.Error())
	}
	for l, w := range want {
		if got := i18n.Localize(err, l); got != w {
			t.Errorf("%s: %q, quer %q", l, got, w)
		}
	}

	_, err = Extract(FlowCapture{Var: "c", From: CaptureStatus, QueryParam: "code"},
		&execution.Response{Status: 0})
	if err == nil {
		t.Fatal("esperava erro do parâmetro ausente")
	}
	if got := i18n.Localize(err, i18n.En); got != `capture "c": "0" does not have the code parameter` {
		t.Errorf("en = %q", got)
	}
}

func TestInterruptionInContextLocale(t *testing.T) {
	ctx, cancel := context.WithCancel(i18n.WithLocale(context.Background(), i18n.Es))
	cancel()
	f := &Flow{Steps: []FlowStep{{ID: "p1", RequestID: "r1", DelayMS: 10}}}
	report := Execute(ctx, f, nil, func(context.Context, FlowStep, map[string]string) (Result, error) {
		return Result{}, nil
	})
	if report.Error != "flujo interrumpido" {
		t.Errorf("Error = %q", report.Error)
	}

	f = &Flow{Steps: []FlowStep{{ID: "p1", Name: "Login", RequestID: "r1"}}}
	report = Execute(i18n.WithLocale(context.Background(), i18n.En), f, nil,
		func(context.Context, FlowStep, map[string]string) (Result, error) { return Result{}, nil })
	if report.Steps[0].Error != "the step returned no response" || report.Error != `step "Login" failed: the step returned no response` {
		t.Errorf("passo %q, fluxo %q", report.Steps[0].Error, report.Error)
	}
}
