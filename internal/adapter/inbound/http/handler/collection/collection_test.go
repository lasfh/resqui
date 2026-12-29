package collection

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	domcol "github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
)

const (
	collectionJSON     = untilUpdatedAtJSON + `"2026-01-02T03:04:05Z"}`
	updatedJSON        = untilUpdatedAtJSON + `"2026-06-07T08:09:10Z"}`
	untilUpdatedAtJSON = `{"id":"c1","name":"Loja","description":"A API da loja","auth":{"type":"bearer","token":"t"},` +
		`"headers":[{"key":"X-Loja","value":"1","enabled":true}],` +
		`"variables":[{"key":"base","value":"http://x","enabled":true,"secret":true}],` +
		`"options":{"timeoutSeconds":45,"followRedirects":false,"skipTlsVerify":false,"httpVersion":"http2","cookieJar":true},` +
		`"scripts":{"preRequest":"a()","test":"b()"},"origin":"mcp",` +
		`"source":{"key":"file:///loja.json","path":"api/loja.json","syncedAt":"2026-01-02T03:04:05Z"},` +
		`"createdAt":"2026-01-02T03:04:05Z","updatedAt":`
	emptyCollectionJSON = `{"id":"","name":"","auth":{"type":""},"headers":null,"variables":null,` +
		`"options":{"timeoutSeconds":0,"followRedirects":false,"skipTlsVerify":false,"httpVersion":"","cookieJar":false},` +
		`"scripts":{},"createdAt":"","updatedAt":""}`
	treeJSON = `[{"id":"p1","type":"folder","name":"Pasta","description":"da pasta","authType":"inherit","parentId":null,"position":1,` +
		`"children":[{"id":"r1","type":"request","name":"Buscar","method":"GET","parentId":"p1","position":2}]}]`
	emptyNodeJSON = `[{"id":"","type":"","name":"","parentId":null,"position":0}]`
	varsJSON      = `{"name":"Loja","variables":[{"key":"a","value":"1","enabled":true}],"created":["a"]}`
	emptyVarsJSON = `{"name":"","variables":null}`
)

// Diferente dos padrões de coleção nova para provar que o PUT parte das opções gravadas.
var savedOptions = domcol.RunOptions{TimeoutSeconds: 45, HTTPVersion: domcol.HTTPVersion2, CookieJar: true}

var createdAt = shared.NewTimestamp(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))

func sampleCollection() *domcol.Collection {
	return &domcol.Collection{
		ID: "c1", Name: "Loja", Description: "A API da loja",
		Auth:      domcol.Auth{Type: "bearer", Token: "t"},
		Headers:   []shared.KeyValue{{Key: "X-Loja", Value: "1", Enabled: true}},
		Variables: []shared.KeyValue{{Key: "base", Value: "http://x", Enabled: true, Secret: true}},
		Options:   savedOptions,
		Scripts:   script.Scripts{PreRequest: "a()", Test: "b()"},
		Origin:    domcol.OriginMCP,
		Source:    &domcol.CollectionSource{Key: "file:///loja.json", Path: "api/loja.json", SyncedAt: createdAt, Hash: "resumo"},
		CreatedAt: createdAt, UpdatedAt: createdAt,
	}
}

type fakeService struct {
	*recorder
	fetched *domcol.Collection
	empty   bool
}

func (s *fakeService) collection() *domcol.Collection {
	if s.empty {
		return &domcol.Collection{}
	}
	return sampleCollection()
}

func (s *fakeService) List(ctx context.Context) ([]*domcol.Collection, error) {
	if err := s.record(ctx, "List"); err != nil {
		return nil, err
	}
	if s.empty {
		return []*domcol.Collection{}, nil
	}
	return []*domcol.Collection{sampleCollection()}, nil
}

func (s *fakeService) New() domcol.Collection {
	s.recordNoContext("New")
	return domcol.Collection{Options: domcol.DefaultRunOptions()}
}

func (s *fakeService) Create(ctx context.Context, c domcol.Collection, fromMCP bool) (*domcol.Collection, error) {
	if err := s.record(ctx, "Create %q options=%v origin=%q source=%t fromMCP=%t", c.Name, c.Options, c.Origin, c.Source != nil, fromMCP); err != nil {
		return nil, err
	}
	return s.collection(), nil
}

func (s *fakeService) Get(ctx context.Context, id string) (*domcol.Collection, error) {
	if err := s.record(ctx, "Get %s", id); err != nil {
		return nil, err
	}
	s.fetched = s.collection()
	return s.fetched, nil
}

// current deve chegar intacto (sem campos do corpo aplicados) para que a trava
// de coleção sincronizada compare o estado anterior corretamente.
func (s *fakeService) Update(ctx context.Context, current *domcol.Collection, updated domcol.Collection, present dto.PresentFields, fromMCP bool) (*domcol.Collection, error) {
	recLabel := "other"
	if current != nil && current == s.fetched {
		recLabel = "fetched"
		if !reflect.DeepEqual(current, s.collection()) {
			recLabel = "fetched-mutated"
		}
	}
	if err := s.record(ctx, "Update (%s) %q options=%v %v fromMCP=%t", recLabel, updated.Name, updated.Options, slices.Sorted(maps.Keys(present)), fromMCP); err != nil {
		return nil, err
	}
	// Atualiza UpdatedAt para distinguir o registro gravado do retornado por Get.
	saved := s.collection()
	if !s.empty {
		saved.UpdatedAt = shared.NewTimestamp(time.Date(2026, 6, 7, 8, 9, 10, 0, time.UTC))
	}
	return saved, nil
}

func (s *fakeService) Delete(ctx context.Context, id string) error {
	return s.record(ctx, "Delete %s", id)
}

func (s *fakeService) Tree(ctx context.Context, id string) ([]*domcol.TreeNode, error) {
	if err := s.record(ctx, "Tree %s", id); err != nil {
		return nil, err
	}
	if s.empty {
		return []*domcol.TreeNode{{}}, nil
	}
	return []*domcol.TreeNode{{
		ID: "p1", Type: "folder", Name: "Pasta", Description: "da pasta", AuthType: domcol.AuthInherit, Position: 1,
		Children: []*domcol.TreeNode{{ID: "r1", Type: "request", Name: "Buscar", Method: "GET", ParentID: new("p1"), Position: 2}},
	}}, nil
}

func (s *fakeService) PatchVariables(ctx context.Context, id string, vars []shared.VariablePatch, fromMCP bool) (dto.VariablesMergeResponse, error) {
	keys := make([]string, len(vars))
	for i, v := range vars {
		keys[i] = v.Key
	}
	if err := s.record(ctx, "PatchVariables %s %q fromMCP=%t", id, keys, fromMCP); err != nil {
		return dto.VariablesMergeResponse{}, err
	}
	if s.empty {
		return dto.VariablesMergeResponse{}, nil
	}
	return dto.VariablesMergeResponse{
		Name:      "Loja",
		Variables: []shared.KeyValue{{Key: "a", Value: "1", Enabled: true}},
		Created:   []string{"a"},
	}, nil
}

func (s *fakeService) Trust(ctx context.Context, id string, fromMCP bool) (*domcol.Collection, error) {
	if err := s.record(ctx, "Trust %s fromMCP=%t", id, fromMCP); err != nil {
		return nil, err
	}
	return s.collection(), nil
}

func TestRoutes(t *testing.T) {
	const (
		createLoja     = `Create "Loja" options={30 true false auto false  false false} origin="" source=false fromMCP=false`
		createNoName   = `Create "" options={30 true false auto false  false false} origin="" source=false fromMCP=false`
		updateName     = `Update (fetched) "Outra" options={45 false false http2 true  false false} [name] fromMCP=false`
		varsBody       = `{"variables":[{"key":"a","value":"1"}]}`
		untyped        = "erro que ninguém classificou"
		readOnlyErrMsg = `a coleção "Loja" é sincronizada com api/loja.json e é somente leitura: altere o arquivo de origem ou desvincule a coleção`
	)
	runCases(t, []testCase{
		{
			name: "listar", handle: (*Handler).List, method: http.MethodGet,
			status: http.StatusOK, wantBody: "[" + collectionJSON + "]", wantCalls: []string{"List"},
		},
		{
			name: "listar: nenhuma coleção", handle: (*Handler).List, method: http.MethodGet, empty: true,
			status: http.StatusOK, wantBody: "[]", wantCalls: []string{"List"},
		},
		{
			name: "criar: só o nome", handle: (*Handler).Create, method: http.MethodPost, body: `{"name":"Loja"}`,
			status: http.StatusCreated, wantBody: collectionJSON, wantCalls: []string{"New", createLoja},
		},
		{
			name: "criar: as opções partem dos padrões", handle: (*Handler).Create, method: http.MethodPost,
			body:   `{"name":"Loja","options":{"timeoutSeconds":7,"cookieJar":true}}`,
			status: http.StatusCreated, wantBody: collectionJSON,
			wantCalls: []string{"New", `Create "Loja" options={7 true false auto true  false false} origin="" source=false fromMCP=false`},
		},
		{
			name: "criar: pelo MCP, com origem e vínculo no corpo", handle: (*Handler).Create, method: http.MethodPost, fromMCP: true,
			body:   `{"name":"Loja","origin":"outra","source":{"key":"k","path":"p"}}`,
			status: http.StatusCreated, wantBody: collectionJSON,
			wantCalls: []string{"New", `Create "Loja" options={30 true false auto false  false false} origin="outra" source=true fromMCP=true`},
		},
		{
			name: "criar: a coleção sem nada", handle: (*Handler).Create, method: http.MethodPost, body: `{"name":"Loja"}`, empty: true,
			status: http.StatusCreated, wantBody: emptyCollectionJSON, wantCalls: []string{"New", createLoja},
		},
		{
			name: "buscar", handle: (*Handler).Get, method: http.MethodGet, id: "c1",
			status: http.StatusOK, wantBody: collectionJSON, wantCalls: []string{"Get c1"},
		},
		{
			name: "buscar: a coleção sem nada", handle: (*Handler).Get, method: http.MethodGet, id: "c1", empty: true,
			status: http.StatusOK, wantBody: emptyCollectionJSON, wantCalls: []string{"Get c1"},
		},
		{
			name: "atualizar: só o nome", handle: (*Handler).Update, method: http.MethodPut, id: "c1", body: `{"name":"Outra"}`,
			status: http.StatusOK, wantBody: updatedJSON, wantCalls: []string{"Get c1", updateName},
		},
		{
			name: "atualizar: as opções partem das gravadas", handle: (*Handler).Update, method: http.MethodPut, id: "c1",
			body:   `{"options":{"timeoutSeconds":7}}`,
			status: http.StatusOK, wantBody: updatedJSON,
			wantCalls: []string{"Get c1", `Update (fetched) "" options={7 false false http2 true  false false} [options] fromMCP=false`},
		},
		{
			name: "atualizar: pelo MCP, com origem", handle: (*Handler).Update, method: http.MethodPut, id: "c1", fromMCP: true,
			body:   `{"NAME":"Outra","origin":""}`,
			status: http.StatusOK, wantBody: updatedJSON,
			wantCalls: []string{"Get c1", `Update (fetched) "Outra" options={45 false false http2 true  false false} [NAME origin] fromMCP=true`},
		},
		{
			name: "atualizar: corpo vazio de campos", handle: (*Handler).Update, method: http.MethodPut, id: "c1", body: `{}`,
			status: http.StatusOK, wantBody: updatedJSON,
			wantCalls: []string{"Get c1", `Update (fetched) "" options={45 false false http2 true  false false} [] fromMCP=false`},
		},
		{
			name: "remover", handle: (*Handler).Delete, method: http.MethodDelete, id: "c1",
			status: http.StatusNoContent, wantCalls: []string{"Delete c1"},
		},
		{
			name: "árvore", handle: (*Handler).Tree, method: http.MethodGet, id: "c1",
			status: http.StatusOK, wantBody: treeJSON, wantCalls: []string{"Tree c1"},
		},
		{
			name: "árvore: um nó sem nada", handle: (*Handler).Tree, method: http.MethodGet, id: "c1", empty: true,
			status: http.StatusOK, wantBody: emptyNodeJSON, wantCalls: []string{"Tree c1"},
		},
		{
			name: "definir variáveis", handle: (*Handler).PatchVariables, method: http.MethodPatch, id: "c1", body: varsBody,
			status: http.StatusOK, wantBody: varsJSON, wantCalls: []string{`PatchVariables c1 ["a"] fromMCP=false`},
		},
		{
			name: "definir variáveis pelo MCP", handle: (*Handler).PatchVariables, method: http.MethodPatch, id: "c1", body: varsBody, fromMCP: true,
			status: http.StatusOK, wantBody: varsJSON, wantCalls: []string{`PatchVariables c1 ["a"] fromMCP=true`},
		},
		{
			name: "definir variáveis: a resposta sem nada", handle: (*Handler).PatchVariables, method: http.MethodPatch, id: "c1", body: varsBody, empty: true,
			status: http.StatusOK, wantBody: emptyVarsJSON, wantCalls: []string{`PatchVariables c1 ["a"] fromMCP=false`},
		},
		{
			name: "confiar", handle: (*Handler).Trust, method: http.MethodPost, id: "c1",
			status: http.StatusOK, wantBody: collectionJSON, wantCalls: []string{"Trust c1 fromMCP=false"},
		},
		{
			name: "confiar: o corpo não é lido", handle: (*Handler).Trust, method: http.MethodPost, id: "c1", body: malformedJSON,
			status: http.StatusOK, wantBody: collectionJSON, wantCalls: []string{"Trust c1 fromMCP=false"},
		},

		{
			name: "listar com falha do banco", handle: (*Handler).List, method: http.MethodGet,
			errs:   map[string]error{"List": failErr(apperr.Internal, "listar coleções: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"List"},
		},
		{
			name: "criar sem nome", handle: (*Handler).Create, method: http.MethodPost, body: `{}`,
			errs:   map[string]error{"Create": failErr(apperr.InvalidInput, "o nome da coleção é obrigatório")},
			status: http.StatusBadRequest, wantBody: `{"error":"o nome da coleção é obrigatório"}`, wantCalls: []string{"New", createNoName},
		},
		{
			name: "criar com erro que ninguém classificou", handle: (*Handler).Create, method: http.MethodPost, body: `{"name":"Loja"}`,
			errs:   map[string]error{"Create": errors.New(untyped)},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"New", createLoja},
		},
		{
			name: "buscar a que não existe", handle: (*Handler).Get, method: http.MethodGet, id: "nada",
			errs:   map[string]error{"Get": failErr(apperr.NotFound, "buscar coleção: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar coleção: não encontrado"}`, wantCalls: []string{"Get nada"},
		},
		{
			name: "buscar a que não existe, em inglês", handle: (*Handler).Get, method: http.MethodGet, id: "nada", locale: i18n.En,
			errs:   map[string]error{"Get": apperr.FromRepository(shared.ErrNotFound, i18n.New("buscar coleção"))},
			status: http.StatusNotFound, wantBody: `{"error":"get collection: not found"}`, wantCalls: []string{"Get nada"},
		},
		{
			// 404 da busca tem precedência sobre erro de leitura do corpo.
			name: "atualizar a que não existe, com corpo malformado", handle: (*Handler).Update, method: http.MethodPut, id: "nada", body: malformedJSON,
			errs:   map[string]error{"Get": failErr(apperr.NotFound, "buscar coleção: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar coleção: não encontrado"}`, wantCalls: []string{"Get nada"},
		},
		{
			name: "atualizar o que é do arquivo na sincronizada", handle: (*Handler).Update, method: http.MethodPut, id: "c1", body: `{"name":"Outra"}`,
			errs:      map[string]error{"Update": failErr(apperr.Forbidden, readOnlyErrMsg)},
			status:    http.StatusForbidden,
			wantBody:  `{"error":"a coleção \"Loja\" é sincronizada com api/loja.json e é somente leitura: altere o arquivo de origem ou desvincule a coleção"}`,
			wantCalls: []string{"Get c1", updateName},
		},
		{
			name: "atualizar com origem que não existe", handle: (*Handler).Update, method: http.MethodPut, id: "c1", body: `{"origin":"outra"}`,
			errs:      map[string]error{"Update": failErr(apperr.InvalidInput, `origin aceita só "" (confiável) ou "mcp"`)},
			status:    http.StatusBadRequest,
			wantBody:  `{"error":"origin aceita só \"\" (confiável) ou \"mcp\""}`,
			wantCalls: []string{"Get c1", `Update (fetched) "" options={45 false false http2 true  false false} [origin] fromMCP=false`},
		},
		{
			name: "atualizar a que sumiu enquanto o corpo chegava", handle: (*Handler).Update, method: http.MethodPut, id: "c1", body: `{"name":"Outra"}`,
			errs:   map[string]error{"Update": failErr(apperr.NotFound, "atualizar coleção: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"atualizar coleção: não encontrado"}`, wantCalls: []string{"Get c1", updateName},
		},
		{
			name: "atualizar com falha na gravação", handle: (*Handler).Update, method: http.MethodPut, id: "c1", body: `{"name":"Outra"}`,
			errs:   map[string]error{"Update": errors.New(untyped)},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"Get c1", updateName},
		},
		{
			name: "remover a que não existe", handle: (*Handler).Delete, method: http.MethodDelete, id: "nada",
			errs:   map[string]error{"Delete": failErr(apperr.NotFound, "remover coleção: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"remover coleção: não encontrado"}`, wantCalls: []string{"Delete nada"},
		},
		{
			name: "remover com falha do banco", handle: (*Handler).Delete, method: http.MethodDelete, id: "c1",
			errs:   map[string]error{"Delete": failErr(apperr.Internal, "remover coleção: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"Delete c1"},
		},
		{
			name: "árvore da que não existe", handle: (*Handler).Tree, method: http.MethodGet, id: "nada",
			errs:   map[string]error{"Tree": failErr(apperr.NotFound, "buscar coleção: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar coleção: não encontrado"}`, wantCalls: []string{"Tree nada"},
		},
		{
			name: "árvore com falha do banco", handle: (*Handler).Tree, method: http.MethodGet, id: "c1",
			errs:   map[string]error{"Tree": failErr(apperr.Internal, "listar pastas: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"Tree c1"},
		},
		{
			name: "definir nenhuma variável", handle: (*Handler).PatchVariables, method: http.MethodPatch, id: "c1", body: `{"variables":[]}`,
			errs:   map[string]error{"PatchVariables": failErr(apperr.InvalidInput, "informe ao menos uma variável")},
			status: http.StatusBadRequest, wantBody: `{"error":"informe ao menos uma variável"}`, wantCalls: []string{"PatchVariables c1 [] fromMCP=false"},
		},
		{
			name: "tirar a marca de segredo pelo MCP", handle: (*Handler).PatchVariables, method: http.MethodPatch, id: "c1", fromMCP: true,
			body:      `{"variables":[{"key":"a","secret":false}]}`,
			errs:      map[string]error{"PatchVariables": failErr(apperr.Forbidden, "a marca de segredo só pode ser retirada pela interface")},
			status:    http.StatusForbidden,
			wantBody:  `{"error":"a marca de segredo só pode ser retirada pela interface"}`,
			wantCalls: []string{`PatchVariables c1 ["a"] fromMCP=true`},
		},
		{
			name: "definir variáveis na que não existe", handle: (*Handler).PatchVariables, method: http.MethodPatch, id: "nada", body: varsBody,
			errs:   map[string]error{"PatchVariables": failErr(apperr.NotFound, "definir variáveis: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"definir variáveis: não encontrado"}`, wantCalls: []string{`PatchVariables nada ["a"] fromMCP=false`},
		},
		{
			name: "definir variáveis com falha do banco", handle: (*Handler).PatchVariables, method: http.MethodPatch, id: "c1", body: varsBody,
			errs:   map[string]error{"PatchVariables": errors.New(untyped)},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{`PatchVariables c1 ["a"] fromMCP=false`},
		},
		{
			name: "confiar pelo MCP", handle: (*Handler).Trust, method: http.MethodPost, id: "c1", fromMCP: true,
			errs:      map[string]error{"Trust": failErr(apperr.Forbidden, "só a pessoa, pela interface, pode confiar numa coleção criada por um agente")},
			status:    http.StatusForbidden,
			wantBody:  `{"error":"só a pessoa, pela interface, pode confiar numa coleção criada por um agente"}`,
			wantCalls: []string{"Trust c1 fromMCP=true"},
		},
		{
			name: "confiar na que não existe", handle: (*Handler).Trust, method: http.MethodPost, id: "nada",
			errs:   map[string]error{"Trust": failErr(apperr.NotFound, "buscar coleção: não encontrado")},
			status: http.StatusNotFound, wantBody: `{"error":"buscar coleção: não encontrado"}`, wantCalls: []string{"Trust nada fromMCP=false"},
		},
		{
			name: "confiar com falha na gravação", handle: (*Handler).Trust, method: http.MethodPost, id: "c1",
			errs:   map[string]error{"Trust": failErr(apperr.Internal, "confiar na coleção: disco cheio")},
			status: http.StatusInternalServerError, wantBody: `{"error":"erro interno do servidor"}`, wantCalls: []string{"Trust c1 fromMCP=false"},
		},

		{
			name: "criar com corpo malformado", handle: (*Handler).Create, method: http.MethodPost, body: malformedJSON,
			status: http.StatusBadRequest, wantBody: eofErrJSON, wantCalls: []string{"New"},
		},
		{
			name: "criar com campo desconhecido", handle: (*Handler).Create, method: http.MethodPost, body: unknownFieldJSON,
			status: http.StatusBadRequest, wantBody: unknownFieldErrJSON, wantCalls: []string{"New"},
		},
		{
			name: "criar sem corpo", handle: (*Handler).Create, method: http.MethodPost,
			status: http.StatusBadRequest, wantBody: emptyErrJSON, wantCalls: []string{"New"},
		},
		{
			name: "criar com corpo um byte além do teto", handle: (*Handler).Create, method: http.MethodPost,
			body:   atLimit(`{"name":"`, `"}`, handler.MaxRequestBody+1),
			status: http.StatusRequestEntityTooLarge, wantBody: tooLargeErrJSON, wantCalls: []string{"New"},
		},
		{
			name: "criar com o maior corpo que cabe", handle: (*Handler).Create, method: http.MethodPost,
			body:   atLimit(`{"description":"`, `"}`, handler.MaxRequestBody),
			status: http.StatusCreated, wantBody: collectionJSON, wantCalls: []string{"New", createNoName},
		},
		{
			name: "atualizar com corpo malformado", handle: (*Handler).Update, method: http.MethodPut, id: "c1", body: malformedJSON,
			status: http.StatusBadRequest, wantBody: eofErrJSON, wantCalls: []string{"Get c1"},
		},
		{
			name: "atualizar com campo desconhecido", handle: (*Handler).Update, method: http.MethodPut, id: "c1", body: unknownFieldJSON,
			status: http.StatusBadRequest, wantBody: unknownFieldErrJSON, wantCalls: []string{"Get c1"},
		},
		{
			name: "atualizar sem corpo", handle: (*Handler).Update, method: http.MethodPut, id: "c1",
			status: http.StatusBadRequest, wantBody: emptyErrJSON, wantCalls: []string{"Get c1"},
		},
		{
			name: "atualizar com corpo um byte além do teto", handle: (*Handler).Update, method: http.MethodPut, id: "c1",
			body:   atLimit(`{"name":"`, `"}`, handler.MaxRequestBody+1),
			status: http.StatusRequestEntityTooLarge, wantBody: tooLargeErrJSON, wantCalls: []string{"Get c1"},
		},
		{
			name: "atualizar com o maior corpo que cabe", handle: (*Handler).Update, method: http.MethodPut, id: "c1",
			body:      atLimit(`{"description":"`, `"}`, handler.MaxRequestBody),
			status:    http.StatusOK,
			wantBody:  updatedJSON,
			wantCalls: []string{"Get c1", `Update (fetched) "" options={45 false false http2 true  false false} [description] fromMCP=false`},
		},
		{
			name: "definir variáveis com corpo malformado", handle: (*Handler).PatchVariables, method: http.MethodPatch, id: "c1", body: `{"variables":[`,
			status: http.StatusBadRequest, wantBody: eofErrJSON,
		},
		{
			name: "definir variáveis com campo desconhecido", handle: (*Handler).PatchVariables, method: http.MethodPatch, id: "c1", body: unknownFieldJSON,
			status: http.StatusBadRequest, wantBody: unknownFieldErrJSON,
		},
		{
			name: "definir variáveis sem corpo", handle: (*Handler).PatchVariables, method: http.MethodPatch, id: "c1",
			status: http.StatusBadRequest, wantBody: emptyErrJSON,
		},
		{
			name: "definir variáveis com corpo um byte além do teto", handle: (*Handler).PatchVariables, method: http.MethodPatch, id: "c1",
			body:   atLimit(`{"variables":[{"key":"k","value":"`, `"}]}`, handler.MaxRequestBody+1),
			status: http.StatusRequestEntityTooLarge, wantBody: tooLargeErrJSON,
		},
		{
			name: "definir variáveis com o maior corpo que cabe", handle: (*Handler).PatchVariables, method: http.MethodPatch, id: "c1",
			body:   atLimit(`{"variables":[{"key":"k","value":"`, `"}]}`, handler.MaxRequestBody),
			status: http.StatusOK, wantBody: varsJSON, wantCalls: []string{`PatchVariables c1 ["k"] fromMCP=false`},
		},
	})
}
