package server

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	hservice "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/service"
	"github.com/lasfh/resqui/internal/adapter/outbound/mockserver"
	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	"github.com/lasfh/resqui/internal/application/dto"
	svcmock "github.com/lasfh/resqui/internal/application/mock"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/service"
)

// serviceRoutes lê as rotas de serviço (routes/service.go) direto do código;
// /ai-chat fica de fora porque segue as regras das rotas de AI (routes/ai.go).
func serviceRoutes(t *testing.T) []registeredRoute {
	t.Helper()
	var out []registeredRoute
	for _, r := range packageRoutes(t) {
		if strings.HasSuffix(r.padrao, "/ai-chat") {
			continue
		}
		if strings.HasPrefix(r.padrao, "/api/services") || strings.HasSuffix(r.padrao, "/services") {
			out = append(out, r)
		}
	}
	if len(out) != 15 {
		t.Fatalf("%d rotas de serviço encontradas, queria as 15 do contrato: %v", len(out), out)
	}
	return out
}

// fakeServiceManager é o gerente dos serviços dos testes: guarda as chamadas,
// devolve o estado e os erros que o teste pede, e serve o console pelo
// canal que o teste alimenta.
type fakeServiceManager struct {
	mu       sync.Mutex
	chamadas []string
	salvos   []service.MockService
	erros    map[string]error
	estados  map[string]service.ServiceStatus
	imagem   service.ServiceImageInfo
	imagens  []string
	// contextos guarda o contexto de cada Pull, para o teste conferir que
	// ele não cai com o pedido.
	contextos []context.Context

	depois      uint64
	idioma      i18n.Locale
	backlog     []service.ServiceLogLine
	descartadas uint64
	// reset é o que Subscribe diz de um after de outra sessão do Resqui.
	reset     bool
	eventos   chan service.ServiceEvent
	cancelado chan struct{}
}

func newFakeServiceManager() *fakeServiceManager {
	return &fakeServiceManager{erros: map[string]error{}, estados: map[string]service.ServiceStatus{}, cancelado: make(chan struct{})}
}

var _ ServiceManager = (*fakeServiceManager)(nil)

func (g *fakeServiceManager) anotar(chamada string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.chamadas = append(g.chamadas, chamada)
}

func (g *fakeServiceManager) erro(metodo string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.erros[metodo]
}

func (g *fakeServiceManager) viu(chamada string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Contains(g.chamadas, chamada)
}

func (g *fakeServiceManager) savedNow() []service.MockService {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.salvos)
}

func (g *fakeServiceManager) todas() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.chamadas)
}

func (g *fakeServiceManager) Status(id string) service.ServiceStatus {
	g.mu.Lock()
	defer g.mu.Unlock()
	if st, ok := g.estados[id]; ok {
		return st
	}
	return service.ServiceStatus{ServiceID: id, State: service.ServiceStateStopped, Since: time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)}
}

func (g *fakeServiceManager) Saved(_ context.Context, svc service.MockService) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.salvos = append(g.salvos, svc)
}

func (g *fakeServiceManager) Approve(_ context.Context, id string) error {
	g.anotar("Approve " + id)
	return g.erro("Approve")
}

func (g *fakeServiceManager) Start(_ context.Context, id string) error {
	g.anotar("Start " + id)
	return g.erro("Start")
}

func (g *fakeServiceManager) Stop(_ context.Context, id string) error {
	g.anotar("Stop " + id)
	return g.erro("Stop")
}

func (g *fakeServiceManager) Restart(_ context.Context, id string) error {
	g.anotar("Restart " + id)
	return g.erro("Restart")
}

func (g *fakeServiceManager) Delete(_ context.Context, id string) error {
	g.anotar("Delete " + id)
	return g.erro("Delete")
}

func (g *fakeServiceManager) Pull(ctx context.Context, id, imagem string) error {
	g.anotar("Pull " + id + " " + imagem)
	g.mu.Lock()
	g.contextos = append(g.contextos, ctx)
	g.mu.Unlock()
	return g.erro("Pull")
}

func (g *fakeServiceManager) CancelPull(id string) { g.anotar("CancelPull " + id) }

func (g *fakeServiceManager) OnPortStarted(col string, pelaTela bool) {
	g.anotar(fmt.Sprintf("PortaLigada %s %v", col, pelaTela))
}

func (g *fakeServiceManager) OnPortStopped(col string) { g.anotar("PortaDesligada " + col) }

func (g *fakeServiceManager) RemoveCollection(col string) { g.anotar("RemoverDaColecao " + col) }

func (g *fakeServiceManager) Image(_ context.Context, ref string) (service.ServiceImageInfo, error) {
	g.anotar("Image " + ref)
	return g.imagem, g.erro("Image")
}

func (g *fakeServiceManager) LocalImages(context.Context) ([]string, error) {
	g.anotar("LocalImages")
	return g.imagens, g.erro("LocalImages")
}

func (g *fakeServiceManager) Presets() []service.ServicePreset {
	return []service.ServicePreset{
		{ID: service.ServicePresetNode, Name: "Node", Image: "node:lts-alpine", Port: 8080, MemoryMiB: 512, ReadyTimeoutSec: 30},
		{ID: service.ServicePresetPHP, Name: "PHP", Image: "php:8-cli-alpine", Port: 8080, MemoryMiB: 256, ReadyTimeoutSec: 30},
		{ID: service.ServicePresetGo, Name: "Go", Image: "golang:1-alpine", Port: 8080, MemoryMiB: 1024, ReadyTimeoutSec: 120},
	}
}

// Subscribe guarda o after e o idioma que recebeu e devolve o que o teste
// combinou para o console: o estado, o backlog, as descartadas, o reset e o
// canal dos eventos. O cancelamento fecha g.cancelado, uma vez só.
func (g *fakeServiceManager) Subscribe(id string, after uint64, idioma i18n.Locale) (service.ServiceStatus, []service.ServiceLogLine, uint64, bool, <-chan service.ServiceEvent, func()) {
	g.mu.Lock()
	g.depois, g.idioma = after, idioma
	eventos, backlog, descartadas, reset := g.eventos, g.backlog, g.descartadas, g.reset
	g.mu.Unlock()
	if eventos == nil {
		eventos = make(chan service.ServiceEvent)
	}
	var uma sync.Once
	return g.Status(id), backlog, descartadas, reset, eventos, func() { uma.Do(func() { close(g.cancelado) }) }
}

type fakeEngineError struct{ st dommock.MockIsolationStatus }

func (e fakeEngineError) Error() string { return "sem motor" }

func (e fakeEngineError) EngineStatus() dommock.MockIsolationStatus { return e.st }

// servicesHarness é a API com o gerente falso (g nil é sem gerente),
// devolvendo também o banco, para os testes gravarem o que só a importação
// grava (o serviço não aprovado).
func servicesHarness(t *testing.T, g *fakeServiceManager) (*harness, *sqlite.Repository) {
	t.Helper()
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	log := slog.New(slog.DiscardHandler)
	mocks := mockserver.NewManager("127.0.0.1", svcmock.NewProgramLoader(st).CollectionRoutes, log)
	t.Cleanup(mocks.Close)
	deps := Deps{Repository: st, Mocks: mocks}
	if g != nil {
		deps.Services = g
	}
	srvInstance := montar(Config{}, deps, log, tempos{batimentoDoConsole: 20 * time.Millisecond})
	srv := httptest.NewServer(srvInstance.Handler())
	t.Cleanup(srv.Close)
	return &harness{t: t, srv: srv}, st
}

func testService(nome, prefixo string) map[string]any {
	return map[string]any{
		"name": nome, "mode": "image", "image": "resqui-teste:1", "port": 8080, "pathPrefix": prefixo,
		"enabled": true,
		"env": []map[string]any{
			{"name": "API_KEY", "value": "s3gr3d0", "secret": true},
			{"name": "MODO", "value": "dev"},
		},
		"files": []map[string]any{{"path": "server.js", "content": "console.log('oi')\n"}},
	}
}

func createService(t *testing.T, h *harness, col string, corpo map[string]any) service.MockService {
	t.Helper()
	var out dto.ServiceWithStatus
	if code := h.do(http.MethodPost, "/api/collections/"+col+"/services", corpo, &out); code != http.StatusCreated {
		t.Fatalf("criar serviço = %d", code)
	}
	return out.Service
}

// O cliente MCP recebe 403 em TODAS as rotas de serviço, inclusive nos GET e
// no SSE: o console e as variáveis podem ter segredo, e o serviço é código
// rodando na máquina da pessoa. Vale sem gerente e com ele — e com ele, o
// gerente não é chamado.
func TestServicesRejectMCPOnAllRoutes(t *testing.T) {
	g := newFakeServiceManager()
	withoutMgr := newHarness(t)
	withMgr, _ := servicesHarness(t, g)
	for name, h := range map[string]*harness{"sem gerente": withoutMgr, "com gerente": withMgr} {
		col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
		for _, r := range serviceRoutes(t) {
			t.Run(name+" "+r.String(), func(t *testing.T) {
				path := materializeRoute(r.padrao, map[string]string{"collections": col, "services": "s1"})
				var body any
				if r.metodo != http.MethodGet && r.metodo != http.MethodDelete {
					body = map[string]any{}
				}
				code, raw := h.rawSyncRequest(r.metodo, path, body, map[string]string{handler.ClientHeader: handler.ClientMCP})
				if code != http.StatusForbidden || !strings.Contains(string(raw), "o cliente MCP não pode ver nem mexer nos serviços") {
					t.Errorf("MCP = %d %s", code, raw)
				}
			})
		}
	}
	if calls := g.todas(); len(calls) != 0 {
		t.Errorf("o gerente foi chamado pelo MCP: %v", calls)
	}
}

// Sem o gerente dos serviços (os testes, e o servidor montado sem ele),
// toda rota responde 503 com o motivo, no idioma do pedido.
func TestServicesWithoutManagerReturn503(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	for _, r := range serviceRoutes(t) {
		t.Run(r.String(), func(t *testing.T) {
			path := materializeRoute(r.padrao, map[string]string{"collections": col, "services": "s1"})
			var body any
			if r.metodo != http.MethodGet && r.metodo != http.MethodDelete {
				body = map[string]any{}
			}
			code, raw := h.rawSyncRequest(r.metodo, path, body, nil)
			if code != http.StatusServiceUnavailable || !strings.Contains(string(raw), "os serviços em contêiner não estão disponíveis") {
				t.Errorf("sem gerente = %d %s", code, raw)
			}
			code, raw = h.rawSyncRequest(r.metodo, path, body, map[string]string{"Accept-Language": "en"})
			if code != http.StatusServiceUnavailable || !strings.Contains(string(raw), "container services are not available in this build") {
				t.Errorf("em inglês = %d %s", code, raw)
			}
		})
	}
}

// O corpo é lido antes da recusa por falta de gerente: o malformado é 400, e
// o pull aceita o corpo vazio (a imagem é opcional).
func TestServicesReadBodyBefore503(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	for _, c := range []struct {
		method, path, body string
		want               int
	}{
		{http.MethodPost, "/api/collections/" + col + "/services", `{"name":`, http.StatusBadRequest},
		{http.MethodPut, "/api/services/s1", `{"campoQueNaoExiste":1}`, http.StatusBadRequest},
		{http.MethodPost, "/api/services/s1/pull", `{"image":1}`, http.StatusBadRequest},
		{http.MethodPost, "/api/services/s1/pull", ``, http.StatusServiceUnavailable},
		{http.MethodPost, "/api/services/s1/pull", `{"image":"python:3-alpine"}`, http.StatusServiceUnavailable},
	} {
		var body map[string]any
		code := h.doRaw(c.method, c.path, []byte(c.body), &body)
		if code != c.want {
			t.Errorf("%s %s %q = %d, queria %d (%v)", c.method, c.path, c.body, code, c.want, body)
		}
	}
}

// O corpo de um serviço inteiro passa do teto geral da API: 8 MiB de
// arquivos não caberiam nos 5 MiB de handler.MaxRequestBody.
func TestServicesHaveOwnBodyLimit(t *testing.T) {
	if hservice.MaxBodyBytes <= handler.MaxRequestBody || hservice.MaxBodyBytes < 2*8<<20 {
		t.Errorf("service.MaxBodyBytes = %d", hservice.MaxBodyBytes)
	}
	b, _ := json.Marshal(map[string]any{"files": []map[string]string{{"path": "a.js", "content": strings.Repeat("x\n", 3<<20)}}})
	h := newHarness(t)
	if code := h.doRaw(http.MethodPut, "/api/services/s1", b, nil); code != http.StatusServiceUnavailable {
		t.Errorf("PUT de 6 MiB = %d, queria o 503 (e não o 413)", code)
	}
}

// O serviço criado pela tela nasce aprovado, na coleção da rota, mesmo que o
// corpo diga outra coisa; o gerente fica sabendo (Saved), e a resposta traz o
// estado.
func TestCreateServiceStartsApproved(t *testing.T) {
	g := newFakeServiceManager()
	h, _ := servicesHarness(t, g)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	body := testService("api", "/")
	body["approved"] = false
	body["collectionId"] = "outra"
	body["id"] = "escolhido-por-fora"
	var out dto.ServiceWithStatus
	if code := h.do(http.MethodPost, "/api/collections/"+col+"/services", body, &out); code != http.StatusCreated {
		t.Fatalf("criar = %d", code)
	}
	if !out.Service.Approved || out.Service.CollectionID != col || out.Service.ID == "" || out.Service.ID == "escolhido-por-fora" {
		t.Errorf("serviço criado = %+v", out.Service)
	}
	if out.Status.ServiceID != out.Service.ID || out.Status.State != service.ServiceStateStopped {
		t.Errorf("estado = %+v", out.Status)
	}
	if saved := g.savedNow(); len(saved) != 1 || saved[0].ID != out.Service.ID || len(saved[0].Files) != 1 {
		t.Errorf("Saved = %+v", saved)
	}
	// A resposta do POST é a da aba aberta: os segredos vêm com o valor.
	if out.Service.Env[0].Value != "s3gr3d0" {
		t.Errorf("env = %+v", out.Service.Env)
	}
}

// Criar por predefinição sem memória/prazo herda os padrões da predefinição
// (ex.: Go precisa de 120 s para compilar na partida).
func TestCreateServiceFillsDefaultsFromPreset(t *testing.T) {
	h, _ := servicesHarness(t, newFakeServiceManager())
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	for _, c := range []struct {
		name, preset         string
		memory, timeout      int
		wantMem, wantTimeout int
	}{
		{"go", "go", 0, 0, 1024, 120},
		{"php", "php", 0, 0, 256, 30},
		{"go-mexido", "go", 768, 45, 768, 45},
	} {
		svc := createService(t, h, col, map[string]any{
			"name": c.name, "preset": c.preset, "image": "img:1", "port": 8080, "pathPrefix": "/" + c.name,
			"memoryMiB": c.memory, "readyTimeoutSec": c.timeout,
		})
		if svc.Mode != service.MockServiceModePreset || svc.MemoryMiB != c.wantMem || svc.ReadyTimeoutSec != c.wantTimeout {
			t.Errorf("%s: modo %q, memória %d, prazo %d", c.name, svc.Mode, svc.MemoryMiB, svc.ReadyTimeoutSec)
		}
	}
}

// A listagem vem sem o conteúdo dos arquivos (com o tamanho) e sem o valor
// dos segredos; o GET do serviço, que é o da aba aberta, traz os dois.
func TestListServicesOmitsContentAndSecrets(t *testing.T) {
	g := newFakeServiceManager()
	h, _ := servicesHarness(t, g)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	created := createService(t, h, col, testService("api", "/"))
	g.mu.Lock()
	g.estados[created.ID] = service.ServiceStatus{ServiceID: created.ID, State: service.ServiceStateReady, ReadyMs: 140}
	g.mu.Unlock()

	var list []dto.ServiceWithStatus
	if code := h.do(http.MethodGet, "/api/collections/"+col+"/services", nil, &list); code != http.StatusOK || len(list) != 1 {
		t.Fatalf("listar = %d %+v", code, list)
	}
	item := list[0]
	if f := item.Service.Files[0]; f.Content != "" || f.Size != len("console.log('oi')\n") {
		t.Errorf("arquivo na lista = %+v", f)
	}
	if item.Service.Env[0].Value != "" || !item.Service.Env[0].Secret || item.Service.Env[1].Value != "dev" {
		t.Errorf("env na lista = %+v", item.Service.Env)
	}
	if item.Status.State != service.ServiceStateReady || item.Status.ReadyMs != 140 {
		t.Errorf("estado na lista = %+v", item.Status)
	}

	var one dto.ServiceWithStatus
	if code := h.do(http.MethodGet, "/api/services/"+created.ID, nil, &one); code != http.StatusOK {
		t.Fatalf("GET = %d", code)
	}
	if one.Service.Files[0].Content != "console.log('oi')\n" || one.Service.Env[0].Value != "s3gr3d0" || one.Status.State != service.ServiceStateReady {
		t.Errorf("GET = %+v", one)
	}

	// Coleção sem serviço é a lista vazia, e não null.
	emptyCol := h.mustCreate("/api/collections", map[string]any{"name": "Outra"})
	if _, raw := h.rawSyncRequest(http.MethodGet, "/api/collections/"+emptyCol+"/services", nil, nil); strings.TrimSpace(string(raw)) != "[]" {
		t.Errorf("lista vazia = %s", raw)
	}
}

// O PUT grava o serviço inteiro, mas não muda a aprovação em nenhum sentido
// nem a coleção: aprovar é só pela rota approve.
func TestUpdateServiceDoesNotChangeApproval(t *testing.T) {
	g := newFakeServiceManager()
	h, st := servicesHarness(t, g)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	other := h.mustCreate("/api/collections", map[string]any{"name": "Outra"})

	approved := createService(t, h, col, testService("api", "/"))
	body := testService("api", "/v2")
	body["approved"] = false
	body["collectionId"] = other
	body["files"] = []map[string]any{{"path": "main.py", "content": "print(1)\n"}}
	var out dto.ServiceWithStatus
	if code := h.do(http.MethodPut, "/api/services/"+approved.ID, body, &out); code != http.StatusOK {
		t.Fatalf("PUT = %d", code)
	}
	if !out.Service.Approved || out.Service.CollectionID != col || out.Service.PathPrefix != "/v2" ||
		len(out.Service.Files) != 1 || out.Service.Files[0].Path != "main.py" {
		t.Errorf("PUT devolveu %+v", out.Service)
	}
	if saved := g.savedNow(); len(saved) != 2 || saved[1].PathPrefix != "/v2" {
		t.Errorf("Saved = %+v", saved)
	}

	// O importado (não aprovado) continua não aprovado depois de um PUT que
	// diz approved: true.
	imported := service.MockService{CollectionID: col, Name: "importado", Mode: "image", Image: "x:1", Port: 80, PathPrefix: "/imp"}
	if err := st.CreateService(t.Context(), &imported); err != nil {
		t.Fatal(err)
	}
	body = testService("importado", "/imp")
	body["approved"] = true
	if code := h.do(http.MethodPut, "/api/services/"+imported.ID, body, &out); code != http.StatusOK || out.Service.Approved {
		t.Errorf("PUT no importado = %d approved=%v", code, out.Service.Approved)
	}
	persisted, err := st.GetService(t.Context(), imported.ID)
	if err != nil || persisted.Approved {
		t.Errorf("no banco: approved=%v %v", persisted.Approved, err)
	}
}

// aiTargets é persistido no POST/GET, preservado quando omitido no PUT,
// limpo com [] e limitado a 20 ids.
func TestAITargetsViaAPI(t *testing.T) {
	g := newFakeServiceManager()
	h, _ := servicesHarness(t, g)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	targets := func(s service.MockService) string { return strings.Join(s.AITargets, ",") }
	// Cada resposta é lida numa variável nova: decodeJSON por cima da
	// anterior deixaria lá o campo que a resposta não trouxe.
	send := func(method, path string, body any) (int, service.MockService) {
		var out dto.ServiceWithStatus
		code := h.do(method, path, body, &out)
		return code, out.Service
	}

	body := testService("api", "/")
	body["aiTargets"] = []string{"r1", " r2 ", "r1"}
	created := createService(t, h, col, body)
	if targets(created) != "r1,r2" {
		t.Errorf("POST devolveu aiTargets = %q, queria r1,r2", targets(created))
	}
	if code, one := send(http.MethodGet, "/api/services/"+created.ID, nil); code != http.StatusOK || targets(one) != "r1,r2" {
		t.Errorf("GET = %d aiTargets=%q", code, targets(one))
	}
	var list []dto.ServiceWithStatus
	if code := h.do(http.MethodGet, "/api/collections/"+col+"/services", nil, &list); code != http.StatusOK || len(list) != 1 || targets(list[0].Service) != "r1,r2" {
		t.Errorf("listagem = %d %+v", code, list)
	}

	// PUT sem o campo no JSON: fica o que estava.
	withoutField := testService("api", "/")
	if code, out := send(http.MethodPut, "/api/services/"+created.ID, withoutField); code != http.StatusOK || targets(out) != "r1,r2" {
		t.Errorf("PUT sem o campo = %d aiTargets=%q", code, targets(out))
	}
	if code, one := send(http.MethodGet, "/api/services/"+created.ID, nil); code != http.StatusOK || targets(one) != "r1,r2" {
		t.Errorf("GET depois do PUT sem o campo = %d aiTargets=%q", code, targets(one))
	}

	// PUT com 21 ids: 400 com a mensagem, e o banco fica como estava.
	tooMany := testService("api", "/")
	ids := make([]string, ai.MaxMockGenerationTargets+1)
	for i := range ids {
		ids[i] = fmt.Sprintf("r%d", i)
	}
	tooMany["aiTargets"] = ids
	if code, raw := h.rawSyncRequest(http.MethodPut, "/api/services/"+created.ID, tooMany, nil); code != http.StatusBadRequest ||
		!strings.Contains(string(raw), "o serviço pode guardar até 20 alvos da geração com IA") {
		t.Errorf("PUT com 21 ids = %d %s", code, raw)
	}
	if code, one := send(http.MethodGet, "/api/services/"+created.ID, nil); code != http.StatusOK || targets(one) != "r1,r2" {
		t.Errorf("GET depois do 400 = %d aiTargets=%q", code, targets(one))
	}

	// PUT com outra lista: substitui.
	replaced := testService("api", "/")
	replaced["aiTargets"] = []string{"r3"}
	if code, out := send(http.MethodPut, "/api/services/"+created.ID, replaced); code != http.StatusOK || targets(out) != "r3" {
		t.Errorf("PUT com lista = %d aiTargets=%q", code, targets(out))
	}

	// PUT com "aiTargets": []: limpa, e o campo some do JSON.
	cleared := testService("api", "/")
	cleared["aiTargets"] = []string{}
	if code, raw := h.rawSyncRequest(http.MethodPut, "/api/services/"+created.ID, cleared, nil); code != http.StatusOK || strings.Contains(string(raw), "aiTargets") {
		t.Errorf("PUT com a lista vazia = %d %s", code, raw)
	}
	if code, raw := h.rawSyncRequest(http.MethodGet, "/api/services/"+created.ID, nil, nil); code != http.StatusOK || strings.Contains(string(raw), "aiTargets") {
		t.Errorf("GET depois de limpar = %d %s", code, raw)
	}
}

// buildNetwork assume "auto" por padrão e permanece "auto" ao salvar para
// que adicionar package.json depois ative internet na construção.
func TestBuildNetworkAutoViaAPI(t *testing.T) {
	h, st := servicesHarness(t, newFakeServiceManager())
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	body := map[string]any{"name": "node", "preset": "node", "image": "node:lts-alpine", "port": 8080,
		"files": []map[string]any{{"path": "server.js", "content": "x"}}}
	svc := createService(t, h, col, body)
	if svc.BuildNetwork != service.MockServiceBuildNetworkAuto || svc.BuildNeedsInternet() {
		t.Fatalf("criado: buildNetwork=%q internet=%v", svc.BuildNetwork, svc.BuildNeedsInternet())
	}
	svc.Files = append(svc.Files, service.ServiceFile{Path: "package.json", Content: `{"dependencies":{"ws":"^8"}}`})
	var out dto.ServiceWithStatus
	if code := h.do(http.MethodPut, "/api/services/"+svc.ID, svc, &out); code != http.StatusOK {
		t.Fatalf("PUT = %d", code)
	}
	saved, err := st.GetService(t.Context(), svc.ID)
	if err != nil || saved.BuildNetwork != service.MockServiceBuildNetworkAuto || !saved.NeedsBuild() || !saved.BuildNeedsInternet() {
		t.Errorf("com o package.json: buildNetwork=%q constrói=%v internet=%v %v", saved.BuildNetwork, saved.NeedsBuild(), saved.BuildNeedsInternet(), err)
	}

	for i, network := range []string{"auto", "none", "internet"} {
		body := testService(fmt.Sprintf("r%d", i), fmt.Sprintf("/r%d", i))
		body["buildNetwork"] = network
		if created := createService(t, h, col, body); created.BuildNetwork != network {
			t.Errorf("buildNetwork %q gravado como %q", network, created.BuildNetwork)
		}
	}
	invalid := testService("errado", "/errado")
	invalid["buildNetwork"] = "bridge"
	if code, raw := h.rawSyncRequest(http.MethodPut, "/api/services/"+svc.ID, invalid, map[string]string{"Accept-Language": "en"}); code != http.StatusBadRequest || !strings.Contains(string(raw), "use auto, none, or internet") {
		t.Errorf("bridge = %d %s", code, raw)
	}
}

// Validate recusa no salvar caminhos que são arquivo e pasta ao mesmo tempo
// e workdir em /tmp (onde o tmpfs esconde o código copiado).
func TestSaveRejectsFileAndFolderConflictAndTmpWorkdir(t *testing.T) {
	h, _ := servicesHarness(t, newFakeServiceManager())
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	fileAndFolder := testService("api", "/")
	fileAndFolder["files"] = []map[string]any{{"path": "lib", "content": "x"}, {"path": "lib/util.js", "content": "y"}}
	inTmp := testService("api", "/")
	inTmp["workdir"] = "/tmp/app"
	for _, c := range []struct {
		name   string
		body   map[string]any
		locale string
		want   string
	}{
		{"arquivo e pasta", fileAndFolder, "", `o caminho \"lib\" é arquivo e também a pasta de \"lib/util.js\"`},
		{"arquivo e pasta em inglês", fileAndFolder, "en", `is a file and also the folder of`},
		{"pasta em /tmp", inTmp, "", "a pasta de trabalho não pode ficar em /tmp"},
		{"pasta em /tmp em espanhol", inTmp, "es", "la carpeta de trabajo no puede estar en /tmp"},
	} {
		code, raw := h.rawSyncRequest(http.MethodPost, "/api/collections/"+col+"/services", c.body, map[string]string{"Accept-Language": c.locale})
		if code != http.StatusBadRequest || !strings.Contains(string(raw), c.want) {
			t.Errorf("%s = %d %s", c.name, code, raw)
		}
	}
}

// approve põe approved e enabled e chama o gerente; a aprovação vale mesmo
// quando o serviço não pode subir agora — o estado diz o porquê.
func TestApproveSetsApprovedAndEnabled(t *testing.T) {
	g := newFakeServiceManager()
	h, st := servicesHarness(t, g)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	imported := service.MockService{CollectionID: col, Name: "importado", Mode: "image", Image: "x:1", Port: 80}
	if err := st.CreateService(t.Context(), &imported); err != nil {
		t.Fatal(err)
	}
	g.mu.Lock()
	g.erros["Approve"] = errors.New("a porta do mock está desligada")
	g.estados[imported.ID] = service.ServiceStatus{ServiceID: imported.ID, State: service.ServiceStateStopped}
	g.mu.Unlock()

	var out dto.ServiceStateResponse
	if code := h.do(http.MethodPost, "/api/services/"+imported.ID+"/approve", nil, &out); code != http.StatusOK {
		t.Fatalf("approve = %d", code)
	}
	if out.Status.ServiceID != imported.ID || out.Status.State != service.ServiceStateStopped {
		t.Errorf("estado = %+v", out.Status)
	}
	persisted, _ := st.GetService(t.Context(), imported.ID)
	if !persisted.Approved || !persisted.Enabled {
		t.Errorf("depois de aprovar: approved=%v enabled=%v", persisted.Approved, persisted.Enabled)
	}
	if !g.viu("Approve " + imported.ID) {
		t.Errorf("chamadas = %v", g.todas())
	}
}

// start liga e stop desliga (o enabled no banco); restart não mexe nele. O
// que não foi aprovado não é ligado nem chega ao gerente.
func TestStartStopAndRestart(t *testing.T) {
	g := newFakeServiceManager()
	h, st := servicesHarness(t, g)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	body := testService("api", "/")
	body["enabled"] = false
	svc := createService(t, h, col, body)
	enabled := func() bool {
		t.Helper()
		s, err := st.GetService(t.Context(), svc.ID)
		if err != nil {
			t.Fatal(err)
		}
		return s.Enabled
	}

	var out dto.ServiceStateResponse
	if code := h.do(http.MethodPost, "/api/services/"+svc.ID+"/start", nil, &out); code != http.StatusOK || out.Status.ServiceID != svc.ID {
		t.Fatalf("start = %d %+v", code, out)
	}
	if !enabled() || !g.viu("Start "+svc.ID) {
		t.Errorf("start: ligado=%v chamadas=%v", enabled(), g.todas())
	}
	if code := h.do(http.MethodPost, "/api/services/"+svc.ID+"/restart", nil, &out); code != http.StatusOK || !enabled() || !g.viu("Restart "+svc.ID) {
		t.Errorf("restart = %d ligado=%v", code, enabled())
	}
	if code := h.do(http.MethodPost, "/api/services/"+svc.ID+"/stop", nil, &out); code != http.StatusOK || enabled() || !g.viu("Stop "+svc.ID) {
		t.Errorf("stop = %d ligado=%v", code, enabled())
	}

	imported := service.MockService{CollectionID: col, Name: "importado", Mode: "image", Image: "x:1", Port: 80, PathPrefix: "/imp"}
	if err := st.CreateService(t.Context(), &imported); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"start", "restart"} {
		var conflict dto.ServiceConflict
		code := h.do(http.MethodPost, "/api/services/"+imported.ID+"/"+action, nil, &conflict)
		if code != http.StatusConflict || conflict.State != service.ServiceStateNeedsApproval || !strings.Contains(conflict.Error, "aprove o serviço") {
			t.Errorf("%s do importado = %d %+v", action, code, conflict)
		}
	}
	if s, _ := st.GetService(t.Context(), imported.ID); s.Enabled {
		t.Error("o start recusado ligou o importado")
	}
	if g.viu("Start "+imported.ID) || g.viu("Restart "+imported.ID) {
		t.Errorf("o gerente foi chamado para o importado: %v", g.todas())
	}
}

// Iniciar com a porta do mock desligada grava enabled=true e retorna 200
// (stopped/port-off). O PUT nunca altera enabled para evitar que um rascunho
// desatualizado da aba desligue ou ligue o serviço.
func TestStartWithPortOffEnablesAndPutDoesNotToggle(t *testing.T) {
	g := newFakeServiceManager()
	h, st := servicesHarness(t, g)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	body := testService("api", "/")
	body["enabled"] = false
	svc := createService(t, h, col, body)
	g.mu.Lock()
	g.estados[svc.ID] = service.ServiceStatus{ServiceID: svc.ID, State: service.ServiceStateStopped, Reason: service.ServiceReasonPortOff}
	g.mu.Unlock()

	var out dto.ServiceStateResponse
	if code := h.do(http.MethodPost, "/api/services/"+svc.ID+"/start", nil, &out); code != http.StatusOK {
		t.Fatalf("start com a porta desligada = %d", code)
	}
	if out.Status.State != service.ServiceStateStopped || out.Status.Reason != service.ServiceReasonPortOff {
		t.Errorf("estado = %+v", out.Status)
	}
	saved, err := st.GetService(t.Context(), svc.ID)
	if err != nil || !saved.Enabled {
		t.Fatalf("depois do start: enabled=%v %v", saved.Enabled, err)
	}

	// A aba salva o código com o rascunho de antes do Iniciar.
	svc.Files[0].Content = "console.log('novo')\n"
	svc.Enabled = false
	var savedByPut dto.ServiceWithStatus
	if code := h.do(http.MethodPut, "/api/services/"+svc.ID, svc, &savedByPut); code != http.StatusOK || !savedByPut.Service.Enabled {
		t.Errorf("PUT = %d enabled=%v", code, savedByPut.Service.Enabled)
	}
	if saved, _ = st.GetService(t.Context(), svc.ID); !saved.Enabled || saved.Files[0].Content != "console.log('novo')\n" {
		t.Errorf("depois do PUT: enabled=%v arquivo=%q", saved.Enabled, saved.Files[0].Content)
	}
	if savedCalls := g.savedNow(); len(savedCalls) != 2 || !savedCalls[1].Enabled {
		t.Errorf("Saved recebeu %+v", savedCalls)
	}

	// E no outro sentido: desligado pelo Parar, o PUT com enabled=true não
	// liga.
	if code := h.do(http.MethodPost, "/api/services/"+svc.ID+"/stop", nil, &out); code != http.StatusOK {
		t.Fatalf("stop = %d", code)
	}
	svc.Enabled = true
	if code := h.do(http.MethodPut, "/api/services/"+svc.ID, svc, &savedByPut); code != http.StatusOK || savedByPut.Service.Enabled {
		t.Errorf("PUT com enabled=true = %d enabled=%v", code, savedByPut.Service.Enabled)
	}
	if saved, _ = st.GetService(t.Context(), svc.ID); saved.Enabled {
		t.Error("o PUT ligou o serviço desligado")
	}
}

// Iniciar e Reiniciar na coleção de um agente são 409 untrusted, sem gravar
// o ligado e sem chamar o gerente: um serviço ali nunca roda, e o ligado
// gravado seria uma intenção que nada cumpre — a tela mostraria o
// interruptor ligado de um serviço que não sobe.
func TestStartInAgentCollectionRejectsWithoutEnabling(t *testing.T) {
	g := newFakeServiceManager()
	h, st := servicesHarness(t, g)
	ctx := t.Context()
	col := &collection.Collection{Name: "Do agente", Origin: collection.OriginMCP}
	if err := st.CreateCollection(ctx, col); err != nil {
		t.Fatal(err)
	}
	svc := service.MockService{CollectionID: col.ID, Name: "api", Mode: "image", Image: "x:1", Port: 80, Approved: true}
	if err := st.CreateService(ctx, &svc); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ action, locale, want string }{
		{"start", "", "esta coleção foi criada por um agente"},
		{"start", "en", "this collection was created by an agent"},
		{"restart", "es", "esta colección la creó un agente"},
	} {
		code, raw := h.rawSyncRequest(http.MethodPost, "/api/services/"+svc.ID+"/"+c.action, nil, map[string]string{"Accept-Language": c.locale})
		var conflict dto.ServiceConflict
		_ = json.Unmarshal(raw, &conflict)
		if code != http.StatusConflict || conflict.State != service.ServiceStateUntrusted || !strings.Contains(conflict.Error, c.want) {
			t.Errorf("%s (%s) = %d %s", c.action, c.locale, code, raw)
		}
	}
	if saved, _ := st.GetService(ctx, svc.ID); saved.Enabled {
		t.Error("o start recusado ligou o serviço da coleção de agente")
	}
	if g.viu("Start "+svc.ID) || g.viu("Restart "+svc.ID) {
		t.Errorf("o gerente foi chamado: %v", g.todas())
	}
}

// O erro do gerente numa ação é 409 com o estado e o texto no idioma do pedido
// (quando vem de *mockserver.ServiceError).
func TestManagerActionErrorsReturn409(t *testing.T) {
	g := newFakeServiceManager()
	h, _ := servicesHarness(t, g)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	svc := createService(t, h, col, testService("api", "/"))

	g.mu.Lock()
	g.erros["Start"] = &mockserver.ServiceError{Status: http.StatusServiceUnavailable, State: service.ServiceStateUntrusted,
		Message: func(l i18n.Locale) string {
			if l == i18n.En {
				return "agent collection"
			}
			return "coleção de agente"
		}}
	g.erros["Restart"] = errors.New("a porta do mock está desligada")
	g.erros["Pull"] = &mockserver.ServiceError{State: service.ServiceStatePulling, Message: func(i18n.Locale) string { return "já baixando" }}
	g.estados[svc.ID] = service.ServiceStatus{ServiceID: svc.ID, State: service.ServiceStateStopped}
	g.mu.Unlock()

	for _, c := range []struct {
		action, locale, wantText, wantState string
	}{
		{"start", "en", "agent collection", service.ServiceStateUntrusted},
		{"start", "", "coleção de agente", service.ServiceStateUntrusted},
		{"restart", "", "a porta do mock está desligada", service.ServiceStateStopped},
		{"pull", "", "já baixando", service.ServiceStatePulling},
	} {
		code, raw := h.rawSyncRequest(http.MethodPost, "/api/services/"+svc.ID+"/"+c.action, nil, map[string]string{"Accept-Language": c.locale})
		var conflict dto.ServiceConflict
		_ = json.Unmarshal(raw, &conflict)
		if code != http.StatusConflict || conflict.Error != c.wantText || conflict.State != c.wantState {
			t.Errorf("%s (%s) = %d %s", c.action, c.locale, code, raw)
		}
	}
}

// Cada rota com {id} de serviço que não existe responde 404, e as da coleção
// também, com a coleção que não existe.
func TestMissingServicesReturn404(t *testing.T) {
	g := newFakeServiceManager()
	h, _ := servicesHarness(t, g)
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/api/services/nao-existe", nil},
		{http.MethodPut, "/api/services/nao-existe", testService("api", "/")},
		{http.MethodDelete, "/api/services/nao-existe", nil},
		{http.MethodPost, "/api/services/nao-existe/approve", nil},
		{http.MethodPost, "/api/services/nao-existe/start", nil},
		{http.MethodPost, "/api/services/nao-existe/stop", nil},
		{http.MethodPost, "/api/services/nao-existe/restart", nil},
		{http.MethodPost, "/api/services/nao-existe/pull", nil},
		{http.MethodPost, "/api/services/nao-existe/pull/cancel", nil},
		{http.MethodGet, "/api/services/nao-existe/events", nil},
		{http.MethodGet, "/api/collections/nao-existe/services", nil},
		{http.MethodPost, "/api/collections/nao-existe/services", testService("api", "/")},
	} {
		code, raw := h.rawSyncRequest(c.method, c.path, c.body, nil)
		if code != http.StatusNotFound || !strings.Contains(string(raw), "não encontrado") {
			t.Errorf("%s %s = %d %s", c.method, c.path, code, raw)
		}
	}
	if calls := g.todas(); len(calls) != 0 {
		t.Errorf("o gerente foi chamado para serviço que não existe: %v", calls)
	}
}

// Entrada inválida é 400 com o motivo: o serviço que não passa no Validate,
// a referência de imagem que viraria flag do CLI, o after que não é número.
func TestServicesRejectInvalidInput(t *testing.T) {
	g := newFakeServiceManager()
	h, _ := servicesHarness(t, g)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	svc := createService(t, h, col, testService("api", "/"))

	invalid := testService("Nome Com Espaço", "/")
	noPort := testService("api", "/")
	delete(noPort, "port")
	badEnv := testService("api", "/")
	badEnv["env"] = []map[string]any{{"name": "PORT", "value": "1"}}
	for _, c := range []struct {
		method, path string
		body         any
		want         string
	}{
		{http.MethodPost, "/api/collections/" + col + "/services", invalid, "o nome do serviço"},
		{http.MethodPut, "/api/services/" + svc.ID, noPort, "a porta do serviço"},
		{http.MethodPut, "/api/services/" + svc.ID, badEnv, "o Resqui define a variável PORT"},
		{http.MethodGet, "/api/services/image?ref=--privileged", nil, "imagem inválida"},
		{http.MethodGet, "/api/services/image", nil, "informe a imagem"},
		{http.MethodGet, "/api/services/" + svc.ID + "/events?after=-1", nil, "after inválido"},
		{http.MethodPost, "/api/services/" + svc.ID + "/pull", map[string]any{"image": "-x"}, "imagem inválida"},
	} {
		code, raw := h.rawSyncRequest(c.method, c.path, c.body, nil)
		if code != http.StatusBadRequest || !strings.Contains(string(raw), c.want) {
			t.Errorf("%s %s = %d %s", c.method, c.path, code, raw)
		}
	}
	for _, c := range g.todas() {
		if strings.HasPrefix(c, "Image") || strings.HasPrefix(c, "Pull") {
			t.Errorf("o gerente recebeu entrada inválida: %s", c)
		}
	}
}

// O teto da coleção e os conflitos de nome e prefixo são 409 com o motivo.
func TestServiceConflictsReturn409(t *testing.T) {
	h, _ := servicesHarness(t, newFakeServiceManager())
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	var ids []string
	for i := range service.MaxServicesPerCollection {
		ids = append(ids, createService(t, h, col, testService(fmt.Sprintf("s%d", i), fmt.Sprintf("/p%d", i))).ID)
	}
	for _, c := range []struct {
		name         string
		method, path string
		body         any
		want         string
	}{
		{"quinto", http.MethodPost, "/api/collections/" + col + "/services", testService("s9", "/p9"), "máximo de 4 serviços"},
		{"prefixo de outro", http.MethodPut, "/api/services/" + ids[0], testService("s0", "/p1"), "já é de outro serviço"},
		{"nome de outro", http.MethodPut, "/api/services/" + ids[0], testService("s1", "/p0"), "já é de outro serviço"},
	} {
		code, raw := h.rawSyncRequest(c.method, c.path, c.body, nil)
		if code != http.StatusConflict || !strings.Contains(string(raw), c.want) {
			t.Errorf("%s = %d %s", c.name, code, raw)
		}
	}
	// O nome repetido na criação também, numa coleção que ainda tem vaga.
	other := h.mustCreate("/api/collections", map[string]any{"name": "Outra"})
	createService(t, h, other, testService("api", "/"))
	if code, raw := h.rawSyncRequest(http.MethodPost, "/api/collections/"+other+"/services", testService("api", "/x"), map[string]string{"Accept-Language": "en"}); code != http.StatusConflict || !strings.Contains(string(raw), "already belongs to another service") {
		t.Errorf("nome repetido = %d %s", code, raw)
	}
}

// DELETE para o serviço no gerente e apaga a linha; uma falha do gerente
// (sem motor) não impede a remoção.
func TestDeleteService(t *testing.T) {
	g := newFakeServiceManager()
	h, _ := servicesHarness(t, g)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	svc := createService(t, h, col, testService("api", "/"))
	g.mu.Lock()
	g.erros["Delete"] = errors.New("sem motor")
	g.mu.Unlock()
	if code := h.do(http.MethodDelete, "/api/services/"+svc.ID, nil, nil); code != http.StatusNoContent {
		t.Fatalf("DELETE = %d", code)
	}
	if !g.viu("Delete " + svc.ID) {
		t.Errorf("chamadas = %v", g.todas())
	}
	if code := h.do(http.MethodGet, "/api/services/"+svc.ID, nil, nil); code != http.StatusNotFound {
		t.Errorf("GET depois do DELETE = %d", code)
	}
}

// As predefinições e as imagens vêm do gerente; sem motor, image e images
// respondem o estado do motor no lugar, com 200.
func TestPresetsAndImages(t *testing.T) {
	g := newFakeServiceManager()
	h, _ := servicesHarness(t, g)

	var presets []service.ServicePreset
	if code := h.do(http.MethodGet, "/api/services/presets", nil, &presets); code != http.StatusOK || len(presets) != 3 || presets[2].ReadyTimeoutSec != 120 {
		t.Errorf("presets = %d %+v", code, presets)
	}

	g.mu.Lock()
	g.imagem = service.ServiceImageInfo{Present: true, ID: "sha256:abc", Arch: "arm64", ExposedPorts: []int{8080}}
	g.imagens = []string{"python:3-alpine", "node:lts-alpine"}
	g.mu.Unlock()
	var info service.ServiceImageInfo
	if code := h.do(http.MethodGet, "/api/services/image?ref=python:3-alpine", nil, &info); code != http.StatusOK || !info.Present || info.ID != "sha256:abc" {
		t.Errorf("image = %d %+v", code, info)
	}
	if !g.viu("Image python:3-alpine") {
		t.Errorf("chamadas = %v", g.todas())
	}
	var images []string
	if code := h.do(http.MethodGet, "/api/services/images", nil, &images); code != http.StatusOK || len(images) != 2 {
		t.Errorf("images = %d %v", code, images)
	}

	for _, c := range []struct {
		name       string
		err        error
		wantReason string
	}{
		{"sem motor", fakeEngineError{dommock.MockIsolationStatus{Engine: dommock.MockEngineDocker, Reason: dommock.MockIsolationReasonEngineDown}}, dommock.MockIsolationReasonEngineDown},
		{"sem motor embrulhado", fmt.Errorf("preparar: %w", fakeEngineError{dommock.MockIsolationStatus{Reason: dommock.MockIsolationReasonNoEngine}}), dommock.MockIsolationReasonNoEngine},
		{"binário sem o executor", errors.ErrUnsupported, dommock.MockIsolationReasonNoEngine},
	} {
		g.mu.Lock()
		g.erros["Image"], g.erros["LocalImages"] = c.err, c.err
		g.mu.Unlock()
		for _, path := range []string{"/api/services/image?ref=x:1", "/api/services/images"} {
			var out dto.NoEngineResponse
			if code := h.do(http.MethodGet, path, nil, &out); code != http.StatusOK || out.Engine.Reason != c.wantReason {
				t.Errorf("%s %s = %d %+v", c.name, path, code, out)
			}
		}
	}

	g.mu.Lock()
	g.erros["Image"] = errors.New("falha qualquer")
	g.mu.Unlock()
	if code := h.do(http.MethodGet, "/api/services/image?ref=x:1", nil, nil); code != http.StatusInternalServerError {
		t.Errorf("falha qualquer = %d", code)
	}
}

// O pull usa a imagem do corpo; sem ela, a que o needs-image pede; sem as
// duas, a do serviço. Responde 202 e o download segue depois do pedido: o
// contexto que o gerente recebe não cai com ele.
func TestPullSelectsImageAndOutlivesRequest(t *testing.T) {
	g := newFakeServiceManager()
	h, _ := servicesHarness(t, g)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	svc := createService(t, h, col, testService("api", "/"))

	var out dto.ServiceStateResponse
	if code := h.doRaw(http.MethodPost, "/api/services/"+svc.ID+"/pull", nil, &out); code != http.StatusAccepted || out.Status.ServiceID != svc.ID {
		t.Fatalf("pull sem corpo = %d %+v", code, out)
	}
	g.mu.Lock()
	g.estados[svc.ID] = service.ServiceStatus{ServiceID: svc.ID, State: service.ServiceStateNeedsImage, Image: "base:2"}
	g.mu.Unlock()
	if code := h.do(http.MethodPost, "/api/services/"+svc.ID+"/pull", map[string]any{}, &out); code != http.StatusAccepted {
		t.Fatalf("pull do needs-image = %d", code)
	}
	if code := h.do(http.MethodPost, "/api/services/"+svc.ID+"/pull", map[string]any{"image": "python:3-alpine"}, &out); code != http.StatusAccepted {
		t.Fatalf("pull com imagem = %d", code)
	}
	for _, want := range []string{"Pull " + svc.ID + " resqui-teste:1", "Pull " + svc.ID + " base:2", "Pull " + svc.ID + " python:3-alpine"} {
		if !g.viu(want) {
			t.Errorf("faltou %q em %v", want, g.todas())
		}
	}
	g.mu.Lock()
	contexts := slices.Clone(g.contextos)
	g.mu.Unlock()
	for _, ctx := range contexts {
		if ctx.Err() != nil {
			t.Errorf("o contexto do pull caiu com o pedido: %v", ctx.Err())
		}
	}

	if code := h.do(http.MethodPost, "/api/services/"+svc.ID+"/pull/cancel", nil, &out); code != http.StatusOK || !g.viu("CancelPull "+svc.ID) {
		t.Errorf("cancel = %d %v", code, g.todas())
	}
}

type consoleEvent struct{ nome, dado string }

// readEvents lê até n eventos SSE (comentários contam como ":"), ou até EOF.
func readEvents(t *testing.T, reader *bufio.Reader, n int) []consoleEvent {
	t.Helper()
	var out []consoleEvent
	var current consoleEvent
	for len(out) < n {
		line, err := reader.ReadString('\n')
		if err != nil {
			if !errors.Is(err, io.EOF) {
				t.Fatalf("ler SSE: %v", err)
			}
			return out
		}
		line = strings.TrimRight(line, "\n")
		switch {
		case line == "":
			if current.nome != "" {
				out = append(out, current)
			}
			current = consoleEvent{}
		case strings.HasPrefix(line, ":"):
			current.nome = ":"
		case strings.HasPrefix(line, "event: "):
			current.nome = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			current.dado = strings.TrimPrefix(line, "data: ")
		}
	}
	return out
}

// O console do serviço por SSE: state primeiro; dropped com as linhas que o
// anel já descartou; as guardadas com seq maior que after; depois ao vivo,
// pulando a linha repetida e contando o salto como dropped; um comentário
// a cada batimento; e o fim quando o gerente fecha o canal.
func TestServiceConsoleSSE(t *testing.T) {
	g := newFakeServiceManager()
	h, _ := servicesHarness(t, g)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	svc := createService(t, h, col, testService("api", "/"))

	logLine := func(seq uint64, text string) service.ServiceLogLine {
		return service.ServiceLogLine{Seq: seq, T: time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC), Src: service.ServiceLogStdout, Text: text}
	}
	g.mu.Lock()
	g.estados[svc.ID] = service.ServiceStatus{ServiceID: svc.ID, State: service.ServiceStateReady}
	g.backlog = []service.ServiceLogLine{logLine(2, "velha"), logLine(3, "três"), logLine(4, "quatro")}
	g.descartadas = 7
	g.eventos = make(chan service.ServiceEvent, 8)
	g.mu.Unlock()

	req, _ := http.NewRequest(http.MethodGet, h.srv.URL+"/api/services/"+svc.ID+"/events?after=2", nil)
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("events = %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	reader := bufio.NewReader(resp.Body)

	initial := readEvents(t, reader, 4)
	want := []consoleEvent{
		{"state", `"state":"ready"`},
		{"dropped", `{"n":7}`},
		{"log", `"text":"três"`},
		{"log", `"text":"quatro"`},
	}
	if len(initial) != len(want) {
		t.Fatalf("início = %+v", initial)
	}
	for i, w := range want {
		if initial[i].nome != w.nome || !strings.Contains(initial[i].dado, w.dado) {
			t.Errorf("evento %d = %+v, queria %+v", i, initial[i], w)
		}
	}
	g.mu.Lock()
	after := g.depois
	g.mu.Unlock()
	if after != 2 {
		t.Errorf("Subscribe recebeu after = %d", after)
	}

	// Ao vivo: a 4 de novo (corrida da assinatura) é pulada; a 5 passa; da
	// 5 para a 8 sumiram duas; um estado novo.
	l4, l5 := logLine(4, "quatro"), logLine(5, "cinco")
	stStarting := service.ServiceStatus{ServiceID: svc.ID, State: service.ServiceStateStarting}
	g.eventos <- service.ServiceEvent{Log: &l4}
	g.eventos <- service.ServiceEvent{Log: &l5}
	g.eventos <- service.ServiceEvent{Log: &service.ServiceLogLine{Seq: 8, Src: service.ServiceLogRequest, Text: "GET / 200"}}
	g.eventos <- service.ServiceEvent{Status: &stStarting}
	live := filterComments(readEvents(t, reader, 8), 4)
	want = []consoleEvent{
		{"log", `"text":"cinco"`},
		{"dropped", `{"n":2}`},
		{"log", `"seq":8`},
		{"state", `"state":"starting"`},
	}
	if len(live) != len(want) {
		t.Fatalf("ao vivo = %+v", live)
	}
	for i, w := range want {
		if live[i].nome != w.nome || !strings.Contains(live[i].dado, w.dado) {
			t.Errorf("ao vivo %d = %+v, queria %+v", i, live[i], w)
		}
	}

	// Parado, o fluxo leva um comentário a cada batimento (20 ms aqui).
	if heartbeat := readEvents(t, reader, 1); len(heartbeat) != 1 || heartbeat[0].nome != ":" {
		t.Errorf("batimento = %+v", heartbeat)
	}

	close(g.eventos)
	if rest, err := io.ReadAll(reader); err != nil || strings.Contains(string(rest), "event:") {
		t.Errorf("depois de fechar o canal: %q %v", rest, err)
	}
	select {
	case <-g.cancelado:
	case <-time.After(2 * time.Second):
		t.Error("a assinatura não foi cancelada no fim do fluxo")
	}
}

// Se o cliente reconecta com after de outra sessão (gerente sinaliza reset),
// o SSE envia `reset` ({}) após `state` e reenvia o backlog sem filtrar pelo
// after antigo.
func TestConsoleFromAnotherSessionRestartsWithReset(t *testing.T) {
	g := newFakeServiceManager()
	h, _ := servicesHarness(t, g)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	svc := createService(t, h, col, testService("api", "/"))

	logLine := func(seq uint64, text string) service.ServiceLogLine {
		return service.ServiceLogLine{Seq: seq, T: time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC), Src: service.ServiceLogStdout, Text: text}
	}
	g.mu.Lock()
	g.reset = true
	g.backlog = []service.ServiceLogLine{logLine(1, "um"), logLine(2, "dois"), logLine(3, "três")}
	g.eventos = make(chan service.ServiceEvent, 8)
	g.mu.Unlock()

	req, _ := http.NewRequest(http.MethodGet, h.srv.URL+"/api/services/"+svc.ID+"/events?after=300", nil)
	req.Header.Set("Accept-Language", "es")
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	reader := bufio.NewReader(resp.Body)

	l4, l6 := logLine(4, "quatro"), logLine(6, "seis")
	g.eventos <- service.ServiceEvent{Log: &l4}
	g.eventos <- service.ServiceEvent{Log: &l6}
	events := filterComments(readEvents(t, reader, 12), 8)
	want := []consoleEvent{
		{"state", `"state":"stopped"`},
		{"reset", `{}`},
		{"log", `"text":"um"`},
		{"log", `"text":"dois"`},
		{"log", `"text":"três"`},
		{"log", `"text":"quatro"`},
		{"dropped", `{"n":1}`},
		{"log", `"text":"seis"`},
	}
	if len(events) != len(want) {
		t.Fatalf("eventos = %+v", events)
	}
	for i, w := range want {
		if events[i].nome != w.nome || !strings.Contains(events[i].dado, w.dado) {
			t.Errorf("evento %d = %+v, queria %+v", i, events[i], w)
		}
	}
	if events[1].dado != "{}" {
		t.Errorf("dado do reset = %q", events[1].dado)
	}
	g.mu.Lock()
	after, locale := g.depois, g.idioma
	g.mu.Unlock()
	if after != 300 || locale != i18n.Es {
		t.Errorf("Subscribe recebeu after=%d idioma=%q", after, locale)
	}
}

// Sem reset (a mesma sessão), nenhum evento reset sai, e o after filtra o
// backlog como sempre.
func TestConsoleFromSameSessionDoesNotSendReset(t *testing.T) {
	g := newFakeServiceManager()
	h, _ := servicesHarness(t, g)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	svc := createService(t, h, col, testService("api", "/"))
	g.mu.Lock()
	g.backlog = []service.ServiceLogLine{{Seq: 1, Text: "um"}, {Seq: 2, Text: "dois"}}
	g.mu.Unlock()
	resp, err := h.srv.Client().Get(h.srv.URL + "/api/services/" + svc.ID + "/events?after=1")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	events := filterComments(readEvents(t, bufio.NewReader(resp.Body), 3), 2)
	if len(events) != 2 || events[0].nome != "state" || events[1].nome != "log" || !strings.Contains(events[1].dado, `"text":"dois"`) {
		t.Errorf("eventos = %+v", events)
	}
}

// Com after=0 (ou após reset com anel vazio), se a primeira linha ao vivo já
// tem seq > 1, o cliente deve receber dropped para as linhas puladas.
func TestConsoleCountsInitialGap(t *testing.T) {
	logLine := func(seq uint64) service.ServiceLogLine {
		return service.ServiceLogLine{Seq: seq, T: time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC), Src: service.ServiceLogStdout, Text: fmt.Sprint("linha ", seq)}
	}
	cases := []struct {
		name    string
		after   string
		reset   bool
		dropped uint64
		live    []uint64
		want    []consoleEvent
	}{
		{"primeira linha com Seq 5", "0", false, 0, []uint64{5, 6}, []consoleEvent{
			{"state", `"state":`}, {"dropped", `{"n":4}`}, {"log", `"seq":5`}, {"log", `"seq":6`},
		}},
		{"primeira linha com Seq 1", "0", false, 0, []uint64{1, 2}, []consoleEvent{
			{"state", `"state":`}, {"log", `"seq":1`}, {"log", `"seq":2`},
		}},
		{"dropped de abertura já explica", "0", false, 3, []uint64{4, 6}, []consoleEvent{
			{"state", `"state":`}, {"dropped", `{"n":3}`}, {"log", `"seq":4`}, {"dropped", `{"n":1}`}, {"log", `"seq":6`},
		}},
		{"reset com o anel vazio", "40", true, 0, []uint64{3}, []consoleEvent{
			{"state", `"state":`}, {"reset", `{}`}, {"dropped", `{"n":2}`}, {"log", `"seq":3`},
		}},
		{"reset e a primeira linha", "40", true, 0, []uint64{1}, []consoleEvent{
			{"state", `"state":`}, {"reset", `{}`}, {"log", `"seq":1`},
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g := newFakeServiceManager()
			h, _ := servicesHarness(t, g)
			col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
			svc := createService(t, h, col, testService("api", "/"))
			g.mu.Lock()
			g.reset, g.descartadas = c.reset, c.dropped
			g.eventos = make(chan service.ServiceEvent, 8)
			g.mu.Unlock()
			resp, err := h.srv.Client().Get(h.srv.URL + "/api/services/" + svc.ID + "/events?after=" + c.after)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			for _, seq := range c.live {
				l := logLine(seq)
				g.eventos <- service.ServiceEvent{Log: &l}
			}
			events := filterComments(readEvents(t, bufio.NewReader(resp.Body), len(c.want)+4), len(c.want))
			if len(events) != len(c.want) {
				t.Fatalf("eventos = %+v", events)
			}
			for i, w := range c.want {
				if events[i].nome != w.nome || !strings.Contains(events[i].dado, w.dado) {
					t.Errorf("evento %d = %+v, queria %+v", i, events[i], w)
				}
			}
		})
	}
}

func filterComments(events []consoleEvent, n int) []consoleEvent {
	var out []consoleEvent
	for _, e := range events {
		if e.nome != ":" && len(out) < n {
			out = append(out, e)
		}
	}
	return out
}

// O cliente que fecha o console cancela a assinatura no gerente: sem isso,
// cada aba fechada deixaria um assinante pendurado no anel.
func TestClosedConsoleCancelsSubscription(t *testing.T) {
	g := newFakeServiceManager()
	h, _ := servicesHarness(t, g)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	svc := createService(t, h, col, testService("api", "/"))

	ctx, cancel := context.WithCancel(t.Context())
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, h.srv.URL+"/api/services/"+svc.ID+"/events", nil)
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if ev := readEvents(t, bufio.NewReader(resp.Body), 1); len(ev) != 1 || ev[0].nome != "state" {
		t.Errorf("primeiro evento = %+v", ev)
	}
	cancel()
	resp.Body.Close()
	select {
	case <-g.cancelado:
	case <-time.After(2 * time.Second):
		t.Error("a assinatura ficou pendurada depois de o cliente sair")
	}
}

// O dto.MockPayload lista os serviços da coleção com o estado do gerente; sem
// gerente, o estado de um binário sem o executor em contêiner.
func TestMockPayloadIncludesServices(t *testing.T) {
	g := newFakeServiceManager()
	for name, mgr := range map[string]*fakeServiceManager{"com gerente": g, "sem gerente": nil} {
		t.Run(name, func(t *testing.T) {
			h, st := servicesHarness(t, mgr)
			col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
			svc := service.MockService{CollectionID: col, Name: "auth", Mode: "image", Image: "x:1", Port: 80, PathPrefix: "/auth"}
			if err := st.CreateService(t.Context(), &svc); err != nil {
				t.Fatal(err)
			}
			wantState := service.ServiceStateNoEngine
			if mgr != nil {
				mgr.mu.Lock()
				mgr.estados[svc.ID] = service.ServiceStatus{ServiceID: svc.ID, State: service.ServiceStateSleeping}
				mgr.mu.Unlock()
				wantState = service.ServiceStateSleeping
			}
			var cfg dto.MockPayload
			if code := h.do(http.MethodGet, "/api/collections/"+col+"/mock", nil, &cfg); code != http.StatusOK {
				t.Fatalf("GET mock = %d", code)
			}
			if len(cfg.Services) != 1 {
				t.Fatalf("services = %+v", cfg.Services)
			}
			if s := cfg.Services[0]; s.ID != svc.ID || s.Name != "auth" || s.PathPrefix != "/auth" || s.Status.State != wantState {
				t.Errorf("resumo = %+v", s)
			}
			// Sem serviço é a lista vazia, e não null.
			other := h.mustCreate("/api/collections", map[string]any{"name": "Outra"})
			if _, raw := h.rawSyncRequest(http.MethodGet, "/api/collections/"+other+"/mock", nil, nil); !strings.Contains(string(raw), `"services":[]`) {
				t.Errorf("mock sem serviço = %s", raw)
			}
		})
	}
}

// Ligar a porta do mock avisa o gerente, com pelaTela falso para o MCP (os
// serviços ficam dormindo); um PUT que só muda o estado inicial com a porta
// no ar não avisa; desligar avisa OnPortStopped.
func TestMockPortNotifiesServices(t *testing.T) {
	g := newFakeServiceManager()
	h, _ := servicesHarness(t, g)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	base := "/api/collections/" + col + "/mock"
	port := freePort(t)

	count := func(call string) int {
		n := 0
		for _, c := range g.todas() {
			if c == call {
				n++
			}
		}
		return n
	}
	send := func(body map[string]any, headers map[string]string) {
		t.Helper()
		if code, raw := h.rawSyncRequest(http.MethodPut, base, body, headers); code != http.StatusOK {
			t.Fatalf("PUT mock %v = %d %s", body, code, raw)
		}
	}

	send(map[string]any{"enabled": true, "port": port}, nil)
	if count("PortaLigada "+col+" true") != 1 {
		t.Fatalf("ligar pela tela: %v", g.todas())
	}
	send(map[string]any{"seed": `{"a":1}`}, nil)
	if count("PortaLigada "+col+" true") != 1 {
		t.Errorf("trocar o estado inicial acordou os serviços: %v", g.todas())
	}
	send(map[string]any{"enabled": false}, nil)
	if count("PortaDesligada "+col) != 1 {
		t.Errorf("desligar: %v", g.todas())
	}
	send(map[string]any{"enabled": true, "port": port}, map[string]string{handler.ClientHeader: handler.ClientMCP})
	if count("PortaLigada "+col+" false") != 1 {
		t.Errorf("ligar pelo MCP: %v", g.todas())
	}
	// Trocar a porta com o mock no ar é ligar de novo, noutra porta.
	send(map[string]any{"port": freePort(t)}, nil)
	if count("PortaLigada "+col+" true") != 2 {
		t.Errorf("trocar a porta: %v", g.todas())
	}
}

// Apagar a coleção para os serviços dela no gerente.
func TestDeleteCollectionRemovesServices(t *testing.T) {
	g := newFakeServiceManager()
	h, _ := servicesHarness(t, g)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	createService(t, h, col, testService("api", "/"))
	if code := h.do(http.MethodDelete, "/api/collections/"+col, nil, nil); code != http.StatusNoContent {
		t.Fatalf("DELETE coleção = %d", code)
	}
	if !g.viu("RemoverDaColecao " + col) {
		t.Errorf("chamadas = %v", g.todas())
	}
}
