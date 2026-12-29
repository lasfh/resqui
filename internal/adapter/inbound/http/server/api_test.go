package server

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/quic-go/quic-go/http3"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/middleware"
	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/adapter/outbound/mockserver"
	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	"github.com/lasfh/resqui/internal/application/dto"
	svcmock "github.com/lasfh/resqui/internal/application/mock"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/execution"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/shared"
	"github.com/lasfh/resqui/internal/domain/workspace"
)

// harness embrulha a API sob teste.
type harness struct {
	t     *testing.T
	srv   *httptest.Server
	token string
}

// newHarness cria a API sem token, que é o caminho da maioria dos testes.
func newHarness(t *testing.T) *harness {
	return newHarnessCom(t, Config{}, nil)
}

// newHarnessCom permite exercitar as proteções de acesso.
func newHarnessCom(t *testing.T, sec Config, assets fs.FS) *harness {
	t.Helper()
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatalf("abrir store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	log := slog.New(slog.DiscardHandler)
	// O mock só abre porta quando ligado, então ter um aqui não custa nada e
	// deixa as rotas de /api/mock exercitarem o caminho de verdade.
	mocks := mockserver.NewManager("127.0.0.1", svcmock.NewProgramLoader(st).CollectionRoutes, log)
	t.Cleanup(mocks.Close)
	srvInstance := New(sec, Deps{Repository: st, Assets: assets, Mocks: mocks}, log)

	srv := httptest.NewServer(srvInstance.Handler())
	t.Cleanup(srv.Close)
	return &harness{t: t, srv: srv, token: sec.Token}
}

// do executa uma chamada na API e decodifica a resposta em out (se não-nil).
func (h *harness) do(method, path string, body any, out any) int {
	h.t.Helper()
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			h.t.Fatalf("serializar corpo: %v", err)
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, h.srv.URL+path, rdr)
	if err != nil {
		h.t.Fatalf("montar requisição: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if h.token != "" {
		req.Header.Set(middleware.TokenHeader, h.token)
	}

	resp, err := h.srv.Client().Do(req)
	if err != nil {
		h.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			h.t.Fatalf("decodificar resposta de %s %s: %v", method, path, err)
		}
	}
	return resp.StatusCode
}

// doRaw manda o corpo exatamente como veio, sem serializar — é assim que a
// importação recebe um arquivo que não é JSON, como um OpenAPI em YAML.
func (h *harness) doRaw(method, path string, body []byte, out any) int {
	h.t.Helper()
	req, err := http.NewRequest(method, h.srv.URL+path, bytes.NewReader(body))
	if err != nil {
		h.t.Fatalf("montar requisição: %v", err)
	}
	if h.token != "" {
		req.Header.Set(middleware.TokenHeader, h.token)
	}
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		h.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			h.t.Fatalf("decodificar resposta de %s %s: %v", method, path, err)
		}
	}
	return resp.StatusCode
}

// mustCreate faz uma chamada esperando 201 e devolve o id gerado.
func (h *harness) mustCreate(path string, body any) string {
	h.t.Helper()
	var out struct {
		ID string `json:"id"`
	}
	if code := h.do(http.MethodPost, path, body, &out); code != http.StatusCreated {
		h.t.Fatalf("POST %s = %d, quer 201", path, code)
	}
	if out.ID == "" {
		h.t.Fatalf("POST %s não devolveu id", path)
	}
	return out.ID
}

// A rota de saúde responde 200 com o status ok.
func TestHealth(t *testing.T) {
	h := newHarness(t)
	var out map[string]string
	if code := h.do(http.MethodGet, "/api/health", nil, &out); code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if out["status"] != "ok" {
		t.Errorf("resposta = %v", out)
	}
}

// A árvore de uma coleção vem aninhada: na raiz, a pasta e a requisição solta;
// dentro da pasta, a subpasta; e dentro dela, a requisição.
func TestCollectionTree(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})

	folder := h.mustCreate("/api/collections/"+col+"/folders", map[string]any{"name": "v1"})
	sub := h.mustCreate("/api/collections/"+col+"/folders", map[string]any{"name": "users", "parentId": folder})
	inside := h.mustCreate("/api/collections/"+col+"/requests",
		map[string]any{"name": "listar", "method": "GET", "url": "/users", "folderId": sub})
	atRoot := h.mustCreate("/api/collections/"+col+"/requests",
		map[string]any{"name": "ping", "method": "GET", "url": "/ping"})

	var tree []*collection.TreeNode
	if code := h.do(http.MethodGet, "/api/collections/"+col+"/tree", nil, &tree); code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if len(tree) != 2 {
		t.Fatalf("raiz deveria ter 2 nós, veio %d", len(tree))
	}
	if tree[0].ID != folder || tree[0].Type != "folder" {
		t.Fatalf("primeiro nó deveria ser a pasta: %+v", tree[0])
	}
	if tree[1].ID != atRoot || tree[1].Type != "request" {
		t.Fatalf("segundo nó deveria ser a requisição da raiz: %+v", tree[1])
	}
	if len(tree[0].Children) != 1 || tree[0].Children[0].ID != sub {
		t.Fatalf("subpasta ausente: %+v", tree[0].Children)
	}
	children := tree[0].Children[0].Children
	if len(children) != 1 || children[0].ID != inside || children[0].Method != "GET" {
		t.Fatalf("requisição aninhada ausente: %+v", children)
	}
}

// A interface calcula a herança de auth pela árvore: cada pasta precisa vir
// com o tipo da sua auth, e só com o tipo — a credencial não pode vazar para
// uma rota lida o tempo todo.
func TestTreeIncludesFolderAuthType(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	withAuth := h.mustCreate("/api/collections/"+col+"/folders", map[string]any{
		"name": "admin", "auth": map[string]any{"type": "bearer", "token": "segredo-da-pasta"},
	})
	inherits := h.mustCreate("/api/collections/"+col+"/folders", map[string]any{"name": "livre", "parentId": withAuth})
	h.mustCreate("/api/collections/"+col+"/requests",
		map[string]any{"name": "r", "method": "GET", "url": "/r", "folderId": inherits})

	req, err := http.NewRequest(http.MethodGet, h.srv.URL+"/api/collections/"+col+"/tree", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if strings.Contains(string(raw), "segredo-da-pasta") {
		t.Fatal("a árvore não deveria levar a credencial da pasta")
	}
	var tree []*collection.TreeNode
	if err := json.Unmarshal(raw, &tree); err != nil {
		t.Fatalf("decodificar árvore: %v", err)
	}
	if len(tree) != 1 || tree[0].AuthType != collection.AuthBearer {
		t.Fatalf("pasta com bearer deveria vir com authType=bearer: %+v", tree[0])
	}
	sub := tree[0].Children[0]
	if sub.AuthType != collection.AuthInherit {
		t.Errorf("pasta sem auth própria deveria vir como inherit, veio %q", sub.AuthType)
	}
	if req := sub.Children[0]; req.AuthType != "" {
		t.Errorf("requisição não leva authType na árvore, veio %q", req.AuthType)
	}
}

// Mover uma requisição troca a pasta e a posição dela, e parentId nulo a leva
// para a raiz da coleção.
func TestMoveRequestBetweenFolders(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	a := h.mustCreate("/api/collections/"+col+"/folders", map[string]any{"name": "a"})
	b := h.mustCreate("/api/collections/"+col+"/folders", map[string]any{"name": "b"})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "r", "folderId": a})

	var moved collection.Request
	if code := h.do(http.MethodPost, "/api/requests/"+req+"/move",
		map[string]any{"parentId": b, "position": 3}, &moved); code != http.StatusOK {
		t.Fatalf("mover = %d", code)
	}
	if moved.FolderID == nil || *moved.FolderID != b || moved.Position != 3 {
		t.Errorf("movimento não aplicado: %+v", moved)
	}

	if code := h.do(http.MethodPost, "/api/requests/"+req+"/move",
		map[string]any{"parentId": nil, "position": 1}, &moved); code != http.StatusOK {
		t.Fatalf("mover para a raiz = %d", code)
	}
	if moved.FolderID != nil {
		t.Errorf("requisição deveria ter ido para a raiz: %+v", moved.FolderID)
	}
}

// O status de cada recusa comum: 400 para o nome que falta, para o campo
// desconhecido e para o /run sem requisição; 404 para o que não existe.
func TestValidationsAndErrorStatuses(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})

	cases := []struct {
		name   string
		method string
		path   string
		body   any
		want   int
	}{
		{"coleção sem nome", http.MethodPost, "/api/collections", map[string]any{"name": ""}, http.StatusBadRequest},
		{"pasta sem nome", http.MethodPost, "/api/collections/" + col + "/folders", map[string]any{"name": ""}, http.StatusBadRequest},
		{"requisição sem nome", http.MethodPost, "/api/collections/" + col + "/requests", map[string]any{"name": ""}, http.StatusBadRequest},
		{"coleção inexistente", http.MethodGet, "/api/collections/xxx", nil, http.StatusNotFound},
		{"pasta inexistente", http.MethodGet, "/api/folders/xxx", nil, http.StatusNotFound},
		{"requisição inexistente", http.MethodGet, "/api/requests/xxx", nil, http.StatusNotFound},
		{"pasta em coleção inexistente", http.MethodPost, "/api/collections/xxx/folders", map[string]any{"name": "f"}, http.StatusNotFound},
		{"campo desconhecido", http.MethodPost, "/api/collections", map[string]any{"name": "x", "campoInvalido": 1}, http.StatusBadRequest},
		{"run sem requisição", http.MethodPost, "/api/run", map[string]any{}, http.StatusBadRequest},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if code := h.do(c.method, c.path, c.body, nil); code != c.want {
				t.Errorf("%s %s = %d, quer %d", c.method, c.path, code, c.want)
			}
		})
	}
}

// Mover uma pasta para dentro de uma descendente dela é recusado com 400:
// fecharia um ciclo.
func TestMoveFolderIntoDescendantReturns400(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	parent := h.mustCreate("/api/collections/"+col+"/folders", map[string]any{"name": "pai"})
	child := h.mustCreate("/api/collections/"+col+"/folders", map[string]any{"name": "filha", "parentId": parent})

	if code := h.do(http.MethodPost, "/api/folders/"+parent+"/move",
		map[string]any{"parentId": child, "position": 1}, nil); code != http.StatusBadRequest {
		t.Errorf("status = %d, quer 400", code)
	}
}

// TestRunInheritsFromCollectionAndFolders cobre o caminho completo: variáveis da
// coleção e do ambiente, headers herdados e auth herdada.
func TestRunInheritsFromCollectionAndFolders(t *testing.T) {
	var gotHeader http.Header
	var gotPath string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeader, gotPath = r.Header.Clone(), r.URL.Path
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer target.Close()

	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{
		"name":      "Demo",
		"auth":      map[string]any{"type": "bearer", "token": "{{tok}}"},
		"headers":   []map[string]any{{"key": "X-Colecao", "value": "c", "enabled": true}},
		"variables": []map[string]any{{"key": "tok", "value": "padrao", "enabled": true}},
	})
	folder := h.mustCreate("/api/collections/"+col+"/folders", map[string]any{
		"name":    "v1",
		"headers": []map[string]any{{"key": "X-Pasta", "value": "p", "enabled": true}},
	})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "listar", "method": "GET", "url": "{{host}}/users", "folderId": folder,
	})
	env := h.mustCreate("/api/collections/"+col+"/environments", map[string]any{
		"name": "local",
		"variables": []map[string]any{
			{"key": "host", "value": target.URL, "enabled": true},
			{"key": "tok", "value": "do-ambiente", "enabled": true},
		},
	})

	var resp execution.Response
	if code := h.do(http.MethodPost, "/api/requests/"+req+"/run",
		map[string]any{"environmentId": env}, &resp); code != http.StatusOK {
		t.Fatalf("run = %d", code)
	}
	if resp.Error != "" {
		t.Fatalf("erro na execução: %s", resp.Error)
	}
	if resp.Status != http.StatusOK || gotPath != "/users" {
		t.Errorf("status=%d caminho=%q", resp.Status, gotPath)
	}
	if gotHeader.Get("X-Colecao") != "c" {
		t.Error("header da coleção não foi herdado")
	}
	if gotHeader.Get("X-Pasta") != "p" {
		t.Error("header da pasta não foi herdado")
	}
	if got := gotHeader.Get("Authorization"); got != "Bearer do-ambiente" {
		t.Errorf("authorization = %q; auth da coleção com variável do ambiente esperada", got)
	}

	var hist []*execution.HistoryEntry
	h.do(http.MethodGet, "/api/history", nil, &hist)
	if len(hist) != 1 || hist[0].RequestID == nil || *hist[0].RequestID != req {
		t.Errorf("execução deveria ter ido para o histórico: %+v", hist)
	}
}

// TestRunUsesDraftWithoutSaving garante que dá para executar o que está na tela.
func TestRunUsesDraftWithoutSaving(t *testing.T) {
	var gotPath string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = w.Write([]byte("ok"))
	}))
	defer target.Close()

	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	req := h.mustCreate("/api/collections/"+col+"/requests",
		map[string]any{"name": "r", "method": "GET", "url": target.URL + "/salvo"})

	var resp execution.Response
	h.do(http.MethodPost, "/api/requests/"+req+"/run", map[string]any{
		"request": map[string]any{"name": "r", "method": "GET", "url": target.URL + "/rascunho"},
	}, &resp)

	if gotPath != "/rascunho" {
		t.Errorf("caminho chamado = %q, quer /rascunho", gotPath)
	}
	// O que estava salvo não pode ter mudado.
	var saved collection.Request
	h.do(http.MethodGet, "/api/requests/"+req, nil, &saved)
	if saved.URL != target.URL+"/salvo" {
		t.Errorf("a execução do rascunho não deveria alterar o registro salvo: %q", saved.URL)
	}
}

// A versão do HTTP pedida nas opções é a que chega ao servidor: sem nada ou com
// http1.1, HTTP/1.1; com http2, HTTP/2.
func TestRunHonorsHTTPVersionOption(t *testing.T) {
	// Servidor h2c: atende HTTP/1.1 e HTTP/2 em texto claro, então a versão
	// da resposta mostra qual delas o transporte escolheu.
	echo := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.Proto)
	})
	target := httptest.NewUnstartedServer(echo)
	target.Config.Protocols = new(http.Protocols)
	target.Config.Protocols.SetHTTP1(true)
	target.Config.Protocols.SetUnencryptedHTTP2(true)
	target.Start()
	defer target.Close()

	h := newHarness(t)
	for version, want := range map[string]string{"": "HTTP/1.1", "http1.1": "HTTP/1.1", "http2": "HTTP/2.0"} {
		var resp execution.Response
		h.do(http.MethodPost, "/api/run", map[string]any{
			"request": map[string]any{"name": "x", "method": "GET", "url": target.URL},
			"options": map[string]any{"httpVersion": version},
		}, &resp)
		if resp.Body != want {
			t.Errorf("httpVersion %q: servidor viu %q, quer %q (erro: %q)", version, resp.Body, want, resp.Error)
		}
	}
}

// http3Server sobe um servidor só de HTTP/3 em 127.0.0.1 e devolve a URL
// dele. O certificado é o de teste do httptest, que nenhuma autoridade assina.
func http3Server(t *testing.T, h http.Handler) string {
	t.Helper()
	template := httptest.NewTLSServer(http.NotFoundHandler())
	certs := template.TLS.Certificates
	template.Close()

	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	srv := &http3.Server{Handler: h, TLSConfig: http3.ConfigureTLSConfig(&tls.Config{Certificates: certs})}
	go func() { _ = srv.Serve(conn) }()
	t.Cleanup(func() {
		_ = srv.Close()
		_ = conn.Close() // o Close do servidor não fecha um soquete que recebeu
	})
	return "https://" + conn.LocalAddr().String()
}

// O alvo só fala HTTP/3: chegar a ele prova que a opção foi da API ao
// transporte, viesse da execução, da coleção ou da requisição.
func TestRunHonorsHTTP3Option(t *testing.T) {
	target := http3Server(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.Proto)
	}))
	h := newHarness(t)
	check := func(source, path string, body any) {
		t.Helper()
		var resp execution.Response
		h.do(http.MethodPost, path, body, &resp)
		if resp.Body != "HTTP/3.0" || resp.Network == nil || resp.Network.HTTPVersion != "HTTP/3" {
			t.Errorf("opção da %s: corpo %q, rede %+v, erro %q", source, resp.Body, resp.Network, resp.Error)
		}
	}
	inHTTP3 := map[string]any{"httpVersion": "http3", "skipTlsVerify": true}

	check("execução", "/api/run", map[string]any{
		"request": map[string]any{"name": "x", "method": "GET", "url": target}, "options": inHTTP3,
	})

	col := h.mustCreate("/api/collections", map[string]any{"name": "Em HTTP/3"})
	h.do(http.MethodPut, "/api/collections/"+col, map[string]any{"name": "Em HTTP/3", "options": inHTTP3}, nil)
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "r", "method": "GET", "url": target})
	check("coleção", "/api/requests/"+req+"/run", nil)

	col = h.mustCreate("/api/collections", map[string]any{"name": "Automática"})
	req = h.mustCreate("/api/collections/"+col+"/requests",
		map[string]any{"name": "r", "method": "GET", "url": target, "options": inHTTP3})
	check("requisição", "/api/requests/"+req+"/run", nil)
}

// Execute uma requisição com o ambiente de outra coleção é recusado com 400, e
// a listagem de ambientes de uma coleção só enxerga os dela.
func TestEnvironmentFromOtherCollectionRejected(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	defer target.Close()

	h := newHarness(t)
	a := h.mustCreate("/api/collections", map[string]any{"name": "API A"})
	b := h.mustCreate("/api/collections", map[string]any{"name": "API B"})
	envB := h.mustCreate("/api/collections/"+b+"/environments", map[string]any{
		"name":      "prod",
		"variables": []map[string]any{{"key": "host", "value": target.URL, "enabled": true}},
	})
	req := h.mustCreate("/api/collections/"+a+"/requests",
		map[string]any{"name": "r", "method": "GET", "url": "{{host}}/x"})

	code := h.do(http.MethodPost, "/api/requests/"+req+"/run",
		map[string]any{"environmentId": envB}, nil)
	if code != http.StatusBadRequest {
		t.Errorf("usar ambiente de outra coleção = %d, quer 400", code)
	}

	// A listagem de cada coleção só enxerga os seus.
	var fromA []environment.Environment
	h.do(http.MethodGet, "/api/collections/"+a+"/environments", nil, &fromA)
	if len(fromA) != 0 {
		t.Errorf("a coleção A não deveria ver ambientes de B: %+v", fromA)
	}
}

// A exportação leva os ambientes da coleção, e a importação os recria dentro da
// coleção nova.
func TestExportIncludesEnvironments(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "API"})
	h.mustCreate("/api/collections/"+col+"/environments", map[string]any{
		"name":      "prod",
		"variables": []map[string]any{{"key": "host", "value": "https://p", "enabled": true}},
	})

	var doc portable.Collection
	h.do(http.MethodGet, "/api/collections/"+col+"/export", nil, &doc)
	if len(doc.Environments) != 1 || doc.Environments[0].Name != "prod" {
		t.Fatalf("a exportação deveria levar os ambientes: %+v", doc.Environments)
	}

	// E a importação os recria dentro da coleção nova.
	var res dto.ImportResult
	if code := h.do(http.MethodPost, "/api/collections/import", doc, &res); code != http.StatusCreated {
		t.Fatalf("importar = %d", code)
	}
	var envs []environment.Environment
	h.do(http.MethodGet, "/api/collections/"+res.Collection.ID+"/environments", nil, &envs)
	if len(envs) != 1 || envs[0].Name != "prod" || len(envs[0].Variables) != 1 {
		t.Errorf("ambientes não voltaram na importação: %+v", envs)
	}
	if envs[0].CollectionID != res.Collection.ID {
		t.Errorf("ambiente importado ficou fora da coleção: %q", envs[0].CollectionID)
	}
}

// As opções de execução de uma coleção: a nova nasce com os padrões, o PUT
// grava as que vieram e deixa as outras como estavam, o HTTP/3 persiste na
// coleção e na requisição, e o valor fora de faixa cai no padrão.
func TestCollectionOptionsPersist(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})

	// Coleção recém-criada já vem com os padrões, não zerada.
	var current collection.Collection
	h.do(http.MethodGet, "/api/collections/"+col, nil, &current)
	if current.Options != collection.DefaultRunOptions() {
		t.Errorf("coleção nova deveria vir com os padrões: %+v", current.Options)
	}

	h.do(http.MethodPut, "/api/collections/"+col, map[string]any{
		"name": "Demo", "options": map[string]any{"httpVersion": "http2", "timeoutSeconds": 7},
	}, nil)

	h.do(http.MethodGet, "/api/collections/"+col, nil, &current)
	if current.Options.HTTPVersion != collection.HTTPVersion2 || current.Options.TimeoutSeconds != 7 {
		t.Errorf("opções da coleção não persistiram: %+v", current.Options)
	}
	// Campo não informado no PUT continua como estava.
	if !current.Options.FollowRedirects {
		t.Errorf("followRedirects deveria ter sido preservado: %+v", current.Options)
	}

	h.do(http.MethodPut, "/api/collections/"+col, map[string]any{
		"name": "Demo", "options": map[string]any{"httpVersion": "http3"},
	}, nil)
	h.do(http.MethodGet, "/api/collections/"+col, nil, &current)
	if current.Options.HTTPVersion != collection.HTTPVersion3 || current.Options.TimeoutSeconds != 7 {
		t.Errorf("o HTTP/3 da coleção não persistiu: %+v", current.Options)
	}

	// Na requisição a opção também volta como foi gravada.
	id := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "r", "method": "GET", "url": "https://exemplo.com", "options": map[string]any{"httpVersion": "http3"},
	})
	var saved collection.Request
	h.do(http.MethodGet, "/api/requests/"+id, nil, &saved)
	if saved.Options.HTTPVersion == nil || *saved.Options.HTTPVersion != collection.HTTPVersion3 {
		t.Errorf("o HTTP/3 da requisição não persistiu: %+v", saved.Options)
	}

	// Valor fora de faixa não entra no banco.
	h.do(http.MethodPut, "/api/collections/"+col, map[string]any{
		"name": "Demo", "options": map[string]any{"timeoutSeconds": -3, "httpVersion": "http9"},
	}, &current)
	if current.Options.TimeoutSeconds != collection.DefaultRunOptions().TimeoutSeconds ||
		current.Options.HTTPVersion != collection.HTTPVersionAuto {
		t.Errorf("valores inválidos deveriam cair no padrão: %+v", current.Options)
	}
}

// A execução de uma requisição salva usa as opções da coleção; as do corpo do
// pedido as sobrepõem, campo a campo, só naquela execução; e a execução avulsa,
// sem coleção, usa os padrões.
func TestRunUsesCollectionOptions(t *testing.T) {
	dest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "cheguei")
	}))
	defer dest.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, dest.URL, http.StatusFound)
	}))
	defer origin.Close()

	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	h.do(http.MethodPut, "/api/collections/"+col, map[string]any{
		"name": "Demo", "options": map[string]any{"followRedirects": false},
	}, nil)
	req := h.mustCreate("/api/collections/"+col+"/requests",
		map[string]any{"name": "r", "method": "GET", "url": origin.URL})

	// Sem opções no corpo: valem as da coleção.
	var resp execution.Response
	h.do(http.MethodPost, "/api/requests/"+req+"/run", nil, &resp)
	if resp.Status != http.StatusFound {
		t.Errorf("deveria usar followRedirects da coleção: status = %d, quer 302", resp.Status)
	}

	// O corpo ainda sobrepõe, campo a campo, só naquela execução.
	h.do(http.MethodPost, "/api/requests/"+req+"/run",
		map[string]any{"options": map[string]any{"followRedirects": true}}, &resp)
	if resp.Status != http.StatusOK || resp.Body != "cheguei" {
		t.Errorf("o corpo deveria sobrepor: status = %d body = %q", resp.Status, resp.Body)
	}

	// Execução avulsa, sem coleção: valem os padrões, que seguem redirecionamento.
	h.do(http.MethodPost, "/api/run", map[string]any{
		"request": map[string]any{"name": "x", "method": "GET", "url": origin.URL},
	}, &resp)
	if resp.Status != http.StatusOK {
		t.Errorf("sem coleção deveria valer o padrão: status = %d, quer 200", resp.Status)
	}
}

// A opção gravada na requisição vence a da coleção; tirada a sobrescrita, a da
// coleção volta a valer.
func TestRequestOptionsOverrideCollection(t *testing.T) {
	dest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "cheguei")
	}))
	defer dest.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, dest.URL, http.StatusFound)
	}))
	defer origin.Close()

	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	// A requisição fica salva com followRedirects desligado só para ela.
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "r", "method": "GET", "url": origin.URL,
		"options": map[string]any{"followRedirects": false},
	})

	var resp execution.Response
	h.do(http.MethodPost, "/api/requests/"+req+"/run", nil, &resp)
	if resp.Status != http.StatusFound {
		t.Errorf("a opção da requisição deveria vencer a da coleção: status = %d, quer 302", resp.Status)
	}

	// Sem sobrescrita, a global volta a valer.
	var withoutOpts collection.Request
	h.do(http.MethodGet, "/api/requests/"+req, nil, &withoutOpts)
	withoutOpts.Options = collection.RequestOptions{}
	if code := h.do(http.MethodPut, "/api/requests/"+req, withoutOpts, nil); code != http.StatusOK {
		t.Fatalf("PUT requisição = %d", code)
	}
	h.do(http.MethodPost, "/api/requests/"+req+"/run", nil, &resp)
	if resp.Status != http.StatusOK || resp.Body != "cheguei" {
		t.Errorf("sem sobrescrita, status = %d body = %q, quer 200/cheguei", resp.Status, resp.Body)
	}
}

// As opções gravadas numa requisição voltam do banco como foram — as não
// informadas continuam nulas, que é herdar — e vão na exportação, com as da
// coleção.
func TestRequestOptionsPersistAndExport(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	id := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "r", "method": "GET", "url": "https://exemplo.com",
		"options": map[string]any{"httpVersion": "http2", "timeoutSeconds": 5},
	})

	var saved collection.Request
	h.do(http.MethodGet, "/api/requests/"+id, nil, &saved)
	if saved.Options.HTTPVersion == nil || *saved.Options.HTTPVersion != "http2" {
		t.Errorf("httpVersion não sobreviveu ao banco: %+v", saved.Options)
	}
	if saved.Options.TimeoutSeconds == nil || *saved.Options.TimeoutSeconds != 5 {
		t.Errorf("timeoutSeconds não sobreviveu ao banco: %+v", saved.Options)
	}
	// Os campos não sobrescritos continuam nulos, que é o "herdar".
	if saved.Options.FollowRedirects != nil || saved.Options.SkipTLSVerify != nil {
		t.Errorf("campo não informado deveria ficar nulo: %+v", saved.Options)
	}

	var doc portable.Collection
	h.do(http.MethodGet, "/api/collections/"+col+"/export", nil, &doc)
	if len(doc.Items) != 1 || doc.Items[0].Options == nil {
		t.Fatalf("a exportação não levou as opções: %+v", doc.Items)
	}
	if *doc.Items[0].Options.HTTPVersion != collection.HTTPVersion2 {
		t.Errorf("exportação trouxe %+v", doc.Items[0].Options)
	}
	if doc.Options == nil || *doc.Options != collection.DefaultRunOptions() {
		t.Errorf("a exportação deveria levar as opções da coleção: %+v", doc.Options)
	}
}

// Os cookies ligados de uma requisição são enviados com as variáveis
// resolvidas, o Set-Cookie da resposta volta interpretado, e os cookies da
// requisição sobrevivem à exportação e à importação.
func TestCookiesAreSentAndReturnedInResponse(t *testing.T) {
	var received string
	dest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = r.Header.Get("Cookie")
		http.SetCookie(w, &http.Cookie{Name: "sessao", Value: "nova", Path: "/", HttpOnly: true})
	}))
	defer dest.Close()

	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{
		"name":      "Demo",
		"variables": []map[string]any{{"key": "tok", "value": "abc", "enabled": true}},
	})
	id := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "r", "method": "GET", "url": dest.URL,
		"cookies": []map[string]any{
			{"key": "sessao", "value": "{{tok}}", "enabled": true},
			{"key": "desligado", "value": "x", "enabled": false},
		},
	})

	var resp execution.Response
	h.do(http.MethodPost, "/api/requests/"+id+"/run", nil, &resp)
	if received != "sessao=abc" {
		t.Errorf("cookie recebido = %q, quer sessao=abc", received)
	}
	if len(resp.Cookies) != 1 || resp.Cookies[0].Name != "sessao" || !resp.Cookies[0].HTTPOnly {
		t.Errorf("Set-Cookie não voltou interpretado: %+v", resp.Cookies)
	}

	// E o arquivo exportado leva os cookies, senão a requisição chegaria
	// incompleta do outro lado.
	var doc portable.Collection
	h.do(http.MethodGet, "/api/collections/"+col+"/export", nil, &doc)
	if len(doc.Items) != 1 || len(doc.Items[0].Cookies) != 2 {
		t.Fatalf("a exportação não levou os cookies: %+v", doc.Items)
	}

	var res dto.ImportResult
	if code := h.do(http.MethodPost, "/api/collections/import", doc, &res); code != http.StatusCreated {
		t.Fatalf("importar = %d", code)
	}
	var tree []*collection.TreeNode
	h.do(http.MethodGet, "/api/collections/"+res.Collection.ID+"/tree", nil, &tree)
	if len(tree) != 1 {
		t.Fatalf("a coleção importada deveria ter uma requisição: %+v", tree)
	}
	var imported collection.Request
	h.do(http.MethodGet, "/api/requests/"+tree[0].ID, nil, &imported)
	if len(imported.Cookies) != 2 {
		t.Fatalf("os cookies não voltaram na importação: %+v", imported.Cookies)
	}
	if c := imported.Cookies[0]; c.Key != "sessao" || c.Value != "{{tok}}" {
		t.Errorf("cookie importado = %+v", c)
	}
}

// O jar de cookies nasce desligado: nada é guardado nem reenviado. Ligado numa
// requisição só, guarda e reenvia o cookie sem ligar o da coleção; e dá para
// apagar um cookie guardado.
func TestCookieJarDefaultsOffAndEnablesPerRequest(t *testing.T) {
	var received string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = r.Header.Get("Cookie")
		http.SetCookie(w, &http.Cookie{Name: "sessao", Value: "abc", Path: "/"})
	}))
	defer target.Close()

	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	id := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "r", "method": "GET", "url": target.URL,
	})

	// Desligado por padrão: o Set-Cookie da primeira execução não volta na
	// segunda, e nada é guardado.
	var resp execution.Response
	h.do(http.MethodPost, "/api/requests/"+id+"/run", nil, &resp)
	h.do(http.MethodPost, "/api/requests/"+id+"/run", nil, &resp)
	if received != "" {
		t.Errorf("com o jar desligado nada deveria voltar, veio %q", received)
	}
	var stored []execution.JarCookie
	h.do(http.MethodGet, "/api/collections/"+col+"/cookies", nil, &stored)
	if len(stored) != 0 {
		t.Fatalf("o jar deveria estar vazio: %+v", stored)
	}

	// Ligado só nesta requisição, sem mexer na coleção.
	var saved collection.Request
	h.do(http.MethodGet, "/api/requests/"+id, nil, &saved)
	enabled := true
	saved.Options.CookieJar = &enabled
	if code := h.do(http.MethodPut, "/api/requests/"+id, saved, nil); code != http.StatusOK {
		t.Fatalf("PUT requisição = %d", code)
	}

	h.do(http.MethodPost, "/api/requests/"+id+"/run", nil, &resp)
	h.do(http.MethodPost, "/api/requests/"+id+"/run", nil, &resp)
	if received != "sessao=abc" {
		t.Errorf("cookie reenviado = %q, quer sessao=abc", received)
	}

	h.do(http.MethodGet, "/api/collections/"+col+"/cookies", nil, &stored)
	if len(stored) != 1 || stored[0].Name != "sessao" || stored[0].Value != "abc" {
		t.Fatalf("o jar deveria ter guardado a sessão: %+v", stored)
	}
	var colData collection.Collection
	h.do(http.MethodGet, "/api/collections/"+col, nil, &colData)
	if colData.Options.CookieJar {
		t.Error("ligar numa requisição não deveria ligar na coleção")
	}

	// E dá para apagar um cookie guardado, ou o jar inteiro.
	if code := h.do(http.MethodPost, "/api/collections/"+col+"/cookies/remove",
		stored[0], nil); code != http.StatusNoContent {
		t.Fatalf("remover cookie = %d", code)
	}
	h.do(http.MethodGet, "/api/collections/"+col+"/cookies", nil, &stored)
	if len(stored) != 0 {
		t.Fatalf("o cookie deveria ter sido removido: %+v", stored)
	}
}

// Com o jar ligado na coleção, o cookie que uma requisição recebeu vai na
// seguinte; desligá-lo numa requisição a deixa de fora, e o jar pode ser
// esvaziado.
func TestCollectionCookieJarAppliesToItsRequests(t *testing.T) {
	var received string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = r.Header.Get("Cookie")
		http.SetCookie(w, &http.Cookie{Name: "sessao", Value: "abc", Path: "/"})
	}))
	defer target.Close()

	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{
		"name":    "Demo",
		"options": map[string]any{"timeoutSeconds": 30, "followRedirects": true, "cookieJar": true},
	})
	// Uma requisição guarda o cookie; outra, da mesma coleção, já o recebe.
	setter := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "login", "method": "GET", "url": target.URL,
	})
	reader := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "perfil", "method": "GET", "url": target.URL,
	})

	var resp execution.Response
	h.do(http.MethodPost, "/api/requests/"+setter+"/run", nil, &resp)
	h.do(http.MethodPost, "/api/requests/"+reader+"/run", nil, &resp)
	if received != "sessao=abc" {
		t.Errorf("cookie da coleção = %q, quer sessao=abc", received)
	}

	// Desligar só numa requisição a deixa de fora do jar.
	var saved collection.Request
	h.do(http.MethodGet, "/api/requests/"+reader, nil, &saved)
	disabled := false
	saved.Options.CookieJar = &disabled
	if code := h.do(http.MethodPut, "/api/requests/"+reader, saved, nil); code != http.StatusOK {
		t.Fatalf("PUT requisição = %d", code)
	}
	received = "nada"
	h.do(http.MethodPost, "/api/requests/"+reader+"/run", nil, &resp)
	if received != "" {
		t.Errorf("com o jar desligado na requisição, nada deveria ir: %q", received)
	}

	if code := h.do(http.MethodDelete, "/api/collections/"+col+"/cookies", nil, nil); code != http.StatusNoContent {
		t.Fatalf("limpar jar = %d", code)
	}
	var stored []execution.JarCookie
	h.do(http.MethodGet, "/api/collections/"+col+"/cookies", nil, &stored)
	if len(stored) != 0 {
		t.Errorf("o jar deveria estar vazio: %+v", stored)
	}
}

// Um fluxo de eventos (SSE) executado com stream é repassado ao vivo, evento a
// evento, nos blocos start, event e end; o resumo do fim traz a contagem sem
// repetir os eventos, e o fluxo entra no histórico.
func TestRunRelaysSSEStreamLive(t *testing.T) {
	// O servidor de origem segura o segundo evento até o teste ter lido o
	// primeiro: se o relay guardasse tudo para o fim, o teste travaria aqui.
	release := make(chan struct{})
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		rc := http.NewResponseController(w)
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprint(w, "event: tick\ndata: 0\n\n")
		_ = rc.Flush()
		<-release
		for i := 1; i < 3; i++ {
			_, _ = fmt.Fprintf(w, "event: tick\ndata: %d\n\n", i)
			_ = rc.Flush()
		}
	}))
	defer origin.Close()

	h := newHarness(t)
	body, err := json.Marshal(map[string]any{
		"request": map[string]any{"name": "fluxo", "method": "GET", "url": origin.URL},
		"stream":  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := h.srv.Client().Post(h.srv.URL+"/api/run", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()

	if ct := res.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content-type = %q, quer text/event-stream", ct)
	}

	// O relato tem três tipos de evento próprios: start, event e end.
	reader := bufio.NewReader(res.Body)
	name, data := readSSEBlock(t, reader)
	if name != "start" {
		t.Fatalf("primeiro bloco = %q", name)
	}
	var start execution.Response
	if err := json.Unmarshal([]byte(data), &start); err != nil {
		t.Fatal(err)
	}
	if !start.Stream || start.Status != http.StatusOK {
		t.Errorf("start = %+v", start)
	}

	name, data = readSSEBlock(t, reader)
	var event execution.SSEEvent
	if name != "event" {
		t.Fatalf("segundo bloco = %q", name)
	}
	if err := json.Unmarshal([]byte(data), &event); err != nil {
		t.Fatal(err)
	}
	if event.Event != "tick" || event.Data != "0" || event.Index != 1 {
		t.Errorf("primeiro evento = %+v", event)
	}

	// Só agora o resto do fluxo é liberado — a prova de que o primeiro evento
	// chegou antes de a origem terminar.
	close(release)

	var end execution.Response
	for {
		name, data = readSSEBlock(t, reader)
		if name == "end" {
			break
		}
		if name != "event" {
			t.Fatalf("bloco inesperado = %q", name)
		}
	}
	if err := json.Unmarshal([]byte(data), &end); err != nil {
		t.Fatal(err)
	}
	if end.EventCount != 3 {
		t.Errorf("total de eventos no fim = %d, quer 3", end.EventCount)
	}
	// Os eventos já foram entregues um a um; repeti-los no fim seria dobrar o
	// tamanho de um fluxo longo à toa.
	if len(end.Events) != 0 {
		t.Errorf("o resumo não deveria repetir os eventos: %+v", end.Events)
	}

	// E o fluxo entra no histórico como qualquer execução.
	var hist []*execution.HistoryEntry
	h.do(http.MethodGet, "/api/history", nil, &hist)
	if len(hist) != 1 || hist[0].Response == nil || hist[0].Response.EventCount != 3 {
		t.Errorf("histórico do fluxo = %+v", hist)
	}
}

// Quem não pede o fluxo recebe a resposta de um SSE inteira, num JSON, como a
// rota sempre devolveu.
func TestWithoutStreamSSEReturnsJSON(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: um\n\n")
	}))
	defer origin.Close()

	// Quem não avisa que sabe consumir fluxo recebe o corpo inteiro num JSON,
	// como a rota sempre devolveu.
	h := newHarness(t)
	var resp execution.Response
	h.do(http.MethodPost, "/api/run", map[string]any{
		"request": map[string]any{"name": "x", "method": "GET", "url": origin.URL},
	}, &resp)
	if resp.Stream || resp.Body != "data: um\n\n" {
		t.Errorf("resposta = %+v", resp)
	}
}

// readSSEBlock lê um evento inteiro do fluxo, com prazo: um relay que não
// empurra o que recebe deixaria o teste esperando para sempre.
func readSSEBlock(t *testing.T, r *bufio.Reader) (name, data string) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				t.Errorf("ler fluxo: %v", err)
				return
			}
			line = strings.TrimRight(line, "\n")
			field, value, _ := strings.Cut(line, ": ")
			switch field {
			case "event":
				name = value
			case "data":
				data = value
			case "":
				return // linha em branco: fim do bloco
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("o fluxo não chegou a tempo")
	}
	return name, data
}

// uploadArquivo sobe um arquivo pela rota real e devolve o id.
func (h *harness) uploadArquivo(name, contentType, content string) string {
	h.t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename=%q`, name))
	if contentType != "" {
		header.Set("Content-Type", contentType)
	}
	part, err := w.CreatePart(header)
	if err != nil {
		h.t.Fatal(err)
	}
	if _, err := part.Write([]byte(content)); err != nil {
		h.t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		h.t.Fatal(err)
	}

	req, err := http.NewRequest(http.MethodPost, h.srv.URL+"/api/files", &buf)
	if err != nil {
		h.t.Fatal(err)
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	if h.token != "" {
		req.Header.Set(middleware.TokenHeader, h.token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(res.Body)
		h.t.Fatalf("POST /api/files = %d: %s", res.StatusCode, body)
	}
	var out environment.UploadedFile
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		h.t.Fatal(err)
	}
	return out.ID
}

// O corpo binário manda o arquivo enviado antes, byte a byte, com o
// Content-Type dele.
func TestBinaryBodySendsFile(t *testing.T) {
	var received []byte
	var contentType string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received, _ = io.ReadAll(r.Body)
		contentType = r.Header.Get("Content-Type")
	}))
	defer target.Close()

	h := newHarness(t)
	id := h.uploadArquivo("dados.bin", "application/pdf", "%PDF-1.4")

	var resp execution.Response
	h.do(http.MethodPost, "/api/run", map[string]any{
		"request": map[string]any{
			"name": "envio", "method": "POST", "url": target.URL,
			"body": map[string]any{"mode": "binary", "fileId": id},
		},
	}, &resp)

	if string(received) != "%PDF-1.4" {
		t.Errorf("corpo recebido = %q", received)
	}
	if contentType != "application/pdf" {
		t.Errorf("Content-Type = %q, quer application/pdf", contentType)
	}
}

// O corpo multipart manda o campo de texto e o campo de arquivo, com o nome e o
// conteúdo do arquivo.
func TestMultipartSendsFileField(t *testing.T) {
	var filename, content, text string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("servidor não conseguiu ler o multipart: %v", err)
			return
		}
		text = r.FormValue("nome")
		f, hdr, err := r.FormFile("anexo")
		if err != nil {
			t.Errorf("campo de arquivo ausente: %v", err)
			return
		}
		defer f.Close()
		filename = hdr.Filename
		b, _ := io.ReadAll(f)
		content = string(b)
	}))
	defer target.Close()

	h := newHarness(t)
	id := h.uploadArquivo("foto.png", "image/png", "PNG!")

	var resp execution.Response
	h.do(http.MethodPost, "/api/run", map[string]any{
		"request": map[string]any{
			"name": "envio", "method": "POST", "url": target.URL,
			"body": map[string]any{"mode": "multipart", "fields": []map[string]any{
				{"key": "nome", "value": "ana", "enabled": true},
				{"key": "anexo", "type": "file", "fileId": id, "enabled": true},
			}},
		},
	}, &resp)

	if text != "ana" {
		t.Errorf("campo de texto = %q", text)
	}
	if filename != "foto.png" || content != "PNG!" {
		t.Errorf("arquivo recebido: nome %q conteúdo %q", filename, content)
	}
}

// Execute uma requisição cujo corpo aponta para um arquivo que não existe
// responde 404.
func TestRunWithMissingFile(t *testing.T) {
	h := newHarness(t)
	code := h.do(http.MethodPost, "/api/run", map[string]any{
		"request": map[string]any{
			"name": "envio", "method": "POST", "url": "http://localhost:1",
			"body": map[string]any{"mode": "binary", "fileId": "0123456789abcdef0123456789abcdef"},
		},
	}, nil)
	if code != http.StatusNotFound {
		t.Errorf("arquivo inexistente = %d, quer 404", code)
	}
}

// A bancada guarda as abas abertas, com o rascunho de cada uma: nova, vem vazia
// e com lista; gravada, volta com a edição pendente; e gravar substitui por
// inteiro.
func TestWorkspaceStoresOpenTabs(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	req := h.mustCreate("/api/collections/"+col+"/requests",
		map[string]any{"name": "listar", "method": "GET", "url": "https://exemplo.com"})

	// Sem nada gravado, a bancada vem vazia — e com lista, não nula.
	var ws workspace.Workspace
	h.do(http.MethodGet, "/api/workspace", nil, &ws)
	if ws.Tabs == nil || len(ws.Tabs) != 0 {
		t.Errorf("bancada nova deveria vir vazia: %+v", ws.Tabs)
	}

	// Uma aba salva e um rascunho com edição pendente.
	h.do(http.MethodPut, "/api/workspace", map[string]any{
		"tabs": []map[string]any{
			{"id": req, "draft": map[string]any{"id": req, "name": "listar", "method": "GET",
				"url": "https://exemplo.com/editada"}},
			{"id": "draft:2", "draft": map[string]any{"id": "draft:2", "name": "nova", "method": "POST"}},
		},
		"activeTabId": "draft:2",
	}, nil)

	h.do(http.MethodGet, "/api/workspace", nil, &ws)
	if len(ws.Tabs) != 2 || ws.ActiveTabID != "draft:2" {
		t.Fatalf("bancada não persistiu: %+v", ws)
	}
	// A edição pendente é justamente o que não pode se perder.
	if ws.Tabs[0].Draft.URL != "https://exemplo.com/editada" {
		t.Errorf("o rascunho deveria ter voltado editado: %+v", ws.Tabs[0].Draft)
	}
	if ws.Tabs[1].Draft.Name != "nova" {
		t.Errorf("o rascunho não salvo deveria ter voltado: %+v", ws.Tabs[1].Draft)
	}

	// Gravar substitui por inteiro: uma aba fechada não volta.
	h.do(http.MethodPut, "/api/workspace", map[string]any{
		"tabs":        []map[string]any{{"id": req, "draft": map[string]any{"id": req, "name": "listar"}}},
		"activeTabId": req,
	}, nil)
	h.do(http.MethodGet, "/api/workspace", nil, &ws)
	if len(ws.Tabs) != 1 || ws.Tabs[0].ID != req {
		t.Errorf("a aba fechada não deveria ressuscitar: %+v", ws.Tabs)
	}
}

// Os mocks são da coleção: a listagem é por coleção, a criação normaliza o
// método e preenche os padrões, só os ligados viram rota do servidor de mock, e
// apagar a coleção os leva junto.
func TestMocksBelongToCollectionAndBecomeRoutes(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Pedidos"})
	other := h.mustCreate("/api/collections", map[string]any{"name": "Outra"})

	h.mustCreate("/api/collections/"+col+"/mocks", map[string]any{
		"name": "listar", "method": "get", "path": "/pedidos", "status": 200, "body": "[]"})
	h.mustCreate("/api/collections/"+col+"/mocks", map[string]any{
		"name": "achado", "method": "GET", "path": "/pedidos/{{id}}", "status": 200})
	disabled := h.mustCreate("/api/collections/"+col+"/mocks", map[string]any{
		"name": "fora", "method": "GET", "path": "/fora", "enabled": false})
	h.mustCreate("/api/collections/"+other+"/mocks", map[string]any{
		"name": "de outra", "method": "GET", "path": "/x"})

	// A listagem é por coleção.
	var fromCol []dommock.Mock
	h.do(http.MethodGet, "/api/collections/"+col+"/mocks", nil, &fromCol)
	if len(fromCol) != 3 {
		t.Fatalf("a coleção deveria ver só os seus 3 mocks: %d", len(fromCol))
	}
	// Método normalizado e padrões preenchidos na criação.
	if fromCol[0].Method != "GET" || fromCol[0].ContentType != "application/json" {
		t.Errorf("padrões do mock: %+v", fromCol[0])
	}

	var payload struct {
		Routes []struct {
			Method string   `json:"method"`
			Path   string   `json:"path"`
			Names  []string `json:"names"`
		} `json:"routes"`
	}
	h.do(http.MethodGet, "/api/collections/"+col+"/mock", nil, &payload)
	if len(payload.Routes) != 2 {
		t.Fatalf("só os mocks ligados viram rota: %+v", payload.Routes)
	}
	if payload.Routes[0].Path != "/pedidos" || payload.Routes[0].Method != "GET" {
		t.Errorf("rota = %+v", payload.Routes[0])
	}

	// Ligar o que estava desligado acrescenta a rota, sem tocar em nada mais.
	var m dommock.Mock
	h.do(http.MethodGet, "/api/mocks/"+disabled, nil, &m)
	m.Enabled = true
	h.do(http.MethodPut, "/api/mocks/"+disabled, m, nil)
	h.do(http.MethodGet, "/api/collections/"+col+"/mock", nil, &payload)
	if len(payload.Routes) != 3 {
		t.Errorf("ligar o mock deveria acrescentar a rota: %+v", payload.Routes)
	}

	// Remover a coleção leva os mocks dela junto.
	if code := h.do(http.MethodDelete, "/api/collections/"+col, nil, nil); code != http.StatusNoContent {
		t.Fatalf("remover coleção = %d", code)
	}
	if code := h.do(http.MethodGet, "/api/mocks/"+disabled, nil, nil); code != http.StatusNotFound {
		t.Errorf("o mock deveria ter caído com a coleção, veio %d", code)
	}
}

func TestMockRejectsEmptyAndDuplicateNameInCollection(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Pedidos"})
	other := h.mustCreate("/api/collections", map[string]any{"name": "Outra"})
	route := "/api/collections/" + col + "/mocks"

	if code := h.do(http.MethodPost, route, map[string]any{"name": "   ", "path": "/a"}, nil); code != http.StatusBadRequest {
		t.Errorf("nome vazio no POST = %d, quer 400", code)
	}

	first := h.mustCreate(route, map[string]any{"name": "listar", "path": "/pedidos"})
	h.mustCreate(route, map[string]any{"name": "detalhe", "path": "/pedidos/{{id}}"})

	if code := h.do(http.MethodPost, route, map[string]any{"name": " listar ", "path": "/outro"}, nil); code != http.StatusConflict {
		t.Errorf("nome duplicado no POST = %d, quer 409", code)
	}
	if code := h.do(http.MethodPut, "/api/mocks/"+first, map[string]any{"name": "detalhe"}, nil); code != http.StatusConflict {
		t.Errorf("nome duplicado no PUT = %d, quer 409", code)
	}
	if code := h.do(http.MethodPut, "/api/mocks/"+first, map[string]any{"name": "   "}, nil); code != http.StatusBadRequest {
		t.Errorf("nome vazio no PUT = %d, quer 400", code)
	}
	// Mesmo nome em outra coleção continua permitido.
	if code := h.do(http.MethodPost, "/api/collections/"+other+"/mocks", map[string]any{"name": "listar", "path": "/x"}, nil); code != http.StatusCreated {
		t.Errorf("mesmo nome em outra coleção = %d, quer 201", code)
	}
}

// O mock gravado é saneado — o status e o atraso fora de faixa voltam ao
// padrão, os headers nunca são nulos —, e o PUT não o muda de coleção.
func TestMockIsSanitized(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "X"})
	id := h.mustCreate("/api/collections/"+col+"/mocks", map[string]any{
		"name": "fora de faixa", "path": "/x", "status": 999, "delayMs": -5})

	var m dommock.Mock
	h.do(http.MethodGet, "/api/mocks/"+id, nil, &m)
	if m.Status != 200 || m.DelayMS != 0 {
		t.Errorf("valores fora de faixa deveriam ter sido saneados: %+v", m)
	}
	if m.Headers == nil {
		t.Error("headers deveria vir lista vazia, não nula")
	}

	// O PUT não move o mock de coleção.
	other := h.mustCreate("/api/collections", map[string]any{"name": "Y"})
	m.CollectionID = other
	h.do(http.MethodPut, "/api/mocks/"+id, m, &m)
	if m.CollectionID != col {
		t.Errorf("o mock não deveria mudar de coleção: %q", m.CollectionID)
	}
}

// A exportação leva os mocks da coleção, e a importação os recria dentro da
// coleção nova.
func TestExportIncludesMocks(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "API"})
	h.mustCreate("/api/collections/"+col+"/mocks", map[string]any{
		"name": "listar", "method": "GET", "path": "/pedidos", "status": 200, "body": "[]"})

	var doc portable.Collection
	h.do(http.MethodGet, "/api/collections/"+col+"/export", nil, &doc)
	if len(doc.Mocks) != 1 || doc.Mocks[0].Path != "/pedidos" {
		t.Fatalf("a exportação deveria levar os mocks: %+v", doc.Mocks)
	}

	var res dto.ImportResult
	if code := h.do(http.MethodPost, "/api/collections/import", doc, &res); code != http.StatusCreated {
		t.Fatalf("importar = %d", code)
	}
	var mocks []dommock.Mock
	h.do(http.MethodGet, "/api/collections/"+res.Collection.ID+"/mocks", nil, &mocks)
	if len(mocks) != 1 || mocks[0].Name != "listar" || mocks[0].Body != "[]" {
		t.Errorf("mocks não voltaram na importação: %+v", mocks)
	}
	if mocks[0].CollectionID != res.Collection.ID {
		t.Errorf("mock importado ficou fora da coleção: %q", mocks[0].CollectionID)
	}
}

// Com saveHistory falso a execução não entra no histórico.
func TestSaveHistoryFalseDoesNotRecord(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer target.Close()

	h := newHarness(t)
	var resp execution.Response
	h.do(http.MethodPost, "/api/run", map[string]any{
		"request":     map[string]any{"name": "x", "method": "GET", "url": target.URL},
		"saveHistory": false,
	}, &resp)

	var hist []*execution.HistoryEntry
	h.do(http.MethodGet, "/api/history", nil, &hist)
	if len(hist) != 0 {
		t.Errorf("histórico deveria continuar vazio, veio %d", len(hist))
	}
}

// Exportar e importar de volta preserva a árvore — as pastas aninhadas e as
// requisições no lugar — e as variáveis da coleção; a resposta diz a origem e
// conta as pastas e as requisições.
func TestExportAndImportPreservesTree(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{
		"name":      "Origem",
		"variables": []map[string]any{{"key": "host", "value": "http://x", "enabled": true}},
	})
	folder := h.mustCreate("/api/collections/"+col+"/folders", map[string]any{"name": "v1"})
	sub := h.mustCreate("/api/collections/"+col+"/folders", map[string]any{"name": "users", "parentId": folder})
	h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "criar", "method": "POST", "url": "{{host}}/users", "folderId": sub,
		"body": map[string]any{"mode": "raw", "rawType": "json", "raw": `{"a":1}`},
	})
	h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "ping", "url": "{{host}}/ping"})

	var doc map[string]any
	if code := h.do(http.MethodGet, "/api/collections/"+col+"/export", nil, &doc); code != http.StatusOK {
		t.Fatalf("exportar = %d", code)
	}
	if doc["format"] != portable.Format {
		t.Errorf("formato = %v", doc["format"])
	}
	doc["name"] = "Importada"

	var imported dto.ImportResult
	if code := h.do(http.MethodPost, "/api/collections/import", doc, &imported); code != http.StatusCreated {
		t.Fatalf("importar = %d", code)
	}
	if imported.Source != "resqui" {
		t.Errorf("origem = %q, quer resqui", imported.Source)
	}
	if imported.Folders != 2 || imported.Requests != 2 {
		t.Errorf("contagem = %d pastas / %d requisições, quer 2 e 2", imported.Folders, imported.Requests)
	}
	newID := imported.Collection.ID

	var tree []*collection.TreeNode
	h.do(http.MethodGet, "/api/collections/"+newID+"/tree", nil, &tree)
	if len(tree) != 2 {
		t.Fatalf("raiz deveria ter 2 nós, veio %d", len(tree))
	}
	if tree[0].Name != "v1" || len(tree[0].Children) != 1 {
		t.Fatalf("pasta v1 não veio íntegra: %+v", tree[0])
	}
	usersFolder := tree[0].Children[0]
	if usersFolder.Name != "users" || len(usersFolder.Children) != 1 {
		t.Fatalf("subpasta users não veio íntegra: %+v", usersFolder)
	}
	createReq := usersFolder.Children[0]
	if createReq.Name != "criar" || createReq.Method != "POST" {
		t.Errorf("requisição aninhada incorreta: %+v", createReq)
	}

	var importedCol collection.Collection
	h.do(http.MethodGet, "/api/collections/"+newID, nil, &importedCol)
	if len(importedCol.Variables) != 1 || importedCol.Variables[0].Key != "host" {
		t.Errorf("variáveis não vieram na importação: %+v", importedCol.Variables)
	}
}

// TestExportPreservesInterleavedOrder fixa que o arquivo sai na ordem da tela:
// requisição, pasta, requisição — que é o que uma coleção do Postman produz —
// não pode virar pasta antes de tudo depois de exportar e importar de novo.
func TestExportPreservesInterleavedOrder(t *testing.T) {
	h := newHarness(t)
	var res dto.ImportResult
	if code := h.do(http.MethodPost, "/api/collections/import", map[string]any{
		"format": portable.Format,
		"name":   "Intercalada",
		"items": []map[string]any{
			{"type": "request", "name": "1-req", "url": "http://x/1"},
			{"type": "folder", "name": "2-pasta", "children": []map[string]any{
				{"type": "request", "name": "2a-req", "url": "http://x/2a"},
				{"type": "folder", "name": "2b-pasta"},
				{"type": "request", "name": "2c-req", "url": "http://x/2c"},
			}},
			{"type": "request", "name": "3-req", "url": "http://x/3"},
		},
	}, &res); code != http.StatusCreated {
		t.Fatalf("importar = %d", code)
	}

	var doc portable.Collection
	if code := h.do(http.MethodGet, "/api/collections/"+res.Collection.ID+"/export", nil, &doc); code != http.StatusOK {
		t.Fatalf("exportar = %d", code)
	}
	names := func(nodes []portable.Node) []string {
		out := []string{}
		for _, n := range nodes {
			out = append(out, n.Name)
		}
		return out
	}
	if got := strings.Join(names(doc.Items), ","); got != "1-req,2-pasta,3-req" {
		t.Errorf("raiz exportada = %s", got)
	}
	if len(doc.Items) == 3 {
		if got := strings.Join(names(doc.Items[1].Children), ","); got != "2a-req,2b-pasta,2c-req" {
			t.Errorf("pasta exportada = %s", got)
		}
	}
}

// Uma importação que falha não deixa a coleção criada pela metade.
func TestInvalidImportLeavesNoOrphanCollection(t *testing.T) {
	h := newHarness(t)
	code := h.do(http.MethodPost, "/api/collections/import", map[string]any{
		"format": portable.Format,
		"name":   "Quebrada",
		"items":  []map[string]any{{"type": "coisa-estranha", "name": "x"}},
	}, nil)
	if code < 400 {
		t.Fatalf("importação inválida deveria falhar, veio %d", code)
	}

	var cols []*collection.Collection
	h.do(http.MethodGet, "/api/collections", nil, &cols)
	if len(cols) != 0 {
		t.Errorf("nenhuma coleção deveria restar, veio %d", len(cols))
	}
}

// TestImportPostmanCollection exercita o caminho completo: arquivo do Postman
// na entrada, árvore navegável e requisição executável na saída.
func TestImportPostmanCollection(t *testing.T) {
	raw, err := os.ReadFile("../../../outbound/format/postman/testdata/exemplo.postman_collection.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}

	h := newHarness(t)
	var res dto.ImportResult
	if code := h.do(http.MethodPost, "/api/collections/import", doc, &res); code != http.StatusCreated {
		t.Fatalf("importar = %d", code)
	}

	if res.Source != "postman" {
		t.Errorf("origem = %q, quer postman", res.Source)
	}
	if res.Collection == nil || res.Collection.Name != "Loja API" {
		t.Fatalf("coleção criada = %+v", res.Collection)
	}
	if res.Folders != 3 || res.Requests != 8 {
		t.Errorf("contagem = %d pastas / %d requisições, quer 3 e 8", res.Folders, res.Requests)
	}
	if len(res.Warnings) == 0 {
		t.Error("esperava avisos sobre scripts e campos de arquivo")
	}

	// A auth e as variáveis da coleção vieram junto.
	var col collection.Collection
	h.do(http.MethodGet, "/api/collections/"+res.Collection.ID, nil, &col)
	if col.Auth.Type != collection.AuthBearer || col.Auth.Token != "{{token}}" {
		t.Errorf("auth da coleção = %+v", col.Auth)
	}
	if len(col.Variables) != 3 {
		t.Errorf("variáveis = %d, quer 3", len(col.Variables))
	}

	// A hierarquia sobreviveu à gravação, incluindo pasta dentro de pasta.
	var tree []*collection.TreeNode
	h.do(http.MethodGet, "/api/collections/"+res.Collection.ID+"/tree", nil, &tree)
	if len(tree) != 5 {
		t.Fatalf("raiz = %d nós, quer 5", len(tree))
	}
	if tree[0].Name != "Autenticação" || tree[0].Type != "folder" {
		t.Fatalf("primeiro nó = %+v", tree[0])
	}
	users := tree[1]
	if users.Name != "Usuários" || len(users.Children) != 2 {
		t.Fatalf("pasta Usuários = %+v", users)
	}
	v2 := users.Children[0]
	if v2.Name != "V2" || v2.Type != "folder" || len(v2.Children) != 2 {
		t.Fatalf("subpasta V2 = %+v", v2)
	}

	// Uma requisição importada é executável de fato.
	var target *collection.TreeNode
	for _, n := range v2.Children {
		if n.Name == "Buscar usuários" {
			target = n
		}
	}
	if target == nil {
		t.Fatal("requisição 'Buscar usuários' não encontrada na árvore")
	}

	var gotQuery, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery, gotAuth = r.URL.RawQuery, r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	var saved collection.Request
	h.do(http.MethodGet, "/api/requests/"+target.ID, nil, &saved)
	saved.URL = srv.URL + "/v2/users"

	var resp execution.Response
	if code := h.do(http.MethodPost, "/api/requests/"+target.ID+"/run",
		map[string]any{"request": saved}, &resp); code != http.StatusOK {
		t.Fatalf("executar = %d", code)
	}
	if resp.Error != "" {
		t.Fatalf("erro na execução: %s", resp.Error)
	}
	// Só o parâmetro habilitado vai, e sem duplicar o que estava no raw.
	if gotQuery != "limit=50" {
		t.Errorf("query enviada = %q, quer limit=50", gotQuery)
	}
	// O bearer da coleção foi herdado, com a variável da coleção resolvida.
	if gotAuth != "Bearer abc123" {
		t.Errorf("authorization = %q", gotAuth)
	}
}

// O arquivo que não tem forma de coleção é recusado com 400.
func TestImportUnrecognizedFile(t *testing.T) {
	h := newHarness(t)
	cases := []struct {
		name string
		body any
	}{
		{"json sem forma de coleção", map[string]any{"foo": "bar"}},
		{"objeto vazio", map[string]any{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if code := h.do(http.MethodPost, "/api/collections/import", c.body, nil); code != http.StatusBadRequest {
				t.Errorf("status = %d, quer 400", code)
			}
		})
	}
}

// TestRunNewlyCreatedDraftFromUI reproduz o corpo que a interface envia
// ao executar uma requisição que ainda não foi salva: o rascunho carrega os
// campos do modelo inteiro, com os timestamps do servidor ainda em branco.
func TestRunNewlyCreatedDraftFromUI(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer target.Close()

	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})

	draft := map[string]any{
		"id":           "draft:1",
		"collectionId": col,
		"folderId":     nil,
		"name":         "Nova requisição",
		"method":       "GET",
		"url":          target.URL,
		"headers":      []any{},
		"query":        []any{},
		"body":         map[string]any{"mode": "none"},
		"auth":         map[string]any{"type": "inherit"},
		"position":     0,
		"createdAt":    "",
		"updatedAt":    "",
	}

	var resp execution.Response
	if code := h.do(http.MethodPost, "/api/run", map[string]any{
		"request":      draft,
		"collectionId": col,
		"options":      map[string]any{"timeoutSeconds": 30, "followRedirects": true},
	}, &resp); code != http.StatusOK {
		t.Fatalf("executar rascunho = %d, quer 200", code)
	}
	if resp.Status != http.StatusOK || resp.Body != "ok" {
		t.Errorf("resposta = %d %q", resp.Status, resp.Body)
	}

	// O mesmo rascunho precisa poder ser salvo.
	var created collection.Request
	if code := h.do(http.MethodPost, "/api/collections/"+col+"/requests", draft, &created); code != http.StatusCreated {
		t.Fatalf("salvar rascunho = %d, quer 201", code)
	}
	if created.CreatedAt.IsZero() {
		t.Error("o servidor deveria ter carimbado createdAt ao salvar")
	}

	// E o objeto devolvido pelo servidor precisa ser aceito de volta,
	// que é o ciclo de toda edição seguinte.
	var updated collection.Request
	created.Name = "Renomeada"
	if code := h.do(http.MethodPut, "/api/requests/"+created.ID, created, &updated); code != http.StatusOK {
		t.Fatalf("reenviar o objeto do servidor = %d, quer 200", code)
	}
	if updated.Name != "Renomeada" {
		t.Errorf("nome = %q", updated.Name)
	}
}

// TestEntitiesAcceptBlankTimestamps cobre o mesmo ciclo nas demais rotas.
func TestEntitiesAcceptBlankTimestamps(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	folder := h.mustCreate("/api/collections/"+col+"/folders", map[string]any{"name": "f"})

	blank := map[string]any{"createdAt": "", "updatedAt": ""}
	cases := []struct {
		name string
		path string
		body map[string]any
	}{
		{"coleção", "/api/collections/" + col, map[string]any{"name": "Nova"}},
		{"pasta", "/api/folders/" + folder, map[string]any{"name": "Nova"}},
		{"ambiente", "", map[string]any{"name": "env"}}, // o id sai do próprio caso
	}
	for _, c := range cases {
		maps.Copy(c.body, blank)
		t.Run(c.name, func(t *testing.T) {
			path := c.path
			if path == "" {
				id := h.mustCreate("/api/collections/"+col+"/environments", map[string]any{"name": "env"})
				path = "/api/environments/" + id
			}
			if code := h.do(http.MethodPut, path, c.body, nil); code != http.StatusOK {
				t.Errorf("PUT %s = %d, quer 200", path, code)
			}
		})
	}
}

// Corpo acima do limite deve responder 413 explicando o teto, em vez de
// truncar o JSON e devolver erro de sintaxe ("unexpected EOF").
func TestOversizedBodyReturns413(t *testing.T) {
	h := newHarness(t)

	var failure map[string]string
	large := []byte(`{"name":"` + strings.Repeat("a", handler.MaxRequestBody) + `"}`)
	if status := h.doRaw(http.MethodPost, "/api/collections", large, &failure); status != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, quer 413", status)
	}
	if !strings.Contains(failure["error"], "5 MiB") {
		t.Errorf("a mensagem deveria dizer o limite: %q", failure["error"])
	}

	// Malformado continua sendo 400: o erro é outro, e a resposta também.
	if status := h.doRaw(http.MethodPost, "/api/collections", []byte(`{"name":`), &failure); status != http.StatusBadRequest {
		t.Errorf("JSON quebrado: status = %d, quer 400", status)
	}
}

// O envio de arquivo grande demais responde 413 pelos dois caminhos: o corpo
// que passa do teto da rota, e o arquivo que cabe no corpo mas passa do limite
// de um arquivo.
func TestOversizedUploadReturns413(t *testing.T) {
	h := newHarness(t)

	// O conteúdo sozinho já ocupa o teto do corpo, e o envelope passa dele por
	// pouco. É de propósito: com uma sobra grande o servidor responderia e
	// fecharia a conexão com o cliente ainda escrevendo, e o teste passaria a
	// depender de quem chega primeiro, a resposta ou o erro de escrita.
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, err := w.CreateFormFile("file", "enorme.bin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(make([]byte, handler.MaxUploadBody)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	res, err := http.Post(h.srv.URL+"/api/files", w.FormDataContentType(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, quer 413", res.StatusCode)
	}

	// Logo acima do limite do arquivo, mas dentro do teto do corpo: quem
	// recusa é a gravação, com a mesma resposta.
	var failure map[string]string
	buf.Reset()
	w = multipart.NewWriter(&buf)
	part, _ = w.CreateFormFile("file", "quase.bin")
	_, _ = part.Write(make([]byte, shared.MaxFileBytes+1))
	_ = w.Close()
	res2, err := http.Post(h.srv.URL+"/api/files", w.FormDataContentType(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res2.Body.Close() }()
	_ = json.NewDecoder(res2.Body).Decode(&failure)
	if res2.StatusCode != http.StatusRequestEntityTooLarge {
		t.Errorf("status = %d (%s), quer 413", res2.StatusCode, failure["error"])
	}
}
