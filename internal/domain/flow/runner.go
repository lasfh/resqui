// Package flow executa fluxos encadeados de requisições de uma coleção.
// Cuida apenas da ordem, capturas e parada; a execução HTTP fica atrás de Step.
package flow

import (
	"context"
	"maps"
	"time"

	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Result é o que um passo devolve a quem monta o relato.
type Result struct {
	// Name é o da requisição executada, para o passo sem apelido aparecer no
	// relato com o nome que tem na árvore.
	Name     string
	Response *execution.Response
	// Skipped marca o passo cujo script de pré-requisição chamou
	// pm.execution.skipRequest(): a requisição não saiu, por decisão do
	// script, e não por falha. O relato o mostra como pulado, e não como um
	// passo concluído de status 0 nem como uma captura que não achou o valor.
	Skipped bool
}

// Step executa uma requisição do fluxo. As variáveis capturadas até aqui
// chegam separadas para serem aplicadas por cima das da coleção e do ambiente:
// o que o fluxo descobriu vale mais que o que estava escrito antes dele.
type Step func(ctx context.Context, step FlowStep, vars map[string]string) (Result, error)

// Execute roda os passos em ordem e devolve o relato. Nunca devolve erro: uma
// falha no meio do caminho é parte do que se quer ver na tela, e não uma
// exceção que apaga o que já tinha acontecido. O relato é texto para a tela, e
// sai no idioma do contexto (i18n.FromContext); o mesmo contexto chega a cada
// Step, para a resposta dele sair no mesmo idioma.
func Execute(ctx context.Context, f *Flow, initial map[string]string, run Step) *FlowRun {
	started := time.Now()
	locale := i18n.FromContext(ctx)
	vars := map[string]string{}
	maps.Copy(vars, initial)

	out := &FlowRun{
		FlowID: f.ID, Name: f.Name,
		Steps:     make([]FlowStepRun, 0, len(f.Steps)),
		Variables: vars,
	}

	stopped := false
	for _, step := range f.Steps {
		row := FlowStepRun{
			StepID: step.ID, RequestID: step.RequestID, Name: step.TitleIn("", locale),
		}
		if stopped || step.Disabled {
			row.Skipped = true
			out.Steps = append(out.Steps, row)
			continue
		}
		if err := waitDelay(ctx, step.DelayMS); err != nil {
			row.Skipped = true
			out.Steps = append(out.Steps, row)
			out.Error = i18n.T(locale, "fluxo interrompido")
			stopped = true
			continue
		}

		res, err := run(ctx, step, maps.Clone(vars))
		row.Name, row.Response = step.TitleIn(res.Name, locale), res.Response
		switch {
		case err != nil:
			row.Error = i18n.Localize(err, locale)
		case res.Response == nil:
			row.Error = i18n.T(locale, "o passo não devolveu resposta")
		case res.Response.Error != "":
			// A falha de rede já está na resposta; repeti-la aqui é o que
			// permite ler o relato sem abrir passo por passo.
			row.Error = res.Response.Error
		case res.Skipped:
			// Pular é decisão do script, não falha: sem capturas, o fluxo
			// segue. Com capturas, não há resposta de onde lê-las, e seguir
			// faria o passo seguinte rodar sem o que esperava — o passo para o
			// fluxo, dizendo o motivo verdadeiro.
			row.Skipped = true
			if len(step.Captures) > 0 {
				row.Error = i18n.T(locale, "o script de pré-requisição pulou a requisição (pm.execution.skipRequest), "+
					"e as capturas deste passo não têm resposta de onde ler")
			}
		default:
			row.Captured, row.Error = runCaptures(step, res.Response, vars, locale)
		}

		if row.Error != "" && !step.ContinueOnError {
			stopped = true
			out.Error = i18n.T(locale, "o passo %q falhou: %s", row.Name, row.Error)
		}
		out.Steps = append(out.Steps, row)
	}

	out.DurationMS = float64(time.Since(started).Microseconds()) / 1000
	return out
}

// runCaptures guarda em vars o que o passo pediu da resposta. Para na primeira
// captura que não achar o valor: as seguintes provavelmente falham pelo mesmo
// motivo, e uma mensagem é mais legível que quatro. A mensagem sai no idioma l.
func runCaptures(step FlowStep, resp *execution.Response, vars map[string]string, l i18n.Locale) ([]Capture, string) {
	var saved []Capture
	for _, c := range step.Captures {
		value, err := Extract(c, resp)
		if err != nil {
			return saved, i18n.Localize(err, l)
		}
		vars[c.Var] = value
		saved = append(saved, Capture{
			Var: c.Var, Value: value, From: c.From, Path: c.Path, QueryParam: c.QueryParam,
		})
	}
	return saved, ""
}

// waitDelay cumpre o atraso do passo, desistindo se o fluxo for cancelado.
func waitDelay(ctx context.Context, ms int) error {
	if ms <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(time.Duration(ms) * time.Millisecond)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return i18n.New("fluxo interrompido")
	}
}
