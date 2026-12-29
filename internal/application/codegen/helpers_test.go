package codegen

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/codegen"
	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/application/run"
	"github.com/lasfh/resqui/internal/domain/collection"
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
	name, _, _ := strings.Cut(call, " ")
	return d.failures[name]
}

var savedFolderID = "p1"

func savedRequest() *collection.Request {
	return &collection.Request{ID: "r1", CollectionID: "c1", FolderID: &savedFolderID, Name: "Salva", Method: "GET", URL: "https://api.exemplo.com/salva"}
}

type fakeRepo struct {
	*callLog
	saved *collection.Request
}

func (r *fakeRepo) GetRequest(ctx context.Context, id string) (*collection.Request, error) {
	if err := r.record(ctx, "repo.GetRequest %s", id); err != nil {
		return nil, err
	}
	return r.saved, nil
}

func summarizeRequest(req *collection.Request) string {
	folder := "nenhuma"
	if req.FolderID != nil {
		folder = *req.FolderID
	}
	return fmt.Sprintf("id=%q coleção=%q pasta=%s nome=%q %s %s", req.ID, req.CollectionID, folder, req.Name, req.Method, req.URL)
}

func summarizePayload(payload dto.RunPayload) string {
	draft := "nenhum"
	if payload.Request != nil {
		draft = fmt.Sprintf("%q", payload.Request.Name)
	}
	history := "ausente"
	if payload.SaveHistory != nil {
		history = fmt.Sprint(*payload.SaveHistory)
	}
	return fmt.Sprintf("rascunho=%s coleção=%q ambiente=%q opções=%s histórico=%s stream=%t semScripts=%t",
		draft, payload.CollectionID, payload.EnvironmentID, string(payload.Options), history, payload.Stream, payload.SkipScripts)
}

type fakeRunPreparer struct {
	*callLog
	options   collection.RunOptions
	jar       *httpclient.Jar
	inherited collection.Auth
	received  *collection.Request
}

func (e *fakeRunPreparer) Prepare(ctx context.Context, req *collection.Request, payload dto.RunPayload) (*run.PreparedRun, error) {
	e.received = req
	if err := e.record(ctx, "execucao.Preparar %s | %s", summarizeRequest(req), summarizePayload(payload)); err != nil {
		return nil, err
	}
	return &run.PreparedRun{
		Options: e.options, Jar: e.jar,
		Spec: httpclient.Spec{Method: req.Method, URL: req.URL, Body: req.Body, Auth: req.Auth, CollectionAuth: e.inherited},
	}, nil
}

type fakeFiles struct {
	*callLog
}

func (a *fakeFiles) Resolve(ctx context.Context, body collection.Body) (map[string]httpclient.File, error) {
	ids := body.FileIDs()
	if err := a.record(ctx, "arquivos.Resolve modo=%q ids=%v", body.Mode, ids); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, nil
	}
	out := map[string]httpclient.File{}
	for _, id := range ids {
		out[id] = httpclient.File{Name: id + ".bin", ContentType: "application/octet-stream", Content: []byte(id)}
	}
	return out, nil
}

type fakeResolver struct {
	*callLog
	headers  []httpclient.Header
	body     httpclient.ResolvedBody
	warnings []string
	url      string
	received httpclient.Spec
}

func (r *fakeResolver) Resolve(ctx context.Context, spec httpclient.Spec) (httpclient.Resolved, error) {
	r.received = spec
	var files []string
	for id, f := range spec.Files {
		files = append(files, id+"="+f.Name)
	}
	slices.Sort(files)
	if err := r.record(ctx, "runner.Resolve %s %s arquivos=%v", spec.Method, spec.URL, files); err != nil {
		return httpclient.Resolved{}, err
	}
	resolvedURL := spec.URL
	if r.url != "" {
		resolvedURL = r.url
	}
	return httpclient.Resolved{Method: spec.Method, URL: resolvedURL, Headers: r.headers, Body: r.body, Warnings: r.warnings}, nil
}

type scenario struct {
	*callLog
	svc    *Service
	repo   *fakeRepo
	exec   *fakeRunPreparer
	files  *fakeFiles
	runner *fakeResolver
}

func newScenario(failures map[string]error) *scenario {
	d := &callLog{failures: failures}
	c := &scenario{
		callLog: d,
		repo:    &fakeRepo{callLog: d, saved: savedRequest()},
		exec:    &fakeRunPreparer{callLog: d},
		files:   &fakeFiles{callLog: d},
		runner:  &fakeResolver{callLog: d},
	}
	c.svc = NewService(c.repo, c.exec, c.files, c.runner)
	return c
}

func assertFailure(t *testing.T, err error, kind apperr.Kind, msg string) {
	t.Helper()
	if err == nil {
		t.Fatalf("sem erro, quer %q", msg)
	}
	if got := apperr.KindOf(err); got != kind {
		t.Errorf("tipo = %v, quer %v (%v)", got, kind, err)
	}
	if err.Error() != msg {
		t.Errorf("mensagem = %q, quer %q", err.Error(), msg)
	}
}

func assertCalls(t *testing.T, d *callLog, want ...string) {
	t.Helper()
	if !slices.Equal(d.calls, want) {
		t.Errorf("os dublês receberam\n  %s\nquer\n  %s", strings.Join(d.calls, "\n  "), strings.Join(want, "\n  "))
	}
}

func generated(t *testing.T, target string, req codegen.Request, opts codegen.Options) string {
	t.Helper()
	code, err := codegen.Generate(target, req, opts)
	if err != nil {
		t.Fatalf("o gerador recusou o pedido esperado pelo teste: %v", err)
	}
	return code
}

func generatorRejection(t *testing.T, target string, req codegen.Request) string {
	t.Helper()
	_, err := codegen.Generate(target, req, codegen.Options{})
	if err == nil {
		t.Fatal("o gerador aceitou o pedido que o teste esperava ver recusado")
	}
	return err.Error()
}

var errDB = errors.New("disco cheio")
