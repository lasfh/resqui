package server

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/middleware"
	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
)

// Apoio dos testes de ponta a ponta (e2e_*_test.go): a API de verdade, com
// banco num diretório temporário, token, log capturado; e os servidores do
// outro lado da rede — um alvo que guarda byte a byte o que recebeu, um
// servidor que desafia com Digest de verdade e um provedor de OAuth 2.0.

// Segredos plantados na coleção de ponta a ponta; nenhum pode aparecer no log.
const (
	e2eAPIToken         = "token-da-api-e2e-5f5f"
	e2eTokenOAuth       = "tok-oauth-e2e-777abc"
	e2eSegredoCliente   = "segredo-cliente-e2e-31"
	e2eTokenColecao     = "tok-colecao-e2e-123"
	e2eChaveAPI         = "chave-api-e2e-999"
	e2eSenhaBasic       = "s3nh@-e2e"
	e2eSenhaDigest      = "dig-senha-e2e"
	e2eCollectionSecret = "segredo-colecao-e2e"
	e2eColecaoPostman   = "testdata/e2e_postman_collection.json"
	e2eAmbientePostman  = `{
	  "name": "e2e",
	  "_postman_variable_scope": "environment",
	  "values": [
	    {"key": "escopo", "value": "ambiente", "enabled": true},
	    {"key": "soAmbiente", "value": "a", "enabled": true},
	    {"key": "numero", "value": "7", "enabled": true},
	    {"key": "usuario", "value": "ana", "enabled": true},
	    {"key": "chaveApi", "value": "` + e2eChaveAPI + `", "enabled": true, "type": "secret"}
	  ]
	}`
)

// e2eSegredos são os valores que nunca podem ir para o log.
var e2eSegredos = []string{
	e2eAPIToken, e2eTokenOAuth, e2eSegredoCliente, e2eTokenColecao, e2eChaveAPI,
	e2eSenhaBasic, e2eSenhaDigest, e2eCollectionSecret,
}

// e2eRequest é um pedido como chegou ao alvo.
type e2eRequest struct {
	Method   string              `json:"method"`
	Path     string              `json:"path"`
	RawQuery string              `json:"rawQuery"`
	Query    map[string][]string `json:"query"`
	Headers  map[string][]string `json:"headers"`
	Body     string              `json:"body"`
}

// e2eTarget é o servidor de destino: ecoa em JSON o que recebeu e guarda cada
// pedido. /aux é o que o pm.sendRequest busca; /login manda um cookie; /lento
// segura a resposta até quem pediu desistir.
type e2eTarget struct {
	*httptest.Server
	mu       sync.Mutex
	pedidos  []e2eRequest
	chegadas atomic.Int64
	// lentos conta os pedidos a /lento ainda abertos: quem desistiu de
	// esperar tem de fechar a conexão, e o contador volta a zero.
	lentos atomic.Int64
}

// newE2ETarget sobe o servidor de destino, que guarda cada pedido que chega e
// ecoa o que recebeu.
func newE2ETarget(t *testing.T) *e2eTarget {
	t.Helper()
	a := &e2eTarget{}
	a.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.chegadas.Add(1)
		body, _ := io.ReadAll(io.LimitReader(r.Body, 8<<20))
		p := e2eRequest{
			Method: r.Method, Path: r.URL.EscapedPath(), RawQuery: r.URL.RawQuery,
			Query: r.URL.Query(), Headers: r.Header.Clone(), Body: string(body),
		}
		a.mu.Lock()
		a.pedidos = append(a.pedidos, p)
		a.mu.Unlock()
		switch r.URL.Path {
		case "/aux":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"valor":"valor-aux"}`)
			return
		case "/login":
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "abc123", Path: "/"})
		case "/lento":
			a.lentos.Add(1)
			defer a.lentos.Add(-1)
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(p)
	}))
	t.Cleanup(a.Close)
	return a
}

// ultimo devolve o último pedido cujo caminho é path.
func (a *e2eTarget) ultimo(t *testing.T, path string) e2eRequest {
	t.Helper()
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, v := range slices.Backward(a.pedidos) {
		if v.Path == path {
			return v
		}
	}
	t.Fatalf("o alvo nunca recebeu %s", path)
	return e2eRequest{}
}

// O alvo devolve o pedido MAIS RECENTE de um caminho, e não o primeiro: é o
// que os testes de ponta a ponta leem depois de enviar de novo a mesma
// requisição. O pedido a outro caminho, no meio ou depois, não atrapalha.
func TestE2ETargetUltimoReturnsMostRecent(t *testing.T) {
	a := newE2ETarget(t)
	for _, path := range []string{"/x?n=1", "/outro?n=2", "/x?n=3", "/outro?n=4"} {
		resp, err := a.Client().Get(a.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
	}
	if p := a.ultimo(t, "/x"); p.RawQuery != "n=3" {
		t.Errorf("ultimo(/x) trouxe o pedido %q, quer o mais recente (n=3)", p.RawQuery)
	}
	if p := a.ultimo(t, "/outro"); p.RawQuery != "n=4" {
		t.Errorf("ultimo(/outro) trouxe o pedido %q, quer o mais recente (n=4)", p.RawQuery)
	}
	if x, other := a.quantos("/x"), a.quantos("/outro"); x != 2 || other != 2 {
		t.Errorf("o alvo guardou %d pedido(s) a /x e %d a /outro, quer 2 e 2", x, other)
	}
}

func (a *e2eTarget) quantos(path string) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := 0
	for _, p := range a.pedidos {
		if p.Path == path {
			n++
		}
	}
	return n
}

// digestE2E desafia com HTTP Digest (RFC 7616, MD5 com qop=auth) e confere a
// resposta de verdade: só passa quem calculou o hash com a senha certa.
type digestE2E struct {
	*httptest.Server
	aceitos, desafios atomic.Int64
}

// newE2EDigestServer sobe o servidor que desafia com Digest e só aceita a resposta
// calculada com o usuário e a senha dados.
func newE2EDigestServer(t *testing.T, user, password string) *digestE2E {
	t.Helper()
	const realm, nonce, opaque = "e2e@resqui", "nonce-e2e-0001", "opaco-e2e"
	d := &digestE2E{}
	md5hex := func(s string) string {
		sum := md5.Sum([]byte(s))
		return hex.EncodeToString(sum[:])
	}
	d.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hdr := r.Header.Get("Authorization")
		if !strings.HasPrefix(hdr, "Digest ") {
			d.desafios.Add(1)
			w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Digest realm="%s", qop="auth", nonce="%s", opaque="%s", algorithm=MD5`, realm, nonce, opaque))
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		p := digestParams(strings.TrimPrefix(hdr, "Digest "))
		ha1 := md5hex(user + ":" + realm + ":" + password)
		ha2 := md5hex(r.Method + ":" + p["uri"])
		want := md5hex(ha1 + ":" + nonce + ":" + p["nc"] + ":" + p["cnonce"] + ":" + p["qop"] + ":" + ha2)
		if p["username"] != user || p["realm"] != realm || p["nonce"] != nonce || p["response"] != want ||
			p["uri"] != r.URL.RequestURI() || p["opaque"] != opaque {
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, "digest recusado")
			return
		}
		d.aceitos.Add(1)
		_, _ = io.WriteString(w, "digest aceito")
	}))
	t.Cleanup(d.Close)
	return d
}

// digestParams lê `chave="valor", chave=valor` respeitando as aspas.
func digestParams(s string) map[string]string {
	out := map[string]string{}
	for s != "" {
		s = strings.TrimLeft(s, " ,")
		key, rest, ok := strings.Cut(s, "=")
		if !ok {
			break
		}
		var value string
		if strings.HasPrefix(rest, `"`) {
			end := strings.Index(rest[1:], `"`)
			if end < 0 {
				break
			}
			value, s = rest[1:1+end], rest[2+end:]
		} else {
			value, s, _ = strings.Cut(rest, ",")
		}
		out[strings.TrimSpace(key)] = strings.TrimSpace(value)
	}
	return out
}

// e2eProvider é o servidor de token do OAuth 2.0: só client_credentials, só
// com o segredo certo no corpo.
type e2eProvider struct {
	*httptest.Server
	pedidos atomic.Int64
}

// newE2EProvider sobe o servidor de token: entrega e2eTokenOAuth a quem manda
// client_credentials com o cliente e o segredo certos, e 401 a qualquer outro.
func newE2EProvider(t *testing.T) *e2eProvider {
	t.Helper()
	p := &e2eProvider{}
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.pedidos.Add(1)
		_ = r.ParseForm()
		w.Header().Set("Content-Type", "application/json")
		if r.Form.Get("grant_type") != "client_credentials" || r.Form.Get("client_id") != "cliente-e2e" ||
			r.Form.Get("client_secret") != e2eSegredoCliente {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":"invalid_client"}`)
			return
		}
		_, _ = io.WriteString(w, `{"access_token":"`+e2eTokenOAuth+`","token_type":"Bearer","expires_in":3600,"scope":"leitura"}`)
	}))
	t.Cleanup(p.Close)
	return p
}

// apiE2E é a API sob teste com o log capturado. O slog padrão também é
// desviado para o mesmo buffer durante o teste: a API só registra pelo logger
// que recebe, mas o que escapar dele — um pacote montado sem logger cai no
// padrão do processo — também tem de passar pela conferência dos segredos.
type apiE2E struct {
	*harness
	st       *sqlite.Repository
	servidor *Server
	log      *safeBuffer
}

// newE2EAPI sobe a API com token, sobre um banco novo, com o log em nível de
// depuração capturado — o do servidor e o padrão do processo.
func newE2EAPI(t *testing.T) *apiE2E {
	t.Helper()
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "e2e.db"))
	if err != nil {
		t.Fatalf("abrir store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	var log safeBuffer
	logger := slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	prev := slog.Default()
	slog.SetDefault(logger)
	t.Cleanup(func() { slog.SetDefault(prev) })
	srvInstance := New(Config{Token: e2eAPIToken}, Deps{Repository: st}, logger)
	srv := httptest.NewServer(srvInstance.Handler())
	t.Cleanup(srv.Close)
	return &apiE2E{harness: &harness{t: t, srv: srv, token: e2eAPIToken}, st: st, servidor: srvInstance, log: &log}
}

// chamar faz uma chamada autenticada com o corpo cru e devolve status, corpo
// e headers. extra acrescenta headers (o do cliente MCP, por exemplo).
func (a *apiE2E) chamar(method, path string, body []byte, extra map[string]string) (int, []byte, http.Header) {
	a.t.Helper()
	req, err := http.NewRequest(method, a.srv.URL+path, bytes.NewReader(body))
	if err != nil {
		a.t.Fatalf("montar %s %s: %v", method, path, err)
	}
	req.Header.Set(middleware.TokenHeader, a.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range extra {
		req.Header.Set(k, v)
	}
	resp, err := a.srv.Client().Do(req)
	if err != nil {
		a.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw, resp.Header
}

// pedirJSON faz a chamada com corpo JSON, exige o status e decodifica em out.
func (a *apiE2E) pedirJSON(method, path string, body any, want int, out any) []byte {
	a.t.Helper()
	var b []byte
	if body != nil {
		var err error
		if b, err = json.Marshal(body); err != nil {
			a.t.Fatalf("serializar: %v", err)
		}
	}
	status, raw, _ := a.chamar(method, path, b, nil)
	if status != want {
		a.t.Fatalf("%s %s = %d, quer %d: %s", method, path, status, want, raw)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			a.t.Fatalf("decodificar %s %s: %v (%s)", method, path, err, raw)
		}
	}
	return raw
}

// semSegredoNoLog confere que nenhum segredo plantado chegou ao log, em
// nenhuma das formas em que ele costuma reaparecer.
func (a *apiE2E) semSegredoNoLog(secrets ...string) {
	a.t.Helper()
	text := a.log.String()
	for _, s := range secrets {
		for _, form := range []string{s, url.QueryEscape(s)} {
			if strings.Contains(text, form) {
				a.t.Errorf("o log contém o segredo %q", form)
			}
		}
	}
}
