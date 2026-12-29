package transfer

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/importer"
	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/adapter/outbound/format/postman"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/flow"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/mock"
	domsvc "github.com/lasfh/resqui/internal/domain/service"
	"github.com/lasfh/resqui/internal/domain/shared"
	"github.com/lasfh/resqui/internal/domain/transfer"
)

// exportReadCalls são as chamadas que a exportação de uma coleção faz
// ao repositório, na ordem de sempre; a dos serviços é a última, e só quando
// eles vão junto.
var exportReadCalls = []string{
	"GetCollection c1", "ListFolders c1", "ListRequests c1", "ListEnvironments c1",
	"ListMocks c1", "ListFlows c1", "GetMockConfig c1", "ListServices c1 content=true",
}

// storeFixture devolve o repositório com a coleção de sempre dos testes de
// exportação: duas pastas e três requisições intercaladas na raiz, um
// ambiente, um mock com o estado inicial dos mocks com código, um fluxo de um
// passo, um serviço em contêiner e dois arquivos enviados, um deles já sem
// registro.
func storeFixture() *fakeRepo {
	return &fakeRepo{
		collection: &collection.Collection{
			ID: "c1", Name: "Loja", Description: "a API da loja", Options: collection.DefaultRunOptions(),
			Headers:   []shared.KeyValue{{Key: "X-Colecao", Value: "c", Enabled: true}},
			Variables: []shared.KeyValue{{Key: "base", Value: "https://api.exemplo.com", Enabled: true}},
		},
		folders: []*collection.Folder{
			{ID: "p2", CollectionID: "c1", Name: "Vazia", Position: 3},
			{ID: "p1", CollectionID: "c1", Name: "Auth", Position: 1},
		},
		requests: []*collection.Request{
			{ID: "r3", CollectionID: "c1", Name: "Envio", Method: "POST", URL: "{{base}}/envio", Position: 4, Body: collection.Body{Mode: collection.BodyBinary, FileID: "f1"}},
			{ID: "r1", CollectionID: "c1", FolderID: new("p1"), Name: "Login", Method: "POST", URL: "{{base}}/login", Position: 1},
			{ID: "r2", CollectionID: "c1", Name: "Saúde", Method: "GET", URL: "{{base}}/saude", Position: 2},
			{ID: "r4", CollectionID: "c1", FolderID: new("p1"), Name: "Sumido", Method: "PUT", URL: "{{base}}/sumido", Position: 2, Body: collection.Body{Mode: collection.BodyBinary, FileID: "f-que-sumiu"}},
		},
		envs:     []*environment.Environment{{ID: "e1", CollectionID: "c1", Name: "dev", Variables: []shared.KeyValue{{Key: "base", Value: "http://localhost", Enabled: true}}}},
		mocks:    []*mock.Mock{{ID: "m1", CollectionID: "c1", Name: "ok", Method: "GET", Path: "/ok", Status: 200, Body: "ok", Enabled: true}},
		seed:     `{"contador":1}`,
		flows:    []*flow.Flow{{ID: "fl1", CollectionID: "c1", Name: "Entrar", Steps: []flow.FlowStep{{ID: "s1", RequestID: "r1"}}}},
		services: []domsvc.MockService{{ID: "sv1", CollectionID: "c1", Name: "api", Enabled: true, Approved: true, Mode: "image", Image: "redis:7", Port: 6379, PathPrefix: "/"}},
		files:    map[string]string{"f1": "nota.txt"},
	}
}

// formatPortableItems escreve a árvore portátil numa linha por nó, com o recuo do
// nível: "pasta nome" ou "requisição MÉTODO nome".
func formatPortableItems(nodes []portable.Node, indent string) []string {
	var lines []string
	for _, node := range nodes {
		if node.Type == portable.TypeFolder {
			lines = append(lines, indent+"pasta "+node.Name)
		} else {
			lines = append(lines, indent+"requisição "+node.Method+" "+node.Name)
		}
		lines = append(lines, formatPortableItems(node.Children, indent+"  ")...)
	}
	return lines
}

// A coleção sai, por padrão, no formato do Resqui: o documento inteiro, que
// quem responde serializa, com o nome do arquivo. O banco é lido uma vez, na
// ordem de sempre, e a árvore sai na ordem da tela — pastas e requisições
// intercaladas como a pessoa as arrumou.
func TestExportCollectionResquiFormat(t *testing.T) {
	for _, format := range []string{"", "resqui"} {
		repo := storeFixture()
		out, err := NewService(repo).ExportCollection(t.Context(), "c1", format, false)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(repo.calls, exportReadCalls) {
			t.Errorf("formato %q: o repositório recebeu %q\nquer %q", format, repo.calls, exportReadCalls)
		}
		if out.Filename != "Loja.resqui.json" {
			t.Errorf("formato %q: nome do arquivo = %q", format, out.Filename)
		}
		// Só o documento: o arquivo escrito e os avisos são da exportação
		// para o Postman.
		if out.Document == nil || out.Content != nil || out.Warnings != nil {
			t.Fatalf("formato %q: exportada = %+v; quer só o documento", format, out)
		}
		doc := out.Document
		// Com serviço, o arquivo é do formato 3.
		if doc.Format != portable.FormatServices || doc.Name != "Loja" || doc.Description != "a API da loja" {
			t.Errorf("documento = %q %q %q", doc.Format, doc.Name, doc.Description)
		}
		if len(doc.Headers) != 1 || doc.Headers[0].Key != "X-Colecao" || len(doc.Variables) != 1 || doc.Variables[0].Key != "base" {
			t.Errorf("headers e variáveis da coleção = %+v, %+v", doc.Headers, doc.Variables)
		}
		items := []string{
			"pasta Auth",
			"  requisição POST Login",
			"  requisição PUT Sumido",
			"requisição GET Saúde",
			"pasta Vazia",
			"requisição POST Envio",
		}
		if got := formatPortableItems(doc.Items, ""); !slices.Equal(got, items) {
			t.Errorf("árvore =\n  %s\nquer\n  %s", strings.Join(got, "\n  "), strings.Join(items, "\n  "))
		}
		if len(doc.Environments) != 1 || doc.Environments[0].Name != "dev" || len(doc.Environments[0].Variables) != 1 {
			t.Errorf("ambientes = %+v", doc.Environments)
		}
		if len(doc.Mocks) != 1 || doc.Mocks[0].Name != "ok" || doc.Mocks[0].Path != "/ok" {
			t.Errorf("mocks = %+v", doc.Mocks)
		}
		// O estado inicial dos mocks com código vem da configuração do mock.
		if doc.MockSeed != `{"contador":1}` {
			t.Errorf("estado inicial dos mocks = %q", doc.MockSeed)
		}
		// O passo do fluxo aponta para a requisição pelo caminho dela.
		if len(doc.Flows) != 1 || doc.Flows[0].Name != "Entrar" || len(doc.Flows[0].Steps) != 1 || doc.Flows[0].Steps[0].Request != "Auth/Login" {
			t.Errorf("fluxos = %+v", doc.Flows)
		}
		if len(doc.Services) != 1 || doc.Services[0].Name != "api" || doc.Services[0].Image != "redis:7" {
			t.Errorf("serviços = %+v", doc.Services)
		}
	}
}

// O documento exportado leva os ambientes, os mocks, os fluxos e os serviços
// inteiros, na ordem em que o repositório os devolve — a da tela, e nos mocks
// a que decide qual responde quando dois atendem o mesmo caminho. O mock
// desligado vai junto, desligado. Com uma coisa só em cada lista, e ligada,
// como na coleção de sempre dos testes, a exportação que as invertesse, ou
// que deixasse de fora o que está desligado, passaria.
func TestExportCollectionPreservesRepoOrder(t *testing.T) {
	repo := &fakeRepo{
		collection: &collection.Collection{ID: "c1", Name: "Ordem", Options: collection.DefaultRunOptions()},
		envs:       []*environment.Environment{{ID: "e1", CollectionID: "c1", Name: "b"}, {ID: "e2", CollectionID: "c1", Name: "a"}},
		mocks: []*mock.Mock{
			{ID: "m1", CollectionID: "c1", Name: "c", Method: "GET", Path: "/x", Status: 200, Enabled: true},
			{ID: "m2", CollectionID: "c1", Name: "a", Method: "GET", Path: "/x", Status: 201},
			{ID: "m3", CollectionID: "c1", Name: "b", Method: "GET", Path: "/x", Status: 202, Enabled: true},
		},
		flows: []*flow.Flow{{ID: "f1", CollectionID: "c1", Name: "z"}, {ID: "f2", CollectionID: "c1", Name: "x"}, {ID: "f3", CollectionID: "c1", Name: "y"}},
		services: []domsvc.MockService{
			{ID: "s1", CollectionID: "c1", Name: "zeta", Mode: "image", Image: "redis:7", Port: 6379, PathPrefix: "/z"},
			{ID: "s2", CollectionID: "c1", Name: "alfa", Mode: "image", Image: "redis:7", Port: 6379, PathPrefix: "/a"},
		},
	}
	out, err := NewService(repo).ExportCollection(t.Context(), "c1", "", false)
	if err != nil {
		t.Fatal(err)
	}
	doc := out.Document
	if doc == nil {
		t.Fatalf("exportada = %+v; quer o documento", out)
	}
	var envs, mocks, flows, services []string
	for _, e := range doc.Environments {
		envs = append(envs, e.Name)
	}
	for _, m := range doc.Mocks {
		mocks = append(mocks, m.Name)
	}
	for _, f := range doc.Flows {
		flows = append(flows, f.Name)
	}
	for _, s := range doc.Services {
		services = append(services, s.Name)
	}
	for _, list := range []struct {
		label     string
		got, want []string
	}{
		{"ambientes", envs, []string{"b", "a"}},
		{"mocks", mocks, []string{"c", "a", "b"}},
		{"fluxos", flows, []string{"z", "x", "y"}},
		{"serviços", services, []string{"zeta", "alfa"}},
	} {
		if !slices.Equal(list.got, list.want) {
			t.Errorf("%s exportados na ordem %q, quer a do repositório: %q", list.label, list.got, list.want)
		}
	}
	if len(doc.Mocks) == 3 && (!doc.Mocks[0].Enabled || doc.Mocks[1].Enabled || !doc.Mocks[2].Enabled) {
		t.Errorf("mocks exportados = %+v; quer o do meio desligado, e os outros ligados", doc.Mocks)
	}
}

// A importação de um ambiente e a exportação valem em qualquer coleção: na
// sincronizada com um arquivo — que é somente leitura na ÁRVORE; os ambientes
// continuam sendo da pessoa, e exportar não escreve nada — e na trazida por
// um agente, que não é confiável para rodar scripts, e só para isso. As
// coleções dos outros testes não têm vínculo nem origem, e não distinguiriam
// o serviço que recusasse uma dessas.
func TestSyncedAndAgentCollectionsSupportEnvImportAndExport(t *testing.T) {
	collections := map[string]*collection.Collection{
		"sincronizada": {ID: "c1", Name: "Pets", Options: collection.DefaultRunOptions(), Source: &collection.CollectionSource{Key: "file:///api/pets.json", Path: "api/pets.json", SyncedAt: createdAt}},
		"do agente":    {ID: "c1", Name: "Pets", Options: collection.DefaultRunOptions(), Origin: collection.OriginMCP},
	}
	for label, col := range collections {
		repo := &fakeRepo{collection: col}
		s := NewService(repo)
		imported, err := s.ImportEnvironment(t.Context(), col, []byte(postmanEnvironmentJSON))
		if err != nil || imported.Environment == nil || repo.created.CollectionID != "c1" {
			t.Errorf("na coleção %s, importar um ambiente = %+v, %v; quer o ambiente criado nela", label, imported, err)
		}
		for _, format := range []string{"", "postman"} {
			for _, viaMCP := range []bool{false, true} {
				out, err := s.ExportCollection(t.Context(), "c1", format, viaMCP)
				if err != nil || out.Filename == "" || (out.Document == nil) == (format == "") {
					t.Errorf("a coleção %s, formato %q, viaMCP=%t: exportada = %+v, %v; quer o arquivo", label, format, viaMCP, out, err)
				}
			}
		}
	}
}

// Para o servidor MCP a coleção sai sem os serviços em contêiner — a lista
// deles nem é lida —, e o arquivo volta a ser do formato 2. Vale nos dois
// formatos de exportação.
func TestExportCollectionViaMCPOmitsServices(t *testing.T) {
	withoutServices := exportReadCalls[:len(exportReadCalls)-1]

	repo := storeFixture()
	out, err := NewService(repo).ExportCollection(t.Context(), "c1", "", true)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(repo.calls, withoutServices) {
		t.Errorf("o repositório recebeu %q\nquer %q", repo.calls, withoutServices)
	}
	if doc := out.Document; doc == nil || doc.Format != portable.Format || doc.Services != nil {
		t.Errorf("documento = %+v; quer o formato 2, sem serviços", doc)
	}

	// Na do Postman, sem os serviços não há o aviso de que ficaram de fora.
	repo = storeFixture()
	out, err = NewService(repo).ExportCollection(t.Context(), "c1", "postman", true)
	if err != nil {
		t.Fatal(err)
	}
	if got := repo.calls[:len(withoutServices)]; !slices.Equal(got, withoutServices) || slices.Contains(repo.methods(), "ListServices") {
		t.Errorf("o repositório recebeu %q", repo.calls)
	}
	if slices.ContainsFunc(out.Warnings, func(w portable.Warning) bool { return w.Code == postman.CodeExportServices }) {
		t.Errorf("pelo MCP, os avisos citam os serviços: %+v", out.Warnings)
	}
	// E, para quem não é o MCP, o aviso está lá.
	out, err = NewService(storeFixture()).ExportCollection(t.Context(), "c1", "postman", false)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(out.Warnings, func(w portable.Warning) bool { return w.Code == postman.CodeExportServices }) {
		t.Errorf("os avisos não citam os serviços que ficaram de fora: %+v", out.Warnings)
	}
}

// postmanCollectionJSON é o que se lê de uma coleção escrita para o Postman.
type postmanCollectionJSON struct {
	Info struct {
		PostmanID string `json:"_postman_id"`
		Name      string `json:"name"`
		Schema    string `json:"schema"`
	} `json:"info"`
	Item []json.RawMessage `json:"item"`
}

// A coleção sai na Collection v2.1 do Postman: o arquivo já escrito, com o
// nome dele, e os avisos do que o formato não representa — ainda por
// traduzir: quem os põe no idioma do pedido é quem responde. O id do arquivo
// sai do id da coleção, e o nome de cada arquivo enviado é procurado no
// banco, com o contexto do pedido.
func TestExportCollectionPostmanFormat(t *testing.T) {
	repo := storeFixture()
	out, err := NewService(repo).ExportCollection(withLocale(t, i18n.En), "c1", "postman", false)
	if err != nil {
		t.Fatal(err)
	}
	// As oito leituras de sempre e, de dentro do escritor, o nome de cada
	// arquivo enviado, na ordem da árvore.
	if want := append(slices.Clone(exportReadCalls), "GetFile f-que-sumiu", "GetFile f1"); !slices.Equal(repo.calls, want) {
		t.Errorf("o repositório recebeu %q\nquer %q", repo.calls, want)
	}
	if out.Filename != "Loja.postman_collection.json" {
		t.Errorf("nome do arquivo = %q", out.Filename)
	}
	if out.Document != nil || len(out.Content) == 0 {
		t.Fatalf("exportada = %+v; quer só o arquivo escrito", out)
	}
	var exported postmanCollectionJSON
	if err := json.Unmarshal(out.Content, &exported); err != nil {
		t.Fatalf("o arquivo não é JSON: %v\n%s", err, out.Content)
	}
	if exported.Info.Name != "Loja" || exported.Info.Schema != postman.SchemaV21 || len(exported.Item) != 4 {
		t.Errorf("arquivo = %+v", exported)
	}
	// O id do arquivo é o da coleção c1, e não o que sairia do nome dela.
	byIDRaw, _, err := postman.Export(portable.Collection{Name: "Loja"}, postman.ExportOptions{ID: "c1"})
	if err != nil {
		t.Fatal(err)
	}
	byNameRaw, _, err := postman.Export(portable.Collection{Name: "Loja"}, postman.ExportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var byID, byName postmanCollectionJSON
	if err := json.Unmarshal(byIDRaw, &byID); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(byNameRaw, &byName); err != nil {
		t.Fatal(err)
	}
	if exported.Info.PostmanID != byID.Info.PostmanID || exported.Info.PostmanID == byName.Info.PostmanID {
		t.Errorf("id do arquivo = %q, quer o da coleção c1 (%q)", exported.Info.PostmanID, byID.Info.PostmanID)
	}
	// O arquivo enviado sai pelo nome; o que sumiu do banco, sem nome nenhum
	// — e sem erro: a exportação não falha por ele.
	if !bytes.Contains(out.Content, []byte(`"src": "nota.txt"`)) || !bytes.Contains(out.Content, []byte(`"src": null`)) {
		t.Errorf("o nome dos arquivos enviados no arquivo:\n%s", out.Content)
	}

	// Os avisos vêm como o escritor os deu, com a frase em português: o
	// idioma do pedido (aqui, inglês) é de quem responde.
	codes := make([]string, len(out.Warnings))
	for i, w := range out.Warnings {
		codes[i] = w.Code
	}
	want := []string{
		postman.CodeExportHeadersInherited, postman.CodeExportFileContent, postman.CodeExportEnvironments,
		postman.CodeExportMocks, postman.CodeExportServices, postman.CodeExportFlows,
	}
	if !slices.Equal(codes, want) {
		t.Fatalf("avisos = %q\nquer    %q", codes, want)
	}
	if got, wantMsg := out.Warnings[2].Message, "O ambiente da coleção não cabe numa coleção do Postman: exporte-o como arquivo de ambiente."; got != wantMsg {
		t.Errorf("a frase do aviso = %q\nquer %q", got, wantMsg)
	}
	// E se deixam traduzir por quem responde.
	if got, wantMsg := portable.Localize(out.Warnings, i18n.En)[2].Message, "The collection environment does not fit in a Postman collection: export it as an environment file."; got != wantMsg {
		t.Errorf("a frase do aviso em inglês = %q\nquer %q", got, wantMsg)
	}
}

// A coleção sem nada a avisar sai para o Postman com a lista de avisos
// vazia, e não nula: é o que distingue, na resposta, "nada a avisar" de "esta
// exportação não avisa".
func TestExportCollectionPostmanNoWarnings(t *testing.T) {
	repo := &fakeRepo{collection: &collection.Collection{ID: "c1", Name: "Vazia", Options: collection.DefaultRunOptions()}}
	out, err := NewService(repo).ExportCollection(t.Context(), "c1", "postman", false)
	if err != nil {
		t.Fatal(err)
	}
	if out.Warnings == nil || len(out.Warnings) != 0 {
		t.Errorf("avisos = %#v; quer a lista vazia, e não nula", out.Warnings)
	}
	if out.Document != nil || len(out.Content) == 0 || out.Filename != "Vazia.postman_collection.json" {
		t.Errorf("exportada = %+v", out)
	}
}

// O formato de exportação que não existe é recusado antes de qualquer
// leitura do banco, com a frase que diz os dois que existem — e a comparação
// é exata: outra caixa e espaços em volta não valem.
func TestExportCollectionRejectsUnknownFormat(t *testing.T) {
	msgs := map[i18n.Locale]string{
		i18n.PtBR: `formato de exportação desconhecido: use "resqui" ou "postman"`,
		i18n.En:   `unknown export format: use "resqui" or "postman"`,
		i18n.Es:   `formato de exportación desconocido: usa "resqui" o "postman"`,
	}
	for _, format := range []string{"insomnia", "Postman", "RESQUI", " postman", "postman ", "json", "resqui,postman"} {
		repo := storeFixture()
		out, err := NewService(repo).ExportCollection(t.Context(), "c1", format, false)
		assertFailure(t, err, apperr.InvalidInput, msgs[i18n.PtBR])
		if len(repo.calls) != 0 {
			t.Errorf("formato %q: a recusa foi depois do banco: %q", format, repo.calls)
		}
		if out.Document != nil || out.Content != nil || out.Filename != "" {
			t.Errorf("formato %q: com a recusa veio um arquivo: %+v", format, out)
		}
		for l, want := range msgs {
			if got := i18n.Localize(err, l); got != want {
				t.Errorf("formato %q em %s: %q, quer %q", format, l, got, want)
			}
		}
	}
	// O formato desconhecido vem antes da coleção que não existe.
	repo := &fakeRepo{failures: map[string]error{"GetCollection": shared.ErrNotFound}}
	_, err := NewService(repo).ExportCollection(t.Context(), "nada", "insomnia", false)
	assertFailure(t, err, apperr.InvalidInput, msgs[i18n.PtBR])
}

// O nome do arquivo da coleção é o nome dela já limpo, com a extensão do
// formato; quando a limpeza não deixa nada, vale o nome padrão, no idioma de
// quem pediu.
func TestExportCollectionFilename(t *testing.T) {
	cases := []struct {
		name, format string
		locale       i18n.Locale
		want         string
	}{
		{"Loja API", "", i18n.PtBR, "Loja API.resqui.json"},
		{"Loja API", "postman", i18n.PtBR, "Loja API.postman_collection.json"},
		{"../../etc/passwd", "", i18n.PtBR, "_.._etc_passwd.resqui.json"},
		{`Coleção 1;x"y`, "postman", i18n.PtBR, "Coleção 1;x_y.postman_collection.json"},
		{strings.Repeat("ã", 150), "", i18n.PtBR, strings.Repeat("ã", 100) + ".resqui.json"},
		{"...", "", i18n.PtBR, "colecao.resqui.json"},
		{"...", "", i18n.En, "collection.resqui.json"},
		{"...", "", i18n.Es, "coleccion.resqui.json"},
		{"  ", "postman", i18n.PtBR, "colecao.postman_collection.json"},
		{"  ", "postman", i18n.En, "collection.postman_collection.json"},
		{"  ", "postman", i18n.Es, "coleccion.postman_collection.json"},
		// O nome que sobra da limpeza não é traduzido.
		{"colecao", "", i18n.En, "colecao.resqui.json"},
	}
	for _, tc := range cases {
		repo := &fakeRepo{collection: &collection.Collection{ID: "c1", Name: tc.name, Options: collection.DefaultRunOptions()}}
		out, err := NewService(repo).ExportCollection(withLocale(t, tc.locale), "c1", tc.format, false)
		if err != nil || out.Filename != tc.want {
			t.Errorf("%q, formato %q, em %s: nome do arquivo = %q (%v), quer %q", tc.name, tc.format, tc.locale, out.Filename, err, tc.want)
		}
	}
}

// O escritor do Postman recebe o documento lido do banco e o id da coleção;
// o que ele devolve — o arquivo e os avisos — sai como veio.
func TestExportCollectionPassesDocumentToExporter(t *testing.T) {
	repo := storeFixture()
	s := NewService(repo)
	var received portable.Collection
	var opts postman.ExportOptions
	warnings := []portable.Warning{{Code: "um.aviso", Message: "do escritor"}}
	s.export = func(c portable.Collection, o postman.ExportOptions) ([]byte, []portable.Warning, error) {
		received, opts = c, o
		return []byte("a coleção, como o escritor a devolveu"), warnings, nil
	}
	out, err := s.ExportCollection(t.Context(), "c1", "postman", false)
	if err != nil {
		t.Fatal(err)
	}
	if received.Name != "Loja" || received.Format != portable.FormatServices || len(received.Items) != 4 || len(received.Services) != 1 {
		t.Errorf("o escritor recebeu %+v", received)
	}
	if opts.ID != "c1" || opts.FileName == nil {
		t.Fatalf("as opções do escritor = %+v", opts)
	}
	// Quem dá nome aos arquivos enviados é o banco; o que ele não acha, ou
	// não consegue ler, sai sem nome.
	if got := opts.FileName("f1"); got != "nota.txt" {
		t.Errorf("o nome do arquivo f1 = %q", got)
	}
	if got := opts.FileName("f-que-sumiu"); got != "" {
		t.Errorf("o nome do arquivo que sumiu = %q, quer vazio", got)
	}
	repo.failures = map[string]error{"GetFile": errors.New("disco cheio")}
	if got := opts.FileName("f1"); got != "" {
		t.Errorf("com o banco falhando, o nome do arquivo = %q, quer vazio", got)
	}
	if string(out.Content) != "a coleção, como o escritor a devolveu" || !reflect.DeepEqual(out.Warnings, warnings) || out.Document != nil {
		t.Errorf("exportada = %+v", out)
	}
}

// O defeito do escritor do Postman é falha do servidor com a frase genérica,
// e a causa vai por fora, para o log de quem responde.
func TestExportCollectionExporterFailure(t *testing.T) {
	cause := errors.New("escrever a coleção do Postman: json: tipo que não se escreve")
	s := NewService(storeFixture())
	s.export = func(portable.Collection, postman.ExportOptions) ([]byte, []portable.Warning, error) {
		return []byte("pela metade"), []portable.Warning{{Code: "um.aviso"}}, cause
	}
	out, err := s.ExportCollection(t.Context(), "c1", "postman", false)
	assertGenericError(t, err, "falha interna ao exportar a coleção", cause)
	if out.Filename != "" || out.Content != nil || out.Warnings != nil || out.Document != nil {
		t.Errorf("com a falha veio um arquivo: %+v", out)
	}
}

// resquiFileJSON é uma coleção no formato do Resqui com um pouco de tudo o
// que a importação grava: pasta com requisição, requisição na raiz, ambiente,
// mock com estado inicial, serviço em contêiner marcado à mão como ligado e
// aprovado, e um fluxo com um passo que aponta para o nada.
const resquiFileJSON = `{
	"format": "resqui/collection@3",
	"name": "Loja",
	"description": "a API da loja",
	"environments": [{"name": "dev", "variables": [{"key": "base", "value": "http://localhost", "enabled": true}]}],
	"mocks": [{"name": "ok", "method": "GET", "path": "/ok", "status": 200, "body": "ok", "enabled": true}],
	"mockSeed": "{\"contador\":1}",
	"services": [{"name": "api", "mode": "image", "image": "redis:7", "port": 6379, "pathPrefix": "/", "enabled": true, "approved": true}],
	"flows": [{"name": "Entrar", "description": "o caminho feliz", "steps": [
		{"request": "Auth/Login", "name": "entrar", "disabled": true, "continueOnError": true, "delayMs": 250,
		 "captures": [{"var": "token", "from": "body", "path": "dados.token"}]},
		{"request": "Auth/Sumiu"}
	]}],
	"items": [
		{"type": "folder", "name": "Auth", "children": [
			{"type": "request", "name": "Login", "method": "POST", "url": "http://x/login"}
		]},
		{"type": "request", "name": "Saúde", "method": "GET", "url": "http://x/saude"}
	]
}`

// A coleção do arquivo chega ao repositório inteira, numa gravação só: a
// coleção, a árvore com o caminho de cada requisição, os ambientes, os mocks
// com o estado inicial, os serviços — desligados e não aprovados, diga o
// arquivo o que disser — e os fluxos, cada passo com tudo o que o arquivo
// dizia dele e o caminho da requisição. A resposta conta o que entrou.
func TestImportCollection(t *testing.T) {
	repo := &fakeRepo{}
	out, err := NewService(repo).ImportCollection(t.Context(), []byte(resquiFileJSON), "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{`ImportCollection "Loja"`}; !slices.Equal(repo.calls, want) {
		t.Errorf("o repositório recebeu %q, quer %q", repo.calls, want)
	}
	imp := repo.imported
	if imp.Collection.Name != "Loja" || imp.Collection.Description != "a API da loja" || imp.Collection.Origin != "" {
		t.Errorf("coleção gravada = %+v", imp.Collection)
	}
	tree := []string{"pasta Auth", "  requisição Login ref=Auth/Login chave=", "requisição Saúde ref=Saúde chave="}
	if got := formatTree(imp.Items, ""); !slices.Equal(got, tree) {
		t.Errorf("árvore gravada =\n  %s\nquer\n  %s", strings.Join(got, "\n  "), strings.Join(tree, "\n  "))
	}
	if len(imp.Environments) != 1 || imp.Environments[0].Name != "dev" || len(imp.Environments[0].Variables) != 1 || imp.Environments[0].ID != "" {
		t.Errorf("ambientes gravados = %+v", imp.Environments)
	}
	if len(imp.Mocks) != 1 || imp.Mocks[0].Name != "ok" || imp.Mocks[0].Path != "/ok" || imp.Mocks[0].Status != 200 {
		t.Errorf("mocks gravados = %+v", imp.Mocks)
	}
	if imp.MockSeed != `{"contador":1}` {
		t.Errorf("estado inicial dos mocks = %q", imp.MockSeed)
	}
	if len(imp.Services) != 1 || imp.Services[0].Name != "api" || imp.Services[0].Image != "redis:7" || imp.Services[0].Enabled || imp.Services[0].Approved {
		t.Errorf("serviços gravados = %+v; quer o serviço desligado e não aprovado", imp.Services)
	}
	wantFlow := transfer.ImportFlow{
		Flow: &flow.Flow{Name: "Entrar", Description: "o caminho feliz"},
		Steps: []transfer.ImportFlowStep{
			{
				Name: "entrar", Disabled: true, ContinueOnError: true, DelayMS: 250,
				Captures:   []flow.FlowCapture{{Var: "token", From: "body", Path: "dados.token"}},
				RequestRef: "Auth/Login",
			},
			{RequestRef: "Auth/Sumiu"},
		},
	}
	if len(imp.Flows) != 1 || !reflect.DeepEqual(imp.Flows[0], wantFlow) {
		t.Errorf("fluxos gravados = %+v\nquer %+v", imp.Flows, wantFlow)
	}

	// A resposta: a coleção como o repositório a gravou (a mesma, com o id e
	// as datas), de onde veio e o que o arquivo tinha.
	if out.Collection != imp.Collection || out.Collection.ID != "nova" || out.Collection.CreatedAt != createdAt {
		t.Errorf("coleção da resposta = %+v", out.Collection)
	}
	if out.Source != importer.SourceResqui || out.Folders != 1 || out.Requests != 2 {
		t.Errorf("resposta = origem %q, %d pasta(s), %d requisição(ões)", out.Source, out.Folders, out.Requests)
	}
	// O aviso do serviço, que chegou desligado, e nenhum de passo perdido: o
	// repositório de mentira não descartou nenhum.
	if len(out.WarningDetails) != 1 || out.WarningDetails[0].Code != portable.CodeServiceNeedsApproval || len(out.Warnings) != 1 || out.Warnings[0] != out.WarningDetails[0].Message {
		t.Errorf("avisos = %+v e %q", out.WarningDetails, out.Warnings)
	}
}

// A coleção sem nada a avisar responde as duas listas de avisos vazias, e
// não nulas.
func TestImportCollectionNoWarnings(t *testing.T) {
	out, err := NewService(&fakeRepo{}).ImportCollection(t.Context(), []byte(`{"format":"resqui/collection@2","name":"R","items":[]}`), "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if out.Warnings == nil || len(out.Warnings) != 0 || out.WarningDetails == nil || len(out.WarningDetails) != 0 {
		t.Errorf("avisos = %#v e %#v; quer as duas listas vazias, e não nulas", out.Warnings, out.WarningDetails)
	}
	if out.Source != importer.SourceResqui || out.Folders != 0 || out.Requests != 0 {
		t.Errorf("resposta = %+v", out)
	}
}

// unorderedFileJSON é uma coleção no formato do Resqui em que nenhuma lista
// está em ordem alfabética: os ambientes, os mocks (os três atendem o mesmo
// caminho, e o do meio está desligado), os serviços, os fluxos e os passos de
// um deles.
const unorderedFileJSON = `{
	"format": "resqui/collection@3",
	"name": "Ordem",
	"environments": [{"name": "b"}, {"name": "a"}],
	"mocks": [
		{"name": "c", "method": "GET", "path": "/x", "status": 200, "enabled": true},
		{"name": "a", "method": "GET", "path": "/x", "status": 201, "enabled": false},
		{"name": "b", "method": "GET", "path": "/x", "status": 202, "enabled": true}
	],
	"services": [
		{"name": "zeta", "mode": "image", "image": "redis:7", "port": 6379, "pathPrefix": "/z"},
		{"name": "alfa", "mode": "image", "image": "redis:7", "port": 6379, "pathPrefix": "/a"}
	],
	"flows": [
		{"name": "z", "steps": [{"request": "segunda", "name": "s2"}, {"request": "primeira", "name": "s1"}]},
		{"name": "x", "steps": []},
		{"name": "y", "steps": [{"request": "primeira"}]}
	],
	"items": [
		{"type": "request", "name": "primeira", "method": "GET", "url": "http://x/1"},
		{"type": "request", "name": "segunda", "method": "GET", "url": "http://x/2"}
	]
}`

// O que o arquivo traz em lista chega ao repositório inteiro e na ordem do
// arquivo. É pela ordem em que chegam que o repositório dá a posição de cada
// mock, de cada serviço e de cada fluxo — e a dos mocks decide qual responde
// quando dois atendem o mesmo caminho. O mock desligado entra como os outros,
// desligado. Com uma coisa só em cada lista, e ligada, como nos outros testes,
// a importação que as invertesse, ou que deixasse de fora o que está
// desligado, passaria.
func TestImportCollectionPreservesFileOrder(t *testing.T) {
	repo := &fakeRepo{}
	out, err := NewService(repo).ImportCollection(t.Context(), []byte(unorderedFileJSON), "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	imp := repo.imported
	var envs, mocks, services, flows []string
	for _, e := range imp.Environments {
		envs = append(envs, e.Name)
	}
	for _, m := range imp.Mocks {
		mocks = append(mocks, m.Name)
	}
	for _, s := range imp.Services {
		services = append(services, s.Name)
	}
	for _, f := range imp.Flows {
		steps := make([]string, len(f.Steps))
		for i, step := range f.Steps {
			steps[i] = step.RequestRef
		}
		flows = append(flows, f.Flow.Name+" "+strings.Join(steps, ","))
	}
	for _, list := range []struct {
		label     string
		got, want []string
	}{
		{"ambientes", envs, []string{"b", "a"}},
		{"mocks", mocks, []string{"c", "a", "b"}},
		{"serviços", services, []string{"zeta", "alfa"}},
		{"fluxos, com os passos", flows, []string{"z segunda,primeira", "x ", "y primeira"}},
	} {
		if !slices.Equal(list.got, list.want) {
			t.Errorf("%s gravados na ordem %q, quer a do arquivo: %q", list.label, list.got, list.want)
		}
	}
	if len(imp.Mocks) == 3 && (!imp.Mocks[0].Enabled || imp.Mocks[1].Enabled || !imp.Mocks[2].Enabled) {
		t.Errorf("mocks gravados = %+v; quer o do meio desligado, e os outros ligados", imp.Mocks)
	}
	// Os avisos dos serviços saem na ordem deles.
	want := []string{
		`O serviço "zeta" chegou desligado: confira o que ele roda e aprove-o antes de ligar.`,
		`O serviço "alfa" chegou desligado: confira o que ele roda e aprove-o antes de ligar.`,
	}
	if !slices.Equal(out.Warnings, want) {
		t.Errorf("avisos =\n  %s\nquer\n  %s", strings.Join(out.Warnings, "\n  "), strings.Join(want, "\n  "))
	}
}

// As duas listas de avisos da resposta não dependem de o importador devolver
// a dele vazia: com a lista nula, e sem serviço nem passo perdido a avisar,
// elas saem vazias do mesmo jeito.
func TestImportCollectionWithNilImporterWarnings(t *testing.T) {
	s := NewService(&fakeRepo{})
	s.load = func([]byte, string, i18n.Locale) (importer.Result, error) {
		return importer.Result{Collection: portable.Collection{Name: "Sem avisos"}, Source: importer.SourceResqui}, nil
	}
	out, err := s.ImportCollection(t.Context(), []byte(`{}`), "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if out.Warnings == nil || len(out.Warnings) != 0 || out.WarningDetails == nil || len(out.WarningDetails) != 0 {
		t.Errorf("avisos = %#v e %#v; quer as duas listas vazias, e não nulas", out.Warnings, out.WarningDetails)
	}
}

// A coleção importada pelo servidor MCP nasce marcada, e basta um dos dois
// sinais: a origem informada, com o valor exato, ou o header do cliente.
// Qualquer outro valor de origem é ignorado, e a coleção nasce confiável.
func TestImportCollectionMarksMCPOrigin(t *testing.T) {
	cases := []struct {
		origin string
		viaMCP bool
		want   string
	}{
		{"", false, ""},
		{"mcp", false, collection.OriginMCP},
		{"MCP", false, ""},
		{"Mcp", false, ""},
		{" mcp", false, ""},
		{"mcp ", false, ""},
		{"qualquer", false, ""},
		{"", true, collection.OriginMCP},
		{"mcp", true, collection.OriginMCP},
		{"MCP", true, collection.OriginMCP},
		{"qualquer", true, collection.OriginMCP},
	}
	for _, tc := range cases {
		repo := &fakeRepo{}
		out, err := NewService(repo).ImportCollection(t.Context(), []byte(`{"format":"resqui/collection@2","name":"Do agente","items":[]}`), "", tc.origin, tc.viaMCP)
		if err != nil {
			t.Fatal(err)
		}
		if got := repo.imported.Collection.Origin; got != tc.want || out.Collection.Origin != tc.want {
			t.Errorf("origem %q, viaMCP=%t: gravada com a origem %q (resposta %q), quer %q", tc.origin, tc.viaMCP, got, out.Collection.Origin, tc.want)
		}
	}
}

// untitledOpenAPIJSON é um documento OpenAPI sem título, com uma operação.
const untitledOpenAPIJSON = `{"openapi":"3.0.0","info":{"version":"1"},"paths":{"/pets":{"get":{"responses":{"200":{"description":"ok"}}}}}}`

// O nome do arquivo dá nome ao OpenAPI sem título, e do caminho informado só
// o nome base conta. E a chave da operação, que o conversor OpenAPI dá a cada
// requisição, não é gravada: a coleção importada é comum, e não sincronizada.
func TestImportCollectionUsesFilenameAndClearsSourceKeys(t *testing.T) {
	repo := &fakeRepo{}
	out, err := NewService(repo).ImportCollection(t.Context(), []byte(untitledOpenAPIJSON), `C:\pastas\secretas/pets.openapi.json`, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if repo.imported.Collection.Name != "pets.openapi" || out.Source != importer.SourceOpenAPI {
		t.Errorf("coleção gravada = %q, origem %q; quer o nome pets.openapi", repo.imported.Collection.Name, out.Source)
	}
	// O conversor dá a chave: a árvore, antes da importação, a tem.
	parsed, err := importer.LoadNamedLocalized([]byte(untitledOpenAPIJSON), "pets.openapi.json", i18n.PtBR)
	if err != nil {
		t.Fatal(err)
	}
	withKeys := formatTree(BuildImportTree(parsed.Collection.Items, nil), "")
	if !slices.ContainsFunc(withKeys, func(line string) bool { return strings.HasSuffix(line, "chave=GET /pets") }) {
		t.Fatalf("o conversor não deu a chave da operação: %q", withKeys)
	}
	saved := formatTree(repo.imported.Items, "")
	if len(saved) != len(withKeys) || slices.ContainsFunc(saved, func(line string) bool {
		return !strings.HasSuffix(line, "chave=") && strings.Contains(line, "chave=")
	}) {
		t.Errorf("a árvore gravada tem chave de operação:\n  %s", strings.Join(saved, "\n  "))
	}
}

// O importador recebe o arquivo como veio, o nome base do arquivo informado
// e o idioma de quem pediu: é com eles que ele dá nome ao que veio sem nome e
// aponta a linha de um .json quebrado.
func TestImportCollectionPassesFileToImporter(t *testing.T) {
	cases := []struct {
		file   string
		locale i18n.Locale
		name   string
	}{
		{"", i18n.PtBR, ""},
		{"api.json", i18n.En, "api.json"},
		{"/home/fulano/api/pets.yaml", i18n.Es, "pets.yaml"},
		{`C:\Users\fulano\api.json`, i18n.PtBR, "api.json"},
		{"../..", i18n.PtBR, ""},
	}
	for _, tc := range cases {
		s := NewService(&fakeRepo{})
		var rawStr, name string
		var locale i18n.Locale
		s.load = func(raw []byte, fileName string, l i18n.Locale) (importer.Result, error) {
			rawStr, name, locale = string(raw), fileName, l
			return importer.Result{Collection: portable.Collection{Name: "Lida"}, Source: importer.SourcePostman}, nil
		}
		out, err := s.ImportCollection(withLocale(t, tc.locale), []byte("o arquivo, como veio"), tc.file, "", false)
		if err != nil {
			t.Fatal(err)
		}
		if rawStr != "o arquivo, como veio" || name != tc.name || locale != tc.locale {
			t.Errorf("arquivo %q em %s: o importador recebeu %q, %q e %s", tc.file, tc.locale, rawStr, name, locale)
		}
		// A origem da resposta é a que o importador disse.
		if out.Source != importer.SourcePostman || out.Collection.Name != "Lida" {
			t.Errorf("resposta = %+v", out)
		}
	}
}

// O erro do conteúdo do arquivo é entrada inválida, com a frase do
// importador, e nada é gravado. Com o nome de um .json, a frase aponta a
// linha e a coluna.
func TestImportCollectionRejectsInvalidFile(t *testing.T) {
	cases := []struct{ name, file, filename, msg string }{
		{
			"não reconhecido", `{"foo":"bar"}`, "",
			"arquivo não reconhecido: esperava uma coleção do Resqui, um export do Postman (Collection v2.1) ou um documento OpenAPI/Swagger",
		},
		{"texto qualquer", "isto não é arquivo: [", "", "o arquivo não é um JSON nem um YAML válido"},
		{"JSON quebrado, com o nome do arquivo", "{\n  \"openapi\": \"3.0.0\",\n  \"paths\": {", "/tmp/api.json", "o arquivo não é um JSON válido (linha 3, coluna 12): unexpected end of JSON input"},
		{
			"coleção v1 do Postman", `{"id":"1","name":"Velha","order":[],"requests":[]}`, "",
			`esta é uma coleção no formato antigo (v1) do Postman ("Velha"), que o Resqui não lê: no Postman, exporte-a novamente escolhendo Collection v2.1`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepo{}
			out, err := NewService(repo).ImportCollection(t.Context(), []byte(tc.file), tc.filename, "", false)
			assertFailure(t, err, apperr.InvalidInput, tc.msg)
			if !importer.IsContentError(err) {
				t.Errorf("o erro do importador não é alcançável em %v", err)
			}
			if len(repo.calls) != 0 {
				t.Errorf("o arquivo recusado chegou ao banco: %q", repo.calls)
			}
			if out.Collection != nil || out.Warnings != nil || out.WarningDetails != nil {
				t.Errorf("com a recusa veio uma resposta: %+v", out)
			}
		})
	}
}

// O que o importador devolve e não é erro do conteúdo é defeito de um
// conversor: falha do servidor com a frase genérica, a causa por fora, para
// o log de quem responde, e nada gravado.
func TestImportCollectionConverterFailure(t *testing.T) {
	cause := errors.New("importar o arquivo: falha interna do conversor: índice fora da lista")
	repo := &fakeRepo{}
	s := NewService(repo)
	s.load = func([]byte, string, i18n.Locale) (importer.Result, error) {
		return importer.Result{Collection: portable.Collection{Name: "pela metade"}}, cause
	}
	out, err := s.ImportCollection(t.Context(), []byte(`{}`), "", "", false)
	assertGenericError(t, err, "falha interna ao importar o arquivo", cause)
	if len(repo.calls) != 0 {
		t.Errorf("com o defeito do conversor, o banco foi chamado: %q", repo.calls)
	}
	if out.Collection != nil {
		t.Errorf("com a falha veio uma resposta: %+v", out)
	}
}

// Os avisos da importação vêm numa ordem só nas duas listas — primeiro os do
// conversor, depois os dos serviços, e por último os passos de fluxo que o
// repositório descartou —, e saem no idioma de quem importou: os dos
// conversores, pela frase guardada; o do passo perdido, escrito aqui.
func TestImportCollectionWarningsOrderAndLocale(t *testing.T) {
	msgs := map[i18n.Locale][]string{
		i18n.PtBR: {
			"1 variável sem nome foi ignorada.",
			`O serviço "api" chegou desligado: confira o que ele roda e aprove-o antes de ligar.`,
			`o fluxo "Entrar" perdeu um passo: nenhuma requisição em "Auth/Sumiu".`,
			`o fluxo "Sair" perdeu um passo: nenhuma requisição em "Outra".`,
		},
		i18n.En: {
			"1 unnamed variable was ignored.",
			`The service "api" arrived turned off: check what it runs and approve it before turning it on.`,
			`flow "Entrar" lost a step: no request at "Auth/Sumiu".`,
			`flow "Sair" lost a step: no request at "Outra".`,
		},
		i18n.Es: {
			"Se ignoró 1 variable sin nombre.",
			`El servicio "api" llegó apagado: revisa lo que ejecuta y apruébalo antes de encenderlo.`,
			`el flujo "Entrar" perdió un paso: ninguna solicitud en "Auth/Sumiu".`,
			`el flujo "Sair" perdió un paso: ninguna solicitud en "Outra".`,
		},
	}
	codes := []string{postman.CodeRowUnnamed, portable.CodeServiceNeedsApproval, portable.CodeFlowStepMissing, portable.CodeFlowStepMissing}
	paths := []string{"", "", "Auth/Sumiu", "Outra"}
	for l, want := range msgs {
		repo := &fakeRepo{missing: []transfer.MissingFlowStep{{Flow: "Entrar", RequestRef: "Auth/Sumiu"}, {Flow: "Sair", RequestRef: "Outra"}}}
		s := NewService(repo)
		// O conversor devolve um aviso traduzível, como os de verdade, e um
		// serviço, que ganha o aviso dele.
		s.load = func([]byte, string, i18n.Locale) (importer.Result, error) {
			return importer.Result{
				Collection: portable.Collection{Name: "Loja", Services: []portable.Service{{Name: "api"}}},
				Source:     importer.SourceResqui,
				Warnings:   []portable.Warning{portable.NewWarning(postman.CodeRowUnnamed, "", i18n.New("1 variável sem nome foi ignorada."))},
			}, nil
		}
		out, err := s.ImportCollection(withLocale(t, l), []byte(`{}`), "", "", false)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(out.Warnings, want) {
			t.Errorf("%s: frases =\n  %s\nquer\n  %s", l, strings.Join(out.Warnings, "\n  "), strings.Join(want, "\n  "))
		}
		if len(out.WarningDetails) != len(want) {
			t.Fatalf("%s: %d avisos com código, quer %d", l, len(out.WarningDetails), len(want))
		}
		for i, w := range out.WarningDetails {
			if w.Code != codes[i] || w.Path != paths[i] || w.Message != want[i] {
				t.Errorf("%s: aviso %d = %+v; quer o código %q, o caminho %q e a frase %q", l, i, w, codes[i], paths[i], want[i])
			}
		}
	}
}

// A chave da operação sai de toda requisição da árvore, em qualquer nível, e
// as pastas ficam como estão.
func TestClearSourceKeys(t *testing.T) {
	tree := BuildImportTree([]portable.Node{
		requestNode("na raiz", "GET /raiz"),
		folderNode("A", requestNode("no primeiro nível", "GET /a"), folderNode("B", requestNode("no segundo", "GET /a/b"), folderNode("Vazia"))),
		requestNode("sem chave", ""),
	}, nil)
	clearSourceKeys(tree)
	want := []string{
		"requisição na raiz ref=na raiz chave=",
		"pasta A",
		"  requisição no primeiro nível ref=A/no primeiro nível chave=",
		"  pasta B",
		"    requisição no segundo ref=A/B/no segundo chave=",
		"    pasta Vazia",
		"requisição sem chave ref=sem chave chave=",
	}
	if got := formatTree(tree, ""); !slices.Equal(got, want) {
		t.Errorf("árvore =\n  %s\nquer\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
	// O nó vazio — o do tipo que a árvore não conhece — não derruba a limpeza.
	clearSourceKeys([]transfer.ImportNode{{}, {Children: []transfer.ImportNode{{}}}})
	clearSourceKeys(nil)
}
