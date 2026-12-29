package server

import (
	"io/fs"
	"log/slog"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
)

// expectedRoutes trava o conjunto de rotas registradas em
// internal/adapter/inbound/http/routes para evitar adições, remoções ou
// alterações acidentais.
var expectedRoutes = []string{
	"DELETE /api/ai/key",
	"DELETE /api/auth/session",
	"DELETE /api/collections/{id}",
	"DELETE /api/collections/{id}/cookies",
	"DELETE /api/collections/{id}/mock/events",
	"DELETE /api/collections/{id}/source",
	"DELETE /api/environments/{id}",
	"DELETE /api/flows/{id}",
	"DELETE /api/folders/{id}",
	"DELETE /api/history",
	"DELETE /api/mcp/clients/{id}",
	"DELETE /api/mocks/{id}",
	"DELETE /api/mocks/{id}/ai-chat",
	"DELETE /api/oauth2/token",
	"DELETE /api/requests/{id}",
	"DELETE /api/requests/{id}/examples/{eid}",
	"DELETE /api/services/{id}",
	"DELETE /api/services/{id}/ai-chat",
	"GET /api/ai",
	"GET /api/ai/models",
	"GET /api/auth/status",
	"GET /api/codegen/targets",
	"GET /api/collections",
	"GET /api/collections/{id}",
	"GET /api/collections/{id}/cookies",
	"GET /api/collections/{id}/environments",
	"GET /api/collections/{id}/export",
	"GET /api/collections/{id}/flows",
	"GET /api/collections/{id}/mock",
	"GET /api/collections/{id}/mock/events",
	"GET /api/collections/{id}/mock/state",
	"GET /api/collections/{id}/mocks",
	"GET /api/collections/{id}/services",
	"GET /api/collections/{id}/tree",
	"GET /api/environments/{id}",
	"GET /api/environments/{id}/export",
	"GET /api/files/{id}",
	"GET /api/flows/{id}",
	"GET /api/folders/{id}",
	"GET /api/globals",
	"GET /api/globals/export",
	"GET /api/health",
	"GET /api/history",
	"GET /api/mcp/clients",
	"GET /api/mock",
	"GET /api/mocks/{id}",
	"GET /api/mocks/{id}/ai-chat",
	"GET /api/network",
	"GET /api/network/transport",
	"GET /api/oauth2/pending/{state}",
	"GET /api/requests/{id}",
	"GET /api/services/image",
	"GET /api/services/images",
	"GET /api/services/presets",
	"GET /api/services/{id}",
	"GET /api/services/{id}/ai-chat",
	"GET /api/services/{id}/events",
	"GET /api/update",
	"GET /api/variables/dynamic",
	"GET /api/workspace",
	"GET /api/ws",
	"GET /auth/callback",
	"GET /oauth2/callback",
	"PATCH /api/collections/{id}/variables",
	"PATCH /api/environments/{id}/variables",
	"PATCH /api/globals/variables",
	"POST /api/ai/test",
	"POST /api/auth/code",
	"POST /api/auth/session",
	"POST /api/benchmark",
	"POST /api/codegen",
	"POST /api/collections",
	"POST /api/collections/import",
	"POST /api/collections/sync",
	"POST /api/collections/{id}/cookies/remove",
	"POST /api/collections/{id}/environments",
	"POST /api/collections/{id}/environments/import",
	"POST /api/collections/{id}/flows",
	"POST /api/collections/{id}/folders",
	"POST /api/collections/{id}/mock/state/reset",
	"POST /api/collections/{id}/mocks",
	"POST /api/collections/{id}/mocks/generate",
	"POST /api/collections/{id}/mocks/generate/preview",
	"POST /api/collections/{id}/mocks/try",
	"POST /api/collections/{id}/requests",
	"POST /api/collections/{id}/run",
	"POST /api/collections/{id}/services",
	"POST /api/collections/{id}/trust",
	"POST /api/files",
	"POST /api/flows/{id}/run",
	"POST /api/folders/{id}/move",
	"POST /api/globals/import",
	"POST /api/grpc/reflect",
	"POST /api/import/curl",
	"POST /api/import/detect",
	"POST /api/mcp/clients/{id}",
	"POST /api/oauth2/pending/{state}/paste",
	"POST /api/oauth2/token",
	"POST /api/oauth2/token/status",
	"POST /api/requests/{id}/body/generate",
	"POST /api/requests/{id}/curl",
	"POST /api/requests/{id}/duplicate",
	"POST /api/requests/{id}/examples",
	"POST /api/requests/{id}/examples/{eid}/mock",
	"POST /api/requests/{id}/move",
	"POST /api/requests/{id}/run",
	"POST /api/run",
	"POST /api/scripts/check",
	"POST /api/services/{id}/approve",
	"POST /api/services/{id}/pull",
	"POST /api/services/{id}/pull/cancel",
	"POST /api/services/{id}/restart",
	"POST /api/services/{id}/start",
	"POST /api/services/{id}/stop",
	"POST /api/update/check",
	"POST /api/ws/ticket",
	"PUT /api/ai",
	"PUT /api/ai/key",
	"PUT /api/collections/{id}",
	"PUT /api/collections/{id}/mock",
	"PUT /api/environments/{id}",
	"PUT /api/flows/{id}",
	"PUT /api/folders/{id}",
	"PUT /api/globals",
	"PUT /api/mocks/{id}",
	"PUT /api/mocks/{id}/ai-chat",
	"PUT /api/network",
	"PUT /api/network/transport",
	"PUT /api/requests/{id}",
	"PUT /api/requests/{id}/examples/{eid}",
	"PUT /api/services/{id}",
	"PUT /api/services/{id}/ai-chat",
	"PUT /api/update",
	"PUT /api/workspace",
}

type routeRecorder struct {
	funcs       []string
	handlers    []string
	nilHandlers []string
}

func (r *routeRecorder) Handle(pattern string, h http.Handler) {
	r.handlers = append(r.handlers, pattern)
	if h == nil {
		r.nilHandlers = append(r.nilHandlers, pattern)
	}
}

func (r *routeRecorder) HandleFunc(pattern string, f func(http.ResponseWriter, *http.Request)) {
	r.funcs = append(r.funcs, pattern)
	if f == nil {
		r.nilHandlers = append(r.nilHandlers, pattern)
	}
}

func serverWithoutRouter(t *testing.T, assets fs.FS) *Server {
	t.Helper()
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatalf("abrir store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return New(Config{}, Deps{Repository: st, Assets: assets}, slog.New(slog.DiscardHandler))
}

func recordRoutes(t *testing.T, withPage bool) *routeRecorder {
	t.Helper()
	var page fs.FS
	if withPage {
		page = paginaFalsa()
	}
	rec := &routeRecorder{}
	serverWithoutRouter(t, page).registrarRotas(rec)
	return rec
}

func TestRegisteredRoutesMatchExpected(t *testing.T) {
	if !slices.IsSorted(expectedRoutes) || len(slices.Compact(slices.Clone(expectedRoutes))) != len(expectedRoutes) {
		t.Fatal("expectedRoutes tem de estar em ordem e sem repetição: é o que deixa a diferença legível")
	}

	rec := recordRoutes(t, true)
	registered := slices.Sorted(slices.Values(rec.funcs))
	if dupes := len(registered) - len(slices.Compact(slices.Clone(registered))); dupes != 0 {
		t.Errorf("%d rota(s) registrada(s) mais de uma vez: %q", dupes, registered)
	}
	for _, p := range expectedRoutes {
		if !slices.Contains(registered, p) {
			t.Errorf("a rota sumiu: %s", p)
		}
	}
	for _, p := range registered {
		if !slices.Contains(expectedRoutes, p) {
			t.Errorf("rota que não existia: %s", p)
		}
	}
	if len(registered) != len(expectedRoutes) {
		t.Errorf("%d rotas registradas, quer %d", len(registered), len(expectedRoutes))
	}
	// Fora das rotas com método, só a página: o "/" que serve o frontend e
	// as rotas do lado do cliente.
	if !slices.Equal(rec.handlers, []string{"/"}) {
		t.Errorf("registradas por Handle = %q, quer só a página (\"/\")", rec.handlers)
	}
	if len(rec.nilHandlers) != 0 {
		t.Errorf("rotas sem handler: %q", rec.nilHandlers)
	}

	// Sem frontend embutido (o modo -dev), as mesmas rotas e nenhuma página.
	withoutPage := recordRoutes(t, false)
	if !slices.Equal(slices.Sorted(slices.Values(withoutPage.funcs)), registered) || len(withoutPage.handlers) != 0 {
		t.Errorf("sem frontend: %d rotas com método e %q por Handle; quer as mesmas %d e nenhuma página",
			len(withoutPage.funcs), withoutPage.handlers, len(registered))
	}
}

// Garante que todas as rotas registradas aparecem literalmente no código-fonte
// no formato esperado pelos testes que varrem os arquivos (packageRoutes).
func TestRegisteredRoutesMatchSourcePatterns(t *testing.T) {
	var inSource []string
	for _, r := range packageRoutes(t) {
		inSource = append(inSource, r.String())
	}
	slices.Sort(inSource)
	registered := slices.Sorted(slices.Values(recordRoutes(t, true).funcs))
	for _, p := range registered {
		if !slices.Contains(inSource, p) {
			t.Errorf("registrada, mas fora da forma mux.HandleFunc(\"MÉTODO /caminho\", ...) no código: %s", p)
		}
	}
	for _, p := range inSource {
		if !slices.Contains(registered, p) {
			t.Errorf("está no código, mas o servidor não a registra: %s", p)
		}
	}
	for _, p := range registered {
		if method, path, ok := strings.Cut(p, " "); !ok || method != strings.ToUpper(method) || !strings.HasPrefix(path, "/") {
			t.Errorf("padrão fora da forma \"MÉTODO /caminho\": %q", p)
		}
	}
}
