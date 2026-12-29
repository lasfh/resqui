package run

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/application/engine"
	"github.com/lasfh/resqui/internal/application/oauth2"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/shared"
)

type logBook struct {
	failures map[string]error
	calls    []string
	canceled []string
	seen     []string
}

func (d *logBook) recordCtx(ctx context.Context, format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	method, _, _ := strings.Cut(call, " ")
	if ctx.Err() != nil {
		d.canceled = append(d.canceled, method)
	}
	d.seen = append(d.seen, method+": "+contextState(ctx))
	return d.record(call)
}

func (d *logBook) record(call string) error {
	d.calls = append(d.calls, call)
	method, _, _ := strings.Cut(call, " ")
	return d.failures[method]
}

func formatPatchKeys(patches []shared.VariablePatch) []string {
	out := make([]string, len(patches))
	for i, p := range patches {
		switch {
		case p.Remove && (p.Value != "" || p.Enabled != nil || p.Description != nil || p.Secret != nil):
			out[i] = fmt.Sprintf("-%s (com %+v)", p.Key, p)
		case p.Remove:
			out[i] = "-" + p.Key
		case p.Enabled != nil && *p.Enabled:
			out[i] = p.Key + "=" + p.Value + "+"
		default:
			out[i] = p.Key + "=" + p.Value
		}
	}
	return out
}

type fakeRepo struct {
	*logBook
	request                      *collection.Request
	collection                   *collection.Collection
	environment                  *environment.Environment
	folders                      []*collection.Folder
	globals                      environment.Globals
	cookies                      []execution.JarCookie
	savedCookies, deletedCookies []execution.JarCookie
	history                      []*execution.HistoryEntry
}

func (r *fakeRepo) GetRequest(ctx context.Context, id string) (*collection.Request, error) {
	if err := r.recordCtx(ctx, "GetRequest %s", id); err != nil {
		return nil, err
	}
	return r.request, nil
}

func (r *fakeRepo) GetCollection(ctx context.Context, id string) (*collection.Collection, error) {
	if err := r.recordCtx(ctx, "GetCollection %s", id); err != nil {
		return nil, err
	}
	return r.collection, nil
}

func (r *fakeRepo) ListJarCookies(ctx context.Context, collectionID string) ([]execution.JarCookie, error) {
	if err := r.recordCtx(ctx, "ListJarCookies %s", collectionID); err != nil {
		return nil, err
	}
	return r.cookies, nil
}

func (r *fakeRepo) FolderChain(ctx context.Context, folderID *string) ([]*collection.Folder, error) {
	folder := "raiz"
	if folderID != nil {
		folder = *folderID
	}
	if err := r.recordCtx(ctx, "FolderChain %s", folder); err != nil {
		return nil, err
	}
	return r.folders, nil
}

func (r *fakeRepo) GetEnvironment(ctx context.Context, id string) (*environment.Environment, error) {
	if err := r.recordCtx(ctx, "GetEnvironment %s", id); err != nil {
		return nil, err
	}
	return r.environment, nil
}

func (r *fakeRepo) GetGlobals(ctx context.Context) (environment.Globals, error) {
	if err := r.recordCtx(ctx, "GetGlobals"); err != nil {
		return environment.Globals{}, err
	}
	return r.globals, nil
}

func (r *fakeRepo) SaveJarCookies(ctx context.Context, collectionID string, upsert, remove []execution.JarCookie) error {
	if err := r.recordCtx(ctx, "SaveJarCookies %s gravar=%d apagar=%d", collectionID, len(upsert), len(remove)); err != nil {
		return err
	}
	r.savedCookies, r.deletedCookies = upsert, remove
	return nil
}

func (r *fakeRepo) MergeCollectionVariables(ctx context.Context, id string, patches []shared.VariablePatch) (*shared.MergeResult, error) {
	if err := r.recordCtx(ctx, "MesclarVariaveisColecao %s %v", id, formatPatchKeys(patches)); err != nil {
		return nil, err
	}
	return &shared.MergeResult{}, nil
}

func (r *fakeRepo) MergeEnvironmentVariables(ctx context.Context, id string, patches []shared.VariablePatch) (*shared.MergeResult, error) {
	if err := r.recordCtx(ctx, "MesclarVariaveisAmbiente %s %v", id, formatPatchKeys(patches)); err != nil {
		return nil, err
	}
	return &shared.MergeResult{}, nil
}

func (r *fakeRepo) MergeGlobalVariables(ctx context.Context, patches []shared.VariablePatch) (*shared.MergeResult, error) {
	if err := r.recordCtx(ctx, "MesclarVariaveisGlobais %v", formatPatchKeys(patches)); err != nil {
		return nil, err
	}
	return &shared.MergeResult{}, nil
}

func (r *fakeRepo) AddHistory(ctx context.Context, h *execution.HistoryEntry) error {
	if err := r.recordCtx(ctx, "AddHistory %s %s", h.Method, h.Name); err != nil {
		return err
	}
	r.history = append(r.history, h)
	return nil
}

type fakeEngine struct {
	*logBook
	result          *engine.Result
	spec            httpclient.Spec
	received        engine.Input
	tokenCollection string
}

func (m *fakeEngine) Execute(ctx context.Context, in engine.Input) (*engine.Result, error) {
	m.received, m.tokenCollection = in, oauth2.TokenCollectionFromContext(ctx)
	if err := m.recordCtx(ctx, "Execute %s", in.Request.Name); err != nil {
		return nil, err
	}
	if in.Stream != nil {
		if err := in.Stream.Started(m.result.Response); err != nil {
			return nil, err
		}
	}
	return m.result, nil
}

func (m *fakeEngine) Prepare(ctx context.Context, in engine.Input) (*engine.Prepared, error) {
	m.received, m.tokenCollection = in, oauth2.TokenCollectionFromContext(ctx)
	if err := m.recordCtx(ctx, "Prepare %s", in.Request.Name); err != nil {
		return nil, err
	}
	return &engine.Prepared{Spec: m.spec, Options: in.Options}, nil
}

type fakeFiles struct{ *logBook }

func (a fakeFiles) Resolve(ctx context.Context, body collection.Body) (map[string]httpclient.File, error) {
	ids := body.FileIDs()
	if err := a.recordCtx(ctx, "Resolve %v", ids); err != nil {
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
	*logBook
	total int64
}

func (c *fakeCounter) Add(delta int64) int64 {
	_ = c.record(fmt.Sprintf("Add %d", delta))
	c.total += delta
	return c.total
}

type fakeStream struct{ starts, events int }

func (f *fakeStream) Started(*execution.Response) error { f.starts++; return nil }

func (f *fakeStream) Event(execution.SSEEvent) error { f.events++; return nil }

type fixture struct {
	*logBook
	repo    *fakeRepo
	engine  *fakeEngine
	counter *fakeCounter
	log     *bytes.Buffer
	svc     *Service
}

func newFixture(failures map[string]error) *fixture {
	d := &logBook{failures: failures}
	folder := "p1"
	f := &fixture{
		logBook: d,
		repo: &fakeRepo{
			logBook:     d,
			request:     &collection.Request{ID: "r1", CollectionID: "c1", FolderID: &folder, Name: "Salva", Method: "GET", URL: "http://alvo.test/salva"},
			collection:  &collection.Collection{ID: "c1", Name: "Loja", Options: collection.DefaultRunOptions()},
			environment: &environment.Environment{ID: "e1", CollectionID: "c1", Name: "dev"},
			folders:     []*collection.Folder{{ID: "p1", CollectionID: "c1", Name: "v1"}},
			globals:     environment.Globals{Variables: []shared.KeyValue{{Key: "g", Value: "1", Enabled: true}}},
		},
		engine: &fakeEngine{
			logBook: d,
			result: &engine.Result{
				Response: &execution.Response{
					Status: 200, DurationMS: 12.5, Size: 7,
					Request: execution.ExecutedRequest{Method: "GET", URL: "http://alvo.test/enviada"},
				},
				Sent: 1,
			},
			spec: httpclient.Spec{Method: "GET", URL: "http://alvo.test/montada"},
		},
		counter: &fakeCounter{logBook: d},
		log:     &bytes.Buffer{},
	}
	f.svc = NewService(f.repo, f.engine, fakeFiles{d}, f.counter, slog.New(slog.NewTextHandler(f.log, nil)))
	return f
}

func (f *fixture) warnings() int { return strings.Count(f.log.String(), "level=WARN") }

func (f *fixture) assertCalls(t *testing.T, want ...string) {
	t.Helper()
	if !slices.Equal(f.calls, want) {
		t.Errorf("os colaboradores receberam\n  %q\nquer\n  %q", f.calls, want)
	}
}

func assertFailure(t *testing.T, err error, kind apperr.Kind, message string) {
	t.Helper()
	if err == nil {
		t.Fatalf("sem erro; queria %q", message)
	}
	if err.Error() != message {
		t.Errorf("mensagem = %q, quer %q", err.Error(), message)
	}
	if got := apperr.KindOf(err); got != kind {
		t.Errorf("tipo = %d, quer %d", got, kind)
	}
}

// isUnclassified indica ausência de *apperr.Error na cadeia (erro tratado como 500).
func isUnclassified(err error) bool {
	_, classified := errors.AsType[*apperr.Error](err)
	return !classified
}

func TestGetRequest(t *testing.T) {
	f := newFixture(nil)
	saved, err := f.svc.GetRequest(t.Context(), "r1")
	if err != nil || saved != f.repo.request {
		t.Errorf("GetRequest = %+v, %v; quer a requisição do repositório", saved, err)
	}
	f.assertCalls(t, "GetRequest r1")
}

func TestSaved(t *testing.T) {
	t.Run("sem rascunho roda a salva", func(t *testing.T) {
		f := newFixture(nil)
		saved := f.repo.request
		resp, err := f.svc.Saved(t.Context(), saved, dto.RunPayload{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if resp != f.engine.result.Response {
			t.Errorf("resposta = %+v, quer a do engine", resp)
		}
		if f.engine.received.Request != saved {
			t.Errorf("o engine recebeu %+v, quer a requisição salva", f.engine.received.Request)
		}
		// Nenhuma leitura da requisição: a que vale é a que chegou.
		f.assertCalls(t,
			"GetCollection c1", "FolderChain p1", "GetGlobals", "Resolve []", "Execute Salva", "Add 1", "AddHistory GET Salva")
	})

	t.Run("o rascunho roda com a identidade da salva", func(t *testing.T) {
		f := newFixture(nil)
		saved := f.repo.request
		otherFolder := "outra-pasta"
		draft := &collection.Request{
			ID: "outro-id", CollectionID: "outra-colecao", FolderID: &otherFolder,
			Name: "Rascunho", Method: "POST", URL: "http://alvo.test/rascunho",
		}
		if _, err := f.svc.Saved(t.Context(), saved, dto.RunPayload{Request: draft}, nil); err != nil {
			t.Fatal(err)
		}
		ran := f.engine.received.Request
		if ran.Name != "Rascunho" || ran.Method != "POST" || ran.URL != "http://alvo.test/rascunho" {
			t.Errorf("rodou %+v, quer o conteúdo do rascunho", ran)
		}
		if ran.ID != "r1" || ran.CollectionID != "c1" || ran.FolderID != saved.FolderID {
			t.Errorf("identidade = %s/%s/%v, quer a da requisição salva (r1/c1/p1)", ran.ID, ran.CollectionID, ran.FolderID)
		}
		// O que veio no corpo e o que está salvo ficam como estavam.
		if draft.ID != "outro-id" || draft.CollectionID != "outra-colecao" || draft.FolderID != &otherFolder {
			t.Errorf("o rascunho recebido foi alterado: %+v", draft)
		}
		if saved.Name != "Salva" || saved.URL != "http://alvo.test/salva" {
			t.Errorf("a requisição salva foi alterada: %+v", saved)
		}
		// A coleção e as pastas lidas são as da salva, e o histórico leva o
		// nome do rascunho com o id dela — e o método do que foi enviado, que
		// quem diz é a resposta do engine.
		f.assertCalls(t,
			"GetCollection c1", "FolderChain p1", "GetGlobals", "Resolve []", "Execute Rascunho", "Add 1", "AddHistory GET Rascunho")
		if h := f.repo.history[0]; h.RequestID == nil || *h.RequestID != "r1" {
			t.Errorf("histórico com a requisição %v, quer r1", h.RequestID)
		}
	})
}

func TestAdHoc(t *testing.T) {
	t.Run("sem requisição", func(t *testing.T) {
		f := newFixture(nil)
		resp, err := f.svc.AdHoc(t.Context(), dto.RunPayload{CollectionID: "c1", EnvironmentID: "e1"}, nil)
		assertFailure(t, err, apperr.InvalidInput, "informe a requisição a executar")
		if resp != nil {
			t.Errorf("recusada, e devolveu %+v", resp)
		}
		f.assertCalls(t)
	})

	t.Run("sem coleção nenhuma", func(t *testing.T) {
		f := newFixture(nil)
		req := &collection.Request{Name: "Avulsa", URL: "http://alvo.test/a"}
		// O contexto chega marcado com a coleção de outro: a execução o marca
		// com a dela, que aqui é nenhuma.
		ctx := oauth2.WithTokenCollection(t.Context(), "de-fora")
		if _, err := f.svc.AdHoc(ctx, dto.RunPayload{Request: req}, nil); err != nil {
			t.Fatal(err)
		}
		if f.engine.received.Request != req || f.engine.received.Context.Collection != nil {
			t.Errorf("o engine recebeu %+v com a coleção %+v", f.engine.received.Request, f.engine.received.Context.Collection)
		}
		if f.engine.tokenCollection != "" {
			t.Errorf("coleção do token no contexto do engine = %q, quer a da avulsa (vazia)", f.engine.tokenCollection)
		}
		// Sem coleção não há o que ler dela; as globais valem.
		f.assertCalls(t, "GetGlobals", "Resolve []", "Execute Avulsa", "Add 1", "AddHistory GET Avulsa")
		if h := f.repo.history[0]; h.RequestID != nil {
			t.Errorf("a avulsa foi para o histórico com a requisição %q", *h.RequestID)
		}
	})

	t.Run("a coleção vem do corpo quando a requisição não diz", func(t *testing.T) {
		f := newFixture(nil)
		req := &collection.Request{Name: "Avulsa"}
		if _, err := f.svc.AdHoc(t.Context(), dto.RunPayload{Request: req, CollectionID: "c1"}, nil); err != nil {
			t.Fatal(err)
		}
		if req.CollectionID != "c1" {
			t.Errorf("coleção da requisição = %q, quer a do corpo", req.CollectionID)
		}
		f.assertCalls(t,
			"GetCollection c1", "FolderChain raiz", "GetGlobals", "Resolve []", "Execute Avulsa", "Add 1", "AddHistory GET Avulsa")
	})

	t.Run("a coleção da requisição vale sobre a do corpo", func(t *testing.T) {
		f := newFixture(nil)
		req := &collection.Request{Name: "Avulsa", CollectionID: "da-requisicao"}
		if _, err := f.svc.AdHoc(t.Context(), dto.RunPayload{Request: req, CollectionID: "do-corpo"}, nil); err != nil {
			t.Fatal(err)
		}
		if f.calls[0] != "GetCollection da-requisicao" {
			t.Errorf("leu %q, quer a coleção da requisição", f.calls[0])
		}
	})
}

func TestPayloadAndStreamReachExecution(t *testing.T) {
	ops := map[string]func(*testing.T, *fixture, dto.RunPayload, httpclient.Stream) error{
		"a salva": func(t *testing.T, f *fixture, payload dto.RunPayload, stream httpclient.Stream) error {
			_, err := f.svc.Saved(t.Context(), f.repo.request, payload, stream)
			return err
		},
		"a avulsa": func(t *testing.T, f *fixture, payload dto.RunPayload, stream httpclient.Stream) error {
			payload.Request = &collection.Request{Name: "Avulsa", CollectionID: "c1"}
			_, err := f.svc.AdHoc(t.Context(), payload, stream)
			return err
		},
	}
	for name, runOp := range ops {
		t.Run(name, func(t *testing.T) {
			f := newFixture(nil)
			stream := &fakeStream{}
			payload := dto.RunPayload{
				EnvironmentID: "e1", Options: []byte(`{"timeoutSeconds":5}`),
				SaveHistory: new(false), SkipScripts: true, Stream: true,
			}
			if err := runOp(t, f, payload, stream); err != nil {
				t.Fatal(err)
			}
			in := f.engine.received
			if in.Context.Environment != f.repo.environment {
				t.Errorf("ambiente do pedido = %+v, quer o do corpo (e1)", in.Context.Environment)
			}
			if in.Options.TimeoutSeconds != 5 {
				t.Errorf("prazo = %d, quer o das opções do corpo (5)", in.Options.TimeoutSeconds)
			}
			if !in.Policy.SkipScripts {
				t.Error("o corpo pediu para não rodar scripts, e o pedido ao engine os roda")
			}
			if in.Stream != httpclient.Stream(stream) || stream.starts != 1 {
				t.Errorf("o engine recebeu o fluxo %v, e ele começou %d vez(es); quer o que a operação recebeu, uma vez", in.Stream, stream.starts)
			}
			if len(f.repo.history) != 0 {
				t.Errorf("o corpo pediu para não guardar no histórico, e foi guardado: %q", f.calls)
			}
		})
	}
}

func TestExecutionReadsRunsAndPersists(t *testing.T) {
	f := newFixture(nil)
	f.repo.collection.Options.CookieJar = true
	f.repo.request.Body = collection.Body{Mode: collection.BodyBinary, FileID: "a1"}
	f.engine.result.Sent = 3
	f.engine.result.Mutations = []engine.Mutation{
		{Scope: engine.ScopeEnvironment, Key: "token", Value: "abc"},
		{Scope: engine.ScopeCollection, Key: "base", Value: "http://x"},
		{Scope: engine.ScopeGlobals, Key: "velha", Unset: true},
		{Scope: engine.ScopeEnvironment, Key: "expira", Value: "60"},
	}
	resp, err := f.svc.Saved(t.Context(), f.repo.request, dto.RunPayload{EnvironmentID: "e1"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp != f.engine.result.Response {
		t.Errorf("resposta = %+v, quer a do engine", resp)
	}
	f.assertCalls(t,
		"GetCollection c1", "ListJarCookies c1", "FolderChain p1", "GetEnvironment e1", "GetGlobals",
		"Resolve [a1]", "Execute Salva", "Add 3",
		"SaveJarCookies c1 gravar=0 apagar=0",
		"MesclarVariaveisColecao c1 [base=http://x+]",
		"MesclarVariaveisAmbiente e1 [token=abc+ expira=60+]",
		"MesclarVariaveisGlobais [-velha]",
		"AddHistory GET Salva",
	)
	if f.counter.total != 3 {
		t.Errorf("execuções contadas = %d, quer as 3 que o engine pôs no transporte", f.counter.total)
	}
	// A execução vai ao engine com a coleção marcada no contexto: é por ela
	// que o token OAuth 2.0 guardado é achado.
	if f.engine.tokenCollection != "c1" {
		t.Errorf("coleção do token no contexto do engine = %q, quer c1", f.engine.tokenCollection)
	}
	// O engine recebeu os arquivos do corpo, e nenhum fluxo.
	in := f.engine.received
	if !reflect.DeepEqual(in.Files, map[string]httpclient.File{"a1": {Name: "a1.bin"}}) {
		t.Errorf("arquivos do pedido = %+v", in.Files)
	}
	if in.Stream != nil {
		t.Errorf("sem fluxo pedido, o engine recebeu %T", in.Stream)
	}
	if f.warnings() != 0 {
		t.Errorf("avisos no log de uma execução sem falha:\n%s", f.log)
	}
}

func TestSaveHistory(t *testing.T) {
	cases := []struct {
		name        string
		saveHistory *bool
		writes      bool
	}{
		{"ausente", nil, true},
		{"true", new(true), true},
		{"false", new(false), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(nil)
			if _, err := f.svc.Saved(t.Context(), f.repo.request, dto.RunPayload{SaveHistory: tc.saveHistory}, nil); err != nil {
				t.Fatal(err)
			}
			if got := len(f.repo.history) == 1; got != tc.writes {
				t.Errorf("gravou no histórico: %v, quer %v (%q)", got, tc.writes, f.calls)
			}
			// O contador não depende do histórico.
			if f.counter.total != 1 {
				t.Errorf("execuções contadas = %d, quer 1", f.counter.total)
			}
		})
	}
}

func TestStreamPassedToEngine(t *testing.T) {
	f := newFixture(nil)
	stream := &fakeStream{}
	if _, err := f.svc.AdHoc(t.Context(), dto.RunPayload{Request: &collection.Request{Name: "Fluxo"}, Stream: true}, stream); err != nil {
		t.Fatal(err)
	}
	if f.engine.received.Stream != httpclient.Stream(stream) || stream.starts != 1 {
		t.Errorf("o engine recebeu o fluxo %v, e ele começou %d vez(es)", f.engine.received.Stream, stream.starts)
	}

	// O stream do corpo, sozinho, não cria fluxo: quem decide é quem chamou.
	f = newFixture(nil)
	if _, err := f.svc.AdHoc(t.Context(), dto.RunPayload{Request: &collection.Request{Name: "Sem fluxo"}, Stream: true}, nil); err != nil {
		t.Fatal(err)
	}
	if f.engine.received.Stream != nil {
		t.Errorf("sem fluxo, o engine recebeu %T", f.engine.received.Stream)
	}
}

func TestExecutionNotSent(t *testing.T) {
	disk := errors.New("disco cheio")
	cases := []struct {
		name     string
		failures map[string]error
		jar      bool // a coleção guarda cookies
		kind     apperr.Kind
		message  string
		untyped  bool     // o erro volta sem classificação
		calls    []string // até a falha, e nada depois
	}{
		{
			name: "arquivo do corpo que não existe mais", failures: map[string]error{"Resolve": shared.ErrNotFound},
			kind: apperr.NotFound, message: "carregar os arquivos do corpo: não encontrado",
			calls: []string{"GetCollection c1", "FolderChain p1", "GetGlobals", "Resolve []"},
		},
		{
			name: "falha ao ler os arquivos do corpo", failures: map[string]error{"Resolve": disk},
			kind: apperr.Internal, message: "carregar os arquivos do corpo: disco cheio",
			calls: []string{"GetCollection c1", "FolderChain p1", "GetGlobals", "Resolve []"},
		},
		{
			name: "o engine recusa o ambiente", failures: map[string]error{"Execute": engine.ErrEnvironmentFromOtherCollection},
			kind: apperr.InvalidInput, message: "o ambiente informado é de outra coleção",
			calls: []string{"GetCollection c1", "FolderChain p1", "GetGlobals", "Resolve []", "Execute Salva"},
		},
		{
			name: "o engine falha", failures: map[string]error{"Execute": disk},
			kind: apperr.Internal, message: "disco cheio", untyped: true,
			calls: []string{"GetCollection c1", "FolderChain p1", "GetGlobals", "Resolve []", "Execute Salva"},
		},
		{
			// Com os cookies ligados há um jar pronto para guardar, e ele
			// também não é guardado: a requisição não saiu.
			name: "o engine falha, com os cookies da coleção ligados", failures: map[string]error{"Execute": disk}, jar: true,
			kind: apperr.Internal, message: "disco cheio", untyped: true,
			calls: []string{"GetCollection c1", "ListJarCookies c1", "FolderChain p1", "GetGlobals", "Resolve []", "Execute Salva"},
		},
		{
			// O que ParseInput recusa volta como veio, e os arquivos nem são lidos.
			name: "a coleção não existe", failures: map[string]error{"GetCollection": shared.ErrNotFound},
			kind: apperr.NotFound, message: "buscar coleção: não encontrado",
			calls: []string{"GetCollection c1"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(tc.failures)
			f.repo.collection.Options.CookieJar = tc.jar
			resp, err := f.svc.Saved(t.Context(), f.repo.request, dto.RunPayload{}, nil)
			assertFailure(t, err, tc.kind, tc.message)
			if got := isUnclassified(err); got != tc.untyped {
				t.Errorf("erro sem tipo: %v, quer %v", got, tc.untyped)
			}
			if resp != nil {
				t.Errorf("com erro, devolveu %+v", resp)
			}
			f.assertCalls(t, tc.calls...)
			if f.counter.total != 0 || len(f.repo.history) != 0 {
				t.Errorf("contou %d e gravou %d no histórico de uma execução que não saiu", f.counter.total, len(f.repo.history))
			}
		})
	}
}

func TestWritesSurviveCanceledContext(t *testing.T) {
	f := newFixture(nil)
	f.repo.collection.Options.CookieJar = true
	f.engine.result.Mutations = []engine.Mutation{
		{Scope: engine.ScopeCollection, Key: "a", Value: "1"},
		{Scope: engine.ScopeEnvironment, Key: "b", Value: "2"},
		{Scope: engine.ScopeGlobals, Key: "c", Value: "3"},
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := f.svc.Saved(ctx, f.repo.request, dto.RunPayload{EnvironmentID: "e1"}, nil); err != nil {
		t.Fatal(err)
	}
	want := []string{"GetCollection", "ListJarCookies", "FolderChain", "GetEnvironment", "GetGlobals", "Resolve", "Execute"}
	if !slices.Equal(f.canceled, want) {
		t.Errorf("receberam o contexto cancelado: %q\nquer só o que vem antes das gravações: %q", f.canceled, want)
	}
	if n := len(f.calls); n != 13 {
		t.Errorf("%d chamadas, quer as 13 da execução inteira: %q", n, f.calls)
	}
}

func TestParseInputValidationOrder(t *testing.T) {
	disk := errors.New("disco cheio")
	const badOptions = `{"timeoutSegundos":5}`
	cases := []struct {
		name     string
		failures map[string]error
		options  string // as opções do corpo
		jar      bool   // a coleção guarda cookies
		envID    string // o ambiente pedido
		otherCol bool   // o ambiente é de outra coleção
		kind     apperr.Kind
		message  string
		calls    []string
	}{
		{
			// A coleção vem antes de tudo: nem as opções ruins são olhadas.
			name: "coleção que não existe", failures: map[string]error{"GetCollection": shared.ErrNotFound},
			options: badOptions, jar: true, envID: "e1",
			kind: apperr.NotFound, message: "buscar coleção: não encontrado",
			calls: []string{"GetCollection c1"},
		},
		{
			name: "opções com campo desconhecido", options: badOptions, jar: true, envID: "e1",
			failures: map[string]error{"ListJarCookies": disk, "FolderChain": disk, "GetEnvironment": disk},
			kind:     apperr.InvalidInput, message: `opções inválidas: json: unknown field "timeoutSegundos"`,
			calls: []string{"GetCollection c1"},
		},
		{
			name: "opções de tipo errado", options: `{"timeoutSeconds":"cinco"}`,
			kind: apperr.InvalidInput, message: "opções inválidas: json: cannot unmarshal string into Go struct field RunOptions.timeoutSeconds of type int",
			calls: []string{"GetCollection c1"},
		},
		{
			name: "cookies guardados", jar: true, envID: "e1",
			failures: map[string]error{"ListJarCookies": disk, "FolderChain": disk, "GetEnvironment": disk},
			kind:     apperr.Internal, message: "carregar os cookies guardados: disco cheio",
			calls: []string{"GetCollection c1", "ListJarCookies c1"},
		},
		{
			name: "pastas", jar: true, envID: "e1",
			failures: map[string]error{"FolderChain": shared.ErrNotFound, "GetEnvironment": disk},
			kind:     apperr.NotFound, message: "buscar pastas: não encontrado",
			calls: []string{"GetCollection c1", "ListJarCookies c1", "FolderChain p1"},
		},
		{
			name: "ambiente que não existe", envID: "e1",
			failures: map[string]error{"GetEnvironment": shared.ErrNotFound, "GetGlobals": disk},
			kind:     apperr.NotFound, message: "buscar ambiente: não encontrado",
			calls: []string{"GetCollection c1", "FolderChain p1", "GetEnvironment e1"},
		},
		{
			// Recusado aqui, antes das globais — e antes dos arquivos, que
			// quem chama lê depois.
			name: "ambiente de outra coleção", envID: "e1", otherCol: true,
			failures: map[string]error{"GetGlobals": disk},
			kind:     apperr.InvalidInput, message: "o ambiente informado é de outra coleção",
			calls: []string{"GetCollection c1", "FolderChain p1", "GetEnvironment e1"},
		},
		{
			name: "globais", envID: "e1", failures: map[string]error{"GetGlobals": disk},
			kind: apperr.Internal, message: "buscar variáveis globais: disco cheio",
			calls: []string{"GetCollection c1", "FolderChain p1", "GetEnvironment e1", "GetGlobals"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(tc.failures)
			f.repo.collection.Options.CookieJar = tc.jar
			if tc.otherCol {
				f.repo.environment.CollectionID = "outra"
			}
			p, err := f.svc.ParseInput(t.Context(), f.repo.request, dto.RunPayload{EnvironmentID: tc.envID, Options: []byte(tc.options)})
			assertFailure(t, err, tc.kind, tc.message)
			if p != nil {
				t.Errorf("recusado, e devolveu %+v", p)
			}
			f.assertCalls(t, tc.calls...)
		})
	}
}

func TestParseInputBuildsInput(t *testing.T) {
	f := newFixture(nil)
	req := f.repo.request
	p, err := f.svc.ParseInput(t.Context(), req, dto.RunPayload{EnvironmentID: "e1"})
	if err != nil {
		t.Fatal(err)
	}
	f.assertCalls(t, "GetCollection c1", "FolderChain p1", "GetEnvironment e1", "GetGlobals")
	in := p.In
	if in.Request != req {
		t.Errorf("requisição do pedido = %+v", in.Request)
	}
	if in.Context.Collection != f.repo.collection || in.Context.Environment != f.repo.environment ||
		!reflect.DeepEqual(in.Context.Folders, f.repo.folders) || !reflect.DeepEqual(in.Context.Globals, f.repo.globals.Variables) {
		t.Errorf("contexto do pedido = %+v", in.Context)
	}
	if !reflect.DeepEqual(in.Info, engine.Info{RequestName: "Salva", RequestID: "r1"}) {
		t.Errorf("identificação = %+v", in.Info)
	}
	if in.Policy != (engine.Policy{}) {
		t.Errorf("política de uma coleção confiável = %+v, quer a que não limita nada", in.Policy)
	}
	if in.Options != collection.DefaultRunOptions() {
		t.Errorf("opções = %+v, quer as da coleção", in.Options)
	}
	// Os cookies nascem desligados: sem jar, nada é guardado nem reenviado.
	if in.Jar != nil || p.Jar != nil {
		t.Errorf("jar com os cookies desligados: %v / %v", in.Jar, p.Jar)
	}
	// O que fica para quem chamou completar.
	if in.Files != nil || in.Stream != nil || in.Locals != nil {
		t.Errorf("ParseInput preencheu o que é de quem chama: %+v", in)
	}
	if p.Collection != f.repo.collection || p.Environment != f.repo.environment || p.Options != in.Options {
		t.Errorf("preparo = %+v", p)
	}
	if !reflect.DeepEqual(p.Spec, httpclient.Spec{}) {
		t.Errorf("ParseInput montou a requisição: %+v", p.Spec)
	}
}

func TestParseInputResolvesOptions(t *testing.T) {
	f := newFixture(nil)
	f.repo.collection.Options = collection.RunOptions{TimeoutSeconds: 10, FollowRedirects: true, HTTPVersion: "http2"}
	req := f.repo.request
	req.Options = collection.RequestOptions{SkipTLSVerify: new(true)}
	p, err := f.svc.ParseInput(t.Context(), req, dto.RunPayload{Options: []byte(`{"timeoutSeconds":5,"followRedirects":false}`)})
	if err != nil {
		t.Fatal(err)
	}
	if want := (collection.RunOptions{TimeoutSeconds: 5, FollowRedirects: false, SkipTLSVerify: true, HTTPVersion: "http2"}); p.Options != want || p.In.Options != want {
		t.Errorf("opções = %+v / %+v, quer %+v", p.Options, p.In.Options, want)
	}

	// O zero gravado na requisição não passou pelo saneamento da coleção.
	req.Options = collection.RequestOptions{TimeoutSeconds: new(0)}
	p, err = f.svc.ParseInput(t.Context(), req, dto.RunPayload{})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := p.In.Options.TimeoutSeconds, collection.DefaultRunOptions().TimeoutSeconds; got != want || p.Options.TimeoutSeconds != want {
		t.Errorf("prazo = %d / %d, quer o padrão (%d)", got, p.Options.TimeoutSeconds, want)
	}
}

func TestParseInputBuildsJar(t *testing.T) {
	t.Run("da coleção", func(t *testing.T) {
		f := newFixture(nil)
		f.repo.collection.Options.CookieJar = true
		f.repo.cookies = []execution.JarCookie{{Domain: "alvo.test", Path: "/", Name: "sessao", Value: "abc", HostOnly: true}}
		p, err := f.svc.ParseInput(t.Context(), f.repo.request, dto.RunPayload{})
		if err != nil {
			t.Fatal(err)
		}
		if p.Jar == nil || p.In.Jar != p.Jar {
			t.Fatalf("jar do preparo = %v, do pedido = %v; quer o mesmo, e não nulo", p.Jar, p.In.Jar)
		}
		stored, err := p.Jar.CookiesFor("http://alvo.test/")
		if err != nil || len(stored) != 1 || stored[0].Name != "sessao" || stored[0].Value != "abc" {
			t.Errorf("o jar partiu de %+v (%v), quer o cookie guardado da coleção", stored, err)
		}
		f.assertCalls(t, "GetCollection c1", "ListJarCookies c1", "FolderChain p1", "GetGlobals")
	})

	t.Run("ligado pelo corpo, numa execução avulsa", func(t *testing.T) {
		f := newFixture(nil)
		p, err := f.svc.ParseInput(t.Context(), &collection.Request{Name: "Avulsa"}, dto.RunPayload{Options: []byte(`{"cookieJar":true}`)})
		if err != nil {
			t.Fatal(err)
		}
		if p.Jar == nil || p.In.Jar != p.Jar {
			t.Errorf("jar do preparo = %v, do pedido = %v; quer o mesmo, e não nulo", p.Jar, p.In.Jar)
		}
		f.assertCalls(t, "GetGlobals")
	})

	t.Run("ligado pela requisição", func(t *testing.T) {
		f := newFixture(nil)
		f.repo.request.Options = collection.RequestOptions{CookieJar: new(true)}
		p, err := f.svc.ParseInput(t.Context(), f.repo.request, dto.RunPayload{})
		if err != nil {
			t.Fatal(err)
		}
		if p.Jar == nil {
			t.Error("a requisição ligou os cookies, e o preparo veio sem jar")
		}
		f.assertCalls(t, "GetCollection c1", "ListJarCookies c1", "FolderChain p1", "GetGlobals")
	})
}

func TestParseInputAppliesTrustPolicy(t *testing.T) {
	cases := []struct {
		name        string
		origin      string // a origem da coleção
		adhoc       bool
		skipScripts bool // o que o corpo pede
		policy      engine.Policy
		globals     bool // as globais foram lidas e entraram no contexto
	}{
		{name: "confiável", policy: engine.Policy{}, globals: true},
		{name: "confiável, sem scripts a pedido", skipScripts: true, policy: engine.Policy{SkipScripts: true}, globals: true},
		{name: "do agente", origin: collection.OriginMCP, policy: engine.Policy{SkipScripts: true, NoGlobals: true}},
		{name: "do agente, sem scripts a pedido", origin: collection.OriginMCP, skipScripts: true, policy: engine.Policy{SkipScripts: true, NoGlobals: true}},
		{name: "avulsa", adhoc: true, policy: engine.Policy{}, globals: true},
		{name: "avulsa, sem scripts a pedido", adhoc: true, skipScripts: true, policy: engine.Policy{SkipScripts: true}, globals: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(nil)
			f.repo.collection.Origin = tc.origin
			req := f.repo.request
			if tc.adhoc {
				req = &collection.Request{Name: "Avulsa"}
			}
			p, err := f.svc.ParseInput(t.Context(), req, dto.RunPayload{SkipScripts: tc.skipScripts})
			if err != nil {
				t.Fatal(err)
			}
			if p.In.Policy != tc.policy {
				t.Errorf("política = %+v, quer %+v", p.In.Policy, tc.policy)
			}
			if read := slices.Contains(f.calls, "GetGlobals"); read != tc.globals {
				t.Errorf("leu as globais: %v, quer %v", read, tc.globals)
			}
			if has := len(p.In.Context.Globals) > 0; has != tc.globals {
				t.Errorf("globais no contexto: %v, quer %v", has, tc.globals)
			}
		})
	}
}

func TestPrepare(t *testing.T) {
	t.Run("de uma coleção", func(t *testing.T) {
		f := newFixture(nil)
		p, err := f.svc.Prepare(t.Context(), f.repo.request, dto.RunPayload{EnvironmentID: "e1"})
		if err != nil {
			t.Fatal(err)
		}
		if p.Spec.URL != "http://alvo.test/montada" {
			t.Errorf("requisição montada = %+v, quer a do engine", p.Spec)
		}
		if f.engine.tokenCollection != "c1" {
			t.Errorf("coleção do token no contexto = %q, quer c1", f.engine.tokenCollection)
		}
		if f.engine.received.Request != f.repo.request || p.Collection != f.repo.collection || p.Environment != f.repo.environment {
			t.Errorf("o engine recebeu %+v; preparo = %+v", f.engine.received.Request, p)
		}
		// Montar não é executar: nada é contado nem gravado.
		f.assertCalls(t, "GetCollection c1", "FolderChain p1", "GetEnvironment e1", "GetGlobals", "Prepare Salva")
	})

	t.Run("avulsa", func(t *testing.T) {
		f := newFixture(nil)
		// Um contexto que já veio marcado com outra coleção: vale a da
		// requisição, que aqui é nenhuma.
		ctx := oauth2.WithTokenCollection(t.Context(), "de-fora")
		if _, err := f.svc.Prepare(ctx, &collection.Request{Name: "Avulsa"}, dto.RunPayload{}); err != nil {
			t.Fatal(err)
		}
		if f.engine.tokenCollection != "" {
			t.Errorf("coleção do token no contexto = %q, quer a da avulsa (vazia)", f.engine.tokenCollection)
		}
	})

	t.Run("o que ParseInput recusa não chega ao engine", func(t *testing.T) {
		f := newFixture(map[string]error{"GetCollection": shared.ErrNotFound})
		p, err := f.svc.Prepare(t.Context(), f.repo.request, dto.RunPayload{})
		assertFailure(t, err, apperr.NotFound, "buscar coleção: não encontrado")
		if p != nil {
			t.Errorf("recusado, e devolveu %+v", p)
		}
		f.assertCalls(t, "GetCollection c1")
	})

	t.Run("a recusa do engine é entrada inválida", func(t *testing.T) {
		f := newFixture(map[string]error{"Prepare": engine.ErrNoRequest})
		p, err := f.svc.Prepare(t.Context(), f.repo.request, dto.RunPayload{})
		assertFailure(t, err, apperr.InvalidInput, "informe a requisição a executar")
		if p != nil {
			t.Errorf("recusado, e devolveu %+v", p)
		}
	})

	t.Run("a falha do engine volta sem tipo", func(t *testing.T) {
		failure := errors.New("auth mal configurada")
		f := newFixture(map[string]error{"Prepare": failure})
		_, err := f.svc.Prepare(t.Context(), f.repo.request, dto.RunPayload{})
		if err != failure || !isUnclassified(err) {
			t.Errorf("erro = %v, quer o do engine, sem tipo", err)
		}
	})
}

func TestExecute(t *testing.T) {
	f := newFixture(nil)
	in := engine.Input{
		Request: &collection.Request{Name: "Direta"},
		Context: engine.Context{Collection: &collection.Collection{ID: "c9"}},
		Locals:  map[string]string{"capturada": "1"},
	}
	res, err := f.svc.Execute(oauth2.WithTokenCollection(t.Context(), "de-fora"), in)
	if err != nil || res != f.engine.result {
		t.Errorf("Execute = %+v, %v; quer o resultado do engine", res, err)
	}
	if f.engine.tokenCollection != "c9" {
		t.Errorf("coleção do token no contexto = %q, quer c9", f.engine.tokenCollection)
	}
	if !reflect.DeepEqual(f.engine.received, in) {
		t.Errorf("o engine recebeu %+v, quer o pedido como veio", f.engine.received)
	}
	f.assertCalls(t, "Execute Direta")

	in.Context.Collection = nil
	if _, err := f.svc.Execute(oauth2.WithTokenCollection(t.Context(), "de-fora"), in); err != nil {
		t.Fatal(err)
	}
	if f.engine.tokenCollection != "" {
		t.Errorf("sem coleção, o contexto ficou marcado com %q", f.engine.tokenCollection)
	}

	// A falha volta como o engine a devolveu: quem chama é que a classifica.
	f = newFixture(map[string]error{"Execute": engine.ErrNoRequest})
	res, err = f.svc.Execute(t.Context(), in)
	if err != engine.ErrNoRequest || res != nil || !isUnclassified(err) {
		t.Errorf("Execute com falha = %+v, %v; quer o erro do engine, cru", res, err)
	}
}

func TestSaveCookies(t *testing.T) {
	const url = "http://alvo.test/"
	old := execution.JarCookie{Domain: "alvo.test", Path: "/", Name: "velho", Value: "1", HostOnly: true}
	// modifiedJar devolve um jar que ganhou um cookie e perdeu outro.
	modifiedJar := func(t *testing.T) *httpclient.Jar {
		t.Helper()
		jar := httpclient.NewJar([]execution.JarCookie{old})
		if err := jar.SetCookie(url, execution.JarCookie{Name: "novo", Value: "2"}); err != nil {
			t.Fatal(err)
		}
		expired := shared.NewTimestamp(time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC))
		if err := jar.SetCookie(url, execution.JarCookie{Name: "velho", Expires: expired}); err != nil {
			t.Fatal(err)
		}
		return jar
	}
	col := &collection.Collection{ID: "c1"}

	t.Run("grava o que mudou", func(t *testing.T) {
		f := newFixture(nil)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		f.svc.SaveCookies(ctx, &PreparedRun{Jar: modifiedJar(t), Collection: col})
		f.assertCalls(t, "SaveJarCookies c1 gravar=1 apagar=1")
		if len(f.repo.savedCookies) != 1 || f.repo.savedCookies[0].Name != "novo" ||
			len(f.repo.deletedCookies) != 1 || f.repo.deletedCookies[0].Name != "velho" {
			t.Errorf("gravados = %+v, apagados = %+v", f.repo.savedCookies, f.repo.deletedCookies)
		}
		// A gravação não morre com o pedido.
		if len(f.canceled) != 0 {
			t.Errorf("a gravação recebeu o contexto cancelado de quem pediu: %q", f.canceled)
		}
		if f.warnings() != 0 {
			t.Errorf("aviso sem falha:\n%s", f.log)
		}
	})

	t.Run("sem jar ou sem coleção", func(t *testing.T) {
		f := newFixture(nil)
		f.svc.SaveCookies(t.Context(), &PreparedRun{Collection: col})
		f.svc.SaveCookies(t.Context(), &PreparedRun{Jar: modifiedJar(t)})
		f.svc.SaveCookies(t.Context(), &PreparedRun{})
		f.assertCalls(t)
	})

	t.Run("a falha só avisa", func(t *testing.T) {
		f := newFixture(map[string]error{"SaveJarCookies": errors.New("disco cheio")})
		f.svc.SaveCookies(t.Context(), &PreparedRun{Jar: modifiedJar(t), Collection: col})
		if f.warnings() != 1 || !strings.Contains(f.log.String(), "disco cheio") {
			t.Errorf("quer um aviso com a causa; o log:\n%s", f.log)
		}
	})
}

func TestSaveVariables(t *testing.T) {
	mutations := []engine.Mutation{
		{Scope: engine.ScopeGlobals, Key: "g1", Value: "1"},
		{Scope: engine.ScopeEnvironment, Key: "e1", Value: "2"},
		{Scope: engine.ScopeCollection, Key: "c1", Value: "3"},
		{Scope: engine.ScopeEnvironment, Key: "e2", Unset: true, Value: "ignorado"},
		{Scope: engine.ScopeCollection, Key: "c2", Value: ""},
		{Scope: "local", Key: "some", Value: "x"},
	}
	col, env := &collection.Collection{ID: "col"}, &environment.Environment{ID: "amb"}

	t.Run("os três escopos", func(t *testing.T) {
		f := newFixture(nil)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		f.svc.SaveVariables(ctx, &PreparedRun{Collection: col, Environment: env}, mutations)
		f.assertCalls(t,
			"MesclarVariaveisColecao col [c1=3+ c2=+]",
			"MesclarVariaveisAmbiente amb [e1=2+ -e2]",
			"MesclarVariaveisGlobais [g1=1+]",
		)
		if len(f.canceled) != 0 {
			t.Errorf("a gravação recebeu o contexto cancelado de quem pediu: %q", f.canceled)
		}
	})

	t.Run("sem coleção e sem ambiente só as globais", func(t *testing.T) {
		f := newFixture(nil)
		f.svc.SaveVariables(t.Context(), &PreparedRun{}, mutations)
		f.assertCalls(t, "MesclarVariaveisGlobais [g1=1+]")
	})

	t.Run("nenhuma mudança", func(t *testing.T) {
		f := newFixture(nil)
		f.svc.SaveVariables(t.Context(), &PreparedRun{Collection: col, Environment: env}, nil)
		f.assertCalls(t)
	})

	t.Run("só o escopo que mudou", func(t *testing.T) {
		f := newFixture(nil)
		f.svc.SaveVariables(t.Context(), &PreparedRun{Collection: col, Environment: env},
			[]engine.Mutation{{Scope: engine.ScopeEnvironment, Key: "token", Value: "abc"}})
		f.assertCalls(t, "MesclarVariaveisAmbiente amb [token=abc+]")
	})

	t.Run("a falha de um escopo avisa e não para os outros", func(t *testing.T) {
		f := newFixture(map[string]error{
			"MesclarVariaveisColecao": errors.New("disco cheio"), "MesclarVariaveisGlobais": errors.New("banco trancado"),
		})
		f.svc.SaveVariables(t.Context(), &PreparedRun{Collection: col, Environment: env}, mutations)
		if n := len(f.calls); n != 3 {
			t.Errorf("%d escopos tentados, quer os 3: %q", n, f.calls)
		}
		log := f.log.String()
		if f.warnings() != 2 || !strings.Contains(log, "scope=collection") || !strings.Contains(log, "scope=globals") ||
			!strings.Contains(log, "disco cheio") || !strings.Contains(log, "banco trancado") {
			t.Errorf("quer um aviso por escopo que falhou, com o escopo e a causa; o log:\n%s", log)
		}
	})

	t.Run("a falha do ambiente avisa com o escopo dele", func(t *testing.T) {
		f := newFixture(map[string]error{"MesclarVariaveisAmbiente": errors.New("ambiente trancado")})
		f.svc.SaveVariables(t.Context(), &PreparedRun{Collection: col, Environment: env}, mutations)
		if n := len(f.calls); n != 3 {
			t.Errorf("%d escopos tentados, quer os 3: %q", n, f.calls)
		}
		log := f.log.String()
		if f.warnings() != 1 || !strings.Contains(log, "scope=environment") || !strings.Contains(log, "ambiente trancado") {
			t.Errorf("quer um aviso só, o do ambiente, com o escopo e a causa; o log:\n%s", log)
		}
	})
}

func TestRecordHistory(t *testing.T) {
	resp := &execution.Response{
		Status: 201, DurationMS: 42.5, Size: 99,
		Request: execution.ExecutedRequest{Method: "POST", URL: "http://alvo.test/enviada"},
	}

	t.Run("de uma requisição salva", func(t *testing.T) {
		f := newFixture(nil)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		f.svc.RecordHistory(ctx, &collection.Request{ID: "r1", Name: "Criar", URL: "{{base}}/crua"}, resp, "POST")
		if len(f.repo.history) != 1 {
			t.Fatalf("%d entradas no histórico, quer 1", len(f.repo.history))
		}
		h := f.repo.history[0]
		id := "r1"
		want := &execution.HistoryEntry{
			RequestID: &id, Name: "Criar", Method: "POST", URL: "http://alvo.test/enviada",
			Status: 201, DurationMS: 42.5, Size: 99, Response: resp,
		}
		if !reflect.DeepEqual(h, want) {
			t.Errorf("entrada = %+v\nquer      %+v", h, want)
		}
		if h.Response != resp {
			t.Error("a resposta guardada não é a da execução")
		}
		if len(f.canceled) != 0 {
			t.Errorf("a gravação recebeu o contexto cancelado de quem pediu: %q", f.canceled)
		}
	})

	t.Run("avulsa, com o método de quem chama", func(t *testing.T) {
		f := newFixture(nil)
		f.svc.RecordHistory(t.Context(), &collection.Request{Name: "Sessão"}, resp, "WS")
		h := f.repo.history[0]
		if h.RequestID != nil || h.Method != "WS" || h.Name != "Sessão" {
			t.Errorf("entrada = %+v, quer sem requisição e com o método WS", h)
		}
	})

	t.Run("a falha só avisa", func(t *testing.T) {
		f := newFixture(map[string]error{"AddHistory": errors.New("disco cheio")})
		f.svc.RecordHistory(t.Context(), &collection.Request{Name: "x"}, resp, "GET")
		if f.warnings() != 1 || !strings.Contains(f.log.String(), "disco cheio") {
			t.Errorf("quer um aviso com a causa; o log:\n%s", f.log)
		}
	})
}

func TestWriteFailureDoesNotInvalidateExecution(t *testing.T) {
	disk := errors.New("disco cheio")
	f := newFixture(map[string]error{"SaveJarCookies": disk, "MesclarVariaveisColecao": disk, "AddHistory": disk})
	f.repo.collection.Options.CookieJar = true
	f.engine.result.Mutations = []engine.Mutation{{Scope: engine.ScopeCollection, Key: "a", Value: "1"}}
	resp, err := f.svc.Saved(t.Context(), f.repo.request, dto.RunPayload{}, nil)
	if err != nil || resp != f.engine.result.Response {
		t.Errorf("Saved = %+v, %v; quer a resposta do engine, sem erro", resp, err)
	}
	if f.warnings() != 3 {
		t.Errorf("%d avisos, quer um por gravação que falhou:\n%s", f.warnings(), f.log)
	}
	if f.counter.total != 1 {
		t.Errorf("execuções contadas = %d, quer 1", f.counter.total)
	}
}

func TestWithTimeout(t *testing.T) {
	defaultTimeout := collection.DefaultRunOptions().TimeoutSeconds
	for input, want := range map[int]int{0: defaultTimeout, -5: defaultTimeout, 1: 1, 45: 45, 90: 90, 3600: 3600} {
		opts := collection.RunOptions{TimeoutSeconds: input, SkipTLSVerify: true, HTTPVersion: "http2", CookieJar: true}
		got := WithTimeout(opts)
		if got.TimeoutSeconds != want {
			t.Errorf("WithTimeout(%d) = %d, quer %d", input, got.TimeoutSeconds, want)
		}
		opts.TimeoutSeconds = got.TimeoutSeconds
		if got != opts {
			t.Errorf("WithTimeout(%d) mexeu em outra opção: %+v", input, got)
		}
	}
}

func TestMapEngineError(t *testing.T) {
	rejections := []error{
		engine.ErrEnvironmentFromOtherCollection,
		engine.ErrNoRequest,
		fmt.Errorf("passo 2: %w", engine.ErrNoRequest),
	}
	for _, rejection := range rejections {
		err := MapEngineError(rejection)
		assertFailure(t, err, apperr.InvalidInput, rejection.Error())
		if !errors.Is(err, rejection) {
			t.Errorf("a causa se perdeu: %v", err)
		}
	}
	other := errors.New("conexão recusada")
	if err := MapEngineError(other); err != other || !isUnclassified(err) {
		t.Errorf("MapEngineError(outro) = %v, quer o próprio erro, sem tipo", err)
	}
	// O erro que já veio classificado fica com o tipo que tinha.
	forbidden := apperr.Fail(apperr.Forbidden, errors.New("não pode"))
	if err := MapEngineError(forbidden); err != forbidden {
		t.Errorf("MapEngineError(classificado) = %v, quer o próprio erro", err)
	}
	if err := MapEngineError(nil); err != nil {
		t.Errorf("MapEngineError(nil) = %v", err)
	}
}

func TestOverrideOptions(t *testing.T) {
	for _, empty := range [][]byte{nil, {}} {
		if fn := overrideOptions(empty); fn != nil {
			t.Errorf("overrideOptions(%q) devolveu uma sobreposição", empty)
		}
	}

	base := collection.RunOptions{TimeoutSeconds: 30, FollowRedirects: true, HTTPVersion: "auto"}
	opts := base
	if err := overrideOptions([]byte(`{"timeoutSeconds":5,"skipTlsVerify":true}`))(&opts); err != nil {
		t.Fatal(err)
	}
	if want := (collection.RunOptions{TimeoutSeconds: 5, FollowRedirects: true, SkipTLSVerify: true, HTTPVersion: "auto"}); opts != want {
		t.Errorf("opções = %+v, quer %+v", opts, want)
	}

	rejections := map[string]string{
		`{"timeout":5}`:           `opções inválidas: json: unknown field "timeout"`,
		`{"followRedirects":"s"}`: "opções inválidas: json: cannot unmarshal string into Go struct field RunOptions.followRedirects of type bool",
		`[1]`:                     "opções inválidas: json: cannot unmarshal array into Go value of type collection.RunOptions",
		`{"timeoutSeconds":`:      "opções inválidas: unexpected EOF",
	}
	for raw, want := range rejections {
		opts := base
		err := overrideOptions([]byte(raw))(&opts)
		if err == nil || err.Error() != want {
			t.Errorf("overrideOptions(%s) = %v, quer %q", raw, err, want)
		}
	}
}

func TestRepositoryErrors(t *testing.T) {
	ctx := t.Context()
	disk := errors.New("disco cheio")
	// parse chama ParseInput com a requisição salva do cenário, um ambiente e a
	// coleção guardando cookies: todas as leituras acontecem.
	parse := func(f *fixture) error {
		f.repo.collection.Options.CookieJar = true
		_, err := f.svc.ParseInput(ctx, f.repo.request, dto.RunPayload{EnvironmentID: "e1"})
		return err
	}
	cases := []struct {
		name   string // o método do serviço, e onde ele falha
		method string // o método do colaborador que falha
		prefix string // o começo da mensagem
		call   func(*fixture) error
		calls  []string // o que os colaboradores receberam até a falha
	}{
		{
			"GetRequest", "GetRequest", "buscar requisição",
			func(f *fixture) error { _, err := f.svc.GetRequest(ctx, "r1"); return err },
			[]string{"GetRequest r1"},
		},
		{"ParseInput: a coleção", "GetCollection", "buscar coleção", parse, []string{"GetCollection c1"}},
		{
			"ParseInput: os cookies", "ListJarCookies", "carregar os cookies guardados", parse,
			[]string{"GetCollection c1", "ListJarCookies c1"},
		},
		{
			"ParseInput: as pastas", "FolderChain", "buscar pastas", parse,
			[]string{"GetCollection c1", "ListJarCookies c1", "FolderChain p1"},
		},
		{
			"ParseInput: o ambiente", "GetEnvironment", "buscar ambiente", parse,
			[]string{"GetCollection c1", "ListJarCookies c1", "FolderChain p1", "GetEnvironment e1"},
		},
		{
			"ParseInput: as globais", "GetGlobals", "buscar variáveis globais", parse,
			[]string{"GetCollection c1", "ListJarCookies c1", "FolderChain p1", "GetEnvironment e1", "GetGlobals"},
		},
		{
			// O serviço dos arquivos devolve o erro do repositório cru, e é
			// aqui que ele ganha contexto e tipo.
			"Saved: os arquivos do corpo", "Resolve", "carregar os arquivos do corpo",
			func(f *fixture) error {
				_, err := f.svc.Saved(ctx, f.repo.request, dto.RunPayload{}, nil)
				return err
			},
			[]string{"GetCollection c1", "FolderChain p1", "GetGlobals", "Resolve []"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(map[string]error{tc.method: shared.ErrNotFound})
			assertFailure(t, tc.call(f), apperr.NotFound, tc.prefix+": não encontrado")
			f.assertCalls(t, tc.calls...)

			f = newFixture(map[string]error{tc.method: disk})
			err := tc.call(f)
			assertFailure(t, err, apperr.Internal, tc.prefix+": disco cheio")
			if !errors.Is(err, disk) {
				t.Errorf("a causa se perdeu: %v", err)
			}
		})
	}
}
