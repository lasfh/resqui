package mockserver

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	dommock "github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/shared"
)

func TestPath(t *testing.T) {
	cases := map[string]string{
		"https://api.exemplo.com/v1/pedidos":   "/v1/pedidos",
		"https://api.exemplo.com":              "/",
		"https://api.exemplo.com/":             "/",
		"{{base_url}}/pedidos/{{id}}":          "/pedidos/{{id}}",
		"{{base_url}}":                         "/",
		"/pedidos":                             "/pedidos",
		"pedidos":                              "/pedidos",
		"https://api.exemplo.com/busca?q=café": "/busca",
		"https://api.exemplo.com/itens/":       "/itens",
		"  https://api.exemplo.com/x  ":        "/x",
	}
	for url, want := range cases {
		if got := Path(url); got != want {
			t.Errorf("Path(%q) = %q, want %q", url, got, want)
		}
	}
}

// mk monta um mock ligado, do jeito que a coleção o guarda.
func mk(name, method, path string, status int, body string) *dommock.Mock {
	return &dommock.Mock{Name: name, Method: method, Path: path, Status: status,
		Body: body, ContentType: "application/json", Enabled: true}
}

func TestRoutesOfIgnoresDisabledMockAndGroupsMatches(t *testing.T) {
	disabled := mk("fora", "GET", "/c", 200, "{}")
	disabled.Enabled = false

	routes := RoutesOf([]*dommock.Mock{
		mk("um", "get", "/a", 200, "{}"),
		mk("achado", "GET", "/pedidos/{{id}}", 200, "{}"),
		mk("sumiu", "GET", "/pedidos/{{id}}", 404, "{}"),
		disabled,
	})
	if len(routes) != 2 {
		t.Fatalf("mocks do mesmo método e caminho viram uma rota só: %+v", routes)
	}
	if routes[0].Method != "GET" {
		t.Errorf("o método deveria ser normalizado, veio %q", routes[0].Method)
	}
	if len(routes[1].Mocks) != 2 || routes[1].Mocks[0].Name != "achado" {
		t.Errorf("a rota deveria juntar os dois, na ordem da coleção: %+v", routes[1].Mocks)
	}
}

func TestMatchPrefersMoreSpecificPath(t *testing.T) {
	routes := RoutesOf([]*dommock.Mock{
		mk("por id", "GET", "/pedidos/{{id}}", 200, "{}"),
		mk("novo", "GET", "/pedidos/novo", 200, "{}"),
		mk("criar", "POST", "/pedidos", 201, "{}"),
	})

	cases := []struct {
		method, path, want string
	}{
		{"GET", "/pedidos/novo", "novo"}, // literal ganha do curinga
		{"GET", "/pedidos/42", "por id"}, // curinga atende o resto
		{"GET", "/pedidos/42/itens", ""}, // fundo diferente não casa
		{"POST", "/pedidos", "criar"},
		{"GET", "/pedidos", ""},          // método diferente não casa
		{"POST", "/pedidos/", "criar"},   // barra final é o mesmo endpoint
		{"get", "/pedidos/42", "por id"}, // método em minúsculas
		{"GET", "/pedidos//itens", ""},   // segmento vazio não casa curinga
	}
	for _, c := range cases {
		route := Match(routes, c.method, c.path)
		name := ""
		if route != nil {
			name = route.Mocks[0].Name
		}
		if name != c.want {
			t.Errorf("%s %s = %q, want %q", c.method, c.path, name, c.want)
		}
	}
}

// Um mock criado de uma requisição com path variable no estilo do Postman
// guarda `/pedidos/:id`; o cliente pede `/pedidos/42`, e é isso que tem de
// casar, com a mesma prioridade do `{{id}}`.
func TestMatchTreatsPathVariableAsWildcard(t *testing.T) {
	routes := RoutesOf([]*dommock.Mock{
		mk("por id", "GET", "/pedidos/:id", 200, "{}"),
		mk("novo", "GET", "/pedidos/novo", 200, "{}"),
		mk("item", "GET", "/pedidos/:id/itens/:item", 200, "{}"),
		mk("arquivo", "GET", "/relatorios/:nome.json", 200, "{}"),
		mk("dois pontos", "GET", "/raiz/:", 200, "{}"),
		mk("ponto", "GET", "/raiz/:.x", 200, "{}"),
	})

	cases := []struct {
		method, path, want string
	}{
		{"GET", "/pedidos/42", "por id"},            // :id casa com qualquer segmento
		{"GET", "/pedidos/novo", "novo"},            // literal ganha do :id
		{"GET", "/pedidos/:id", "por id"},           // o próprio marcador também casa
		{"GET", "/pedidos/42/itens/7", "item"},      // vários no mesmo caminho
		{"GET", "/pedidos//itens/7", ""},            // segmento vazio não casa
		{"GET", "/pedidos/42/outros/7", ""},         // literal do meio tem de bater
		{"GET", "/relatorios/maio.json", "arquivo"}, // nome até o ponto; .json é literal
		{"GET", "/relatorios/maio.xml", ""},         // sufixo diferente não casa
		{"GET", "/relatorios/.json", ""},            // sem nada para a variável
		{"GET", "/raiz/qualquer", ""},               // `:` sozinho é literal
		{"GET", "/raiz/:", "dois pontos"},
		{"GET", "/raiz/a.x", ""}, // `:.x` não tem nome: literal
	}
	for _, c := range cases {
		route := Match(routes, c.method, c.path)
		name := ""
		if route != nil {
			name = route.Mocks[0].Name
		}
		if name != c.want {
			t.Errorf("%s %s = %q, want %q", c.method, c.path, name, c.want)
		}
	}
}

// testServer sobe um mock com as rotas dadas e devolve a URL base.
func testServer(t *testing.T, mocks []*dommock.Mock) string {
	t.Helper()
	load := func(context.Context, string) ([]Route, error) { return RoutesOf(mocks), nil }
	m := NewManager("127.0.0.1", load, slog.New(slog.DiscardHandler))
	// Port 0 não serve: a configuração tem faixa fixa. Tenta portas altas até
	// achar uma livre, para o teste não depender de uma porta específica.
	var lastErr error
	for port := 39000; port < 39050; port++ {
		lastErr = m.Apply(dommock.MockConfig{Enabled: true, CollectionID: "c1", Port: port})
		if lastErr == nil {
			t.Cleanup(m.Close)
			_, baseURL := m.Status("c1")
			return baseURL
		}
	}
	t.Fatalf("não foi possível abrir porta para o mock: %v", lastErr)
	return ""
}

func TestServerReturnsMock(t *testing.T) {
	withHeader := mk("criar pedido", "POST", "/pedidos", 201, `{"id":1}`)
	withHeader.Headers = []shared.KeyValue{{Key: "X-Total", Value: "7", Enabled: true}}
	base := testServer(t, []*dommock.Mock{
		withHeader,
		mk("achado", "GET", "/pedidos/{{id}}", 200, `{"id":42}`),
		mk("sumiu", "GET", "/pedidos/{{id}}", 404, `{"erro":"não existe"}`),
	})

	resp, err := http.Post(base+"/pedidos", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 201 || string(body) != `{"id":1}` {
		t.Errorf("status %d corpo %q", resp.StatusCode, body)
	}
	if resp.Header.Get("X-Total") != "7" {
		t.Errorf("header do exemplo não veio: %q", resp.Header.Get("X-Total"))
	}
	if resp.Header.Get("Content-Type") != "application/json" {
		t.Errorf("content-type = %q", resp.Header.Get("Content-Type"))
	}
	if resp.Header.Get(MockHeader) != "criar pedido" {
		t.Errorf("a resposta deveria dizer qual mock atendeu: %q", resp.Header.Get(MockHeader))
	}

	// Sem escolher, vale o primeiro mock da rota.
	resp2, err := http.Get(base + "/pedidos/42")
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != 200 {
		t.Errorf("sem escolha o primeiro mock deveria valer, veio %d", resp2.StatusCode)
	}

	// Escolhendo pelo nome, vem o outro.
	req, _ := http.NewRequest(http.MethodGet, base+"/pedidos/42", nil)
	req.Header.Set(MockHeader, "sumiu")
	resp3, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp3.Body.Close()
	if resp3.StatusCode != 404 {
		t.Errorf("o mock escolhido pelo header deveria valer, veio %d", resp3.StatusCode)
	}
}

func TestServerExplainsUnmatchedRoute(t *testing.T) {
	base := testServer(t, []*dommock.Mock{mk("listar", "GET", "/pedidos", 200, "[]")})

	resp, err := http.Get(base + "/nao-existe")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, quer 404", resp.StatusCode)
	}
	var body struct {
		Error  string   `json:"error"`
		Routes []string `json:"rotas"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	// Listar o que existe é o que transforma o 404 em pista.
	if len(body.Routes) != 1 || body.Routes[0] != "GET /pedidos" {
		t.Errorf("o 404 deveria listar as rotas: %+v", body)
	}
}

func TestServerAnswersPreflight(t *testing.T) {
	base := testServer(t, []*dommock.Mock{mk("listar", "GET", "/pedidos", 200, "[]")})

	req, _ := http.NewRequest(http.MethodOptions, base+"/pedidos", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("preflight = %d, quer 204", resp.StatusCode)
	}
	if resp.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Error("sem CORS um front em desenvolvimento não consegue consumir o mock")
	}
}

func TestServerDelaysWhenRequested(t *testing.T) {
	slow := mk("devagar", "GET", "/lenta", 200, "{}")
	slow.DelayMS = 250
	base := testServer(t, []*dommock.Mock{slow})

	start := time.Now()
	resp, err := http.Get(base + "/lenta")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if elapsed := time.Since(start); elapsed < 200*time.Millisecond {
		t.Errorf("a resposta deveria ter esperado o atraso, levou %s", elapsed)
	}
}

func TestApplyStopsAndRestartsServer(t *testing.T) {
	mocks := []*dommock.Mock{mk("listar", "GET", "/pedidos", 200, "[]")}
	load := func(context.Context, string) ([]Route, error) { return RoutesOf(mocks), nil }
	m := NewManager("127.0.0.1", load, slog.New(slog.DiscardHandler))
	t.Cleanup(m.Close)

	cfg := dommock.MockConfig{Enabled: true, CollectionID: "c1", Port: 39100}
	if err := m.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	if running, _ := m.Status("c1"); !running {
		t.Fatal("deveria estar no ar")
	}

	cfg.Enabled = false
	if err := m.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	running, baseURL := m.Status("c1")
	if running {
		t.Error("deveria ter desligado")
	}
	if baseURL != "" {
		t.Errorf("desligado não deveria ter endereço: %q", baseURL)
	}

	// A porta volta a ficar livre para a próxima subida.
	cfg.Enabled = true
	if err := m.Apply(cfg); err != nil {
		t.Fatalf("religar: %v", err)
	}
	if running, _ := m.Status("c1"); !running {
		t.Error("deveria ter voltado ao ar")
	}
}

// TestTwoCollectionsServeSimultaneously é o motivo de existir um gerente: duas
// APIs diferentes, dois mocks no ar, cada um na sua porta.
func TestTwoCollectionsServeSimultaneously(t *testing.T) {
	byCollection := map[string][]*dommock.Mock{
		"pedidos":  {mk("listar", "GET", "/itens", 200, `{"de":"pedidos"}`)},
		"clientes": {mk("listar", "GET", "/itens", 200, `{"de":"clientes"}`)},
	}
	load := func(_ context.Context, collection string) ([]Route, error) {
		return RoutesOf(byCollection[collection]), nil
	}
	m := NewManager("127.0.0.1", load, slog.New(slog.DiscardHandler))
	t.Cleanup(m.Close)

	if err := m.Apply(dommock.MockConfig{Enabled: true, CollectionID: "pedidos", Port: 39400}); err != nil {
		t.Fatal(err)
	}
	if err := m.Apply(dommock.MockConfig{Enabled: true, CollectionID: "clientes", Port: 39401}); err != nil {
		t.Fatalf("a segunda coleção deveria subir sem desligar a primeira: %v", err)
	}

	// Cada porta responde com o conteúdo da sua coleção.
	for collection, want := range map[string]string{"pedidos": `{"de":"pedidos"}`, "clientes": `{"de":"clientes"}`} {
		running, baseURL := m.Status(collection)
		if !running {
			t.Fatalf("%s deveria estar no ar", collection)
		}
		resp, err := http.Get(baseURL + "/itens")
		if err != nil {
			t.Fatalf("%s: %v", collection, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(body) != want {
			t.Errorf("%s devolveu %s, queria %s", collection, body, want)
		}
	}

	if active := m.Running(); len(active) != 2 {
		t.Errorf("deveriam ser dois mocks no ar, são %d", len(active))
	}

	// Desligar um não encosta no outro.
	if err := m.Apply(dommock.MockConfig{CollectionID: "pedidos", Port: 39400}); err != nil {
		t.Fatal(err)
	}
	if running, _ := m.Status("pedidos"); running {
		t.Error("pedidos deveria ter desligado")
	}
	if running, _ := m.Status("clientes"); !running {
		t.Error("clientes deveria continuar no ar")
	}
}

// TestPortAlreadyServesAnotherCollection recusa a porta com uma explicação, em vez de
// deixar o sistema operacional dizer apenas "address already in use".
func TestPortAlreadyServesAnotherCollection(t *testing.T) {
	load := func(context.Context, string) ([]Route, error) { return nil, nil }
	m := NewManager("127.0.0.1", load, slog.New(slog.DiscardHandler))
	t.Cleanup(m.Close)

	if err := m.Apply(dommock.MockConfig{Enabled: true, CollectionID: "c1", Port: 39500}); err != nil {
		t.Fatal(err)
	}
	err := m.Apply(dommock.MockConfig{Enabled: true, CollectionID: "c2", Port: 39500})
	if err == nil || !strings.Contains(err.Error(), "já serve outra coleção") {
		t.Fatalf("erro = %v, queria a explicação de porta tomada", err)
	}
	if running, _ := m.Status("c1"); !running {
		t.Error("a primeira coleção deveria continuar no ar")
	}
}

func TestMockWithoutCollectionDoesNotStart(t *testing.T) {
	m := NewManager("127.0.0.1", func(context.Context, string) ([]Route, error) { return nil, nil },
		slog.New(slog.DiscardHandler))
	t.Cleanup(m.Close)

	// Com um servidor por coleção, um mock sem coleção não é uma configuração
	// pela metade: é um pedido sem sentido, e dizer isso é melhor que ignorar.
	if err := m.Apply(dommock.MockConfig{Enabled: true, Port: 39200}); err == nil {
		t.Error("sem coleção escolhida não há o que servir")
	}
	if len(m.Running()) != 0 {
		t.Error("nada deveria ter subido")
	}
}

func TestBusyPortDoesNotStopRunningMock(t *testing.T) {
	mocks := []*dommock.Mock{mk("listar", "GET", "/pedidos", 200, "[]")}
	load := func(context.Context, string) ([]Route, error) { return RoutesOf(mocks), nil }
	m := NewManager("127.0.0.1", load, slog.New(slog.DiscardHandler))
	t.Cleanup(m.Close)

	good := dommock.MockConfig{Enabled: true, CollectionID: "c1", Port: 39300}
	if err := m.Apply(good); err != nil {
		t.Fatal(err)
	}
	_, addr := m.Status("c1")

	// Alguém já ocupa a porta que o usuário vai tentar.
	intruder, err := net.Listen("tcp", "127.0.0.1:39301")
	if err != nil {
		t.Skipf("porta de teste indisponível: %v", err)
	}
	defer intruder.Close()

	busy := good
	busy.Port = 39301
	if err := m.Apply(busy); err == nil {
		t.Fatal("mudar para uma porta ocupada deveria falhar")
	}

	// O mock anterior tem de continuar atendendo, na porta de antes.
	running, now := m.Status("c1")
	if !running || now != addr {
		t.Fatalf("o mock anterior deveria ter voltado: running=%v addr=%q", running, now)
	}
	resp, err := http.Get(addr + "/pedidos")
	if err != nil {
		t.Fatalf("o mock anterior parou de atender: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("status = %d, quer 200", resp.StatusCode)
	}
	if active := m.Running(); len(active) != 1 || active[0].Port != good.Port {
		t.Errorf("o mock deveria ter voltado à porta anterior: %+v", active)
	}
}
