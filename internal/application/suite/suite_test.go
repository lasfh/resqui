package suite

import (
	"context"
	"errors"
	"fmt"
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
	"github.com/lasfh/resqui/internal/application/suiteengine"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/shared"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

type callLog struct {
	failures map[string]error
	calls    []string
	contexts []context.Context
}

func (d *callLog) record(ctx context.Context, format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	d.calls = append(d.calls, call)
	d.contexts = append(d.contexts, ctx)
	method, _, _ := strings.Cut(call, " ")
	return d.failures[method]
}

type fakeRepo struct {
	*callLog
	col      *collection.Collection
	env      *environment.Environment
	folder   *collection.Folder
	globals  environment.Globals
	folders  []*collection.Folder
	requests []*collection.Request
	cookies  []execution.JarCookie
}

func (r *fakeRepo) GetCollection(ctx context.Context, id string) (*collection.Collection, error) {
	if err := r.record(ctx, "GetCollection %s", id); err != nil {
		return nil, err
	}
	return r.col, nil
}

func (r *fakeRepo) GetEnvironment(ctx context.Context, id string) (*environment.Environment, error) {
	if err := r.record(ctx, "GetEnvironment %s", id); err != nil {
		return nil, err
	}
	return r.env, nil
}

func (r *fakeRepo) GetFolder(ctx context.Context, id string) (*collection.Folder, error) {
	if err := r.record(ctx, "GetFolder %s", id); err != nil {
		return nil, err
	}
	return r.folder, nil
}

func (r *fakeRepo) GetGlobals(ctx context.Context) (environment.Globals, error) {
	if err := r.record(ctx, "GetGlobals"); err != nil {
		return environment.Globals{}, err
	}
	return r.globals, nil
}

func (r *fakeRepo) ListFolders(ctx context.Context, collectionID string) ([]*collection.Folder, error) {
	if err := r.record(ctx, "ListFolders %s", collectionID); err != nil {
		return nil, err
	}
	return r.folders, nil
}

func (r *fakeRepo) ListRequests(ctx context.Context, collectionID string) ([]*collection.Request, error) {
	if err := r.record(ctx, "ListRequests %s", collectionID); err != nil {
		return nil, err
	}
	return r.requests, nil
}

func (r *fakeRepo) ListJarCookies(ctx context.Context, collectionID string) ([]execution.JarCookie, error) {
	if err := r.record(ctx, "ListJarCookies %s", collectionID); err != nil {
		return nil, err
	}
	return r.cookies, nil
}

type fakeRunExecutor struct {
	*callLog
	results   map[string]*engine.Result
	executed  []engine.Input
	cookies   *run.PreparedRun
	variables *run.PreparedRun
	mutations []engine.Mutation
	history   []recordedHistory
	onExecute func(in engine.Input)
}

type recordedHistory struct {
	req    *collection.Request
	resp   *execution.Response
	method string
}

func (e *fakeRunExecutor) Execute(ctx context.Context, in engine.Input) (*engine.Result, error) {
	e.executed = append(e.executed, in)
	if e.onExecute != nil {
		e.onExecute(in)
	}
	if err := e.record(ctx, "Executar %q iteração=%d prazo=%d", in.Request.Name, in.Info.Iteration, in.Options.TimeoutSeconds); err != nil {
		return nil, err
	}
	if res, ok := e.results[in.Request.ID]; ok {
		return res, nil
	}
	return &engine.Result{
		Response:    &execution.Response{Status: 200, Body: "ok", Request: execution.ExecutedRequest{Method: "GET", URL: "http://alvo.test/" + in.Request.ID}},
		RequestSent: true, Sent: 1,
	}, nil
}

func describePrep(p *run.PreparedRun) string {
	col, env := "nenhuma", "nenhum"
	if p.Collection != nil {
		col = p.Collection.ID
	}
	if p.Environment != nil {
		env = p.Environment.ID
	}
	return fmt.Sprintf("coleção=%s ambiente=%s jar=%t", col, env, p.Jar != nil)
}

func (e *fakeRunExecutor) SaveCookies(ctx context.Context, p *run.PreparedRun) {
	e.cookies = p
	_ = e.record(ctx, "GuardarCookies %s", describePrep(p))
}

func (e *fakeRunExecutor) SaveVariables(ctx context.Context, p *run.PreparedRun, mutations []engine.Mutation) {
	e.variables, e.mutations = p, mutations
	keys := make([]string, len(mutations))
	for i, m := range mutations {
		keys[i] = m.Scope + "." + m.Key
	}
	_ = e.record(ctx, "GuardarVariaveis %s %v", describePrep(p), keys)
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

type fakeObserver struct{ events []suiteengine.Event }

func (o *fakeObserver) Observe(e suiteengine.Event) { o.events = append(o.events, e) }

func (o *fakeObserver) eventTypes() []string {
	out := make([]string, len(o.events))
	for i, e := range o.events {
		out[i] = e.Type
	}
	return out
}

type scenario struct {
	*callLog
	repo    *fakeRepo
	exec    *fakeRunExecutor
	counter *fakeCounter
	slots   chan struct{}
	obs     *fakeObserver
	svc     *Service
}

func newScenario(failures map[string]error) *scenario {
	d := &callLog{failures: failures}
	folderID := "p1"
	c := &scenario{
		callLog: d,
		repo: &fakeRepo{
			callLog: d,
			col:     &collection.Collection{ID: "c1", Name: "Loja", Options: collection.DefaultRunOptions()},
			env:     &environment.Environment{ID: "e1", CollectionID: "c1", Name: "dev"},
			folder:  &collection.Folder{ID: "p1", CollectionID: "c1", Name: "v1", Position: 1},
			globals: environment.Globals{Variables: []shared.KeyValue{{Key: "g", Value: "1", Enabled: true}}},
			folders: []*collection.Folder{{ID: "p1", CollectionID: "c1", Name: "v1", Position: 1}},
			requests: []*collection.Request{
				// Fora de ordem de propósito: quem ordena é a árvore.
				{ID: "rb", CollectionID: "c1", Name: "b", Method: "GET", URL: "http://alvo.test/b", Position: 2},
				{ID: "ra", CollectionID: "c1", FolderID: &folderID, Name: "a", Method: "GET", URL: "http://alvo.test/a", Position: 1},
			},
		},
		exec:    &fakeRunExecutor{callLog: d, results: map[string]*engine.Result{}},
		counter: &fakeCounter{callLog: d},
		slots:   make(chan struct{}, MaxConcurrentRuns),
		obs:     &fakeObserver{},
	}
	c.svc = NewService(c.repo, c.exec, fakeFiles{d}, c.counter, c.slots)
	return c
}

func (c *scenario) run(t *testing.T, payload dto.SuiteRunPayload) error {
	t.Helper()
	return c.svc.Run(t.Context(), "c1", payload, c.obs)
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

func makeData(format, content string) *struct {
	Format  string `json:"format"`
	Content string `json:"content"`
} {
	return &struct {
		Format  string `json:"format"`
		Content string `json:"content"`
	}{format, content}
}

var (
	initialReads = []string{"GetCollection c1", "GetGlobals", "ListFolders c1", "ListRequests c1", "Resolve []", "Resolve []"}
	runCalls     = []string{
		`Executar "a" iteração=0 prazo=30`, "Add 1", `RegistrarHistorico GET "a" id=ra`,
		`Executar "b" iteração=0 prazo=30`, "Add 1", `RegistrarHistorico GET "b" id=rb`,
	}
	noJar = "GuardarCookies coleção=c1 ambiente=nenhum jar=false"
)

func TestRun(t *testing.T) {
	c := newScenario(nil)
	// Enquanto a rodada anda, ela ocupa uma vaga.
	occupied := -1
	c.exec.onExecute = func(engine.Input) { occupied = len(c.slots) }

	if err := c.run(t, dto.SuiteRunPayload{}); err != nil {
		t.Fatal(err)
	}
	c.assertCalls(t, slices.Concat(initialReads, runCalls, []string{noJar})...)
	if want := []string{"start", "iteration", "progress", "request", "progress", "request", "done"}; !slices.Equal(c.obs.eventTypes(), want) {
		t.Errorf("eventos = %q, quer %q", c.obs.eventTypes(), want)
	}
	if occupied != 1 || len(c.slots) != 0 {
		t.Errorf("vagas ocupadas: %d durante a rodada e %d depois; quer 1 e 0", occupied, len(c.slots))
	}
	if c.counter.total != 2 {
		t.Errorf("o contador ficou em %d, quer 2", c.counter.total)
	}
	// O plano do começo é o da árvore, e o fim chega sem erro.
	start, done := c.obs.events[0], c.obs.events[len(c.obs.events)-1]
	if start.Collection.ID != "c1" || len(start.Plan) != 2 || start.Plan[0].Name != "a" || start.Plan[1].Name != "b" {
		t.Errorf("start = %+v", start)
	}
	if done.Aborted || done.Error != "" || done.Summary == nil || done.Summary.Requests.Total != 2 {
		t.Errorf("done = %+v", done)
	}
	// O que vai ao histórico é a requisição do plano e a resposta do engine,
	// com o método da requisição enviada.
	if rec := c.exec.history[0]; rec.req != c.repo.requests[1] || rec.resp.Request.URL != "http://alvo.test/ra" || rec.method != "GET" {
		t.Errorf("histórico da primeira requisição = %+v", rec)
	}
}

func TestValidatePayload(t *testing.T) {
	cases := []struct {
		name    string
		payload dto.SuiteRunPayload
		want    string // a recusa; vazia é o corpo que serve
	}{
		{"corpo vazio", dto.SuiteRunPayload{}, ""},
		{"uma iteração", dto.SuiteRunPayload{Iterations: new(1)}, ""},
		{"cem mil iterações", dto.SuiteRunPayload{Iterations: new(100_000)}, ""},
		{"nenhuma iteração", dto.SuiteRunPayload{Iterations: new(0)}, "iterations vai de 1 a 100000"},
		{"iterações negativas", dto.SuiteRunPayload{Iterations: new(-1)}, "iterations vai de 1 a 100000"},
		{"iterações demais", dto.SuiteRunPayload{Iterations: new(100_001)}, "iterations vai de 1 a 100000"},
		{"sem atraso", dto.SuiteRunPayload{DelayMS: 0}, ""},
		{"dez minutos de atraso", dto.SuiteRunPayload{DelayMS: 600_000}, ""},
		{"atraso negativo", dto.SuiteRunPayload{DelayMS: -1}, "delayMs vai de 0 a 600000"},
		{"atraso demais", dto.SuiteRunPayload{DelayMS: 600_001}, "delayMs vai de 0 a 600000"},
		{"dados em CSV", dto.SuiteRunPayload{Data: makeData("csv", "id\n1\n")}, ""},
		{"dados em JSON", dto.SuiteRunPayload{Data: makeData("json", "[]")}, ""},
		{"dados sem formato", dto.SuiteRunPayload{Data: makeData("", "id\n1\n")}, ""},
		{"dados em XML", dto.SuiteRunPayload{Data: makeData("xml", "<a/>")}, `o formato do arquivo de dados é "csv" ou "json"`},
		{"formato em maiúsculas", dto.SuiteRunPayload{Data: makeData("CSV", "id\n1\n")}, `o formato do arquivo de dados é "csv" ou "json"`},
		// As iterações são conferidas antes do atraso, e o atraso, antes dos
		// dados.
		{"tudo fora", dto.SuiteRunPayload{Iterations: new(0), DelayMS: -1, Data: makeData("xml", "")}, "iterations vai de 1 a 100000"},
		{"atraso e dados fora", dto.SuiteRunPayload{DelayMS: -1, Data: makeData("xml", "")}, "delayMs vai de 0 a 600000"},
	}
	for _, c := range cases {
		err := validatePayload(c.payload)
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: recusado com %v", c.name, err)
		case c.want != "" && (err == nil || err.Error() != c.want):
			t.Errorf("%s: erro = %v, quer %q", c.name, err, c.want)
		}
	}
	// Os tetos são os de sempre: as linhas de um arquivo de dados, e dez
	// minutos.
	if maxIterations != 100_000 || maxDelayMS != 600_000 || MaxConcurrentRuns != 4 {
		t.Errorf("tetos = %d iterações, %d ms e %d rodadas; quer 100000, 600000 e 4", maxIterations, maxDelayMS, MaxConcurrentRuns)
	}
}

func TestRunRejectsInOrder(t *testing.T) {
	disk := errors.New("disco cheio")
	otherCol := "c2"
	cases := []struct {
		name     string
		payload  dto.SuiteRunPayload
		setup    func(*scenario)
		failures map[string]error
		kind     apperr.Kind
		msg      string
		calls    []string // o que os colaboradores receberam até a recusa
	}{
		{
			// O corpo é conferido antes de tudo: nem a coleção é lida.
			name: "iterações fora da faixa", payload: dto.SuiteRunPayload{Iterations: new(0), EnvironmentID: "e1"},
			kind: apperr.InvalidInput, msg: "iterations vai de 1 a 100000",
		},
		{
			name: "a coleção não existe", failures: map[string]error{"GetCollection": shared.ErrNotFound},
			kind: apperr.NotFound, msg: "buscar coleção: não encontrado",
			calls: []string{"GetCollection c1"},
		},
		{
			// A coleção vem antes do ambiente e da pasta.
			name: "a coleção não existe, nem o ambiente, nem a pasta", payload: dto.SuiteRunPayload{EnvironmentID: "e9", FolderID: "p9"},
			failures: map[string]error{"GetCollection": shared.ErrNotFound, "GetEnvironment": shared.ErrNotFound, "GetFolder": shared.ErrNotFound},
			kind:     apperr.NotFound, msg: "buscar coleção: não encontrado",
			calls: []string{"GetCollection c1"},
		},
		{
			name: "o ambiente não existe", payload: dto.SuiteRunPayload{EnvironmentID: "e9", FolderID: "p9"},
			failures: map[string]error{"GetEnvironment": shared.ErrNotFound, "GetFolder": shared.ErrNotFound},
			kind:     apperr.NotFound, msg: "buscar ambiente: não encontrado",
			calls: []string{"GetCollection c1", "GetEnvironment e9"},
		},
		{
			name: "o ambiente é de outra coleção", payload: dto.SuiteRunPayload{EnvironmentID: "e1", FolderID: "p9"},
			setup:    func(c *scenario) { c.repo.env.CollectionID = otherCol },
			failures: map[string]error{"GetFolder": shared.ErrNotFound},
			kind:     apperr.InvalidInput, msg: "o ambiente informado é de outra coleção",
			calls: []string{"GetCollection c1", "GetEnvironment e1"},
		},
		{
			name: "a pasta não existe", payload: dto.SuiteRunPayload{EnvironmentID: "e1", FolderID: "p9", Data: makeData("json", "{}")},
			failures: map[string]error{"GetFolder": shared.ErrNotFound},
			kind:     apperr.NotFound, msg: "buscar pasta: não encontrado",
			calls: []string{"GetCollection c1", "GetEnvironment e1", "GetFolder p9"},
		},
		{
			name: "a pasta é de outra coleção", payload: dto.SuiteRunPayload{FolderID: "p1", Data: makeData("json", "{}")},
			setup: func(c *scenario) { c.repo.folder.CollectionID = otherCol },
			kind:  apperr.InvalidInput, msg: "a pasta informada é de outra coleção",
			calls: []string{"GetCollection c1", "GetFolder p1"},
		},
		{
			// Os dados são conferidos antes de as globais e as listas serem
			// lidas.
			name: "os dados não são uma lista", payload: dto.SuiteRunPayload{Data: makeData("json", `{"a":1}`)},
			failures: map[string]error{"GetGlobals": disk},
			kind:     apperr.InvalidInput, msg: "arquivo de dados: o arquivo de dados precisa ser uma lista de objetos",
			calls: []string{"GetCollection c1"},
		},
		{
			// A mensagem do arquivo grande demais já começa por "arquivo de
			// dados", e sai como veio.
			name: "os dados não cabem", payload: dto.SuiteRunPayload{Data: makeData("csv", "a\n"+strings.Repeat("1\n", suiteengine.MaxDataRows+1))},
			kind: apperr.InvalidInput, msg: "arquivo de dados grande demais: passa de 100000 linhas, o máximo de iterações de uma rodada",
			calls: []string{"GetCollection c1"},
		},
		{
			name: "o banco falha ao ler as globais", failures: map[string]error{"GetGlobals": disk, "ListFolders": disk},
			kind: apperr.Internal, msg: "buscar variáveis globais: disco cheio",
			calls: []string{"GetCollection c1", "GetGlobals"},
		},
		{
			name: "o banco falha ao listar as pastas", failures: map[string]error{"ListFolders": disk, "ListRequests": disk},
			kind: apperr.Internal, msg: "listar pastas: disco cheio",
			calls: []string{"GetCollection c1", "GetGlobals", "ListFolders c1"},
		},
		{
			name: "o banco falha ao listar as requisições", payload: dto.SuiteRunPayload{RequestIDs: []string{"nao-existe"}},
			failures: map[string]error{"ListRequests": disk},
			kind:     apperr.Internal, msg: "listar requisições: disco cheio",
			calls: []string{"GetCollection c1", "GetGlobals", "ListFolders c1", "ListRequests c1"},
		},
		{
			// A seleção que nomeia o que não está na coleção é entrada que
			// não serve, com a mensagem da suite.
			name: "a seleção cita o que não existe", payload: dto.SuiteRunPayload{RequestIDs: []string{"nao-existe"}},
			failures: map[string]error{"Resolve": disk},
			kind:     apperr.InvalidInput, msg: `requisição fora da rodada: "nao-existe"`,
			calls: []string{"GetCollection c1", "GetGlobals", "ListFolders c1", "ListRequests c1"},
		},
		{
			name:     "a coleção não tem requisições",
			setup:    func(c *scenario) { c.repo.requests = nil },
			failures: map[string]error{"Resolve": disk},
			kind:     apperr.InvalidInput, msg: "não há requisições para rodar nesta seleção",
			calls: []string{"GetCollection c1", "GetGlobals", "ListFolders c1", "ListRequests c1"},
		},
		{
			// O arquivo que sumiu é do corpo de uma requisição, e a mensagem
			// diz de qual.
			name: "um arquivo do corpo sumiu", failures: map[string]error{"Resolve": shared.ErrNotFound, "ListJarCookies": disk},
			setup: func(c *scenario) { c.repo.col.Options.CookieJar = true },
			kind:  apperr.NotFound, msg: `carregar os arquivos do corpo de "a": não encontrado`,
			calls: []string{"GetCollection c1", "GetGlobals", "ListFolders c1", "ListRequests c1", "Resolve []"},
		},
		{
			name: "o banco falha ao carregar um arquivo do corpo", failures: map[string]error{"Resolve": disk},
			kind: apperr.Internal, msg: `carregar os arquivos do corpo de "a": disco cheio`,
			calls: []string{"GetCollection c1", "GetGlobals", "ListFolders c1", "ListRequests c1", "Resolve []"},
		},
		{
			name: "o banco falha ao carregar os cookies", failures: map[string]error{"ListJarCookies": disk},
			setup: func(c *scenario) { c.repo.col.Options.CookieJar = true },
			kind:  apperr.Internal, msg: "carregar os cookies guardados: disco cheio",
			calls: slices.Concat(initialReads, []string{"ListJarCookies c1"}),
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sc := newScenario(c.failures)
			if c.setup != nil {
				c.setup(sc)
			}
			assertFailure(t, sc.run(t, c.payload), c.kind, c.msg)
			sc.assertCalls(t, c.calls...)
			if len(sc.obs.events) != 0 {
				t.Errorf("a rodada recusada transmitiu %q", sc.obs.eventTypes())
			}
			if len(sc.slots) != 0 {
				t.Errorf("a rodada recusada ficou com %d vaga(s)", len(sc.slots))
			}
		})
	}
}

func TestRunLimitsConcurrency(t *testing.T) {
	c := newScenario(map[string]error{"GetCollection": shared.ErrNotFound})
	for range MaxConcurrentRuns {
		c.slots <- struct{}{}
	}
	assertFailure(t, c.run(t, dto.SuiteRunPayload{}), apperr.TooManyRequests, "já há 4 rodadas em andamento; espere uma terminar")
	c.assertCalls(t)
	if len(c.slots) != MaxConcurrentRuns {
		t.Errorf("a rodada recusada mexeu nas vagas: %d ocupadas, quer %d", len(c.slots), MaxConcurrentRuns)
	}
	// O corpo é conferido antes da vaga.
	assertFailure(t, c.run(t, dto.SuiteRunPayload{DelayMS: -1}), apperr.InvalidInput, "delayMs vai de 0 a 600000")

	// Com uma vaga livre a rodada passa da vaga — e a devolve, mesmo recusada
	// logo depois.
	<-c.slots
	assertFailure(t, c.run(t, dto.SuiteRunPayload{}), apperr.NotFound, "buscar coleção: não encontrado")
	if len(c.slots) != MaxConcurrentRuns-1 {
		t.Errorf("depois da rodada, %d vagas ocupadas; quer %d", len(c.slots), MaxConcurrentRuns-1)
	}
}

func TestPayloadReachesRunConfig(t *testing.T) {
	c := newScenario(nil)
	payload := dto.SuiteRunPayload{
		FolderID: "p1", RequestIDs: []string{"ra"}, EnvironmentID: "e1", Iterations: new(3), DelayMS: 250,
		Data:        makeData("csv", "id\nx1\nx2\n"),
		StopOnError: true, StopOnFailure: true, PersistVariables: true, SaveResponses: true, SkipScripts: true,
	}
	cfg, state, err := c.svc.buildRunConfig(t.Context(), "c1", payload)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Collection != c.repo.col || cfg.Environment != c.repo.env {
		t.Errorf("a coleção ou o ambiente da rodada não são os lidos: %+v, %+v", cfg.Collection, cfg.Environment)
	}
	if !slices.Equal(cfg.Folders, []string{"p1"}) || !slices.Equal(cfg.RequestIDs, []string{"ra"}) {
		t.Errorf("recorte = pastas %v e requisições %v; quer [p1] e [ra]", cfg.Folders, cfg.RequestIDs)
	}
	if cfg.Iterations != 3 || cfg.Delay != 250*time.Millisecond {
		t.Errorf("iterações = %d, atraso = %v; quer 3 e 250ms", cfg.Iterations, cfg.Delay)
	}
	if want := []map[string]any{{"id": "x1"}, {"id": "x2"}}; !reflect.DeepEqual(cfg.Data, want) {
		t.Errorf("dados = %v, quer %v", cfg.Data, want)
	}
	if !cfg.StopOnError || !cfg.StopOnFailure || !cfg.KeepVariables || !cfg.FullResponses {
		t.Errorf("as marcas não chegaram todas: parar no erro %v, parar na falha %v, manter variáveis %v, respostas inteiras %v",
			cfg.StopOnError, cfg.StopOnFailure, cfg.KeepVariables, cfg.FullResponses)
	}
	if want := (engine.Policy{SkipScripts: true}); cfg.Policy != want {
		t.Errorf("política = %+v, quer %+v", cfg.Policy, want)
	}
	if !reflect.DeepEqual(cfg.Globals, c.repo.globals.Variables) {
		t.Errorf("globais = %+v", cfg.Globals)
	}
	// A coleção não guarda cookies: nenhum jar, e a rodada também não cria um.
	if cfg.Jar != nil || state.jar != nil || !cfg.DisableCookies {
		t.Errorf("cookies: jar %v, guardado %v, desligados %v; quer nenhum e desligados", cfg.Jar, state.jar, cfg.DisableCookies)
	}
	// O que o corpo não tem não é inventado.
	if cfg.MaxExecutions != 0 || cfg.Override != nil || cfg.Locals != nil {
		t.Errorf("a rodada ganhou o que o corpo não pediu: teto %d, sobreposição %v, locais %v", cfg.MaxExecutions, cfg.Override != nil, cfg.Locals)
	}

	// E cada marca chega sozinha: nenhuma está ligada a outra.
	flags := map[string]struct {
		payload dto.SuiteRunPayload
		read    func(suiteengine.Config) bool
	}{
		"stopOnError":      {dto.SuiteRunPayload{StopOnError: true}, func(c suiteengine.Config) bool { return c.StopOnError }},
		"stopOnFailure":    {dto.SuiteRunPayload{StopOnFailure: true}, func(c suiteengine.Config) bool { return c.StopOnFailure }},
		"persistVariables": {dto.SuiteRunPayload{PersistVariables: true}, func(c suiteengine.Config) bool { return c.KeepVariables }},
		"saveResponses":    {dto.SuiteRunPayload{SaveResponses: true}, func(c suiteengine.Config) bool { return c.FullResponses }},
		"skipScripts":      {dto.SuiteRunPayload{SkipScripts: true}, func(c suiteengine.Config) bool { return c.Policy.SkipScripts }},
	}
	for name, f := range flags {
		cfg, _, err := newScenario(nil).svc.buildRunConfig(t.Context(), "c1", f.payload)
		if err != nil {
			t.Fatal(err)
		}
		enabled := 0
		for _, other := range flags {
			if other.read(cfg) {
				enabled++
			}
		}
		if !f.read(cfg) || enabled != 1 {
			t.Errorf("%s: chegou %v, com %d marca(s) ligada(s) ao todo; quer só ela", name, f.read(cfg), enabled)
		}
	}

	// O formato dos dados é o que o corpo diz, e não o que o conteúdo parece:
	// uma lista em JSON mandada como CSV é lida como CSV — uma linha de
	// cabeçalho, e nenhuma de dados.
	cfg, _, err = newScenario(nil).svc.buildRunConfig(t.Context(), "c1", dto.SuiteRunPayload{Data: makeData("csv", `[{"id":"j1"}]`)})
	if err != nil || len(cfg.Data) != 0 {
		t.Errorf("a lista em JSON mandada como CSV deu %v (%v), quer nenhuma linha", cfg.Data, err)
	}
	cfg, _, err = newScenario(nil).svc.buildRunConfig(t.Context(), "c1", dto.SuiteRunPayload{Data: makeData("", `[{"id":"j1"}]`)})
	if want := []map[string]any{{"id": "j1"}}; err != nil || !reflect.DeepEqual(cfg.Data, want) {
		t.Errorf("a lista em JSON sem formato deu %v (%v), quer %v", cfg.Data, err, want)
	}

	// Sem nada no corpo: uma iteração por linha de dados (zero aqui é "a
	// suite decide"), sem atraso, sem recorte e sem ambiente.
	cfg, _, err = newScenario(nil).svc.buildRunConfig(t.Context(), "c1", dto.SuiteRunPayload{})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Iterations != 0 || cfg.Delay != 0 || cfg.Folders != nil || cfg.RequestIDs != nil || cfg.Environment != nil || cfg.Data != nil || cfg.Policy != (engine.Policy{}) {
		t.Errorf("a rodada do corpo vazio saiu com configuração: %+v", cfg)
	}
}

func TestRunHonorsPayloadOptions(t *testing.T) {
	c := newScenario(nil)
	mutations := []engine.Mutation{{Scope: engine.ScopeCollection, Key: "n", Value: "1"}}
	c.exec.results["ra"] = &engine.Result{
		Response:    &execution.Response{Status: 200, Body: "inteira", Request: execution.ExecutedRequest{Method: "POST", URL: "http://alvo.test/a"}},
		RequestSent: true, Sent: 1, Mutations: mutations,
	}
	payload := dto.SuiteRunPayload{
		RequestIDs: []string{"ra"}, EnvironmentID: "e1", Data: makeData("csv", "id\nx1\nx2\n"),
		PersistVariables: true, SaveResponses: true, SkipScripts: true,
	}
	if err := c.run(t, payload); err != nil {
		t.Fatal(err)
	}
	// Duas linhas de dados, duas iterações, só da requisição escolhida.
	c.assertCalls(t,
		"GetCollection c1", "GetEnvironment e1", "GetGlobals", "ListFolders c1", "ListRequests c1", "Resolve []",
		`Executar "a" iteração=0 prazo=30`, "Add 1", `RegistrarHistorico POST "a" id=ra`,
		`Executar "a" iteração=1 prazo=30`, "Add 1", `RegistrarHistorico POST "a" id=ra`,
		"GuardarCookies coleção=c1 ambiente=nenhum jar=false",
		// As mutações das duas iterações, na ordem.
		"GuardarVariaveis coleção=c1 ambiente=e1 jar=false [collection.n collection.n]",
	)
	for i, in := range c.exec.executed {
		if in.Context.Environment != c.repo.env || in.Context.Collection != c.repo.col || !in.Policy.SkipScripts || in.Policy.NoGlobals {
			t.Errorf("a iteração %d foi ao engine sem o ambiente, a coleção ou o \"sem scripts\": %+v", i, in.Policy)
		}
		if want := fmt.Sprintf("x%d", i+1); in.Data["id"] != want {
			t.Errorf("a iteração %d foi com a linha %v, quer id=%s", i, in.Data, want)
		}
		if !reflect.DeepEqual(in.Context.Globals, c.repo.globals.Variables) {
			t.Errorf("a iteração %d foi sem as globais: %+v", i, in.Context.Globals)
		}
	}
	// A resposta inteira viaja em cada evento request.
	for _, e := range c.obs.events {
		if e.Type == suiteengine.EventRequest && (e.Full == nil || e.Full.Body != "inteira") {
			t.Errorf("o evento request saiu sem a resposta inteira: %+v", e.Full)
		}
	}
	// O que se grava no fim é da coleção e do ambiente da rodada.
	if c.exec.variables.Collection != c.repo.col || c.exec.variables.Environment != c.repo.env || c.exec.cookies.Collection != c.repo.col {
		t.Errorf("as gravações do fim receberam outra coleção ou outro ambiente")
	}

	// Sem persistVariables as variáveis não são gravadas, e sem saveResponses
	// a resposta inteira não viaja.
	c = newScenario(nil)
	c.exec.results["ra"] = &engine.Result{
		Response: &execution.Response{Status: 200, Request: execution.ExecutedRequest{Method: "GET"}}, RequestSent: true, Sent: 1, Mutations: mutations,
	}
	if err := c.run(t, dto.SuiteRunPayload{}); err != nil {
		t.Fatal(err)
	}
	if c.exec.variables != nil {
		t.Error("as variáveis foram gravadas sem persistVariables")
	}
	for _, e := range c.obs.events {
		if e.Full != nil {
			t.Error("a resposta inteira viajou sem saveResponses")
		}
	}
}

func TestUntrustedCollectionSkipsScriptsAndGlobals(t *testing.T) {
	for _, skipScripts := range []bool{false, true} {
		c := newScenario(nil)
		c.repo.col.Origin = collection.OriginMCP
		if err := c.run(t, dto.SuiteRunPayload{SkipScripts: skipScripts}); err != nil {
			t.Fatal(err)
		}
		c.assertCalls(t, slices.Concat(
			[]string{"GetCollection c1", "ListFolders c1", "ListRequests c1", "Resolve []", "Resolve []"}, runCalls, []string{noJar})...)
		for _, in := range c.exec.executed {
			// CancelTests é da própria rodada, que a liga sempre.
			if want := (engine.Policy{SkipScripts: true, NoGlobals: true, CancelTests: true}); in.Policy != want {
				t.Errorf("skipScripts=%v no corpo: política = %+v, quer %+v", skipScripts, in.Policy, want)
			}
			if in.Context.Globals != nil {
				t.Errorf("as globais chegaram à coleção não confiável: %+v", in.Context.Globals)
			}
		}
	}

	// Na confiável, o "sem scripts" é o do corpo, e as globais chegam.
	c := newScenario(nil)
	if err := c.run(t, dto.SuiteRunPayload{}); err != nil {
		t.Fatal(err)
	}
	if in := c.exec.executed[0]; in.Policy != (engine.Policy{CancelTests: true}) || len(in.Context.Globals) != 1 {
		t.Errorf("coleção confiável: política = %+v, globais = %+v", in.Policy, in.Context.Globals)
	}
}

func TestRunCookies(t *testing.T) {
	c := newScenario(nil)
	c.repo.col.Options.CookieJar = true
	c.repo.cookies = []execution.JarCookie{{Name: "sessao", Value: "abc", Domain: "alvo.test", Path: "/"}}
	if err := c.run(t, dto.SuiteRunPayload{}); err != nil {
		t.Fatal(err)
	}
	c.assertCalls(t, slices.Concat(initialReads, []string{"ListJarCookies c1"}, runCalls,
		[]string{"GuardarCookies coleção=c1 ambiente=nenhum jar=true"})...)
	jar := c.exec.cookies.Jar
	for i, in := range c.exec.executed {
		if in.Jar == nil || in.Jar != jar {
			t.Errorf("a requisição %d rodou com outro jar que não o que foi gravado no fim", i)
		}
	}
	// O jar parte do que estava guardado: o cookie de antes vai às
	// requisições da rodada.
	stored, err := jar.CookiesFor("http://alvo.test/a")
	if err != nil || len(stored) != 1 || stored[0].Name != "sessao" || stored[0].Value != "abc" {
		t.Errorf("o jar da rodada tem %+v (%v), quer o cookie que estava guardado", stored, err)
	}

	// Desligada: sem leitura dos cookies, sem jar em nenhuma requisição — a
	// suite criaria um, e não cria — e nada a gravar no fim.
	c = newScenario(nil)
	if err := c.run(t, dto.SuiteRunPayload{}); err != nil {
		t.Fatal(err)
	}
	for i, in := range c.exec.executed {
		if in.Jar != nil {
			t.Errorf("a requisição %d rodou com jar, e a coleção não guarda cookies", i)
		}
	}
	if c.exec.cookies.Jar != nil {
		t.Error("a rodada sem cookies entregou um jar para gravar")
	}
}

func TestPlanBodyFilesLoadedOnce(t *testing.T) {
	c := newScenario(nil)
	c.repo.requests[0].Body = collection.Body{Mode: "binary", FileID: "arq-b"}
	c.repo.requests[1].Body = collection.Body{Mode: "multipart", Fields: []collection.BodyField{{Key: "f", Type: "file", FileID: "arq-a", Enabled: true}}}
	if err := c.run(t, dto.SuiteRunPayload{Iterations: new(2)}); err != nil {
		t.Fatal(err)
	}
	// Uma leitura por requisição do plano, na ordem dele — e não uma por
	// execução.
	if want := []string{"Resolve [arq-a]", "Resolve [arq-b]"}; !slices.Equal(c.calls[4:6], want) || strings.Count(strings.Join(c.calls, "\n"), "Resolve") != 2 {
		t.Errorf("os arquivos foram carregados em %q, quer %q, uma vez cada", c.calls, want)
	}
	if len(c.exec.executed) != 4 {
		t.Fatalf("%d execuções, quer 4", len(c.exec.executed))
	}
	for i, in := range c.exec.executed {
		if len(in.Files) != 2 || in.Files["arq-a"].Name != "arq-a.bin" || in.Files["arq-b"].Name != "arq-b.bin" {
			t.Errorf("a execução %d foi com os arquivos %v, quer os dois do plano", i, in.Files)
		}
	}
}

func TestSuiteExecutor(t *testing.T) {
	req := &collection.Request{ID: "ra", Name: "a"}
	resp := &execution.Response{Status: 201, Request: execution.ExecutedRequest{Method: "PATCH", URL: "http://alvo.test/enviada"}}

	c := newScenario(nil)
	c.exec.results["ra"] = &engine.Result{Response: resp, Sent: 3}
	res, err := suiteExecutor{s: c.svc}.Execute(t.Context(), engine.Input{Request: req, Options: collection.RunOptions{TimeoutSeconds: 0}})
	if err != nil || res != c.exec.results["ra"] {
		t.Fatalf("Execute = %+v, %v; quer o resultado do engine", res, err)
	}
	// O prazo zerado virou o padrão; o contador soma o que saiu, o
	// pm.sendRequest inclusive; e o método do histórico é o da enviada.
	c.assertCalls(t, `Executar "a" iteração=0 prazo=30`, "Add 3", `RegistrarHistorico PATCH "a" id=ra`)
	if rec := c.exec.history[0]; rec.req != req || rec.resp != resp {
		t.Errorf("o histórico recebeu outra requisição ou outra resposta: %+v", rec)
	}

	// O prazo que veio é respeitado.
	c = newScenario(nil)
	if _, err := (suiteExecutor{s: c.svc}).Execute(t.Context(), engine.Input{Request: req, Options: collection.RunOptions{TimeoutSeconds: 7}}); err != nil {
		t.Fatal(err)
	}
	c.assertCalls(t, `Executar "a" iteração=0 prazo=7`, "Add 1", `RegistrarHistorico GET "a" id=ra`)

	// A pulada conta (nada saiu: soma zero) e não vai ao histórico.
	c = newScenario(nil)
	c.exec.results["ra"] = &engine.Result{Response: resp, Skipped: true}
	if _, err := (suiteExecutor{s: c.svc}).Execute(t.Context(), engine.Input{Request: req}); err != nil {
		t.Fatal(err)
	}
	c.assertCalls(t, `Executar "a" iteração=0 prazo=30`, "Add 0")

	// O erro do engine volta cru — quem o conta é a suite, no evento done —,
	// e nada é somado nem registrado.
	boom := errors.New("o engine quebrou")
	c = newScenario(map[string]error{"Executar": boom})
	res, err = suiteExecutor{s: c.svc}.Execute(t.Context(), engine.Input{Request: req})
	if res != nil || err != boom {
		t.Errorf("Execute = %+v, %v; quer o erro do engine como veio", res, err)
	}
	c.assertCalls(t, `Executar "a" iteração=0 prazo=30`)
}

func TestExecutionErrorMidRun(t *testing.T) {
	c := newScenario(map[string]error{"Executar": errors.New("o engine quebrou")})
	if err := c.run(t, dto.SuiteRunPayload{}); err != nil {
		t.Fatalf("a falha de depois do começo virou erro de Run: %v", err)
	}
	c.assertCalls(t, slices.Concat(initialReads, []string{`Executar "a" iteração=0 prazo=30`, noJar})...)
	done := c.obs.events[len(c.obs.events)-1]
	if done.Type != suiteengine.EventDone || !done.Aborted || done.Error != `executar "a": o engine quebrou` {
		t.Errorf("done = %+v", done)
	}
	if len(c.slots) != 0 {
		t.Errorf("a rodada abortada ficou com %d vaga(s)", len(c.slots))
	}
}

func TestSuiteRejectionBeforeStart(t *testing.T) {
	c := newScenario(nil)
	c.repo.requests[1].CollectionID = "c2"
	assertFailure(t, c.run(t, dto.SuiteRunPayload{EnvironmentID: "e1"}), apperr.InvalidInput, "o ambiente informado é de outra coleção")
	if len(c.obs.events) != 0 || len(c.exec.executed) != 0 || c.exec.cookies != nil {
		t.Errorf("a rodada recusada pela suite transmitiu %q, executou %d e gravou cookies: %v", c.obs.eventTypes(), len(c.exec.executed), c.exec.cookies != nil)
	}
	if len(c.slots) != 0 {
		t.Errorf("a rodada recusada ficou com %d vaga(s)", len(c.slots))
	}
}

func TestClassifySelectionErrorKeepsTypedError(t *testing.T) {
	untyped := errors.New("a seleção cita uma requisição que não está na coleção")
	classified := classifySelectionError(untyped)
	if apperr.KindOf(classified) != apperr.InvalidInput || classified.Error() != untyped.Error() || !errors.Is(classified, untyped) {
		t.Errorf("sem tipo: %v (tipo %d), quer a mesma mensagem como entrada inválida", classified, apperr.KindOf(classified))
	}

	typed := fmt.Errorf("montar a rodada: %w", apperr.Fail(apperr.NotFound, errors.New("buscar pasta: não encontrado")))
	if kept := classifySelectionError(typed); kept != typed || apperr.KindOf(kept) != apperr.NotFound {
		t.Errorf("com tipo: %v (tipo %d), quer o mesmo erro, ainda não encontrado", kept, apperr.KindOf(kept))
	}
}

func TestRepositoryErrors(t *testing.T) {
	disk := errors.New("disco cheio")
	full := dto.SuiteRunPayload{EnvironmentID: "e1", FolderID: "p1"}
	beforeLists := []string{"GetCollection c1", "GetEnvironment e1", "GetFolder p1", "GetGlobals", "ListFolders c1", "ListRequests c1"}
	cases := []struct {
		method string
		ctxMsg string
		calls  []string
	}{
		{"GetCollection", "buscar coleção", beforeLists[:1]},
		{"GetEnvironment", "buscar ambiente", beforeLists[:2]},
		{"GetFolder", "buscar pasta", beforeLists[:3]},
		{"GetGlobals", "buscar variáveis globais", beforeLists[:4]},
		{"ListFolders", "listar pastas", beforeLists[:5]},
		{"ListRequests", "listar requisições", beforeLists},
		// A pasta p1 recorta o plano: só a requisição "a" tem os arquivos
		// carregados.
		{"Resolve", `carregar os arquivos do corpo de "a"`, slices.Concat(beforeLists, []string{"Resolve []"})},
		{"ListJarCookies", "carregar os cookies guardados", slices.Concat(beforeLists, []string{"Resolve []", "ListJarCookies c1"})},
	}
	for _, c := range cases {
		t.Run(c.method, func(t *testing.T) {
			sc := newScenario(map[string]error{c.method: shared.ErrNotFound})
			sc.repo.col.Options.CookieJar = true
			assertFailure(t, sc.run(t, full), apperr.NotFound, c.ctxMsg+": não encontrado")
			sc.assertCalls(t, c.calls...)

			sc = newScenario(map[string]error{c.method: disk})
			sc.repo.col.Options.CookieJar = true
			err := sc.run(t, full)
			assertFailure(t, err, apperr.Internal, c.ctxMsg+": disco cheio")
			if !errors.Is(err, disk) {
				t.Errorf("a causa se perdeu: %v", err)
			}
		})
	}
}

func TestEmptyDataContentIsIgnored(t *testing.T) {
	for _, format := range []string{"json", "csv", ""} {
		cfg, _, err := newScenario(nil).svc.buildRunConfig(t.Context(), "c1", dto.SuiteRunPayload{Data: makeData(format, "")})
		if err != nil || cfg.Data != nil {
			t.Errorf("formato %q, sem conteúdo: dados = %v, erro = %v; quer nenhum dado e nenhum erro", format, cfg.Data, err)
		}
	}
	// E o corpo assim passa por Run inteiro: a rodada anda, uma iteração.
	c := newScenario(nil)
	if err := c.run(t, dto.SuiteRunPayload{Data: makeData("json", "")}); err != nil {
		t.Fatalf("a rodada com dados sem conteúdo foi recusada: %v", err)
	}
	c.assertCalls(t, slices.Concat(initialReads, runCalls, []string{noJar})...)
}
