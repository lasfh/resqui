package transfer

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	svctransfer "github.com/lasfh/resqui/internal/application/transfer"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

type fakeTransferService struct {
	errs      map[string]error
	calls     []string
	contexts  []context.Context
	empty     bool
	toPostman bool
	warnings  []portable.Warning
	col       *collection.Collection
}

func (s *fakeTransferService) record(ctx context.Context, format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	s.calls = append(s.calls, call)
	s.contexts = append(s.contexts, ctx)
	method, _, _ := strings.Cut(call, " ")
	return s.errs[method]
}

func (s *fakeTransferService) methods() []string {
	names := make([]string, len(s.calls))
	for i, call := range s.calls {
		names[i], _, _ = strings.Cut(call, " ")
	}
	return names
}

func truncateBytes(value []byte) string {
	if len(value) > 100 {
		return fmt.Sprintf("%q…(%d bytes)", value[:3], len(value))
	}
	return fmt.Sprintf("%q", value)
}

func warningMessages(warnings []portable.Warning) []string {
	return portable.Messages(warnings)
}

func (s *fakeTransferService) ExportCollection(ctx context.Context, id, format string, fromMCP bool) (svctransfer.ExportedCollection, error) {
	if err := s.record(ctx, "ExportCollection %s formato=%q peloMCP=%t", id, format, fromMCP); err != nil {
		return svctransfer.ExportedCollection{}, err
	}
	switch {
	case s.empty:
		return svctransfer.ExportedCollection{}, nil
	case s.toPostman:
		return svctransfer.ExportedCollection{Filename: "Loja.postman_collection.json", Content: []byte(postmanCollection), Warnings: s.warnings}, nil
	}
	return svctransfer.ExportedCollection{
		Filename: "Loja.resqui.json",
		Document: &portable.Collection{Format: portable.Format, Name: "Loja <&> cia", Items: []portable.Node{}},
		// Formato Resqui não deve emitir avisos mesmo se presentes aqui.
		Warnings: s.warnings,
	}, nil
}

func (s *fakeTransferService) ImportCollection(ctx context.Context, raw []byte, filename, origin string, fromMCP bool) (dto.ImportResult, error) {
	if err := s.record(ctx, "ImportCollection %s arquivo=%q origem=%q peloMCP=%t", truncateBytes(raw), filename, origin, fromMCP); err != nil {
		return dto.ImportResult{}, err
	}
	if s.empty {
		return dto.ImportResult{}, nil
	}
	return dto.ImportResult{
		Collection: &collection.Collection{ID: "c1", Name: "Loja"}, Source: "postman", Folders: 1, Requests: 2,
		Warnings: warningMessages(s.warnings), WarningDetails: apperr.NonNilSlice(s.warnings),
	}, nil
}

func (s *fakeTransferService) DetectImport(ctx context.Context, raw []byte) (dto.Detection, error) {
	if err := s.record(ctx, "DetectImport %s", truncateBytes(raw)); err != nil {
		return dto.Detection{}, err
	}
	if s.empty {
		return dto.Detection{}, nil
	}
	return dto.Detection{Kind: portable.KindPostmanCollection, Name: "Loja API"}, nil
}

func (s *fakeTransferService) ImportCurl(ctx context.Context, command string) (dto.CurlImport, error) {
	if err := s.record(ctx, "ImportCurl %s", truncateBytes([]byte(command))); err != nil {
		return dto.CurlImport{}, err
	}
	if s.empty {
		return dto.CurlImport{}, nil
	}
	return dto.CurlImport{Request: collection.Request{Name: "api.exemplo.com", Method: "GET", URL: "https://api.exemplo.com"}, Warnings: warningMessages(s.warnings)}, nil
}

func (s *fakeTransferService) GetCollection(ctx context.Context, id string) (*collection.Collection, error) {
	if err := s.record(ctx, "GetCollection %s", id); err != nil {
		return nil, err
	}
	s.col = &collection.Collection{ID: id, Name: "Loja"}
	return s.col, nil
}

func (s *fakeTransferService) ImportEnvironment(ctx context.Context, col *collection.Collection, raw []byte) (dto.EnvironmentImport, error) {
	recordDesc := "outra coleção"
	switch {
	case col == nil || col != s.col:
	case !reflect.DeepEqual(col, &collection.Collection{ID: col.ID, Name: "Loja"}):
		recordDesc = "a que o GetCollection devolveu, mexida antes da hora"
	default:
		recordDesc = "a que o GetCollection devolveu"
	}
	if err := s.record(ctx, "ImportEnvironment (%s) %s", recordDesc, truncateBytes(raw)); err != nil {
		return dto.EnvironmentImport{}, err
	}
	if s.empty {
		return dto.EnvironmentImport{}, nil
	}
	return dto.EnvironmentImport{
		Environment: &environment.Environment{ID: "e1", CollectionID: "c1", Name: "Produção", Variables: []shared.KeyValue{}},
		Warnings:    warningMessages(s.warnings), WarningDetails: apperr.NonNilSlice(s.warnings),
	}, nil
}

func (s *fakeTransferService) ExportEnvironment(ctx context.Context, id string) (svctransfer.ExportedFile, error) {
	if err := s.record(ctx, "ExportEnvironment %s", id); err != nil {
		return svctransfer.ExportedFile{}, err
	}
	if s.empty {
		return svctransfer.ExportedFile{}, nil
	}
	return svctransfer.ExportedFile{Filename: "Produção.postman_environment.json", Content: []byte(postmanEnvironment)}, nil
}

func (s *fakeTransferService) ImportGlobals(ctx context.Context, raw []byte) (dto.GlobalsImport, error) {
	if err := s.record(ctx, "ImportGlobals %s", truncateBytes(raw)); err != nil {
		return dto.GlobalsImport{}, err
	}
	if s.empty {
		return dto.GlobalsImport{}, nil
	}
	return dto.GlobalsImport{
		Globals: environment.Globals{Variables: []shared.KeyValue{{Key: "host", Value: "https://api", Enabled: true}}},
		Report: dto.GlobalsReport{
			MergeReport: shared.MergeReport{Created: []string{"host"}},
			Warnings:    warningMessages(s.warnings), WarningDetails: apperr.NonNilSlice(s.warnings),
		},
	}, nil
}

func (s *fakeTransferService) ExportGlobals(ctx context.Context) (svctransfer.ExportedFile, error) {
	if err := s.record(ctx, "ExportGlobals"); err != nil {
		return svctransfer.ExportedFile{}, err
	}
	if s.empty {
		return svctransfer.ExportedFile{}, nil
	}
	return svctransfer.ExportedFile{Filename: "globais.postman_globals.json", Content: []byte(postmanGlobals)}, nil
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

// Unwrap permite que http.ResponseController alcance Flush e prazos de escrita.
func (u *singleWriter) Unwrap() http.ResponseWriter { return u.ResponseWriter }

type countedBody struct {
	reader io.Reader
	reads  int
	err    error
}

func (c *countedBody) Read(p []byte) (int, error) {
	c.reads++
	if c.err != nil {
		return 0, c.err
	}
	return c.reader.Read(p)
}

func appErr(kind apperr.Kind, text string) error { return apperr.Fail(kind, errors.New(text)) }

const (
	postmanEnvironment = "{\n\t\"name\": \"Produção\",\n\t\"_postman_variable_scope\": \"environment\"\n}"
	postmanGlobals     = "{\n\t\"name\": \"Globals\",\n\t\"_postman_variable_scope\": \"globals\"\n}"
	postmanCollection  = "{\n\t\"info\": {\"name\": \"Loja <&> cia\"}\n}"
)

const (
	detectionJSON      = `{"kind":"postman-collection","name":"Loja API"}`
	emptyDetectionJSON = `{"kind":""}`
	emptyRequestJSON   = `{"id":"","collectionId":"","folderId":null,"name":"","method":"","url":"","headers":null,"query":null,"pathVariables":null,"cookies":null,"body":{"mode":""},"auth":{"type":""},"options":{},"scripts":{},"examples":null,"position":0,"createdAt":"","updatedAt":""}`
	draftJSON          = `{"request":{"id":"","collectionId":"","folderId":null,"name":"api.exemplo.com","method":"GET","url":"https://api.exemplo.com","headers":null,"query":null,"pathVariables":null,"cookies":null,"body":{"mode":""},"auth":{"type":""},"options":{},"scripts":{},"examples":null,"position":0,"createdAt":"","updatedAt":""},"warnings":[]}`
	emptyDraftJSON     = `{"request":` + emptyRequestJSON + `,"warnings":null}`
	envJSON            = `{"environment":{"id":"e1","collectionId":"c1","name":"Produção","variables":[],"createdAt":"","updatedAt":""},"warnings":[],"warningDetails":[]}`
	emptyEnvJSON       = `{"environment":null,"warnings":null,"warningDetails":null}`
	globalsJSON        = `{"globals":{"variables":[{"key":"host","value":"https://api","enabled":true}],"updatedAt":""},"report":{"created":["host"],"warnings":[],"warningDetails":[]}}`
	emptyGlobalsJSON   = `{"globals":{"variables":null,"updatedAt":""},"report":{"warnings":null,"warningDetails":null}}`
	collectionJSON     = `{"id":"c1","name":"Loja","auth":{"type":""},"headers":null,"variables":null,"options":{"timeoutSeconds":0,"followRedirects":false,"skipTlsVerify":false,"httpVersion":"","cookieJar":false},"scripts":{},"createdAt":"","updatedAt":""}`
	importedJSON       = `{"collection":` + collectionJSON + `,"source":"postman","folders":1,"requests":2,"warnings":[],"warningDetails":[]}`
	emptyImportedJSON  = `{"collection":null,"source":"","folders":0,"requests":0,"warnings":null,"warningDetails":null}`
	documentJSON       = `{"format":"resqui/collection@2","name":"Loja \u003c\u0026\u003e cia","items":[]}`
)

var (
	twoWarnings = []portable.Warning{
		{Code: "export.environments", Path: "Pasta/Requisição", Message: "o ambiente não coube"},
		{Code: "outro.aviso", Message: "sem caminho"},
	}
	twoWarningsHeader = `[{"code":"export.environments","path":"Pasta/Requisi\u00e7\u00e3o","message":"o ambiente n\u00e3o coube"},{"code":"outro.aviso","message":"sem caminho"}]`
	twoWarningsBody   = `"warnings":["o ambiente não coube","sem caminho"],"warningDetails":[{"code":"export.environments","path":"Pasta/Requisição","message":"o ambiente não coube"},{"code":"outro.aviso","message":"sem caminho"}]`
)

const (
	errEmptyFile    = `{"error":"o arquivo enviado está vazio"}`
	errFileTooLarge = `{"error":"o arquivo passa do limite de 64 MiB"}`
	errEOF          = `{"error":"corpo inválido: unexpected EOF"}`
	errEmptyBody    = `{"error":"corpo inválido: EOF"}`
	errTooLarge     = `{"error":"o corpo passa do limite de 5 MiB"}`
)

type testCase struct {
	name       string
	serve      func(*Handler, http.ResponseWriter, *http.Request)
	method     string
	id         string
	query      string
	body       string
	client     string
	locale     i18n.Locale
	readErr    error
	errs       map[string]error
	empty      bool
	toPostman  bool
	warnings   []portable.Warning
	status     int
	wantBody   string
	raw        bool
	attachment string
	wantHeader *string
	skipRead   bool
	wantCalls  []string
	inLog      string
}

func runCases(t *testing.T, cases []testCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := &fakeTransferService{errs: c.errs, empty: c.empty, toPostman: c.toPostman, warnings: c.warnings}
			var log bytes.Buffer
			h := NewHandler(svc, slog.New(slog.NewTextHandler(&log, nil)))

			body := &countedBody{reader: strings.NewReader(c.body), err: c.readErr}
			target := "/"
			if c.query != "" {
				target += "?" + c.query
			}
			r := httptest.NewRequest(c.method, target, body)
			r.SetPathValue("id", c.id)
			if c.client != "" {
				r.Header.Set(handler.ClientHeader, c.client)
			}
			if c.locale != "" {
				r = r.WithContext(i18n.WithLocale(r.Context(), c.locale))
			}
			rec := httptest.NewRecorder()
			w := &singleWriter{ResponseWriter: rec}
			c.serve(h, w, r)

			if rec.Code != c.status {
				t.Errorf("status = %d, quer %d", rec.Code, c.status)
			}
			// Lê rec.Result().Header porque headers gravados após WriteHeader são ignorados.
			headers := rec.Result().Header
			if w.writes != 1 {
				t.Errorf("o status foi escrito %d vezes, quer 1", w.writes)
			}
			want := c.wantBody
			if !c.raw {
				want += "\n"
			}
			if got := rec.Body.String(); got != want {
				t.Errorf("corpo = %.400q\nquer   %.400q", got, want)
			}
			if got := headers.Get("Content-Type"); got != "application/json; charset=utf-8" {
				t.Errorf("Content-Type = %q, quer o do JSON", got)
			}
			lang := ""
			if c.status >= 400 {
				lang = string(cmp.Or(c.locale, i18n.PtBR))
			}
			if got := headers.Get("Content-Language"); got != lang {
				t.Errorf("Content-Language = %q, quer %q", got, lang)
			}
			if got, want := headers.Values("Vary"), lang != ""; (len(got) == 1 && got[0] == "Accept-Language") != want || (!want && len(got) != 0) {
				t.Errorf("Vary = %q; quer Accept-Language só na resposta de erro", got)
			}
			if got := headers.Values("Content-Disposition"); (c.attachment == "" && len(got) != 0) || (c.attachment != "" && !slices.Equal(got, []string{c.attachment})) {
				t.Errorf("Content-Disposition = %q\nquer %q (vazio é sem o header)", got, c.attachment)
			}
			cache := []string(nil)
			if c.attachment != "" {
				cache = []string{"no-store"}
			}
			if got := headers.Values("Cache-Control"); !slices.Equal(got, cache) {
				t.Errorf("Cache-Control = %q, quer %q", got, cache)
			}
			switch got := headers.Values(handler.WarningsHeader); {
			case c.wantHeader == nil && len(got) != 0:
				t.Errorf("%s = %q, e a resposta não o leva", handler.WarningsHeader, got)
			case c.wantHeader != nil && !slices.Equal(got, []string{*c.wantHeader}):
				t.Errorf("%s = %q\nquer %q", handler.WarningsHeader, got, *c.wantHeader)
			}
			if c.skipRead && body.reads != 0 {
				t.Errorf("o corpo foi lido %d vez(es), e a resposta não dependia dele", body.reads)
			}
			if !slices.Equal(svc.calls, c.wantCalls) {
				t.Errorf("o serviço recebeu\n  %s\nquer\n  %s", strings.Join(svc.calls, "\n  "), strings.Join(c.wantCalls, "\n  "))
			}
			wantLogs := 0
			if c.status == http.StatusInternalServerError {
				wantLogs = 1
			}
			if got := strings.Count(log.String(), "\n"); got != wantLogs {
				t.Errorf("%d registros no log, quer %d:\n%s", got, wantLogs, log.String())
			}
			if c.inLog != "" && !strings.Contains(log.String(), c.inLog) {
				t.Errorf("o registro não traz %q:\n%s", c.inLog, log.String())
			}
		})
	}
}
