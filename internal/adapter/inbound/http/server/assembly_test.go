package server

import (
	"bufio"
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	svcia "github.com/lasfh/resqui/internal/application/ai"
	svcsuite "github.com/lasfh/resqui/internal/application/suite"
	"github.com/lasfh/resqui/internal/domain/ai"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
)

// Testa a montagem de New: respostas para colaboradores nil, roteamento para
// colaboradores fornecidos em Deps e propagação de prazos (tempos).

func assemblyDB(t *testing.T) *sqlite.Repository {
	t.Helper()
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "montagem.db"))
	if err != nil {
		t.Fatalf("abrir o banco: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

type assemblyAPI struct {
	t        *testing.T
	servidor *Server
	base     string
}

// startAssembly monta o servidor com os tempos dados — o zero é New — e o põe
// atrás de um httptest. Sem banco em deps, abre um.
func startAssembly(t *testing.T, cfg Config, deps Deps, tp tempos) *assemblyAPI {
	t.Helper()
	if deps.Repository == nil {
		deps.Repository = assemblyDB(t)
	}
	s := montar(cfg, deps, slog.New(slog.DiscardHandler), tp)
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return &assemblyAPI{t: t, servidor: s, base: srv.URL}
}

// startAssemblyWithLog é o startAssembly com um log que se lê: devolve também
// o que o servidor escreveu nele, em texto, do nível de informação para cima.
func startAssemblyWithLog(t *testing.T, cfg Config, deps Deps, tp tempos) (*assemblyAPI, *safeBuffer) {
	t.Helper()
	if deps.Repository == nil {
		deps.Repository = assemblyDB(t)
	}
	log := &safeBuffer{}
	s := montar(cfg, deps, slog.New(slog.NewTextHandler(log, nil)), tp)
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return &assemblyAPI{t: t, servidor: s, base: srv.URL}, log
}

func logLines(log *safeBuffer, msg string) []string {
	var out []string
	for line := range strings.SplitSeq(log.String(), "\n") {
		if strings.Contains(line, `msg="`+msg+`"`) {
			out = append(out, line)
		}
	}
	return out
}

// pedir faz um pedido com o corpo em JSON (nil é sem corpo) e devolve o
// status e o corpo da resposta.
func (a *assemblyAPI) pedir(method, path string, body any) (int, string) {
	a.t.Helper()
	resp, read := a.responder(method, path, body)
	return resp.StatusCode, read
}

// responder é pedir para quem confere também os cabeçalhos: devolve a
// resposta, já lida até o fim, e o corpo dela.
func (a *assemblyAPI) responder(method, path string, body any) (*http.Response, string) {
	a.t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			a.t.Fatal(err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, a.base+path, reader)
	if err != nil {
		a.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	read, err := io.ReadAll(resp.Body)
	if err != nil {
		a.t.Fatalf("%s %s: ler a resposta: %v", method, path, err)
	}
	return resp, string(read)
}

func (a *assemblyAPI) criar(path string, body any) string {
	a.t.Helper()
	status, response := a.pedir(http.MethodPost, path, body)
	var created struct {
		ID string `json:"id"`
	}
	if status != http.StatusCreated || json.Unmarshal([]byte(response), &created) != nil || created.ID == "" {
		a.t.Fatalf("POST %s = %d %s", path, status, response)
	}
	return created.ID
}

const assemblyHandlerCode = "function handle(req, ctx) { return {body: 'ok'}; }"

// Sem colaborador nenhum em Deps — a API dos testes —, cada rota que
// dependia de um responde a ausência dele: a recusa com o status de sempre e
// o motivo, ou o estado vazio. Nenhuma derruba o pedido, que é o que
// aconteceria se um nil com tipo chegasse ao serviço no lugar do nil.
func TestMissingCollaboratorsReturnExpectedResponse(t *testing.T) {
	a := startAssembly(t, Config{}, Deps{}, tempos{})
	col := a.criar("/api/collections", map[string]any{"name": "Loja"})

	refusals := []struct {
		name, method, path string
		body               any
		status             int
		reason             string
	}{
		{"sem gerente de mocks, ligar o mock", http.MethodPut, "/api/collections/" + col + "/mock",
			map[string]any{"enabled": true}, http.StatusServiceUnavailable,
			"este processo não tem servidor mock"},
		{"sem executor, testar um mock com código", http.MethodPost, "/api/collections/" + col + "/mocks/try",
			map[string]any{"code": assemblyHandlerCode, "path": "/x"}, http.StatusServiceUnavailable,
			"o executor de mocks com código não está disponível neste processo"},
		{"sem gerente de serviços, as predefinições", http.MethodGet, "/api/services/presets",
			nil, http.StatusServiceUnavailable,
			"os serviços em contêiner não estão disponíveis nesta compilação"},
		{"sem gerente de serviços, criar um serviço", http.MethodPost, "/api/collections/" + col + "/services",
			map[string]any{"name": "api", "mode": "image", "image": "resqui-teste:1", "port": 8080}, http.StatusServiceUnavailable,
			"os serviços em contêiner não estão disponíveis nesta compilação"},
		{"sem gerente de serviços, gerar um serviço com IA", http.MethodPost, "/api/collections/" + col + "/mocks/generate/preview",
			map[string]any{"prompt": "um serviço", "service": map[string]any{}}, http.StatusServiceUnavailable,
			"os serviços em contêiner não estão disponíveis nesta compilação"},
		{"sem IA, testar a credencial", http.MethodPost, "/api/ai/test",
			map[string]any{}, http.StatusBadGateway,
			"a integração com a IA não está disponível neste servidor"},
	}
	for _, c := range refusals {
		status, response := a.pedir(c.method, c.path, c.body)
		var errResp struct {
			Error string `json:"error"`
		}
		if status != c.status || json.Unmarshal([]byte(response), &errResp) != nil || errResp.Error != c.reason {
			t.Errorf("%s: %s %s = %d %s; quer %d com o motivo %q", c.name, c.method, c.path, status, response, c.status, c.reason)
		}
	}

	// E o estado vazio: nada no ar, nada rodando, nada decidido.
	var mock struct {
		Running bool   `json:"running"`
		URL     string `json:"url"`
	}
	if status, response := a.pedir(http.MethodGet, "/api/collections/"+col+"/mock", nil); status != http.StatusOK ||
		json.Unmarshal([]byte(response), &mock) != nil || mock.Running || mock.URL != "" {
		t.Errorf("sem gerente de mocks, o mock da coleção = %d %s; quer 200, fora do ar", status, response)
	}
	var state dommock.MockState
	if status, response := a.pedir(http.MethodGet, "/api/collections/"+col+"/mock/state", nil); status != http.StatusOK ||
		json.Unmarshal([]byte(response), &state) != nil || state.Running || state.Sandbox != "" || state.State != "{}" {
		t.Errorf("sem executor, o estado do mock = %d %s; quer 200, o inicial e sem isolamento", status, response)
	}
	var aiStatus ai.AIStatus
	if status, response := a.pedir(http.MethodGet, "/api/ai", nil); status != http.StatusOK ||
		json.Unmarshal([]byte(response), &aiStatus) != nil || aiStatus.Credential.Source != ai.AICredentialNone ||
		aiStatus.Credential.Detail != "a integração com a IA não está disponível neste servidor" {
		t.Errorf("sem IA, a configuração = %d %s; quer 200, sem credencial e com o motivo", status, response)
	}
	// Apagar a coleção passa pelo serviço dos mocks, que encerra o que ela
	// deixou no ar: sem ninguém a quem avisar, só apaga.
	if status, response := a.pedir(http.MethodDelete, "/api/collections/"+col, nil); status != http.StatusNoContent {
		t.Errorf("sem colaboradores, apagar a coleção = %d %s; quer 204", status, response)
	}
	// Sem frontend em Deps só há a API: a página nem é registrada.
	if status, response := a.pedir(http.MethodGet, "/", nil); status != http.StatusNotFound {
		t.Errorf("sem frontend, a página = %d %s; quer 404", status, response)
	}
}

// Com frontend em Deps, a página é registrada estaticamente (sem embutir token)
// e respeita as molduras liberadas de Config.
func TestPageReadsServerConfig(t *testing.T) {
	const token = "token-da-montagem"
	page := fstest.MapFS{"index.html": {Data: []byte("<html><head></head><body>resqui</body></html>")}}
	a := startAssembly(t, Config{Token: token, FrameAncestors: []string{"vscode-webview:"}},
		Deps{Assets: page}, tempos{})

	// A rota do lado do cliente cai na mesma página estática, sem o token.
	for _, path := range []string{"/", "/colecoes/abc"} {
		resp, html := a.responder(http.MethodGet, path, nil)
		if resp.StatusCode != http.StatusOK || strings.Contains(html, token) || strings.Contains(html, "__RESQUI_TOKEN__") {
			t.Errorf("GET %s = %d %s; quer 200 sem token no HTML", path, resp.StatusCode, html)
		}
		if csp := resp.Header.Get("Content-Security-Policy"); !strings.HasSuffix(csp, "; frame-ancestors vscode-webview:") {
			t.Errorf("GET %s: Content-Security-Policy = %q; quer as molduras de Config no fim", path, csp)
		}
		if _, ok := resp.Header["X-Frame-Options"]; ok {
			t.Errorf("GET %s: X-Frame-Options presente com a moldura liberada", path)
		}
	}
}

// assemblyCollaborators são os quatro dublês com um diário só.
type assemblyCollaborators struct {
	diario   *assemblyLog
	mocks    *assemblyMocks
	servicos *assemblyServices
}

// deps devolve os quatro colaboradores de mentira, prontos para New. output é o
// que a AI devolve numa geração.
func (c *assemblyCollaborators) deps(output string) Deps {
	return Deps{
		Mocks: c.mocks, Executor: assemblyExecutor{diario: c.diario},
		Services: c.servicos, AI: assemblyAI{diario: c.diario, saida: output},
	}
}

// newAssemblyCollaborators devolve os dublês, com o diário vazio.
func newAssemblyCollaborators() *assemblyCollaborators {
	d := &assemblyLog{}
	return &assemblyCollaborators{
		diario: d, mocks: &assemblyMocks{diario: d},
		servicos: newAssemblyServices(d),
	}
}

// Com os cinco colaboradores em Deps, a rota que depende de cada um chega a
// ele — ao que foi entregue, e não a outro. Vale para cada serviço que o
// recebe: o gerente dos serviços e o executor entram em três (os mocks, os
// serviços e a AI), e a coleção apagada os alcança pelo serviço dos mocks.
func TestEachCollaboratorReceivesItsRoutes(t *testing.T) {
	c := newAssemblyCollaborators()
	output := `{"mocks":[{"target":"T1","name":"gerado","code":"` + assemblyHandlerCode + `"}]}`
	a := startAssembly(t, Config{}, c.deps(output), tempos{})
	col := a.criar("/api/collections", map[string]any{"name": "Loja"})
	req := a.criar("/api/collections/"+col+"/requests", map[string]any{"name": "Buscar", "method": "GET", "url": "http://exemplo.test/itens"})
	c.diario.tomar()

	cases := []struct {
		name, method, path string
		body               any
		status             int
		// contains é um trecho que só a resposta vinda do dublê tem.
		contains string
		// calls são as que têm de aparecer no diário, nesta ordem.
		calls []string
	}{
		{"ligar o mock: o gerente de mocks e, pelo serviço dos mocks, o dos serviços",
			http.MethodPut, "/api/collections/" + col + "/mock", map[string]any{"enabled": true}, http.StatusOK,
			`"url":"http://mock.de.mentira"`,
			[]string{"mocks.Estado(" + col + ")", "mocks.Aplicar(" + col + ", ligado=true)", "servicos.PortaLigada(" + col + ", pelaTela=true)", "mocks.Estado(" + col + ")"}},
		{"testar um mock com código: o executor",
			http.MethodPost, "/api/collections/" + col + "/mocks/try", map[string]any{"code": assemblyHandlerCode, "path": "/x"}, http.StatusOK,
			"rodou no executor de mentira",
			[]string{"executor.Try(/x)"}},
		{"o estado do mock: o gerente de mocks e o executor",
			http.MethodGet, "/api/collections/" + col + "/mock/state", nil, http.StatusOK,
			`"running":true`,
			[]string{"mocks.Estado(" + col + ")", "executor.State(" + col + ")"}},
		{"as predefinições: o gerente dos serviços",
			http.MethodGet, "/api/services/presets", nil, http.StatusOK,
			"Node de mentira",
			[]string{"servicos.Presets()"}},
		{"criar um serviço: o gerente dos serviços",
			http.MethodPost, "/api/collections/" + col + "/services", map[string]any{"name": "api", "mode": "image", "image": "resqui-teste:1", "port": 8080}, http.StatusCreated,
			`"state":"stopped"`,
			[]string{"servicos.Saved(api)"}},
		{"testar a credencial: a IA",
			http.MethodPost, "/api/ai/test", map[string]any{}, http.StatusOK,
			`"ok":true`,
			[]string{"ia.Test(" + ai.AIProviderAnthropic + ")"}},
		{"a prévia da geração de um serviço: o gerente dos serviços, pelo serviço da IA",
			http.MethodPost, "/api/collections/" + col + "/mocks/generate/preview", map[string]any{"prompt": "um serviço", "requestIds": []string{req}, "service": map[string]any{}}, http.StatusOK,
			`"endpoint":"ia.de.mentira"`,
			[]string{"servicos.Presets()"}},
		{"gerar mocks: a IA e, pelo serviço da IA, a conferência de sintaxe do executor",
			http.MethodPost, "/api/collections/" + col + "/mocks/generate", map[string]any{"prompt": "um mock", "requestIds": []string{req}}, http.StatusOK,
			`"name":"gerado"`,
			[]string{"ia.Generate(" + ai.AIProviderAnthropic + ")", "executor.CheckSyntax(1)"}},
		{"apagar a coleção: o serviço dos mocks encerra o que ela deixou, nos três",
			http.MethodDelete, "/api/collections/" + col, nil, http.StatusNoContent,
			"",
			[]string{"mocks.Aplicar(" + col + ", ligado=false)", "executor.Stop(" + col + ")", "servicos.RemoverDaColecao(" + col + ")"}},
	}
	for _, tc := range cases {
		status, response := a.pedir(tc.method, tc.path, tc.body)
		calls := c.diario.tomar()
		if status != tc.status || !strings.Contains(response, tc.contains) {
			t.Errorf("%s: %s %s = %d %s; quer %d com %q", tc.name, tc.method, tc.path, status, response, tc.status, tc.contains)
		}
		if !naOrdem(calls, tc.calls...) {
			t.Errorf("%s: os colaboradores receberam %q; quer, nesta ordem, %q", tc.name, calls, tc.calls)
		}
	}
}

// O semáforo das rodadas e as vagas das gerações com AI são do Server, um de
// cada por servidor, e são os que os serviços usam: cheios por aqui, a rota
// responde que não há vaga; esvaziados, volta a atender.
func TestConcurrencySlotsBelongToServer(t *testing.T) {
	c := newAssemblyCollaborators()
	output := `{"mocks":[{"target":"T1","name":"gerado","code":"` + assemblyHandlerCode + `"}]}`
	a := startAssembly(t, Config{}, c.deps(output), tempos{})
	s := a.servidor
	other := startAssembly(t, Config{}, Deps{}, tempos{}).servidor
	if cap(s.rodadas) != svcsuite.MaxConcurrentRuns || len(s.rodadas) != 0 || s.rodadas == other.rodadas {
		t.Fatalf("semáforo das rodadas com %d vagas e %d ocupadas (o mesmo de outro servidor: %v); quer %d, nenhuma, e um por servidor",
			cap(s.rodadas), len(s.rodadas), s.rodadas == other.rodadas, svcsuite.MaxConcurrentRuns)
	}
	if s.iaVagas == nil || s.iaVagas.InFlight() != 0 || s.iaVagas == other.iaVagas {
		t.Fatalf("vagas das gerações = %v (as mesmas de outro servidor: %v); quer vazias, e umas por servidor", s.iaVagas, s.iaVagas == other.iaVagas)
	}
	col := a.criar("/api/collections", map[string]any{"name": "Loja"})
	req := a.criar("/api/collections/"+col+"/requests", map[string]any{"name": "Buscar", "method": "GET", "url": "http://exemplo.test/itens"})
	run := func() int {
		status, _ := a.pedir(http.MethodPost, "/api/collections/"+col+"/run", map[string]any{"requestIds": []string{}})
		return status
	}
	generate := func() int {
		status, _ := a.pedir(http.MethodPost, "/api/collections/"+col+"/mocks/generate", map[string]any{"prompt": "um mock", "requestIds": []string{req}})
		return status
	}

	for range cap(s.rodadas) {
		s.rodadas <- struct{}{}
	}
	if status := run(); status != http.StatusTooManyRequests {
		t.Errorf("rodada com o semáforo do servidor cheio = %d; quer 429", status)
	}
	for range cap(s.rodadas) {
		<-s.rodadas
	}
	if status := run(); status != http.StatusOK {
		t.Errorf("rodada com o semáforo do servidor vazio = %d; quer 200", status)
	}
	if len(s.rodadas) != 0 {
		t.Errorf("a rodada terminou e deixou %d vaga(s) ocupada(s)", len(s.rodadas))
	}

	for range svcia.MaxConcurrentGenerations {
		if !s.iaVagas.Acquire() {
			t.Fatal("as vagas das gerações acabaram antes do teto")
		}
	}
	if status := generate(); status != http.StatusTooManyRequests {
		t.Errorf("geração com as vagas do servidor cheias = %d; quer 429", status)
	}
	for range svcia.MaxConcurrentGenerations {
		s.iaVagas.Release()
	}
	if status := generate(); status != http.StatusOK {
		t.Errorf("geração com as vagas do servidor vazias = %d; quer 200", status)
	}
	if n := s.iaVagas.InFlight(); n != 0 {
		t.Errorf("a geração terminou e deixou %d vaga(s) ocupada(s)", n)
	}
}

// O prazo dos scripts que montar recebe é o do sandbox: com ele curto, o
// script que não termina é cortado logo, e não nos 30 s do padrão.
func TestTimeoutsScriptDeadlineReachesSandbox(t *testing.T) {
	a := startAssembly(t, Config{}, Deps{}, tempos{scripts: 200 * time.Millisecond})
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(target.Close)

	start := time.Now()
	status, response := a.pedir(http.MethodPost, "/api/run", map[string]any{
		"request": map[string]any{"name": "Laço", "method": "GET", "url": target.URL,
			"scripts": map[string]any{"preRequest": "while (true) {}"}},
		"saveHistory": false,
	})
	if took := time.Since(start); status != http.StatusOK || !strings.Contains(response, "o script não terminou em 200ms e foi interrompido") || took > 10*time.Second {
		t.Errorf("execução com o script em laço = %d em %v: %s; quer 200, com o script cortado pelo prazo de 200 ms", status, took, response)
	}
}

// O log do servidor é o que New entrega a quem avisa por conta própria, fora
// da resposta: o sandbox de scripts, o engine, o serviço dos mocks e o dos
// serviços em contêiner. Cada um é levado a avisar por uma rota, e o aviso tem
// de estar, uma vez, no log que New recebeu. Com outro log no lugar as
// respostas seriam as mesmas, e o aviso sumiria.
func TestServerLogReachesEmitters(t *testing.T) {
	// check procura no log o aviso de mensagem dada: um só, com o nível e
	// com cada trecho de want.
	check := func(t *testing.T, log *safeBuffer, msg string, want ...string) {
		t.Helper()
		warnings := logLines(log, msg)
		if len(warnings) != 1 {
			t.Fatalf("%d registro(s) com %q no log do servidor, quer 1:\n%s", len(warnings), msg, log.String())
		}
		for _, part := range want {
			if !strings.Contains(warnings[0], part) {
				t.Errorf("o registro não traz %q: %s", part, warnings[0])
			}
		}
	}

	t.Run("o sandbox de scripts: o script cortado pelo prazo", func(t *testing.T) {
		a, log := startAssemblyWithLog(t, Config{}, Deps{}, tempos{scripts: 200 * time.Millisecond})
		target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		t.Cleanup(target.Close)
		status, response := a.pedir(http.MethodPost, "/api/run", map[string]any{
			"request": map[string]any{"name": "Laço", "method": "GET", "url": target.URL,
				"scripts": map[string]any{"preRequest": "while (true) {}"}},
			"saveHistory": false,
		})
		if status != http.StatusOK || !strings.Contains(response, "o script não terminou em 200ms e foi interrompido") {
			t.Fatalf("execução com o script em laço = %d %s; quer 200, com o script cortado pelo prazo", status, response)
		}
		check(t, log, "script interrompido pelo prazo", "level=WARN", "timeout=200ms")
	})

	t.Run("o engine: o token guardado que não se lê", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "montagem.db")
		st, err := sqlite.Open(path)
		if err != nil {
			t.Fatalf("abrir o banco: %v", err)
		}
		t.Cleanup(func() { _ = st.Close() })
		a, log := startAssemblyWithLog(t, Config{}, Deps{Repository: st}, tempos{})
		col := a.criar("/api/collections", map[string]any{"name": "Loja", "auth": map[string]any{"type": "oauth2", "params": map[string]string{
			"grant_type": "client_credentials", "accessTokenUrl": "http://provedor.test/token", "clientId": "cliente", "clientSecret": "segredo-do-cliente",
		}}})
		req := a.criar("/api/collections/"+col+"/requests", map[string]any{"name": "Buscar", "method": "GET", "url": "http://exemplo.test/itens"})

		// A tabela dos tokens some por outra conexão: a leitura do guardado
		// passa a falhar, e a montagem do comando segue sem ele.
		other, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)")
		if err != nil {
			t.Fatalf("abrir a outra conexão: %v", err)
		}
		if _, err := other.Exec(`DROP TABLE oauth_tokens`); err != nil {
			t.Fatalf("tirar a tabela dos tokens: %v", err)
		}
		if err := other.Close(); err != nil {
			t.Fatal(err)
		}
		if status, response := a.pedir(http.MethodPost, "/api/requests/"+req+"/curl", nil); status != http.StatusOK || !strings.Contains(response, "http://exemplo.test/itens") {
			t.Fatalf("o comando cURL com os tokens falhando = %d %s; quer 200, com a requisição sem o token", status, response)
		}
		check(t, log, "não foi possível ler o token OAuth 2.0 guardado", "level=WARN", "error=", "oauth_tokens")
	})

	t.Run("o serviço dos serviços: o removido que o gerente não para", func(t *testing.T) {
		g := newFakeServiceManager()
		g.erros["Delete"] = errors.New("o motor não respondeu")
		a, log := startAssemblyWithLog(t, Config{}, Deps{Services: g}, tempos{})
		col := a.criar("/api/collections", map[string]any{"name": "Loja"})
		status, response := a.pedir(http.MethodPost, "/api/collections/"+col+"/services", testService("api", "/"))
		var created struct {
			Service struct {
				ID string `json:"id"`
			} `json:"service"`
		}
		if status != http.StatusCreated || json.Unmarshal([]byte(response), &created) != nil || created.Service.ID == "" {
			t.Fatalf("criar o serviço = %d %s", status, response)
		}
		// A falha do gerente não impede a remoção: fica só o aviso.
		if status, response := a.pedir(http.MethodDelete, "/api/services/"+created.Service.ID, nil); status != http.StatusNoContent {
			t.Fatalf("remover o serviço com o gerente falhando = %d %s; quer 204", status, response)
		}
		check(t, log, "não foi possível parar o serviço removido", "level=WARN", "service="+created.Service.ID, "o motor não respondeu")
	})
}

// O intervalo do batimento que montar recebe é o do console de um serviço:
// com ele curto, o comentário que mantém a conexão viva chega logo, e não nos
// 15 s do padrão.
func TestTimeoutsHeartbeatReachesConsole(t *testing.T) {
	c := newAssemblyCollaborators()
	a := startAssembly(t, Config{}, c.deps(""), tempos{batimentoDoConsole: 20 * time.Millisecond})
	col := a.criar("/api/collections", map[string]any{"name": "Loja"})
	status, response := a.pedir(http.MethodPost, "/api/collections/"+col+"/services",
		map[string]any{"name": "api", "mode": "image", "image": "resqui-teste:1", "port": 8080})
	var created struct {
		Service struct {
			ID string `json:"id"`
		} `json:"service"`
	}
	if status != http.StatusCreated || json.Unmarshal([]byte(response), &created) != nil || created.Service.ID == "" {
		t.Fatalf("criar o serviço = %d %s", status, response)
	}

	console, err := http.Get(a.base + "/api/services/" + created.Service.ID + "/events")
	if err != nil {
		t.Fatal(err)
	}
	defer console.Body.Close()
	arrived := make(chan error, 1)
	go func() {
		reader := bufio.NewReader(console.Body)
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				arrived <- err
				return
			}
			// O batimento é um comentário do fluxo: a linha que começa por ":".
			if strings.HasPrefix(line, ":") {
				arrived <- nil
				return
			}
		}
	}()
	select {
	case err := <-arrived:
		if err != nil {
			t.Fatalf("o console fechou antes do batimento: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("o batimento do console não chegou em 5 s, com o intervalo de 20 ms")
	}
}

// assemblyWriter é um http.ResponseWriter que guarda o prazo de escrita
// que o handler pediu por último.
type assemblyWriter struct {
	*httptest.ResponseRecorder
	deadline time.Time
}

// SetWriteDeadline guarda o prazo: é o que o http.ResponseController chama.
func (e *assemblyWriter) SetWriteDeadline(deadline time.Time) error {
	e.deadline = deadline
	return nil
}

// O prazo de escrita que montar recebe é o do fluxo da geração com AI: é com
// ele que o handler marca o prazo da última escrita da resposta, e não com
// os 30 s do padrão.
func TestTimeoutsWriteDeadlineReachesGeneration(t *testing.T) {
	const deadline = 1234 * time.Millisecond
	a := startAssembly(t, Config{}, Deps{}, tempos{escritaDaGeracao: deadline})
	col := a.criar("/api/collections", map[string]any{"name": "Loja"})

	w := &assemblyWriter{ResponseRecorder: httptest.NewRecorder()}
	r := httptest.NewRequest(http.MethodPost, "/api/collections/"+col+"/mocks/generate", strings.NewReader(`{"prompt":"um mock"}`))
	r.Host = "127.0.0.1"
	before := time.Now()
	a.servidor.Handler().ServeHTTP(w, r)
	after := time.Now()
	if w.deadline.Before(before.Add(deadline)) || w.deadline.After(after.Add(deadline)) {
		t.Errorf("prazo da última escrita da geração = %v depois do pedido; quer %v (status %d: %s)", w.deadline.Sub(before), deadline, w.Code, w.Body)
	}
}
