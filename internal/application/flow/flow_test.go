package flow

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/application/engine"
	"github.com/lasfh/resqui/internal/application/run"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
	domflow "github.com/lasfh/resqui/internal/domain/flow"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

// callLog registra chamadas de todos os dublês em ordem para verificar a sequência.
type callLog struct {
	failures map[string]error
	calls    []string
	contexts []context.Context // nil para o contador
}

func (d *callLog) record(ctx context.Context, format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	d.calls = append(d.calls, call)
	d.contexts = append(d.contexts, ctx)
	method, _, _ := strings.Cut(call, " ")
	return d.failures[method]
}

var createdAt = shared.NewTimestamp(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))

func savedFlow() *domflow.Flow {
	return &domflow.Flow{
		ID: "f1", CollectionID: "c1", Name: "Entrar e ver o perfil", Description: "o caminho do login", Position: 2,
		Steps: []domflow.FlowStep{
			{ID: "p1", RequestID: "r1", Captures: []domflow.FlowCapture{{Var: "token", From: domflow.CaptureBody, Path: "dados.token"}}},
			{ID: "p2", RequestID: "r2", Name: "Conferir"},
		},
		CreatedAt: createdAt, UpdatedAt: createdAt,
	}
}

type fakeRepo struct {
	*callLog
	requests map[string]*collection.Request
	written  *domflow.Flow
}

func (r *fakeRepo) ListFlows(ctx context.Context, collectionID string) ([]*domflow.Flow, error) {
	if err := r.record(ctx, "ListFlows %s", collectionID); err != nil {
		return nil, err
	}
	return []*domflow.Flow{savedFlow()}, nil
}

func (r *fakeRepo) CreateFlow(ctx context.Context, f *domflow.Flow) error {
	if err := r.record(ctx, "CreateFlow %s %q", f.CollectionID, f.Name); err != nil {
		return err
	}
	f.ID = "novo"
	r.written = f
	return nil
}

func (r *fakeRepo) GetFlow(ctx context.Context, id string) (*domflow.Flow, error) {
	if err := r.record(ctx, "GetFlow %s", id); err != nil {
		return nil, err
	}
	return savedFlow(), nil
}

func (r *fakeRepo) UpdateFlow(ctx context.Context, f *domflow.Flow) error {
	if err := r.record(ctx, "UpdateFlow %s", f.ID); err != nil {
		return err
	}
	r.written = f
	return nil
}

func (r *fakeRepo) DeleteFlow(ctx context.Context, id string) error {
	return r.record(ctx, "DeleteFlow %s", id)
}

func (r *fakeRepo) GetRequest(ctx context.Context, id string) (*collection.Request, error) {
	if err := r.record(ctx, "GetRequest %s", id); err != nil {
		return nil, err
	}
	req, ok := r.requests[id]
	if !ok {
		return nil, shared.ErrNotFound
	}
	cp := *req
	return &cp, nil
}

type fakeRunExecutor struct {
	*callLog
	results  map[string]*engine.Result
	inputs   []receivedPayload
	prepared []*run.PreparedRun
	executed []engine.Input
	history  []recordedHistory
}

type receivedPayload struct {
	req     *collection.Request
	payload dto.RunPayload
}

type recordedHistory struct {
	req    *collection.Request
	resp   *execution.Response
	method string
}

func (e *fakeRunExecutor) ParseInput(ctx context.Context, req *collection.Request, payload dto.RunPayload) (*run.PreparedRun, error) {
	e.inputs = append(e.inputs, receivedPayload{req, payload})
	history := "ausente"
	if payload.SaveHistory != nil {
		history = fmt.Sprint(*payload.SaveHistory)
	}
	draft := "nenhum"
	if payload.Request != nil {
		draft = payload.Request.Name
	}
	if err := e.record(ctx, "Pedir %q coleção=%q ambiente=%q opções=%s semScripts=%t (e do que o fluxo não manda: rascunho=%s histórico=%s stream=%t)",
		req.Name, payload.CollectionID, payload.EnvironmentID, string(payload.Options), payload.SkipScripts,
		draft, history, payload.Stream); err != nil {
		return nil, err
	}
	p := &run.PreparedRun{
		In:         engine.Input{Request: req, Info: engine.Info{RequestName: req.Name, RequestID: req.ID}},
		Collection: &collection.Collection{ID: payload.CollectionID},
	}
	e.prepared = append(e.prepared, p)
	return p, nil
}

func (e *fakeRunExecutor) prepLabel(p *run.PreparedRun) string {
	if len(e.prepared) > 0 && p == e.prepared[len(e.prepared)-1] {
		return "o preparo do Pedir"
	}
	return "outro preparo"
}

func (e *fakeRunExecutor) Execute(ctx context.Context, in engine.Input) (*engine.Result, error) {
	e.executed = append(e.executed, in)
	if err := e.record(ctx, "Executar %q locais=%v arquivos=%v", in.Request.Name, in.Locals, slices.Sorted(maps.Keys(in.Files))); err != nil {
		return nil, err
	}
	if res, ok := e.results[in.Request.ID]; ok {
		return res, nil
	}
	return &engine.Result{
		Response: &execution.Response{
			Status: 200, Body: `{"dados":{"token":"tk-123"}}`,
			Request: execution.ExecutedRequest{Method: "POST", URL: "http://alvo.test/" + in.Request.ID},
		},
		Sent: 1,
	}, nil
}

func (e *fakeRunExecutor) SaveCookies(ctx context.Context, p *run.PreparedRun) {
	_ = e.record(ctx, "GuardarCookies (%s)", e.prepLabel(p))
}

func (e *fakeRunExecutor) SaveVariables(ctx context.Context, p *run.PreparedRun, mutations []engine.Mutation) {
	keys := make([]string, len(mutations))
	for i, m := range mutations {
		keys[i] = m.Scope + "." + m.Key
	}
	_ = e.record(ctx, "GuardarVariaveis (%s) %v", e.prepLabel(p), keys)
}

func (e *fakeRunExecutor) RecordHistory(ctx context.Context, req *collection.Request, resp *execution.Response, method string) {
	e.history = append(e.history, recordedHistory{req, resp, method})
	_ = e.record(ctx, "RegistrarHistorico %s %q id=%s", method, req.Name, req.ID)
}

type fakeFiles struct{ *callLog }

func (a fakeFiles) Resolve(ctx context.Context, body collection.Body) (map[string]httpclient.File, error) {
	ids := body.FileIDs()
	if err := a.record(ctx, "Resolve %v", ids); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, nil
	}
	out := map[string]httpclient.File{}
	for _, id := range ids {
		out[id] = httpclient.File{Name: id + ".bin"}
	}
	return out, nil
}

type fakeCounter struct {
	*callLog
	total int64
}

func (c *fakeCounter) Add(delta int64) int64 {
	c.calls = append(c.calls, fmt.Sprintf("Add %d", delta))
	c.contexts = append(c.contexts, nil)
	c.total += delta
	return c.total
}

type scenario struct {
	*callLog
	repo    *fakeRepo
	exec    *fakeRunExecutor
	counter *fakeCounter
	svc     *Service
}

func newScenario(failures map[string]error) *scenario {
	d := &callLog{failures: failures}
	folder := "pasta1"
	c := &scenario{
		callLog: d,
		repo: &fakeRepo{callLog: d, requests: map[string]*collection.Request{
			"r1":     {ID: "r1", CollectionID: "c1", FolderID: &folder, Name: "Login", Method: "POST", URL: "http://alvo.test/login"},
			"r2":     {ID: "r2", CollectionID: "c1", Name: "Perfil", Method: "GET", URL: "http://alvo.test/perfil"},
			"alheia": {ID: "alheia", CollectionID: "c2", Name: "Alheia", Method: "GET", URL: "http://outra.test/"},
		}},
		exec:    &fakeRunExecutor{callLog: d, results: map[string]*engine.Result{}},
		counter: &fakeCounter{callLog: d},
	}
	c.svc = NewService(c.repo, c.exec, fakeFiles{d}, c.counter)
	return c
}

func (c *scenario) assertCalls(t *testing.T, want ...string) {
	t.Helper()
	if !slices.Equal(c.calls, want) {
		t.Errorf("os colaboradores receberam\n  %s\nquer\n  %s", strings.Join(c.calls, "\n  "), strings.Join(want, "\n  "))
	}
}

func assertFailure(t *testing.T, err error, kind apperr.Kind, msg string) {
	t.Helper()
	if err == nil {
		t.Fatalf("sem erro; queria %q", msg)
	}
	if err.Error() != msg {
		t.Errorf("mensagem = %q, quer %q", err.Error(), msg)
	}
	if got := apperr.KindOf(err); got != kind {
		t.Errorf("tipo = %d, quer %d", got, kind)
	}
}

func TestListGetDelete(t *testing.T) {
	c := newScenario(nil)
	list, err := c.svc.List(t.Context(), "c1")
	if err != nil || !reflect.DeepEqual(list, []*domflow.Flow{savedFlow()}) {
		t.Errorf("List = %+v, %v", list, err)
	}
	f, err := c.svc.Get(t.Context(), "f1")
	if err != nil || !reflect.DeepEqual(f, savedFlow()) {
		t.Errorf("Get = %+v, %v", f, err)
	}
	if err := c.svc.Delete(t.Context(), "f1"); err != nil {
		t.Errorf("Delete = %v", err)
	}
	c.assertCalls(t, "ListFlows c1", "GetFlow f1", "DeleteFlow f1")
}

func TestCreate(t *testing.T) {
	c := newScenario(nil)
	incoming := domflow.Flow{Name: "Caminho", CollectionID: "outra", Steps: []domflow.FlowStep{{RequestID: "r1"}, {RequestID: "r2"}}}
	f, err := c.svc.Create(t.Context(), "c1", incoming)
	if err != nil {
		t.Fatal(err)
	}
	if f.ID != "novo" || f.CollectionID != "c1" || f.Name != "Caminho" || len(f.Steps) != 2 || f != c.repo.written {
		t.Errorf("criado = %+v, gravado = %+v", f, c.repo.written)
	}
	c.assertCalls(t, "GetRequest r1", "GetRequest r2", `CreateFlow c1 "Caminho"`)

	c = newScenario(nil)
	if _, err := c.svc.Create(t.Context(), "c1", domflow.Flow{}); err != nil {
		t.Fatal(err)
	}
	c.assertCalls(t, `CreateFlow c1 ""`)

	c = newScenario(nil)
	_, err = c.svc.Create(t.Context(), "nao-existe", domflow.Flow{Steps: []domflow.FlowStep{{RequestID: "r1"}}})
	assertFailure(t, err, apperr.InvalidInput, "o passo 1 usa uma requisição de outra coleção")
	c.assertCalls(t, "GetRequest r1")
}

func TestValidateSteps(t *testing.T) {
	disk := errors.New("disco cheio")
	cases := []struct {
		name     string
		steps    []domflow.FlowStep
		failures map[string]error
		kind     apperr.Kind
		msg      string
		calls    []string
	}{
		{"nenhum passo", nil, nil, 0, "", nil},
		{
			"todos os passos servem", []domflow.FlowStep{{RequestID: "r1"}, {RequestID: "r2"}, {RequestID: "r1"}}, nil,
			0, "", []string{"GetRequest r1", "GetRequest r2", "GetRequest r1"},
		},
		{
			// A recusa vem antes de qualquer leitura.
			"o primeiro passo sem requisição", []domflow.FlowStep{{}, {RequestID: "r1"}}, nil,
			apperr.InvalidInput, "escolha a requisição do passo 1", nil,
		},
		{
			"o terceiro passo sem requisição", []domflow.FlowStep{{RequestID: "r1"}, {RequestID: "r2"}, {}}, nil,
			apperr.InvalidInput, "escolha a requisição do passo 3", []string{"GetRequest r1", "GetRequest r2"},
		},
		{
			"o segundo passo aponta para o que não existe", []domflow.FlowStep{{RequestID: "r1"}, {RequestID: "sumiu"}, {RequestID: "r2"}}, nil,
			apperr.InvalidInput, "o passo 2 aponta para uma requisição que não existe", []string{"GetRequest r1", "GetRequest sumiu"},
		},
		{
			"o segundo passo é de outra coleção", []domflow.FlowStep{{RequestID: "r1"}, {RequestID: "alheia"}}, nil,
			apperr.InvalidInput, "o passo 2 usa uma requisição de outra coleção", []string{"GetRequest r1", "GetRequest alheia"},
		},
		{
			// O primeiro que não serve decide, venha o que vier depois.
			"dois passos que não servem", []domflow.FlowStep{{RequestID: "alheia"}, {}}, nil,
			apperr.InvalidInput, "o passo 1 usa uma requisição de outra coleção", []string{"GetRequest alheia"},
		},
		{
			// A falha do banco não é culpa do passo: é falha do servidor, com
			// o contexto da leitura.
			"o banco falha ao buscar a requisição", []domflow.FlowStep{{RequestID: "r1"}}, map[string]error{"GetRequest": disk},
			apperr.Internal, "buscar requisição do passo: disco cheio", []string{"GetRequest r1"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sc := newScenario(c.failures)
			err := sc.svc.validateSteps(t.Context(), "c1", c.steps)
			if c.msg == "" {
				if err != nil {
					t.Errorf("recusou o fluxo que serve: %v", err)
				}
			} else {
				assertFailure(t, err, c.kind, c.msg)
			}
			sc.assertCalls(t, c.calls...)
		})
	}

	// A causa da falha do banco continua alcançável.
	sc := newScenario(map[string]error{"GetRequest": disk})
	if err := sc.svc.validateSteps(t.Context(), "c1", []domflow.FlowStep{{RequestID: "r1"}}); !errors.Is(err, disk) {
		t.Errorf("a causa se perdeu: %v", err)
	}
	// E a coleção contra a qual se confere é a que foi dada: a requisição
	// alheia serve ao fluxo da coleção dela.
	sc = newScenario(nil)
	if err := sc.svc.validateSteps(t.Context(), "c2", []domflow.FlowStep{{RequestID: "alheia"}}); err != nil {
		t.Errorf("a requisição da própria coleção foi recusada: %v", err)
	}
}

func TestUpdate(t *testing.T) {
	otherDate := shared.NewTimestamp(time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC))
	newSteps := []domflow.FlowStep{{ID: "p9", RequestID: "r2"}}
	cases := []struct {
		name     string
		incoming domflow.Flow
		present  dto.PresentFields
		want     func(*domflow.Flow)
		reads    []string
	}{
		{
			"só o nome: os passos ficam", domflow.Flow{Name: "Outro"}, dto.PresentFields{"name": true},
			func(f *domflow.Flow) { f.Name = "Outro" }, []string{"GetRequest r1", "GetRequest r2"},
		},
		{
			"a lista de passos que vem substitui a gravada por inteiro", domflow.Flow{Steps: newSteps}, dto.PresentFields{"steps": true},
			func(f *domflow.Flow) { f.Steps = newSteps }, []string{"GetRequest r2"},
		},
		{
			// A lista nula passa como veio: quem a põe em forma é o
			// repositório, ao gravar.
			`"steps": null tira os passos`, domflow.Flow{}, dto.PresentFields{"steps": true},
			func(f *domflow.Flow) { f.Steps = nil }, nil,
		},
		{
			// Não há rota de mover fluxo: a posição muda pelo PUT.
			"a descrição e a posição mudam", domflow.Flow{Description: "nova", Position: 7}, dto.PresentFields{"description": true, "position": true},
			func(f *domflow.Flow) { f.Description, f.Position = "nova", 7 }, []string{"GetRequest r1", "GetRequest r2"},
		},
		{
			"identidade, coleção e datas são aceitas no corpo e ignoradas",
			domflow.Flow{ID: "outro", CollectionID: "outra", Name: "Outro", CreatedAt: otherDate, UpdatedAt: otherDate},
			dto.PresentFields{"id": true, "collectionId": true, "name": true, "createdAt": true, "updatedAt": true},
			func(f *domflow.Flow) { f.Name = "Outro" }, []string{"GetRequest r1", "GetRequest r2"},
		},
		{
			"o que não veio não muda, tenha o valor que tiver", domflow.Flow{Name: "ignorado", Steps: newSteps}, dto.PresentFields{},
			func(*domflow.Flow) {}, []string{"GetRequest r1", "GetRequest r2"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sc := newScenario(nil)
			current := savedFlow()
			f, err := sc.svc.Update(t.Context(), current, c.incoming, c.present)
			if err != nil {
				t.Fatal(err)
			}
			want := savedFlow()
			c.want(want)
			if !reflect.DeepEqual(f, want) {
				t.Errorf("devolveu %+v\nquer     %+v", f, want)
			}
			if f != current || f != sc.repo.written {
				t.Errorf("o que foi devolvido não é o registro recebido, ou não é o que foi gravado: %+v", sc.repo.written)
			}
			sc.assertCalls(t, append(slices.Clone(c.reads), "UpdateFlow f1")...)
		})
	}

	sc := newScenario(nil)
	_, err := sc.svc.Update(t.Context(), savedFlow(), domflow.Flow{CollectionID: "c2", Steps: []domflow.FlowStep{{RequestID: "alheia"}}},
		dto.PresentFields{"collectionId": true, "steps": true})
	assertFailure(t, err, apperr.InvalidInput, "o passo 1 usa uma requisição de outra coleção")
	sc.assertCalls(t, "GetRequest alheia")
	if sc.repo.written != nil {
		t.Errorf("o fluxo recusado foi gravado: %+v", sc.repo.written)
	}
}

func TestSliceUntilStep(t *testing.T) {
	steps := []domflow.FlowStep{{ID: "p1"}, {ID: "p2"}, {ID: "p3"}}
	for stepID, want := range map[string]int{"p1": 1, "p2": 2, "p3": 3} {
		got, err := sliceUntilStep(steps, stepID)
		if err != nil || !slices.EqualFunc(got, steps[:want], func(a, b domflow.FlowStep) bool { return a.ID == b.ID }) {
			t.Errorf("sliceUntilStep(%s) = %d passos, %v; quer os %d primeiros", stepID, len(got), err, want)
		}
	}
	for _, stepID := range []string{"de-outro-fluxo", "", "P1"} {
		got, err := sliceUntilStep(steps, stepID)
		assertFailure(t, err, apperr.InvalidInput, "o passo informado não é deste fluxo")
		if got != nil {
			t.Errorf("sliceUntilStep(%q) devolveu passos junto com a recusa: %v", stepID, got)
		}
	}
	if _, err := sliceUntilStep(nil, "p1"); err == nil {
		t.Error("o fluxo sem passos aceitou um passo de destino")
	}
}

func TestRunRejectsBeforeStarting(t *testing.T) {
	c := newScenario(nil)
	empty := savedFlow()
	empty.Steps = []domflow.FlowStep{}
	report, err := c.svc.Run(t.Context(), empty, dto.FlowRunPayload{})
	assertFailure(t, err, apperr.InvalidInput, "este fluxo não tem nenhum passo")
	if report != nil {
		t.Errorf("a recusa veio com relato: %+v", report)
	}

	// O fluxo sem passos é recusado antes de o passo de destino ser olhado.
	_, err = c.svc.Run(t.Context(), empty, dto.FlowRunPayload{UntilStepID: "p1"})
	assertFailure(t, err, apperr.InvalidInput, "este fluxo não tem nenhum passo")

	report, err = c.svc.Run(t.Context(), savedFlow(), dto.FlowRunPayload{UntilStepID: "de-outro-fluxo"})
	assertFailure(t, err, apperr.InvalidInput, "o passo informado não é deste fluxo")
	if report != nil {
		t.Errorf("a recusa veio com relato: %+v", report)
	}
	c.assertCalls(t)
}

const (
	noRestSuffix = " (e do que o fluxo não manda: rascunho=nenhum histórico=ausente stream=false)"
	saveCookies  = "GuardarCookies (o preparo do Pedir)"
	saveVars     = "GuardarVariaveis (o preparo do Pedir) []"
)

func loginStepCalls(locals string) []string {
	return []string{
		"GetRequest r1", `Pedir "Login" coleção="c1" ambiente="" opções= semScripts=false` + noRestSuffix, "Resolve []",
		`Executar "Login" locais=` + locals + ` arquivos=[]`, "Add 1", saveCookies, saveVars, `RegistrarHistorico POST "Login" id=r1`,
	}
}

func profileStepCalls(locals string) []string {
	return []string{
		"GetRequest r2", `Pedir "Perfil" coleção="c1" ambiente="" opções= semScripts=false` + noRestSuffix, "Resolve []",
		`Executar "Perfil" locais=` + locals + ` arquivos=[]`, "Add 1", saveCookies, saveVars, `RegistrarHistorico POST "Conferir" id=r2`,
	}
}

func TestRun(t *testing.T) {
	c := newScenario(nil)
	report, err := c.svc.Run(t.Context(), savedFlow(), dto.FlowRunPayload{})
	if err != nil {
		t.Fatal(err)
	}
	c.assertCalls(t, slices.Concat(loginStepCalls("map[]"), profileStepCalls("map[token:tk-123]"))...)

	if report.FlowID != "f1" || report.Name != "Entrar e ver o perfil" || report.Error != "" {
		t.Errorf("relato = %+v", report)
	}
	if !maps.Equal(report.Variables, map[string]string{"token": "tk-123"}) {
		t.Errorf("variáveis do relato = %v, quer só o token capturado", report.Variables)
	}
	if len(report.Steps) != 2 {
		t.Fatalf("%d passos no relato, quer 2", len(report.Steps))
	}
	// O passo sem apelido leva o nome da requisição; o com apelido, o dele.
	login, profile := report.Steps[0], report.Steps[1]
	if login.StepID != "p1" || login.RequestID != "r1" || login.Name != "Login" || login.Error != "" || login.Skipped {
		t.Errorf("passo do login = %+v", login)
	}
	if profile.StepID != "p2" || profile.RequestID != "r2" || profile.Name != "Conferir" || profile.Error != "" || profile.Skipped {
		t.Errorf("passo do perfil = %+v", profile)
	}
	if login.Response == nil || login.Response.Request.URL != "http://alvo.test/r1" || len(login.Captured) != 1 || login.Captured[0].Value != "tk-123" {
		t.Errorf("o passo do login saiu sem a resposta ou sem a captura: %+v", login)
	}
	if c.counter.total != 2 {
		t.Errorf("o contador ficou em %d, quer 2", c.counter.total)
	}
}

func TestPayloadReachesEveryStep(t *testing.T) {
	c := newScenario(nil)
	payload := dto.FlowRunPayload{
		EnvironmentID: "e1", Options: []byte(`{"timeoutSeconds":5}`), SkipScripts: true, SaveHistory: new(false),
		Variables: []shared.KeyValue{{Key: "pedidoId", Value: "99"}, {Key: "", Value: "sem nome"}, {Key: "desligada", Value: "vale", Enabled: false}},
	}
	report, err := c.svc.Run(t.Context(), savedFlow(), payload)
	if err != nil {
		t.Fatal(err)
	}
	const payloadSuffix = ` coleção="c1" ambiente="e1" opções={"timeoutSeconds":5} semScripts=true` + noRestSuffix
	c.assertCalls(t,
		"GetRequest r1", `Pedir "Login"`+payloadSuffix, "Resolve []",
		`Executar "Login" locais=map[desligada:vale pedidoId:99] arquivos=[]`, "Add 1", saveCookies, saveVars,
		"GetRequest r2", `Pedir "Perfil"`+payloadSuffix, "Resolve []",
		`Executar "Perfil" locais=map[desligada:vale pedidoId:99 token:tk-123] arquivos=[]`, "Add 1", saveCookies, saveVars,
	)
	// As variáveis do corpo valem como capturadas, e saem no relato com as
	// que os passos capturaram.
	if want := map[string]string{"pedidoId": "99", "desligada": "vale", "token": "tk-123"}; !maps.Equal(report.Variables, want) {
		t.Errorf("variáveis do relato = %v, quer %v", report.Variables, want)
	}
	// A coleção de cada pedido é a do fluxo, e o que é só do Enviar não vai.
	for _, p := range c.exec.inputs {
		if want := (dto.RunPayload{CollectionID: "c1", EnvironmentID: "e1", Options: payload.Options, SkipScripts: true}); !reflect.DeepEqual(p.payload, want) {
			t.Errorf("o Pedir de %q recebeu %+v\nquer %+v", p.req.Name, p.payload, want)
		}
	}

	// O histórico: ausente e ligado registram; desligado, não.
	for name, saveHist := range map[string]*bool{"ausente": nil, "ligado": new(true), "desligado": new(false)} {
		c := newScenario(nil)
		if _, err := c.svc.Run(t.Context(), savedFlow(), dto.FlowRunPayload{SaveHistory: saveHist}); err != nil {
			t.Fatal(err)
		}
		want := 2
		if name == "desligado" {
			want = 0
		}
		if len(c.exec.history) != want {
			t.Errorf("com o histórico %s, %d passos registrados; quer %d", name, len(c.exec.history), want)
		}
	}
}

func TestStepInputAndResult(t *testing.T) {
	c := newScenario(nil)
	c.repo.requests["r1"].Body = collection.Body{Mode: "binary", FileID: "arq1"}
	resp := &execution.Response{Status: 201, Body: `{"dados":{"token":"tk-9"}}`, Request: execution.ExecutedRequest{Method: "PUT", URL: "http://alvo.test/enviada"}}
	c.exec.results["r1"] = &engine.Result{
		Response: resp, Sent: 3,
		Mutations: []engine.Mutation{{Scope: engine.ScopeCollection, Key: "a", Value: "1"}, {Scope: engine.ScopeGlobals, Key: "g", Unset: true}},
	}
	f := savedFlow()
	f.Steps = f.Steps[:1]
	report, err := c.svc.Run(t.Context(), f, dto.FlowRunPayload{Variables: []shared.KeyValue{{Key: "semente", Value: "s"}}})
	if err != nil {
		t.Fatal(err)
	}
	c.assertCalls(t,
		"GetRequest r1", `Pedir "Login" coleção="c1" ambiente="" opções= semScripts=false`+noRestSuffix, "Resolve [arq1]",
		`Executar "Login" locais=map[semente:s] arquivos=[arq1]`,
		// O contador soma o que saiu de verdade — o pm.sendRequest conta junto.
		"Add 3", saveCookies, "GuardarVariaveis (o preparo do Pedir) [collection.a globals.g]",
		// O método do histórico é o da requisição enviada, e não o da salva.
		`RegistrarHistorico PUT "Login" id=r1`,
	)
	// O pedido que foi ao engine é o do preparo que o ParseInput devolveu.
	sent := c.exec.executed[0]
	if sent.Request != c.exec.prepared[0].In.Request || sent.Info.RequestID != "r1" {
		t.Errorf("o engine recebeu outro pedido que não o do preparo: %+v", sent)
	}
	if sent.Files["arq1"].Name != "arq1.bin" {
		t.Errorf("os arquivos do corpo não chegaram ao engine: %v", sent.Files)
	}
	// A resposta do engine é a que vai ao histórico e ao relato.
	if rec := c.exec.history[0]; rec.resp != resp || rec.method != "PUT" {
		t.Errorf("o histórico recebeu outra resposta: %+v", rec)
	}
	if report.Steps[0].Response != resp || report.Variables["token"] != "tk-9" {
		t.Errorf("o relato não traz a resposta do engine: %+v", report.Steps[0])
	}
}

func TestRunUntilStep(t *testing.T) {
	makeFlow := func() *domflow.Flow {
		f := savedFlow()
		f.Steps = []domflow.FlowStep{{ID: "p1", RequestID: "r1"}, {ID: "p2", RequestID: "r1"}, {ID: "p3", RequestID: "r2"}}
		return f
	}
	otherFolder := "outra-pasta"
	draft := &collection.Request{ID: "do-corpo", CollectionID: "do-corpo", FolderID: &otherFolder, Name: "Rascunho", Method: "GET", URL: "http://alvo.test/rascunho"}

	c := newScenario(nil)
	report, err := c.svc.Run(t.Context(), makeFlow(), dto.FlowRunPayload{UntilStepID: "p2", Request: draft})
	if err != nil {
		t.Fatal(err)
	}
	// Dois passos, e nada do terceiro: o primeiro com a salva, o de destino
	// com o rascunho.
	c.assertCalls(t,
		"GetRequest r1", `Pedir "Login" coleção="c1" ambiente="" opções= semScripts=false`+noRestSuffix, "Resolve []",
		`Executar "Login" locais=map[] arquivos=[]`, "Add 1", saveCookies, saveVars, `RegistrarHistorico POST "Login" id=r1`,
		"GetRequest r1", `Pedir "Rascunho" coleção="c1" ambiente="" opções= semScripts=false`+noRestSuffix, "Resolve []",
		`Executar "Rascunho" locais=map[] arquivos=[]`, "Add 1", saveCookies, saveVars, `RegistrarHistorico POST "Rascunho" id=r1`,
	)
	if len(report.Steps) != 2 || report.Steps[1].StepID != "p2" || report.Steps[1].Name != "Rascunho" {
		t.Errorf("relato = %+v, quer os dois primeiros passos", report.Steps)
	}
	// A identidade e o lugar na árvore vêm do registro salvo; o resto, do
	// rascunho. E o rascunho de quem chamou não é mexido.
	targetReq := c.exec.inputs[1].req
	if targetReq.ID != "r1" || targetReq.CollectionID != "c1" || targetReq.FolderID == nil || *targetReq.FolderID != "pasta1" {
		t.Errorf("o rascunho rodou com a identidade %q/%q/%v, quer a da salva", targetReq.ID, targetReq.CollectionID, targetReq.FolderID)
	}
	if targetReq.URL != "http://alvo.test/rascunho" || targetReq == draft {
		t.Errorf("o passo de destino não rodou uma cópia do rascunho: %+v", targetReq)
	}
	if draft.ID != "do-corpo" || draft.CollectionID != "do-corpo" || *draft.FolderID != "outra-pasta" {
		t.Errorf("o rascunho de quem chamou foi mexido: %+v", draft)
	}

	// Sem rascunho, o passo de destino roda a salva.
	c = newScenario(nil)
	if report, err = c.svc.Run(t.Context(), makeFlow(), dto.FlowRunPayload{UntilStepID: "p1"}); err != nil || len(report.Steps) != 1 {
		t.Fatalf("até o primeiro passo: %d passos, %v", len(report.Steps), err)
	}
	c.assertCalls(t, loginStepCalls("map[]")...)

	// E sem passo de destino o rascunho não vale em passo nenhum: o fluxo
	// roda inteiro, com o que está salvo.
	c = newScenario(nil)
	if report, err = c.svc.Run(t.Context(), makeFlow(), dto.FlowRunPayload{Request: draft}); err != nil || len(report.Steps) != 3 {
		t.Fatalf("sem passo de destino: %d passos, %v", len(report.Steps), err)
	}
	for _, p := range c.exec.inputs {
		if p.req.Name == "Rascunho" {
			t.Error("o rascunho rodou sem passo de destino")
		}
	}
}

func TestHistoryNameUsesStepTitle(t *testing.T) {
	c := newScenario(nil)
	c.repo.requests["sem-nome"] = &collection.Request{ID: "sem-nome", CollectionID: "c1", Method: "GET"}
	f := savedFlow()
	f.Steps = []domflow.FlowStep{{ID: "p1", RequestID: "r1", Name: "Entrar"}, {ID: "p2", RequestID: "r2"}, {ID: "p3", RequestID: "sem-nome"}}
	if _, err := c.svc.Run(i18n.WithLocale(t.Context(), i18n.En), f, dto.FlowRunPayload{}); err != nil {
		t.Fatal(err)
	}
	var names, sentNames []string
	for i, rec := range c.exec.history {
		names = append(names, rec.req.Name)
		sentNames = append(sentNames, c.exec.executed[i].Request.Name)
		if rec.req == c.exec.executed[i].Request {
			t.Errorf("o passo %d registrou no histórico a própria requisição enviada, e não uma cópia", i+1)
		}
		if rec.req.ID != c.exec.executed[i].Request.ID {
			t.Errorf("o passo %d registrou outra requisição: %q", i+1, rec.req.ID)
		}
	}
	if want := []string{"Entrar", "Perfil", "unnamed step"}; !slices.Equal(names, want) {
		t.Errorf("nomes no histórico = %q, quer %q", names, want)
	}
	if want := []string{"Login", "Perfil", ""}; !slices.Equal(sentNames, want) {
		t.Errorf("as requisições enviadas ficaram com os nomes %q, quer %q", sentNames, want)
	}
}

func TestFailingStep(t *testing.T) {
	disk := errors.New("disco cheio")
	withPreScript := &engine.Result{
		Response: &execution.Response{
			Request: execution.ExecutedRequest{Method: "POST"},
			Script:  &script.ScriptReport{PreRequestError: "x is not defined"},
		},
		Mutations: []engine.Mutation{{Scope: engine.ScopeEnvironment, Key: "e", Value: "1"}},
	}
	cases := []struct {
		name     string
		setup    func(*scenario, *domflow.Flow)
		failures map[string]error
		name1    string
		errMsg   string
		calls    []string
		hasResp  bool
	}{
		{
			// Passos guardam o id da requisição sem chave estrangeira.
			name:  "a requisição do passo foi apagada",
			setup: func(c *scenario, _ *domflow.Flow) { delete(c.repo.requests, "r1") },
			name1: "passo sem nome", errMsg: "a requisição deste passo não existe mais",
			calls: []string{"GetRequest r1"},
		},
		{
			name: "o banco falha ao buscar a requisição", failures: map[string]error{"GetRequest": disk},
			name1: "passo sem nome", errMsg: "buscar a requisição do passo: disco cheio",
			calls: []string{"GetRequest r1"},
		},
		{
			name:  "a requisição do passo é de outra coleção",
			setup: func(_ *scenario, f *domflow.Flow) { f.Steps[0].RequestID = "alheia" },
			name1: "Alheia", errMsg: "a requisição deste passo é de outra coleção",
			calls: []string{"GetRequest alheia"},
		},
		{
			name:     "o pedido é recusado",
			failures: map[string]error{"Pedir": apperr.Fail(apperr.NotFound, errors.New("buscar ambiente: não encontrado"))},
			name1:    "Login", errMsg: "buscar ambiente: não encontrado",
			calls: []string{"GetRequest r1", `Pedir "Login" coleção="c1" ambiente="" opções= semScripts=false` + noRestSuffix},
		},
		{
			name: "um arquivo do corpo sumiu", failures: map[string]error{"Resolve": shared.ErrNotFound},
			name1: "Login", errMsg: "carregar os arquivos do corpo: " + shared.ErrNotFound.Error(),
			calls: []string{"GetRequest r1", `Pedir "Login" coleção="c1" ambiente="" opções= semScripts=false` + noRestSuffix, "Resolve []"},
		},
		{
			// A execução que não saiu não conta e não grava nada.
			name: "o engine recusa", failures: map[string]error{"Executar": engine.ErrEnvironmentFromOtherCollection},
			name1: "Login", errMsg: engine.ErrEnvironmentFromOtherCollection.Error(),
			calls: []string{
				"GetRequest r1", `Pedir "Login" coleção="c1" ambiente="" opções= semScripts=false` + noRestSuffix, "Resolve []",
				`Executar "Login" locais=map[] arquivos=[]`,
			},
		},
		{
			// O pré-script que quebrou barrou o envio: nada saiu (o contador
			// soma zero), mas o que ele gravou antes de quebrar é gravado, e
			// o passo vai ao histórico com o relato do script.
			name:  "o script de pré-requisição quebra",
			setup: func(c *scenario, _ *domflow.Flow) { c.exec.results["r1"] = withPreScript },
			name1: "Login", errMsg: "o script de pré-requisição falhou: x is not defined", hasResp: true,
			calls: []string{
				"GetRequest r1", `Pedir "Login" coleção="c1" ambiente="" opções= semScripts=false` + noRestSuffix, "Resolve []",
				`Executar "Login" locais=map[] arquivos=[]`, "Add 0", saveCookies,
				"GuardarVariaveis (o preparo do Pedir) [environment.e]", `RegistrarHistorico POST "Login" id=r1`,
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sc := newScenario(c.failures)
			f := savedFlow()
			if c.setup != nil {
				c.setup(sc, f)
			}
			report, err := sc.svc.Run(t.Context(), f, dto.FlowRunPayload{})
			if err != nil {
				t.Fatalf("a falha do passo virou erro de Run: %v", err)
			}
			sc.assertCalls(t, c.calls...)
			if len(report.Steps) != 2 {
				t.Fatalf("%d passos no relato, quer 2", len(report.Steps))
			}
			step := report.Steps[0]
			if step.Name != c.name1 || step.Error != c.errMsg || (step.Response != nil) != c.hasResp {
				t.Errorf("passo = %q, erro %q, com resposta: %v\nquer   %q, erro %q, com resposta: %v",
					step.Name, step.Error, step.Response != nil, c.name1, c.errMsg, c.hasResp)
			}
			// O fluxo parou no passo que falhou: o seguinte não rodou.
			if want := fmt.Sprintf("o passo %q falhou: %s", c.name1, c.errMsg); report.Error != want || !report.Steps[1].Skipped {
				t.Errorf("relato.Error = %q (o segundo passo pulado: %v)\nquer           %q, com o segundo passo pulado", report.Error, report.Steps[1].Skipped, want)
			}
		})
	}
}

func TestStepFailureInRequestLocale(t *testing.T) {
	c := newScenario(map[string]error{"Resolve": shared.ErrNotFound})
	report, err := c.svc.Run(i18n.WithLocale(t.Context(), i18n.En), savedFlow(), dto.FlowRunPayload{})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := report.Steps[0].Error, "load the body files: "+i18n.Localize(shared.ErrNotFound, i18n.En); got != want {
		t.Errorf("erro do passo = %q, quer %q", got, want)
	}

	c = newScenario(nil)
	delete(c.repo.requests, "r1")
	report, _ = c.svc.Run(i18n.WithLocale(t.Context(), i18n.Es), savedFlow(), dto.FlowRunPayload{})
	if got, want := report.Steps[0].Error, "la solicitud de este paso ya no existe"; got != want {
		t.Errorf("erro do passo = %q, quer %q", got, want)
	}
}

func TestEngineErrorInStep(t *testing.T) {
	internal := errors.New("falha interna do engine")
	for _, cause := range []error{engine.ErrEnvironmentFromOtherCollection, engine.ErrNoRequest, internal} {
		c := newScenario(map[string]error{"Executar": cause})
		_, err := c.svc.runStep(t.Context(), savedFlow(), savedFlow().Steps[0], nil, dto.FlowRunPayload{})
		if !errors.Is(err, cause) {
			t.Errorf("%v: a causa se perdeu: %v", cause, err)
		}
		want := apperr.InvalidInput
		if cause == internal {
			want = apperr.Internal
		}
		if got := apperr.KindOf(err); got != want {
			t.Errorf("%v: tipo = %d, quer %d", cause, got, want)
		}
	}
}

func TestStepSkippedByScript(t *testing.T) {
	c := newScenario(nil)
	c.exec.results["r2"] = &engine.Result{
		Response: &execution.Response{Request: execution.ExecutedRequest{Method: "GET"}, Script: &script.ScriptReport{}},
		Skipped:  true,
	}
	f := savedFlow()
	f.Steps = []domflow.FlowStep{{ID: "p2", RequestID: "r2"}, {ID: "p1", RequestID: "r1"}}
	report, err := c.svc.Run(t.Context(), f, dto.FlowRunPayload{})
	if err != nil {
		t.Fatal(err)
	}
	if skipped := report.Steps[0]; !skipped.Skipped || skipped.Error != "" || skipped.Response == nil {
		t.Errorf("passo pulado = %+v, quer pulado, sem erro e com a resposta", skipped)
	}
	if report.Error != "" || report.Steps[1].Skipped {
		t.Errorf("o fluxo parou depois do passo pulado: %q", report.Error)
	}
	c.assertCalls(t,
		"GetRequest r2", `Pedir "Perfil" coleção="c1" ambiente="" opções= semScripts=false`+noRestSuffix, "Resolve []",
		`Executar "Perfil" locais=map[] arquivos=[]`, "Add 0", saveCookies, saveVars, `RegistrarHistorico GET "Perfil" id=r2`,
		"GetRequest r1", `Pedir "Login" coleção="c1" ambiente="" opções= semScripts=false`+noRestSuffix, "Resolve []",
		`Executar "Login" locais=map[] arquivos=[]`, "Add 1", saveCookies, saveVars, `RegistrarHistorico POST "Login" id=r1`,
	)
}

func TestRepositoryErrors(t *testing.T) {
	disk := errors.New("disco cheio")
	cases := []struct {
		name   string
		method string
		ctxMsg string
		call   func(context.Context, *Service) error
		calls  []string
	}{
		{
			"List", "ListFlows", "listar fluxos",
			func(ctx context.Context, s *Service) error { _, err := s.List(ctx, "c1"); return err },
			[]string{"ListFlows c1"},
		},
		{
			// A coleção que não existe é o não encontrado da gravação.
			"Create", "CreateFlow", "criar fluxo",
			func(ctx context.Context, s *Service) error {
				_, err := s.Create(ctx, "c1", domflow.Flow{Name: "Caminho"})
				return err
			},
			[]string{`CreateFlow c1 "Caminho"`},
		},
		{
			"Get", "GetFlow", "buscar fluxo",
			func(ctx context.Context, s *Service) error { _, err := s.Get(ctx, "f1"); return err },
			[]string{"GetFlow f1"},
		},
		{
			// O fluxo apagado entre a busca do handler e a gravação é o não
			// encontrado da gravação, com o contexto dela.
			"Update", "UpdateFlow", "atualizar fluxo",
			func(ctx context.Context, s *Service) error {
				_, err := s.Update(ctx, savedFlow(), domflow.Flow{}, nil)
				return err
			},
			[]string{"GetRequest r1", "GetRequest r2", "UpdateFlow f1"},
		},
		{
			"Delete", "DeleteFlow", "remover fluxo",
			func(ctx context.Context, s *Service) error { return s.Delete(ctx, "f1") },
			[]string{"DeleteFlow f1"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sc := newScenario(map[string]error{c.method: shared.ErrNotFound})
			assertFailure(t, c.call(t.Context(), sc.svc), apperr.NotFound, c.ctxMsg+": não encontrado")
			sc.assertCalls(t, c.calls...)

			sc = newScenario(map[string]error{c.method: disk})
			err := c.call(t.Context(), sc.svc)
			assertFailure(t, err, apperr.Internal, c.ctxMsg+": disco cheio")
			if !errors.Is(err, disk) {
				t.Errorf("a causa se perdeu: %v", err)
			}
		})
	}
}

func TestRepeatedVariableUsesLastValue(t *testing.T) {
	c := newScenario(nil)
	f := savedFlow()
	f.Steps = f.Steps[1:] // só o passo do perfil, que não captura nada
	report, err := c.svc.Run(t.Context(), f, dto.FlowRunPayload{Variables: []shared.KeyValue{
		{Key: "id", Value: "primeiro"}, {Key: "outra", Value: "o"}, {Key: "id", Value: "segundo"}, {Key: "id", Value: "último"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"id": "último", "outra": "o"}
	if locals := c.exec.executed[0].Locals; !maps.Equal(locals, want) || !maps.Equal(report.Variables, want) {
		t.Errorf("o passo rodou com %v e o relato traz %v; quer %v nos dois", locals, report.Variables, want)
	}
}

func TestDraftDoesNotRescueDeletedStepRequest(t *testing.T) {
	draft := &collection.Request{Name: "Rascunho", Method: "GET", URL: "http://alvo.test/rascunho"}
	cases := []struct {
		name     string
		failures map[string]error
		setup    func(*scenario)
		errMsg   string
	}{
		{
			name:   "a requisição do passo foi apagada",
			setup:  func(c *scenario) { delete(c.repo.requests, "r1") },
			errMsg: "a requisição deste passo não existe mais",
		},
		{
			name:     "o banco falha ao buscar a requisição",
			failures: map[string]error{"GetRequest": errors.New("disco cheio")},
			errMsg:   "buscar a requisição do passo: disco cheio",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sc := newScenario(c.failures)
			if c.setup != nil {
				c.setup(sc)
			}
			report, err := sc.svc.Run(t.Context(), savedFlow(), dto.FlowRunPayload{UntilStepID: "p1", Request: draft})
			if err != nil {
				t.Fatalf("a falha do passo virou erro de Run: %v", err)
			}
			// A busca, e mais nada: o rascunho não chegou a ser pedido.
			sc.assertCalls(t, "GetRequest r1")
			if len(report.Steps) != 1 || report.Steps[0].Error != c.errMsg || report.Steps[0].Response != nil {
				t.Errorf("relato = %+v; quer um passo só, com o erro %q e sem resposta", report.Steps, c.errMsg)
			}
		})
	}
}
