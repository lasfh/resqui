package suiteengine

import (
	"context"
	"testing"

	"github.com/lasfh/resqui/internal/application/engine"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/script"
)

// Com StopOnFailure, scripts restantes da fase não rodam após asserção reprovada.
func TestBailSkipsRemainingPhaseScripts(t *testing.T) {
	s := newEchoServer(t)
	col := newCollection(s.URL, script.Scripts{Test: `pm.test('da coleção', () => pm.expect(1).to.equal(2));`})
	req := withTest(newReq("A", "GET", "{{base}}/echo"), `pm.collectionVariables.set('rodou', 'sim'); pm.test('da requisição', () => {});`)

	out, _ := runSuite(t, realEngine(0), Config{Collection: col, Tree: []Node{reqNode(req)}, StopOnFailure: true})
	assertCounts(t, out.Summary, counts{requests: "1/0", tests: "1/0", assertions: "1/1"})
	if v, _ := finalVar(out, engine.ScopeCollection, "rodou"); v != "" {
		t.Errorf("o script da requisição rodou depois da falha: %q", v)
	}

	// Sem --bail a fase roda inteira.
	out, _ = runSuite(t, realEngine(0), Config{Collection: col, Tree: []Node{reqNode(req)}})
	assertCounts(t, out.Summary, counts{requests: "1/0", tests: "2/0", assertions: "2/1"})
	if v, _ := finalVar(out, engine.ScopeCollection, "rodou"); v != "sim" {
		t.Errorf("sem --bail o script da requisição devia rodar: %q", v)
	}
}

// A rodada conta como enviada o que o engine diz que saiu (RequestSent), sem
// adivinhar pelo status: uma resposta sem status e sem erro que o engine deu
// como enviada entra no total de requisições, e uma com erro que ele deu como
// não enviada não conta como falha de requisição.
func TestSuiteUsesRequestSent(t *testing.T) {
	cases := []struct {
		name     string
		res      engine.Result
		tests    string
		failures string
	}{
		{"enviada sem status", engine.Result{Response: &execution.Response{}, RequestSent: true, Sent: 1}, "1/0", "1/0"},
		{"não enviada com erro", engine.Result{Response: &execution.Response{Error: "obter o token: recusado"}}, "", "0/0"},
		{"erro de rede", engine.Result{Response: &execution.Response{Error: "conexão recusada"}, RequestSent: true, Sent: 1}, "", "1/1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ex := fixedExecutor{res: tc.res}
			req := newReq("A", "GET", "http://x/")
			out, _ := runSuite(t, ex, Config{Collection: &collection.Collection{Name: "c"}, Tree: []Node{reqNode(req)}})
			assertCounts(t, out.Summary, counts{requests: tc.failures})
			if (out.Summary.TestPhases == 1) != tc.res.RequestSent {
				t.Errorf("fases de teste = %d com RequestSent %v", out.Summary.TestPhases, tc.res.RequestSent)
			}
		})
	}
}

// fixedExecutor devolve sempre o mesmo resultado.
type fixedExecutor struct{ res engine.Result }

func (f fixedExecutor) Execute(_ context.Context, in engine.Input) (*engine.Result, error) {
	r := f.res
	resp := *r.Response
	r.Response = &resp
	r.Scopes = engine.NewScopes(in.Context, in.Data, in.Locals)
	return &r, nil
}
