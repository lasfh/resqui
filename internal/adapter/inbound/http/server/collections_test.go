package server

import (
	"database/sql"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/adapter/outbound/mockserver"
	"github.com/lasfh/resqui/internal/adapter/outbound/script"
	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	"github.com/lasfh/resqui/internal/application/dto"
	svcmock "github.com/lasfh/resqui/internal/application/mock"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// PUT da coleção lê o registro uma única vez antes do corpo (last-write-wins).
func TestCollectionPUTUsesRecordReadBeforeBody(t *testing.T) {
	h := newHarness(t)

	deleted := map[string]string{
		"":   "atualizar coleção: não encontrado",
		"en": "update collection: not found",
		"es": "actualizar la colección: no encontrado",
	}
	for lang, want := range deleted {
		t.Run("apagada enquanto o corpo chegava "+lang, func(t *testing.T) {
			col := h.mustCreate("/api/collections", map[string]any{"name": "Alvo"})
			put := h.startPUT("/api/collections/"+col, lang)
			if code := h.do(http.MethodDelete, "/api/collections/"+col, nil, nil); code != http.StatusNoContent {
				t.Fatalf("DELETE = %d", code)
			}
			code, raw := put.terminar(t, `{"name":"novo nome"}`)
			var failure map[string]string
			_ = json.Unmarshal(raw, &failure)
			if code != http.StatusNotFound || failure["error"] != want {
				t.Errorf("PUT = %d %s, quer 404 %q", code, raw, want)
			}
		})
	}

	t.Run("outro PUT enquanto o corpo chegava", func(t *testing.T) {
		old := []shared.KeyValue{{Key: "antiga", Value: "1", Enabled: true}}
		col := h.mustCreate("/api/collections", map[string]any{
			"name": "Original", "variables": old, "options": map[string]any{"timeoutSeconds": 45},
		})
		// O PUT A só muda o nome e liga o jar; o B, que entra e termina no
		// meio, troca as variáveis e o prazo.
		a := h.startPUT("/api/collections/"+col, "")
		if code := h.do(http.MethodPut, "/api/collections/"+col, map[string]any{
			"variables": []shared.KeyValue{{Key: "nova-do-B", Value: "2", Enabled: true}},
			"options":   map[string]any{"timeoutSeconds": 9},
		}, nil); code != http.StatusOK {
			t.Fatalf("PUT B = %d", code)
		}
		code, raw := a.terminar(t, `{"name":"Nome do A","options":{"cookieJar":true}}`)
		var responded collection.Collection
		if err := json.Unmarshal(raw, &responded); err != nil || code != http.StatusOK {
			t.Fatalf("PUT A = %d %s (%v)", code, raw, err)
		}
		// O A gravou o que leu antes do corpo, com o nome dele por cima: as
		// variáveis do B não foram relidas, e se perderam. As opções do A
		// partiram das que ele leu — o prazo de antes do B —, e não das que o
		// B gravou no meio.
		for where, c := range map[string]collection.Collection{"a resposta do PUT A": responded, "o que ficou gravado": h.colecao(col)} {
			if c.Name != "Nome do A" || len(c.Variables) != 1 || c.Variables[0].Key != "antiga" {
				t.Errorf("%s = %q com %+v, quer \"Nome do A\" com a variável antiga", where, c.Name, c.Variables)
			}
			if c.Options.TimeoutSeconds != 45 || !c.Options.CookieJar {
				t.Errorf("%s tem as opções %+v, quer o prazo de 45 s lido antes do corpo e o jar ligado", where, c.Options)
			}
		}
	})
}

// Confiar recusa o servidor MCP antes de procurar a coleção: exista ela ou
// não, o agente recebe a mesma recusa, no idioma do pedido. Pela interface, a
// coleção que não existe é o não encontrado de sempre.
func TestTrustRejectsMCPBeforeLookingUpCollection(t *testing.T) {
	h := newHarness(t)
	rejections := map[string]string{
		"":      "só a pessoa, pela interface, pode confiar numa coleção criada por um agente",
		"pt-BR": "só a pessoa, pela interface, pode confiar numa coleção criada por um agente",
		"en":    "only a person, through the interface, can trust a collection created by an agent",
		"es":    "solo una persona, desde la interfaz, puede confiar en una colección creada por un agente",
	}
	for lang, want := range rejections {
		headers := map[string]string{handler.ClientHeader: handler.ClientMCP}
		if lang != "" {
			headers["Accept-Language"] = lang
		}
		code, raw := h.rawSyncRequest(http.MethodPost, "/api/collections/nao-existe/trust", nil, headers)
		var failure map[string]string
		_ = json.Unmarshal(raw, &failure)
		if code != http.StatusForbidden || failure["error"] != want {
			t.Errorf("confiar pelo MCP no que não existe (%q) = %d %s, quer 403 %q", lang, code, raw, want)
		}
	}

	code, raw := h.rawSyncRequest(http.MethodPost, "/api/collections/nao-existe/trust", nil, nil)
	var failure map[string]string
	_ = json.Unmarshal(raw, &failure)
	if want := "buscar coleção: não encontrado"; code != http.StatusNotFound || failure["error"] != want {
		t.Errorf("confiar pela interface no que não existe = %d %s, quer 404 %q", code, raw, want)
	}
}

// Apagar uma coleção encerra mock, trabalhador JS e serviços em contêiner com
// os três colaboradores ativos no mesmo servidor, sem afetar outras coleções.
func TestDeleteCollectionStopsMockWorkerAndServices(t *testing.T) {
	a := newReassemblableAPI(t)
	h := a.harness
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	kept := h.mustCreate("/api/collections", map[string]any{"name": "Fica"})

	// Sem colaborador nenhum, apagar é só apagar.
	empty := h.mustCreate("/api/collections", map[string]any{"name": "Sem nada"})
	if code := h.do(http.MethodDelete, "/api/collections/"+empty, nil, nil); code != http.StatusNoContent {
		t.Fatalf("apagar sem colaborador nenhum = %d", code)
	}

	executor := &testMockExecutor{}
	services := newFakeServiceManager()
	loader := svcmock.NewProgramLoader(a.st)
	mocks := mockserver.NewManager("127.0.0.1", loader.CollectionRoutes, slog.New(slog.DiscardHandler))
	t.Cleanup(mocks.Close)
	mocks.UseExecutor(executor, loader.CollectionProgram)
	a.remontar(func(deps *Deps) {
		deps.Mocks = mocks
		deps.Executor = executor
		deps.Services = services
	})

	h.mustCreate("/api/collections/"+col+"/mocks", map[string]any{"name": "c", "path": "/p", "kind": "code", "code": codigoDeTeste})
	port := freePort(t)
	var cfg dto.MockPayload
	if code := h.do(http.MethodPut, "/api/collections/"+col+"/mock", map[string]any{"enabled": true, "port": port}, &cfg); code != http.StatusOK || !cfg.Running {
		t.Fatalf("ligar o mock = %d %+v", code, cfg)
	}

	if code := h.do(http.MethodDelete, "/api/collections/"+col, nil, nil); code != http.StatusNoContent {
		t.Fatalf("apagar = %d", code)
	}
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatalf("a porta do mock da coleção apagada continua presa: %v", err)
	}
	_ = ln.Close()
	if _, stopped := executor.contar(); !slices.Contains(stopped, col) {
		t.Errorf("o trabalhador da coleção apagada não foi encerrado: %v", stopped)
	}
	if !services.viu("RemoverDaColecao " + col) {
		t.Errorf("os serviços da coleção apagada não foram removidos: %v", services.todas())
	}
	// A outra coleção não foi tocada: ninguém mandou encerrar nada dela.
	if _, stopped := executor.contar(); slices.Contains(stopped, kept) || services.viu("RemoverDaColecao "+kept) {
		t.Errorf("a coleção que ficou teve o mock ou os serviços encerrados: %v, %v", stopped, services.todas())
	}
	if code := h.do(http.MethodGet, "/api/collections/"+kept, nil, nil); code != http.StatusOK {
		t.Errorf("a coleção que ficou = %d", code)
	}
}

// Falha ao apagar tokens OAuth 2.0 não desfaz a remoção da coleção (204), mas
// registra exatamente um aviso no log do servidor. A falha é simulada removendo
// a tabela de tokens por outra conexão.
func TestDeleteCollectionWarnsInServerLogWhenTokensRemain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "api.db")
	st, err := sqlite.Open(path)
	if err != nil {
		t.Fatalf("abrir store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	var log safeBuffer
	h := harnessDe(t, New(Config{}, Deps{Repository: st}, slog.New(slog.NewTextHandler(&log, nil))))
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	kept := h.mustCreate("/api/collections", map[string]any{"name": "Fica"})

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

	if code := h.do(http.MethodDelete, "/api/collections/"+col, nil, nil); code != http.StatusNoContent {
		t.Fatalf("apagar com os tokens falhando = %d, quer 204", code)
	}
	if code := h.do(http.MethodGet, "/api/collections/"+col, nil, nil); code != http.StatusNotFound {
		t.Errorf("a coleção apagada = %d, quer 404", code)
	}
	if code := h.do(http.MethodGet, "/api/collections/"+kept, nil, nil); code != http.StatusOK {
		t.Errorf("a coleção que ficou = %d", code)
	}

	const warning = `msg="não foi possível apagar os tokens da coleção removida"`
	var warnings []string
	for line := range strings.SplitSeq(log.String(), "\n") {
		if strings.Contains(line, warning) {
			warnings = append(warnings, line)
		}
	}
	if len(warnings) != 1 {
		t.Fatalf("%d aviso(s) no log do servidor, quer 1:\n%s", len(warnings), log.String())
	}
	for _, want := range []string{"level=WARN", "collection=" + col, "error=", "oauth_tokens"} {
		if !strings.Contains(warnings[0], want) {
			t.Errorf("o aviso não traz %q: %s", want, warnings[0])
		}
	}
}

// O 404 do PUT vem antes do corpo: a coleção que não existe é respondida sem
// que o servidor chegue a pedir o corpo do pedido — malformado ou grande
// demais, ele nem é lido. Na coleção que existe o mesmo pedido chega à
// leitura do corpo, e o malformado é o 400 dela.
func TestPUTNonexistentCollectionRepliesWithoutReadingBody(t *testing.T) {
	h := newHarness(t)
	responses := map[string]string{
		"":   "buscar coleção: não encontrado",
		"en": "get collection: not found",
		"es": "obtener la colección: no encontrado",
	}
	for lang, want := range responses {
		headers := map[string]string{}
		if lang != "" {
			headers["Accept-Language"] = lang
		}
		code, errMsg := h.holdSyncBody(http.MethodPut, "/api/collections/nao-existe", headers).withoutReadingBody(t)
		if code != http.StatusNotFound || errMsg != want {
			t.Errorf("PUT na que não existe (%q) = %d %q, quer 404 %q", lang, code, errMsg, want)
		}
	}

	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	call := h.holdSyncBody(http.MethodPut, "/api/collections/"+col, nil)
	call.waitBodyRead(t)
	code, raw := call.terminar(t, `{"name":`)
	var failure map[string]string
	_ = json.Unmarshal(raw, &failure)
	if want := "corpo inválido: unexpected EOF"; code != http.StatusBadRequest || failure["error"] != want {
		t.Errorf("PUT malformado na que existe = %d %s, quer 400 %q", code, raw, want)
	}
	if c := h.colecao(col); c.Name != "Demo" {
		t.Errorf("o PUT recusado mudou o nome para %q", c.Name)
	}
}

// O PATCH de variáveis confere o que veio antes de ir ao banco, na coleção e
// nas globais: o pedido que não serve é recusado do mesmo jeito na coleção
// que não existe — a recusa vem antes do não encontrado — e, onde há o que
// gravar, não deixa nada gravado, nem a variável que vinha antes da recusada.
func TestPatchVariablesValidatesBeforeStore(t *testing.T) {
	h := newHarness(t)
	asMCP := map[string]string{handler.ClientHeader: handler.ClientMCP}
	col := h.mustCreate("/api/collections", map[string]any{
		"name": "Demo", "variables": []shared.KeyValue{{Key: "a", Value: "1", Enabled: true, Secret: true}},
	})
	if code, _ := h.putJSON("/api/globals", `{"variables":[{"key":"a","value":"1","enabled":true,"secret":true}]}`, nil); code != http.StatusOK {
		t.Fatalf("gravar as globais = %d", code)
	}

	cases := []struct {
		name, body string
		headers    map[string]string
		status     int
		errMsg     string
	}{
		{"nenhuma variável", `{"variables":[]}`, nil, http.StatusBadRequest, "informe ao menos uma variável"},
		{"a segunda sem nome", `{"variables":[{"key":"nova","value":"1"},{"value":"x"}]}`, nil, http.StatusBadRequest, "toda variável precisa de um nome"},
		{"tirar a marca de segredo pelo MCP, na segunda", `{"variables":[{"key":"nova","value":"1"},{"key":"a","secret":false}]}`, asMCP,
			http.StatusForbidden, "a marca de segredo só pode ser retirada pela interface"},
	}
	routes := []string{"/api/collections/nao-existe/variables", "/api/collections/" + col + "/variables", "/api/globals/variables"}
	for _, route := range routes {
		for _, c := range cases {
			code, raw := h.rawSyncRequest(http.MethodPatch, route, json.RawMessage(c.body), c.headers)
			var failure map[string]string
			_ = json.Unmarshal(raw, &failure)
			if code != c.status || failure["error"] != c.errMsg {
				t.Errorf("PATCH %s, %s = %d %s, quer %d %q", route, c.name, code, raw, c.status, c.errMsg)
			}
		}
	}

	// Nada do que foi recusado ficou gravado: a variável de antes continua
	// sozinha, e com a marca.
	var globals environment.Globals
	h.do(http.MethodGet, "/api/globals", nil, &globals)
	for where, vars := range map[string][]shared.KeyValue{"a coleção": h.colecao(col).Variables, "as globais": globals.Variables} {
		if len(vars) != 1 || vars[0].Key != "a" || !vars[0].Secret {
			t.Errorf("depois dos PATCH recusados, %s tem %+v; quer só a variável de antes, marcada", where, vars)
		}
	}
}

// O PATCH das variáveis globais diz onde mexeu no idioma do pedido: o nome
// "Globais" é rótulo, e não dado gravado. O da coleção responde o nome dela,
// como foi gravado, em qualquer idioma.
func TestPatchGlobalsRespondsNameInRequestLanguage(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Globais"})
	body := json.RawMessage(`{"variables":[{"key":"a","value":"1"}]}`)
	names := map[string]string{"": "Globais", "pt-BR": "Globais", "en": "Globals", "es": "Globales"}
	for lang, want := range names {
		headers := map[string]string{}
		if lang != "" {
			headers["Accept-Language"] = lang
		}
		var resp struct {
			Name string `json:"name"`
		}
		code, raw := h.rawSyncRequest(http.MethodPatch, "/api/globals/variables", body, headers)
		if err := json.Unmarshal(raw, &resp); err != nil || code != http.StatusOK || resp.Name != want {
			t.Errorf("PATCH das globais (%q) = %d %s (%v), quer o nome %q", lang, code, raw, err, want)
		}
		code, raw = h.rawSyncRequest(http.MethodPatch, "/api/collections/"+col+"/variables", body, headers)
		if err := json.Unmarshal(raw, &resp); err != nil || code != http.StatusOK || resp.Name != "Globais" {
			t.Errorf("PATCH da coleção (%q) = %d %s (%v), quer o nome gravado", lang, code, raw, err)
		}
	}
}

// O teto do script é contado em bytes, como o sandbox o conta: um comentário
// de letras de dois bytes com exatamente o maior tamanho aceito é conferido
// (200, com ok), e com uma letra a mais — dois bytes além do teto, e pouco
// mais da metade dele em letras — é o 413 próprio do script, no idioma do
// pedido. Contado em letras, o script passaria da conferência do tamanho e
// voltaria como um 200 com o "erro de sintaxe" que o sandbox dá ao que ele
// não aceita.
func TestCheckScriptCountsLimitInBytes(t *testing.T) {
	h := newHarness(t)
	atLimit := "//" + strings.Repeat("é", (script.MaxCodeSize-2)/2)
	if len(atLimit) != script.MaxCodeSize {
		t.Fatalf("o script de letras de dois bytes tem %d bytes, quer os %d do teto", len(atLimit), script.MaxCodeSize)
	}
	var checked dto.CheckResult
	if code := h.do(http.MethodPost, "/api/scripts/check", map[string]string{"code": atLimit}, &checked); code != http.StatusOK || !checked.OK || checked.Error != nil {
		t.Errorf("o script do tamanho do teto = %d %+v (erro %+v), quer 200 com ok", code, checked, checked.Error)
	}

	rejections := map[string]string{
		"":   "o script passa do limite de 1 MiB",
		"en": "the script exceeds the 1 MiB limit",
		"es": "el script supera el límite de 1 MiB",
	}
	for lang, want := range rejections {
		headers := map[string]string{}
		if lang != "" {
			headers["Accept-Language"] = lang
		}
		code, raw := h.rawSyncRequest(http.MethodPost, "/api/scripts/check", map[string]string{"code": atLimit + "é"}, headers)
		var failure map[string]string
		_ = json.Unmarshal(raw, &failure)
		if code != http.StatusRequestEntityTooLarge || failure["error"] != want {
			t.Errorf("o script dois bytes além do teto (%q) = %d %.200s, quer 413 %q", lang, code, raw, want)
		}
	}
}

// Remover um cookie confere o que veio antes de ir ao banco: sem o domínio ou
// sem o nome o pedido é recusado (400), no idioma do pedido, também com o
// banco fechado — a recusa não chega a ele. Com os dois, o pedido chega ao
// banco, e a falha é a da remoção, com o contexto dela.
func TestRemoveCookieValidatesBeforeStore(t *testing.T) {
	h, st := harnessComStore(t)
	route := "/api/collections/" + h.mustCreate("/api/collections", map[string]any{"name": "Demo"}) + "/cookies/remove"
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	rejections := map[string]string{
		"":   "informe o domínio e o nome do cookie",
		"en": "provide the cookie domain and name",
		"es": "indica el dominio y el nombre de la cookie",
	}
	missing := map[string]string{
		"sem nada":      `{}`,
		"sem o domínio": `{"path":"/","name":"sid"}`,
		"sem o nome":    `{"domain":"exemplo.test","path":"/"}`,
	}
	for lang, want := range rejections {
		headers := map[string]string{}
		if lang != "" {
			headers["Accept-Language"] = lang
		}
		for name, body := range missing {
			code, raw := h.rawSyncRequest(http.MethodPost, route, json.RawMessage(body), headers)
			var failure map[string]string
			_ = json.Unmarshal(raw, &failure)
			if code != http.StatusBadRequest || failure["error"] != want {
				t.Errorf("remover cookie %s, com o banco fechado (%q) = %d %s, quer 400 %q", name, lang, code, raw, want)
			}
		}
	}

	code, raw := h.rawSyncRequest(http.MethodPost, route, json.RawMessage(`{"domain":"exemplo.test","path":"/","name":"sid"}`), nil)
	var failure map[string]string
	_ = json.Unmarshal(raw, &failure)
	if code != http.StatusInternalServerError || failure["error"] != "erro interno do servidor" {
		t.Errorf("remover cookie com o trio e o banco fechado = %d %s, quer 500 com mensagem genérica", code, raw)
	}
}
