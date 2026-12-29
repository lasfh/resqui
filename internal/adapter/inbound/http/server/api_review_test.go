package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	hservico "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/service"
	hsincronizacao "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/sync"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/middleware"
	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/application/suiteengine"
	svctransferencia "github.com/lasfh/resqui/internal/application/transfer"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/shared"
	"github.com/lasfh/resqui/internal/domain/transfer"
)

// Testes da revisão adversarial da API.

type registeredRoute struct{ metodo, padrao string }

func (r registeredRoute) String() string { return r.metodo + " " + r.padrao }

var routePattern = regexp.MustCompile(`mux\.HandleFunc\("([A-Z]+) (/[^"]*)"`)

// packageRoutes lê os padrões registrados direto do código-fonte (este pacote
// e internal/adapter/inbound/http/routes) para incluir rotas novas automaticamente.
func packageRoutes(t *testing.T) []registeredRoute {
	t.Helper()
	var files []string
	for _, where := range []string{"*.go", filepath.Join("..", "routes", "*.go")} {
		found, err := filepath.Glob(where)
		if err != nil {
			t.Fatal(err)
		}
		// Um diretório que mudou de lugar não pode deixar o teste passar sem
		// as rotas dele.
		if len(found) == 0 {
			t.Fatalf("nenhum arquivo em %s: a leitura das rotas quebrou", where)
		}
		files = append(files, found...)
	}
	seen := map[registeredRoute]bool{}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range routePattern.FindAllStringSubmatch(string(src), -1) {
			seen[registeredRoute{m[1], m[2]}] = true
		}
	}
	routes := make([]registeredRoute, 0, len(seen))
	for r := range seen {
		routes = append(routes, r)
	}
	slices.SortFunc(routes, func(a, b registeredRoute) int { return strings.Compare(a.String(), b.String()) })
	// Conferência do próprio teste: se a expressão deixar de casar, ele não
	// pode passar sem testar nada.
	if len(routes) < 70 {
		t.Fatalf("só %d rotas encontradas no código; a leitura dos padrões quebrou", len(routes))
	}
	return routes
}

// materializeRoute troca os curingas do padrão por ids que existem: {id} pelo da
// entidade do segmento anterior, {eid} pelo exemplo, {state} por um qualquer.
func materializeRoute(pattern string, ids map[string]string) string {
	parts := strings.Split(pattern, "/")
	for i, p := range parts {
		switch p {
		case "{id}":
			if id, ok := ids[parts[i-1]]; ok {
				parts[i] = id
			} else {
				parts[i] = "x"
			}
		case "{eid}":
			parts[i] = ids["examples"]
		case "{state}":
			parts[i] = "state-que-nao-existe"
		}
	}
	return strings.Join(parts, "/")
}

// rotasSemCorpo são as rotas que não leem o corpo — nada a limitar nelas.
// Ficam fora do teste de tamanho também porque executá-las apagaria o que as
// outras usam.
var rotasSemCorpo = map[string]bool{
	"POST /api/collections/{id}/trust":            true,
	"POST /api/requests/{id}/examples/{eid}/mock": true,
	"DELETE /api/collections/{id}":                true,
	"DELETE /api/collections/{id}/cookies":        true,
	"DELETE /api/collections/{id}/mock/events":    true,
	"DELETE /api/environments/{id}":               true,
	"DELETE /api/flows/{id}":                      true,
	"DELETE /api/folders/{id}":                    true,
	"DELETE /api/history":                         true,
	"DELETE /api/mocks/{id}":                      true,
	"DELETE /api/requests/{id}":                   true,
	"DELETE /api/requests/{id}/examples/{eid}":    true,
	"POST /api/requests/{id}/duplicate":           true,
	"POST /api/files":                             true, // multipart com teto próprio (TestEnvioGrandeDemaisResponde413)
	"GET /api/ws":                                 true,
	"GET /auth/callback":                          true,
	"GET /oauth2/callback":                        true,
	"GET /api/health":                             true,
	"DELETE /api/auth/session":                    true,
	"POST /api/auth/code":                         true,
	"POST /api/ws/ticket":                         true,
	"DELETE /api/collections/{id}/source":         true,
	// Configuração da AI e estado do mock com código (routes/ai.go, routes/mock.go).
	"POST /api/ai/test":                           true,
	"DELETE /api/ai/key":                          true,
	"POST /api/collections/{id}/mock/state/reset": true,
	// Serviços em contêiner (routes/service.go): ações não têm corpo; criar/gravar têm teto próprio.
	"DELETE /api/services/{id}":           true,
	"POST /api/services/{id}/approve":     true,
	"POST /api/services/{id}/start":       true,
	"POST /api/services/{id}/stop":        true,
	"POST /api/services/{id}/restart":     true,
	"POST /api/services/{id}/pull/cancel": true,
	// Histórico do chat de AI (routes/ai.go): apagar não tem corpo.
	"DELETE /api/services/{id}/ai-chat": true,
	"DELETE /api/mocks/{id}/ai-chat":    true,
	// Configuração do MCP nos aplicativos de AI (routes/mcpsetup.go):
	// remover a entrada não lê corpo (POST lê corpo opcional com MaxRequestBody).
	"DELETE /api/mcp/clients/{id}": true,
	"POST /api/update/check":       true,
}

// routesWithCustomLimit leem o corpo com um teto que não é o da API nem o da
// importação.
var routesWithCustomLimit = map[string]int64{
	// O documento de uma coleção sincronizada com o arquivo.
	"POST /api/collections/sync": hsincronizacao.MaxEnvelope,
	// Serviço inteiro com até 8 MiB de arquivos (routes/service.go).
	"POST /api/collections/{id}/services": hservico.MaxBodyBytes,
	"PUT /api/services/{id}":              hservico.MaxBodyBytes,
	// Histórico do chat de AI (routes/ai.go).
	"PUT /api/services/{id}/ai-chat": ai.MaxAIChatBodyBytes,
	"PUT /api/mocks/{id}/ai-chat":    ai.MaxAIChatBodyBytes,
}

// fileUploadRoutes leem o corpo com o teto da importação, e não o da API. As
// duas de gravar uma requisição inteira entram aqui porque ela carrega até
// 50 exemplos de 1 MiB (hrequest.MaxBodyBytes).
var fileUploadRoutes = map[string]bool{
	"POST /api/collections/import":                   true,
	"POST /api/import/detect":                        true,
	"POST /api/collections/{id}/environments/import": true,
	"POST /api/globals/import":                       true,
	"POST /api/collections/{id}/run":                 true,
	"POST /api/collections/{id}/requests":            true,
	"PUT /api/requests/{id}":                         true,
}

// rawFileReadRoutes leem o corpo inteiro, até o teto, antes de olhar o
// que ele é, e então o entregam ao importador, que o tenta em cada formato.
// Para conferir que um corpo do tamanho do teto cabe, basta o tamanho; e o
// JSON aberto de dezenas de MiB que serve às outras rotas custaria aqui meio
// minuto de tentativa de leitura como YAML (com o detector de corrida). Vão
// com um corpo que o importador recusa no segundo byte.
var rawFileReadRoutes = map[string]bool{
	"POST /api/collections/import": true,
	"POST /api/import/detect":      true,
}

// oversizedBody devolve um JSON aberto com um byte a mais que o limite: o
// decodificador só descobre que não acaba depois de passar do teto.
func oversizedBody(limit int) []byte {
	b := bytes.Repeat([]byte{'a'}, limit+1)
	copy(b, `{"name":"`)
	return b
}

// TestAllRoutesEnforceDefenses percorre cada rota registrada e prova,
// uma a uma: sem token é 401 (só /api/health e o retorno de OAuth 2.0 ficam
// de fora); Host desconhecido é 421 (DNS rebinding), inclusive no retorno;
// preflight de outra origem é 403; toda resposta leva nosniff; e o corpo
// acima do teto é 413 em toda rota que lê corpo.
func TestAllRoutesEnforceDefenses(t *testing.T) {
	const token = "token-da-revisao"
	h := newHarnessCom(t, Config{Token: token}, nil)

	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	folder := h.mustCreate("/api/collections/"+col+"/folders", map[string]any{"name": "p"})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "r", "url": "http://127.0.0.1:1"})
	env := h.mustCreate("/api/collections/"+col+"/environments", map[string]any{"name": "e"})
	flowID := h.mustCreate("/api/collections/"+col+"/flows", map[string]any{"name": "f",
		"steps": []map[string]any{{"requestId": req}}})
	mockID := h.mustCreate("/api/collections/"+col+"/mocks", map[string]any{"name": "m", "method": "GET", "path": "/x", "status": 200})
	var withExample collection.Request
	if code := h.do(http.MethodPost, "/api/requests/"+req+"/examples", map[string]any{"name": "ok", "status": 200}, &withExample); code != http.StatusCreated {
		t.Fatalf("criar exemplo = %d", code)
	}
	ids := map[string]string{
		"collections": col, "folders": folder, "requests": req, "environments": env,
		"flows": flowID, "mocks": mockID, "examples": withExample.Examples[0].ID, "files": "x",
	}

	send := func(t *testing.T, method, path string, body []byte, adjust func(*http.Request)) *http.Response {
		t.Helper()
		var reader io.Reader
		if body != nil {
			reader = bytes.NewReader(body)
		}
		r, err := http.NewRequest(method, h.srv.URL+path, reader)
		if err != nil {
			t.Fatal(err)
		}
		if adjust != nil {
			adjust(r)
		}
		resp, err := h.srv.Client().Do(r)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		return resp
	}

	apiBody := oversizedBody(handler.MaxRequestBody)
	fileBody := oversizedBody(handler.MaxImportBody)
	// rawFileJunk é o corpo que cabe no teto das rotas que leem o arquivo
	// cru (rawFileReadRoutes): do tamanho certo, e inválido já no segundo
	// byte, para o importador desistir dele na hora.
	rawFileJunk := bytes.Repeat([]byte("0,"), handler.MaxImportBody/2)
	rawFileJunk[0] = '['

	for _, route := range packageRoutes(t) {
		t.Run(route.String(), func(t *testing.T) {
			path := materializeRoute(route.padrao, ids)
			public := route.padrao == "/api/health" || route.padrao == "/api/auth/status" ||
				route.padrao == "/auth/callback" || route.padrao == "/oauth2/callback"

			resp := send(t, route.metodo, path, nil, nil)
			if public {
				if resp.StatusCode == http.StatusUnauthorized {
					t.Errorf("rota pública exigiu token: %d", resp.StatusCode)
				}
			} else if resp.StatusCode != http.StatusUnauthorized {
				t.Errorf("sem token = %d, quer 401", resp.StatusCode)
			}
			if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
				t.Errorf("resposta sem nosniff")
			}

			resp = send(t, route.metodo, path, nil, func(r *http.Request) {
				r.Host = "resqui.atacante.example"
				r.Header.Set(middleware.TokenHeader, token)
			})
			if resp.StatusCode != http.StatusMisdirectedRequest {
				t.Errorf("Host de outro domínio = %d, quer 421", resp.StatusCode)
			}

			resp = send(t, http.MethodOptions, path, nil, func(r *http.Request) {
				r.Header.Set("Origin", "https://atacante.example")
				r.Header.Set("Access-Control-Request-Method", route.metodo)
				r.Header.Set("Access-Control-Request-Headers", middleware.TokenHeader)
			})
			if resp.StatusCode != http.StatusForbidden || resp.Header.Get("Access-Control-Allow-Origin") != "" {
				t.Errorf("preflight de outra origem = %d, ACAO %q", resp.StatusCode, resp.Header.Get("Access-Control-Allow-Origin"))
			}

			if route.metodo == http.MethodGet || rotasSemCorpo[route.String()] {
				return
			}
			body, limit := apiBody, int64(handler.MaxRequestBody)
			if fileUploadRoutes[route.String()] {
				body, limit = fileBody, handler.MaxImportBody
			}
			if custom, ok := routesWithCustomLimit[route.String()]; ok {
				body, limit = oversizedBody(int(custom)), custom
			}
			resp = send(t, route.metodo, path, body, func(r *http.Request) {
				r.Header.Set(middleware.TokenHeader, token)
				r.Header.Set("Content-Type", "application/json")
			})
			if resp.StatusCode != http.StatusRequestEntityTooLarge {
				t.Errorf("corpo acima do teto = %d, quer 413", resp.StatusCode)
			}
			if limit <= handler.MaxRequestBody {
				return
			}
			// Fixa o teto também por baixo: dois bytes a menos deixam o JSON aberto
			// (um byte abaixo do limite), forçando o decodificador a ler tudo.
			within := body[:len(body)-2]
			if rawFileReadRoutes[route.String()] {
				within = rawFileJunk[:limit-1]
			}
			resp = send(t, route.metodo, path, within, func(r *http.Request) {
				r.Header.Set(middleware.TokenHeader, token)
				r.Header.Set("Content-Type", "application/json")
			})
			if resp.StatusCode == http.StatusRequestEntityTooLarge {
				t.Errorf("corpo um byte aquém do teto = 413, quer outra resposta: o tamanho cabia")
			}
		})
	}
}

// --- OAuth 2.0 ---

// Num fluxo de código, um access_token na URL de retorno é recusado: quem
// montou a URL (e sabe o state) não pode entregar um token que não veio da
// troca feita pelo servidor.
func TestCallbackRejectsDirectTokenInCodeFlow(t *testing.T) {
	prov := newFakeProvider(t)
	h, _ := harnessOAuth(t)
	body := map[string]any{"auth": codeAuth(prov.srv.URL, "")}
	var acquired dto.AcquiredToken
	if code := h.do(http.MethodPost, "/api/oauth2/token", body, &acquired); code != http.StatusOK || acquired.State == "" {
		t.Fatalf("POST token = %d %+v", code, acquired)
	}

	resp, err := http.Get(h.srv.URL + "/oauth2/callback?access_token=injetado-pelo-atacante&token_type=bearer&state=" +
		url.QueryEscape(acquired.State))
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode == http.StatusOK || strings.Contains(string(page), "injetado") {
		t.Errorf("retorno com token injetado = %d %s", resp.StatusCode, page)
	}
	var status dto.AuthorizationStatus
	h.do(http.MethodGet, "/api/oauth2/pending/"+acquired.State, nil, &status)
	if status.Status != dto.AuthStatusFailed || status.Token != nil {
		t.Errorf("pendência = %+v, quer error", status)
	}
	var state dto.TokenState
	h.do(http.MethodPost, "/api/oauth2/token/status", body, &state)
	if state.Cached || prov.pedidos.Load() != 0 {
		t.Errorf("o token injetado foi guardado: %+v, pedidos %d", state, prov.pedidos.Load())
	}
	// E pela rota de colar, a mesma recusa.
	h.do(http.MethodPost, "/api/oauth2/token", body, &acquired)
	pasted := "http://127.0.0.1/cb?access_token=injetado&state=" + url.QueryEscape(acquired.State)
	if code, raw := h.rawPost("/api/oauth2/pending/"+acquired.State+"/paste", map[string]string{"url": pasted}); code != http.StatusOK ||
		!strings.Contains(raw, `"status":"error"`) {
		t.Errorf("colar token num fluxo de código = %d %s", code, raw)
	}
}

// safeBuffer é um io.Writer thread-safe para capturar logs em testes concorrentes.
type safeBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *safeBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *safeBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// Nem o token, nem o code, nem o segredo do cliente, nem o state chegam ao
// log, mesmo no nível de depuração e mesmo quando a troca falha.
func TestOAuth2LogsNoSecrets(t *testing.T) {
	prov := newFakeProvider(t)
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	var log safeBuffer
	s := New(Config{}, Deps{Repository: st}, slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	h := &harness{t: t, srv: srv}

	var acquired dto.AcquiredToken
	h.do(http.MethodPost, "/api/oauth2/token", map[string]any{"auth": codeAuth(prov.srv.URL, "")}, &acquired)
	browser := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := browser.Get(acquired.AuthURL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp, err = browser.Get(resp.Header.Get("Location")); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	var status dto.AuthorizationStatus
	h.do(http.MethodGet, "/api/oauth2/pending/"+acquired.State, nil, &status)
	if status.Status != dto.AuthStatusCompleted {
		t.Fatalf("pendência = %+v", status)
	}
	// Uma troca que falha (o code já foi usado) também passa pelo log.
	h.do(http.MethodPost, "/api/oauth2/token", map[string]any{"auth": codeAuth(prov.srv.URL, ""), "force": true}, &acquired)
	h.rawPost("/api/oauth2/pending/"+acquired.State+"/paste", map[string]string{
		"url": "http://127.0.0.1/cb?code=outro-codigo-secreto&state=" + url.QueryEscape(acquired.State)})

	text := log.String()
	if !strings.Contains(text, "pending") {
		t.Fatalf("o log de depuração não registrou as chamadas; o teste não prova nada:\n%s", text)
	}
	for _, secret := range []string{tokenDoCodigo, codigoEmitido, "outro-codigo-secreto", segredoDoClient, acquired.State, "r1"} {
		if strings.Contains(text, secret) {
			t.Errorf("o log contém %q:\n%s", secret, text)
		}
	}
}

// --- rodada de coleção ---

// Um arquivo de dados que viraria gigabytes na memória é recusado com 400
// antes de ser lido, e a vaga da rodada volta.
func TestRunRejectsOversizedDataFile(t *testing.T) {
	h, s := harnessWithServer(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "a", "url": "http://127.0.0.1:1"})
	huge := "a\n" + strings.Repeat("1\n", 2*suiteengine.MaxDataRows)
	status, _, msg := runCollection(h, col, map[string]any{"data": map[string]any{"format": "csv", "content": huge}})
	if status != http.StatusBadRequest || !strings.Contains(msg, "linhas") {
		t.Errorf("dados enormes = %d %q", status, msg)
	}
	if len(s.rodadas) != 0 {
		t.Error("a vaga da rodada recusada não voltou")
	}
}

// Fechar a conexão no meio da rodada não deixa goroutine para trás: passado
// o fim, o número volta ao de antes.
func TestCancelledRunLeaksNoGoroutines(t *testing.T) {
	var calls atomic.Int32
	target := echoTarget(t, &calls)
	h, s := harnessWithServer(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "a", "url": target.URL,
		"scripts": map[string]any{"test": `pm.test("ok", () => pm.response.to.have.status(200))`}})
	client := &http.Client{Transport: &http.Transport{}}

	cleanup := func() {
		client.CloseIdleConnections()
		h.srv.CloseClientConnections()
		target.CloseClientConnections()
	}
	cleanup()
	time.Sleep(50 * time.Millisecond)
	before := runtime.NumGoroutine()

	for range 3 {
		ctx, cancel := context.WithCancel(t.Context())
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, h.srv.URL+"/api/collections/"+col+"/run",
			strings.NewReader(`{"iterations":1000,"delayMs":10}`))
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		reader := bufio.NewReader(resp.Body)
		for {
			if name, _ := readSSEBlock(t, reader); name == "request" {
				break
			}
		}
		cancel()
		resp.Body.Close()
	}

	deadline := time.Now().Add(5 * time.Second)
	for len(s.rodadas) > 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if len(s.rodadas) != 0 {
		t.Fatal("as rodadas não terminaram depois de a conexão fechar")
	}
	var after int
	for time.Now().Before(deadline) {
		cleanup()
		if after = runtime.NumGoroutine(); after <= before {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	buf := make([]byte, 1<<20)
	n := runtime.Stack(buf, true)
	t.Errorf("goroutines: %d antes, %d depois das rodadas canceladas\n%s", before, after, buf[:n])
}

// watchedWriter é um ResponseWriter que registra escrita depois do fim do
// handler e pode passar a falhar, como a conexão de quem foi embora.
type watchedWriter struct {
	mu        sync.Mutex
	header    http.Header
	body      bytes.Buffer
	writes    int
	failAfter int // 0: nunca falha
	done      bool
	afterDone int
	afterFail int
}

func (e *watchedWriter) Header() http.Header { return e.header }

func (e *watchedWriter) WriteHeader(int) {}

func (e *watchedWriter) Flush() {}

// Write conta escritas após o fim do handler ou após a primeira falha.
func (e *watchedWriter) Write(p []byte) (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.done {
		e.afterDone++
	}
	e.writes++
	if e.failAfter > 0 && e.writes > e.failAfter {
		if e.writes > e.failAfter+1 {
			e.afterFail++
		}
		return 0, errors.New("conexão fechada")
	}
	return e.body.Write(p)
}

// O fluxo da rodada não escreve nada depois de o handler voltar, e para de
// escrever quando uma escrita falha (quem pediu foi embora).
func TestRunDoesNotWriteAfterDoneOrFailure(t *testing.T) {
	var calls atomic.Int32
	target := echoTarget(t, &calls)
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	s := New(Config{}, Deps{Repository: st}, slog.New(slog.DiscardHandler))
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	h := &harness{t: t, srv: srv}
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "a", "url": target.URL})

	for _, failAfter := range []int{0, 2} {
		t.Run(fmt.Sprintf("falha depois de %d escritas", failAfter), func(t *testing.T) {
			e := &watchedWriter{header: http.Header{}, failAfter: failAfter}
			r := httptest.NewRequest(http.MethodPost, "/api/collections/"+col+"/run", strings.NewReader(`{"iterations":5}`))
			r.Host = "127.0.0.1"
			s.Handler().ServeHTTP(e, r)
			e.mu.Lock()
			e.done = true
			e.mu.Unlock()
			time.Sleep(100 * time.Millisecond)

			e.mu.Lock()
			defer e.mu.Unlock()
			if e.afterDone != 0 || e.afterFail != 0 {
				t.Errorf("escritas depois do fim = %d, depois da falha = %d", e.afterDone, e.afterFail)
			}
			if failAfter == 0 && !strings.Contains(e.body.String(), "event: done") {
				t.Errorf("a rodada completa não chegou ao done:\n%s", e.body.String())
			}
		})
	}
}

// --- importação e exportação ---

// A importação grava numa transação: uma falha no meio (aqui, um nó que o
// repositório recusa depois de pasta e requisição gravadas) não deixa nada.
func TestFailedMidImportLeavesNothing(t *testing.T) {
	_, st := harnessComStore(t)
	ctx := t.Context()
	items := svctransferencia.BuildImportTree([]portable.Node{
		{Type: portable.TypeFolder, Name: "pasta", Children: []portable.Node{
			{Type: portable.TypeRequest, Name: "req", URL: "http://x"},
		}},
		{Type: portable.TypeRequest, Name: "outra", URL: "http://y"},
		{Type: "coisa-estranha", Name: "quebra"},
	}, nil)
	imp := &transfer.Import{
		Collection:   &collection.Collection{Name: "Pela metade", Options: collection.DefaultRunOptions()},
		Environments: []environment.Environment{{Name: "dev", Variables: []shared.KeyValue{}}},
		Items:        items,
	}
	if _, err := st.ImportCollection(ctx, imp); err == nil {
		t.Fatal("o store aceitou um nó vazio")
	}
	cols, err := st.ListCollections(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(cols) != 0 {
		t.Errorf("a importação que falhou deixou %d coleção(ões)", len(cols))
	}
}

// Nenhuma forma de apontar um arquivo num comando cURL faz o servidor ler o
// arquivo: o conteúdo nunca aparece no rascunho.
func TestImportCurlNeverReadsFile(t *testing.T) {
	h := newHarness(t)
	marker := "conteudo-secreto-do-disco"
	path := filepath.Join(t.TempDir(), "segredo.txt")
	if err := os.WriteFile(path, []byte(marker), 0o600); err != nil {
		t.Fatal(err)
	}
	commands := []string{
		"curl https://x.exemplo -d @" + path,
		"curl https://x.exemplo --data-binary @" + path,
		"curl https://x.exemplo --data-urlencode nome@" + path,
		"curl https://x.exemplo -F arquivo=@" + path,
		"curl https://x.exemplo -F texto=<" + path,
		"curl https://x.exemplo -T " + path,
		"curl https://x.exemplo -H @" + path,
		"curl -K " + path + " https://x.exemplo",
		"curl https://x.exemplo --json @" + path,
	}
	for _, cmd := range commands {
		b, _ := compactJSON(map[string]string{"command": cmd})
		resp, body := transferFile(h, http.MethodPost, "/api/import/curl", b)
		if strings.Contains(string(body), marker) {
			t.Errorf("%q leu o arquivo (status %d): %s", cmd, resp.StatusCode, body)
		}
	}
}

// Nome de coleção hostil não injeta nada no Content-Disposition: o header
// é uma linha só, se interpreta, e o nome não leva caminho nem aspas.
func TestExportSanitizesHostileContentDisposition(t *testing.T) {
	h := newHarness(t)
	names := []string{
		"a\"b\r\nSet-Cookie: roubo=1",
		"../../.bashrc",
		`..\..\Windows\System32`,
		"fatura\u202Etxt.exe",
		"; filename=\"outro.exe\"",
		"Coleção ✓ 日本",
	}
	for _, name := range names {
		col := h.mustCreate("/api/collections", map[string]any{"name": name})
		env := h.mustCreate("/api/collections/"+col+"/environments", map[string]any{"name": name})
		for _, route := range []string{
			"/api/collections/" + col + "/export",
			"/api/collections/" + col + "/export?format=postman",
			"/api/environments/" + env + "/export",
		} {
			resp, _ := transferFile(h, http.MethodGet, route, nil)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("%s = %d", route, resp.StatusCode)
			}
			if resp.Header.Get("Set-Cookie") != "" {
				t.Errorf("%q injetou um header", name)
			}
			cd := resp.Header.Values("Content-Disposition")
			if len(cd) != 1 || strings.ContainsAny(cd[0], "\r\n") {
				t.Fatalf("Content-Disposition = %q", cd)
			}
			mediaType, params, err := mime.ParseMediaType(cd[0])
			if err != nil || mediaType != "attachment" {
				t.Fatalf("Content-Disposition %q não se interpreta: %v", cd[0], err)
			}
			file := params["filename"]
			if file == "" || strings.ContainsAny(file, "/\\\"\r\n\u202E") || strings.HasPrefix(file, ".") ||
				strings.Contains(file, "outro.exe\"") {
				t.Errorf("nome %q virou filename %q (header %q)", name, file, cd[0])
			}
		}
	}
}

// O token obtido por OAuth 2.0 mora numa tabela própria e não sai por
// nenhuma rota de leitura ou exportação. A exceção é a geração de código, que
// a pessoa pede justamente para repetir a requisição fora daqui: ela sai com o
// token guardado (como o código do Postman), para o código funcionar.
func TestOAuth2TokenNeverLeaksInExport(t *testing.T) {
	prov := newFakeProvider(t)
	h, _ := harnessOAuth(t)
	auth := map[string]any{"type": "oauth2", "params": map[string]string{
		"grant_type": "client_credentials", "accessTokenUrl": prov.srv.URL + "/token",
		"clientId": "cliente", "clientSecret": segredoDoClient,
	}}
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo", "auth": auth})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "r", "url": "http://127.0.0.1:1"})
	if code, _ := h.rawPost("/api/oauth2/token", map[string]any{"auth": auth, "collectionId": col}); code != http.StatusOK {
		t.Fatalf("obter token = %d", code)
	}
	for _, route := range []string{
		"/api/collections/" + col, "/api/collections/" + col + "/tree", "/api/requests/" + req,
		"/api/collections/" + col + "/export", "/api/collections/" + col + "/export?format=postman",
		"/api/collections", "/api/history", "/api/workspace", "/api/globals/export",
	} {
		r, _ := http.NewRequest(http.MethodGet, h.srv.URL+route, nil)
		r.Header.Set(middleware.TokenHeader, h.token)
		resp, err := h.srv.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if strings.Contains(string(body), tokenDoCliente) {
			t.Errorf("%s devolveu o token OAuth 2.0", route)
		}
	}
	for _, target := range []string{"curl", "python-requests"} {
		code, raw := h.rawPost("/api/codegen", map[string]any{"target": target, "requestId": req})
		if code != http.StatusOK || !strings.Contains(raw, tokenDoCliente) {
			t.Errorf("codegen %s (%d) deveria sair com o token guardado", target, code)
		}
	}
}

// Gerar código não roda script nenhum: nem o pm.sendRequest sai, nem a
// variável que o script grava muda.
func TestCodegenDoesNotRunScripts(t *testing.T) {
	var calls atomic.Int32
	target := echoTarget(t, &calls)
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo",
		"scripts": map[string]string{"preRequest": `pm.sendRequest("` + target.URL + `/colecao", () => {}); pm.collectionVariables.set("tocada", "sim")`}})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "r", "url": target.URL + "/r",
		"scripts": map[string]string{"preRequest": `pm.sendRequest("` + target.URL + `/req", () => {}); pm.collectionVariables.set("tocada", "sim")`}})
	for _, body := range []map[string]any{
		{"target": "curl", "requestId": req},
		{"target": "curl", "draft": map[string]any{"name": "d", "url": target.URL + "/d", "collectionId": col,
			"scripts": map[string]string{"preRequest": `pm.sendRequest("` + target.URL + `/rascunho", () => {})`}}},
	} {
		var out dto.CodegenResult
		if code := h.do(http.MethodPost, "/api/codegen", body, &out); code != http.StatusOK {
			t.Fatalf("codegen = %d", code)
		}
	}
	var curl dto.CurlExport
	if code := h.do(http.MethodPost, "/api/requests/"+req+"/curl", nil, &curl); code != http.StatusOK {
		t.Fatalf("curl = %d", code)
	}
	time.Sleep(50 * time.Millisecond)
	if n := calls.Load(); n != 0 {
		t.Errorf("gerar código disparou %d requisição(ões) de script", n)
	}
	var c collection.Collection
	h.do(http.MethodGet, "/api/collections/"+col, nil, &c)
	if len(c.Variables) != 0 {
		t.Errorf("gerar código gravou variáveis: %+v", c.Variables)
	}
}

// --- origem da coleção ---

func TestCreateAndImportRespectOrigin(t *testing.T) {
	h, st := harnessComStore(t)
	withMCP := func(method, path, body string) (int, []byte) {
		t.Helper()
		r, _ := http.NewRequest(method, h.srv.URL+path, strings.NewReader(body))
		r.Header.Set(handler.ClientHeader, handler.ClientMCP)
		resp, err := h.srv.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, b
	}

	code, body := withMCP(http.MethodPost, "/api/collections", `{"name":"Do agente","origin":""}`)
	var c collection.Collection
	decodeJSON(t, body, &c)
	if code != http.StatusCreated || c.Origin != collection.OriginMCP {
		t.Errorf("criada pelo MCP = %d, origem %q", code, c.Origin)
	}
	if read, _ := st.GetCollection(t.Context(), c.ID); read == nil || read.Trusted() {
		t.Errorf("a coleção criada pelo MCP ficou confiável no banco")
	}

	if code := h.do(http.MethodPost, "/api/collections", map[string]any{"name": "x", "origin": "qualquer"}, nil); code != http.StatusBadRequest {
		t.Errorf("origin inválida na criação = %d, quer 400", code)
	}
	var fromUser collection.Collection
	if code := h.do(http.MethodPost, "/api/collections", map[string]any{"name": "Minha"}, &fromUser); code != http.StatusCreated || !fromUser.Trusted() {
		t.Errorf("criada pela interface = %d, origem %q", code, fromUser.Origin)
	}

	// Importação com o header e sem a query também nasce marcada.
	code, body = withMCP(http.MethodPost, "/api/collections/import", `{"format":"resqui/collection@2","name":"Importada","items":[]}`)
	var res dto.ImportResult
	decodeJSON(t, body, &res)
	if code != http.StatusCreated || res.Collection == nil || res.Collection.Origin != collection.OriginMCP {
		t.Errorf("importada pelo MCP sem a query = %d %s", code, body)
	}
}

// --- PUT ---

func TestRenamePUTPreservesEntityFields(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo",
		"variables": []map[string]any{{"key": "a", "value": "1", "enabled": true}},
		"auth":      map[string]any{"type": "bearer", "token": "t"},
		"scripts":   map[string]string{"preRequest": "1"},
		"options":   map[string]any{"timeoutSeconds": 7, "followRedirects": false, "cookieJar": true}})
	folder := h.mustCreate("/api/collections/"+col+"/folders", map[string]any{"name": "p",
		"auth": map[string]any{"type": "basic", "username": "u", "password": "s"}, "scripts": map[string]string{"test": "2"}})
	req := h.mustCreate("/api/collections/"+col+"/requests", map[string]any{"name": "r", "url": "http://x"})
	env := h.mustCreate("/api/collections/"+col+"/environments", map[string]any{"name": "e",
		"variables": []map[string]any{{"key": "b", "value": "2", "enabled": true, "secret": true}}})
	flowID := h.mustCreate("/api/collections/"+col+"/flows", map[string]any{"name": "f",
		"steps": []map[string]any{{"requestId": req, "captures": []map[string]any{{"var": "v", "from": "body", "path": "id"}}}}})
	mockID := h.mustCreate("/api/collections/"+col+"/mocks", map[string]any{"name": "m", "method": "POST", "path": "/x",
		"status": 201, "body": "{}", "headers": []map[string]any{{"key": "X", "value": "1", "enabled": true}}})

	read := func(path string) map[string]any {
		var m map[string]any
		h.do(http.MethodGet, path, nil, &m)
		delete(m, "name")
		delete(m, "updatedAt")
		return m
	}
	for _, path := range []string{
		"/api/collections/" + col, "/api/folders/" + folder, "/api/environments/" + env,
		"/api/flows/" + flowID, "/api/mocks/" + mockID,
	} {
		before := read(path)
		if code, _ := h.putJSON(path, `{"name":"renomeada"}`, nil); code != http.StatusOK {
			t.Fatalf("PUT %s = %d", path, code)
		}
		after := read(path)
		a, _ := compactJSON(before)
		d, _ := compactJSON(after)
		if !bytes.Equal(a, d) {
			t.Errorf("renomear %s mudou o resto:\nantes  %s\ndepois %s", path, a, d)
		}
	}
}

// compactJSON usa a ordenação determinística de chaves de encoding/json para comparação.
func compactJSON(v any) ([]byte, error) { return json.Marshal(v) }

// A presença de campo no PUT precisa seguir a mesma regra do decodificador
// (case-insensitive e dobra Unicode, ex.: "ſ" == "s") para não ignorar campos.
func TestPUTPresenceMatchesDecoder(t *testing.T) {
	h := newHarness(t)
	_, id := newTestRequest(h, map[string]any{"name": "r", "scripts": map[string]string{"test": "antigo"}})
	var resp collection.Request
	if code, _ := h.putJSON("/api/requests/"+id, `{"NAME":"maiusculas","ſcripts":{"test":"novo"}}`, &resp); code != http.StatusOK {
		t.Fatalf("PUT = %d", code)
	}
	var stored collection.Request
	h.do(http.MethodGet, "/api/requests/"+id, nil, &stored)
	if stored.Name != "maiusculas" || stored.Scripts.Test != "novo" {
		t.Errorf("gravado = nome %q, teste %q", stored.Name, stored.Scripts.Test)
	}
}
