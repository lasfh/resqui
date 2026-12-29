package websocket

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// startFrame devolve o start de sempre: só a requisição a conectar.
func startFrame() dto.WSClientFrame {
	return dto.WSClientFrame{Type: "start", Request: testRequest()}
}

// openSession começa a sessão com o start dado e espera a conversa estar de
// pé — o laço parado na leitura da interface e a goroutine, na do destino —,
// conferindo o que o serviço fez até ali.
func openSession(t *testing.T, f *fixture, start dto.WSClientFrame) {
	t.Helper()
	f.start(t.Context())
	f.send(start)
	synctest.Wait()
	f.assertEvents(t, preparedEvent, countedEvent, dialedEvent, cookiesSavedEvent, openedEvent)
}

// assertFinished espera Proxy voltar e confere que voltou sem erro: depois de o
// destino ser procurado, tudo o que há para contar vai pela interface.
func assertFinished(t *testing.T, f *fixture) {
	t.Helper()
	if err := <-f.done; err != nil {
		t.Errorf("Proxy devolveu %v depois de a sessão ter aberto; quer nil", err)
	}
}

// As recusas de antes de o destino ser procurado voltam como erro, para quem
// chamou contar pela conexão: nada foi pedido, a primeira mensagem não é um
// start, falta a requisição, o preparo recusou. Em nenhuma delas o serviço
// escreve ou se despede pela interface, conta uma execução ou procura o
// destino.
func TestProxyRejectsBeforeDialing(t *testing.T) {
	prepErr := apperr.FromRepository(shared.ErrNotFound, i18n.New("buscar coleção"))
	cases := []struct {
		name    string
		first   readResult
		prepErr error
		want    map[i18n.Locale]string
		events  []string
	}{
		{
			name: "a leitura falha", first: readResult{err: errors.New("a interface sumiu")},
			want: map[i18n.Locale]string{i18n.PtBR: "nada foi pedido nesta conexão", i18n.En: "nothing was requested on this connection", i18n.Es: "no se pidió nada en esta conexión"},
		},
		{
			name: "a primeira mensagem é um send", first: readResult{frame: dto.WSClientFrame{Type: "send", Data: "sem conectar", Request: testRequest()}},
			want: map[i18n.Locale]string{i18n.PtBR: "a primeira mensagem precisa ser um start", i18n.En: "the first message must be a start", i18n.Es: "el primer mensaje debe ser un start"},
		},
		{
			name: "a primeira mensagem é um close", first: readResult{frame: dto.WSClientFrame{Type: "close"}},
			want: map[i18n.Locale]string{i18n.PtBR: "a primeira mensagem precisa ser um start"},
		},
		{
			name: "a primeira mensagem não diz o tipo", first: readResult{frame: dto.WSClientFrame{Request: testRequest()}},
			want: map[i18n.Locale]string{i18n.PtBR: "a primeira mensagem precisa ser um start"},
		},
		{
			// O tipo é comparado como veio.
			name: "o start em outra caixa", first: readResult{frame: dto.WSClientFrame{Type: "START", Request: testRequest()}},
			want: map[i18n.Locale]string{i18n.PtBR: "a primeira mensagem precisa ser um start"},
		},
		{
			name: "o start sem requisição", first: readResult{frame: dto.WSClientFrame{Type: "start", CollectionID: "c1", EnvironmentID: "e1"}},
			want: map[i18n.Locale]string{i18n.PtBR: "informe a requisição a conectar", i18n.En: "provide the request to connect", i18n.Es: "indica la solicitud que se va a conectar"},
		},
		{
			name: "o preparo recusa", first: readResult{frame: startFrame()}, prepErr: prepErr,
			want:   map[i18n.Locale]string{i18n.PtBR: "buscar coleção: não encontrado", i18n.En: "get collection: not found", i18n.Es: "obtener la colección: no encontrado"},
			events: []string{preparedEvent},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newFixture()
				f.runner.err = tc.prepErr
				f.start(t.Context())
				f.control.inbox <- tc.first
				err := <-f.done
				if err == nil {
					t.Fatal("Proxy voltou sem erro; quer a recusa")
				}
				for locale, msg := range tc.want {
					if got := i18n.Localize(apperr.UnwrapMessage(err), locale); got != msg {
						t.Errorf("%s: recusa = %q, quer %q", locale, got, msg)
					}
				}
				f.assertEvents(t, tc.events...)
				if f.counter.total.Load() != 0 {
					t.Errorf("a sessão recusada contou %d execução(ões)", f.counter.total.Load())
				}
			})
		})
	}

	// A recusa do preparo volta como veio, com o tipo que a execução lhe
	// deu: quem responde por um socket fica só com a mensagem, mas o erro é
	// o mesmo.
	synctest.Test(t, func(t *testing.T) {
		f := newFixture()
		f.runner.err = prepErr
		f.start(t.Context())
		f.send(startFrame())
		if err := <-f.done; err != prepErr || apperr.KindOf(err) != apperr.NotFound {
			t.Errorf("recusa = %v (tipo %v), quer o próprio erro do preparo", err, apperr.KindOf(err))
		}
	})
}

// A interface que conecta e não manda nada é dispensada depois de
// startTimeout: sem o start não há o que conectar. A espera é só da primeira
// mensagem — o prazo dela não vale para mais nada.
func TestProxyWaitsForStartTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture()
		startedAt := time.Now()
		f.start(t.Context())
		err := <-f.done
		if err == nil || err.Error() != "nada foi pedido nesta conexão" {
			t.Fatalf("recusa = %v, quer a de quem não pediu nada", err)
		}
		if got := time.Since(startedAt); got != 15*time.Second {
			t.Errorf("a espera pelo start durou %v, quer 15s", got)
		}
		f.assertEvents(t)
	})

	// Um instante antes do prazo o start ainda vale, e a sessão que ele abre
	// não herda o prazo: segue de pé muito depois dele.
	synctest.Test(t, func(t *testing.T) {
		f := newFixture()
		f.start(t.Context())
		time.Sleep(15*time.Second - time.Nanosecond)
		f.send(startFrame())
		synctest.Wait()
		f.assertEvents(t, preparedEvent, countedEvent, dialedEvent, cookiesSavedEvent, openedEvent)
		time.Sleep(time.Hour)
		synctest.Wait()
		f.assertEvents(t)
		select {
		case err := <-f.done:
			t.Fatalf("a sessão terminou sozinha (%v) uma hora depois do start", err)
		default:
		}
		f.disconnect()
		assertFinished(t, f)
	})
}

// O preparo recebe a requisição do start com a coleção dela — ou, se ela não
// diz uma, com a do start — e um corpo só com a coleção e o ambiente do
// start: opções, histórico e o resto não entram nele.
func TestProxyPreparesStartRequest(t *testing.T) {
	noSave := false
	cases := []struct {
		name  string
		start dto.WSClientFrame
		want  string
	}{
		{
			"a coleção e o ambiente do start",
			dto.WSClientFrame{Type: "start", Request: testRequest(), CollectionID: "c1", EnvironmentID: "e1", SaveHistory: &noSave, Data: "x", Binary: true, Code: 7, Reason: "y"},
			`execucao.Preparar "sala" coleção="c1" ws://destino.test/sala | rascunho=nenhum coleção="c1" ambiente="e1" opções= histórico=ausente stream=false semScripts=false`,
		},
		{
			// A coleção da requisição vale para ela; a do start segue no
			// corpo do preparo.
			"a requisição já diz a coleção",
			dto.WSClientFrame{Type: "start", Request: &collection.Request{Name: "sala", URL: "ws://destino.test/sala", CollectionID: "da-requisição"}, CollectionID: "c1"},
			`execucao.Preparar "sala" coleção="da-requisição" ws://destino.test/sala | rascunho=nenhum coleção="c1" ambiente="" opções= histórico=ausente stream=false semScripts=false`,
		},
		{"sem coleção nenhuma", startFrame(), preparedEvent},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newFixture()
				f.start(t.Context())
				f.send(tc.start)
				synctest.Wait()
				f.assertEvents(t, tc.want, countedEvent, dialedEvent, cookiesSavedEvent, openedEvent)
				if f.runner.request != tc.start.Request {
					t.Error("o preparo recebeu outra requisição, e não a do start")
				}
				f.disconnect()
				assertFinished(t, f)
			})
		})
	}
}

// O destino que não aceita a sessão: a interface recebe o erro com a
// resposta da recusa, os cookies do aperto de mão são guardados, a tentativa
// vai para o histórico — é o que se relê para entender por que não subiu — e
// o serviço se despede. Nessa ordem, e o retorno é nil: nada mais há a contar.
func TestProxyRemoteRejectsUpgrade(t *testing.T) {
	yes, no := true, false
	const (
		rejection = `controle.Escrever error "o servidor não aceitou o upgrade para WebSocket" status=0 erro="o servidor não aceitou o upgrade para WebSocket"`
		history   = `execucao.RegistrarHistorico "sala" WS status=0 erro="o servidor não aceitou o upgrade para WebSocket"`
	)
	cases := []struct {
		name     string
		save     *bool
		writeErr error // a falha de escrever o erro para a interface
		want     []string
	}{
		{"o histórico por padrão", nil, nil, []string{preparedEvent, countedEvent, dialedEvent, rejection, cookiesSavedEvent, history, "controle.Fechar"}},
		{"o histórico pedido", &yes, nil, []string{preparedEvent, countedEvent, dialedEvent, rejection, cookiesSavedEvent, history, "controle.Fechar"}},
		{"sem histórico", &no, nil, []string{preparedEvent, countedEvent, dialedEvent, rejection, cookiesSavedEvent, "controle.Fechar"}},
		{
			// A interface que já foi embora não impede a gravação nem a
			// despedida.
			"a interface não recebe o erro", nil, errors.New("a interface sumiu"),
			[]string{preparedEvent, countedEvent, dialedEvent, rejection, cookiesSavedEvent, history, "controle.Fechar"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newFixture()
				f.openErr = errors.New("failed to WebSocket dial: expected handshake response status code 101 but got 200")
				f.control.failures = map[string]error{"error": tc.writeErr}
				start := startFrame()
				start.SaveHistory = tc.save
				f.start(t.Context())
				f.send(start)
				assertFinished(t, f)
				f.assertEvents(t, tc.want...)

				// O erro leva a resposta da recusa, a mesma que vai para o
				// histórico, com a requisição do start.
				if frame := f.control.lastFrame(t); frame.Type != "error" || frame.Response != f.rejected || frame.Error != f.rejected.Error {
					t.Errorf("erro escrito = %+v, quer o texto e a resposta da recusa", frame)
				}
				if tc.save == nil || *tc.save {
					if f.runner.recordedResp != f.rejected || f.runner.recordedReq != start.Request {
						t.Error("o histórico não recebeu a resposta da recusa com a requisição do start")
					}
				}
				if f.counter.total.Load() != 1 {
					t.Errorf("a tentativa contou %d execuções, quer 1", f.counter.total.Load())
				}
			})
		})
	}
}

// Uma sessão do começo ao fim: a abertura com a resposta do aperto de mão;
// cada mensagem que vai e cada uma que vem, numeradas pela mesma sequência; o
// fim que a interface pede, com o código e o motivo dela; o resumo; o
// histórico ANTES da despedida; e a conexão com o destino derrubada por
// último.
func TestProxyFullConversation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture()
		start := startFrame()
		openSession(t, f, start)
		if frame := f.control.lastFrame(t); frame.Response != f.opened {
			t.Error("a abertura não levou a resposta do aperto de mão")
		}

		f.send(dto.WSClientFrame{Type: "send", Data: "oi"})
		synctest.Wait()
		f.assertEvents(t, `socket.Enviar "oi"`, `controle.Escrever message #1 out "oi" 2B`)

		f.deliver("eco: oi")
		synctest.Wait()
		f.assertEvents(t, `controle.Escrever message #2 in "eco: oi" 7B`)

		// O conteúdo binário vem em base64, e vai ao destino em bytes.
		f.send(dto.WSClientFrame{Type: "send", Binary: true, Data: "AAEC"})
		synctest.Wait()
		f.assertEvents(t, `socket.EnviarBinario [0 1 2]`, `controle.Escrever message #3 out "AAEC" (binária) 3B`)

		// O texto vai como veio, mesmo com cara de base64 e de vazio.
		f.send(dto.WSClientFrame{Type: "send", Data: ""})
		synctest.Wait()
		f.assertEvents(t, `socket.Enviar ""`, `controle.Escrever message #4 out "" 0B`)

		// O que não é send nem close é ignorado, sem resposta: a sessão
		// segue.
		for _, typ := range []string{"start", "ping", "", "SEND"} {
			f.send(dto.WSClientFrame{Type: typ, Data: "ignorada", Request: testRequest()})
			synctest.Wait()
			f.assertEvents(t)
		}

		const convSummary = `status=101 conversa=[#1 out "oi" 2B, #2 in "eco: oi" 7B, #3 out "AAEC" (binária) 3B, #4 out "" 0B] total=4 bytes=12 duração=42.5 fim=4001 "tchau"`
		f.send(dto.WSClientFrame{Type: "close", Code: 4001, Reason: "tchau"})
		assertFinished(t, f)
		f.assertEvents(t,
			`socket.Fechar 4001 "tchau"`,
			"controle.Escrever closed "+convSummary,
			`execucao.RegistrarHistorico "sala" WS `+convSummary,
			"controle.Fechar",
			"socket.Encerrar",
		)

		// O resumo é o mesmo na interface e no histórico, e é uma cópia: a
		// resposta do aperto de mão, que a abertura levou, não ganha a
		// conversa.
		endFrame := f.control.lastFrame(t)
		if endFrame.Response == nil || endFrame.Response != f.runner.recordedResp || endFrame.Response == f.opened {
			t.Error("o closed e o histórico não levam o mesmo resumo, ou levam a resposta do aperto de mão")
		}
		if f.opened.Messages != nil || f.opened.MessageCount != 0 || f.opened.Close != nil || f.opened.Size != 0 || f.opened.DurationMS != 0 {
			t.Errorf("a resposta do aperto de mão foi alterada: %+v", f.opened)
		}
		if !endFrame.Response.WebSocket || endFrame.Response.Request.URL != "ws://destino.test/sala" {
			t.Errorf("o resumo perdeu o retrato do aperto de mão: %+v", endFrame.Response)
		}
		if f.runner.recordedReq != start.Request {
			t.Error("o histórico não recebeu a requisição do start")
		}
		if f.counter.total.Load() != 1 {
			t.Errorf("a sessão contou %d execuções, quer 1", f.counter.total.Load())
		}
	})
}

// Como cada sessão termina, e o que fica como despedida no resumo. Vale a
// primeira: as pontas seguintes só ecoam o que já acabou.
func TestProxySessionEndings(t *testing.T) {
	const (
		emptyConv = "status=101 conversa=[] total=0 bytes=0 duração=42.5 "
		closeCtrl = "controle.Fechar"
		shutdown  = "socket.Encerrar"
	)
	// endSeq monta o que a sessão faz ao acabar, depois do que cada caso tem de
	// próprio: o resumo para a interface, o histórico, a despedida e a
	// conexão com o destino derrubada.
	endSeq := func(summary string, prefix ...string) []string {
		return slices.Concat(prefix, []string{"controle.Escrever closed " + summary, `execucao.RegistrarHistorico "sala" WS ` + summary, closeCtrl, shutdown})
	}
	cases := []struct {
		name   string
		locale i18n.Locale
		setup  func(f *fixture)
		finish func(f *fixture)
		want   []string
	}{
		{
			name:   "a interface pede o fim sem dizer o código: vale o 1000",
			finish: func(f *fixture) { f.send(dto.WSClientFrame{Type: "close", Reason: "fui"}) },
			want:   endSeq(emptyConv+`fim=1000 "fui"`, `socket.Fechar 1000 "fui"`),
		},
		{
			name:   "a interface pede o fim sem motivo",
			finish: func(f *fixture) { f.send(dto.WSClientFrame{Type: "close", Code: 3000}) },
			want:   endSeq(emptyConv+`fim=3000 ""`, `socket.Fechar 3000 ""`),
		},
		{
			// A aba fechou, a página foi recarregada: a sessão vai junto, e o
			// destino recebe a despedida normal.
			name:   "a interface some",
			finish: func(f *fixture) { f.disconnect() },
			want:   endSeq(emptyConv+`fim=1000 "encerrado por aqui"`, `socket.Fechar 1000 ""`),
		},
		{
			name: "a interface some, em inglês", locale: i18n.En,
			finish: func(f *fixture) { f.disconnect() },
			want:   endSeq(emptyConv+`fim=1000 "closed on this side"`, `socket.Fechar 1000 ""`),
		},
		{
			// O destino caiu sem despedida: é o 1006, com o motivo. A leitura
			// da interface cai com a conversa, e o que ela anotaria já não
			// vale — o fim é o primeiro.
			name:   "o destino cai",
			finish: func(f *fixture) { f.drop(errors.New("conexão reiniciada pelo destino")) },
			want:   endSeq(emptyConv+`fim=1006 "conexão reiniciada pelo destino"`, `socket.Fechar 1000 ""`),
		},
		{
			// O contexto que cai no meio da leitura do destino é o fim por
			// aqui, no idioma de quem abriu a conexão.
			name: "a leitura do destino é cancelada, em espanhol", locale: i18n.Es,
			finish: func(f *fixture) { f.drop(context.Canceled) },
			want:   endSeq(emptyConv+`fim=1000 "cerrado desde este lado"`, `socket.Fechar 1000 ""`),
		},
		{
			// O envio que falha encerra a sessão: a interface recebe o erro,
			// e depois o resumo com ele como motivo. O destino não recebe
			// despedida: a conexão com ele é derrubada.
			name:   "o envio falha",
			setup:  func(f *fixture) { f.socket.sendErr = errors.New("o destino não recebe mais") },
			finish: func(f *fixture) { f.send(dto.WSClientFrame{Type: "send", Data: "oi"}) },
			want: endSeq(emptyConv+`fim=1006 "o destino não recebe mais"`,
				`socket.Enviar "oi"`, `controle.Escrever error "o destino não recebe mais"`),
		},
		{
			name:   "o envio binário falha",
			setup:  func(f *fixture) { f.socket.sendErr = errors.New("o destino não recebe mais") },
			finish: func(f *fixture) { f.send(dto.WSClientFrame{Type: "send", Binary: true, Data: "AAEC"}) },
			want: endSeq(emptyConv+`fim=1006 "o destino não recebe mais"`,
				`socket.EnviarBinario [0 1 2]`, `controle.Escrever error "o destino não recebe mais"`),
		},
		{
			// O base64 que não se lê nem chega ao destino.
			name:   "o conteúdo binário não é base64",
			finish: func(f *fixture) { f.send(dto.WSClientFrame{Type: "send", Binary: true, Data: "%%%"}) },
			want: endSeq(emptyConv+`fim=1006 "conteúdo binário inválido: illegal base64 data at input byte 0"`,
				`controle.Escrever error "conteúdo binário inválido: illegal base64 data at input byte 0"`),
		},
		{
			name: "o conteúdo binário não é base64, em inglês", locale: i18n.En,
			finish: func(f *fixture) { f.send(dto.WSClientFrame{Type: "send", Binary: true, Data: "%%%"}) },
			want: endSeq(emptyConv+`fim=1006 "invalid binary content: illegal base64 data at input byte 0"`,
				`controle.Escrever error "invalid binary content: illegal base64 data at input byte 0"`),
		},
		{
			name: "o conteúdo binário não é base64, em espanhol", locale: i18n.Es,
			finish: func(f *fixture) { f.send(dto.WSClientFrame{Type: "send", Binary: true, Data: "%%%"}) },
			want: endSeq(emptyConv+`fim=1006 "contenido binario no válido: illegal base64 data at input byte 0"`,
				`controle.Escrever error "contenido binario no válido: illegal base64 data at input byte 0"`),
		},
		{
			// O erro do envio não chega à interface: a sessão termina do
			// mesmo jeito.
			name: "o envio falha e a interface não recebe o erro",
			setup: func(f *fixture) {
				f.socket.sendErr = errors.New("o destino não recebe mais")
				f.control.failures = map[string]error{"error": errors.New("a interface sumiu")}
			},
			finish: func(f *fixture) { f.send(dto.WSClientFrame{Type: "send", Data: "oi"}) },
			want: endSeq(emptyConv+`fim=1006 "o destino não recebe mais"`,
				`socket.Enviar "oi"`, `controle.Escrever error "o destino não recebe mais"`),
		},
		{
			// A mensagem do destino que a interface não recebe: quem lê do
			// destino para, e a sessão acaba por aqui.
			name:   "a interface não recebe o que veio do destino",
			setup:  func(f *fixture) { f.control.failures = map[string]error{"message": errors.New("a interface sumiu")} },
			finish: func(f *fixture) { f.deliver("x") },
			want: endSeq(`status=101 conversa=[#1 in "x" 1B] total=1 bytes=1 duração=42.5 fim=1000 "encerrado por aqui"`,
				`controle.Escrever message #1 in "x" 1B`, `socket.Fechar 1000 ""`),
		},
		{
			// O resumo que a interface não recebe não impede o histórico nem
			// a despedida.
			name:   "a interface não recebe o resumo",
			setup:  func(f *fixture) { f.control.failures = map[string]error{"closed": errors.New("a interface sumiu")} },
			finish: func(f *fixture) { f.send(dto.WSClientFrame{Type: "close", Code: 1000}) },
			want:   endSeq(emptyConv+`fim=1000 ""`, `socket.Fechar 1000 ""`),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newFixture()
				if tc.setup != nil {
					tc.setup(f)
				}
				ctx := t.Context()
				if tc.locale != "" {
					ctx = i18n.WithLocale(ctx, tc.locale)
				}
				f.start(ctx)
				f.send(startFrame())
				synctest.Wait()
				f.assertEvents(t, preparedEvent, countedEvent, dialedEvent, cookiesSavedEvent, openedEvent)

				tc.finish(f)
				assertFinished(t, f)
				f.assertEvents(t, tc.want...)
			})
		})
	}
}

// A despedida que vale é a primeira, venha de onde vier: a do destino que
// chega depois de a interface ter pedido o fim não troca o que já ficou.
func TestProxyFirstCloseWins(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture()
		// O destino demora a devolver a despedida: o Close volta, e a
		// leitura dele segue de pé.
		f.socket.onClose = nil
		openSession(t, f, startFrame())

		f.send(dto.WSClientFrame{Type: "close", Code: 4000, Reason: "da interface"})
		synctest.Wait()
		f.assertEvents(t, `socket.Fechar 4000 "da interface"`)

		f.drop(errors.New("do destino"))
		assertFinished(t, f)
		const summary = `status=101 conversa=[] total=0 bytes=0 duração=42.5 fim=4000 "da interface"`
		f.assertEvents(t,
			// A leitura da interface caiu com a conversa, e por ela vem uma
			// segunda despedida ao destino — que já foi embora.
			`socket.Fechar 1000 ""`,
			"controle.Escrever closed "+summary, `execucao.RegistrarHistorico "sala" WS `+summary, "controle.Fechar", "socket.Encerrar")
	})
}

// A interface some e o destino não devolve a despedida: a conversa acaba
// assim mesmo. Quem lê do destino é derrubado antes de ser esperado — sem
// isso ficaria parado numa leitura que nunca volta, e a sessão nunca sairia.
func TestProxyDoesNotHangWhenRemoteSkipsCloseAck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture()
		f.socket.onClose = nil
		openSession(t, f, startFrame())
		f.disconnect()
		assertFinished(t, f)
		const summary = `status=101 conversa=[] total=0 bytes=0 duração=42.5 fim=1000 "encerrado por aqui"`
		f.assertEvents(t, `socket.Fechar 1000 ""`, "controle.Escrever closed "+summary, `execucao.RegistrarHistorico "sala" WS `+summary, "controle.Fechar", "socket.Encerrar")
	})
}

// O histórico é de quem pede: por padrão a sessão é gravada; com saveHistory
// falso, não — e o resto do fim não muda.
func TestProxyRecordsHistoryOnlyWhenRequested(t *testing.T) {
	yes, no := true, false
	for name, save := range map[string]*bool{"por padrão": nil, "pedido": &yes, "dispensado": &no} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newFixture()
				start := startFrame()
				start.SaveHistory = save
				openSession(t, f, start)
				f.disconnect()
				assertFinished(t, f)
				const summary = `status=101 conversa=[] total=0 bytes=0 duração=42.5 fim=1000 "encerrado por aqui"`
				want := []string{`socket.Fechar 1000 ""`, "controle.Escrever closed " + summary}
				if save == nil || *save {
					want = append(want, `execucao.RegistrarHistorico "sala" WS `+summary)
				}
				f.assertEvents(t, append(want, "controle.Fechar", "socket.Encerrar")...)
			})
		})
	}
}

// A abertura que a interface não recebe: a sessão nem começa. Nada de
// conversa, de histórico nem de despedida — só a conexão com o destino, que
// já estava aberta, é derrubada.
func TestProxyOpenWriteFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture()
		f.control.failures = map[string]error{"open": errors.New("a interface sumiu")}
		f.start(t.Context())
		f.send(startFrame())
		assertFinished(t, f)
		f.assertEvents(t, preparedEvent, countedEvent, dialedEvent, cookiesSavedEvent, openedEvent, "socket.Encerrar")
	})
}

// A mensagem enviada que a interface não recebe de volta: a conversa para na
// hora, sem despedida ao destino, e o fim segue — o resumo, o histórico, a
// despedida da interface e a conexão com o destino derrubada.
//
// O resumo desse fim pode ir sem a despedida: a conversa sai sem esperar quem
// lê do destino, que é quem a anotaria (o contexto dele caiu), e o resumo é
// tirado logo em seguida. Por isso a conferência daqui não olha o fim.
func TestProxySentMessageEchoFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture()
		f.control.failures = map[string]error{"message": errors.New("a interface sumiu")}
		openSession(t, f, startFrame())

		f.send(dto.WSClientFrame{Type: "send", Data: "oi"})
		assertFinished(t, f)
		// A conversa que sai sem esperar quem lê do destino derruba o contexto
		// dela ao sair: é só por ele que essa leitura para. Com ele de pé, o
		// que o destino mandasse depois do fim ainda seria registrado e
		// repassado à interface, até a conexão com ele ser derrubada.
		if convCtx := f.socket.convCtx.Load(); convCtx == nil || (*convCtx).Err() == nil {
			t.Error("a conversa saiu com o contexto dela de pé: quem lê do destino seguiria lendo depois do fim")
		}
		synctest.Wait()
		got := f.drain()
		const summary = `status=101 conversa=[#1 out "oi" 2B] total=1 bytes=2 duração=42.5`
		want := []string{`socket.Enviar "oi"`, `controle.Escrever message #1 out "oi" 2B`,
			"controle.Escrever closed " + summary, `execucao.RegistrarHistorico "sala" WS ` + summary, "controle.Fechar", "socket.Encerrar"}
		if len(got) != len(want) {
			t.Fatalf("o serviço fez\n  %s\nquer\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
		}
		for i := range want {
			// O fim, quando chega a tempo ao resumo, é o de quem encerrou
			// por aqui.
			if got[i] != want[i] && got[i] != want[i]+` fim=1000 "encerrado por aqui"` {
				t.Errorf("passo %d = %s\nquer      %s (com ou sem o fim)", i, got[i], want[i])
			}
		}
	})
}

// As duas pontas falam quando querem, cada uma na sua goroutine, e a ordem em
// que as mensagens entram na conversa é a ordem em que cada lado termina o
// seu passo: o envio só é registrado depois de voltar do destino. Se a
// resposta do destino chega antes disso — o eco de um destino rápido —, ela é
// registrada e numerada primeiro: a "volta" sai antes da "ida".
func TestProxyReplyMayPrecedeSendAck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture()
		openSession(t, f, startFrame())

		// O destino responde enquanto o envio ainda não voltou, e o envio só
		// volta depois de a resposta ter sido entregue à interface.
		delivered := make(chan struct{})
		f.control.onWrite = func(frame dto.WSServerFrame) {
			if frame.Message != nil && frame.Message.Direction == execution.WSReceived {
				close(delivered)
			}
		}
		f.socket.onSend = func() {
			f.deliver("eco: oi")
			<-delivered
		}
		f.send(dto.WSClientFrame{Type: "send", Data: "oi"})
		synctest.Wait()
		f.assertEvents(t, `socket.Enviar "oi"`, `controle.Escrever message #1 in "eco: oi" 7B`, `controle.Escrever message #2 out "oi" 2B`)

		f.send(dto.WSClientFrame{Type: "close"})
		assertFinished(t, f)
		const summary = `status=101 conversa=[#1 in "eco: oi" 7B, #2 out "oi" 2B] total=2 bytes=9 duração=42.5 fim=1000 ""`
		f.assertEvents(t, `socket.Fechar 1000 ""`, "controle.Escrever closed "+summary, `execucao.RegistrarHistorico "sala" WS `+summary, "controle.Fechar", "socket.Encerrar")
	})
}

// O resumo só é tirado depois de quem lê do destino ter parado: a mensagem
// que ele estava entregando à interface quando a sessão acabou ainda entra
// inteira — registrada e escrita — antes do `closed`. Vale para os dois
// jeitos de a conversa sair: o envio que falha e a interface que some.
func TestProxyWaitsForRemoteReaderBeforeSummary(t *testing.T) {
	cases := []struct {
		name   string
		setup  func(f *fixture)
		finish func(f *fixture)
		before []string // o que a sessão faz até parar à espera do destino
		end    string   // a despedida do resumo
	}{
		{
			name:   "o envio que falha",
			setup:  func(f *fixture) { f.socket.sendErr = errors.New("o destino não recebe mais") },
			finish: func(f *fixture) { f.send(dto.WSClientFrame{Type: "send", Data: "oi"}) },
			before: []string{`socket.Enviar "oi"`, `controle.Escrever error "o destino não recebe mais"`},
			end:    `fim=1006 "o destino não recebe mais"`,
		},
		{
			name:   "a interface que some",
			finish: func(f *fixture) { f.disconnect() },
			before: []string{`socket.Fechar 1000 ""`},
			end:    `fim=1000 "encerrado por aqui"`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newFixture()
				// O destino não devolve a despedida: quem lê dele só para
				// quando a conversa cai.
				f.socket.onClose = nil
				if tc.setup != nil {
					tc.setup(f)
				}
				// A entrega de uma mensagem do destino fica presa até o
				// teste soltar.
				release := make(chan struct{})
				f.control.onWrite = func(frame dto.WSServerFrame) {
					if frame.Message != nil && frame.Message.Direction == execution.WSReceived {
						<-release
					}
				}
				openSession(t, f, startFrame())
				f.deliver("no meio do caminho")
				synctest.Wait()
				f.assertEvents(t, `controle.Escrever message #1 in "no meio do caminho" 18B`)

				tc.finish(f)
				synctest.Wait()
				// A sessão acabou para a interface, e está parada à espera de
				// quem lê do destino: nada de resumo ainda.
				f.assertEvents(t, tc.before...)
				select {
				case err := <-f.done:
					t.Fatalf("Proxy voltou (%v) sem esperar quem lia do destino", err)
				default:
				}

				close(release)
				assertFinished(t, f)
				summary := `status=101 conversa=[#1 in "no meio do caminho" 18B] total=1 bytes=18 duração=42.5 ` + tc.end
				f.assertEvents(t, "controle.Escrever closed "+summary, `execucao.RegistrarHistorico "sala" WS `+summary, "controle.Fechar", "socket.Encerrar")
			})
		})
	}
}

// A conversa guarda só o começo (maxStoredMessages): uma sessão pode
// ficar aberta o dia todo. O total e o tamanho seguem contando o que passou.
func TestConversationCapsStoredMessages(t *testing.T) {
	c := &conversation{response: &execution.Response{WebSocket: true, Status: 101}}
	totalBytes := int64(0)
	for i := range maxStoredMessages + 3 {
		c.record(execution.WSMessage{Index: i + 1, Direction: execution.WSReceived, Data: "x", Size: i})
		totalBytes += int64(i)
	}
	summary := c.summary(7)
	if len(summary.Messages) != 500 || summary.Messages[0].Index != 1 || summary.Messages[499].Index != 500 {
		t.Errorf("guardadas = %d mensagens; quer as 500 primeiras", len(summary.Messages))
	}
	if summary.MessageCount != 503 || summary.Size != totalBytes || summary.DurationMS != 7 || summary.Close != nil {
		t.Errorf("resumo = total %d, %d bytes, duração %v, fim %v; quer 503, %d, 7 e nenhum fim", summary.MessageCount, summary.Size, summary.DurationMS, summary.Close, totalBytes)
	}

	// A sessão sem mensagem nenhuma sai sem a lista, e não com uma vazia.
	empty := (&conversation{response: &execution.Response{Status: 101}}).summary(0)
	if empty.Messages != nil || empty.MessageCount != 0 || empty.Size != 0 {
		t.Errorf("resumo da sessão sem mensagens = %+v", empty)
	}

	// A primeira despedida fica; a segunda não a troca.
	c.end(execution.WSClose{Code: 4000, Reason: "primeira"})
	c.end(execution.WSClose{Code: 1006, Reason: "segunda"})
	if closeInfo := c.summary(0).Close; closeInfo == nil || *closeInfo != (execution.WSClose{Code: 4000, Reason: "primeira"}) {
		t.Errorf("fim = %+v, quer a primeira despedida", closeInfo)
	}
}

// sendOverSocket manda o texto como veio, ou os bytes que o base64 diz
// quando a mensagem é binária; o base64 que não se lê é recusado sem ir ao
// destino, com a causa na frase.
func TestSendOverSocket(t *testing.T) {
	cases := []struct {
		name  string
		frame dto.WSClientFrame
		event string
		want  string // a mensagem devolvida
		err   string
	}{
		{"texto", dto.WSClientFrame{Data: "oi"}, `socket.Enviar "oi"`, `#1 out "oi" 2B`, ""},
		{"texto com cara de base64", dto.WSClientFrame{Data: "AAEC"}, `socket.Enviar "AAEC"`, `#1 out "AAEC" 4B`, ""},
		{"binário", dto.WSClientFrame{Binary: true, Data: "AAEC"}, `socket.EnviarBinario [0 1 2]`, `#1 out "AAEC" (binária) 3B`, ""},
		{"binário vazio", dto.WSClientFrame{Binary: true}, `socket.EnviarBinario []`, `#1 out "" (binária) 0B`, ""},
		{"binário com o preenchimento do base64", dto.WSClientFrame{Binary: true, Data: "AAE="}, `socket.EnviarBinario [0 1]`, `#1 out "AAE=" (binária) 2B`, ""},
		{"binário com dois de preenchimento", dto.WSClientFrame{Binary: true, Data: "/w=="}, `socket.EnviarBinario [255]`, `#1 out "/w==" (binária) 1B`, ""},
		{"binário sem o preenchimento que faltava", dto.WSClientFrame{Binary: true, Data: "AAE"}, "", "", "conteúdo binário inválido: illegal base64 data at input byte 0"},
		{"binário com base64 de URL", dto.WSClientFrame{Binary: true, Data: "_-8="}, "", "", "conteúdo binário inválido: illegal base64 data at input byte 0"},
		{"binário com o base64 pela metade", dto.WSClientFrame{Binary: true, Data: "AAEC!"}, "", "", "conteúdo binário inválido: illegal base64 data at input byte 4"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			session := &fakeSocket{callLog: &callLog{}}
			m, err := sendOverSocket(t.Context(), session, tc.frame)
			if tc.err != "" {
				if err == nil || err.Error() != tc.err || m != (execution.WSMessage{}) {
					t.Errorf("envio = %+v, %v; quer a recusa %q", m, err, tc.err)
				}
				if got := session.drain(); len(got) != 0 {
					t.Errorf("o base64 recusado foi ao destino: %q", got)
				}
				return
			}
			if err != nil || summarizeMessage(m) != tc.want {
				t.Errorf("envio = %s, %v; quer %s", summarizeMessage(m), err, tc.want)
			}
			if got := session.drain(); !slices.Equal(got, []string{tc.event}) {
				t.Errorf("o destino recebeu %q, quer %q", got, tc.event)
			}
		})
	}
}

// fakeDialer é o runner dos testes de montagem: recusa toda sessão, ou
// devolve a sessão que tem.
type fakeDialer struct {
	// socket é o que OpenSocket devolve quando não falha.
	socket *httpclient.Socket
	// err é o erro de OpenSocket; response vem junto, nos dois casos.
	err      error
	response *execution.Response
	// receivedSpec é a requisição montada do último OpenSocket.
	receivedSpec httpclient.Spec
}

// Retorna *httpclient.Socket tipado nil na falha, como o discador real.
func (d *fakeDialer) OpenSocket(_ context.Context, spec httpclient.Spec) (*httpclient.Socket, *execution.Response, error) {
	d.receivedSpec = spec
	if d.err != nil {
		return nil, d.response, d.err
	}
	return d.socket, d.response, nil
}

// NewService liga o serviço ao runner: a sessão que ele abre é a que o
// serviço conduz, e a recusa dele chega com a resposta — e sem sessão: o
// ponteiro nulo que vem com o erro vira o nil sem tipo.
func TestNewServiceOpensViaRunner(t *testing.T) {
	rejected := &execution.Response{WebSocket: true, Error: "recusada"}
	d := &fakeDialer{err: errors.New("o destino recusou"), response: rejected}
	svc := NewService(&fakeRunner{callLog: &callLog{}}, d, &fakeCounter{callLog: &callLog{}})
	session, resp, err := svc.open(t.Context(), httpclient.Spec{URL: "ws://destino.test"})
	if session != nil {
		t.Errorf("a recusa devolveu uma sessão que não é nil: %#v", session)
	}
	if resp != rejected || err != d.err || d.receivedSpec.URL != "ws://destino.test" {
		t.Errorf("recusa = %+v, %v (pedida %q); quer a resposta e o erro do runner", resp, err, d.receivedSpec.URL)
	}

	opened := &execution.Response{WebSocket: true, Status: 101}
	d = &fakeDialer{socket: &httpclient.Socket{}, response: opened}
	svc = NewService(&fakeRunner{callLog: &callLog{}}, d, &fakeCounter{callLog: &callLog{}})
	session, resp, err = svc.open(t.Context(), httpclient.Spec{URL: "ws://destino.test"})
	if err != nil || resp != opened {
		t.Fatalf("abertura = %+v, %v", resp, err)
	}
	if got, ok := session.(*httpclient.Socket); !ok || got != d.socket {
		t.Errorf("a sessão devolvida (%T) não é a que o runner abriu", session)
	}
}

// Montado por NewService, o serviço atende a recusa do destino do começo ao
// fim sem tocar na sessão que não existe.
func TestNewServiceRemoteRejects(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture()
		rejected := &execution.Response{WebSocket: true, Error: "recusada"}
		f.svc = NewService(f.runner, &fakeDialer{err: errors.New("o destino recusou"), response: rejected}, f.counter)
		f.start(t.Context())
		f.send(startFrame())
		assertFinished(t, f)
		f.assertEvents(t, preparedEvent, countedEvent, `controle.Escrever error "recusada" status=0 erro="recusada"`, cookiesSavedEvent,
			`execucao.RegistrarHistorico "sala" WS status=0 erro="recusada"`, "controle.Fechar")
	})
}

// Um serviço só atende várias sessões ao mesmo tempo: o que cada uma acumula
// é dela, e a conversa de uma não aparece no resumo da outra.
func TestProxyHandlesConcurrentSessions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const sessionCount = 8
		exec := &concurrentRunner{summaries: map[string]*execution.Response{}}
		sockets := map[string]*fakeSocket{}
		controls := make([]*fakeControl, sessionCount)
		doneChans := make([]chan error, sessionCount)
		for i := range sessionCount {
			s := &fakeSocket{callLog: &callLog{}, fromRemote: make(chan received)}
			s.onClose = s.ackClose
			sockets[fmt.Sprintf("ws://destino.test/%d", i)] = s
			controls[i] = &fakeControl{callLog: &callLog{}, inbox: make(chan readResult)}
			doneChans[i] = make(chan error, 1)
		}
		svc := &Service{
			runner: exec, runs: &fakeCounter{callLog: &callLog{}},
			open: func(_ context.Context, spec httpclient.Spec) (socket, *execution.Response, error) {
				return sockets[spec.URL], &execution.Response{WebSocket: true, Status: 101}, nil
			},
		}

		for i := range sessionCount {
			go func() { doneChans[i] <- svc.Proxy(t.Context(), controls[i]) }()
			controls[i].inbox <- readResult{frame: dto.WSClientFrame{Type: "start",
				Request: &collection.Request{Name: fmt.Sprintf("sessão %d", i), URL: fmt.Sprintf("ws://destino.test/%d", i)}}}
		}
		synctest.Wait()
		// Cada sessão manda um número diferente de mensagens, todas ao mesmo
		// tempo.
		for j := range sessionCount {
			for i := j; i < sessionCount; i++ {
				controls[i].inbox <- readResult{frame: dto.WSClientFrame{Type: "send", Data: fmt.Sprintf("sessão %d, mensagem %d", i, j)}}
			}
		}
		synctest.Wait()
		for i := range sessionCount {
			controls[i].inbox <- readResult{frame: dto.WSClientFrame{Type: "close"}}
		}
		for i := range sessionCount {
			if err := <-doneChans[i]; err != nil {
				t.Fatalf("sessão %d: %v", i, err)
			}
			summary := exec.summary(fmt.Sprintf("sessão %d", i))
			if summary == nil || summary.MessageCount != i+1 || len(summary.Messages) != i+1 {
				t.Fatalf("sessão %d: resumo = %+v, quer %d mensagens", i, summary, i+1)
			}
			for j, m := range summary.Messages {
				if want := fmt.Sprintf("sessão %d, mensagem %d", i, j); m.Data != want || m.Index != j+1 {
					t.Errorf("sessão %d: mensagem %d = #%d %q, quer #%d %q", i, j, m.Index, m.Data, j+1, want)
				}
			}
		}
	})
}
