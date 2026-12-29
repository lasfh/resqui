package flow

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/application/dto"
	domflow "github.com/lasfh/resqui/internal/domain/flow"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

type callerMarker struct{}

// Garante que nenhuma chamada solta o contexto do pedido (context.WithoutCancel
// para efeitos colaterais fica dentro de run.Service).
func TestContextPropagation(t *testing.T) {
	step := []string{"GetRequest", "Pedir", "Resolve", "Executar", "Add", "GuardarCookies", "GuardarVariaveis", "RegistrarHistorico"}
	cases := []struct {
		name string
		call func(ctx context.Context, s *Service) error
		want []string
	}{
		{
			"listar",
			func(ctx context.Context, s *Service) error { _, err := s.List(ctx, "c1"); return err },
			[]string{"ListFlows"},
		},
		{
			"criar",
			func(ctx context.Context, s *Service) error {
				_, err := s.Create(ctx, "c1", domflow.Flow{Steps: []domflow.FlowStep{{RequestID: "r1"}}})
				return err
			},
			[]string{"GetRequest", "CreateFlow"},
		},
		{
			"buscar",
			func(ctx context.Context, s *Service) error { _, err := s.Get(ctx, "f1"); return err },
			[]string{"GetFlow"},
		},
		{
			"atualizar",
			func(ctx context.Context, s *Service) error {
				_, err := s.Update(ctx, savedFlow(), domflow.Flow{Name: "Outro"}, dto.PresentFields{"name": true})
				return err
			},
			[]string{"GetRequest", "GetRequest", "UpdateFlow"},
		},
		{
			"remover",
			func(ctx context.Context, s *Service) error { return s.Delete(ctx, "f1") },
			[]string{"DeleteFlow"},
		},
		{
			"executar",
			func(ctx context.Context, s *Service) error {
				_, err := s.Run(ctx, savedFlow(), dto.FlowRunPayload{})
				return err
			},
			slices.Concat(step, step),
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sc := newScenario(nil)
			callerCtx, cancel := context.WithCancel(context.WithValue(i18n.WithLocale(t.Context(), i18n.Es), callerMarker{}, c.name))
			defer cancel()
			if err := c.call(callerCtx, sc.svc); err != nil {
				t.Fatal(err)
			}

			methods := make([]string, len(sc.calls))
			for i, call := range sc.calls {
				methods[i], _, _ = strings.Cut(call, " ")
			}
			if !slices.Equal(methods, c.want) {
				t.Fatalf("os colaboradores foram chamados em %q, quer %q", methods, c.want)
			}
			for i, ctx := range sc.contexts {
				if ctx == nil {
					continue // o contador não leva contexto
				}
				if ctx.Value(callerMarker{}) != c.name || i18n.FromContext(ctx) != i18n.Es {
					t.Errorf("%s recebeu um contexto que não é o de quem pediu: sem a marca dele, ou com o idioma %s", methods[i], i18n.FromContext(ctx))
				}
				if err := ctx.Err(); err != nil {
					t.Errorf("%s recebeu um contexto que já caiu (%v)", methods[i], err)
				}
			}
			cancel()
			for i, ctx := range sc.contexts {
				if ctx != nil && ctx.Err() == nil {
					t.Errorf("%s recebeu um contexto que não cai com o pedido", methods[i])
				}
			}
		})
	}
}

func TestRunWithCanceledContext(t *testing.T) {
	sc := newScenario(nil)
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	report, err := sc.svc.Run(canceled, savedFlow(), dto.FlowRunPayload{})
	if err != nil {
		t.Fatal(err)
	}
	if len(sc.calls) != 0 {
		t.Errorf("com o pedido caído, os colaboradores foram chamados: %q", sc.calls)
	}
	if report.Error != "fluxo interrompido" || len(report.Steps) != 2 || !report.Steps[0].Skipped || !report.Steps[1].Skipped {
		t.Errorf("relato = %q, %+v; quer o fluxo interrompido, com os dois passos pulados", report.Error, report.Steps)
	}
}
