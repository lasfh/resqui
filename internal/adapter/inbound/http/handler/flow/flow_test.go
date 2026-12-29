package flow

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/execution"
	domflow "github.com/lasfh/resqui/internal/domain/flow"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

const (
	flowJSON   = `{"id":"f1","collectionId":"c1","name":"Caminho","steps":[{"id":"p1","requestId":"r1"}],"position":1,"createdAt":"","updatedAt":""}`
	reportJSON = `{"flowId":"f1","name":"Caminho","steps":[{"stepId":"p1","requestId":"r1","name":"Login"}],"variables":{},"durationMs":0}`
)

type fakeService struct {
	errs     map[string]error
	calls    []string
	contexts []context.Context
	fetched  *domflow.Flow
	returns  *domflow.Flow
	report   *domflow.FlowRun
}

func (s *fakeService) record(ctx context.Context, format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	s.calls = append(s.calls, call)
	s.contexts = append(s.contexts, ctx)
	method, _, _ := strings.Cut(call, " ")
	return s.errs[method]
}

func (s *fakeService) flow() *domflow.Flow {
	if s.returns != nil {
		return s.returns
	}
	return &domflow.Flow{
		ID: "f1", CollectionID: "c1", Name: "Caminho", Position: 1,
		Steps: []domflow.FlowStep{{ID: "p1", RequestID: "r1"}},
	}
}

func (s *fakeService) whichRecord(f *domflow.Flow) string {
	if f != nil && f == s.fetched {
		return "fetched"
	}
	return "other"
}

func stepIDs(f domflow.Flow) []string {
	ids := make([]string, len(f.Steps))
	for i, s := range f.Steps {
		ids[i] = s.RequestID
	}
	return ids
}

func (s *fakeService) List(ctx context.Context, collectionID string) ([]*domflow.Flow, error) {
	if err := s.record(ctx, "List %s", collectionID); err != nil {
		return nil, err
	}
	return []*domflow.Flow{s.flow()}, nil
}

func (s *fakeService) Create(ctx context.Context, collectionID string, f domflow.Flow) (*domflow.Flow, error) {
	if err := s.record(ctx, "Create %s %q steps=%v bodyCollection=%q", collectionID, f.Name, stepIDs(f), f.CollectionID); err != nil {
		return nil, err
	}
	return s.flow(), nil
}

func (s *fakeService) Get(ctx context.Context, id string) (*domflow.Flow, error) {
	if err := s.record(ctx, "Get %s", id); err != nil {
		return nil, err
	}
	s.fetched = s.flow()
	return s.fetched, nil
}

func (s *fakeService) Update(ctx context.Context, current *domflow.Flow, updated domflow.Flow, present dto.PresentFields) (*domflow.Flow, error) {
	if err := s.record(ctx, "Update (%s) %q steps=%v %v", s.whichRecord(current), updated.Name, stepIDs(updated), slices.Sorted(maps.Keys(present))); err != nil {
		return nil, err
	}
	return s.flow(), nil
}

func (s *fakeService) Delete(ctx context.Context, id string) error {
	return s.record(ctx, "Delete %s", id)
}

func (s *fakeService) Run(ctx context.Context, f *domflow.Flow, payload dto.FlowRunPayload) (*domflow.FlowRun, error) {
	if err := s.record(ctx, "Run (%s) %s", s.whichRecord(f), summarizePayload(payload)); err != nil {
		return nil, err
	}
	if s.report != nil {
		return s.report, nil
	}
	return &domflow.FlowRun{
		FlowID: "f1", Name: "Caminho", Variables: map[string]string{},
		Steps: []domflow.FlowStepRun{{StepID: "p1", RequestID: "r1", Name: "Login"}},
	}, nil
}

func summarizePayload(payload dto.FlowRunPayload) string {
	history := "absent"
	if payload.SaveHistory != nil {
		history = fmt.Sprint(*payload.SaveHistory)
	}
	vars := make([]string, len(payload.Variables))
	for i, kv := range payload.Variables {
		vars[i] = kv.Key + "=" + kv.Value
	}
	draft := "none"
	if payload.Request != nil {
		draft = fmt.Sprintf("%q", payload.Request.Name)
	}
	return fmt.Sprintf("env=%q options=%s history=%s vars=%v until=%q draft=%s skipScripts=%t",
		payload.EnvironmentID, string(payload.Options), history, vars, payload.UntilStepID, draft, payload.SkipScripts)
}

// singleResponse garante que o handler escreva o status exatamente uma vez.
type singleResponse struct {
	http.ResponseWriter
	count int
}

func (s *singleResponse) WriteHeader(status int) {
	s.count++
	s.ResponseWriter.WriteHeader(status)
}

func (s *singleResponse) Write(b []byte) (int, error) {
	if s.count == 0 {
		s.count++
	}
	return s.ResponseWriter.Write(b)
}

// Unwrap permite que http.ResponseController alcance Flush e SetWriteDeadline.
func (s *singleResponse) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func failErr(kind apperr.Kind, text string) error { return apperr.Fail(kind, errors.New(text)) }

type testCase struct {
	name     string
	handle   func(*Handler, http.ResponseWriter, *http.Request)
	method   string
	id       string
	body     string
	noLength bool
	locale   i18n.Locale
	errs     map[string]error

	status    int
	wantBody  string
	wantCalls []string
}

func runCases(t *testing.T, cases []testCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := &fakeService{errs: c.errs}
			var log bytes.Buffer
			h := NewHandler(svc, slog.New(slog.NewTextHandler(&log, nil)))

			r := httptest.NewRequest(c.method, "/", strings.NewReader(c.body))
			r.SetPathValue("id", c.id)
			if c.noLength {
				r.ContentLength = -1
			}
			if c.locale != "" {
				r = r.WithContext(i18n.WithLocale(r.Context(), c.locale))
			}
			rr := httptest.NewRecorder()
			w := &singleResponse{ResponseWriter: rr}
			c.handle(h, w, r)

			if rr.Code != c.status {
				t.Errorf("status = %d, quer %d", rr.Code, c.status)
			}
			if w.count != 1 {
				t.Errorf("o status foi escrito %d vezes, quer 1", w.count)
			}
			if got := strings.TrimSuffix(rr.Body.String(), "\n"); got != c.wantBody {
				t.Errorf("corpo = %s\nquer   %s", got, c.wantBody)
			}
			contentType := ""
			if c.wantBody != "" {
				contentType = "application/json; charset=utf-8"
			}
			if got := rr.Header().Get("Content-Type"); got != contentType {
				t.Errorf("Content-Type = %q, quer %q", got, contentType)
			}
			locale := ""
			if c.status >= 400 {
				locale = string(cmp.Or(c.locale, i18n.PtBR))
			}
			if got := rr.Header().Get("Content-Language"); got != locale {
				t.Errorf("Content-Language = %q, quer %q", got, locale)
			}
			if got, want := rr.Header().Values("Vary"), locale != ""; (len(got) == 1 && got[0] == "Accept-Language") != want || (!want && len(got) != 0) {
				t.Errorf("Vary = %q; quer Accept-Language só na resposta de erro", got)
			}
			if !slices.Equal(svc.calls, c.wantCalls) {
				t.Errorf("o serviço recebeu\n  %s\nquer\n  %s", strings.Join(svc.calls, "\n  "), strings.Join(c.wantCalls, "\n  "))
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

func TestRoutes(t *testing.T) {
	const (
		updatePrefix = "Update (fetched) "
		runPrefix    = "Run (fetched) "
		noBody       = `env="" options= history=absent vars=[] until="" draft=none skipScripts=false`

		newFlow     = `{"name":"Caminho","collectionId":"outra","steps":[{"requestId":"r1"},{"requestId":"r2"}]}`
		newFlowCall = `Create c1 "Caminho" steps=[r1 r2] bodyCollection="outra"`
		fullRun     = `{"environmentId":"e1","options":{"timeoutSeconds":5},"saveHistory":false,"variables":[{"key":"pedidoId","value":"99"}],` +
			`"untilStepId":"p2","request":{"name":"Rascunho"},"skipScripts":true}`
		fullRunCall = `env="e1" options={"timeoutSeconds":5} history=false vars=[pedidoId=99] until="p2" draft="Rascunho" skipScripts=true`

		malformedJSON       = `{"name":`
		unknownFieldJSON    = `{"nome":"x"}`
		eofErrJSON          = `{"error":"corpo inválido: unexpected EOF"}`
		emptyErrJSON        = `{"error":"corpo inválido: EOF"}`
		unknownFieldErrJSON = `{"error":"corpo inválido: json: unknown field \"nome\""}`
		tooLargeErrJSON     = `{"error":"o corpo passa do limite de 5 MiB"}`
		flowTypeErrJSON     = `{"error":"corpo inválido: json: cannot unmarshal number into Go struct field Flow.name of type string"}`
		runTypeErrJSON      = `{"error":"corpo inválido: json: cannot unmarshal string into Go struct field FlowRunPayload.skipScripts of type bool"}`
	)
	oversizedBody := `{"name":"` + strings.Repeat("a", handler.MaxRequestBody) + `"}`
	padding := strings.Repeat(" ", handler.MaxRequestBody)
	untyped := errors.New("erro que ninguém classificou")

	runCases(t, []testCase{
		{
			name: "listar", handle: (*Handler).List, method: http.MethodGet, id: "c1",
			status: http.StatusOK, wantBody: "[" + flowJSON + "]", wantCalls: []string{"List c1"},
		},
		{
			name: "criar", handle: (*Handler).Create, method: http.MethodPost, id: "c1", body: newFlow,
			status: http.StatusCreated, wantBody: flowJSON, wantCalls: []string{newFlowCall},
		},
		{
			name: "buscar", handle: (*Handler).Get, method: http.MethodGet, id: "f1",
			status: http.StatusOK, wantBody: flowJSON, wantCalls: []string{"Get f1"},
		},
		{
			name: "atualizar", handle: (*Handler).Update, method: http.MethodPut, id: "f1", body: `{"name":"Outro","steps":[{"requestId":"r2"}],"position":3}`,
			status: http.StatusOK, wantBody: flowJSON,
			wantCalls: []string{"Get f1", updatePrefix + `"Outro" steps=[r2] [name position steps]`},
		},
		{
			name: "atualizar com os passos nulos", handle: (*Handler).Update, method: http.MethodPut, id: "f1", body: `{"steps":null}`,
			status: http.StatusOK, wantBody: flowJSON,
			wantCalls: []string{"Get f1", updatePrefix + `"" steps=[] [steps]`},
		},
		{
			name: "remover", handle: (*Handler).Delete, method: http.MethodDelete, id: "f1",
			status: http.StatusNoContent, wantCalls: []string{"Delete f1"},
		},
		{
			name: "executar, sem corpo", handle: (*Handler).Run, method: http.MethodPost, id: "f1",
			status: http.StatusOK, wantBody: reportJSON, wantCalls: []string{"Get f1", runPrefix + noBody},
		},
		{
			name: "executar, com o corpo vazio", handle: (*Handler).Run, method: http.MethodPost, id: "f1", body: `{}`,
			status: http.StatusOK, wantBody: reportJSON, wantCalls: []string{"Get f1", runPrefix + noBody},
		},
		{
			name: "executar, com tudo no corpo", handle: (*Handler).Run, method: http.MethodPost, id: "f1", body: fullRun,
			status: http.StatusOK, wantBody: reportJSON, wantCalls: []string{"Get f1", runPrefix + fullRunCall},
		},
		// Corpo sem Content-Length é tratado como ausente em Run.
		{
			name: "executar, com o corpo em pedaços", handle: (*Handler).Run, method: http.MethodPost, id: "f1", body: fullRun, noLength: true,
			status: http.StatusOK, wantBody: reportJSON, wantCalls: []string{"Get f1", runPrefix + noBody},
		},
		{
			name: "executar, com o corpo malformado em pedaços", handle: (*Handler).Run, method: http.MethodPost, id: "f1", body: malformedJSON, noLength: true,
			status: http.StatusOK, wantBody: reportJSON, wantCalls: []string{"Get f1", runPrefix + noBody},
		},
		{
			name: "criar, com o corpo em pedaços", handle: (*Handler).Create, method: http.MethodPost, id: "c1", body: newFlow, noLength: true,
			status: http.StatusCreated, wantBody: flowJSON, wantCalls: []string{newFlowCall},
		},

		// Create/Run decodificam em stream (handler.Decode); Update lê o corpo inteiro (handler.DecodePUT).
		{
			name: "criar, com lixo depois do corpo", handle: (*Handler).Create, method: http.MethodPost, id: "c1", body: newFlow + " lixo",
			status: http.StatusCreated, wantBody: flowJSON, wantCalls: []string{newFlowCall},
		},
		{
			name: "criar, com enchimento além do teto", handle: (*Handler).Create, method: http.MethodPost, id: "c1", body: newFlow + padding,
			status: http.StatusCreated, wantBody: flowJSON, wantCalls: []string{newFlowCall},
		},
		{
			name: "executar, com lixo depois do corpo", handle: (*Handler).Run, method: http.MethodPost, id: "f1", body: fullRun + " lixo",
			status: http.StatusOK, wantBody: reportJSON, wantCalls: []string{"Get f1", runPrefix + fullRunCall},
		},
		{
			name: "executar, com enchimento além do teto", handle: (*Handler).Run, method: http.MethodPost, id: "f1", body: fullRun + padding,
			status: http.StatusOK, wantBody: reportJSON, wantCalls: []string{"Get f1", runPrefix + fullRunCall},
		},
		{
			name: "atualizar, com lixo depois do corpo", handle: (*Handler).Update, method: http.MethodPut, id: "f1", body: `{"name":"Outro"} lixo`,
			status: http.StatusOK, wantBody: flowJSON,
			wantCalls: []string{"Get f1", updatePrefix + `"Outro" steps=[] []`},
		},
		{
			name: "atualizar, com enchimento além do teto", handle: (*Handler).Update, method: http.MethodPut, id: "f1", body: `{"name":"Outro"}` + padding,
			status: http.StatusRequestEntityTooLarge, wantBody: tooLargeErrJSON, wantCalls: []string{"Get f1"},
		},

		{
			name: "listar com falha do banco", handle: (*Handler).List, method: http.MethodGet, id: "c1",
			errs:   map[string]error{"List": failErr(apperr.Internal, "listar fluxos: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"List c1"},
		},
		{
			name: "criar com um passo sem requisição", handle: (*Handler).Create, method: http.MethodPost, id: "c1", body: `{"steps":[{}]}`,
			errs:      map[string]error{"Create": failErr(apperr.InvalidInput, "escolha a requisição do passo 1")},
			status:    http.StatusBadRequest,
			wantBody:  `{"error":"escolha a requisição do passo 1"}`,
			wantCalls: []string{`Create c1 "" steps=[] bodyCollection=""`},
		},
		{
			name: "criar em coleção que não existe", handle: (*Handler).Create, method: http.MethodPost, id: "nada", body: `{"name":"Caminho"}`,
			errs:      map[string]error{"Create": failErr(apperr.NotFound, "criar fluxo: não encontrado")},
			status:    http.StatusNotFound,
			wantBody:  `{"error":"criar fluxo: não encontrado"}`,
			wantCalls: []string{`Create nada "Caminho" steps=[] bodyCollection=""`},
		},
		{
			name: "criar com um erro que ninguém classificou", handle: (*Handler).Create, method: http.MethodPost, id: "c1", body: `{}`,
			errs:      map[string]error{"Create": untyped},
			status:    http.StatusInternalServerError,
			wantBody:  `{"error":"erro interno do servidor"}`,
			wantCalls: []string{`Create c1 "" steps=[] bodyCollection=""`},
		},
		{
			name: "buscar o que não existe", handle: (*Handler).Get, method: http.MethodGet, id: "nada",
			errs:   map[string]error{"Get": failErr(apperr.NotFound, "buscar fluxo: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar fluxo: não encontrado"}`, wantCalls: []string{"Get nada"},
		},
		{
			name: "buscar com falha do banco", handle: (*Handler).Get, method: http.MethodGet, id: "f1",
			errs:   map[string]error{"Get": failErr(apperr.Internal, "buscar fluxo: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"Get f1"},
		},
		{
			name: "atualizar o que não existe, com corpo malformado", handle: (*Handler).Update, method: http.MethodPut, id: "nada", body: malformedJSON,
			errs:   map[string]error{"Get": failErr(apperr.NotFound, "buscar fluxo: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar fluxo: não encontrado"}`, wantCalls: []string{"Get nada"},
		},
		{
			name: "atualizar com falha do banco na busca", handle: (*Handler).Update, method: http.MethodPut, id: "f1", body: `{"name":"Outro"}`,
			errs:   map[string]error{"Get": failErr(apperr.Internal, "buscar fluxo: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"Get f1"},
		},
		{
			name: "atualizar com um passo de outra coleção", handle: (*Handler).Update, method: http.MethodPut, id: "f1", body: `{"steps":[{"requestId":"alheia"}]}`,
			errs:      map[string]error{"Update": failErr(apperr.InvalidInput, "o passo 1 usa uma requisição de outra coleção")},
			status:    http.StatusBadRequest,
			wantBody:  `{"error":"o passo 1 usa uma requisição de outra coleção"}`,
			wantCalls: []string{"Get f1", updatePrefix + `"" steps=[alheia] [steps]`},
		},
		{
			name: "atualizar o que foi apagado no meio", handle: (*Handler).Update, method: http.MethodPut, id: "f1", body: `{"name":"Outro"}`,
			errs:      map[string]error{"Update": failErr(apperr.NotFound, "atualizar fluxo: não encontrado")},
			status:    http.StatusNotFound,
			wantBody:  `{"error":"atualizar fluxo: não encontrado"}`,
			wantCalls: []string{"Get f1", updatePrefix + `"Outro" steps=[] [name]`},
		},
		{
			name: "atualizar com falha na gravação", handle: (*Handler).Update, method: http.MethodPut, id: "f1", body: `{"name":"Outro"}`,
			errs:      map[string]error{"Update": untyped},
			status:    http.StatusInternalServerError,
			wantBody:  `{"error":"erro interno do servidor"}`,
			wantCalls: []string{"Get f1", updatePrefix + `"Outro" steps=[] [name]`},
		},
		{
			name: "remover o que não existe", handle: (*Handler).Delete, method: http.MethodDelete, id: "nada",
			errs:   map[string]error{"Delete": failErr(apperr.NotFound, "remover fluxo: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"remover fluxo: não encontrado"}`, wantCalls: []string{"Delete nada"},
		},
		{
			name: "remover com falha do banco", handle: (*Handler).Delete, method: http.MethodDelete, id: "f1",
			errs:   map[string]error{"Delete": failErr(apperr.Internal, "remover fluxo: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"Delete f1"},
		},
		{
			name: "executar o que não existe, com corpo malformado", handle: (*Handler).Run, method: http.MethodPost, id: "nada", body: malformedJSON,
			errs:   map[string]error{"Get": failErr(apperr.NotFound, "buscar fluxo: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar fluxo: não encontrado"}`, wantCalls: []string{"Get nada"},
		},
		{
			name: "executar com falha do banco na busca", handle: (*Handler).Run, method: http.MethodPost, id: "f1", body: fullRun,
			errs:   map[string]error{"Get": failErr(apperr.Internal, "buscar fluxo: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"Get f1"},
		},
		{
			name: "executar o fluxo sem passos", handle: (*Handler).Run, method: http.MethodPost, id: "f1",
			errs:      map[string]error{"Run": failErr(apperr.InvalidInput, "este fluxo não tem nenhum passo")},
			status:    http.StatusBadRequest,
			wantBody:  `{"error":"este fluxo não tem nenhum passo"}`,
			wantCalls: []string{"Get f1", runPrefix + noBody},
		},
		{
			name: "executar até um passo de outro fluxo", handle: (*Handler).Run, method: http.MethodPost, id: "f1", body: `{"untilStepId":"x"}`,
			errs:      map[string]error{"Run": failErr(apperr.InvalidInput, "o passo informado não é deste fluxo")},
			status:    http.StatusBadRequest,
			wantBody:  `{"error":"o passo informado não é deste fluxo"}`,
			wantCalls: []string{"Get f1", runPrefix + `env="" options= history=absent vars=[] until="x" draft=none skipScripts=false`},
		},
		{
			name: "executar com um erro que ninguém classificou", handle: (*Handler).Run, method: http.MethodPost, id: "f1",
			errs:      map[string]error{"Run": untyped},
			status:    http.StatusInternalServerError,
			wantBody:  `{"error":"erro interno do servidor"}`,
			wantCalls: []string{"Get f1", runPrefix + noBody},
		},

		{
			name: "buscar o que não existe, em inglês", handle: (*Handler).Get, method: http.MethodGet, id: "nada", locale: i18n.En,
			errs:   map[string]error{"Get": apperr.FromRepository(shared.ErrNotFound, i18n.New("buscar fluxo"))},
			status: http.StatusNotFound, wantBody: `{"error":"get flow: not found"}`, wantCalls: []string{"Get nada"},
		},
		{
			name: "executar o fluxo sem passos, em espanhol", handle: (*Handler).Run, method: http.MethodPost, id: "f1", locale: i18n.Es,
			errs:      map[string]error{"Run": apperr.Fail(apperr.InvalidInput, i18n.New("este fluxo não tem nenhum passo"))},
			status:    http.StatusBadRequest,
			wantBody:  `{"error":"este flujo no tiene ningún paso"}`,
			wantCalls: []string{"Get f1", runPrefix + noBody},
		},
		{
			name: "criar com corpo malformado, em inglês", handle: (*Handler).Create, method: http.MethodPost, id: "c1", body: malformedJSON, locale: i18n.En,
			status: http.StatusBadRequest, wantBody: `{"error":"invalid body: unexpected EOF"}`,
		},
		{
			name: "executar com corpo grande demais, em espanhol", handle: (*Handler).Run, method: http.MethodPost, id: "f1", body: oversizedBody, locale: i18n.Es,
			status: http.StatusRequestEntityTooLarge, wantBody: `{"error":"el cuerpo supera el límite de 5 MiB"}`, wantCalls: []string{"Get f1"},
		},

		{
			name: "criar sem corpo", handle: (*Handler).Create, method: http.MethodPost, id: "c1",
			status: http.StatusBadRequest, wantBody: emptyErrJSON,
		},
		{
			name: "criar com corpo malformado", handle: (*Handler).Create, method: http.MethodPost, id: "c1", body: malformedJSON,
			status: http.StatusBadRequest, wantBody: eofErrJSON,
		},
		{
			name: "criar com campo desconhecido", handle: (*Handler).Create, method: http.MethodPost, id: "c1", body: unknownFieldJSON,
			status: http.StatusBadRequest, wantBody: unknownFieldErrJSON,
		},
		{
			name: "criar com um campo de tipo errado", handle: (*Handler).Create, method: http.MethodPost, id: "c1", body: `{"name":1}`,
			status: http.StatusBadRequest, wantBody: flowTypeErrJSON,
		},
		{
			name: "criar com corpo grande demais", handle: (*Handler).Create, method: http.MethodPost, id: "c1", body: oversizedBody,
			status: http.StatusRequestEntityTooLarge, wantBody: tooLargeErrJSON,
		},
		{
			name: "atualizar sem corpo", handle: (*Handler).Update, method: http.MethodPut, id: "f1",
			status: http.StatusBadRequest, wantBody: emptyErrJSON, wantCalls: []string{"Get f1"},
		},
		{
			name: "atualizar com corpo malformado", handle: (*Handler).Update, method: http.MethodPut, id: "f1", body: malformedJSON,
			status: http.StatusBadRequest, wantBody: eofErrJSON, wantCalls: []string{"Get f1"},
		},
		{
			name: "atualizar com campo desconhecido", handle: (*Handler).Update, method: http.MethodPut, id: "f1", body: unknownFieldJSON,
			status: http.StatusBadRequest, wantBody: unknownFieldErrJSON, wantCalls: []string{"Get f1"},
		},
		{
			name: "atualizar com um campo de tipo errado", handle: (*Handler).Update, method: http.MethodPut, id: "f1", body: `{"name":1}`,
			status: http.StatusBadRequest, wantBody: flowTypeErrJSON, wantCalls: []string{"Get f1"},
		},
		{
			name: "atualizar com corpo grande demais", handle: (*Handler).Update, method: http.MethodPut, id: "f1", body: oversizedBody,
			status: http.StatusRequestEntityTooLarge, wantBody: tooLargeErrJSON, wantCalls: []string{"Get f1"},
		},
		{
			name: "executar com corpo malformado", handle: (*Handler).Run, method: http.MethodPost, id: "f1", body: malformedJSON,
			status: http.StatusBadRequest, wantBody: eofErrJSON, wantCalls: []string{"Get f1"},
		},
		{
			name: "executar com campo desconhecido", handle: (*Handler).Run, method: http.MethodPost, id: "f1", body: unknownFieldJSON,
			status: http.StatusBadRequest, wantBody: unknownFieldErrJSON, wantCalls: []string{"Get f1"},
		},
		{
			name: "executar com um campo de tipo errado", handle: (*Handler).Run, method: http.MethodPost, id: "f1", body: `{"skipScripts":"sim"}`,
			status: http.StatusBadRequest, wantBody: runTypeErrJSON, wantCalls: []string{"Get f1"},
		},
		{
			name: "executar com corpo grande demais", handle: (*Handler).Run, method: http.MethodPost, id: "f1", body: oversizedBody,
			status: http.StatusRequestEntityTooLarge, wantBody: tooLargeErrJSON, wantCalls: []string{"Get f1"},
		},
	})
}

func TestBodySizeLimitBoundaries(t *testing.T) {
	atLimit := `{"name":"` + strings.Repeat("a", handler.MaxRequestBody-len(`{"name":"`))
	routes := map[string]struct {
		handle func(*Handler, http.ResponseWriter, *http.Request)
		method string
	}{
		"criar":     {(*Handler).Create, http.MethodPost},
		"atualizar": {(*Handler).Update, http.MethodPut},
		"executar":  {(*Handler).Run, http.MethodPost},
	}
	for name, route := range routes {
		for body, want := range map[string]int{atLimit: http.StatusBadRequest, atLimit + "a": http.StatusRequestEntityTooLarge} {
			h := NewHandler(&fakeService{}, slog.New(slog.DiscardHandler))
			r := httptest.NewRequest(route.method, "/", strings.NewReader(body))
			r.SetPathValue("id", "f1")
			rr := httptest.NewRecorder()
			route.handle(h, rr, r)
			if rr.Code != want {
				t.Errorf("%s com %d bytes = %d, quer %d", name, len(body), rr.Code, want)
			}
		}
	}
}

func TestOutputJSON(t *testing.T) {
	created := shared.NewTimestamp(time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC))
	updated := shared.NewTimestamp(time.Date(2026, 12, 23, 11, 30, 0, 500_000_000, time.UTC))
	fullFlow := &domflow.Flow{
		ID: "f1", CollectionID: "c1", Name: "Entrar e ver o perfil", Description: "o caminho do login", Position: 2,
		Steps: []domflow.FlowStep{{
			ID: "p1", RequestID: "r1", Name: "Login", Disabled: true, ContinueOnError: true, DelayMS: 50,
			Captures: []domflow.FlowCapture{{Var: "code", From: "body", Path: "redirect", QueryParam: "code"}},
		}},
		CreatedAt: created, UpdatedAt: updated,
	}
	const fullFlowJSON = `{"id":"f1","collectionId":"c1","name":"Entrar e ver o perfil","description":"o caminho do login",` +
		`"steps":[{"id":"p1","requestId":"r1","name":"Login","disabled":true,"captures":[{"var":"code","from":"body","path":"redirect","queryParam":"code"}],"continueOnError":true,"delayMs":50}],` +
		`"position":2,"createdAt":"2026-12-23T10:00:00Z","updatedAt":"2026-12-23T11:30:00.5Z"}`
	const emptyFlowJSON = `{"id":"","collectionId":"","name":"","steps":[],"position":0,"createdAt":"","updatedAt":""}`

	fullReport := &domflow.FlowRun{
		FlowID: "f1", Name: "Entrar e ver o perfil", DurationMS: 12.5, Error: `o passo "Perfil" falhou: sem resposta`,
		Variables: map[string]string{"token": "tk-123"},
		Steps: []domflow.FlowStepRun{
			{
				StepID: "p1", RequestID: "r1", Name: "Login",
				Response: &execution.Response{Status: 200, Body: "{}", Request: execution.ExecutedRequest{Method: "POST", URL: "http://alvo.test/login"}},
				Captured: []domflow.Capture{{Var: "token", Value: "tk-123", From: "body", Path: "dados.token", QueryParam: "t"}},
			},
			{StepID: "p2", RequestID: "r2", Name: "Perfil", Error: "sem resposta"},
			{StepID: "p3", RequestID: "r3", Name: "Sair", Skipped: true},
		},
	}
	const fullReportJSON = `{"flowId":"f1","name":"Entrar e ver o perfil","steps":[` +
		`{"stepId":"p1","requestId":"r1","name":"Login","response":{"status":200,"statusText":"","headers":null,"body":"{}","bodyBase64":false,"size":0,"durationMs":0,"contentType":"","request":{"method":"POST","url":"http://alvo.test/login","headers":null}},` +
		`"captured":[{"var":"token","value":"tk-123","from":"body","path":"dados.token","queryParam":"t"}]},` +
		`{"stepId":"p2","requestId":"r2","name":"Perfil","error":"sem resposta"},` +
		`{"stepId":"p3","requestId":"r3","name":"Sair","skipped":true}],` +
		`"variables":{"token":"tk-123"},"durationMs":12.5,"error":"o passo \"Perfil\" falhou: sem resposta"}`
	const emptyReportJSON = `{"flowId":"","name":"","steps":[],"variables":{},"durationMs":0}`

	cases := []struct {
		name   string
		svc    *fakeService
		handle func(*Handler, http.ResponseWriter, *http.Request)
		method string
		body   string
		status int
		want   string
	}{
		{"buscar o fluxo cheio", &fakeService{returns: fullFlow}, (*Handler).Get, http.MethodGet, "", http.StatusOK, fullFlowJSON},
		{"listar o fluxo cheio", &fakeService{returns: fullFlow}, (*Handler).List, http.MethodGet, "", http.StatusOK, "[" + fullFlowJSON + "]"},
		{"criar o fluxo cheio", &fakeService{returns: fullFlow}, (*Handler).Create, http.MethodPost, `{}`, http.StatusCreated, fullFlowJSON},
		{"atualizar o fluxo cheio", &fakeService{returns: fullFlow}, (*Handler).Update, http.MethodPut, `{}`, http.StatusOK, fullFlowJSON},
		{"buscar o fluxo vazio", &fakeService{returns: &domflow.Flow{Steps: []domflow.FlowStep{}}}, (*Handler).Get, http.MethodGet, "", http.StatusOK, emptyFlowJSON},
		{"o relato cheio", &fakeService{report: fullReport}, (*Handler).Run, http.MethodPost, "", http.StatusOK, fullReportJSON},
		{
			"o relato vazio", &fakeService{report: &domflow.FlowRun{Steps: []domflow.FlowStepRun{}, Variables: map[string]string{}}},
			(*Handler).Run, http.MethodPost, "", http.StatusOK, emptyReportJSON,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := NewHandler(c.svc, slog.New(slog.DiscardHandler))
			r := httptest.NewRequest(c.method, "/", strings.NewReader(c.body))
			r.SetPathValue("id", "f1")
			rr := httptest.NewRecorder()
			c.handle(h, rr, r)
			if rr.Code != c.status {
				t.Errorf("status = %d, quer %d", rr.Code, c.status)
			}
			if got := strings.TrimSuffix(rr.Body.String(), "\n"); got != c.want {
				t.Errorf("corpo = %s\nquer   %s", got, c.want)
			}
		})
	}
}
