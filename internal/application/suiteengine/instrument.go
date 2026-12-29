package suiteengine

import (
	"context"

	"github.com/lasfh/resqui/internal/adapter/outbound/script"
	"github.com/lasfh/resqui/internal/application/engine"
	domscript "github.com/lasfh/resqui/internal/domain/script"
)

// Scripts embrulha engine.Scripts para registrar cada script individualmente e
// aplicar os modos de parada (StopOnError / StopOnFailure) durante uma rodada.
// Fora de uma rodada (sem gravador no contexto), apenas repassa a chamada.
type Scripts struct {
	inner engine.Scripts
}

// Instrument devolve o embrulho sobre o motor de scripts.
func Instrument(inner engine.Scripts) *Scripts {
	return &Scripts{inner: inner}
}

var _ engine.Scripts = (*Scripts)(nil)

// recorder é o que a rodada pendura no contexto de uma execução para o
// embrulho preencher.
type recorder struct {
	// stopOnError liga o comportamento dos modos de parada (ver Scripts).
	stopOnError bool
	// stopOnFailure é a parada na falha (--bail): uma asserção reprovada
	// no pré-script também impede o envio.
	stopOnFailure bool
	seen          bool
	scripts       []ScriptRun
	// assertions são os pm.test de cada script, na ordem, com o índice do
	// script (o contador do pm.test recomeça a cada script).
	assertions []recordedAssertion
	// blocked diz que o embrulho impediu o envio por uma asserção reprovada
	// no pré-script: o engine relata como pulada, e a rodada sabe que não foi.
	blocked bool
	// noTests diz que os testes não rodaram por causa do erro de rede.
	noTests bool
	// testPhase diz que a cadeia de testes foi chamada (com ou sem script).
	testPhase bool
}

// recordedAssertion é um pm.test com a fase e o lugar em que rodou.
type recordedAssertion struct {
	phase  string
	script int // índice em recorder.scripts
	t      script.TestResult
}

type recorderKey struct{}

func withRecorder(ctx context.Context, g *recorder) context.Context {
	return context.WithValue(ctx, recorderKey{}, g)
}

// RunChain roda a cadeia pelo motor embrulhado e anota o que aconteceu.
func (s *Scripts) RunChain(ctx context.Context, c script.Chain) *script.ChainOutput {
	g, _ := ctx.Value(recorderKey{}).(*recorder)
	if g == nil {
		return s.inner.RunChain(ctx, c)
	}
	g.seen = true
	phase := domscript.PhasePreRequest
	if c.Event == script.EventTest {
		phase = domscript.PhaseTest
		g.testPhase = true
		if g.stopOnError && c.Response == nil {
			g.noTests = true
			return &script.ChainOutput{Scopes: c.Scopes}
		}
	}
	if g.stopOnError {
		c.StopOnError = true
	}
	if g.stopOnFailure {
		c.StopOnFailure = true
	}
	out := s.inner.RunChain(ctx, c)
	failed := false
	for _, r := range out.Results {
		run := ScriptRun{Phase: phase, Name: r.Script.Name}
		if r.Err != nil {
			run.ErrName, run.ErrMessage = r.Err.Name, r.Err.Message
			run.Line, run.Column, run.Stack = r.Err.Line, r.Err.Column, r.Err.Stack
			if run.ErrName == "" {
				run.ErrName = "Error"
			}
		}
		g.scripts = append(g.scripts, run)
		for _, t := range r.Tests {
			g.assertions = append(g.assertions, recordedAssertion{phase: phase, script: len(g.scripts) - 1, t: t})
			if !t.Passed && !t.Skipped {
				failed = true
			}
		}
	}
	if phase == domscript.PhasePreRequest && g.stopOnFailure && failed && !out.Skip {
		// Impede o envio sem criar um erro artificial no relato.
		out.Skip = true
		g.blocked = true
	}
	return out
}
