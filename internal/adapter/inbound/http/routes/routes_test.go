package routes

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/middleware"
	"github.com/lasfh/resqui/internal/application/apperr"
)

// O roteador da biblioteca padrão é o que o servidor entrega a este pacote.
var _ RouteRegistrar = (*http.ServeMux)(nil)

// fakeRegistrar guarda o que cada registro trouxe, sem roteador nenhum
// por trás.
type fakeRegistrar struct {
	// patterns são os padrões registrados, na ordem.
	patterns []string
	// viaHandle são os que vieram por Handle, e não por HandleFunc.
	viaHandle []string
	// nilHandler são os que vieram com o handler ou a função nulos.
	nilHandler []string
}

func (r *fakeRegistrar) Handle(pattern string, h http.Handler) {
	r.patterns = append(r.patterns, pattern)
	r.viaHandle = append(r.viaHandle, pattern)
	if h == nil {
		r.nilHandler = append(r.nilHandler, pattern)
	}
}

func (r *fakeRegistrar) HandleFunc(pattern string, f func(http.ResponseWriter, *http.Request)) {
	r.patterns = append(r.patterns, pattern)
	if f == nil {
		r.nilHandler = append(r.nilHandler, pattern)
	}
}

// emptyDeps são dependências que bastam para registrar as rotas sem montar
// serviço nenhum: os serviços ficam nulos — Register monta cada handler sobre
// o nulo, e o registro só guarda o método de cada um, sem chamá-lo —, e cada
// trava devolve a função que recebe. Servem ao teste que olha o registro, e
// não o atendimento.
func emptyDeps() Deps {
	passthrough := func(next http.HandlerFunc) http.HandlerFunc { return next }
	return Deps{SyncGuards: SyncGuards{Collection: passthrough, Folder: passthrough, Request: passthrough}}
}

// handlerPkgPrefix é o caminho de importação dos pacotes de handler de
// recurso, até a barra.
const handlerPkgPrefix = "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/"

// resourceOf devolve o recurso de um campo de Deps — o pacote de handler que
// declara a interface do campo ("collection") —, ou "" quando o campo não é o
// serviço de um recurso (o log, a vida, as travas).
func resourceOf(field reflect.StructField) string {
	resource, ok := strings.CutPrefix(field.Type.PkgPath(), handlerPkgPrefix)
	if !ok {
		return ""
	}
	return resource
}

// expectedRouteCount é quantas rotas Register leva ao roteador: as de sempre. Quais
// são está dito, uma a uma, na lista do servidor (rotasDeSempre, em
// internal/adapter/inbound/http/server); aqui fica o número, para a rota que um registro
// ganhe ou perca aparecer já no teste deste pacote. A que entra ou sai de
// propósito muda os dois.
const expectedRouteCount = 134

// Register é a porta de entrada do pacote: leva ao roteador as rotas de todos
// os recursos, e só elas — a página é do servidor —, nem uma a mais nem a
// menos. Num http.ServeMux de verdade, que recusaria já no registro o padrão
// repetido, o que conflita com outro e a rota sem função, o pedido de cada
// linha da tabela casa com o padrão do recurso dele; e todo recurso de Deps
// tem a sua linha, e toda linha, um serviço em Deps.
func TestRegisterCoversEveryResource(t *testing.T) {
	var fake fakeRegistrar
	Register(&fake, emptyDeps())
	if len(fake.viaHandle) != 0 {
		t.Errorf("registradas por Handle = %q; as rotas da API levam o método no padrão e vão por HandleFunc", fake.viaHandle)
	}
	if len(fake.nilHandler) != 0 {
		t.Errorf("rotas sem função: %q", fake.nilHandler)
	}
	for _, p := range fake.patterns {
		if method, path, ok := strings.Cut(p, " "); !ok || method == "" || method != strings.ToUpper(method) || !strings.HasPrefix(path, "/") {
			t.Errorf("padrão fora da forma \"MÉTODO /caminho\": %q", p)
		}
	}
	if unique := slices.Compact(slices.Sorted(slices.Values(fake.patterns))); len(unique) != len(fake.patterns) {
		t.Fatalf("%d padrão(ões) registrado(s) mais de uma vez: %q", len(fake.patterns)-len(unique), fake.patterns)
	}
	if len(fake.patterns) != expectedRouteCount {
		t.Errorf("Register registrou %d rotas, quer %d: a que entra ou sai de propósito muda expectedRouteCount e a lista rotasDeSempre, de adapter/http/server",
			len(fake.patterns), expectedRouteCount)
	}

	mux := http.NewServeMux()
	Register(mux, emptyDeps())
	// resource é o pacote de handler que atende o pedido, o mesmo que declara
	// a interface do serviço em Deps; a saúde, que não é de recurso nenhum,
	// fica sem.
	cases := []struct{ resource, method, path, pattern string }{
		{"", http.MethodGet, "/api/health", "GET /api/health"},
		{"auth", http.MethodGet, "/api/auth/status", "GET /api/auth/status"},
		{"network", http.MethodGet, "/api/network", "GET /api/network"},
		{"update", http.MethodGet, "/api/update", "GET /api/update"},
		{"mcpsetup", http.MethodGet, "/api/mcp/clients", "GET /api/mcp/clients"},
		{"collection", http.MethodGet, "/api/collections/c1/tree", "GET /api/collections/{id}/tree"},
		{"folder", http.MethodPost, "/api/folders/p1/move", "POST /api/folders/{id}/move"},
		{"request", http.MethodPost, "/api/requests/r1/duplicate", "POST /api/requests/{id}/duplicate"},
		{"example", http.MethodPost, "/api/requests/r1/examples/e1/mock", "POST /api/requests/{id}/examples/{eid}/mock"},
		{"environment", http.MethodPatch, "/api/environments/a1/variables", "PATCH /api/environments/{id}/variables"},
		{"history", http.MethodDelete, "/api/history", "DELETE /api/history"},
		{"globals", http.MethodPatch, "/api/globals/variables", "PATCH /api/globals/variables"},
		{"script", http.MethodPost, "/api/scripts/check", "POST /api/scripts/check"},
		{"cookie", http.MethodPost, "/api/collections/c1/cookies/remove", "POST /api/collections/{id}/cookies/remove"},
		{"workspace", http.MethodPut, "/api/workspace", "PUT /api/workspace"},
		{"file", http.MethodGet, "/api/files/f1", "GET /api/files/{id}"},
		{"run", http.MethodPost, "/api/run", "POST /api/run"},
		{"benchmark", http.MethodPost, "/api/benchmark", "POST /api/benchmark"},
		{"websocket", http.MethodGet, "/api/ws", "GET /api/ws"},
		{"grpc", http.MethodPost, "/api/grpc/reflect", "POST /api/grpc/reflect"},
		{"suite", http.MethodPost, "/api/collections/c1/run", "POST /api/collections/{id}/run"},
		{"flow", http.MethodPost, "/api/flows/x1/run", "POST /api/flows/{id}/run"},
		{"mock", http.MethodGet, "/api/mock", "GET /api/mock"},
		// O caminho fixo ganha do {id}: presets não é o id de um serviço.
		{"service", http.MethodGet, "/api/services/presets", "GET /api/services/presets"},
		{"ai", http.MethodPost, "/api/collections/c1/mocks/generate/preview", "POST /api/collections/{id}/mocks/generate/preview"},
		// Fora de /api: quem chama é o navegador, mandado pelo provedor.
		{"oauth2", http.MethodGet, "/oauth2/callback", "GET /oauth2/callback"},
		// sync e import não são o id de uma coleção.
		{"sync", http.MethodPost, "/api/collections/sync", "POST /api/collections/sync"},
		{"codegen", http.MethodGet, "/api/codegen/targets", "GET /api/codegen/targets"},
		{"transfer", http.MethodPost, "/api/collections/import", "POST /api/collections/import"},
	}
	hasCase := map[string]bool{}
	for _, c := range cases {
		hasCase[c.resource] = true
		if _, pattern := mux.Handler(httptest.NewRequest(c.method, c.path, nil)); pattern != c.pattern {
			t.Errorf("%s %s casou com %q, quer %q", c.method, c.path, pattern, c.pattern)
		}
	}
	// inDeps são os recursos que têm serviço em Deps.
	inDeps := map[string]bool{}
	for field := range reflect.TypeFor[Deps]().Fields() {
		resource := resourceOf(field)
		if resource == "" {
			continue
		}
		inDeps[resource] = true
		if !hasCase[resource] {
			t.Errorf("Deps.%s (o recurso %s) não tem linha na tabela: o recurso novo entra aqui com uma rota dele", field.Name, resource)
		}
	}
	for _, c := range cases {
		if c.resource != "" && !inDeps[c.resource] {
			t.Errorf("a linha de %s %s diz o recurso %q, que não tem serviço em Deps", c.method, c.path, c.resource)
		}
	}
	if len(inDeps) == 0 {
		t.Error("nenhum campo de Deps foi lido como serviço de um recurso: a leitura por reflexão quebrou")
	}
}

// A saúde é uma rota só, com o método no padrão, e responde o corpo de que a
// linha de comando e o cliente do MCP dependem para reconhecer um Resqui.
// Chega ao roteador por Register, como as outras.
func TestRegisterRegistersHealth(t *testing.T) {
	var fake fakeRegistrar
	Register(&fake, emptyDeps())
	var healthPatterns []string
	for _, p := range fake.patterns {
		if strings.HasSuffix(p, "/api/health") {
			healthPatterns = append(healthPatterns, p)
		}
	}
	if !slices.Equal(healthPatterns, []string{"GET /api/health"}) {
		t.Fatalf("rotas da saúde registradas = %q, quer só GET /api/health", healthPatterns)
	}

	mux := http.NewServeMux()
	Register(mux, emptyDeps())
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/health = %d", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Errorf("Content-Type = %q", got)
	}
	// Os bytes de sempre: o mapa sai com as chaves em ordem.
	if got, want := rec.Body.String(), "{\"service\":\"resqui\",\"status\":\"ok\"}\n"; got != want {
		t.Errorf("corpo = %q, quer %q", got, want)
	}
	var health struct {
		Status  string `json:"status"`
		Service string `json:"service"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &health); err != nil || health.Status != "ok" || health.Service != "resqui" {
		t.Errorf("saúde = %+v (%v)", health, err)
	}

	// O padrão leva o método: outro verbo não chega à rota.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/health", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /api/health = %d, quer 405", rec.Code)
	}
}

// As travas embrulham a rota na forma que o registro de um recurso usa —
// guards.Folder(h.Update), com o método do handler —, e cada uma pergunta à
// conferência da entidade dela: a recusa de uma não vale para a rota de
// outra.
func TestSyncGuardsWrapRoutes(t *testing.T) {
	// denyIf devolve a conferência que só recusa o id dado.
	denyIf := func(locked string) func(context.Context, string) error {
		return func(_ context.Context, id string) error {
			if id == locked {
				return apperr.Fail(apperr.Forbidden, errors.New("somente leitura: "+id))
			}
			return nil
		}
	}
	guards := SyncGuards{
		Collection: middleware.ReadOnly(denyIf("c1"), nil),
		Folder:     middleware.ReadOnly(denyIf("p1"), nil),
		Request:    middleware.ReadOnly(denyIf("r1"), nil),
	}
	// served são as rotas cujo handler chegou a rodar.
	var served []string
	serve := func(w http.ResponseWriter, r *http.Request) {
		served = append(served, r.Pattern)
		w.WriteHeader(http.StatusNoContent)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/collections/{id}/folders", guards.Collection(serve))
	mux.HandleFunc("PUT /api/folders/{id}", guards.Folder(serve))
	mux.HandleFunc("DELETE /api/requests/{id}", guards.Request(serve))
	mux.HandleFunc("GET /api/folders/{id}", serve)

	cases := []struct {
		method, path string
		status       int
	}{
		{http.MethodPost, "/api/collections/c1/folders", http.StatusForbidden},
		{http.MethodPut, "/api/folders/p1", http.StatusForbidden},
		{http.MethodDelete, "/api/requests/r1", http.StatusForbidden},
		// O id trancado numa entidade não tranca a rota de outra.
		{http.MethodPut, "/api/folders/c1", http.StatusNoContent},
		{http.MethodDelete, "/api/requests/p1", http.StatusNoContent},
		{http.MethodPost, "/api/collections/r1/folders", http.StatusNoContent},
		// A leitura não é embrulhada, e passa mesmo na pasta trancada.
		{http.MethodGet, "/api/folders/p1", http.StatusNoContent},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(c.method, c.path, nil))
		if rec.Code != c.status {
			t.Errorf("%s %s = %d, quer %d", c.method, c.path, rec.Code, c.status)
		}
	}
	want := []string{"PUT /api/folders/{id}", "DELETE /api/requests/{id}", "POST /api/collections/{id}/folders", "GET /api/folders/{id}"}
	if !slices.Equal(served, want) {
		t.Errorf("handlers chamados = %q, quer %q", served, want)
	}
}
