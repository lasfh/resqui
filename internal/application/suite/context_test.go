package suite

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/application/engine"
	"github.com/lasfh/resqui/internal/application/suiteengine"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

type callerMarker struct{}

// Todas as chamadas diretas da suite propagam o contexto do chamador;
// gravações secundárias são desacopladas dentro do pacote run.
func TestContextPropagation(t *testing.T) {
	c := newScenario(nil)
	c.repo.col.Options.CookieJar = true

	callerCtx, cancel := context.WithCancel(context.WithValue(i18n.WithLocale(t.Context(), i18n.Es), callerMarker{}, "a rodada"))
	defer cancel()
	payload := dto.SuiteRunPayload{EnvironmentID: "e1", FolderID: "p1", PersistVariables: true}
	if err := c.svc.Run(callerCtx, "c1", payload, c.obs); err != nil {
		t.Fatal(err)
	}

	methods := make([]string, len(c.calls))
	for i, call := range c.calls {
		methods[i], _, _ = strings.Cut(call, " ")
	}
	want := []string{
		"GetCollection", "GetEnvironment", "GetFolder", "GetGlobals", "ListFolders", "ListRequests", "Resolve", "ListJarCookies",
		"Executar", "Add", "RegistrarHistorico", "GuardarCookies", "GuardarVariaveis",
	}
	if !slices.Equal(methods, want) {
		t.Fatalf("os colaboradores foram chamados em %q, quer %q", methods, want)
	}
	for i, ctx := range c.contexts {
		if ctx == nil {
			continue // o contador não leva contexto
		}
		if ctx.Value(callerMarker{}) != "a rodada" || i18n.FromContext(ctx) != i18n.Es {
			t.Errorf("%s recebeu um contexto que não é o de quem pediu: sem a marca dele, ou com o idioma %s", methods[i], i18n.FromContext(ctx))
		}
		if err := ctx.Err(); err != nil {
			t.Errorf("%s recebeu um contexto que já caiu (%v)", methods[i], err)
		}
	}
	cancel()
	for i, ctx := range c.contexts {
		if ctx != nil && ctx.Err() == nil {
			t.Errorf("%s recebeu um contexto que não cai com o pedido", methods[i])
		}
	}
}

func TestAbortedRunSavesProgress(t *testing.T) {
	c := newScenario(nil)
	callerCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	// Quem pediu vai embora enquanto a primeira requisição está em voo.
	c.exec.onExecute = func(engine.Input) { cancel() }

	if err := c.svc.Run(callerCtx, "c1", dto.SuiteRunPayload{PersistVariables: true}, c.obs); err != nil {
		t.Fatalf("a rodada interrompida devolveu erro: %v", err)
	}
	c.assertCalls(t, slices.Concat(initialReads, []string{
		`Executar "a" iteração=0 prazo=30`, "Add 1", `RegistrarHistorico GET "a" id=ra`,
		noJar, "GuardarVariaveis coleção=c1 ambiente=nenhum jar=false []",
	})...)
	done := c.obs.events[len(c.obs.events)-1]
	if done.Type != suiteengine.EventDone || !done.Aborted || !strings.HasPrefix(done.Error, "rodada interrompida") {
		t.Errorf("done = %+v, quer a rodada interrompida", done)
	}
	if len(c.slots) != 0 {
		t.Errorf("a rodada interrompida ficou com %d vaga(s)", len(c.slots))
	}
}
