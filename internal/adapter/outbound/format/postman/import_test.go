package postman

import (
	"os"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/shared"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatalf("ler %s: %v", name, err)
	}
	return raw
}

func importCollection(t *testing.T, raw []byte) (portable.Collection, []portable.Warning) {
	t.Helper()
	doc, ws, err := Import(raw)
	if err != nil {
		t.Fatalf("importar: %v", err)
	}
	if ws == nil {
		t.Fatal("a lista de avisos não pode ser nula")
	}
	return doc, ws
}

func loadFixture(t *testing.T) portable.Collection {
	t.Helper()
	doc, _ := importCollection(t, readFixture(t, "exemplo.postman_collection.json"))
	return doc
}

// find localiza um nó pelo caminho de nomes, ex.: "Usuários", "V2", "Buscar por id".
func find(t *testing.T, items []portable.Node, path ...string) portable.Node {
	t.Helper()
	for _, item := range items {
		if item.Name != path[0] {
			continue
		}
		if len(path) == 1 {
			return item
		}
		return find(t, item.Children, path[1:]...)
	}
	t.Fatalf("nó não encontrado: %s", strings.Join(path, " / "))
	return portable.Node{}
}

// warningAt procura um aviso pelo código e pelo caminho.
func warningAt(ws []portable.Warning, code, path string) (portable.Warning, bool) {
	for _, w := range ws {
		if w.Code == code && w.Path == path {
			return w, true
		}
	}
	return portable.Warning{}, false
}

func TestConvertPostmanStructureAndTree(t *testing.T) {
	doc := loadFixture(t)

	if doc.Name != "Loja API" {
		t.Errorf("nome = %q", doc.Name)
	}
	if doc.Description != "Coleção de exemplo." {
		t.Errorf("descrição objeto {content} não foi lida: %q", doc.Description)
	}
	if doc.Format != portable.Format {
		t.Errorf("formato = %q", doc.Format)
	}
	if doc.Auth == nil || doc.Auth.Type != collection.AuthBearer || doc.Auth.Token != "{{token}}" {
		t.Errorf("auth da coleção = %+v", doc.Auth)
	}
	if doc.Options == nil || *doc.Options != collection.DefaultRunOptions() {
		t.Errorf("sem protocolProfileBehavior, as opções deveriam ser as padrão: %+v", doc.Options)
	}

	// Variáveis, inclusive a desabilitada, que deve chegar desligada.
	if len(doc.Variables) != 3 {
		t.Fatalf("variáveis = %d, quer 3", len(doc.Variables))
	}
	byKey := map[string]shared.KeyValue{}
	for _, v := range doc.Variables {
		byKey[v.Key] = v
	}
	if !byKey["base_url"].Enabled || byKey["base_url"].Value != "https://api.loja.test" {
		t.Errorf("variável base_url = %+v", byKey["base_url"])
	}
	if byKey["obsoleta"].Enabled {
		t.Error("variável marcada como disabled deveria chegar desligada")
	}

	// A ordem do arquivo é preservada no primeiro nível.
	names := make([]string, len(doc.Items))
	for i, item := range doc.Items {
		names[i] = item.Name
	}
	want := []string{"Autenticação", "Usuários", "Relatório GraphQL", "Sem auth explícita", "Corpo sem language declarada"}
	if strings.Join(names, "|") != strings.Join(want, "|") {
		t.Errorf("ordem da raiz = %v", names)
	}

	// Pasta dentro de pasta.
	v2 := find(t, doc.Items, "Usuários", "V2")
	if v2.Type != portable.TypeFolder || len(v2.Children) != 2 {
		t.Fatalf("pasta aninhada V2 = %+v", v2)
	}
	if v2.Auth == nil || v2.Auth.Type != collection.AuthInherit {
		t.Errorf("pasta sem auth deveria herdar: %+v", v2.Auth)
	}
	auth := find(t, doc.Items, "Autenticação")
	if auth.Description != "Login e refresh." {
		t.Errorf("descrição da pasta = %q", auth.Description)
	}
}

func TestConvertPostmanSimpleRequest(t *testing.T) {
	doc := loadFixture(t)
	login := find(t, doc.Items, "Autenticação", "Login")

	if login.Method != "POST" || login.URL != "{{base_url}}/api/login" {
		t.Errorf("método/URL = %q %q", login.Method, login.URL)
	}
	if len(login.Headers) != 2 {
		t.Fatalf("headers = %d, quer 2", len(login.Headers))
	}
	if login.Headers[0].Key != "X-API-Key" || !login.Headers[0].Enabled {
		t.Errorf("header habilitado = %+v", login.Headers[0])
	}
	if login.Headers[1].Enabled {
		t.Error("header com disabled deveria chegar desligado")
	}
	if login.Body.Mode != collection.BodyRaw || login.Body.RawType != "json" {
		t.Errorf("corpo = %+v", login.Body)
	}
	if !strings.Contains(login.Body.Raw, `"email"`) {
		t.Errorf("corpo raw perdido: %q", login.Body.Raw)
	}
	// Sem bloco de auth próprio, a requisição herda.
	if login.Auth.Type != collection.AuthInherit {
		t.Errorf("auth = %q, quer inherit", login.Auth.Type)
	}
	// O script de teste veio junto.
	if login.Scripts.Test != "pm.test(...)" {
		t.Errorf("script de teste = %q", login.Scripts.Test)
	}
}

// TestConvertPostmanQueryNotDuplicated cobre o detalhe mais fácil de errar: o
// campo `raw` do Postman já embute os parâmetros habilitados.
func TestConvertPostmanQueryNotDuplicated(t *testing.T) {
	doc := loadFixture(t)
	req := find(t, doc.Items, "Usuários", "V2", "Buscar usuários")

	if req.URL != "https://api.loja.test/v2/users" {
		t.Errorf("URL = %q", req.URL)
	}
	if len(req.Query) != 2 {
		t.Fatalf("query = %d, quer 2", len(req.Query))
	}
	if req.Query[0].Key != "limit" || req.Query[0].Value != "50" || !req.Query[0].Enabled {
		t.Errorf("parâmetro habilitado = %+v", req.Query[0])
	}
	if req.Query[1].Enabled {
		t.Error("parâmetro com disabled deveria chegar desligado")
	}
}

// TestConvertPostmanPathVariables: as variáveis de caminho são nativas.
// A URL mantém os :nome, os valores vão para PathVariables, e a variável sem
// valor não gera aviso — a linha está lá para ser preenchida.
func TestConvertPostmanPathVariables(t *testing.T) {
	doc, ws := importCollection(t, readFixture(t, "exemplo.postman_collection.json"))
	req := find(t, doc.Items, "Usuários", "V2", "Buscar por id")

	if req.URL != "https://api.loja.test/v2/users/:id/perfil/:secao" {
		t.Errorf("URL = %q", req.URL)
	}
	want := []shared.KeyValue{{Key: "id", Value: "42", Enabled: true}, {Key: "secao", Value: "", Enabled: true}}
	if len(req.PathVariables) != 2 || req.PathVariables[0] != want[0] || req.PathVariables[1] != want[1] {
		t.Errorf("variáveis de caminho = %+v", req.PathVariables)
	}
	for _, w := range ws {
		if strings.Contains(w.Message, "secao") {
			t.Errorf("variável de caminho vazia não deveria avisar: %+v", w)
		}
	}
}

func TestConvertPostmanBodies(t *testing.T) {
	doc := loadFixture(t)

	form := find(t, doc.Items, "Autenticação", "Trocar sessão")
	if form.Body.Mode != collection.BodyForm || len(form.Body.Fields) != 2 {
		t.Fatalf("urlencoded = %+v", form.Body)
	}
	if form.Body.Fields[1].Enabled {
		t.Error("campo desabilitado do form deveria chegar desligado")
	}
	if form.Method != "POST" {
		t.Errorf("método em minúsculas deveria ser normalizado, veio %q", form.Method)
	}
	if form.URL != "http://localhost:9030/v2/exchange" {
		t.Errorf("URL declarada como string simples = %q", form.URL)
	}

	avatar := find(t, doc.Items, "Usuários", "Enviar avatar")
	if avatar.Body.Mode != collection.BodyMultipart {
		t.Fatalf("formdata = %+v", avatar.Body)
	}
	// O campo de arquivo é preservado, mas sem arquivo: o export não o carrega.
	if len(avatar.Body.Fields) != 2 || avatar.Body.Fields[0].Key != "nome" {
		t.Fatalf("campos do formdata: %+v", avatar.Body.Fields)
	}
	file := avatar.Body.Fields[1]
	if !file.IsFile() || file.FileID != "" || file.Value != "" {
		t.Errorf("campo de arquivo deveria chegar vazio, esperando escolha: %+v", file)
	}

	graphql := find(t, doc.Items, "Relatório GraphQL")
	if graphql.Body.Mode != collection.BodyGraphQL || graphql.Body.GraphQL == nil {
		t.Fatalf("graphql = %+v", graphql.Body)
	}
	if graphql.Body.GraphQL.Query != "query { pedidos { id } }" || graphql.Body.GraphQL.Variables != `{"limite": 10}` {
		t.Errorf("graphql = %+v", *graphql.Body.GraphQL)
	}

	inferred := find(t, doc.Items, "Corpo sem language declarada")
	if inferred.Body.RawType != "json" {
		t.Errorf("sem options, o tipo deveria ser inferido do conteúdo, veio %q", inferred.Body.RawType)
	}
}

func TestConvertPostmanAuths(t *testing.T) {
	doc := loadFixture(t)

	basic := find(t, doc.Items, "Autenticação", "Trocar sessão")
	if basic.Auth.Type != collection.AuthBasic || basic.Auth.Username != "admin" || basic.Auth.Password != "s3cr3t" {
		t.Errorf("basic = %+v", basic.Auth)
	}

	apikey := find(t, doc.Items, "Relatório GraphQL")
	if apikey.Auth.Type != collection.AuthAPIKey || apikey.Auth.Key != "X-Chave" ||
		apikey.Auth.APIValue != "{{chave}}" || apikey.Auth.In != "query" {
		t.Errorf("apikey = %+v", apikey.Auth)
	}

	noauth := find(t, doc.Items, "Sem auth explícita")
	if noauth.Auth.Type != collection.AuthNone {
		t.Errorf("noauth = %+v", noauth.Auth)
	}
}

func TestConvertPostmanAuthObjectFormat(t *testing.T) {
	// Exports antigos (v2.0) escrevem as credenciais como objeto, não como lista.
	raw := []byte(`{
		"info": {"_postman_id":"x","name":"Antiga"},
		"auth": {"type":"bearer","bearer":{"token":"tok-antigo"}},
		"item": [{"name":"r","request":{"method":"GET","url":"http://x"}}]
	}`)
	doc, _ := importCollection(t, raw)
	if doc.Auth.Type != collection.AuthBearer || doc.Auth.Token != "tok-antigo" {
		t.Errorf("auth em formato objeto = %+v", doc.Auth)
	}
}

func TestConvertPostmanURLWithoutRaw(t *testing.T) {
	// Alguns exports trazem só as partes da URL, com a porta como número.
	raw := []byte(`{
		"info": {"_postman_id":"x","name":"Partes"},
		"item": [{"name":"r","request":{"method":"GET","url":{
			"protocol":"https","host":["api","exemplo","com"],"port":8443,
			"path":["v1",{"type":"string","value":"itens"}],"hash":"topo"
		}}}]
	}`)
	doc, _ := importCollection(t, raw)
	if doc.Items[0].URL != "https://api.exemplo.com:8443/v1/itens#topo" {
		t.Errorf("URL remontada = %q", doc.Items[0].URL)
	}
}

// TestConvertPostmanComponentsBeatRaw: como no Postman, com a URL em
// objeto valem os componentes; o raw divergente gera aviso.
func TestConvertPostmanComponentsBeatRaw(t *testing.T) {
	raw := []byte(`{"info":{"name":"C"},"item":[{"name":"r","request":{"url":{
		"raw":"http://a/x","protocol":"http","host":["b"],"path":["y"]}}}]}`)
	doc, ws := importCollection(t, raw)
	if doc.Items[0].URL != "http://b/y" {
		t.Errorf("URL = %q, quer a dos componentes", doc.Items[0].URL)
	}
	if _, ok := warningAt(ws, CodeURLRawIgnored, "r"); !ok {
		t.Errorf("faltou o aviso de raw divergente: %+v", ws)
	}
}

func TestConvertPostmanWarnings(t *testing.T) {
	_, ws := importCollection(t, readFixture(t, "exemplo.postman_collection.json"))
	// O exec [""] da coleção não é script: nada de aviso sobre scripts.
	for _, w := range ws {
		if w.Code == "" || w.Message == "" {
			t.Errorf("aviso sem código ou sem frase: %+v", w)
		}
		if strings.HasPrefix(w.Code, "script.") {
			t.Errorf("aviso de script indevido: %+v", w)
		}
	}
	w, ok := warningAt(ws, CodeFileMissing, "Usuários/Enviar avatar")
	if !ok || !strings.Contains(w.Message, "1 campo de arquivo veio") {
		t.Errorf("faltou o aviso do campo de arquivo, com o caminho: %+v", ws)
	}
}

// TestConvertPostmanHTTPVersion: os três valores do Postman e o http3, que ele
// ainda não escreve, viram a versão do Resqui sem aviso, na coleção e na
// requisição. O que não é versão nenhuma fica de fora, com aviso.
func TestConvertPostmanHTTPVersion(t *testing.T) {
	for _, c := range []struct {
		value string
		want  string // vazio: valor recusado
	}{
		{"http1", collection.HTTPVersion11},
		{"http2", collection.HTTPVersion2},
		{"http3", collection.HTTPVersion3},
		{"auto", collection.HTTPVersionAuto},
		{"http9", ""},
	} {
		t.Run(c.value, func(t *testing.T) {
			behavior := `"protocolProfileBehavior":{"protocolVersion":"` + c.value + `"}`
			doc, ws := importCollection(t, []byte(`{"info":{"name":"V"},`+behavior+`,"item":[
				{"name":"R","request":{"method":"GET","url":"https://x"},`+behavior+`}]}`))

			colVer, reqVer := doc.ToCollection().Options.HTTPVersion, find(t, doc.Items, "R").ToRequest().Options.HTTPVersion
			_, colWarn := warningAt(ws, CodeBehaviorUnsupported, "")
			_, reqWarn := warningAt(ws, CodeBehaviorUnsupported, "R")
			if c.want == "" {
				if colVer != collection.HTTPVersionAuto || reqVer != nil {
					t.Errorf("o valor desconhecido entrou: coleção %q, requisição %v", colVer, reqVer)
				}
				if !colWarn || !reqWarn {
					t.Errorf("faltou o aviso da coleção ou da requisição: %+v", ws)
				}
				return
			}
			if colVer != c.want {
				t.Errorf("coleção = %q, quer %q", colVer, c.want)
			}
			if reqVer == nil || *reqVer != c.want {
				t.Errorf("requisição = %v, quer %q", reqVer, c.want)
			}
			if colWarn || reqWarn {
				t.Errorf("aviso indevido: %+v", ws)
			}
		})
	}
}

func TestConvertPostmanErrors(t *testing.T) {
	cases := []struct {
		name     string
		raw      string
		contains string
	}{
		{"sem nome", `{"info":{"_postman_id":"x"},"item":[]}`, "não tem nome"},
		{"formato v1", `{"info":{"name":"Velha","_postman_id":"x"},"requests":[{"id":"1"}]}`, "v2.1"},
		{"item não é lista", `{"info":{"name":"X"},"item":{"name":"r"}}`, "não é uma lista"},
		{"não é objeto", `[1,2]`, "ler a coleção"},
		{"não é JSON", `{"info":`, "ler a coleção"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, _, err := Import([]byte(c.raw))
			if err == nil {
				t.Fatal("esperava erro")
			}
			if !strings.Contains(err.Error(), c.contains) {
				t.Errorf("erro = %q, quer conter %q", err, c.contains)
			}
		})
	}
}
