package run

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
)

const (
	responseJSON = `{"status":200,"statusText":"","headers":null,"body":"ok","bodyBase64":false,"size":0,"durationMs":0,"contentType":"",` +
		`"events":[{"index":1,"event":"tick","data":"0","elapsedMs":0}],"eventCount":1,"request":{"method":"","url":"","headers":null}}`
	startJSON = `{"status":200,"statusText":"","headers":null,"body":"","bodyBase64":false,"size":0,"durationMs":0,"contentType":"",` +
		`"stream":true,"request":{"method":"","url":"","headers":null}}`
	eventJSON = `{"index":1,"event":"tick","data":"0","elapsedMs":0}`
	endJSON   = `{"status":200,"statusText":"","headers":null,"body":"ok","bodyBase64":false,"size":0,"durationMs":0,"contentType":"",` +
		`"eventCount":1,"request":{"method":"","url":"","headers":null}}`
	sseStream = "event: start\ndata: " + startJSON + "\n\nevent: event\ndata: " + eventJSON + "\n\nevent: end\ndata: " + endJSON + "\n\n"
)

type fakeRunService struct {
	errs      map[string]error
	calls     []string
	fetched   *collection.Request
	streams   bool
	onExecute func(ctx context.Context)
	execCtx   context.Context
	lookupCtx context.Context
}

func (s *fakeRunService) record(format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	s.calls = append(s.calls, call)
	method, _, _ := strings.Cut(call, " ")
	return s.errs[method]
}

func summarizePayload(payload dto.RunPayload, stream httpclient.Stream) string {
	draft := "nenhuma"
	if payload.Request != nil {
		draft = fmt.Sprintf("%q", payload.Request.Name)
	}
	history := "ausente"
	if payload.SaveHistory != nil {
		history = fmt.Sprint(*payload.SaveHistory)
	}
	target := "nil"
	if stream != nil {
		target = fmt.Sprintf("%T", stream)
	}
	return fmt.Sprintf("requisição=%s coleção=%q ambiente=%q opções=%s histórico=%s stream=%t semScripts=%t fluxo=%s",
		draft, payload.CollectionID, payload.EnvironmentID, string(payload.Options), history, payload.Stream, payload.SkipScripts, target)
}

func (s *fakeRunService) execute(ctx context.Context, stream httpclient.Stream) (*execution.Response, error) {
	s.execCtx = ctx
	if s.onExecute != nil {
		s.onExecute(ctx)
	}
	if s.streams && stream != nil {
		if err := stream.Started(&execution.Response{Status: 200, Stream: true}); err != nil {
			return nil, err
		}
		if err := stream.Event(execution.SSEEvent{Index: 1, Event: "tick", Data: "0"}); err != nil {
			return nil, err
		}
	}
	return &execution.Response{
		Status: 200, Body: "ok",
		Events: []execution.SSEEvent{{Index: 1, Event: "tick", Data: "0"}}, EventCount: 1,
	}, nil
}

func (s *fakeRunService) GetRequest(ctx context.Context, id string) (*collection.Request, error) {
	s.lookupCtx = ctx
	if err := s.record("GetRequest %s", id); err != nil {
		return nil, err
	}
	s.fetched = &collection.Request{ID: id, Name: "Salva"}
	return s.fetched, nil
}

func (s *fakeRunService) Saved(ctx context.Context, saved *collection.Request, payload dto.RunPayload, stream httpclient.Stream) (*execution.Response, error) {
	recordDesc := "outra requisição"
	if saved != nil && saved == s.fetched {
		recordDesc = "a que o GetRequest devolveu"
	}
	if err := s.record("Saved (%s) %s", recordDesc, summarizePayload(payload, stream)); err != nil {
		return nil, err
	}
	return s.execute(ctx, stream)
}

func (s *fakeRunService) AdHoc(ctx context.Context, payload dto.RunPayload, stream httpclient.Stream) (*execution.Response, error) {
	if err := s.record("AdHoc %s", summarizePayload(payload, stream)); err != nil {
		return nil, err
	}
	return s.execute(ctx, stream)
}

// singleWriter garante que WriteHeader seja chamado uma única vez por resposta.
type singleWriter struct {
	http.ResponseWriter
	writes int
}

func (u *singleWriter) WriteHeader(status int) {
	u.writes++
	u.ResponseWriter.WriteHeader(status)
}

func (u *singleWriter) Write(b []byte) (int, error) {
	if u.writes == 0 {
		u.writes++
	}
	return u.ResponseWriter.Write(b)
}

// Unwrap permite que http.ResponseController alcance Flush e prazos de escrita do SSEStream.
func (u *singleWriter) Unwrap() http.ResponseWriter { return u.ResponseWriter }

func TestRoutes(t *testing.T) {
	appErr := func(kind apperr.Kind, text string) error { return apperr.Fail(kind, errors.New(text)) }
	const (
		jsonType = "application/json; charset=utf-8"
		sseType  = "text/event-stream"

		savedPrefix  = "Saved (a que o GetRequest devolveu) "
		emptySummary = `requisição=nenhuma coleção="" ambiente="" opções= histórico=ausente stream=false semScripts=false fluxo=nil`
		streamSum    = `requisição="Fluxo" coleção="" ambiente="" opções= histórico=ausente stream=true semScripts=false fluxo=*handler.SSEStream`

		fullBody        = `{"request":{"name":"Rascunho"},"collectionId":"c1","environmentId":"e1","options":{"timeoutSeconds":5},"saveHistory":false,"skipScripts":true}`
		fullSummary     = `requisição="Rascunho" coleção="c1" ambiente="e1" opções={"timeoutSeconds":5} histórico=false stream=false semScripts=true fluxo=nil`
		streamBody      = `{"request":{"name":"Fluxo"},"stream":true}`
		malformed       = `{"request":`
		unknownField    = `{"requisicao":{}}`
		wrongType       = `{"stream":"sim"}`
		errEOF          = `{"error":"corpo inválido: unexpected EOF"}`
		errUnknownField = `{"error":"corpo inválido: json: unknown field \"requisicao\""}`
		errWrongType    = `{"error":"corpo inválido: json: cannot unmarshal string into Go struct field RunPayload.stream of type bool"}`
		errTooLarge     = `{"error":"o corpo passa do limite de 5 MiB"}`
	)
	oversized := `{"request":{"name":"` + strings.Repeat("a", handler.MaxRequestBody) + `"}}`

	cases := []struct {
		name    string
		serve   func(*Handler, http.ResponseWriter, *http.Request)
		id      string // o {id} do caminho
		body    string
		chunked bool             // o corpo chega sem Content-Length (em pedaços)
		errs    map[string]error // a falha de cada método do serviço
		streams bool             // a execução começa o fluxo que recebeu

		status      int
		contentType string   // o Content-Type da resposta
		wantBody    string   // o corpo, sem a quebra de linha do fim
		wantCalls   []string // o que o serviço recebeu, na ordem
	}{
		// O caminho feliz de cada rota.
		{
			// O corpo é opcional: sem ele roda a salva, como está.
			name: "executar a salva, sem corpo", serve: (*Handler).Saved, id: "r1",
			status: http.StatusOK, contentType: jsonType, wantBody: responseJSON,
			wantCalls: []string{"GetRequest r1", savedPrefix + emptySummary},
		},
		{
			name: "executar a salva, com o corpo vazio", serve: (*Handler).Saved, id: "r1", body: `{}`,
			status: http.StatusOK, contentType: jsonType, wantBody: responseJSON,
			wantCalls: []string{"GetRequest r1", savedPrefix + emptySummary},
		},
		{
			// A busca vem antes do corpo, e o serviço recebe a requisição
			// buscada e tudo o que veio no corpo.
			name: "executar a salva, com rascunho e opções", serve: (*Handler).Saved, id: "r1", body: fullBody,
			status: http.StatusOK, contentType: jsonType, wantBody: responseJSON,
			wantCalls: []string{"GetRequest r1", savedPrefix + fullSummary},
		},
		{
			name: "executar a avulsa", serve: (*Handler).AdHoc, body: fullBody,
			status: http.StatusOK, contentType: jsonType, wantBody: responseJSON,
			wantCalls: []string{"AdHoc " + fullSummary},
		},
		{
			// Com stream, o serviço recebe o fluxo; começado, o relato vai
			// por ele, e o fim viaja no último evento, sem repetir os outros.
			name: "executar a avulsa em fluxo", serve: (*Handler).AdHoc, body: streamBody, streams: true,
			status: http.StatusOK, contentType: sseType, wantBody: sseStream,
			wantCalls: []string{"AdHoc " + streamSum},
		},
		{
			name: "executar a salva em fluxo", serve: (*Handler).Saved, id: "r1", body: streamBody, streams: true,
			status: http.StatusOK, contentType: sseType, wantBody: sseStream,
			wantCalls: []string{"GetRequest r1", savedPrefix + streamSum},
		},
		{
			// O fluxo só abre quando o destino responde em fluxo: sem isso,
			// stream ou não, a resposta é o JSON de sempre.
			name: "stream pedido, e o destino não respondeu em fluxo", serve: (*Handler).AdHoc, body: streamBody,
			status: http.StatusOK, contentType: jsonType, wantBody: responseJSON,
			wantCalls: []string{"AdHoc " + streamSum},
		},
		{
			// Sem stream no corpo o serviço não recebe fluxo nenhum, e o que
			// o destino mandar vira JSON.
			name: "sem stream, o destino que transmite vira JSON", serve: (*Handler).AdHoc, body: `{"request":{"name":"Fluxo"}}`, streams: true,
			status: http.StatusOK, contentType: jsonType, wantBody: responseJSON,
			wantCalls: []string{`AdHoc requisição="Fluxo" coleção="" ambiente="" opções= histórico=ausente stream=false semScripts=false fluxo=nil`},
		},
		{
			// Corpo sem Content-Length declarado vale como ausente em Saved.
			name: "executar a salva, com o corpo em pedaços", serve: (*Handler).Saved, id: "r1", body: streamBody, chunked: true, streams: true,
			status: http.StatusOK, contentType: jsonType, wantBody: responseJSON,
			wantCalls: []string{"GetRequest r1", savedPrefix + emptySummary},
		},
		{
			name: "executar a salva, com o corpo malformado em pedaços", serve: (*Handler).Saved, id: "r1", body: malformed, chunked: true,
			status: http.StatusOK, contentType: jsonType, wantBody: responseJSON,
			wantCalls: []string{"GetRequest r1", savedPrefix + emptySummary},
		},

		// As falhas do serviço: o status é o do tipo, a mensagem é a da causa.
		{
			// O 404 da salva vem antes do corpo: o que não se lê nem chega a
			// ser conferido, e nada é executado.
			name: "executar a que não existe, com corpo malformado", serve: (*Handler).Saved, id: "nada", body: malformed,
			errs:   map[string]error{"GetRequest": appErr(apperr.NotFound, "buscar requisição: não encontrado")},
			status: http.StatusNotFound, contentType: jsonType, wantBody: `{"error":"buscar requisição: não encontrado"}`,
			wantCalls: []string{"GetRequest nada"},
		},
		{
			name: "executar a salva com falha do banco na busca", serve: (*Handler).Saved, id: "r1",
			errs:   map[string]error{"GetRequest": appErr(apperr.Internal, "buscar requisição: disco cheio")},
			status: http.StatusInternalServerError, contentType: jsonType, wantBody: `{"error":"erro interno do servidor"}`,
			wantCalls: []string{"GetRequest r1"},
		},
		{
			name: "executar a salva com o ambiente de outra coleção", serve: (*Handler).Saved, id: "r1", body: fullBody,
			errs:   map[string]error{"Saved": appErr(apperr.InvalidInput, "o ambiente informado é de outra coleção")},
			status: http.StatusBadRequest, contentType: jsonType, wantBody: `{"error":"o ambiente informado é de outra coleção"}`,
			wantCalls: []string{"GetRequest r1", savedPrefix + fullSummary},
		},
		{
			name: "executar a salva com um arquivo do corpo que sumiu", serve: (*Handler).Saved, id: "r1",
			errs:   map[string]error{"Saved": appErr(apperr.NotFound, "carregar os arquivos do corpo: não encontrado")},
			status: http.StatusNotFound, contentType: jsonType, wantBody: `{"error":"carregar os arquivos do corpo: não encontrado"}`,
			wantCalls: []string{"GetRequest r1", savedPrefix + emptySummary},
		},
		{
			name: "executar a salva com um erro que ninguém classificou", serve: (*Handler).Saved, id: "r1",
			errs:   map[string]error{"Saved": errors.New("erro que ninguém classificou")},
			status: http.StatusInternalServerError, contentType: jsonType, wantBody: `{"error":"erro interno do servidor"}`,
			wantCalls: []string{"GetRequest r1", savedPrefix + emptySummary},
		},
		{
			name: "executar a avulsa sem requisição", serve: (*Handler).AdHoc, body: `{}`,
			errs:   map[string]error{"AdHoc": appErr(apperr.InvalidInput, "informe a requisição a executar")},
			status: http.StatusBadRequest, contentType: jsonType, wantBody: `{"error":"informe a requisição a executar"}`,
			wantCalls: []string{"AdHoc " + emptySummary},
		},
		{
			name: "executar a avulsa com falha do banco", serve: (*Handler).AdHoc, body: fullBody,
			errs:   map[string]error{"AdHoc": appErr(apperr.Internal, "buscar coleção: disco cheio")},
			status: http.StatusInternalServerError, contentType: jsonType, wantBody: `{"error":"erro interno do servidor"}`,
			wantCalls: []string{"AdHoc " + fullSummary},
		},
		{
			// A recusa de antes de o fluxo começar ainda cabe num JSON comum,
			// com o status dela.
			name: "executar em fluxo o que o serviço recusa", serve: (*Handler).AdHoc, body: streamBody, streams: true,
			errs:   map[string]error{"AdHoc": appErr(apperr.NotFound, "buscar coleção: não encontrado")},
			status: http.StatusNotFound, contentType: jsonType, wantBody: `{"error":"buscar coleção: não encontrado"}`,
			wantCalls: []string{"AdHoc " + streamSum},
		},

		// O corpo que não se lê é recusado aqui, e nada é executado — a busca
		// da salva, que vem antes do corpo, já aconteceu.
		{
			name: "executar a salva com corpo malformado", serve: (*Handler).Saved, id: "r1", body: malformed,
			status: http.StatusBadRequest, contentType: jsonType, wantBody: errEOF, wantCalls: []string{"GetRequest r1"},
		},
		{
			name: "executar a salva com campo desconhecido", serve: (*Handler).Saved, id: "r1", body: unknownField,
			status: http.StatusBadRequest, contentType: jsonType, wantBody: errUnknownField, wantCalls: []string{"GetRequest r1"},
		},
		{
			name: "executar a salva com um campo de tipo errado", serve: (*Handler).Saved, id: "r1", body: wrongType,
			status: http.StatusBadRequest, contentType: jsonType, wantBody: errWrongType, wantCalls: []string{"GetRequest r1"},
		},
		{
			name: "executar a salva com corpo grande demais", serve: (*Handler).Saved, id: "r1", body: oversized,
			status: http.StatusRequestEntityTooLarge, contentType: jsonType, wantBody: errTooLarge, wantCalls: []string{"GetRequest r1"},
		},
		{
			// Na avulsa o corpo é obrigatório: sem ele não há o que ler.
			name: "executar a avulsa sem corpo", serve: (*Handler).AdHoc,
			status: http.StatusBadRequest, contentType: jsonType, wantBody: `{"error":"corpo inválido: EOF"}`,
		},
		{
			name: "executar a avulsa com corpo malformado", serve: (*Handler).AdHoc, body: malformed,
			status: http.StatusBadRequest, contentType: jsonType, wantBody: errEOF,
		},
		{
			name: "executar a avulsa com campo desconhecido", serve: (*Handler).AdHoc, body: unknownField,
			status: http.StatusBadRequest, contentType: jsonType, wantBody: errUnknownField,
		},
		{
			name: "executar a avulsa com um campo de tipo errado", serve: (*Handler).AdHoc, body: wrongType,
			status: http.StatusBadRequest, contentType: jsonType, wantBody: errWrongType,
		},
		{
			name: "executar a avulsa com corpo grande demais", serve: (*Handler).AdHoc, body: oversized,
			status: http.StatusRequestEntityTooLarge, contentType: jsonType, wantBody: errTooLarge,
		},
		{
			// E a avulsa lê o corpo que vier, com ou sem tamanho declarado.
			name: "executar a avulsa com o corpo em pedaços", serve: (*Handler).AdHoc, body: fullBody, chunked: true,
			status: http.StatusOK, contentType: jsonType, wantBody: responseJSON,
			wantCalls: []string{"AdHoc " + fullSummary},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := &fakeRunService{errs: c.errs, streams: c.streams}
			var log bytes.Buffer
			h := NewHandler(svc, slog.New(slog.NewTextHandler(&log, nil)), handler.NewLifecycle())

			r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(c.body))
			r.SetPathValue("id", c.id)
			if c.chunked {
				r.ContentLength = -1
			}
			rec := httptest.NewRecorder()
			w := &singleWriter{ResponseWriter: rec}
			c.serve(h, w, r)

			if rec.Code != c.status {
				t.Errorf("status = %d, quer %d", rec.Code, c.status)
			}
			if w.writes != 1 {
				t.Errorf("o status foi escrito %d vezes, quer 1", w.writes)
			}
			// O fluxo termina cada evento com a linha em branco dele; o JSON,
			// com uma quebra de linha só.
			got := rec.Body.String()
			if c.contentType != sseType {
				got = strings.TrimSuffix(got, "\n")
			}
			if got != c.wantBody {
				t.Errorf("corpo = %s\nquer   %s", got, c.wantBody)
			}
			if got := rec.Header().Get("Content-Type"); got != c.contentType {
				t.Errorf("Content-Type = %q, quer %q", got, c.contentType)
			}
			// O fluxo sai com os headers dele e é entregue na hora; o JSON
			// não leva nenhum dos dois.
			if isSSE := c.contentType == sseType; rec.Flushed != isSSE ||
				(rec.Header().Get("Cache-Control") == "no-cache") != isSSE || (rec.Header().Get("X-Accel-Buffering") == "no") != isSSE {
				t.Errorf("entregue na hora: %v; headers = %v; quer os do fluxo: %v", rec.Flushed, rec.Header(), isSSE)
			}
			if !slices.Equal(svc.calls, c.wantCalls) {
				t.Errorf("o serviço recebeu\n  %q\nquer\n  %q", svc.calls, c.wantCalls)
			}
			// Só a falha do servidor vai para o log, e uma vez.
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

func TestOnlyStreamExecutionCancelsOnShutdown(t *testing.T) {
	cases := []struct {
		name    string
		serve   func(*Handler, http.ResponseWriter, *http.Request)
		body    string
		cancels bool
	}{
		{"a avulsa em fluxo", (*Handler).AdHoc, `{"request":{"name":"Fluxo"},"stream":true}`, true},
		{"a salva em fluxo", (*Handler).Saved, `{"stream":true}`, true},
		{"a avulsa comum", (*Handler).AdHoc, `{"request":{"name":"Comum"}}`, false},
		{"a salva comum", (*Handler).Saved, ``, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			lifecycle := handler.NewLifecycle()
			// Quem tem de cair ganha folga para cair, mesmo com a máquina
			// ocupada; quem não tem, só o tempo de se ver que não caiu.
			wait := 100 * time.Millisecond
			if c.cancels {
				wait = 10 * time.Second
			}
			canceled := false
			svc := &fakeRunService{onExecute: func(ctx context.Context) {
				if ctx.Err() != nil {
					t.Errorf("a execução começou com o contexto já cancelado: %v", ctx.Err())
				}
				lifecycle.Shutdown()
				select {
				case <-ctx.Done():
					canceled = true
				case <-time.After(wait):
				}
			}}
			h := NewHandler(svc, slog.New(slog.DiscardHandler), lifecycle)
			r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(c.body))
			r.SetPathValue("id", "r1")
			rec := httptest.NewRecorder()
			c.serve(h, rec, r)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d %s", rec.Code, rec.Body)
			}
			if canceled != c.cancels {
				t.Errorf("o contexto da execução caiu com o encerramento: %v, quer %v", canceled, c.cancels)
			}
			// Depois do handler, o contexto do fluxo está solto; o do pedido
			// comum é o do próprio pedido, que ninguém cancelou.
			if released := svc.execCtx.Err() != nil; released != c.cancels {
				t.Errorf("contexto da execução cancelado depois do handler: %v, quer %v", released, c.cancels)
			}
		})
	}
}

func TestStreamCancelsContextOnReturn(t *testing.T) {
	for name, lifecycle := range map[string]*handler.Lifecycle{"com a vida do servidor": handler.NewLifecycle(), "sem vida": nil} {
		t.Run(name, func(t *testing.T) {
			aliveDuring := false
			svc := &fakeRunService{streams: true, onExecute: func(ctx context.Context) { aliveDuring = ctx.Err() == nil }}
			h := NewHandler(svc, slog.New(slog.DiscardHandler), lifecycle)
			r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"request":{"name":"Fluxo"},"stream":true}`))
			rec := httptest.NewRecorder()
			h.AdHoc(rec, r)

			if rec.Code != http.StatusOK || rec.Body.String() != sseStream {
				t.Errorf("resposta = %d %s\nquer o fluxo inteiro", rec.Code, rec.Body)
			}
			if !aliveDuring {
				t.Error("o contexto já estava cancelado durante a execução")
			}
			if svc.execCtx.Err() == nil {
				t.Error("o contexto do fluxo continuou vivo depois do handler")
			}
		})
	}
}
