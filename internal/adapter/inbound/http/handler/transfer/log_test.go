package transfer

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/application/apperr"
)

func TestEveryUntypedServiceErrorIsLogged(t *testing.T) {
	const untypedErr = "erro que ninguém classificou"
	const fileArg = `"{\"name\":\"Produção\",\"values\":[]}"`
	routes := []struct {
		name   string
		serve  func(*Handler, http.ResponseWriter, *http.Request)
		method string
		body   string
		calls  []string
	}{
		{"exportar a coleção", (*Handler).ExportCollection, http.MethodGet, "", []string{`ExportCollection c1 formato="" peloMCP=false`}},
		{"importar a coleção", (*Handler).ImportCollection, http.MethodPost, sampleEnv, []string{"ImportCollection " + fileArg + ` arquivo="" origem="" peloMCP=false`}},
		{"detectar", (*Handler).DetectImport, http.MethodPost, sampleEnv, []string{"DetectImport " + fileArg}},
		{"ler um comando cURL", (*Handler).ImportCurl, http.MethodPost, sampleCurl, []string{`ImportCurl "curl https://api.exemplo.com"`}},
		{"importar um ambiente", (*Handler).ImportEnvironment, http.MethodPost, sampleEnv,
			[]string{"GetCollection c1", "ImportEnvironment (a que o GetCollection devolveu) " + fileArg}},
		{"exportar um ambiente", (*Handler).ExportEnvironment, http.MethodGet, "", []string{"ExportEnvironment c1"}},
		{"importar as globais", (*Handler).ImportGlobals, http.MethodPost, sampleEnv, []string{"ImportGlobals " + fileArg}},
		{"exportar as globais", (*Handler).ExportGlobals, http.MethodGet, "", []string{"ExportGlobals"}},
	}

	var cases []testCase
	for _, r := range routes {
		for i, call := range r.calls {
			method, _, _ := strings.Cut(call, " ")
			cases = append(cases, testCase{
				name: r.name + ": " + method + " falha", serve: r.serve, method: r.method, id: "c1", body: r.body,
				errs:      map[string]error{method: errors.New(untypedErr)},
				status:    http.StatusInternalServerError,
				wantBody:  `{"error":"erro interno do servidor"}`,
				wantCalls: r.calls[:i+1],
			})
		}
	}
	if len(cases) != 9 {
		t.Fatalf("%d casos montados, quer 9: uma rota ou uma chamada ficou de fora", len(cases))
	}
	runCases(t, cases)
}

func TestFailureLogIncludesRouteAndError(t *testing.T) {
	var log bytes.Buffer
	cause := fmt.Errorf("%w: %w", apperr.Fail(apperr.Internal, errors.New("falha interna ao exportar o ambiente")), errors.New("o ambiente não tem nome"))
	h := NewHandler(&fakeTransferService{errs: map[string]error{"ExportEnvironment": cause}}, slog.New(slog.NewTextHandler(&log, nil)))
	r := httptest.NewRequest(http.MethodGet, "/api/environments/e1/export", nil)
	r.Pattern = "GET /api/environments/{id}/export"
	rec := httptest.NewRecorder()
	h.ExportEnvironment(rec, r)

	if rec.Code != http.StatusInternalServerError || strings.TrimSpace(rec.Body.String()) != `{"error":"erro interno do servidor"}` {
		t.Fatalf("resposta = %d %s; quer 500 com mensagem genérica", rec.Code, rec.Body.String())
	}
	entry := log.String()
	for _, part := range []string{"level=ERROR", `route="GET /api/environments/{id}/export"`, `error="falha interna ao exportar o ambiente: o ambiente não tem nome"`} {
		if !strings.Contains(entry, part) {
			t.Errorf("o registro não tem %s:\n%s", part, entry)
		}
	}
	if strings.Contains(entry, "/api/environments/e1/export") {
		t.Errorf("o registro leva o caminho, com o id, e não o padrão da rota:\n%s", entry)
	}
}

func TestOnlyServerErrorIsLogged(t *testing.T) {
	runCases(t, []testCase{
		{
			name: "o arquivo vazio", serve: (*Handler).ImportGlobals, method: http.MethodPost,
			status: http.StatusBadRequest, wantBody: errEmptyFile,
		},
		{
			name: "a recusa do serviço", serve: (*Handler).ExportEnvironment, method: http.MethodGet, id: "nada",
			errs:   map[string]error{"ExportEnvironment": appErr(apperr.NotFound, "buscar ambiente: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar ambiente: não encontrado"}`, wantCalls: []string{"ExportEnvironment nada"},
		},
	})
}
