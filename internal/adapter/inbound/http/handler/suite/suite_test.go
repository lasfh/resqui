package suite

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/application/suiteengine"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

const (
	itemJSON    = `{"id":"r1","name":"a","method":"GET","path":[]}`
	startSSE    = `event: start` + "\n" + `data: {"type":"start","collection":{"id":"c1","name":"Demo"},"iterations":1,"plan":[` + itemJSON + `]}` + "\n\n"
	iterSSE     = `event: iteration` + "\n" + `data: {"type":"iteration","iteration":0,"iterations":1}` + "\n\n"
	progressSSE = `event: progress` + "\n" + `data: {"type":"progress","iteration":0,"position":0,"item":` + itemJSON + `}` + "\n\n"
	requestSSE  = `event: request` + "\n" + `data: {"type":"request","iteration":0,"position":0,"item":` + itemJSON +
		`,"response":{"status":200,"statusText":"OK","durationMs":1.5,"size":2,"method":"GET","url":"http://alvo.test/a"},"tests":[],"console":[]}` + "\n\n"
	summaryJSON = `{"iterations":{"total":0,"failed":0},"requests":{"total":0,"failed":0},"prerequestScripts":{"total":0,"failed":0},` +
		`"testScripts":{"total":0,"failed":0},"assertions":{"total":0,"failed":0,"skipped":0},"durationMs":0,"responseAverageMs":0,` +
		`"responseMinMs":0,"responseMaxMs":0,"responseSdMs":0,"bytesReceived":0,"failures":[]}`
	doneSSE = `event: done` + "\n" + `data: {"type":"done","summary":` + summaryJSON + `}` + "\n\n"
	runSSE  = startSSE + iterSSE + progressSSE + requestSSE + doneSSE
)

var item = suiteengine.ItemRef{ID: "r1", Name: "a", Method: "GET", Path: []string{}}

func runEvents() []suiteengine.Event {
	return []suiteengine.Event{
		{Type: suiteengine.EventStart, Collection: suiteengine.Ref{ID: "c1", Name: "Demo"}, Iterations: 1, Plan: []suiteengine.ItemRef{item}},
		{Type: suiteengine.EventIteration, Iterations: 1},
		{Type: suiteengine.EventProgress, Item: item},
		{Type: suiteengine.EventRequest, Item: item, Response: suiteengine.ResponseSummary{
			Status: 200, StatusText: "OK", DurationMS: 1.5, Size: 2, Method: "GET", URL: "http://alvo.test/a",
		}},
		{Type: suiteengine.EventDone, Summary: &suiteengine.Summary{}},
	}
}

type fakeSuiteService struct {
	err        error
	events     []suiteengine.Event
	calls      []string
	contexts   []context.Context
	noObserver bool
}

func (s *fakeSuiteService) Run(ctx context.Context, collectionID string, body dto.SuiteRunPayload, obs suiteengine.Observer) error {
	s.calls = append(s.calls, fmt.Sprintf("Run %s %s", collectionID, summarizeRunPayload(body)))
	s.contexts = append(s.contexts, ctx)
	if obs == nil {
		s.noObserver = true
		return s.err
	}
	for _, e := range s.events {
		obs.Observe(e)
	}
	return s.err
}

func summarizeRunPayload(body dto.SuiteRunPayload) string {
	iterations := "ausente"
	if body.Iterations != nil {
		iterations = fmt.Sprint(*body.Iterations)
	}
	data := "ausentes"
	if body.Data != nil {
		data = fmt.Sprintf("%s:%q", body.Data.Format, body.Data.Content)
	}
	return fmt.Sprintf("pasta=%q requisições=%v ambiente=%q iterações=%s atraso=%d dados=%s pararNoErro=%t pararNaFalha=%t persistir=%t guardar=%t semScripts=%t",
		body.FolderID, body.RequestIDs, body.EnvironmentID, iterations, body.DelayMS, data,
		body.StopOnError, body.StopOnFailure, body.PersistVariables, body.SaveResponses, body.SkipScripts)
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

func appErr(kind apperr.Kind, text string) error { return apperr.Fail(kind, errors.New(text)) }

const (
	jsonType = "application/json; charset=utf-8"
	sseType  = "text/event-stream"
)

const emptyBodySummary = `pasta="" requisições=[] ambiente="" iterações=ausente atraso=0 dados=ausentes pararNoErro=false pararNaFalha=false persistir=false guardar=false semScripts=false`

type testCase struct {
	name        string
	id          string
	body        string
	chunked     bool
	locale      i18n.Locale
	err         error
	events      []suiteengine.Event
	status      int
	contentType string
	wantBody    string
	wantCalls   []string
	wantLogs    int
}

func runCases(t *testing.T, cases []testCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := &fakeSuiteService{err: c.err, events: c.events}
			var log bytes.Buffer
			h := NewHandler(svc, slog.New(slog.NewTextHandler(&log, nil)))

			r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(c.body))
			r.SetPathValue("id", c.id)
			if c.chunked {
				r.ContentLength = -1
			}
			if c.locale != "" {
				r = r.WithContext(i18n.WithLocale(r.Context(), c.locale))
			}
			rec := httptest.NewRecorder()
			w := &singleWriter{ResponseWriter: rec}
			h.Run(w, r)

			if rec.Code != c.status {
				t.Errorf("status = %d, quer %d", rec.Code, c.status)
			}
			// O status é escrito uma vez; a rodada que não transmite nada e
			// não falha não escreve nenhum, e sai o 200 implícito.
			wantWrites := 1
			if c.contentType == "" {
				wantWrites = 0
			}
			if w.writes != wantWrites {
				t.Errorf("o status foi escrito %d vezes, quer %d", w.writes, wantWrites)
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
			// Só a resposta de erro leva o idioma, e leva o do pedido.
			lang := ""
			if c.status >= 400 {
				lang = string(cmp.Or(c.locale, i18n.PtBR))
			}
			if got := rec.Header().Get("Content-Language"); got != lang {
				t.Errorf("Content-Language = %q, quer %q", got, lang)
			}
			if got, want := rec.Header().Values("Vary"), lang != ""; (len(got) == 1 && got[0] == "Accept-Language") != want || (!want && len(got) != 0) {
				t.Errorf("Vary = %q; quer Accept-Language só na resposta de erro", got)
			}
			if !slices.Equal(svc.calls, c.wantCalls) {
				t.Errorf("o serviço recebeu\n  %s\nquer\n  %s", strings.Join(svc.calls, "\n  "), strings.Join(c.wantCalls, "\n  "))
			}
			if svc.noObserver {
				t.Error("o serviço foi chamado sem observador: a rodada não teria para quem transmitir")
			}
			if got := strings.Count(log.String(), "\n"); got != c.wantLogs {
				t.Errorf("%d registros no log, quer %d:\n%s", got, c.wantLogs, log.String())
			}
		})
	}
}

func TestRoutes(t *testing.T) {
	const (
		fullBody = `{"folderId":"p1","requestIds":["r2","r1"],"environmentId":"e1","iterations":3,"delayMs":20,` +
			`"data":{"format":"csv","content":"id\n1\n"},"stopOnError":true,"stopOnFailure":true,` +
			`"persistVariables":true,"saveResponses":true,"skipScripts":true}`
		fullSummary = `pasta="p1" requisições=[r2 r1] ambiente="e1" iterações=3 atraso=20 dados=csv:"id\n1\n" pararNoErro=true pararNaFalha=true persistir=true guardar=true semScripts=true`

		malformed       = `{"folderId":`
		errEOF          = `{"error":"corpo inválido: unexpected EOF"}`
		errUnknownField = `{"error":"corpo inválido: json: unknown field \"folder\""}`
		errWrongType    = `{"error":"corpo inválido: json: cannot unmarshal string into Go struct field SuiteRunPayload.iterations of type int"}`
		errArray        = `{"error":"corpo inválido: json: cannot unmarshal array into Go value of type dto.SuiteRunPayload"}`
		errTooLarge     = `{"error":"o corpo passa do limite de 64 MiB"}`
	)
	// O teto é o da importação, pelos dois lados: só de espaços, o corpo que o
	// alcança é lido inteiro e vale como ausente, e com um byte a mais é
	// recusado pelo tamanho.
	atLimit := strings.Repeat(" ", handler.MaxImportBody)

	runCases(t, []testCase{
		// O caminho feliz.
		{
			// O corpo é opcional: sem ele roda a coleção inteira, uma vez. O
			// fluxo abre no primeiro evento, e cada um sai no envelope de
			// sempre, na ordem em que o serviço o transmitiu.
			name: "rodar, sem corpo", id: "c1", events: runEvents(),
			status: http.StatusOK, contentType: sseType, wantBody: runSSE, wantCalls: []string{"Run c1 " + emptyBodySummary},
		},
		{
			name: "rodar, com o corpo vazio", id: "c1", body: `{}`, events: runEvents(),
			status: http.StatusOK, contentType: sseType, wantBody: runSSE, wantCalls: []string{"Run c1 " + emptyBodySummary},
		},
		{
			// O corpo só de espaços vale como ausente.
			name: "rodar, com o corpo em branco", id: "c1", body: " \n\t ", events: runEvents(),
			status: http.StatusOK, contentType: sseType, wantBody: runSSE, wantCalls: []string{"Run c1 " + emptyBodySummary},
		},
		{
			name: "rodar, com tudo no corpo", id: "c1", body: fullBody, events: runEvents(),
			status: http.StatusOK, contentType: sseType, wantBody: runSSE, wantCalls: []string{"Run c1 " + fullSummary},
		},
		{
			// A rodada lê o corpo que vier, com ou sem tamanho declarado.
			name: "rodar, com o corpo em pedaços", id: "c1", body: fullBody, chunked: true, events: runEvents(),
			status: http.StatusOK, contentType: sseType, wantBody: runSSE, wantCalls: []string{"Run c1 " + fullSummary},
		},
		{
			// Apenas o primeiro valor JSON é decodificado; o restante é ignorado.
			name: "rodar, com lixo depois do corpo", id: "c1", body: `{"delayMs":5} lixo`, events: runEvents(),
			status: http.StatusOK, contentType: sseType, wantBody: runSSE,
			wantCalls: []string{`Run c1 pasta="" requisições=[] ambiente="" iterações=ausente atraso=5 dados=ausentes pararNoErro=false pararNaFalha=false persistir=false guardar=false semScripts=false`},
		},
		{
			name: "rodar, com o corpo no teto", id: "c1", body: atLimit, events: runEvents(),
			status: http.StatusOK, contentType: sseType, wantBody: runSSE, wantCalls: []string{"Run c1 " + emptyBodySummary},
		},
		{
			// A rodada que o serviço dá por terminada sem transmitir nada não
			// escreve nada: sai o 200 vazio, sem tipo.
			name:   "rodar o que não transmite nada",
			id:     "c1",
			status: http.StatusOK, wantCalls: []string{"Run c1 " + emptyBodySummary},
		},

		// As falhas do serviço, que vêm todas antes do primeiro evento: o
		// fluxo não abriu, e a recusa é um JSON comum, com o status do tipo.
		{
			name: "rodar com iterações demais", id: "c1", body: `{"iterations":0}`,
			err:    appErr(apperr.InvalidInput, "iterations vai de 1 a 100000"),
			status: http.StatusBadRequest, contentType: jsonType, wantBody: `{"error":"iterations vai de 1 a 100000"}`,
			wantCalls: []string{`Run c1 pasta="" requisições=[] ambiente="" iterações=0 atraso=0 dados=ausentes pararNoErro=false pararNaFalha=false persistir=false guardar=false semScripts=false`},
		},
		{
			name: "rodar sem vaga", id: "c1",
			err:    appErr(apperr.TooManyRequests, "já há 4 rodadas em andamento; espere uma terminar"),
			status: http.StatusTooManyRequests, contentType: jsonType, wantBody: `{"error":"já há 4 rodadas em andamento; espere uma terminar"}`,
			wantCalls: []string{"Run c1 " + emptyBodySummary},
		},
		{
			name: "rodar a coleção que não existe", id: "nada",
			err:    appErr(apperr.NotFound, "buscar coleção: não encontrado"),
			status: http.StatusNotFound, contentType: jsonType, wantBody: `{"error":"buscar coleção: não encontrado"}`,
			wantCalls: []string{"Run nada " + emptyBodySummary},
		},
		{
			name: "rodar com falha do banco", id: "c1",
			err:    appErr(apperr.Internal, "listar pastas: disco cheio"),
			status: http.StatusInternalServerError, contentType: jsonType, wantBody: `{"error":"erro interno do servidor"}`,
			wantCalls: []string{"Run c1 " + emptyBodySummary}, wantLogs: 1,
		},
		{
			name: "rodar com um erro que ninguém classificou", id: "c1",
			err:    errors.New("erro que ninguém classificou"),
			status: http.StatusInternalServerError, contentType: jsonType, wantBody: `{"error":"erro interno do servidor"}`,
			wantCalls: []string{"Run c1 " + emptyBodySummary}, wantLogs: 1,
		},
		{
			// A falha sai no idioma do pedido.
			name: "rodar sem vaga, em inglês", id: "c1", locale: i18n.En,
			err:    apperr.Fail(apperr.TooManyRequests, i18n.Errorf("já há %d rodadas em andamento; espere uma terminar", 4)),
			status: http.StatusTooManyRequests, contentType: jsonType, wantBody: `{"error":"4 collection runs are already in progress; wait for one to finish"}`,
			wantCalls: []string{"Run c1 " + emptyBodySummary},
		},
		{
			name: "rodar a coleção que não existe, em espanhol", id: "nada", locale: i18n.Es,
			err:    apperr.FromRepository(shared.ErrNotFound, i18n.New("buscar coleção")),
			status: http.StatusNotFound, contentType: jsonType, wantBody: `{"error":"obtener la colección: no encontrado"}`,
			wantCalls: []string{"Run nada " + emptyBodySummary},
		},
		{
			// Após abrir o SSE os headers já foram enviados; não escreve JSON nem log.
			name: "o serviço falha depois do primeiro evento", id: "c1", events: runEvents()[:2],
			err:    errors.New("erro que ninguém classificou"),
			status: http.StatusOK, contentType: sseType, wantBody: startSSE + iterSSE,
			wantCalls: []string{"Run c1 " + emptyBodySummary},
		},

		// O corpo que não se lê é recusado aqui, e o serviço não é chamado.
		{
			name: "rodar com corpo malformado", id: "c1", body: malformed,
			status: http.StatusBadRequest, contentType: jsonType, wantBody: errEOF,
		},
		{
			name: "rodar com campo desconhecido", id: "c1", body: `{"folder":"x"}`,
			status: http.StatusBadRequest, contentType: jsonType, wantBody: errUnknownField,
		},
		{
			name: "rodar com um campo de tipo errado", id: "c1", body: `{"iterations":"3"}`,
			status: http.StatusBadRequest, contentType: jsonType, wantBody: errWrongType,
		},
		{
			name: "rodar com um corpo que não é objeto", id: "c1", body: `[1]`,
			status: http.StatusBadRequest, contentType: jsonType, wantBody: errArray,
		},
		{
			name: "rodar com corpo grande demais", id: "c1", body: atLimit + " ",
			status: http.StatusRequestEntityTooLarge, contentType: jsonType, wantBody: errTooLarge,
		},
		{
			// Lê o corpo inteiro antes de decodificar para aplicar o limite e
			// permitir ao net/http detectar desconexão do cliente.
			name: "rodar com o corpo pequeno e enchimento além do teto", id: "c1", body: `{"delayMs":5}` + atLimit,
			status: http.StatusRequestEntityTooLarge, contentType: jsonType, wantBody: errTooLarge,
		},
		{
			name: "rodar com corpo malformado, em espanhol", id: "c1", body: malformed, locale: i18n.Es,
			status: http.StatusBadRequest, contentType: jsonType, wantBody: `{"error":"cuerpo no válido: unexpected EOF"}`,
		},
	})
}

func TestRunDoneInRequestLocale(t *testing.T) {
	want := map[i18n.Locale]string{
		i18n.PtBR: "a rodada parou na primeira falha, como pedido (stopOnFailure)",
		i18n.En:   "the collection run stopped at the first failure, as requested (stopOnFailure)",
		i18n.Es:   "la ejecución de colección se detuvo en el primer fallo, como se pidió (stopOnFailure)",
	}
	for l, text := range want {
		rec := httptest.NewRecorder()
		obs := &sseObserver{stream: handler.NewSSEStream(rec), stopOnFailure: true, locale: l}
		obs.Observe(suiteengine.Event{Type: suiteengine.EventDone, Aborted: true})
		body := rec.Body.String()
		_, data, ok := strings.Cut(body, "data: ")
		if !ok {
			t.Fatalf("%s: evento sem dados: %q", l, body)
		}
		var done struct {
			Error string `json:"error"`
		}
		if err := json.Unmarshal([]byte(strings.TrimSpace(data)), &done); err != nil {
			t.Fatalf("%s: evento ilegível: %v (%q)", l, err, data)
		}
		if done.Error != text {
			t.Errorf("%s: done.error = %q, quer %q", l, done.Error, text)
		}
	}
}
