package portable

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/flow"
	"github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// updateGolden regrava o arquivo dourado: go test ./internal/adapter/outbound/format/portable -run Golden -atualizar
var updateGolden = flag.Bool("atualizar", false, "regrava os arquivos dourados de testdata")

func ptr[T any](v T) *T { return &v }

// fullCollection monta, como o banco a devolveria, uma coleção com tudo o que
// o modelo tem: é o que a ida e volta precisa preservar. Os valores de
// credencial são referências a variáveis, nunca segredos.
func fullCollection() (Source, []*collection.TreeNode) {
	col := &collection.Collection{
		ID: "c1", Name: "Loja", Description: "API da loja",
		Auth: collection.Auth{Type: collection.AuthOAuth2, Params: map[string]string{
			"accessToken": "{{token}}", "grant_type": "client_credentials", "clientSecret": "{{segredo}}",
		}},
		Headers: []shared.KeyValue{{Key: "X-Loja", Value: "1", Enabled: true}},
		Variables: []shared.KeyValue{
			{Key: "host", Value: "http://loja", Enabled: true},
			{Key: "segredo", Value: "{{vem-do-ambiente}}", Enabled: true, Secret: true, Description: "chave do cliente"},
		},
		Options: collection.RunOptions{TimeoutSeconds: 7, FollowRedirects: false, SkipTLSVerify: true, HTTPVersion: "http2", CookieJar: true},
		Scripts: script.Scripts{PreRequest: "pm.variables.set('a', 1)", Test: "pm.test('ok', () => {})"},
	}
	folder := &collection.Folder{
		ID: "f1", CollectionID: "c1", Name: "Pedidos", Description: "tudo de pedidos",
		Headers: []shared.KeyValue{{Key: "X-Pasta", Value: "p", Enabled: false}},
		Auth: collection.Auth{Type: collection.AuthDigest, Username: "{{u}}", Password: "{{s}}",
			Params: map[string]string{"algorithm": "MD5", "realm": "loja"}},
		Scripts: script.Scripts{Test: "pm.expect(1).to.equal(1)"}, Position: 2,
	}
	sub := &collection.Folder{ID: "f2", CollectionID: "c1", ParentID: ptr("f1"), Name: "Antigos", Position: 1}
	root := &collection.Request{
		ID: "r1", CollectionID: "c1", Name: "Buscar pedido", Description: "Consulta um pedido.",
		Method: "POST", URL: "{{host}}/lojas/:loja/graphql",
		Headers:       []shared.KeyValue{{Key: "Accept", Value: "application/json", Enabled: true}},
		Query:         []shared.KeyValue{{Key: "q", Value: "1", Enabled: true, Description: "busca"}},
		PathVariables: []shared.KeyValue{{Key: "loja", Value: "42", Enabled: true, Description: "id da loja"}},
		Cookies:       []shared.KeyValue{{Key: "sessao", Value: "{{sessao}}", Enabled: true}},
		Body: collection.Body{Mode: collection.BodyGraphQL, GraphQL: &collection.GraphQLBody{
			Query: "query P($id: ID!) { pedido(id: $id) { total } }", Variables: `{"id": {{pedidoId}}}`, OperationName: "P",
		}},
		Auth:    collection.Auth{Type: collection.AuthAPIKey, Key: "X-Chave", APIValue: "{{chave}}", In: "header"},
		Options: collection.RequestOptions{TimeoutSeconds: ptr(3), FollowRedirects: ptr(true)},
		Scripts: script.Scripts{PreRequest: "console.log('antes')"},
		Examples: []collection.Example{{
			ID: "ex-interno", Name: "achado", Status: 200, StatusText: "OK",
			Headers: []shared.KeyValue{{Key: "Content-Type", Value: "application/json", Enabled: true}},
			Body:    `{"total": 10}`, Language: "json", Method: "POST", URL: "http://loja/lojas/42/graphql",
		}},
		Position: 1,
	}
	upload := &collection.Request{
		ID: "r2", CollectionID: "c1", FolderID: ptr("f1"), Name: "Enviar anexo", Method: "PUT", URL: "{{host}}/anexos",
		Body: collection.Body{Mode: collection.BodyMultipart, Fields: []collection.BodyField{
			{Key: "meta", Value: `{"a":1}`, ContentType: "application/json", Enabled: true},
			{Key: "arquivo", Type: collection.FieldFile, FileID: "f-123", Enabled: true},
		}},
		Auth: collection.Auth{Type: collection.AuthInherit}, Position: 2,
	}
	old := &collection.Request{
		ID: "r3", CollectionID: "c1", FolderID: ptr("f2"), Name: "Listar", Method: "GET", URL: "{{host}}/velhos",
		Auth: collection.Auth{Type: collection.AuthNone}, Position: 1,
	}
	for _, r := range []*collection.Request{root, upload, old} {
		r.Normalize()
	}
	for _, f := range []*collection.Folder{folder, sub} {
		f.Normalize()
	}

	src := Source{
		Collection: col,
		Folders:    []*collection.Folder{folder, sub},
		Requests:   []*collection.Request{root, upload, old},
		Environments: []*environment.Environment{{ID: "e1", CollectionID: "c1", Name: "prod",
			Variables: []shared.KeyValue{{Key: "host", Value: "https://loja", Enabled: true}}}},
		Mocks: []*mock.Mock{{ID: "m1", CollectionID: "c1", Name: "listar", Method: "GET", Path: "/velhos",
			Status: 200, Body: "[]", ContentType: "application/json", Enabled: true},
			{ID: "m2", CollectionID: "c1", Name: "criar", Method: "POST", Path: "/velhos", Status: 200,
				ContentType: "application/json", Kind: mock.MockKindCode,
				Code: "function handle(req, ctx) {\n  ctx.state.velhos.push(req.body)\n  return {status: 201, body: req.body}\n}"}},
		MockSeed: `{"velhos":[]}`,
		Flows: []*flow.Flow{{ID: "fl1", CollectionID: "c1", Name: "Comprar", Steps: []flow.FlowStep{
			{RequestID: "r1", Captures: []flow.FlowCapture{{Var: "id", From: "body", Path: "dados.id"}}},
			{RequestID: "r3", Name: "Conferir", DelayMS: 5},
			{RequestID: "sumiu"},
		}}},
	}
	// A ordem da tela: requisição, pasta, e dentro da pasta subpasta antes da
	// requisição. Export a segue, não a reinventa.
	tree := []*collection.TreeNode{
		{ID: "r1", Type: TypeRequest},
		{ID: "f1", Type: TypeFolder, Children: []*collection.TreeNode{
			{ID: "f2", Type: TypeFolder, Children: []*collection.TreeNode{{ID: "r3", Type: TypeRequest}}},
			{ID: "r2", Type: TypeRequest},
		}},
	}
	return src, tree
}

// requestWithoutIdentity apaga o que é do banco e não do conteúdo: ids, coleção, pai,
// posição e datas.
func requestWithoutIdentity(r collection.Request) collection.Request {
	r.ID, r.CollectionID, r.FolderID, r.Position = "", "", nil, 0
	r.CreatedAt, r.UpdatedAt = shared.Timestamp{}, shared.Timestamp{}
	for i := range r.Examples {
		r.Examples[i].ID = ""
	}
	return r
}

func folderWithoutIdentity(f collection.Folder) collection.Folder {
	f.ID, f.CollectionID, f.ParentID, f.Position = "", "", nil, 0
	f.CreatedAt, f.UpdatedAt = shared.Timestamp{}, shared.Timestamp{}
	return f
}

// TestRoundTripPreservesEverything é o teste central do formato: exportar, gravar em
// JSON, detectar, ler e converter de volta devolve a mesma coleção — com os
// campos da versão 2 inclusive.
func TestRoundTripPreservesEverything(t *testing.T) {
	src, tree := fullCollection()
	file, err := json.Marshal(Export(src, tree))
	if err != nil {
		t.Fatal(err)
	}

	d, err := Detect(file)
	if err != nil || d.Kind != KindResqui {
		t.Fatalf("Detect = %+v, %v", d.Kind, err)
	}
	doc, err := Decode(d.Document)
	if err != nil {
		t.Fatal(err)
	}
	if warnings, err := Validate(doc); err != nil || len(warnings) != 0 {
		t.Fatalf("Validate = %+v, %v", warnings, err)
	}
	if doc.Format != Format {
		t.Errorf("format = %q, quer %q", doc.Format, Format)
	}

	col := doc.ToCollection()
	want := *src.Collection
	want.ID = ""
	if !reflect.DeepEqual(col, want) {
		t.Errorf("coleção:\n got %+v\nquer %+v", col, want)
	}

	if len(doc.Items) != 2 || doc.Items[0].Name != "Buscar pedido" || doc.Items[1].Name != "Pedidos" {
		t.Fatalf("raiz = %+v", doc.Items)
	}
	if got := requestWithoutIdentity(doc.Items[0].ToRequest()); !reflect.DeepEqual(got, requestWithoutIdentity(*src.Requests[0])) {
		t.Errorf("requisição da raiz:\n got %+v\nquer %+v", got, requestWithoutIdentity(*src.Requests[0]))
	}
	folder := doc.Items[1]
	if got := folderWithoutIdentity(folder.ToFolder()); !reflect.DeepEqual(got, folderWithoutIdentity(*src.Folders[0])) {
		t.Errorf("pasta:\n got %+v\nquer %+v", got, folderWithoutIdentity(*src.Folders[0]))
	}
	if len(folder.Children) != 2 || folder.Children[0].Name != "Antigos" || folder.Children[1].Name != "Enviar anexo" {
		t.Fatalf("filhos da pasta = %+v", folder.Children)
	}
	if got := folderWithoutIdentity(folder.Children[0].ToFolder()); !reflect.DeepEqual(got, folderWithoutIdentity(*src.Folders[1])) {
		t.Errorf("subpasta:\n got %+v\nquer %+v", got, folderWithoutIdentity(*src.Folders[1]))
	}
	if got := requestWithoutIdentity(folder.Children[1].ToRequest()); !reflect.DeepEqual(got, requestWithoutIdentity(*src.Requests[1])) {
		t.Errorf("requisição da pasta:\n got %+v\nquer %+v", got, requestWithoutIdentity(*src.Requests[1]))
	}
	if got := requestWithoutIdentity(folder.Children[0].Children[0].ToRequest()); !reflect.DeepEqual(got, requestWithoutIdentity(*src.Requests[2])) {
		t.Errorf("requisição da subpasta:\n got %+v\nquer %+v", got, requestWithoutIdentity(*src.Requests[2]))
	}

	if len(doc.Environments) != 1 || doc.Environments[0].ToEnvironment().Variables[0].Value != "https://loja" {
		t.Errorf("ambientes = %+v", doc.Environments)
	}
	if len(doc.Mocks) != 2 || doc.Mocks[0].ToMock().Path != "/velhos" || doc.Mocks[0].ToMock().IsCode() {
		t.Errorf("mocks = %+v", doc.Mocks)
	}
	// O mock com código volta com o código, e o estado inicial com ele.
	if m := doc.Mocks[1].ToMock(); !m.IsCode() || m.Code != src.Mocks[1].Code || m.Enabled {
		t.Errorf("mock com código = %+v", m)
	}
	if doc.MockSeed != src.MockSeed {
		t.Errorf("mockSeed = %q, quer %q", doc.MockSeed, src.MockSeed)
	}
	// O passo cuja requisição sumiu fica de fora; os outros apontam pelo caminho.
	steps := doc.Flows[0].Steps
	if len(steps) != 2 || steps[0].Request != "Buscar pedido" || steps[1].Request != "Pedidos/Antigos/Listar" {
		t.Errorf("passos = %+v", steps)
	}
	if steps[0].Captures[0].Var != "id" || steps[1].DelayMS != 5 {
		t.Errorf("passos perderam detalhes: %+v", steps)
	}
}

// TestHTTPVersionRoundTrip: o formato próprio leva a versão como está, na
// coleção e na sobrescrita da requisição, sem perder nenhuma no caminho.
func TestHTTPVersionRoundTrip(t *testing.T) {
	for _, version := range []string{collection.HTTPVersionAuto, collection.HTTPVersion11, collection.HTTPVersion2, collection.HTTPVersion3} {
		t.Run(version, func(t *testing.T) {
			src, tree := fullCollection()
			src.Collection.Options.HTTPVersion = version
			src.Requests[0].Options.HTTPVersion = &version

			file, err := json.Marshal(Export(src, tree))
			if err != nil {
				t.Fatal(err)
			}
			doc, err := Decode(file)
			if err != nil {
				t.Fatal(err)
			}
			if warnings, err := Validate(doc); err != nil || len(warnings) != 0 {
				t.Fatalf("Validate = %+v, %v", warnings, err)
			}
			if got := doc.ToCollection().Options.HTTPVersion; got != version {
				t.Errorf("coleção = %q, quer %q", got, version)
			}
			if got := doc.Items[0].ToRequest().Options.HTTPVersion; got == nil || *got != version {
				t.Errorf("requisição = %v, quer %q", got, version)
			}
		})
	}
}

// TestExportOmitsInternalIDs: o arquivo é para outra instância, onde os ids
// daqui não significam nada.
func TestExportOmitsInternalIDs(t *testing.T) {
	src, tree := fullCollection()
	file, err := json.Marshal(Export(src, tree))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{`"c1"`, `"f1"`, `"f2"`, `"r1"`, `"r2"`, `"ex-interno"`, `"e1"`, `"m1"`, `"m2"`, `"fl1"`} {
		if bytes.Contains(file, []byte(id)) {
			t.Errorf("o arquivo leva o id interno %s", id)
		}
	}
	if src.Requests[0].Examples[0].ID != "ex-interno" {
		t.Error("Export não pode alterar a requisição de origem")
	}
}

// TestExportFollowsTreeOrder: Export não ordena nada — a ordem é a da
// árvore que recebe, e nó que não está nas listas é ignorado.
func TestExportFollowsTreeOrder(t *testing.T) {
	src, _ := fullCollection()
	tree := []*collection.TreeNode{
		{ID: "r3", Type: TypeRequest},
		{ID: "fantasma", Type: TypeFolder},
		{ID: "r1", Type: TypeRequest},
		{ID: "f2", Type: TypeFolder},
	}
	names := []string{}
	for _, n := range Export(src, tree).Items {
		names = append(names, n.Name)
	}
	if got := strings.Join(names, ","); got != "Listar,Buscar pedido,Antigos" {
		t.Errorf("ordem = %s", got)
	}
}

func TestRequestPaths(t *testing.T) {
	src, _ := fullCollection()
	orphan := &collection.Request{ID: "r4", Name: "Solta", FolderID: ptr("nao-existe")}
	paths := RequestPaths(src.Folders, append(src.Requests, orphan))
	want := map[string]string{
		"r1": "Buscar pedido", "r2": "Pedidos/Enviar anexo",
		"r3": "Pedidos/Antigos/Listar", "r4": "Solta",
	}
	if !reflect.DeepEqual(paths, want) {
		t.Errorf("caminhos = %v, quer %v", paths, want)
	}

	// Um ciclo não deveria existir no banco; se existir, a subida termina.
	a := &collection.Folder{ID: "a", Name: "A", ParentID: ptr("b")}
	b := &collection.Folder{ID: "b", Name: "B", ParentID: ptr("a")}
	RequestPaths([]*collection.Folder{a, b}, []*collection.Request{{ID: "x", Name: "X", FolderID: ptr("a")}})
}

func TestCountNodes(t *testing.T) {
	src, tree := fullCollection()
	if folders, reqs := CountNodes(Export(src, tree).Items); folders != 2 || reqs != 3 {
		t.Errorf("contagem = %d pastas, %d requisições", folders, reqs)
	}
}

// TestGoldenFormat fixa a forma do resqui/collection@2: um nome de campo
// trocado sem querer quebra este teste, e não os arquivos que já existem.
func TestGoldenFormat(t *testing.T) {
	src, tree := fullCollection()
	got, err := json.MarshalIndent(Export(src, tree), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	const file = "testdata/exportado.resqui.json"
	if *updateGolden {
		if err := os.WriteFile(file, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("ler o arquivo dourado (gere com -atualizar): %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("a exportação mudou de forma; confira e regrave com -atualizar:\n%s", got)
	}
}
