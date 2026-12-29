package postman

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// updateGolden regrava os arquivos dourados: go test ./internal/postman -run Dourado -atualizar
var updateGolden = flag.Bool("atualizar", false, "regrava os arquivos dourados de testdata")

func ptr[T any](v T) *T { return &v }

// authWith monta uma auth pelos nomes de parâmetro do Postman.
func authWith(typ string, params ...string) *collection.Auth {
	a := collection.Auth{Type: typ}
	for i := 0; i+1 < len(params); i += 2 {
		a.SetParam(params[i], params[i+1])
	}
	return &a
}

// richCollection é uma árvore com tudo o que a Collection v2.1 representa sem
// perda: é o que a ida e volta precisa devolver igual. Os valores de
// credencial são referências a variáveis, nunca segredos.
func richCollection() portable.Collection {
	opts := collection.DefaultRunOptions()
	opts.FollowRedirects = false
	opts.CookieJar = true
	opts.HTTPVersion = collection.HTTPVersion2
	return portable.Collection{
		Format:      portable.Format,
		Name:        "Loja <API> & cia",
		Description: "API de pedidos.\n\nCom **Markdown**.",
		Auth:        authWith(collection.AuthBearer, "token", "{{token}}"),
		Variables: []shared.KeyValue{
			{Key: "baseUrl", Value: "https://api.exemplo.test:8443/v1", Enabled: true, Description: "raiz"},
			{Key: "senha", Value: "{{cofre}}", Enabled: true, Secret: true},
			{Key: "antiga", Value: "x", Enabled: false},
		},
		Options: &opts,
		Scripts: script.Scripts{PreRequest: "pm.variables.set('agora', Date.now());", Test: "console.log('fim');"},
		Items: []portable.Node{
			{
				Type: portable.TypeFolder, Name: "Admin", Description: "Rotas restritas.",
				Auth:    authWith(collection.AuthBasic, "username", "{{adminUser}}", "password", "{{adminPass}}"),
				Scripts: script.Scripts{PreRequest: "console.log('pasta Admin');"},
				Children: []portable.Node{
					{
						Type: portable.TypeRequest, Name: "Criar pedido", Description: "Cria um pedido.",
						Method: "POST", URL: "{{baseUrl}}/lojas/:loja/pedidos",
						Headers: []shared.KeyValue{
							{Key: "X-Trace", Value: "{{$guid}}", Enabled: true},
							{Key: "X-Debug", Value: "1", Enabled: false, Description: "só em teste"},
						},
						Query: []shared.KeyValue{
							{Key: "detalhe", Value: "true", Enabled: true},
							{Key: "pagina", Value: "", Enabled: false},
						},
						PathVariables: []shared.KeyValue{{Key: "loja", Value: "42", Description: "id da loja", Enabled: true}},
						Body:          &collection.Body{Mode: collection.BodyRaw, RawType: "json", Raw: "{\n  \"item\": 42,\n  \"quando\": \"{{$isoTimestamp}}\"\n}"},
						Auth:          &collection.Auth{Type: collection.AuthInherit},
						Scripts:       script.Scripts{Test: "pm.test('criado', function () {\n    pm.response.to.have.status(201);\n});"},
						Options:       &collection.RequestOptions{FollowRedirects: ptr(true), SkipTLSVerify: ptr(true)},
						Examples: []collection.Example{{
							Name: "Pedido criado", Status: 201, StatusText: "Created",
							Headers:  []shared.KeyValue{{Key: "Content-Type", Value: "application/json", Enabled: true}},
							Body:     "{\"id\": 1001}",
							Language: "json", Method: "POST", URL: "{{baseUrl}}/lojas/42/pedidos?detalhe=true",
						}},
					},
					{Type: portable.TypeFolder, Name: "Vazia", Auth: &collection.Auth{Type: collection.AuthNone}},
				},
			},
			{
				Type: portable.TypeRequest, Name: "Saúde (sem auth)", Method: "GET",
				URL: "{{baseUrl}}/health", Auth: &collection.Auth{Type: collection.AuthNone},
				Body: &collection.Body{Mode: collection.BodyNone},
			},
			{
				Type: portable.TypeRequest, Name: "Consulta GraphQL", Method: "POST", URL: "https://api.exemplo.test/graphql",
				Body: &collection.Body{Mode: collection.BodyGraphQL, GraphQL: &collection.GraphQLBody{
					Query: "query P($id: ID!) { pedido(id: $id) { total } }", Variables: "{ \"id\": {{pedidoId}} }", OperationName: "P",
				}},
				Auth:    authWith(collection.AuthAPIKey, "key", "X-Chave", "value", "{{chave}}", "in", "query"),
				Options: &collection.RequestOptions{HTTPVersion: ptr(collection.HTTPVersion11), CookieJar: ptr(false)},
			},
			{
				Type: portable.TypeRequest, Name: "Formulários", Method: "PUT", URL: "http://localhost:3000/form#topo",
				Body: &collection.Body{Mode: collection.BodyMultipart, Fields: []collection.BodyField{
					{Key: "nome", Value: "a&b<c>", Enabled: true, Description: "texto"},
					{Key: "meta", Value: "{}", ContentType: "application/json", Enabled: true},
					{Key: "foto", Type: collection.FieldFile, Enabled: false},
				}},
				Auth: authWith(collection.AuthDigest, "username", "{{u}}", "password", "{{p}}", "algorithm", "SHA-256", "disableRetryRequest", "true"),
			},
			{
				Type: portable.TypeRequest, Name: "Login", Method: "POST", URL: "{{baseUrl}}/login",
				Body: &collection.Body{Mode: collection.BodyForm, Fields: []collection.BodyField{
					{Key: "grant_type", Value: "password", Enabled: true},
					{Key: "escopo", Value: "tudo", Enabled: false},
				}},
				Auth: authWith(collection.AuthOAuth2, "accessToken", "{{at}}", "addTokenTo", "header", "headerPrefix", "Token",
					"useBrowser", "false", "tokenRequestParams", `[{"key":"audience","value":"x","enabled":true,"send_as":"request_body"}]`),
			},
			{
				Type: portable.TypeRequest, Name: "Binário", Method: "POST", URL: "{{baseUrl}}/upload",
				Body: &collection.Body{Mode: collection.BodyBinary},
				Auth: authWith(collection.AuthEdgeGrid, "accessToken", "{{a}}", "clientToken", "{{c}}", "clientSecret", "{{s}}",
					"maxBodySize", "131072", "headersToSign", `["x-a","x-b"]`),
			},
		},
	}
}

// treeNode é a forma comparável de uma árvore portátil: cada nó pelo que vira
// no banco (ToFolder, ToRequest), que é o que importa preservar.
type treeNode struct {
	Type     string
	Folder   *collection.Folder
	Request  *collection.Request
	Children []treeNode
}

func comparableTree(nodes []portable.Node) []treeNode {
	out := make([]treeNode, 0, len(nodes))
	for _, n := range nodes {
		a := treeNode{Type: n.Type}
		if n.Type == portable.TypeFolder {
			f := n.ToFolder()
			a.Folder = &f
			a.Children = comparableTree(n.Children)
		} else {
			r := n.ToRequest()
			a.Request = &r
		}
		out = append(out, a)
	}
	return out
}

func exportCollection(t *testing.T, c portable.Collection, opts ExportOptions) ([]byte, []portable.Warning) {
	t.Helper()
	b, ws, err := Export(c, opts)
	if err != nil {
		t.Fatalf("exportar: %v", err)
	}
	if ws == nil {
		t.Fatal("a lista de avisos não pode ser nula")
	}
	return b, ws
}

// TestExportRoundTrip é o teste central: exportar para o Postman e importar
// de volta devolve a mesma coleção, para tudo o que o formato representa.
func TestExportRoundTrip(t *testing.T) {
	original := richCollection()
	b, _ := exportCollection(t, original, ExportOptions{ID: "c1"})
	got, ws := importCollection(t, b)

	if got.Name != original.Name || got.Description != original.Description {
		t.Errorf("nome/descrição = %q / %q", got.Name, got.Description)
	}
	if !reflect.DeepEqual(got.ToCollection(), original.ToCollection()) {
		t.Errorf("coleção mudou:\nfoi   %+v\nvoltou %+v", original.ToCollection(), got.ToCollection())
	}
	before, after := comparableTree(original.Items), comparableTree(got.Items)
	if !reflect.DeepEqual(before, after) {
		a, _ := json.MarshalIndent(before, "", " ")
		d, _ := json.MarshalIndent(after, "", " ")
		t.Errorf("árvore mudou na ida e volta:\nfoi:\n%s\nvoltou:\n%s", a, d)
	}
	// Os únicos avisos da volta são os dos arquivos, que não viajam.
	for _, w := range ws {
		if w.Code != CodeFileMissing {
			t.Errorf("aviso inesperado na volta: %+v", w)
		}
	}
}

func TestExportGoldenFile(t *testing.T) {
	got, _ := exportCollection(t, richCollection(), ExportOptions{ID: "c1", FileName: func(id string) string { return "foto.png" }})
	file := "testdata/exportado.postman_collection.json"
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

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// TestExportMinimumShape confere o que as ferramentas do Postman exigem ou
// sempre encontram num arquivo do aplicativo.
func TestExportMinimumShape(t *testing.T) {
	b, _ := exportCollection(t, richCollection(), ExportOptions{ID: "c1"})
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatalf("o arquivo não é JSON: %v", err)
	}
	info := doc["info"].(map[string]any)
	if info["schema"] != SchemaV21 {
		t.Errorf("schema = %v", info["schema"])
	}
	id, _ := info["_postman_id"].(string)
	if !uuidPattern.MatchString(id) {
		t.Errorf("_postman_id = %q, quer um UUID v4", id)
	}
	if _, ok := info["_exporter_id"]; ok {
		t.Error("o arquivo não pode levar dado de conta")
	}
	// O mesmo id para a mesma coleção; outro para outra.
	b2, _ := exportCollection(t, richCollection(), ExportOptions{ID: "c1"})
	b3, _ := exportCollection(t, richCollection(), ExportOptions{ID: "c2"})
	if !bytes.Equal(b, b2) {
		t.Error("duas exportações da mesma coleção deveriam ser idênticas")
	}
	if bytes.Equal(b, b3) {
		t.Error("coleções diferentes deveriam ter _postman_id diferente")
	}

	var visit func(items []any)
	visit = func(items []any) {
		for _, x := range items {
			item := x.(map[string]any)
			if children, ok := item["item"]; ok {
				list, ok := children.([]any)
				if !ok {
					t.Errorf("pasta %v com item que não é lista: %v", item["name"], children)
				}
				visit(list)
				continue
			}
			req := item["request"].(map[string]any)
			if _, ok := req["header"].([]any); !ok {
				t.Errorf("%v: header deveria ser sempre lista", item["name"])
			}
			if _, ok := item["response"].([]any); !ok {
				t.Errorf("%v: response deveria ser sempre lista", item["name"])
			}
			u := req["url"].(map[string]any)
			if _, ok := u["raw"].(string); !ok {
				t.Errorf("%v: url sem raw", item["name"])
			}
			if _, ok := u["host"].([]any); !ok {
				t.Errorf("%v: url sem os componentes", item["name"])
			}
		}
	}
	visit(doc["item"].([]any))

	// A pasta vazia sai com "item": [].
	if !strings.Contains(string(b), "\"name\": \"Vazia\",\n\t\t\t\t\t\"item\": [],") {
		t.Errorf("pasta vazia deveria sair com item: []:\n%s", b)
	}
	// Auth em lista, com o tipo de cada atributo derivado do valor.
	if !strings.Contains(string(b), `"key": "useBrowser",`+"\n\t\t\t\t\t\t\t\"value\": false,\n\t\t\t\t\t\t\t\"type\": \"boolean\"") {
		t.Errorf("booleano do OAuth 2.0 deveria sair como booleano:\n%s", b)
	}
	// Sem escapar <, > e &.
	if !strings.Contains(string(b), "Loja <API> & cia") {
		t.Error("o JSON não deveria escapar <, > e &")
	}
}

func TestExportMaterializesInheritedHeaders(t *testing.T) {
	c := portable.Collection{
		Name:    "H",
		Headers: []shared.KeyValue{{Key: "X-App", Value: "1", Enabled: true}, {Key: "X-Off", Value: "0"}},
		Items: []portable.Node{{
			Type: portable.TypeFolder, Name: "P",
			Headers: []shared.KeyValue{{Key: "x-app", Value: "2", Enabled: true}, {Key: "X-Pasta", Value: "p", Enabled: true}},
			Children: []portable.Node{{
				Type: portable.TypeRequest, Name: "R", Method: "GET", URL: "http://x",
				Headers: []shared.KeyValue{{Key: "X-PASTA", Value: "da requisição", Enabled: false}},
			}},
		}},
	}
	b, ws := exportCollection(t, c, ExportOptions{})
	got, _ := importCollection(t, b)
	r := find(t, got.Items, "P", "R")
	want := []shared.KeyValue{
		{Key: "x-app", Value: "2", Enabled: true},
		{Key: "X-PASTA", Value: "da requisição", Enabled: false},
	}
	if !reflect.DeepEqual(r.Headers, want) {
		t.Errorf("headers materializados = %+v, quer %+v", r.Headers, want)
	}
	if _, ok := warningAt(ws, CodeExportHeadersInherited, ""); !ok {
		t.Errorf("faltou o aviso de headers herdados: %+v", ws)
	}
}

func TestExportCookiesBecomeHeader(t *testing.T) {
	c := portable.Collection{Name: "C", Items: []portable.Node{{
		Type: portable.TypeRequest, Name: "R", Method: "GET", URL: "http://x",
		Cookies: []shared.KeyValue{{Key: "a", Value: "1", Enabled: true}, {Key: "b", Value: "2", Enabled: true}, {Key: "c", Value: "3"}},
	}}}
	b, ws := exportCollection(t, c, ExportOptions{})
	got, _ := importCollection(t, b)
	h := got.Items[0].Headers
	if len(h) != 1 || h[0].Key != "Cookie" || h[0].Value != "a=1; b=2" {
		t.Errorf("header Cookie = %+v", h)
	}
	w, ok := warningAt(ws, CodeExportCookies, "R")
	if !ok || !strings.Contains(w.Message, "1 desligado ficou de fora") {
		t.Errorf("aviso dos cookies = %+v", ws)
	}
}

func TestExportWarnsWhatIsLeftOut(t *testing.T) {
	opts := collection.DefaultRunOptions()
	opts.TimeoutSeconds = 90
	c := portable.Collection{
		Name: "F", Options: &opts,
		Environments: []portable.Environment{{Name: "Local"}},
		Mocks:        []portable.Mock{{Name: "m"}},
		Services:     []portable.Service{{Name: "s"}},
		Flows:        []portable.Flow{{Name: "f"}},
		Items: []portable.Node{{
			Type: portable.TypeRequest, Name: "R", Method: "POST", URL: "http://x",
			Options: &collection.RequestOptions{TimeoutSeconds: ptr(5)},
			Body:    &collection.Body{Mode: collection.BodyBinary, FileID: "f1"},
		}},
	}
	_, ws := exportCollection(t, c, ExportOptions{})
	for _, want := range []struct{ code, path string }{
		{CodeExportTimeout, ""}, {CodeExportTimeout, "R"}, {CodeExportEnvironments, ""},
		{CodeExportMocks, ""}, {CodeExportServices, ""}, {CodeExportFlows, ""}, {CodeExportFileContent, ""},
	} {
		if _, ok := warningAt(ws, want.code, want.path); !ok {
			t.Errorf("faltou o aviso %s em %q: %+v", want.code, want.path, ws)
		}
	}
}

// TestExportHTTP3AsAuto: o Postman não tem HTTP/3 e recusaria o
// envio com um valor desconhecido. O arquivo sai com a automática, e o aviso
// diz onde a versão se perdeu.
func TestExportHTTP3AsAuto(t *testing.T) {
	type behavior struct {
		ProtocolVersion *string `json:"protocolVersion"`
	}
	cases := []struct {
		name   string
		colVer string
		reqVer *string
		// wantCol e wantReq são o protocolVersion no arquivo; nil é
		// a chave ausente.
		wantCol, wantReq *string
		wantWarnings     []string
	}{
		{"nas duas", collection.HTTPVersion3, ptr(collection.HTTPVersion3), nil, ptr("auto"), []string{"", "P/R"}},
		{"só na coleção", collection.HTTPVersion3, nil, nil, nil, []string{""}},
		// Sem o auto escrito, a requisição herdaria o HTTP/2 da coleção.
		{"requisição sobre coleção em HTTP/2", collection.HTTPVersion2, ptr(collection.HTTPVersion3), ptr("http2"), ptr("auto"), []string{"P/R"}},
		{"requisição em HTTP/2 sobre coleção em HTTP/3", collection.HTTPVersion3, ptr(collection.HTTPVersion2), nil, ptr("http2"), []string{""}},
		{"nenhuma", collection.HTTPVersionAuto, ptr(collection.HTTPVersion11), nil, ptr("http1"), nil},
	}
	for _, cs := range cases {
		t.Run(cs.name, func(t *testing.T) {
			opts := collection.DefaultRunOptions()
			opts.HTTPVersion = cs.colVer
			b, ws := exportCollection(t, portable.Collection{
				Name: "V", Options: &opts,
				Items: []portable.Node{{Type: portable.TypeFolder, Name: "P", Children: []portable.Node{{
					Type: portable.TypeRequest, Name: "R", Method: "GET", URL: "https://x",
					Options: &collection.RequestOptions{HTTPVersion: cs.reqVer},
				}}}},
			}, ExportOptions{})

			var doc struct {
				Behavior behavior `json:"protocolProfileBehavior"`
				Item     []struct {
					Item []struct {
						Behavior behavior `json:"protocolProfileBehavior"`
					} `json:"item"`
				} `json:"item"`
			}
			if err := json.Unmarshal(b, &doc); err != nil {
				t.Fatal(err)
			}
			if got := doc.Behavior.ProtocolVersion; !reflect.DeepEqual(got, cs.wantCol) {
				t.Errorf("protocolVersion da coleção errado:\n%s", b)
			}
			if got := doc.Item[0].Item[0].Behavior.ProtocolVersion; !reflect.DeepEqual(got, cs.wantReq) {
				t.Errorf("protocolVersion da requisição errado:\n%s", b)
			}
			var paths []string
			for _, a := range ws {
				if a.Code == CodeExportHTTPVersion {
					paths = append(paths, a.Path)
				}
			}
			slices.Sort(paths)
			if !slices.Equal(paths, cs.wantWarnings) {
				t.Errorf("avisos em %q, quer em %q: %+v", paths, cs.wantWarnings, ws)
			}
		})
	}
}

// TestExportGETWithBody: o Postman descarta o corpo de um GET; o Resqui o
// envia. A exportação liga disableBodyPruning, e a volta não avisa.
func TestExportGETWithBody(t *testing.T) {
	c := portable.Collection{Name: "G", Items: []portable.Node{{
		Type: portable.TypeRequest, Name: "Busca", Method: "GET", URL: "http://x/busca",
		Body: &collection.Body{Mode: collection.BodyRaw, RawType: "json", Raw: `{"q":1}`},
	}}}
	b, _ := exportCollection(t, c, ExportOptions{})
	if !strings.Contains(string(b), `"disableBodyPruning": true`) {
		t.Errorf("faltou disableBodyPruning:\n%s", b)
	}
	_, ws := importCollection(t, b)
	if _, ok := warningAt(ws, CodeBodyPruned, "Busca"); ok {
		t.Errorf("com disableBodyPruning, a volta não deveria avisar: %+v", ws)
	}

	// Sem a chave, a importação avisa.
	without := []byte(`{"info":{"name":"G"},"item":[{"name":"Busca","request":{"method":"GET","url":"http://x",
		"body":{"mode":"raw","raw":"{}"}}}]}`)
	_, ws = importCollection(t, without)
	if _, ok := warningAt(ws, CodeBodyPruned, "Busca"); !ok {
		t.Errorf("faltou o aviso de corpo em GET: %+v", ws)
	}
}
