package service

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/i18n"
	domsvc "github.com/lasfh/resqui/internal/domain/service"
)

type fakeConsoleService struct {
	*recorder
	status  domsvc.ServiceStatus
	backlog []domsvc.ServiceLogLine
	dropped uint64
	reset   bool
	events  chan domsvc.ServiceEvent
	cancels int
	pending int
}

func (c *fakeConsoleService) CheckClientAndManager(_ context.Context, fromMCP bool) error {
	return c.record("ConferirClienteEGerente peloMCP=%t", fromMCP)
}

func (c *fakeConsoleService) Subscribe(_ context.Context, id string, after uint64, locale i18n.Locale, fromMCP bool) (domsvc.ServiceStatus, []domsvc.ServiceLogLine, uint64, bool, <-chan domsvc.ServiceEvent, func(), error) {
	if err := c.record("Subscribe %s depois=%d idioma=%s peloMCP=%t", id, after, locale, fromMCP); err != nil {
		return domsvc.ServiceStatus{}, nil, 0, false, nil, nil, err
	}
	cancel := func() {
		c.cancels++
		c.pending += len(c.events)
	}
	return c.status, c.backlog, c.dropped, c.reset, c.events, cancel, nil
}

func logLine(seq uint64, text string) domsvc.ServiceLogLine {
	return domsvc.ServiceLogLine{Seq: seq, T: time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC), Src: domsvc.ServiceLogStdout, Text: text}
}

const (
	eventState    = "event: state\ndata: {\"serviceId\":\"s1\",\"state\":\"ready\",\"since\":\"0001-01-01T00:00:00Z\"}\n\n"
	eventStarting = "event: state\ndata: {\"serviceId\":\"s1\",\"state\":\"starting\",\"since\":\"0001-01-01T00:00:00Z\"}\n\n"
	eventReset    = "event: reset\ndata: {}\n\n"
	heartbeatLine = ":\n\n"
)

func eventLog(seq, text string) string {
	return "event: log\ndata: {\"seq\":" + seq + ",\"t\":\"2026-12-21T10:00:00Z\",\"src\":\"stdout\",\"text\":\"" + text + "\"}\n\n"
}

func eventDropped(n string) string { return "event: dropped\ndata: {\"n\":" + n + "}\n\n" }

func closedChan(events ...any) chan domsvc.ServiceEvent {
	c := make(chan domsvc.ServiceEvent, len(events))
	for _, e := range events {
		switch v := e.(type) {
		case domsvc.ServiceEvent:
			c <- v
		case domsvc.ServiceStatus:
			st := v
			c <- domsvc.ServiceEvent{Status: &st}
		case *domsvc.ServiceStatus:
			c <- domsvc.ServiceEvent{Status: v}
		case domsvc.ServiceLogLine:
			l := v
			c <- domsvc.ServiceEvent{Log: &l}
		case *domsvc.ServiceLogLine:
			c <- domsvc.ServiceEvent{Log: v}
		default:
			c <- domsvc.ServiceEvent{}
		}
	}
	close(c)
	return c
}

func serveConsole(t *testing.T, h *Handler, w http.ResponseWriter, r *http.Request) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.Events(w, r)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("o console não terminou")
	}
}

func TestConsoleRejectsBeforeOpeningStream(t *testing.T) {
	const invalidAfter = "after inválido: use o seq da última linha recebida"
	cases := []struct {
		name      string
		query     string
		fromMCP   bool
		locale    i18n.Locale
		errs      map[string]error
		status    int
		wantBody  string
		wantCalls []string
	}{
		{
			// A recusa ao MCP vem antes de o after ser conferido.
			name: "pelo MCP, com after inválido", query: "?after=abc", fromMCP: true,
			errs:      map[string]error{"ConferirClienteEGerente": appErr(apperr.Forbidden, "o cliente MCP não pode ver nem mexer nos serviços em contêiner")},
			status:    http.StatusForbidden,
			wantBody:  `{"error":"o cliente MCP não pode ver nem mexer nos serviços em contêiner"}`,
			wantCalls: []string{"ConferirClienteEGerente peloMCP=true"},
		},
		{
			name: "sem gerente, com after inválido", query: "?after=abc",
			errs:      map[string]error{"ConferirClienteEGerente": appErr(apperr.Unavailable, "os serviços em contêiner não estão disponíveis nesta compilação")},
			status:    http.StatusServiceUnavailable,
			wantBody:  `{"error":"os serviços em contêiner não estão disponíveis nesta compilação"}`,
			wantCalls: []string{"ConferirClienteEGerente peloMCP=false"},
		},
		{
			// O after que não é número é recusado antes de o serviço ser
			// buscado: nada é assinado.
			name: "after que não é número", query: "?after=abc",
			status: http.StatusBadRequest, wantBody: `{"error":"` + invalidAfter + `"}`, wantCalls: []string{"ConferirClienteEGerente peloMCP=false"},
		},
		{
			name: "after negativo", query: "?after=-1",
			status: http.StatusBadRequest, wantBody: `{"error":"` + invalidAfter + `"}`, wantCalls: []string{"ConferirClienteEGerente peloMCP=false"},
		},
		{
			name: "after com casas", query: "?after=1.5",
			status: http.StatusBadRequest, wantBody: `{"error":"` + invalidAfter + `"}`, wantCalls: []string{"ConferirClienteEGerente peloMCP=false"},
		},
		{
			name: "after maior que 64 bits", query: "?after=18446744073709551616",
			status: http.StatusBadRequest, wantBody: `{"error":"` + invalidAfter + `"}`, wantCalls: []string{"ConferirClienteEGerente peloMCP=false"},
		},
		{
			// O after é um número decimal, e só: o que o ParseUint aceitaria
			// noutra base (o prefixo 0x, o sublinhado) também não serve.
			name: "after em hexadecimal", query: "?after=0x10",
			status: http.StatusBadRequest, wantBody: `{"error":"` + invalidAfter + `"}`, wantCalls: []string{"ConferirClienteEGerente peloMCP=false"},
		},
		{
			name: "after com sublinhado", query: "?after=1_000",
			status: http.StatusBadRequest, wantBody: `{"error":"` + invalidAfter + `"}`, wantCalls: []string{"ConferirClienteEGerente peloMCP=false"},
		},
		{
			// O + da consulta é um espaço, e o %2B é o sinal: nenhum dos dois
			// serve.
			name: "after com sinal", query: "?after=%2B1",
			status: http.StatusBadRequest, wantBody: `{"error":"` + invalidAfter + `"}`, wantCalls: []string{"ConferirClienteEGerente peloMCP=false"},
		},
		{
			name: "after inválido, em inglês", query: "?after=abc", locale: i18n.En,
			status: http.StatusBadRequest, wantBody: `{"error":"invalid after: use the seq of the last line received"}`, wantCalls: []string{"ConferirClienteEGerente peloMCP=false"},
		},
		{
			name: "after inválido, em espanhol", query: "?after=abc", locale: i18n.Es,
			status: http.StatusBadRequest, wantBody: `{"error":"after no válido: usa el seq de la última línea recibida"}`, wantCalls: []string{"ConferirClienteEGerente peloMCP=false"},
		},
		{
			name: "serviço que não existe", query: "?after=7",
			errs:      map[string]error{"Subscribe": appErr(apperr.NotFound, "buscar serviço: não encontrado")},
			status:    http.StatusNotFound,
			wantBody:  `{"error":"buscar serviço: não encontrado"}`,
			wantCalls: []string{"ConferirClienteEGerente peloMCP=false", "Subscribe s1 depois=7 idioma=pt-BR peloMCP=false"},
		},
		{
			name:      "falha do banco ao buscar o serviço",
			errs:      map[string]error{"Subscribe": appErr(apperr.Internal, "buscar serviço: disco cheio")},
			status:    http.StatusInternalServerError,
			wantBody:  `{"error":"erro interno do servidor"}`,
			wantCalls: []string{"ConferirClienteEGerente peloMCP=false", "Subscribe s1 depois=0 idioma=pt-BR peloMCP=false"},
		},
		{
			// Erros sem tipo na conferência inicial viram 500 com log, sem assinar.
			name:      "a conferência que falha sem tipo",
			errs:      map[string]error{"ConferirClienteEGerente": errors.New("erro que ninguém classificou")},
			status:    http.StatusInternalServerError,
			wantBody:  `{"error":"erro interno do servidor"}`,
			wantCalls: []string{"ConferirClienteEGerente peloMCP=false"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := &recorder{errs: c.errs}
			console := &fakeConsoleService{}
			var log bytes.Buffer
			h := newTestHandler(a, console, &log)

			r := httptest.NewRequest(http.MethodGet, "/"+c.query, nil)
			r.SetPathValue("id", "s1")
			if c.fromMCP {
				r.Header.Set(handler.ClientHeader, handler.ClientMCP)
			}
			if c.locale != "" {
				r = r.WithContext(i18n.WithLocale(r.Context(), c.locale))
			}
			rec := httptest.NewRecorder()
			w := &singleWriter{ResponseWriter: rec}
			serveConsole(t, h, w, r)

			if rec.Code != c.status || w.writes != 1 {
				t.Errorf("status = %d, escrito %d vez(es); quer %d, uma vez", rec.Code, w.writes, c.status)
			}
			if got := strings.TrimSuffix(rec.Body.String(), "\n"); got != c.wantBody {
				t.Errorf("corpo = %s\nquer   %s", got, c.wantBody)
			}
			// A recusa é o JSON de erro, e não um fluxo.
			if got := rec.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
				t.Errorf("Content-Type = %q", got)
			}
			if !slices.Equal(a.calls, c.wantCalls) {
				t.Errorf("o serviço recebeu %q, quer %q", a.calls, c.wantCalls)
			}
			if console.cancels != 0 {
				t.Errorf("sem assinatura, e o cancelar foi chamado %d vez(es)", console.cancels)
			}
			want := 0
			if c.status == http.StatusInternalServerError {
				want = 1
			}
			if got := strings.Count(log.String(), "\n"); got != want {
				t.Errorf("%d registros no log, quer %d:\n%s", got, want, log.String())
			}
		})
	}
}

func TestConsole(t *testing.T) {
	ready := domsvc.ServiceStatus{ServiceID: "s1", State: domsvc.ServiceStateReady}
	starting := domsvc.ServiceStatus{ServiceID: "s1", State: domsvc.ServiceStateStarting}
	cases := []struct {
		name       string
		query      string
		console    fakeConsoleService
		want       []string // os eventos, na ordem
		subscribed string   // o que o Subscribe recebeu
	}{
		{
			name: "só o estado", console: fakeConsoleService{events: closedChan()},
			want: []string{eventState}, subscribed: "Subscribe s1 depois=0 idioma=pt-BR peloMCP=false",
		},
		{
			// O dropped de abertura, o backlog filtrado pelo after, e ao vivo:
			// a 4 de novo (a corrida da assinatura) é pulada; a 5 passa; da 5
			// para a 8 sumiram duas; e um estado novo.
			name: "o roteiro inteiro", query: "?after=2",
			console: fakeConsoleService{
				backlog: []domsvc.ServiceLogLine{logLine(2, "velha"), logLine(3, "três"), logLine(4, "quatro")}, dropped: 7,
				events: closedChan(logLine(4, "quatro"), logLine(5, "cinco"), new(logLine(8, "oito")), starting),
			},
			want: []string{eventState, eventDropped("7"), eventLog("3", "três"), eventLog("4", "quatro"),
				eventLog("5", "cinco"), eventDropped("2"), eventLog("8", "oito"), eventStarting},
			subscribed: "Subscribe s1 depois=2 idioma=pt-BR peloMCP=false",
		},
		{
			// O after de outra sessão: reset logo depois do state, e o backlog
			// desde o começo, sem o filtro do after velho. Ao vivo, o salto
			// vira dropped.
			name: "o after de outra sessão", query: "?after=300",
			console: fakeConsoleService{
				reset: true, backlog: []domsvc.ServiceLogLine{logLine(1, "um"), logLine(2, "dois")},
				events: closedChan(logLine(3, "três"), logLine(5, "cinco")),
			},
			want: []string{eventState, eventReset, eventLog("1", "um"), eventLog("2", "dois"),
				eventLog("3", "três"), eventDropped("1"), eventLog("5", "cinco")},
			subscribed: "Subscribe s1 depois=300 idioma=pt-BR peloMCP=false",
		},
		{
			// Sem reset, o after filtra o backlog como sempre.
			name: "a mesma sessão não manda reset", query: "?after=1",
			console:    fakeConsoleService{backlog: []domsvc.ServiceLogLine{logLine(1, "um"), logLine(2, "dois")}, events: closedChan()},
			want:       []string{eventState, eventLog("2", "dois")},
			subscribed: "Subscribe s1 depois=1 idioma=pt-BR peloMCP=false",
		},
		{
			// Com after=0 e o anel vazio, a primeira linha ao vivo com Seq 5
			// diz que as quatro primeiras foram puladas.
			name: "o salto do começo", console: fakeConsoleService{events: closedChan(logLine(5, "cinco"), logLine(6, "seis"))},
			want:       []string{eventState, eventDropped("4"), eventLog("5", "cinco"), eventLog("6", "seis")},
			subscribed: "Subscribe s1 depois=0 idioma=pt-BR peloMCP=false",
		},
		{
			name: "a primeira linha com Seq 1 não é salto", console: fakeConsoleService{events: closedChan(logLine(1, "um"), logLine(2, "dois"))},
			want:       []string{eventState, eventLog("1", "um"), eventLog("2", "dois")},
			subscribed: "Subscribe s1 depois=0 idioma=pt-BR peloMCP=false",
		},
		{
			// O dropped de abertura, sem backlog, já explica as três primeiras:
			// elas não são contadas de novo como salto.
			name: "o dropped de abertura já explica", console: fakeConsoleService{dropped: 3, events: closedChan(logLine(4, "quatro"), logLine(6, "seis"))},
			want:       []string{eventState, eventDropped("3"), eventLog("4", "quatro"), eventDropped("1"), eventLog("6", "seis")},
			subscribed: "Subscribe s1 depois=0 idioma=pt-BR peloMCP=false",
		},
		{
			// O reset sem backlog é o anel vazio desta sessão: o salto depois
			// dele também é pulo.
			name: "reset com o anel vazio", query: "?after=40", console: fakeConsoleService{reset: true, events: closedChan(logLine(3, "três"))},
			want:       []string{eventState, eventReset, eventDropped("2"), eventLog("3", "três")},
			subscribed: "Subscribe s1 depois=40 idioma=pt-BR peloMCP=false",
		},
		{
			name: "reset e a primeira linha", query: "?after=40", console: fakeConsoleService{reset: true, events: closedChan(logLine(1, "um"))},
			want:       []string{eventState, eventReset, eventLog("1", "um")},
			subscribed: "Subscribe s1 depois=40 idioma=pt-BR peloMCP=false",
		},
		{
			// O after é de 64 bits: o que não cabe em 32 passa inteiro, até o
			// maior de todos.
			name: "after além dos 32 bits", query: "?after=4294967296", console: fakeConsoleService{events: closedChan()},
			want: []string{eventState}, subscribed: "Subscribe s1 depois=4294967296 idioma=pt-BR peloMCP=false",
		},
		{
			name: "o maior after", query: "?after=18446744073709551615", console: fakeConsoleService{events: closedChan()},
			want: []string{eventState}, subscribed: "Subscribe s1 depois=18446744073709551615 idioma=pt-BR peloMCP=false",
		},
		{
			// O estado novo que chega ao vivo não é o fim do console: o que vem
			// depois dele — mais linhas, outro estado — continua saindo.
			name: "o estado ao vivo não encerra o console", console: fakeConsoleService{events: closedChan(starting, logLine(1, "um"), ready, logLine(2, "dois"))},
			want:       []string{eventState, eventStarting, eventLog("1", "um"), eventState, eventLog("2", "dois")},
			subscribed: "Subscribe s1 depois=0 idioma=pt-BR peloMCP=false",
		},
		{
			// O estado por ponteiro também sai; o ponteiro nulo e o tipo que
			// esta API não conhece ficam de fora, sem derrubar o console.
			name: "ponteiros, nulos e tipos desconhecidos",
			console: fakeConsoleService{events: closedChan(&starting, (*domsvc.ServiceStatus)(nil), (*domsvc.ServiceLogLine)(nil),
				"um texto solto", 42, logLine(1, "um"))},
			want:       []string{eventState, eventStarting, eventLog("1", "um")},
			subscribed: "Subscribe s1 depois=0 idioma=pt-BR peloMCP=false",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := &recorder{}
			console := c.console
			console.status = ready
			var log bytes.Buffer
			h := newTestHandler(a, &console, &log)

			r := httptest.NewRequest(http.MethodGet, "/"+c.query, nil)
			r.SetPathValue("id", "s1")
			rec := httptest.NewRecorder()
			w := &singleWriter{ResponseWriter: rec}
			serveConsole(t, h, w, r)

			if rec.Code != http.StatusOK || w.writes != 1 {
				t.Errorf("status = %d, escrito %d vez(es); quer 200, uma vez", rec.Code, w.writes)
			}
			// Os cabeçalhos do fluxo.
			for name, want := range map[string]string{"Content-Type": "text/event-stream", "Cache-Control": "no-cache", "X-Accel-Buffering": "no"} {
				if got := rec.Header().Get(name); got != want {
					t.Errorf("%s = %q, quer %q", name, got, want)
				}
			}
			if got, want := rec.Body.String(), strings.Join(c.want, ""); got != want {
				t.Errorf("fluxo =\n%s\nquer\n%s", got, want)
			}
			if !rec.Flushed {
				t.Error("os eventos não foram entregues na hora (sem Flush)")
			}
			if want := []string{"ConferirClienteEGerente peloMCP=false", c.subscribed}; !slices.Equal(a.calls, want) {
				t.Errorf("o serviço recebeu %q, quer %q", a.calls, want)
			}
			// A assinatura é cancelada no fim, uma vez: nada fica por entregar.
			if console.cancels != 1 || console.pending != 0 {
				t.Errorf("a assinatura foi cancelada %d vez(es), com %d evento(s) por entregar; quer 1 vez, no fim", console.cancels, console.pending)
			}
			if log.Len() != 0 {
				t.Errorf("o console escreveu no log:\n%s", log.String())
			}
		})
	}
}

func TestConsolePropagatesRequestLocale(t *testing.T) {
	for _, l := range []i18n.Locale{i18n.PtBR, i18n.En, i18n.Es} {
		a := &recorder{}
		h := newTestHandler(a, &fakeConsoleService{events: closedChan()}, &bytes.Buffer{})
		r := httptest.NewRequest(http.MethodGet, "/?after=9", nil)
		r.SetPathValue("id", "s7")
		r = r.WithContext(i18n.WithLocale(r.Context(), l))
		serveConsole(t, h, httptest.NewRecorder(), r)
		if want := "Subscribe s7 depois=9 idioma=" + string(l) + " peloMCP=false"; !slices.Contains(a.calls, want) {
			t.Errorf("o serviço recebeu %q, quer %q", a.calls, want)
		}
	}
}

type hookWriter struct {
	*httptest.ResponseRecorder
	onWrite func(written string)
}

func (g *hookWriter) Write(b []byte) (int, error) {
	n, err := g.ResponseRecorder.Write(b)
	g.onWrite(string(b))
	return n, err
}

// Redireciona WriteString para Write porque io.WriteString do batimento chamaria o método embutido diretamente.
func (g *hookWriter) WriteString(s string) (int, error) { return g.Write([]byte(s)) }

func TestConsoleEmitsHeartbeatsWhileIdle(t *testing.T) {
	a := &recorder{}
	console := &fakeConsoleService{status: domsvc.ServiceStatus{ServiceID: "s1", State: domsvc.ServiceStateReady}, events: make(chan domsvc.ServiceEvent)}
	console.recorder = a
	h := NewHandler(&fakeContainerService{recorder: a}, console, slog.New(slog.DiscardHandler), nil, time.Millisecond)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)
	r.SetPathValue("id", "s1")
	beats := 0
	rec := &hookWriter{ResponseRecorder: httptest.NewRecorder()}
	rec.onWrite = func(written string) {
		// Quem pediu vai embora depois do terceiro batimento.
		if written == heartbeatLine {
			if beats++; beats == 3 {
				cancel()
			}
		}
	}
	serveConsole(t, h, rec, r)

	if got, want := rec.Body.String(), eventState+strings.Repeat(heartbeatLine, 3); got != want {
		t.Errorf("fluxo = %q, quer %q", got, want)
	}
	if console.cancels != 1 {
		t.Errorf("a assinatura foi cancelada %d vez(es), quer 1", console.cancels)
	}
}

func TestConsoleStopsOnServerShutdown(t *testing.T) {
	a := &recorder{}
	console := &fakeConsoleService{status: domsvc.ServiceStatus{ServiceID: "s1", State: domsvc.ServiceStateReady}, events: make(chan domsvc.ServiceEvent)}
	console.recorder = a
	lifecycle := handler.NewLifecycle()
	h := NewHandler(&fakeContainerService{recorder: a}, console, slog.New(slog.DiscardHandler), lifecycle, time.Hour)

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.SetPathValue("id", "s1")
	rec := &hookWriter{ResponseRecorder: httptest.NewRecorder()}
	rec.onWrite = func(string) { lifecycle.Shutdown() }
	serveConsole(t, h, rec, r)

	if got := rec.Body.String(); got != eventState {
		t.Errorf("fluxo = %q, quer só o estado", got)
	}
	if console.cancels != 1 {
		t.Errorf("a assinatura foi cancelada %d vez(es), quer 1", console.cancels)
	}
	if r.Context().Err() != nil {
		t.Error("o contexto do pedido caiu: o console terminou por ele, e não pelo encerramento")
	}
}

type failingWriter struct {
	*httptest.ResponseRecorder
	remaining int
	attempts  int
}

func (e *failingWriter) Write(b []byte) (int, error) {
	e.attempts++
	if e.remaining <= 0 {
		return 0, errors.New("a conexão caiu")
	}
	e.remaining--
	return e.ResponseRecorder.Write(b)
}

func (e *failingWriter) WriteString(s string) (int, error) { return e.Write([]byte(s)) }

func TestConsoleStopsOnWriteFailure(t *testing.T) {
	// O roteiro tem nove escritas: state, reset, dropped, log 1, log 2 (as
	// guardadas), log 3, dropped, log 5 e state (ao vivo).
	const writes = 9
	for failAt := range writes {
		a := &recorder{}
		console := &fakeConsoleService{
			status: domsvc.ServiceStatus{ServiceID: "s1", State: domsvc.ServiceStateReady},
			reset:  true, dropped: 2, backlog: []domsvc.ServiceLogLine{logLine(1, "um"), logLine(2, "dois")},
			events: closedChan(logLine(3, "três"), logLine(5, "cinco"), domsvc.ServiceStatus{ServiceID: "s1", State: domsvc.ServiceStateStarting}),
		}
		h := newTestHandler(a, console, &bytes.Buffer{})
		r := httptest.NewRequest(http.MethodGet, "/?after=40", nil)
		r.SetPathValue("id", "s1")
		w := &failingWriter{ResponseRecorder: httptest.NewRecorder(), remaining: failAt}
		serveConsole(t, h, w, r)

		if w.attempts != failAt+1 {
			t.Errorf("com a escrita %d falhando, o console tentou %d escritas; quer %d (parar na que falhou)", failAt+1, w.attempts, failAt+1)
		}
		if console.cancels != 1 {
			t.Errorf("com a escrita %d falhando, a assinatura foi cancelada %d vez(es)", failAt+1, console.cancels)
		}
	}

	// E o batimento que falha também.
	a := &recorder{}
	console := &fakeConsoleService{events: make(chan domsvc.ServiceEvent)}
	console.recorder = a
	h := NewHandler(&fakeContainerService{recorder: a}, console, slog.New(slog.DiscardHandler), nil, time.Millisecond)
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.SetPathValue("id", "s1")
	w := &failingWriter{ResponseRecorder: httptest.NewRecorder(), remaining: 1}
	serveConsole(t, h, w, r)
	if w.attempts != 2 || console.cancels != 1 {
		t.Errorf("com o batimento falhando: %d escritas e %d cancelamento(s); quer 2 e 1", w.attempts, console.cancels)
	}
}

func TestConsoleHeartbeat(t *testing.T) {
	for given, want := range map[time.Duration]time.Duration{
		0:                     15 * time.Second,
		-time.Second:          15 * time.Second,
		20 * time.Millisecond: 20 * time.Millisecond,
		time.Minute:           time.Minute,
	} {
		if h := NewHandler(nil, nil, nil, nil, given); h.heartbeat != want {
			t.Errorf("batimento com %v = %v, quer %v", given, h.heartbeat, want)
		}
	}
}
