package codegen

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/codegen"
	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

func TestGetRequest(t *testing.T) {
	c := newScenario(nil)
	got, err := c.svc.GetRequest(t.Context(), "r1")
	if err != nil {
		t.Fatal(err)
	}
	if got != c.repo.saved {
		t.Errorf("requisição = %+v, quer a mesma que o banco devolveu", got)
	}
	assertCalls(t, c.callLog, "repo.GetRequest r1")
}

func TestRepositoryErrors(t *testing.T) {
	cases := []struct {
		name   string
		call   func(s *Service) error
		ctxMsg string
		calls  []string
	}{
		{
			name: "a busca de antes do corpo da exportação",
			call: func(s *Service) error {
				req, err := s.GetRequest(t.Context(), "r1")
				if req != nil {
					t.Errorf("a busca que falhou devolveu %+v", req)
				}
				return err
			},
			ctxMsg: "buscar requisição", calls: []string{"repo.GetRequest r1"},
		},
		{
			name: "a busca da requisição salva de que se quer o código",
			call: func(s *Service) error {
				_, err := s.Generate(t.Context(), dto.CodegenPayload{Target: "curl", RequestID: "r1"})
				return err
			},
			ctxMsg: "buscar requisição", calls: []string{"repo.GetRequest r1"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newScenario(map[string]error{"repo.GetRequest": shared.ErrNotFound})
			assertFailure(t, tc.call(c.svc), apperr.NotFound, tc.ctxMsg+": não encontrado")
			assertCalls(t, c.callLog, tc.calls...)

			c = newScenario(map[string]error{"repo.GetRequest": errDB})
			err := tc.call(c.svc)
			assertFailure(t, err, apperr.Internal, tc.ctxMsg+": disco cheio")
			if !errors.Is(err, errDB) {
				t.Errorf("a causa não está na cadeia de %v", err)
			}
			assertCalls(t, c.callLog, tc.calls...)
		})
	}
}

func TestExportCurlSelectsRequest(t *testing.T) {
	noHistory := false
	draftFolder := "outra-pasta"
	full := dto.RunPayload{
		CollectionID: "do-corpo", EnvironmentID: "e1", Options: json.RawMessage(`{"timeoutSeconds":5}`),
		SaveHistory: &noHistory, Stream: true, SkipScripts: true,
	}
	const fullSuffix = ` coleção="do-corpo" ambiente="e1" opções={"timeoutSeconds":5} histórico=false stream=true semScripts=true`

	t.Run("a salva", func(t *testing.T) {
		c := newScenario(nil)
		saved := c.repo.saved
		got, err := c.svc.ExportCurl(t.Context(), saved, full)
		if err != nil {
			t.Fatal(err)
		}
		assertCalls(t, c.callLog,
			`execucao.Preparar id="r1" coleção="c1" pasta=p1 nome="Salva" GET https://api.exemplo.com/salva | rascunho=nenhum`+fullSuffix,
			`arquivos.Resolve modo="" ids=[]`, `runner.Resolve GET https://api.exemplo.com/salva arquivos=[]`)
		if c.exec.received != saved {
			t.Error("o preparo recebeu outra requisição, e não a que a exportação recebeu")
		}
		if want := "curl 'https://api.exemplo.com/salva'\n"; got.Command != want || got.Notes != nil {
			t.Errorf("exportado = %+v, quer o comando %q sem nota", got, want)
		}
	})

	t.Run("o rascunho por cima da salva", func(t *testing.T) {
		c := newScenario(nil)
		saved := c.repo.saved
		withDraft := full
		withDraft.Request = &collection.Request{ID: "do-rascunho", CollectionID: "outra", FolderID: &draftFolder, Name: "Rascunho", Method: "DELETE", URL: "https://api.exemplo.com/rascunho"}
		got, err := c.svc.ExportCurl(t.Context(), saved, withDraft)
		if err != nil {
			t.Fatal(err)
		}
		assertCalls(t, c.callLog,
			`execucao.Preparar id="r1" coleção="c1" pasta=p1 nome="Rascunho" DELETE https://api.exemplo.com/rascunho | rascunho="Rascunho"`+fullSuffix,
			`arquivos.Resolve modo="" ids=[]`, `runner.Resolve DELETE https://api.exemplo.com/rascunho arquivos=[]`)
		if *saved.FolderID != "p1" || saved.Name != "Salva" || saved.URL != "https://api.exemplo.com/salva" {
			t.Errorf("a requisição salva foi alterada: %+v", saved)
		}
		if r := withDraft.Request; r.ID != "do-rascunho" || r.CollectionID != "outra" || r.FolderID != &draftFolder {
			t.Errorf("o rascunho do corpo foi alterado: %+v", r)
		}
		if c.exec.received == withDraft.Request || c.exec.received == saved {
			t.Error("o preparo recebeu o rascunho ou a salva, e não a cópia com a identidade trocada")
		}
		if want := "curl --request DELETE 'https://api.exemplo.com/rascunho'\n"; got.Command != want {
			t.Errorf("comando = %q, quer %q", got.Command, want)
		}
	})

	t.Run("a salva sem pasta", func(t *testing.T) {
		c := newScenario(nil)
		saved := &collection.Request{ID: "r2", CollectionID: "c1", Name: "Na raiz", Method: "GET", URL: "https://api.exemplo.com/raiz"}
		draft := &collection.Request{Name: "Rascunho", Method: "GET", URL: "https://api.exemplo.com/rascunho", FolderID: &draftFolder}
		if _, err := c.svc.ExportCurl(t.Context(), saved, dto.RunPayload{Request: draft}); err != nil {
			t.Fatal(err)
		}
		assertCalls(t, c.callLog,
			`execucao.Preparar id="r2" coleção="c1" pasta=nenhuma nome="Rascunho" GET https://api.exemplo.com/rascunho | rascunho="Rascunho" coleção="" ambiente="" opções= histórico=ausente stream=false semScripts=false`,
			`arquivos.Resolve modo="" ids=[]`, `runner.Resolve GET https://api.exemplo.com/rascunho arquivos=[]`)
	})
}

func TestExportCurlPassesResolvedSnapshotAndOptions(t *testing.T) {
	c := newScenario(nil)
	c.repo.saved.Method = "POST"
	c.repo.saved.Body = collection.Body{Mode: collection.BodyBinary, FileID: "f1"}
	c.exec.options = collection.RunOptions{TimeoutSeconds: 30, FollowRedirects: true, SkipTLSVerify: true, HTTPVersion: "http2"}
	c.runner.headers = []httpclient.Header{{Name: "Authorization", Value: "Bearer do-ambiente"}}
	c.runner.body = httpclient.ResolvedBody{Mode: collection.BodyBinary, FileID: "f1", FileName: "dados.bin"}
	c.runner.warnings = []string{"o retrato sai sem a credencial"}

	got, err := c.svc.ExportCurl(i18n.WithLocale(t.Context(), i18n.En), c.repo.saved, dto.RunPayload{})
	if err != nil {
		t.Fatal(err)
	}
	assertCalls(t, c.callLog,
		`execucao.Preparar id="r1" coleção="c1" pasta=p1 nome="Salva" POST https://api.exemplo.com/salva | rascunho=nenhum coleção="" ambiente="" opções= histórico=ausente stream=false semScripts=false`,
		`arquivos.Resolve modo="binary" ids=[f1]`, `runner.Resolve POST https://api.exemplo.com/salva arquivos=[f1=f1.bin]`)
	want := generated(t, "curl", codegen.Request{
		Method: "POST", URL: "https://api.exemplo.com/salva",
		Headers: []codegen.Header{{Name: "Authorization", Value: "Bearer do-ambiente"}},
		Body:    codegen.Body{Kind: codegen.BodyBinary, BinaryPath: "dados.bin"},
	}, codegen.Options{TimeoutSeconds: 30, FollowRedirects: true, SkipTLSVerify: true, HTTPVersion: "http2", Locale: i18n.En})
	if got.Command != want {
		t.Errorf("comando =\n%s\nquer\n%s", got.Command, want)
	}
	notes := []string{
		"o retrato sai sem a credencial",
		`The body is the file "dados.bin", stored in Resqui: replace it with its path on your machine.`,
	}
	if !slices.Equal(got.Notes, notes) {
		t.Errorf("notas = %q\nquer  %q", got.Notes, notes)
	}
}

func TestExportCurlRejectsInOrder(t *testing.T) {
	const (
		fromSaved = `execucao.Preparar id="r1" coleção="c1" pasta=p1 nome="Salva" GET https://api.exemplo.com/salva | rascunho=nenhum coleção="" ambiente="" opções= histórico=ausente stream=false semScripts=false`
		noFiles   = `arquivos.Resolve modo="" ids=[]`
		resolve   = `runner.Resolve GET https://api.exemplo.com/salva arquivos=[]`
	)
	cases := []struct {
		name     string
		failures map[string]error
		snapshot func(*fakeResolver)
		kind     apperr.Kind
		msg      string
		sentinel error
		calls    []string
	}{
		{
			name:     "o preparo recusa",
			failures: map[string]error{"execucao.Preparar": apperr.Fail(apperr.NotFound, errors.New("buscar ambiente: não encontrado"))},
			kind:     apperr.NotFound, msg: "buscar ambiente: não encontrado",
			calls: []string{fromSaved},
		},
		{
			name:     "um arquivo do corpo sumiu",
			failures: map[string]error{"arquivos.Resolve": shared.ErrNotFound},
			kind:     apperr.NotFound, msg: "carregar os arquivos do corpo: não encontrado",
			calls: []string{fromSaved, noFiles},
		},
		{
			name:     "o banco falha ao carregar os arquivos",
			failures: map[string]error{"arquivos.Resolve": errDB},
			kind:     apperr.Internal, msg: "carregar os arquivos do corpo: disco cheio", sentinel: errDB,
			calls: []string{fromSaved, noFiles},
		},
		{
			name:     "o runner não monta a requisição",
			failures: map[string]error{"runner.Resolve": errors.New("a URL não se monta")},
			kind:     apperr.InvalidInput, msg: "a URL não se monta",
			calls: []string{fromSaved, noFiles, resolve},
		},
		{
			name: "o cURL não consegue escrever a requisição",
			snapshot: func(r *fakeResolver) {
				r.body = httpclient.ResolvedBody{Mode: collection.BodyMultipart, Fields: []httpclient.ResolvedField{{Name: "a=b", Value: "1"}}}
			},
			kind: apperr.Unprocessable,
			msg: generatorRejection(t, "curl", codegen.Request{Method: "GET", URL: "https://api.exemplo.com/salva",
				Body: codegen.Body{Kind: codegen.BodyMultipart, Fields: []codegen.Field{{Name: "a=b", Value: "1"}}}}),
			sentinel: codegen.ErrUnsupported,
			calls:    []string{fromSaved, noFiles, resolve},
		},
		{
			name: "o gerador recusa a entrada",
			snapshot: func(r *fakeResolver) {
				r.headers = []httpclient.Header{{Name: "X-Ruim", Value: "com\nquebra"}}
			},
			kind: apperr.InvalidInput,
			msg: generatorRejection(t, "curl", codegen.Request{Method: "GET", URL: "https://api.exemplo.com/salva",
				Headers: []codegen.Header{{Name: "X-Ruim", Value: "com\nquebra"}}}),
			calls: []string{fromSaved, noFiles, resolve},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newScenario(tc.failures)
			if tc.snapshot != nil {
				tc.snapshot(c.runner)
			}
			got, err := c.svc.ExportCurl(t.Context(), c.repo.saved, dto.RunPayload{})
			assertFailure(t, err, tc.kind, tc.msg)
			if tc.sentinel != nil && !errors.Is(err, tc.sentinel) {
				t.Errorf("a causa (%v) não está na cadeia de %v", tc.sentinel, err)
			}
			if got.Command != "" || got.Notes != nil {
				t.Errorf("a recusa devolveu um resultado: %+v", got)
			}
			assertCalls(t, c.callLog, tc.calls...)
		})
	}
}
