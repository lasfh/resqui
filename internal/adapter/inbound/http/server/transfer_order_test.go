package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/environment"
)

// Testes da ordem das recusas de importação e exportação (handler/transfer e
// internal/application/transfer), usando "Expect: 100-continue" para observar
// o que é recusado antes da leitura do corpo ou da consulta ao banco.

func transferError(t *testing.T, body []byte) string {
	t.Helper()
	var failure struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &failure); err != nil {
		t.Fatalf("a resposta não é o JSON de erro: %v\n%s", err, body)
	}
	return failure.Error
}

// A importação de um ambiente recusa a coleção que não existe (404) antes de
// ler o arquivo: a resposta chega sem que o servidor peça o corpo, com o
// texto da busca, nos três idiomas. Na coleção que existe o arquivo é pedido,
// e a importação vale.
func TestImportEnvironmentRejectsMissingCollectionWithoutReadingFile(t *testing.T) {
	h := newHarness(t)
	messages := map[string]string{
		"pt-BR": "buscar coleção: não encontrado",
		"en":    "get collection: not found",
		"es":    "obtener la colección: no encontrado",
	}
	for locale, want := range messages {
		p := h.holdSyncBody(http.MethodPost, "/api/collections/nao-existe/environments/import", map[string]string{"Accept-Language": locale})
		if status, errMsg := p.withoutReadingBody(t); status != http.StatusNotFound || errMsg != want {
			t.Errorf("%s: a coleção que não existe = %d %q, quer 404 %q", locale, status, errMsg, want)
		}
	}

	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	p := h.holdSyncBody(http.MethodPost, "/api/collections/"+col+"/environments/import", nil)
	p.waitBodyRead(t)
	status, raw := p.terminar(t, postmanEnvironment)
	var out dto.EnvironmentImport
	decodeJSON(t, raw, &out)
	if status != http.StatusCreated || out.Environment == nil || out.Environment.CollectionID != col || out.Environment.Name != "Produção" {
		t.Errorf("a importação na coleção que existe = %d %s", status, raw)
	}
}

// A importação de um ambiente lê a coleção UMA vez, antes do arquivo — é a
// busca que dá o 404 —, e não a busca de novo depois: a coleção apagada
// enquanto o arquivo ainda chegava é o não encontrado da gravação, com o
// texto dela, e não o da busca.
func TestImportEnvironmentUsesCollectionReadBeforeFile(t *testing.T) {
	h := newHarness(t)
	messages := map[string]string{
		"pt-BR": "criar ambiente: não encontrado",
		"en":    "create environment: not found",
		"es":    "crear el entorno: no encontrado",
	}
	for locale, want := range messages {
		col := h.mustCreate("/api/collections", map[string]any{"name": "Demo " + locale})
		p := h.holdSyncBody(http.MethodPost, "/api/collections/"+col+"/environments/import", map[string]string{"Accept-Language": locale})
		p.waitBodyRead(t)
		if code := h.do(http.MethodDelete, "/api/collections/"+col, nil, nil); code != http.StatusNoContent {
			t.Fatalf("DELETE = %d", code)
		}
		status, raw := p.terminar(t, postmanEnvironment)
		if errMsg := transferError(t, raw); status != http.StatusNotFound || errMsg != want {
			t.Errorf("%s: a coleção apagada enquanto o arquivo chegava = %d %q, quer 404 %q", locale, status, errMsg, want)
		}
	}
}

// O arquivo que não se lê é recusado depois da busca da coleção, e antes de
// qualquer outra coisa: na coleção que existe, o arquivo vazio e o que não é
// de ambiente são 400, cada um com a frase dele, e nenhum ambiente nasce.
func TestImportEnvironmentRejectsFileAfterCollection(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	route := "/api/collections/" + col + "/environments/import"
	cases := []struct{ name, file, locale, want string }{
		{"vazio", "", "pt-BR", "o arquivo enviado está vazio"},
		{"só espaços", " \n\t ", "en", "the uploaded file is empty"},
		{"vazio, em espanhol", "", "es", "el archivo enviado está vacío"},
		{"arquivo de globais", postmanGlobals, "pt-BR", "este arquivo é de variáveis globais do Postman, não de ambiente"},
		{"sem values", `{"name":"x"}`, "pt-BR", "o arquivo de ambiente do Postman não traz a lista values"},
	}
	for _, c := range cases {
		status, raw := h.rawHTTPRequestBytes(http.MethodPost, route, []byte(c.file), map[string]string{"Accept-Language": c.locale})
		if errMsg := transferError(t, raw); status != http.StatusBadRequest || errMsg != c.want {
			t.Errorf("%s = %d %q, quer 400 %q", c.name, status, errMsg, c.want)
		}
	}
	var list []json.RawMessage
	h.do(http.MethodGet, "/api/collections/"+col+"/environments", nil, &list)
	if len(list) != 0 {
		t.Errorf("as recusas deixaram %d ambiente(s) na coleção", len(list))
	}
}

// O formato de exportação que não existe é recusado antes de qualquer
// leitura do banco: com a coleção que não existe a resposta é o 400 do
// formato, e não o 404 dela; e com o banco fechado também — só o formato que
// existe chega à leitura, e à falha dela.
func TestExportRejectsFormatBeforeDB(t *testing.T) {
	h, st := harnessComStore(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	const formatErr = `formato de exportação desconhecido: use "resqui" ou "postman"`

	send := func(path, locale string) (int, string) {
		t.Helper()
		status, raw := h.rawHTTPRequestBytes(http.MethodGet, path, nil, map[string]string{"Accept-Language": locale})
		return status, transferError(t, raw)
	}
	if status, errMsg := send("/api/collections/nao-existe/export?format=insomnia", "pt-BR"); status != http.StatusBadRequest || errMsg != formatErr {
		t.Errorf("formato desconhecido na coleção que não existe = %d %q, quer 400 %q", status, errMsg, formatErr)
	}
	// O formato é comparado como veio: outra caixa não vale.
	if status, errMsg := send("/api/collections/"+col+"/export?format=Postman", "pt-BR"); status != http.StatusBadRequest || errMsg != formatErr {
		t.Errorf("format=Postman = %d %q, quer 400 %q", status, errMsg, formatErr)
	}
	if status, errMsg := send("/api/collections/nao-existe/export?format=postman", "pt-BR"); status != http.StatusNotFound || errMsg != "buscar coleção: não encontrado" {
		t.Errorf("a coleção que não existe = %d %q, quer 404 da busca", status, errMsg)
	}

	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	for locale, want := range map[string]string{
		"pt-BR": formatErr,
		"en":    `unknown export format: use "resqui" or "postman"`,
		"es":    `formato de exportación desconocido: usa "resqui" o "postman"`,
	} {
		if status, errMsg := send("/api/collections/"+col+"/export?format=insomnia", locale); status != http.StatusBadRequest || errMsg != want {
			t.Errorf("%s: formato desconhecido com o banco fechado = %d %q, quer 400 %q", locale, status, errMsg, want)
		}
	}
	for _, query := range []string{"", "?format=resqui", "?format=postman"} {
		if status, errMsg := send("/api/collections/"+col+"/export"+query, "pt-BR"); status != http.StatusInternalServerError || errMsg != "erro interno do servidor" {
			t.Errorf("exportar%s com o banco fechado = %d %q, quer 500 genérico", query, status, errMsg)
		}
	}
}

// O ambiente que o escritor do Postman não consegue escrever — o de nome em
// branco, que a API deixa criar — é falha do servidor com a frase genérica,
// no idioma do pedido: a causa não vai na resposta, e fica só no log do
// servidor, num registro de erro por pedido.
func TestExportUnwritableEnvironmentReturnsGenericMessage(t *testing.T) {
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatalf("abrir store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	var log safeBuffer
	srvInstance := New(Config{}, Deps{Repository: st}, slog.New(slog.NewTextHandler(&log, nil)))
	srv := httptest.NewServer(srvInstance.Handler())
	t.Cleanup(srv.Close)
	h := &harness{t: t, srv: srv}

	col := h.mustCreate("/api/collections", map[string]any{"name": "Demo"})
	env := h.mustCreate("/api/collections/"+col+"/environments", map[string]any{"name": "   "})
	const cause = "o ambiente não tem nome"
	phrases := []struct{ locale, want string }{
		{"pt-BR", "erro interno do servidor"},
		{"en", "internal server error"},
		{"es", "error interno del servidor"},
	}
	for i, f := range phrases {
		r, err := http.NewRequest(http.MethodGet, srv.URL+"/api/environments/"+env+"/export", nil)
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Accept-Language", f.locale)
		resp, err := srv.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if errMsg := transferError(t, raw); resp.StatusCode != http.StatusInternalServerError || errMsg != f.want {
			t.Errorf("%s: exportar o ambiente de nome em branco = %d %q, quer 500 %q", f.locale, resp.StatusCode, errMsg, f.want)
		}
		if strings.Contains(string(raw), cause) {
			t.Errorf("%s: a resposta leva a causa: %s", f.locale, raw)
		}
		// A resposta de erro não é o arquivo: sem nome de arquivo e sem a
		// proibição de cache do que se baixa.
		if cd := resp.Header.Get("Content-Disposition"); cd != "" || resp.Header.Get("Cache-Control") != "" {
			t.Errorf("%s: a resposta de erro leva os cabeçalhos do arquivo: %q, %q", f.locale, cd, resp.Header.Get("Cache-Control"))
		}
		entries := log.String()
		if n := strings.Count(entries, "level=ERROR"); n != i+1 {
			t.Errorf("%s: %d registro(s) de erro no log depois de %d pedido(s):\n%s", f.locale, n, i+1, entries)
		}
		if !strings.Contains(entries, cause) {
			t.Errorf("%s: o log não traz a causa (%q):\n%s", f.locale, cause, entries)
		}
	}

	// O ambiente de nome só de pontos se escreve: o nome do arquivo é que
	// cai no padrão, no idioma do pedido.
	dots := h.mustCreate("/api/collections/"+col+"/environments", map[string]any{"name": "..."})
	for locale, file := range map[string]string{
		"pt-BR": "ambiente.postman_environment.json", "en": "environment.postman_environment.json", "es": "entorno.postman_environment.json",
	} {
		r, err := http.NewRequest(http.MethodGet, srv.URL+"/api/environments/"+dots+"/export", nil)
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Accept-Language", locale)
		resp, err := srv.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if cd := resp.Header.Get("Content-Disposition"); resp.StatusCode != http.StatusOK || !strings.Contains(cd, `filename="`+file+`"`) {
			t.Errorf("%s: exportar o ambiente de nome só de pontos = %d, %q; quer o arquivo %s", locale, resp.StatusCode, cd, file)
		}
		if got := resp.Header.Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s: Cache-Control do arquivo = %q, quer no-store", locale, got)
		}
	}
}

// A importação das globais responde as globais como ficaram gravadas — a
// leitura de depois da mesclagem, com a data dela —, e não as variáveis que
// a mesclagem devolveu.
func TestImportGlobalsReturnsPersistedGlobals(t *testing.T) {
	h := newHarness(t)
	resp, body := transferFile(h, http.MethodPost, "/api/globals/import", []byte(postmanGlobals))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("importar = %d: %s", resp.StatusCode, body)
	}
	var out dto.GlobalsImport
	decodeJSON(t, body, &out)
	var saved environment.Globals
	if code := h.do(http.MethodGet, "/api/globals", nil, &saved); code != http.StatusOK {
		t.Fatalf("GET /api/globals = %d", code)
	}
	if out.Globals.UpdatedAt.IsZero() || !out.Globals.UpdatedAt.Equal(saved.UpdatedAt.Time) {
		t.Errorf("a data das globais na resposta = %v, quer a gravada (%v)", out.Globals.UpdatedAt, saved.UpdatedAt)
	}
	if len(out.Globals.Variables) != 2 || len(saved.Variables) != 2 || out.Globals.Variables[1] != saved.Variables[1] {
		t.Errorf("as globais da resposta = %+v, e as gravadas, %+v", out.Globals.Variables, saved.Variables)
	}
}

// O arquivo que cada exportação devolve é JSON também pelo tipo, vem com o
// nome para baixar e nenhum cache o guarda — pode levar credenciais em texto
// claro —, nas quatro: a coleção nos dois formatos, o ambiente e as globais.
func TestExportsReturnUncachedJSONFile(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Loja"})
	env := h.mustCreate("/api/collections/"+col+"/environments", map[string]any{"name": "dev"})
	for _, route := range []string{
		"/api/collections/" + col + "/export",
		"/api/collections/" + col + "/export?format=postman",
		"/api/environments/" + env + "/export",
		"/api/globals/export",
	} {
		resp, body := transferFile(h, http.MethodGet, route, nil)
		if resp.StatusCode != http.StatusOK || !json.Valid(body) {
			t.Errorf("%s = %d, e o corpo não é JSON: %s", route, resp.StatusCode, body)
		}
		if got := resp.Header.Get("Content-Type"); got != "application/json; charset=utf-8" {
			t.Errorf("%s: Content-Type = %q", route, got)
		}
		if got := resp.Header.Values("Cache-Control"); len(got) != 1 || got[0] != "no-store" {
			t.Errorf("%s: Cache-Control = %q, quer no-store", route, got)
		}
		if got := resp.Header.Get("Content-Disposition"); !strings.HasPrefix(got, `attachment; filename="`) {
			t.Errorf("%s: Content-Disposition = %q", route, got)
		}
	}
}

// A exportação para o Postman manda o header de avisos sempre: a coleção sem
// nada a avisar sai com a lista vazia, para quem lê distinguir "nada a
// avisar" de "esta rota não avisa". A do formato do Resqui não o manda.
func TestPostmanExportSendsEmptyWarningsHeader(t *testing.T) {
	h := newHarness(t)
	col := h.mustCreate("/api/collections", map[string]any{"name": "Vazia"})
	resp, body := transferFile(h, http.MethodGet, "/api/collections/"+col+"/export?format=postman", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("exportar = %d: %s", resp.StatusCode, body)
	}
	if got := resp.Header.Values(handler.WarningsHeader); len(got) != 1 || got[0] != "[]" {
		t.Errorf("%s = %q, quer a lista vazia", handler.WarningsHeader, got)
	}
	if warnings := headerWarnings(t, resp); len(warnings) != 0 {
		t.Errorf("a coleção vazia avisou: %+v", warnings)
	}
	resp, _ = transferFile(h, http.MethodGet, "/api/collections/"+col+"/export", nil)
	if _, has := resp.Header[handler.WarningsHeader]; has || resp.StatusCode != http.StatusOK {
		t.Errorf("a exportação no formato do Resqui = %d, com o header de avisos: %v", resp.StatusCode, has)
	}
}

// Na exportação para o Postman, o arquivo enviado que uma requisição leva no
// corpo sai pelo nome dele — o conteúdo fica no Resqui —, e o que não existe
// mais sai sem nome, sem derrubar a exportação.
func TestPostmanExportIncludesUploadedFilename(t *testing.T) {
	h := newHarness(t)
	fileID := h.uploadArquivo("nota fiscal.txt", "text/plain", "conteúdo")
	col := h.mustCreate("/api/collections", map[string]any{"name": "Com arquivos"})
	h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "com arquivo", "method": "POST", "url": "http://x/envio", "body": map[string]any{"mode": "binary", "fileId": fileID},
	})
	h.mustCreate("/api/collections/"+col+"/requests", map[string]any{
		"name": "sem arquivo", "method": "POST", "url": "http://x/envio", "body": map[string]any{"mode": "binary", "fileId": "nao-existe"},
	})
	resp, body := transferFile(h, http.MethodGet, "/api/collections/"+col+"/export?format=postman", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("exportar = %d: %s", resp.StatusCode, body)
	}
	var doc struct {
		Item []struct {
			Name    string `json:"name"`
			Request struct {
				Body struct {
					File struct {
						Src *string `json:"src"`
					} `json:"file"`
				} `json:"body"`
			} `json:"request"`
		} `json:"item"`
	}
	decodeJSON(t, body, &doc)
	if len(doc.Item) != 2 {
		t.Fatalf("itens exportados = %+v\n%s", doc.Item, body)
	}
	for _, item := range doc.Item {
		src := item.Request.Body.File.Src
		switch item.Name {
		case "com arquivo":
			if src == nil || *src != "nota fiscal.txt" {
				t.Errorf("o arquivo enviado saiu como %v, quer o nome dele", src)
			}
		case "sem arquivo":
			if src != nil {
				t.Errorf("o arquivo que não existe saiu como %q, quer sem nome", *src)
			}
		}
	}
}

// A coleção importada de um documento OpenAPI é comum: as requisições dela
// não guardam a chave da operação, que só serve à coleção sincronizada com o
// arquivo — a do mesmo documento, sincronizada, guarda.
func TestImportOpenAPIDoesNotKeepSourceKey(t *testing.T) {
	h, st := harnessComStore(t)
	var res dto.ImportResult
	if code := h.doRaw(http.MethodPost, "/api/collections/import", []byte(petsDocV1), &res); code != http.StatusCreated {
		t.Fatalf("importar = %d", code)
	}
	imported, err := st.ListRequests(t.Context(), res.Collection.ID)
	if err != nil || len(imported) == 0 {
		t.Fatalf("requisições importadas = %d (%v)", len(imported), err)
	}
	for _, r := range imported {
		if r.SourceKey != "" {
			t.Errorf("a requisição importada %q guardou a chave da operação %q", r.Name, r.SourceKey)
		}
	}

	_, synced := h.syncDoc(petsKey, "", petsPath, petsDocV1)
	syncedReqs, err := st.ListRequests(t.Context(), synced.Collection.ID)
	if err != nil || len(syncedReqs) != len(imported) {
		t.Fatalf("requisições sincronizadas = %d (%v), quer %d", len(syncedReqs), err, len(imported))
	}
	for _, r := range syncedReqs {
		if r.SourceKey == "" {
			t.Errorf("a requisição sincronizada %q ficou sem a chave da operação", r.Name)
		}
	}
}

// Do nome de arquivo informado na importação só o nome base conta, e ele é
// reduzido antes de chegar ao importador: o caminho de uma máquina com
// Windows, só com contrabarras, dá nome ao documento sem título pelo nome
// base; o nome que só sobe de diretório não é nome nenhum, e o documento fica
// com o nome que teria sem ele; e os espaços em volta não escondem a extensão
// — é por ela que um .json quebrado é recusado com a linha e a coluna.
func TestImportReducesFilenameToBase(t *testing.T) {
	h := newHarness(t)
	doc := []byte(`{"openapi":"3.0.0","info":{"version":"1"},"paths":{"/pets":{"get":{"responses":{"200":{"description":"ok"}}}}}}`)
	nameWith := func(query string) string {
		t.Helper()
		resp, body := transferFile(h, http.MethodPost, "/api/collections/import"+query, doc)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("importar%s = %d: %s", query, resp.StatusCode, body)
		}
		var res dto.ImportResult
		decodeJSON(t, body, &res)
		return res.Collection.Name
	}
	unnamed := nameWith("")
	if got := nameWith("?arquivo=C%3A%5CUsers%5Cfulano%5Capi.json"); got != "api" {
		t.Errorf("com o caminho do Windows, nome = %q, quer api", got)
	}
	for _, query := range []string{"?arquivo=..", "?arquivo=..%2F..", "?arquivo=%2F", "?arquivo=%20%20"} {
		if got := nameWith(query); got != unnamed {
			t.Errorf("%s: nome = %q, quer o do documento sem nome de arquivo (%q)", query, got, unnamed)
		}
	}

	broken := []byte("{\n  \"openapi\": \"3.0.0\",\n  \"paths\": {")
	for query, want := range map[string]string{
		"":                                "o arquivo não é um JSON nem um YAML válido",
		"?arquivo=api.yaml":               "o arquivo não é um JSON nem um YAML válido",
		"?arquivo=api.json":               "o arquivo não é um JSON válido (linha 3, coluna 12): unexpected end of JSON input",
		"?arquivo=%20api.json%20":         "o arquivo não é um JSON válido (linha 3, coluna 12): unexpected end of JSON input",
		"?arquivo=C%3A%5Capis%5CAPI.JSON": "o arquivo não é um JSON válido (linha 3, coluna 12): unexpected end of JSON input",
	} {
		resp, body := transferFile(h, http.MethodPost, "/api/collections/import"+query, broken)
		if errMsg := transferError(t, body); resp.StatusCode != http.StatusBadRequest || errMsg != want {
			t.Errorf("JSON quebrado%s = %d %q, quer 400 %q", query, resp.StatusCode, errMsg, want)
		}
	}
}

// O aviso do passo de fluxo perdido sai no idioma de quem importou, como os
// avisos dos conversores, com o mesmo código e o mesmo caminho.
func TestImportWarnsMissingFlowStepInRequestLocale(t *testing.T) {
	h := newHarness(t)
	file := []byte(`{"format":"resqui/collection@2","name":"Fluxos","items":[{"type":"request","name":"Login","method":"POST","url":"http://x/login"}],` +
		`"flows":[{"name":"Entrar","steps":[{"request":"Login"},{"request":"Auth/Sumiu"}]}]}`)
	for locale, want := range map[string]string{
		"pt-BR": `o fluxo "Entrar" perdeu um passo: nenhuma requisição em "Auth/Sumiu".`,
		"en":    `flow "Entrar" lost a step: no request at "Auth/Sumiu".`,
		"es":    `el flujo "Entrar" perdió un paso: ninguna solicitud en "Auth/Sumiu".`,
	} {
		status, raw := h.rawHTTPRequestBytes(http.MethodPost, "/api/collections/import", file, map[string]string{"Accept-Language": locale})
		var res dto.ImportResult
		decodeJSON(t, raw, &res)
		if status != http.StatusCreated || len(res.Warnings) != 1 || res.Warnings[0] != want {
			t.Errorf("%s: avisos = %q (status %d), quer %q", locale, res.Warnings, status, want)
		}
		if len(res.WarningDetails) != 1 || res.WarningDetails[0].Code != portable.CodeFlowStepMissing ||
			res.WarningDetails[0].Path != "Auth/Sumiu" || res.WarningDetails[0].Message != want {
			t.Errorf("%s: avisos com código = %+v", locale, res.WarningDetails)
		}
	}
}
