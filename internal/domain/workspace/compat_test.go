package workspace_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/flow"
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
	"github.com/lasfh/resqui/internal/domain/workspace"
)

func encode(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("codificar: %v", err)
	}
	return string(b)
}

func decodeStrict(t *testing.T, raw string, dst any) {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		t.Fatalf("decodificar %s: %v", raw, err)
	}
}

func roundTrip[T any](t *testing.T, val T, want string) {
	t.Helper()
	if got := encode(t, val); got != want {
		t.Errorf("JSON = %s\nqueria %s", got, want)
	}
	var got T
	decodeStrict(t, want, &got)
	if !reflect.DeepEqual(got, val) {
		t.Errorf("voltou %+v\nqueria %+v", got, val)
	}
}

// contains diz se tudo o que há em old aparece em newVal com o mesmo valor. É
// o que estes testes chamam de compatível: quem lia o JSON de antes continua
// achando cada campo onde ele estava, e o que é novo pode aparecer ao lado.
func contains(old, newVal any) bool {
	switch a := old.(type) {
	case map[string]any:
		n, ok := newVal.(map[string]any)
		if !ok {
			return false
		}
		for key, val := range a {
			other, exists := n[key]
			if !exists || !contains(val, other) {
				return false
			}
		}
		return true
	case []any:
		n, ok := newVal.([]any)
		if !ok || len(n) != len(a) {
			return false
		}
		for i := range a {
			if !contains(a[i], n[i]) {
				return false
			}
		}
		return true
	default:
		return reflect.DeepEqual(old, newVal)
	}
}

// newKeys lista, com o caminho, as chaves que há em newVal e não havia em
// old.
func newKeys(path string, old, newVal any) []string {
	var out []string
	switch n := newVal.(type) {
	case map[string]any:
		a, _ := old.(map[string]any)
		for _, key := range slices.Sorted(maps.Keys(n)) {
			fullPath := key
			if path != "" {
				fullPath = path + "." + key
			}
			prev, existed := a[key]
			if !existed {
				out = append(out, fullPath)
				continue
			}
			out = append(out, newKeys(fullPath, prev, n[key])...)
		}
	case []any:
		a, _ := old.([]any)
		for i := range n {
			if i < len(a) {
				out = append(out, newKeys(fmt.Sprintf("%s[%d]", path, i), a[i], n[i])...)
			}
		}
	}
	return out
}

// TestLegacyJSONRemainsCompatible garante compatibilidade com payloads JSON de
// versões anteriores, preservando os campos existentes na recodificação.
func TestLegacyJSONRemainsCompatible(t *testing.T) {
	const respJSON = `{"status":200,"statusText":"200 OK","headers":{"Content-Type":["application/json"]},"body":"{\"id\":1}","bodyBase64":false,"size":8,"durationMs":12.5,"contentType":"application/json","cookies":[{"name":"sessao","value":"x","expires":"","raw":"sessao=x"}],"network":{"httpVersion":"HTTP/2.0","remoteAddress":"203.0.113.7:443","reused":true,"certExpiresAt":""},"request":{"method":"GET","url":"https://api.exemplo.com/pedidos/1","headers":{"Accept":["*/*"]}}}`

	cases := []struct {
		name string
		old  string
		// dst é para onde decodificar: um ponteiro para o tipo de hoje.
		dst any
		// added são as chaves que passam a aparecer na recodificação — as dos
		// campos novos que não somem quando vazios. Sem nenhuma, o JSON tem de
		// sair byte a byte como entrou.
		added []string
	}{
		{
			"coleção",
			`{"id":"c1","name":"Loja","description":"API da loja","auth":{"type":"bearer","token":"{{token}}"},"headers":[{"key":"Accept","value":"application/json","enabled":true}],"variables":[{"key":"baseUrl","value":"https://api.exemplo.com","description":"servidor","enabled":true}],"options":{"timeoutSeconds":30,"followRedirects":true,"skipTlsVerify":false,"httpVersion":"auto","cookieJar":false},"createdAt":"2026-08-26T17:30:45Z","updatedAt":"2026-08-26T17:30:45Z"}`,
			new(collection.Collection), []string{"scripts"},
		},
		{
			"pasta",
			`{"id":"f1","collectionId":"c1","parentId":null,"name":"Pedidos","description":"rotas de pedidos","headers":[{"key":"X-Area","value":"pedidos","enabled":true}],"position":1,"createdAt":"2026-08-26T17:30:45Z","updatedAt":"2026-08-26T17:30:45Z"}`,
			new(collection.Folder), []string{"auth", "scripts"},
		},
		{
			"requisição",
			`{"id":"r1","collectionId":"c1","folderId":"f1","name":"Criar pedido","method":"POST","url":"{{baseUrl}}/pedidos","headers":[{"key":"X-Trace","value":"1","enabled":false}],"query":[{"key":"origem","value":"app","description":"quem chamou","enabled":true}],"cookies":[],"body":{"mode":"multipart","fields":[{"key":"nota","value":"oi","enabled":true},{"key":"anexo","type":"file","fileId":"arq1","description":"o comprovante","enabled":true}]},"auth":{"type":"apikey","key":"X-API-Key","apiValue":"{{chave}}","in":"header"},"options":{"timeoutSeconds":5},"position":2,"createdAt":"2026-08-26T17:30:45Z","updatedAt":"2026-08-26T17:30:45Z"}`,
			new(collection.Request), []string{"examples", "pathVariables", "scripts"},
		},
		{
			"requisição em rascunho",
			`{"id":"","collectionId":"","folderId":null,"name":"Nova","method":"GET","url":"","headers":null,"query":null,"cookies":null,"body":{"mode":"raw","raw":"{}","rawType":"json"},"auth":{"type":"inherit"},"options":{},"position":0,"createdAt":"","updatedAt":""}`,
			new(collection.Request), []string{"examples", "pathVariables", "scripts"},
		},
		{
			"ambiente",
			`{"id":"e1","collectionId":"c1","name":"Produção","variables":[{"key":"token","value":"abc","enabled":true}],"createdAt":"2026-08-26T17:30:45Z","updatedAt":"2026-08-26T17:30:45Z"}`,
			new(environment.Environment), nil,
		},
		{"resposta", respJSON, new(execution.Response), nil},
		{
			"resposta com erro",
			`{"status":0,"statusText":"","headers":null,"body":"","bodyBase64":false,"size":0,"durationMs":0,"contentType":"","request":{"method":"GET","url":"http://nada.invalid","headers":null},"error":"dns: host não encontrado"}`,
			new(execution.Response), nil,
		},
		{
			"histórico",
			`{"id":"h1","requestId":"r1","name":"Buscar pedido","method":"GET","url":"https://api.exemplo.com/pedidos/1","status":200,"durationMs":12.5,"size":8,"response":` + respJSON + `,"createdAt":"2026-08-26T17:30:45Z"}`,
			new(execution.HistoryEntry), nil,
		},
		{
			"passo de fluxo com resposta",
			`{"stepId":"p1","requestId":"r1","name":"Entrar","response":` + respJSON + `}`,
			new(flow.FlowStepRun), nil,
		},
		{
			"bancada",
			`{"tabs":[{"id":"draft:1","draft":{"id":"","collectionId":"","folderId":null,"name":"Sem título","method":"GET","url":"","headers":[],"query":[],"cookies":[],"body":{"mode":"none"},"auth":{"type":"inherit"},"options":{},"position":0,"createdAt":"","updatedAt":""},"section":"body"}],"activeTabId":"draft:1"}`,
			new(workspace.Workspace), []string{"tabs[0].draft.examples", "tabs[0].draft.pathVariables", "tabs[0].draft.scripts"},
		},
		{
			"patch de variável",
			`{"key":"baseUrl","value":"https://staging.exemplo.com","enabled":false,"description":"o servidor a atender"}`,
			new(shared.VariablePatch), nil,
		},
		{
			"relato da mesclagem",
			`{"created":["a"],"filled":["b"],"overwritten":["c"],"unchanged":["d"]}`,
			new(shared.MergeReport), nil,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			decodeStrict(t, c.old, c.dst)
			reencoded := encode(t, c.dst)

			var before, after any
			if err := json.Unmarshal([]byte(c.old), &before); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(reencoded), &after); err != nil {
				t.Fatal(err)
			}
			if !contains(before, after) {
				t.Errorf("a recodificação perdeu ou mudou um campo que existia:\n antes %s\ndepois %s", c.old, reencoded)
			}
			if got := newKeys("", before, after); !slices.Equal(got, c.added) {
				t.Errorf("chaves novas na recodificação = %v, queria %v", got, c.added)
			}
			if len(c.added) == 0 && reencoded != c.old {
				t.Errorf("sem campo novo a aparecer, o JSON devia sair como entrou:\n antes %s\ndepois %s", c.old, reencoded)
			}
		})
	}
}

// TestNewFieldsJSON fixa o nome e a forma de cada campo e tipo novo no
// JSON. A interface e os outros pacotes já contam com eles: um nome trocado
// aqui vira um 400 "campo desconhecido" lá, ou um dado que some calado.
func TestNewFieldsJSON(t *testing.T) {
	t.Run("KeyValue", func(t *testing.T) {
		roundTrip(t,
			shared.KeyValue{Key: "senha", Value: "{{senhaDoCofre}}", Enabled: true, Secret: true},
			`{"key":"senha","value":"{{senhaDoCofre}}","enabled":true,"secret":true}`)
		// Sem a marca, a linha sai como sempre saiu.
		roundTrip(t, shared.KeyValue{Key: "a", Value: "b", Enabled: true}, `{"key":"a","value":"b","enabled":true}`)
	})

	t.Run("collection.BodyField", func(t *testing.T) {
		roundTrip(t,
			collection.BodyField{Key: "foto", Type: collection.FieldFile, FileID: "arq1", ContentType: "image/png", Enabled: true},
			`{"key":"foto","type":"file","fileId":"arq1","contentType":"image/png","enabled":true}`)
		roundTrip(t,
			collection.BodyField{Key: "dados", Value: `{"a":1}`, ContentType: "application/json", Description: "a parte em JSON", Enabled: true},
			`{"key":"dados","value":"{\"a\":1}","contentType":"application/json","description":"a parte em JSON","enabled":true}`)
	})

	t.Run("collection.GraphQLBody", func(t *testing.T) {
		roundTrip(t, collection.GraphQLBody{}, `{"query":""}`)
		roundTrip(t,
			collection.GraphQLBody{
				Query:         "query Pedido($id: ID!) { pedido(id: $id) { total } }",
				Variables:     `{"id": "{{pedidoId}}"}`,
				OperationName: "Pedido",
			},
			`{"query":"query Pedido($id: ID!) { pedido(id: $id) { total } }","variables":"{\"id\": \"{{pedidoId}}\"}","operationName":"Pedido"}`)
	})

	t.Run("collection.Body", func(t *testing.T) {
		if collection.BodyGraphQL != "graphql" {
			t.Errorf("collection.BodyGraphQL = %q, queria graphql", collection.BodyGraphQL)
		}
		roundTrip(t,
			collection.Body{Mode: collection.BodyGraphQL, GraphQL: &collection.GraphQLBody{Query: "{ ping }"}},
			`{"mode":"graphql","graphql":{"query":"{ ping }"}}`)
		// Um corpo que não é GraphQL não ganha a chave.
		roundTrip(t, collection.Body{Mode: collection.BodyRaw, Raw: "{}", RawType: "json"}, `{"mode":"raw","raw":"{}","rawType":"json"}`)
	})

	t.Run("collection.Example", func(t *testing.T) {
		// Sem id, a chave some: é o exemplo a criar ou o exportado.
		roundTrip(t, collection.Example{}, `{"name":"","status":0,"headers":null}`)
		roundTrip(t,
			collection.Example{
				ID: "e1", Name: "Criado", Status: 201, StatusText: "Created",
				Headers:  []shared.KeyValue{{Key: "Content-Type", Value: "application/json", Enabled: true}},
				Body:     `{"id":1}`,
				Language: "json", Method: "POST", URL: "{{baseUrl}}/pedidos",
			},
			`{"id":"e1","name":"Criado","status":201,"statusText":"Created","headers":[{"key":"Content-Type","value":"application/json","enabled":true}],"body":"{\"id\":1}","language":"json","method":"POST","url":"{{baseUrl}}/pedidos"}`)
	})

	t.Run("Timings", func(t *testing.T) {
		// Fase que não aconteceu some do JSON, em vez de aparecer como 0 ms.
		roundTrip(t, execution.Timings{}, `{}`)
		roundTrip(t, execution.Timings{FirstByte: 40, Download: 0.5}, `{"firstByte":40,"download":0.5}`)
		roundTrip(t,
			execution.Timings{DNS: 1.5, Connect: 2, TLS: 3.25, FirstByte: 40, Download: 0.5},
			`{"dns":1.5,"connect":2,"tls":3.25,"firstByte":40,"download":0.5}`)
	})

	t.Run("Globals", func(t *testing.T) {
		roundTrip(t, environment.Globals{}, `{"variables":null,"updatedAt":""}`)
		roundTrip(t,
			environment.Globals{
				Variables: []shared.KeyValue{{Key: "organizacao", Value: "acme", Enabled: true}, {Key: "chave", Value: "x", Enabled: true, Secret: true}},
				UpdatedAt: shared.NewTimestamp(time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)),
			},
			`{"variables":[{"key":"organizacao","value":"acme","enabled":true},{"key":"chave","value":"x","enabled":true,"secret":true}],"updatedAt":"2026-12-11T10:00:00Z"}`)
	})

	t.Run("collection.Collection", func(t *testing.T) {
		roundTrip(t,
			collection.Collection{
				ID: "c1", Name: "Loja", Auth: collection.Auth{Type: collection.AuthNone},
				Headers:   []shared.KeyValue{},
				Variables: []shared.KeyValue{{Key: "senha", Value: "x", Enabled: true, Secret: true}},
				Options:   collection.DefaultRunOptions(),
				Scripts:   script.Scripts{PreRequest: "antes()", Test: "depois()"},
			},
			`{"id":"c1","name":"Loja","auth":{"type":"none"},"headers":[],"variables":[{"key":"senha","value":"x","enabled":true,"secret":true}],`+
				`"options":{"timeoutSeconds":30,"followRedirects":true,"skipTlsVerify":false,"httpVersion":"auto","cookieJar":false},`+
				`"scripts":{"preRequest":"antes()","test":"depois()"},"createdAt":"","updatedAt":""}`)
	})

	t.Run("collection.Folder", func(t *testing.T) {
		roundTrip(t,
			collection.Folder{
				ID: "f1", CollectionID: "c1", Name: "Pedidos", Headers: []shared.KeyValue{},
				Auth:     collection.Auth{Type: collection.AuthDigest, Username: "ana", Password: "{{senha}}", Params: map[string]string{"realm": "api"}},
				Scripts:  script.Scripts{Test: "depois()"},
				Position: 3,
			},
			`{"id":"f1","collectionId":"c1","parentId":null,"name":"Pedidos","headers":[],`+
				`"auth":{"type":"digest","username":"ana","password":"{{senha}}","params":{"realm":"api"}},`+
				`"scripts":{"test":"depois()"},"position":3,"createdAt":"","updatedAt":""}`)
	})

	t.Run("collection.Request", func(t *testing.T) {
		roundTrip(t,
			collection.Request{
				ID: "r1", CollectionID: "c1", Name: "Buscar pedido", Description: "Devolve **um** pedido.",
				Method: "POST", URL: "{{baseUrl}}/pedidos/:id",
				Headers: []shared.KeyValue{}, Query: []shared.KeyValue{},
				PathVariables: []shared.KeyValue{{Key: "id", Value: "42", Description: "o número do pedido", Enabled: true}},
				Cookies:       []shared.KeyValue{},
				Body:          collection.Body{Mode: collection.BodyGraphQL, GraphQL: &collection.GraphQLBody{Query: "{ ping }"}},
				Auth:          collection.Auth{Type: collection.AuthInherit},
				Scripts:       script.Scripts{PreRequest: "antes()"},
				Examples:      []collection.Example{{ID: "e1", Name: "Achou", Status: 200, Headers: []shared.KeyValue{}, Body: `{"id":42}`, Language: "json"}},
				Position:      1,
			},
			`{"id":"r1","collectionId":"c1","folderId":null,"name":"Buscar pedido","description":"Devolve **um** pedido.",`+
				`"method":"POST","url":"{{baseUrl}}/pedidos/:id","headers":[],"query":[],`+
				`"pathVariables":[{"key":"id","value":"42","description":"o número do pedido","enabled":true}],"cookies":[],`+
				`"body":{"mode":"graphql","graphql":{"query":"{ ping }"}},"auth":{"type":"inherit"},"options":{},`+
				`"scripts":{"preRequest":"antes()"},`+
				`"examples":[{"id":"e1","name":"Achou","status":200,"headers":[],"body":"{\"id\":42}","language":"json"}],`+
				`"position":1,"createdAt":"","updatedAt":""}`)
	})

	t.Run("Response", func(t *testing.T) {
		roundTrip(t,
			execution.Response{
				Status: 200, StatusText: "200 OK",
				Timings: &execution.Timings{DNS: 1.5, Connect: 2, TLS: 3.25, FirstByte: 40, Download: 0.5},
				Request: execution.ExecutedRequest{Method: "GET", URL: "https://api.exemplo.com/"},
				Tests:   []script.TestResult{{Name: "status é 200", Passed: true, Phase: script.PhaseTest}},
				Console: []script.ConsoleEntry{{Level: "log", Message: "oi", Phase: script.PhasePreRequest, ElapsedMS: 0.5}},
				Script:  &script.ScriptReport{Changes: []script.VariableRef{{Scope: "environment", Key: "token"}}, DurationMS: 2},
			},
			`{"status":200,"statusText":"200 OK","headers":null,"body":"","bodyBase64":false,"size":0,"durationMs":0,"contentType":"",`+
				`"timings":{"dns":1.5,"connect":2,"tls":3.25,"firstByte":40,"download":0.5},`+
				`"request":{"method":"GET","url":"https://api.exemplo.com/","headers":null},`+
				`"tests":[{"name":"status é 200","passed":true,"phase":"test"}],`+
				`"console":[{"level":"log","message":"oi","phase":"prerequest","elapsedMs":0.5}],`+
				`"script":{"changes":[{"scope":"environment","key":"token"}],"durationMs":2}}`)
	})
}
