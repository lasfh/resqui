package websocket

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// callerKey é a chave de um valor que só o contexto entregue à sessão
// leva, e tudo o que sai dele (o idioma do pedido viaja assim).
type callerKey struct{}

// Os contextos de uma sessão, pelo que se vê de cada um de fora.
const (
	// reqCtxLabel é o que a sessão recebeu: sem prazo, vale enquanto o pedido
	// vale e cai com ele.
	reqCtxLabel = "o do pedido"
	// startCtxLabel é o da espera pelo start: o do pedido com o prazo de 15 s,
	// solto assim que a espera acaba.
	startCtxLabel = "o da espera pelo start (15s)"
	// convCtxLabel é o que cai quando a conversa termina, com o pedido ainda
	// de pé.
	convCtxLabel = "o da conversa"
	// detachedCtxLabel é o que saiu do pedido e não cai com ele.
	detachedCtxLabel = "o solto"
)

// classifyContexts classifica os contextos que os dublês viram numa sessão, pelo nome
// da chamada. aliveAtEnd diz, de cada um, se estava de pé quando a sessão acabou
// (antes de o pedido cair); a classificação é tirada depois de ele cair. A
// leitura da interface aparece duas vezes: a primeira é a espera pelo start.
func classifyContexts(t *testing.T, startedAt time.Time, seen []seenContext, aliveAtEnd []bool) map[string]string {
	t.Helper()
	snapshot := map[string]string{}
	firstRead := true
	for i, v := range seen {
		name := v.call
		if name == "controle.Ler" && firstRead {
			name, firstRead = "controle.Ler (o start)", false
		}
		if v.ctx.Value(callerKey{}) != "da sessão" || i18n.FromContext(v.ctx) != i18n.Es {
			t.Errorf("%s recebeu um contexto que não saiu do de quem pediu: sem a marca dele, ou com o idioma %s", name, i18n.FromContext(v.ctx))
		}
		var kind string
		deadline, hasDeadline := v.ctx.Deadline()
		switch {
		case hasDeadline && deadline.Sub(startedAt) == 15*time.Second && !aliveAtEnd[i]:
			kind = startCtxLabel
		case hasDeadline:
			kind = "um com prazo de " + deadline.Sub(startedAt).String()
		case v.ctx.Err() == nil:
			kind = detachedCtxLabel
		case aliveAtEnd[i]:
			kind = reqCtxLabel
		default:
			kind = convCtxLabel
		}
		if prev, ok := snapshot[name]; ok && prev != kind {
			t.Errorf("%s recebeu contextos diferentes: %s e %s", name, prev, kind)
		}
		snapshot[name] = kind
	}
	return snapshot
}

// assertContexts roda uma sessão com o contexto de um pedido e confere o
// contexto que cada chamada recebeu.
func assertContexts(t *testing.T, setup func(f *fixture), runSession func(f *fixture), want map[string]string) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		f := newFixture()
		if setup != nil {
			setup(f)
		}
		startedAt := time.Now()
		reqCtx, cancelReq := context.WithCancel(context.WithValue(i18n.WithLocale(t.Context(), i18n.Es), callerKey{}, "da sessão"))
		defer cancelReq()
		f.start(reqCtx)
		runSession(f)
		assertFinished(t, f)
		synctest.Wait()

		// Com a sessão acabada e o pedido ainda de pé: quem já caiu?
		seen := f.seen()
		aliveAtEnd := make([]bool, len(seen))
		for i, v := range seen {
			aliveAtEnd[i] = v.ctx.Err() == nil
		}
		cancelReq()
		snapshot := classifyContexts(t, startedAt, seen, aliveAtEnd)
		if !maps.Equal(snapshot, want) {
			for _, name := range slices.Sorted(maps.Keys(snapshot)) {
				t.Logf("%-32s %s", name, snapshot[name])
			}
			for _, name := range slices.Sorted(maps.Keys(want)) {
				if snapshot[name] != want[name] {
					t.Errorf("%s recebeu %q, quer %q", name, snapshot[name], want[name])
				}
			}
			if len(snapshot) != len(want) {
				t.Errorf("%d chamadas com contexto, quer %d", len(snapshot), len(want))
			}
		}
	})
}

// Verifica a propagação do contexto: preparo/abertura/cookies/open/histórico
// usam o do pedido, `start` usa prazo de 15s, a conversa usa contexto cancelável
// compartilhado e `closed` usa context.WithoutCancel.
func TestContextPerCall(t *testing.T) {
	t.Run("a sessão que conversa e termina pela interface", func(t *testing.T) {
		assertContexts(t, nil, func(f *fixture) {
			f.send(startFrame())
			synctest.Wait()
			f.send(dto.WSClientFrame{Type: "send", Data: "oi"})
			synctest.Wait()
			f.deliver("eco: oi")
			synctest.Wait()
			f.send(dto.WSClientFrame{Type: "send", Binary: true, Data: "AAEC"})
			synctest.Wait()
			f.send(dto.WSClientFrame{Type: "close"})
		}, map[string]string{
			"controle.Ler (o start)":      startCtxLabel,
			"execucao.Preparar":           reqCtxLabel,
			"abrir":                       reqCtxLabel,
			"execucao.GuardarCookies":     reqCtxLabel,
			"controle.Escrever open":      reqCtxLabel,
			"controle.Ler":                convCtxLabel,
			"socket.Receber":              convCtxLabel,
			"socket.Enviar":               convCtxLabel,
			"socket.EnviarBinario":        convCtxLabel,
			"controle.Escrever message":   convCtxLabel,
			"controle.Escrever closed":    detachedCtxLabel,
			"execucao.RegistrarHistorico": reqCtxLabel,
		})
	})

	t.Run("o envio que falha", func(t *testing.T) {
		assertContexts(t, func(f *fixture) { f.socket.sendErr = errors.New("o destino não recebe mais") }, func(f *fixture) {
			f.send(startFrame())
			synctest.Wait()
			f.send(dto.WSClientFrame{Type: "send", Data: "oi"})
		}, map[string]string{
			"controle.Ler (o start)":  startCtxLabel,
			"execucao.Preparar":       reqCtxLabel,
			"abrir":                   reqCtxLabel,
			"execucao.GuardarCookies": reqCtxLabel,
			"controle.Escrever open":  reqCtxLabel,
			"controle.Ler":            convCtxLabel,
			"socket.Receber":          convCtxLabel,
			"socket.Enviar":           convCtxLabel,
			// O erro do envio vai pelo contexto da conversa, antes de ela
			// cair.
			"controle.Escrever error":     convCtxLabel,
			"controle.Escrever closed":    detachedCtxLabel,
			"execucao.RegistrarHistorico": reqCtxLabel,
		})
	})

	t.Run("o destino que recusa", func(t *testing.T) {
		assertContexts(t, func(f *fixture) { f.openErr = errors.New("o destino recusou") }, func(f *fixture) {
			f.send(startFrame())
		}, map[string]string{
			"controle.Ler (o start)": startCtxLabel,
			"execucao.Preparar":      reqCtxLabel,
			"abrir":                  reqCtxLabel,
			// O erro da abertura vai com o contexto do pedido: não há
			// conversa.
			"controle.Escrever error":     reqCtxLabel,
			"execucao.GuardarCookies":     reqCtxLabel,
			"execucao.RegistrarHistorico": reqCtxLabel,
		})
	})
}

// A conversa cai com o pedido: quem fecha a conexão derruba a leitura da
// interface e a do destino, e a sessão termina como a de quem sumiu — com o
// resumo tentado pelo contexto que não cai e o histórico gravado.
func TestConversationStopsWithRequestContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture()
		reqCtx, cancelReq := context.WithCancel(t.Context())
		defer cancelReq()
		f.start(reqCtx)
		f.send(startFrame())
		synctest.Wait()
		f.assertEvents(t, preparedEvent, countedEvent, dialedEvent, cookiesSavedEvent, openedEvent)

		cancelReq()
		assertFinished(t, f)
		const summary = `status=101 conversa=[] total=0 bytes=0 duração=42.5 fim=1000 "encerrado por aqui"`
		f.assertEvents(t, `socket.Fechar 1000 ""`, "controle.Escrever closed "+summary, `execucao.RegistrarHistorico "sala" WS `+summary, "controle.Fechar", "socket.Encerrar")
	})
}
