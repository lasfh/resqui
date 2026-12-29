package suiteengine

import (
	"fmt"
	"strings"

	"github.com/lasfh/resqui/internal/application/engine"
	"github.com/lasfh/resqui/internal/domain/script"
)

type itemAnalysis struct {
	failures []Failure
	base     int
}

func (r *suiteRun) analyze(it Item, ref ItemRef, iter, pos int, res *engine.Result, g *recorder) itemAnalysis {
	resp := res.Response
	a := itemAnalysis{base: len(r.summary.Failures)}
	s := &r.summary

	// Usa res.RequestSent do engine: pulada/barrada não saíram; erro de rede saiu.
	sent := res.RequestSent
	s.Items++
	s.PrerequestPhases++
	if sent && !g.noTests {
		s.TestPhases++
	}
	s.Requests.Total += res.Sent
	if sent && resp.Error != "" {
		s.Requests.Failed++
	}
	if sent && resp.Status != 0 {
		r.times = append(r.times, resp.DurationMS)
		s.BytesReceived += resp.Size
		if t := resp.Timings; t != nil {
			r.dns = append(r.dns, t.DNS)
			r.firstByte = append(r.firstByte, t.FirstByte)
		}
	}
	for _, t := range resp.Tests {
		s.Assertions.Total++
		switch {
		case t.Skipped:
			s.Assertions.Skipped++
		case !t.Passed:
			s.Assertions.Failed++
		}
	}

	addFailure := func(f Failure) {
		f.Iteration, f.Item, f.Path, f.Position = iter, FailureItem{ID: ref.ID, Name: ref.Name}, ref.Path, pos
		a.failures = append(a.failures, f)
	}
	recordRequestErr := func() {
		if resp.Error != "" {
			addFailure(Failure{Source: SourceRequest, Name: "Error", Message: resp.Error, At: "request"})
		}
	}

	if g.seen || (resp.Script == nil && len(resp.Tests) == 0) {
		// Instrumentado — ou nenhum script rodou, e não há o que adivinhar.
		for _, sr := range g.scripts {
			countScript(s, sr.Phase, sr.Failed())
		}
		collectPhase := func(target string) {
			for i, sr := range g.scripts {
				if sr.Phase != target {
					continue
				}
				for _, as := range g.assertions {
					if as.script == i && !as.t.Passed && !as.t.Skipped {
						addFailure(assertionFailure(as.t.Name, as.t.Index, errorName(as), errorMessage(as), target))
					}
				}
				if sr.Failed() {
					addFailure(scriptFailure(sr))
				}
			}
		}
		collectPhase(script.PhasePreRequest)
		recordRequestErr()
		collectPhase(script.PhaseTest)
	} else {
		r.approximate(it, res, sent, addFailure, recordRequestErr)
	}
	s.Failures = append(s.Failures, a.failures...)
	return a
}

// approximate deriva contagens e falhas apenas de engine.Result quando sem Instrument.
func (r *suiteRun) approximate(it Item, res *engine.Result, sent bool, addFailure func(Failure), recordRequestErr func()) {
	resp := res.Response
	s := &r.summary
	pre, test := 0, 0
	if !r.pol.SkipScripts {
		levels := []script.Scripts{r.cfg.Collection.Scripts}
		for _, f := range it.Folders {
			levels = append(levels, f.Scripts)
		}
		levels = append(levels, it.Request.Scripts)
		for _, n := range levels {
			if strings.TrimSpace(n.PreRequest) != "" {
				pre++
			}
			if strings.TrimSpace(n.Test) != "" {
				test++
			}
		}
	}
	rep := resp.Script
	if rep == nil {
		rep = &script.ScriptReport{}
	}
	s.PrerequestScripts.Total += pre
	if rep.PreRequestError != "" {
		s.PrerequestScripts.Failed++
	}
	if sent {
		s.TestScripts.Total += test
		if rep.TestError != "" {
			s.TestScripts.Failed++
		}
	}
	collectPhase := func(target, errMsg string) {
		idx := 0
		for _, t := range resp.Tests {
			if t.Phase != target {
				continue
			}
			if !t.Passed && !t.Skipped {
				addFailure(assertionFailure(t.Name, idx, "AssertionError", t.Error, target))
			}
			idx++
		}
		if errMsg != "" {
			addFailure(Failure{Source: SourceScript, Name: "Error", Message: errMsg, Phase: target, At: target + "-script"})
		}
	}
	collectPhase(script.PhasePreRequest, rep.PreRequestError)
	recordRequestErr()
	collectPhase(script.PhaseTest, rep.TestError)
}

func countScript(s *Summary, phase string, failed bool) {
	c := &s.TestScripts
	if phase == script.PhasePreRequest {
		c = &s.PrerequestScripts
	}
	c.Total++
	if failed {
		c.Failed++
	}
}

// assertionFailure usa o tipo real da fase ("prerequest-script" ou "test-script").
func assertionFailure(name string, index int, errName, message, phase string) Failure {
	return Failure{
		Source: SourceAssertion, Test: name, Name: errName, Message: message, Phase: phase, Index: index,
		At: fmt.Sprintf("assertion:%d in %s-script", index, phase),
	}
}

func scriptFailure(sr ScriptRun) Failure {
	at := sr.Phase + "-script"
	if sr.Line > 0 {
		at = fmt.Sprintf("%s:%d:%d", at, sr.Line, sr.Column)
	}
	return Failure{Source: SourceScript, Name: sr.ErrName, Message: sr.ErrMessage, Phase: sr.Phase, At: at, Stack: sr.Stack}
}

func errorName(a recordedAssertion) string {
	if a.t.Error != nil && a.t.Error.Name != "" {
		return a.t.Error.Name
	}
	return "AssertionError"
}

func errorMessage(a recordedAssertion) string {
	if a.t.Error != nil {
		return a.t.Error.Message
	}
	return ""
}
