package postman

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// richRequest tem tudo o que pm.request carrega.
func richRequest() collection.Request {
	r := collection.Request{
		Description: "Cria um pedido.",
		Method:      "POST",
		URL:         "{{baseUrl}}/lojas/:loja/pedidos#topo",
		Headers: []shared.KeyValue{
			{Key: "X-Trace", Value: "{{$guid}}", Enabled: true},
			{Key: "X-Debug", Value: "1", Description: "desligado", Enabled: false},
		},
		Query: []shared.KeyValue{
			{Key: "detalhe", Value: "true", Enabled: true},
			{Key: "pagina", Value: "2", Enabled: false},
		},
		PathVariables: []shared.KeyValue{{Key: "loja", Value: "42", Enabled: true}},
		Body: collection.Body{Mode: collection.BodyMultipart, Fields: []collection.BodyField{
			{Key: "nome", Value: "x", Enabled: true},
			{Key: "foto", Type: collection.FieldFile, FileID: "abc123", ContentType: "image/png", Enabled: true},
		}},
		Auth: *authWith(collection.AuthHawk, "authId", "i", "authKey", "{{k}}", "algorithm", "sha256", "includePayloadHash", "true"),
	}
	r.Normalize()
	return r
}

// TestRequestJSONRoundTrip: RequestFromJSON(RequestToJSON(r)) devolve r, com
// a referência ao arquivo enviado inclusive.
func TestRequestJSONRoundTrip(t *testing.T) {
	cases := map[string]collection.Request{"rica": richRequest()}
	binary := collection.Request{Method: "PUT", URL: "http://h/up", Body: collection.Body{Mode: collection.BodyBinary, FileID: "f9"}}
	binary.Normalize()
	cases["binário"] = binary
	gql := collection.Request{Method: "POST", URL: "http://h/gql", Auth: collection.Auth{Type: collection.AuthNone},
		Body: collection.Body{Mode: collection.BodyGraphQL, GraphQL: &collection.GraphQLBody{Query: "{ a }", Variables: `{"x": {{x}}}`}}}
	gql.Normalize()
	cases["graphql"] = gql

	for name, r := range cases {
		t.Run(name, func(t *testing.T) {
			b, err := RequestToJSON(r)
			if err != nil {
				t.Fatal(err)
			}
			got, ws, err := RequestFromJSON(b)
			if err != nil {
				t.Fatal(err)
			}
			if len(ws) != 0 {
				t.Errorf("avisos inesperados: %+v", ws)
			}
			if !reflect.DeepEqual(got, r) {
				t.Errorf("ida e volta:\nfoi    %+v\nvoltou %+v\njson %s", r, got, b)
			}
		})
	}
}

// TestRequestToJSONShape confere o formato de pm.request.toJSON(): url como
// objeto com raw (só os parâmetros ligados), query completa e variable.
func TestRequestToJSONShape(t *testing.T) {
	b, err := RequestToJSON(richRequest())
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Method string `json:"method"`
		URL    struct {
			Raw      string           `json:"raw"`
			Query    []map[string]any `json:"query"`
			Variable []map[string]any `json:"variable"`
		} `json:"url"`
		Header []map[string]any `json:"header"`
		Body   struct {
			Mode     string           `json:"mode"`
			FormData []map[string]any `json:"formdata"`
		} `json:"body"`
		Auth map[string]any `json:"auth"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Method != "POST" || doc.URL.Raw != "{{baseUrl}}/lojas/:loja/pedidos?detalhe=true#topo" {
		t.Errorf("método/raw = %q %q", doc.Method, doc.URL.Raw)
	}
	if len(doc.URL.Query) != 2 || doc.URL.Query[1]["disabled"] != true {
		t.Errorf("query = %+v", doc.URL.Query)
	}
	if len(doc.URL.Variable) != 1 || doc.URL.Variable[0]["key"] != "loja" || doc.URL.Variable[0]["value"] != "42" {
		t.Errorf("variable = %+v", doc.URL.Variable)
	}
	if doc.Body.Mode != "formdata" || doc.Body.FormData[1]["src"] != FileSrcPrefix+"abc123" {
		t.Errorf("formdata = %+v", doc.Body.FormData)
	}
	if doc.Auth["type"] != "hawk" {
		t.Errorf("auth = %+v", doc.Auth)
	}
}

// TestRequestToJSONInherited: os headers herdados entram antes dos da
// requisição, o de dentro vence o de fora, e o que a requisição define não é
// duplicado. Os cookies viram o header Cookie.
func TestRequestToJSONInherited(t *testing.T) {
	r := collection.Request{Method: "GET", URL: "http://h",
		Headers: []shared.KeyValue{{Key: "x-pasta", Value: "da requisição", Enabled: true}},
		Cookies: []shared.KeyValue{{Key: "s", Value: "1", Enabled: true}},
	}
	colHeaders := []shared.KeyValue{{Key: "X-App", Value: "1", Enabled: true}, {Key: "X-Off", Value: "0"}}
	folderHeaders := []shared.KeyValue{{Key: "x-app", Value: "2", Enabled: true}, {Key: "X-Pasta", Value: "p", Enabled: true}}
	b, err := RequestToJSON(r, colHeaders, folderHeaders)
	if err != nil {
		t.Fatal(err)
	}
	got, _, err := RequestFromJSON(b)
	if err != nil {
		t.Fatal(err)
	}
	want := []shared.KeyValue{
		{Key: "x-app", Value: "2", Enabled: true},
		{Key: "x-pasta", Value: "da requisição", Enabled: true},
		{Key: "Cookie", Value: "s=1", Enabled: true},
	}
	if !reflect.DeepEqual(got.Headers, want) {
		t.Errorf("headers = %+v", got.Headers)
	}
}

// TestRequestFromJSONFromScript: o que o motor de scripts devolve traz o raw
// com as variáveis de caminho já trocadas e os componentes intactos; valem os
// componentes, e o :loja continua sendo variável.
func TestRequestFromJSONFromScript(t *testing.T) {
	raw := `{"method":"post","url":{"raw":"http://h/lojas/42/x?a=1","protocol":"http","host":["h"],
		"path":["lojas",":loja","x"],"query":[{"key":"a","value":"1"},{"key":"b","value":null,"disabled":true}],
		"variable":[{"key":"loja","value":"42"}]},
		"header":[{"key":"A","value":"1"}],"body":{"mode":"raw","raw":"{}","options":{"raw":{"language":"json"}}},
		"auth":{"type":"bearer","bearer":[{"key":"token","value":"{{t}}","type":"string"}]}}`
	r, ws, err := RequestFromJSON([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if r.Method != "POST" || r.URL != "http://h/lojas/:loja/x" {
		t.Errorf("método/URL = %q %q", r.Method, r.URL)
	}
	if len(r.Query) != 2 || r.Query[1].Enabled || len(r.PathVariables) != 1 || r.PathVariables[0].Value != "42" {
		t.Errorf("query = %+v, variáveis = %+v", r.Query, r.PathVariables)
	}
	if r.Body.Mode != collection.BodyRaw || r.Body.RawType != "json" || r.Auth.Type != collection.AuthBearer || r.Auth.Token != "{{t}}" {
		t.Errorf("corpo = %+v, auth = %+v", r.Body, r.Auth)
	}
	// O raw com a variável de caminho aplicada não é divergência.
	if len(ws) != 0 {
		t.Errorf("avisos inesperados: %+v", ws)
	}
}

func TestRequestFromJSONForms(t *testing.T) {
	r, _, err := RequestFromJSON([]byte(`"http://h/x/:id?q=1"`))
	if err != nil {
		t.Fatal(err)
	}
	if r.Method != "GET" || r.URL != "http://h/x/:id" || len(r.Query) != 1 || len(r.PathVariables) != 1 {
		t.Errorf("requisição de texto = %+v", r)
	}
	// Um src qualquer (um caminho) não vira id de arquivo.
	r, _, err = RequestFromJSON([]byte(`{"url":"http://h","body":{"mode":"file","file":{"src":"/etc/passwd"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if r.Body.Mode != collection.BodyBinary || r.Body.FileID != "" {
		t.Errorf("corpo = %+v", r.Body)
	}
	if _, _, err := RequestFromJSON([]byte(`42`)); err == nil {
		t.Error("número não é requisição")
	}
}
