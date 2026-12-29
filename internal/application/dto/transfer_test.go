package dto

import (
	"encoding/json"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/shared"
)

const emptyRequestJSON = `{"id":"","collectionId":"","folderId":null,"name":"","method":"","url":"","headers":null,"query":null,"pathVariables":null,"cookies":null,"body":{"mode":""},"auth":{"type":""},"options":{},"scripts":{},"examples":null,"position":0,"createdAt":"","updatedAt":""}`

const emptyCollectionJSON = `{"id":"","name":"","auth":{"type":""},"headers":null,"variables":null,"options":{"timeoutSeconds":0,"followRedirects":false,"skipTlsVerify":false,"httpVersion":"","cookieJar":false},"scripts":{},"createdAt":"","updatedAt":""}`

func TestImportJSON(t *testing.T) {
	warning := portable.Warning{Code: "script.skipped", Path: "Pasta/Buscar", Message: "o script não foi importado"}
	withoutPath := portable.Warning{Code: "variable.duplicate", Message: "a chave repetida ficou com o último valor"}
	cases := []struct {
		name string
		v    any
		want string
	}{
		{"a detecção de uma coleção", Detection{Kind: portable.KindPostmanCollection, Name: "Loja API"}, `{"kind":"postman-collection","name":"Loja API"}`},
		{"a detecção de um comando cURL, que não tem nome", Detection{Kind: portable.KindCurl}, `{"kind":"curl"}`},
		{
			"a detecção do que não se reconhece, com a frase",
			Detection{Kind: portable.KindUnknown, Message: "o arquivo não é uma coleção"},
			`{"kind":"unknown","message":"o arquivo não é uma coleção"}`,
		},
		{
			"a detecção com tudo",
			Detection{Kind: portable.KindPostmanCollectionV1, Name: "Velha", Message: "exporte de novo como v2.1"},
			`{"kind":"postman-collection-v1","name":"Velha","message":"exporte de novo como v2.1"}`,
		},
		{"a detecção vazia", Detection{}, `{"kind":""}`},

		{
			"o rascunho de um comando cURL, sem avisos",
			CurlImport{Request: collection.Request{Name: "itens", Method: "PUT", URL: "https://api.exemplo.com/itens/1"}, Warnings: []string{}},
			`{"request":{"id":"","collectionId":"","folderId":null,"name":"itens","method":"PUT","url":"https://api.exemplo.com/itens/1","headers":null,"query":null,"pathVariables":null,"cookies":null,"body":{"mode":""},"auth":{"type":""},"options":{},"scripts":{},"examples":null,"position":0,"createdAt":"","updatedAt":""},"warnings":[]}`,
		},
		{
			"o rascunho de um comando cURL, com avisos",
			CurlImport{Warnings: []string{"o arquivo @corpo.json não foi lido", "a opção --proxy não tem equivalente"}},
			`{"request":` + emptyRequestJSON + `,"warnings":["o arquivo @corpo.json não foi lido","a opção --proxy não tem equivalente"]}`,
		},
		{"o rascunho vazio", CurlImport{}, `{"request":` + emptyRequestJSON + `,"warnings":null}`},

		{
			"o ambiente importado, sem avisos",
			EnvironmentImport{
				Environment: &environment.Environment{ID: "e1", CollectionID: "c1", Name: "Produção", Variables: []shared.KeyValue{{Key: "host", Value: "https://api", Enabled: true}}},
				Warnings:    []string{}, WarningDetails: []portable.Warning{},
			},
			`{"environment":{"id":"e1","collectionId":"c1","name":"Produção","variables":[{"key":"host","value":"https://api","enabled":true}],"createdAt":"","updatedAt":""},"warnings":[],"warningDetails":[]}`,
		},
		{
			"o ambiente importado, com avisos",
			EnvironmentImport{
				Environment: &environment.Environment{ID: "e1", CollectionID: "c1", Name: "Produção"},
				Warnings:    []string{warning.Message, withoutPath.Message}, WarningDetails: []portable.Warning{warning, withoutPath},
			},
			`{"environment":{"id":"e1","collectionId":"c1","name":"Produção","variables":null,"createdAt":"","updatedAt":""},` +
				`"warnings":["o script não foi importado","a chave repetida ficou com o último valor"],` +
				`"warningDetails":[{"code":"script.skipped","path":"Pasta/Buscar","message":"o script não foi importado"},{"code":"variable.duplicate","message":"a chave repetida ficou com o último valor"}]}`,
		},
		{"o ambiente importado vazio", EnvironmentImport{}, `{"environment":null,"warnings":null,"warningDetails":null}`},

		{
			"as globais importadas, com o relato inteiro",
			GlobalsImport{
				Globals: environment.Globals{Variables: []shared.KeyValue{{Key: "chave", Value: "abc", Enabled: true, Secret: true}}},
				Report: GlobalsReport{
					MergeReport: shared.MergeReport{
						Created: []string{"a"}, Filled: []string{"b"}, Overwritten: []string{"c"}, Unchanged: []string{"d"}, Removed: []string{"e"},
					},
					Warnings: []string{warning.Message}, WarningDetails: []portable.Warning{warning},
				},
			},
			`{"globals":{"variables":[{"key":"chave","value":"abc","enabled":true,"secret":true}],"updatedAt":""},` +
				`"report":{"created":["a"],"filled":["b"],"overwritten":["c"],"unchanged":["d"],"removed":["e"],` +
				`"warnings":["o script não foi importado"],"warningDetails":[{"code":"script.skipped","path":"Pasta/Buscar","message":"o script não foi importado"}]}}`,
		},
		{
			"as globais importadas, sem nada no relato",
			GlobalsImport{Globals: environment.Globals{Variables: []shared.KeyValue{}}, Report: GlobalsReport{Warnings: []string{}, WarningDetails: []portable.Warning{}}},
			`{"globals":{"variables":[],"updatedAt":""},"report":{"warnings":[],"warningDetails":[]}}`,
		},
		{"as globais importadas vazias", GlobalsImport{}, `{"globals":{"variables":null,"updatedAt":""},"report":{"warnings":null,"warningDetails":null}}`},
		{
			"o relato das globais, sozinho",
			GlobalsReport{Overwritten: []string{"host"}, Warnings: []string{}, WarningDetails: []portable.Warning{}},
			`{"overwritten":["host"],"warnings":[],"warningDetails":[]}`,
		},

		{
			"a coleção importada, sem avisos",
			ImportResult{Collection: &collection.Collection{ID: "c1", Name: "Loja"}, Source: "postman", Folders: 2, Requests: 7, Warnings: []string{}, WarningDetails: []portable.Warning{}},
			`{"collection":{"id":"c1","name":"Loja","auth":{"type":""},"headers":null,"variables":null,"options":{"timeoutSeconds":0,"followRedirects":false,"skipTlsVerify":false,"httpVersion":"","cookieJar":false},"scripts":{},"createdAt":"","updatedAt":""},` +
				`"source":"postman","folders":2,"requests":7,"warnings":[],"warningDetails":[]}`,
		},
		{
			"a coleção importada, com avisos e a marca do MCP",
			ImportResult{
				Collection: &collection.Collection{Origin: collection.OriginMCP}, Source: "openapi", Requests: 1,
				Warnings: []string{warning.Message}, WarningDetails: []portable.Warning{warning},
			},
			`{"collection":{"id":"","name":"","auth":{"type":""},"headers":null,"variables":null,"options":{"timeoutSeconds":0,"followRedirects":false,"skipTlsVerify":false,"httpVersion":"","cookieJar":false},"scripts":{},"origin":"mcp","createdAt":"","updatedAt":""},` +
				`"source":"openapi","folders":0,"requests":1,"warnings":["o script não foi importado"],"warningDetails":[{"code":"script.skipped","path":"Pasta/Buscar","message":"o script não foi importado"}]}`,
		},
		{
			"a coleção importada com a coleção vazia",
			ImportResult{Collection: &collection.Collection{}},
			`{"collection":` + emptyCollectionJSON + `,"source":"","folders":0,"requests":0,"warnings":null,"warningDetails":null}`,
		},
		{"a coleção importada vazia", ImportResult{}, `{"collection":null,"source":"","folders":0,"requests":0,"warnings":null,"warningDetails":null}`},
	}
	for _, c := range cases {
		if got := toJSON(t, c.v); got != c.want {
			t.Errorf("%s:\n     %s\nquer %s", c.name, got, c.want)
		}
	}
}

func TestImportJSONRoundTrip(t *testing.T) {
	var d Detection
	if err := json.Unmarshal([]byte(`{"kind":"openapi","name":"Pets","message":"m"}`), &d); err != nil {
		t.Fatal(err)
	}
	if d.Kind != portable.KindOpenAPI || d.Name != "Pets" || d.Message != "m" {
		t.Errorf("detecção lida = %+v", d)
	}

	var c CurlImport
	if err := json.Unmarshal([]byte(`{"request":{"method":"PUT","url":"https://x"},"warnings":["a"]}`), &c); err != nil {
		t.Fatal(err)
	}
	if c.Request.Method != "PUT" || c.Request.URL != "https://x" || len(c.Warnings) != 1 || c.Warnings[0] != "a" {
		t.Errorf("rascunho lido = %+v", c)
	}

	var e EnvironmentImport
	if err := json.Unmarshal([]byte(`{"environment":{"id":"e1","name":"dev"},"warnings":["a"],"warningDetails":[{"code":"c","path":"p","message":"a"}]}`), &e); err != nil {
		t.Fatal(err)
	}
	if e.Environment == nil || e.Environment.ID != "e1" || e.Environment.Name != "dev" || len(e.Warnings) != 1 ||
		len(e.WarningDetails) != 1 || e.WarningDetails[0].Code != "c" || e.WarningDetails[0].Path != "p" || e.WarningDetails[0].Message != "a" {
		t.Errorf("ambiente lido = %+v", e)
	}

	var g GlobalsImport
	if err := json.Unmarshal([]byte(`{"globals":{"variables":[{"key":"k","value":"v"}]},"report":{"created":["k"],"overwritten":["o"],"warnings":["a"],"warningDetails":[{"code":"c","message":"a"}]}}`), &g); err != nil {
		t.Fatal(err)
	}
	if len(g.Globals.Variables) != 1 || g.Globals.Variables[0].Key != "k" || len(g.Report.Created) != 1 || g.Report.Created[0] != "k" ||
		len(g.Report.Overwritten) != 1 || len(g.Report.Warnings) != 1 || len(g.Report.WarningDetails) != 1 || g.Report.WarningDetails[0].Code != "c" {
		t.Errorf("globais lidas = %+v", g)
	}

	var r ImportResult
	if err := json.Unmarshal([]byte(`{"collection":{"id":"c1","name":"Loja"},"source":"resqui","folders":3,"requests":9,"warnings":["a"],"warningDetails":[{"code":"c","message":"a"}]}`), &r); err != nil {
		t.Fatal(err)
	}
	if r.Collection == nil || r.Collection.ID != "c1" || r.Source != "resqui" || r.Folders != 3 || r.Requests != 9 ||
		len(r.Warnings) != 1 || len(r.WarningDetails) != 1 {
		t.Errorf("coleção importada lida = %+v", r)
	}
}
