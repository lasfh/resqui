package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptrace"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
)

// Testes da ordem das recusas da coleção sincronizada (handler/sync e
// internal/application/sync): verifica o que é recusado antes da leitura do
// corpo via "Expect: 100-continue" e valida o vínculo lido antes do corpo.

type syncHeldBody struct {
	askedForBody chan struct{}
	body         *io.PipeWriter
	response     chan putResponse
}

// holdSyncBody manda o pedido sem o corpo e volta em seguida: quem
// chama espera pela resposta (withoutReadingBody) ou pela leitura do corpo
// (waitBodyRead).
func (h *harness) holdSyncBody(method, path string, headers map[string]string) *syncHeldBody {
	h.t.Helper()
	reader, writer := io.Pipe()
	p := &syncHeldBody{askedForBody: make(chan struct{}), body: writer, response: make(chan putResponse, 1)}
	// O corpo que ninguém mandou é fechado no fim do teste, para não deixar
	// preso quem o estiver lendo.
	h.t.Cleanup(func() { _ = writer.Close() })
	var once sync.Once
	trace := &httptrace.ClientTrace{Got100Continue: func() { once.Do(func() { close(p.askedForBody) }) }}
	r, err := http.NewRequestWithContext(httptrace.WithClientTrace(h.t.Context(), trace), method, h.srv.URL+path, reader)
	if err != nil {
		h.t.Fatal(err)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Expect", "100-continue")
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	go func() {
		resp, err := h.srv.Client().Do(r)
		if err != nil {
			p.response <- putResponse{err: err}
			return
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		p.response <- putResponse{status: resp.StatusCode, corpo: body, err: err}
	}()
	return p
}

// withoutReadingBody espera a resposta de um pedido que tem de ser respondido sem
// que o corpo seja lido, e a devolve. Reprova se o servidor pedir o corpo.
func (p *syncHeldBody) withoutReadingBody(t *testing.T) (int, string) {
	t.Helper()
	select {
	case done := <-p.response:
		if done.err != nil {
			t.Fatalf("o pedido falhou: %v", done.err)
		}
		// A resposta e o pedido do corpo não se cruzam: quem responde sem
		// ler nunca manda o 100.
		select {
		case <-p.askedForBody:
			t.Errorf("o servidor respondeu %d, mas pediu o corpo antes", done.status)
		default:
		}
		var failure struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(done.corpo, &failure)
		return done.status, failure.Error
	case <-p.askedForBody:
		t.Fatal("o servidor começou a ler o corpo antes de responder")
	case <-time.After(10 * time.Second):
		t.Fatal("o servidor não respondeu nem pediu o corpo")
	}
	return 0, ""
}

// waitBodyRead espera o handler chegar à leitura do corpo. Reprova se o
// servidor responder antes disso.
func (p *syncHeldBody) waitBodyRead(t *testing.T) {
	t.Helper()
	select {
	case <-p.askedForBody:
	case done := <-p.response:
		t.Fatalf("o servidor respondeu sem ler o corpo: %d %s (%v)", done.status, done.corpo, done.err)
	case <-time.After(10 * time.Second):
		t.Fatal("o servidor não chegou a ler o corpo")
	}
}

// terminar manda o corpo que faltava e devolve a resposta.
func (p *syncHeldBody) terminar(t *testing.T, body string) (int, []byte) {
	t.Helper()
	if _, err := io.WriteString(p.body, body); err != nil {
		t.Fatalf("enviar o corpo: %v", err)
	}
	if err := p.body.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case done := <-p.response:
		if done.err != nil {
			t.Fatalf("o pedido falhou: %v", done.err)
		}
		return done.status, done.corpo
	case <-time.After(10 * time.Second):
		t.Fatal("o servidor não respondeu depois de o corpo chegar")
		return 0, nil
	}
}

// A trava de somente leitura responde antes de o corpo ser lido: em toda
// rota que escreve na árvore e tem corpo, a coleção sincronizada é recusada
// (403, com a frase de sempre) sem que o servidor chegue a pedi-lo. Na
// coleção comum o mesmo pedido chega à leitura do corpo, e vale. (As rotas
// sem corpo — apagar, duplicar — não têm o que ler: a recusa delas é a de
// TestSyncedCollectionRejectsAllTreeWrites.)
func TestReadOnlyGuardRespondsWithoutReadingBody(t *testing.T) {
	h := newHarness(t)
	_, res := h.syncDoc(petsKey, "", petsPath, petsDocV1)
	var imported dto.ImportResult
	if code := h.doRaw(http.MethodPost, "/api/collections/import", []byte(petsDocV1), &imported); code != http.StatusCreated {
		t.Fatalf("importar = %d", code)
	}
	idsFor := func(col string) map[string]string {
		_, byName := h.arvore(col)
		listReq := h.requisicao(byName["Listar"].ID)
		return map[string]string{
			"collections": col, "folders": byName["lojas"].ID, "requests": listReq.ID, "examples": listReq.Examples[0].ID,
		}
	}

	ids := idsFor(res.Collection.ID)
	want := `a coleção "Pets" é sincronizada com api/pets.json e é somente leitura: altere o arquivo de origem ou desvincule a coleção`
	withBody := 0
	for _, r := range guardedRoutes {
		if r.body == nil {
			continue
		}
		withBody++
		t.Run("sincronizada "+r.method+" "+r.pattern, func(t *testing.T) {
			code, errMsg := h.holdSyncBody(r.method, materializeRoute(r.pattern, ids), nil).withoutReadingBody(t)
			if code != http.StatusForbidden || errMsg != want {
				t.Errorf("= %d %q, quer 403 %q", code, errMsg, want)
			}
		})
	}

	// Conferência do próprio teste: a lista de rotas travadas não pode ter
	// ficado sem as que têm corpo.
	if withBody < 8 {
		t.Fatalf("só %d rotas travadas com corpo, quer ao menos as 8 de sempre", withBody)
	}

	// Na coleção comum, as mesmas rotas chegam a ler o corpo: a trava passou,
	// e o handler segue como sempre.
	ids = idsFor(imported.Collection.ID)
	for _, r := range guardedRoutes {
		if r.body == nil {
			continue
		}
		t.Run("comum "+r.method+" "+r.pattern, func(t *testing.T) {
			req := h.holdSyncBody(r.method, materializeRoute(r.pattern, ids), nil)
			req.waitBodyRead(t)
			body, err := json.Marshal(r.body)
			if err != nil {
				t.Fatal(err)
			}
			if code, raw := req.terminar(t, string(body)); code >= 300 {
				t.Errorf("= %d %s, quer o pedido atendido", code, raw)
			}
		})
	}
}

// A recusa ao servidor MCP também vem antes do corpo: a sincronização pedida
// por ele é 403 sem que o corpo seja lido. Pela interface o handler chega ao
// corpo sem ter procurado coleção nenhuma: a que nasce enquanto o corpo ainda
// chega é a que a sincronização encontra.
func TestSyncViaMCPRespondsWithoutReadingBody(t *testing.T) {
	h := newHarness(t)
	code, errMsg := h.holdSyncBody(http.MethodPost, "/api/collections/sync",
		map[string]string{handler.ClientHeader: handler.ClientMCP}).withoutReadingBody(t)
	if want := "sincronizar uma coleção com um arquivo é da extensão do editor, não de um agente"; code != http.StatusForbidden || errMsg != want {
		t.Errorf("pelo MCP = %d %q, quer 403 %q", code, errMsg, want)
	}

	// Pela interface, com "create": false: o pedido chega à leitura do corpo
	// quando ainda não há coleção com a chave. Ela nasce nesse meio-tempo, e
	// a sincronização que só atualiza a encontra — a procura é depois do
	// corpo, numa transação só.
	req := h.holdSyncBody(http.MethodPost, "/api/collections/sync", nil)
	req.waitBodyRead(t)
	code, created := h.syncDoc(petsKey, "", petsPath, petsDocV1)
	if code != http.StatusCreated {
		t.Fatalf("criar no meio-tempo = %d", code)
	}
	body, err := json.Marshal(map[string]any{"key": petsKey, "path": petsPath, "content": petsDocV1, "create": false})
	if err != nil {
		t.Fatal(err)
	}
	code, raw := req.terminar(t, string(body))
	var out dto.SyncResponse
	if err := json.Unmarshal(raw, &out); err != nil || code != http.StatusOK || out.Created || !out.Unchanged ||
		out.Collection == nil || out.Collection.ID != created.Collection.ID {
		t.Errorf("a sincronização que esperava o corpo = %d %s (%v), quer 200 sem mudar nada, na coleção %s", code, raw, err, created.Collection.ID)
	}
}

// O PUT da coleção aplica a trava sobre o que leu ANTES do corpo: a coleção
// que era sincronizada quando o pedido chegou continua recusando a troca do
// nome, mesmo que seja desvinculada enquanto o corpo ainda chega. O vínculo
// não é relido — a mesma regra de leitura única dos outros PUT.
func TestCollectionPutUsesLinkReadBeforeBody(t *testing.T) {
	h := newHarness(t)
	_, res := h.syncDoc(petsKey, "", petsPath, petsDocV1)
	col := res.Collection.ID

	put := h.startPUT("/api/collections/"+col, "")
	if code := h.do(http.MethodDelete, "/api/collections/"+col+"/source", nil, nil); code != http.StatusOK {
		t.Fatalf("desvincular = %d", code)
	}
	code, raw := put.terminar(t, `{"name":"Outro nome"}`)
	var failure map[string]string
	_ = json.Unmarshal(raw, &failure)
	want := `a coleção "Pets" é sincronizada com api/pets.json e é somente leitura: altere o arquivo de origem ou desvincule a coleção`
	if code != http.StatusForbidden || failure["error"] != want {
		t.Errorf("PUT que leu a coleção sincronizada = %d %s, quer 403 %q", code, raw, want)
	}
	if c := h.colecao(col); c.Name != "Pets" || c.Source != nil {
		t.Errorf("depois do PUT recusado = %q com o vínculo %+v, quer o nome de antes e nenhum vínculo", c.Name, c.Source)
	}

	// O PUT que chega depois lê a coleção já desvinculada, e vale.
	if code, raw := h.rawSyncRequest(http.MethodPut, "/api/collections/"+col, map[string]string{"name": "Outro nome"}, nil); code != http.StatusOK {
		t.Errorf("PUT depois de desvincular = %d %s", code, raw)
	}
}

// O que não existe passa pela trava, e quem responde é o handler da rota,
// com o 404 e o contexto dele: apagar a pasta ou a requisição que não existe
// diz "remover", que é o que o handler tentava, e não "buscar", que é a
// leitura da trava.
func TestGuardLeavesMissingItemsToHandler(t *testing.T) {
	h := newHarness(t)
	cases := []struct{ path, want string }{
		{"/api/folders/nao-existe", "remover pasta: não encontrado"},
		{"/api/requests/nao-existe", "remover requisição: não encontrado"},
	}
	for _, c := range cases {
		code, raw := h.rawSyncRequest(http.MethodDelete, c.path, nil, nil)
		var failure map[string]string
		_ = json.Unmarshal(raw, &failure)
		if code != http.StatusNotFound || failure["error"] != c.want {
			t.Errorf("DELETE %s = %d %s, quer 404 %q", c.path, code, raw, c.want)
		}
	}
}

// Os avisos da conversão saem na resposta da sincronização no idioma de quem
// pediu, como na importação comum.
func TestSyncWarnsInRequestLocale(t *testing.T) {
	portuguese := []string{
		"O documento traz 2 servidores: cada um virou um ambiente, com o seu {{baseUrl}}.",
		"As credenciais entraram como variáveis vazias: preencha-as na coleção ou em um ambiente antes de executar.",
	}
	warnings := map[string][]string{
		"":      portuguese,
		"pt-BR": portuguese,
		"en": {
			"The document has 2 servers: each one became an environment, with its own {{baseUrl}}.",
			"The credentials came in as empty variables: fill them in the collection or in an environment before running.",
		},
		"es": {
			"El documento trae 2 servidores: cada uno se convirtió en un entorno, con su propio {{baseUrl}}.",
			"Las credenciales entraron como variables vacías: complétalas en la colección o en un entorno antes de ejecutar.",
		},
	}
	h := newHarness(t)
	for locale, want := range warnings {
		headers := map[string]string{}
		if locale != "" {
			headers["Accept-Language"] = locale
		}
		code, raw := h.rawSyncRequest(http.MethodPost, "/api/collections/sync",
			map[string]string{"key": "file:///avisos/" + locale, "path": "api/servidores.json", "content": serversDoc}, headers)
		var out dto.SyncResponse
		if err := json.Unmarshal(raw, &out); err != nil || code != http.StatusCreated {
			t.Fatalf("%q: sincronizar = %d %s (%v)", locale, code, raw, err)
		}
		if !slices.Equal(out.Warnings, want) {
			t.Errorf("%q: avisos = %q, quer %q", locale, out.Warnings, want)
		}
	}
}

// Desvincular a coleção que não existe é 404 com o contexto do desvincular,
// nos três idiomas.
func TestUnlinkMissingCollectionInThreeLocales(t *testing.T) {
	messages := map[string]string{
		"":      "desvincular coleção: não encontrado",
		"pt-BR": "desvincular coleção: não encontrado",
		"en":    "unlink collection: not found",
		"es":    "desvincular la colección: no encontrado",
	}
	h := newHarness(t)
	for locale, want := range messages {
		headers := map[string]string{}
		if locale != "" {
			headers["Accept-Language"] = locale
		}
		code, raw := h.rawSyncRequest(http.MethodDelete, "/api/collections/nao-existe/source", nil, headers)
		var failure map[string]string
		_ = json.Unmarshal(raw, &failure)
		if code != http.StatusNotFound || failure["error"] != want {
			t.Errorf("%q: = %d %s, quer 404 %q", locale, code, raw, want)
		}
	}
}

// As duas recusas que a rota de sincronizar responde antes de olhar o
// documento — a do servidor MCP e a do corpo que não se lê — saem no idioma
// de quem pediu, como as outras.
func TestSyncRejectsInRequestLocaleBeforeDocument(t *testing.T) {
	// rejections são, por idioma, a frase da recusa ao servidor MCP e a do corpo
	// com um campo que o pedido não tem.
	type rejections struct{ mcp, body string }
	portuguese := rejections{
		"sincronizar uma coleção com um arquivo é da extensão do editor, não de um agente",
		`corpo inválido: json: unknown field "url"`,
	}
	messages := map[string]rejections{
		"":      portuguese,
		"pt-BR": portuguese,
		"en": {
			"syncing a collection with a file is for the editor extension, not for an agent",
			`invalid body: json: unknown field "url"`,
		},
		"es": {
			"sincronizar una colección con un archivo es cosa de la extensión del editor, no de un agente",
			`cuerpo no válido: json: unknown field "url"`,
		},
	}
	h := newHarness(t)
	for locale, want := range messages {
		headers := map[string]string{}
		if locale != "" {
			headers["Accept-Language"] = locale
		}
		code, raw := h.rawSyncRequest(http.MethodPost, "/api/collections/sync",
			map[string]string{"key": petsKey, "content": petsDocV1, "url": "x"}, headers)
		var failure map[string]string
		_ = json.Unmarshal(raw, &failure)
		if code != http.StatusBadRequest || failure["error"] != want.body {
			t.Errorf("%q: corpo com campo desconhecido = %d %s, quer 400 %q", locale, code, raw, want.body)
		}

		headers[handler.ClientHeader] = handler.ClientMCP
		code, raw = h.rawSyncRequest(http.MethodPost, "/api/collections/sync",
			map[string]string{"key": petsKey, "content": petsDocV1}, headers)
		failure = nil
		_ = json.Unmarshal(raw, &failure)
		if code != http.StatusForbidden || failure["error"] != want.mcp {
			t.Errorf("%q: pelo servidor MCP = %d %s, quer 403 %q", locale, code, raw, want.mcp)
		}
	}
	// Nenhum dos pedidos criou coleção.
	var list []collection.Collection
	if h.do(http.MethodGet, "/api/collections", nil, &list); len(list) != 0 {
		t.Errorf("%d coleção(ões) depois das recusas, quer nenhuma", len(list))
	}
}
