package transfer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/curl"
	"github.com/lasfh/resqui/internal/adapter/outbound/format/importer"
	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/adapter/outbound/format/postman"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/i18n"
	domsvc "github.com/lasfh/resqui/internal/domain/service"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Os arquivos do Postman dos testes.
const (
	// postmanEnvironmentJSON é um arquivo de ambiente, com uma variável de cada
	// jeito: comum, secreta e desligada, esta com descrição.
	postmanEnvironmentJSON = `{
		"id": "5a5f1c3e-0000-4000-8000-000000000001",
		"name": "Produção",
		"values": [
			{"key": "host", "value": "https://api.exemplo.com", "type": "default", "enabled": true},
			{"key": "token", "value": "s3gr3d0", "type": "secret", "enabled": true},
			{"key": "velha", "value": "x", "type": "default", "enabled": false, "description": "não se usa mais"}
		],
		"_postman_variable_scope": "environment"
	}`
	// postmanGlobalsJSON é um arquivo de globais com as mesmas três variáveis.
	postmanGlobalsJSON = `{
		"name": "Globals",
		"values": [
			{"key": "host", "value": "https://api.exemplo.com", "type": "default", "enabled": true},
			{"key": "token", "value": "s3gr3d0", "type": "secret", "enabled": true},
			{"key": "velha", "value": "x", "type": "default", "enabled": false, "description": "não se usa mais"}
		],
		"_postman_variable_scope": "globals"
	}`
	// unnamedVarsJSON é uma lista de variáveis em que duas não têm nome:
	// a leitura as ignora, e avisa.
	unnamedVarsJSON = `{"name":"Produção","values":[{"key":"host","value":"h","enabled":true},{"key":"","value":"sem nome"},{"key":"","value":"outra"}]}`
)

// withLocale devolve um contexto com o idioma l, como o do pedido.
func withLocale(t *testing.T, l i18n.Locale) context.Context {
	t.Helper()
	return i18n.WithLocale(t.Context(), l)
}

// O construtor liga os três conversores de verdade: os campos só existem para
// o teste simular um defeito deles, e o serviço que nascesse com outra função
// converteria com ela em produção.
func TestNewServiceUsesRealConverters(t *testing.T) {
	repo := &fakeRepo{}
	s := NewService(repo)
	if s.repo != repo {
		t.Errorf("o serviço não guardou o repositório que recebeu")
	}
	ptr := func(f any) uintptr { return reflect.ValueOf(f).Pointer() }
	if ptr(s.load) != ptr(importer.LoadNamedLocalized) {
		t.Errorf("load não é importer.LoadNamedLocalized")
	}
	if ptr(s.export) != ptr(postman.Export) {
		t.Errorf("export não é postman.Export")
	}
	if ptr(s.writeGlobals) != ptr(postman.WriteGlobals) {
		t.Errorf("writeGlobals não é postman.WriteGlobals")
	}
}

// A detecção diz o tipo e o nome que o arquivo declara, sem erro nenhum, e só
// o que não tem por onde entrar — o formato v1 do Postman e o que não se
// reconhece — vem com a frase. O banco não é tocado.
func TestDetectImport(t *testing.T) {
	const unrecognized = "arquivo não reconhecido: esperava uma coleção do Resqui, um export do Postman (Collection v2.1) ou um documento OpenAPI/Swagger"
	cases := []struct {
		name, file string
		want       dto.Detection
	}{
		{
			"coleção do Postman", `{"info":{"name":"Loja API","schema":"https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},"item":[]}`,
			dto.Detection{Kind: portable.KindPostmanCollection, Name: "Loja API"},
		},
		{"ambiente do Postman", postmanEnvironmentJSON, dto.Detection{Kind: portable.KindPostmanEnvironment, Name: "Produção"}},
		{"globais do Postman", postmanGlobalsJSON, dto.Detection{Kind: portable.KindPostmanGlobals, Name: "Globals"}},
		{"coleção do Resqui", `{"format":"resqui/collection@2","name":"R","items":[]}`, dto.Detection{Kind: portable.KindResqui, Name: "R"}},
		{"OpenAPI", `{"openapi":"3.0.0","info":{"title":"Pets"},"paths":{}}`, dto.Detection{Kind: portable.KindOpenAPI, Name: "Pets"}},
		{"comando cURL", "curl https://api.exemplo.com/x", dto.Detection{Kind: portable.KindCurl}},
		{
			// A detecção do formato não reconhece o prompt nem o caminho do
			// programa; quem reconhece é o leitor de cURL, e só porque nada
			// mais reconheceu o conteúdo. Sem frase: é um comando, e entra.
			"comando cURL com prompt e caminho", "$ /usr/bin/curl -s https://api.exemplo.com/x", dto.Detection{Kind: portable.KindCurl},
		},
		{
			// O leitor de cURL recebe o arquivo como veio, com a caixa dele: o
			// método, o endereço e os cabeçalhos em maiúsculas não mudam o que
			// o comando é.
			"comando cURL com prompt, caminho e maiúsculas", "$ /usr/bin/curl -X POST https://API.exemplo.com/Itens -H 'Accept: */*'",
			dto.Detection{Kind: portable.KindCurl},
		},
		{
			"coleção v1 do Postman", `{"id":"1","name":"Velha","order":[],"requests":[]}`,
			dto.Detection{
				Kind: portable.KindPostmanCollectionV1, Name: "Velha",
				Message: `esta é uma coleção no formato antigo (v1) do Postman ("Velha"), que o Resqui não lê: no Postman, exporte-a novamente escolhendo Collection v2.1`,
			},
		},
		{
			// O leitor de cURL pula as linhas de comentário de antes do
			// comando, e por isso diria "é um comando" deste documento. Ele só
			// é consultado quando nada mais reconheceu o conteúdo: o documento
			// continua sendo o que é.
			"OpenAPI em YAML com um comentário que parece comando",
			"# curl https://api.exemplo.com/pets\nopenapi: 3.0.0\ninfo: {title: Pets}\npaths: {}\n",
			dto.Detection{Kind: portable.KindOpenAPI, Name: "Pets"},
		},
		{"JSON qualquer", `{"foo":"bar"}`, dto.Detection{Kind: portable.KindUnknown, Message: unrecognized}},
		{"lista", `[1,2]`, dto.Detection{Kind: portable.KindUnknown, Message: unrecognized}},
		{"YAML qualquer", "a: 1\nb: 2\n", dto.Detection{Kind: portable.KindUnknown, Message: unrecognized}},
		{
			// O que nem estruturado é: a detecção falha, e a frase é a do
			// conteúdo que não se lê.
			"texto qualquer", "isto não é arquivo: [",
			dto.Detection{Kind: portable.KindUnknown, Message: "o arquivo não é um JSON nem um YAML válido"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepo{}
			got, err := NewService(repo).DetectImport(t.Context(), []byte(tc.file))
			if err != nil {
				t.Fatalf("a detecção devolveu erro: %v", err)
			}
			if got != tc.want {
				t.Errorf("detecção = %+v\nquer       %+v", got, tc.want)
			}
			if len(repo.calls) != 0 {
				t.Errorf("a detecção foi ao banco: %q", repo.calls)
			}
		})
	}
}

// A frase da detecção sai no idioma de quem pediu, e é a mesma que a
// importação do mesmo arquivo responderia: as duas rotas nunca discordam
// sobre o motivo da recusa.
func TestDetectImportMatchesImportMessageAndLocale(t *testing.T) {
	msgs := map[string]map[i18n.Locale]string{
		`{"id":"1","name":"Velha","order":[],"requests":[]}`: {
			i18n.PtBR: `esta é uma coleção no formato antigo (v1) do Postman ("Velha"), que o Resqui não lê: no Postman, exporte-a novamente escolhendo Collection v2.1`,
			i18n.En:   `this is a collection in the old Postman format (v1) ("Velha"), which Resqui does not read: in Postman, export it again choosing Collection v2.1`,
			i18n.Es:   `esta es una colección en el formato antiguo (v1) de Postman ("Velha"), que Resqui no lee: en Postman, vuelve a exportarla eligiendo Collection v2.1`,
		},
		`{"foo":"bar"}`: {
			i18n.PtBR: "arquivo não reconhecido: esperava uma coleção do Resqui, um export do Postman (Collection v2.1) ou um documento OpenAPI/Swagger",
			i18n.En:   "unrecognized file: expected a Resqui collection, a Postman export (Collection v2.1) or an OpenAPI/Swagger document",
			i18n.Es:   "archivo no reconocido: se esperaba una colección de Resqui, una exportación de Postman (Collection v2.1) o un documento OpenAPI/Swagger",
		},
		"isto não é arquivo: [": {
			i18n.PtBR: "o arquivo não é um JSON nem um YAML válido",
			i18n.En:   "the file is not valid JSON or YAML",
			i18n.Es:   "el archivo no es un JSON ni un YAML válido",
		},
	}
	for file, byLocale := range msgs {
		for l, want := range byLocale {
			s := NewService(&fakeRepo{})
			d, err := s.DetectImport(withLocale(t, l), []byte(file))
			if err != nil || d.Message != want {
				t.Errorf("%s, %.20q: frase = %q (%v)\nquer %q", l, file, d.Message, err, want)
			}
			// A importação recusa o mesmo arquivo com a mesma frase.
			_, err = s.ImportCollection(withLocale(t, l), []byte(file), "", "", false)
			if err == nil || i18n.Localize(err, l) != want {
				t.Errorf("%s, %.20q: a importação responde %q, e a detecção, %q", l, file, i18n.Localize(err, l), want)
			}
		}
	}
}

// O comando cURL vira o rascunho de uma requisição, sem id nem coleção, e os
// avisos do que não coube vêm sempre numa lista — vazia, e não nula, quando
// não há o que avisar. Nada é gravado.
func TestImportCurl(t *testing.T) {
	repo := &fakeRepo{}
	s := NewService(repo)

	out, err := s.ImportCurl(t.Context(), `curl -X PUT 'https://api.exemplo.com/itens/1' -H 'X-Um: 1' -d @/etc/passwd`)
	if err != nil {
		t.Fatal(err)
	}
	if out.Request.Method != "PUT" || out.Request.URL != "https://api.exemplo.com/itens/1" || out.Request.ID != "" || out.Request.CollectionID != "" {
		t.Errorf("rascunho = %+v", out.Request)
	}
	if len(out.Request.Headers) != 1 || out.Request.Headers[0].Key != "X-Um" || out.Request.Headers[0].Value != "1" {
		t.Errorf("headers do rascunho = %+v", out.Request.Headers)
	}
	// O arquivo local não é lido: vira aviso.
	if want := []string{`O corpo viria do arquivo "/etc/passwd", que o Resqui não lê: escolha o arquivo no corpo da requisição.`}; !slices.Equal(out.Warnings, want) {
		t.Errorf("avisos = %q, quer %q", out.Warnings, want)
	}

	clean, err := s.ImportCurl(t.Context(), "curl https://api.exemplo.com")
	if err != nil {
		t.Fatal(err)
	}
	if clean.Warnings == nil || len(clean.Warnings) != 0 {
		t.Errorf("sem avisos, a lista = %#v; quer vazia, e não nula", clean.Warnings)
	}
	if clean.Request.Method != "GET" || clean.Request.URL != "https://api.exemplo.com" {
		t.Errorf("rascunho = %+v", clean.Request)
	}
	if len(repo.calls) != 0 {
		t.Errorf("a leitura do comando foi ao banco: %q", repo.calls)
	}
}

// As recusas do comando cURL, com o tipo de cada uma: o comando em branco e o
// que não se lê são entrada inválida; o que passa do teto do leitor é grande
// demais — e quem mede é o leitor, e não o teto do corpo do pedido.
func TestImportCurlRejections(t *testing.T) {
	cases := []struct {
		name, command string
		kind          apperr.Kind
		msg           string
	}{
		{"vazio", "", apperr.InvalidInput, "informe o comando cURL"},
		{"só espaços", " \t\n ", apperr.InvalidInput, "informe o comando cURL"},
		{"não é cURL", "ls -la", apperr.InvalidInput, "importar cURL: o texto não é um comando cURL: ele precisa começar com `curl`"},
		{"sem URL", "curl -X GET", apperr.InvalidInput, "importar cURL: não encontrei a URL no comando"},
		{"grande demais", "curl https://x -d '" + strings.Repeat("a", curl.MaxCommandBytes) + "'", apperr.TooLarge, "importar cURL: o comando passa de 1 MiB"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := NewService(&fakeRepo{}).ImportCurl(t.Context(), tc.command)
			assertFailure(t, err, tc.kind, tc.msg)
			if out.Warnings != nil || out.Request.URL != "" {
				t.Errorf("com a recusa veio um rascunho: %+v", out)
			}
		})
	}

	// A sentinela do teto continua alcançável: é por ela que o tipo é decidido.
	_, err := NewService(&fakeRepo{}).ImportCurl(t.Context(), "curl https://x -d '"+strings.Repeat("a", curl.MaxCommandBytes)+"'")
	if !errors.Is(err, curl.ErrTooLarge) {
		t.Errorf("o erro do comando grande demais não é curl.ErrTooLarge: %v", err)
	}
	// O comando do tamanho exato do teto ainda é lido.
	atLimit := "curl https://x -d '" + strings.Repeat("a", curl.MaxCommandBytes-len("curl https://x -d ''")) + "'"
	if _, err := NewService(&fakeRepo{}).ImportCurl(t.Context(), atLimit); err != nil {
		t.Errorf("o comando de %d bytes foi recusado: %v", len(atLimit), err)
	}
}

// Os avisos do comando cURL saem no idioma de quem pediu, e as recusas se
// deixam traduzir: a frase é criada pelo i18n.
func TestImportCurlInCallerLocale(t *testing.T) {
	warnings := map[i18n.Locale]string{
		i18n.PtBR: `O corpo viria do arquivo "/etc/passwd", que o Resqui não lê: escolha o arquivo no corpo da requisição.`,
		i18n.En:   `The body would come from the file "/etc/passwd", which Resqui does not read: choose the file in the request body.`,
		i18n.Es:   `El cuerpo vendría del archivo "/etc/passwd", que Resqui no lee: elige el archivo en el cuerpo de la solicitud.`,
	}
	rejections := map[i18n.Locale]string{
		i18n.PtBR: "informe o comando cURL",
		i18n.En:   "provide the cURL command",
		i18n.Es:   "indica el comando cURL",
	}
	for l, want := range warnings {
		s := NewService(&fakeRepo{})
		out, err := s.ImportCurl(withLocale(t, l), `curl https://api.exemplo.com -d @/etc/passwd`)
		if err != nil || !slices.Equal(out.Warnings, []string{want}) {
			t.Errorf("%s: avisos = %q (%v), quer %q", l, out.Warnings, err, want)
		}
		_, err = s.ImportCurl(withLocale(t, l), "")
		if got := i18n.Localize(err, l); got != rejections[l] {
			t.Errorf("%s: recusa = %q, quer %q", l, got, rejections[l])
		}
	}
}

// A busca de antes do arquivo só repassa: o serviço pede ao repositório o id
// que recebeu e devolve o registro que veio — o mesmo, e não uma cópia.
func TestGetCollection(t *testing.T) {
	stored := &collection.Collection{ID: "c1", Name: "Loja"}
	repo := &fakeRepo{collection: stored}
	c, err := NewService(repo).GetCollection(t.Context(), "c1")
	if err != nil || c != stored {
		t.Errorf("GetCollection = %p %+v, %v; quer o registro do repositório (%p)", c, c, err, stored)
	}
	if want := []string{"GetCollection c1"}; !slices.Equal(repo.calls, want) {
		t.Errorf("o repositório recebeu %q, quer %q", repo.calls, want)
	}
}

// O id que a operação recebe é o que o repositório recebe, sem aparar e sem
// trocar a caixa: quem diz se ele é de alguma coleção, ou de algum ambiente,
// é o banco, que compara os ids como estão. Os ids dos outros testes (c1, e1)
// não distinguem o serviço que "limpasse" o id antes de procurar — e esse
// acharia a coleção de quem escreveu o id dela de outro jeito.
func TestIDPassedVerbatimToRepository(t *testing.T) {
	const id = "Col 1\t"
	repo := &fakeRepo{}
	s := NewService(repo)
	if _, err := s.GetCollection(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ExportEnvironment(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ExportCollection(t.Context(), id, "postman", false); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"GetCollection " + id,
		"GetEnvironment " + id,
		// A exportação procura tudo pelo id que recebeu: a coleção e o que é
		// dela.
		"GetCollection " + id, "ListFolders " + id, "ListRequests " + id, "ListEnvironments " + id,
		"ListMocks " + id, "ListFlows " + id, "GetMockConfig " + id, "ListServices " + id + " content=true",
	}
	if !slices.Equal(repo.calls, want) {
		t.Errorf("o repositório recebeu\n  %q\nquer\n  %q", repo.calls, want)
	}

	// E o ambiente importado nasce na coleção recebida, com o id dela como
	// está.
	repo = &fakeRepo{}
	if _, err := NewService(repo).ImportEnvironment(t.Context(), &collection.Collection{ID: id}, []byte(postmanEnvironmentJSON)); err != nil {
		t.Fatal(err)
	}
	if repo.created.CollectionID != id {
		t.Errorf("o ambiente foi gravado na coleção %q, quer %q", repo.created.CollectionID, id)
	}
}

// O ambiente do arquivo nasce na coleção que o serviço recebeu — a que foi
// lida antes de o arquivo chegar —, com as marcas de ligado e de segredo que
// o arquivo trazia, e volta como o repositório o gravou. A coleção não é
// buscada de novo: a importação lê a coleção uma vez, e quem a leu foi o
// handler.
func TestImportEnvironment(t *testing.T) {
	col := &collection.Collection{ID: "c1", Name: "Loja"}
	repo := &fakeRepo{}
	out, err := NewService(repo).ImportEnvironment(t.Context(), col, []byte(postmanEnvironmentJSON))
	if err != nil {
		t.Fatal(err)
	}
	// Uma gravação, e nenhuma leitura.
	if want := []string{`CreateEnvironment c1 "Produção"`}; !slices.Equal(repo.calls, want) {
		t.Errorf("o repositório recebeu %q, quer %q", repo.calls, want)
	}
	vars := []shared.KeyValue{
		{Key: "host", Value: "https://api.exemplo.com", Enabled: true},
		{Key: "token", Value: "s3gr3d0", Enabled: true, Secret: true},
		{Key: "velha", Value: "x", Description: "não se usa mais"},
	}
	// O ambiente chega ao repositório sem id: é novo sempre.
	if want := (environment.Environment{CollectionID: "c1", Name: "Produção", Variables: vars}); !reflect.DeepEqual(repo.created, want) {
		t.Errorf("o repositório recebeu %+v\nquer %+v", repo.created, want)
	}
	// A resposta é o ambiente como o repositório o gravou, com o id e as datas.
	if want := (&environment.Environment{ID: "novo", CollectionID: "c1", Name: "Produção", Variables: vars, CreatedAt: createdAt, UpdatedAt: createdAt}); !reflect.DeepEqual(out.Environment, want) {
		t.Errorf("ambiente = %+v\nquer %+v", out.Environment, want)
	}
	// Sem avisos, as duas listas vêm vazias, e não nulas.
	if out.Warnings == nil || len(out.Warnings) != 0 || out.WarningDetails == nil || len(out.WarningDetails) != 0 {
		t.Errorf("avisos = %#v e %#v; quer as duas listas vazias, e não nulas", out.Warnings, out.WarningDetails)
	}
	if !reflect.DeepEqual(col, &collection.Collection{ID: "c1", Name: "Loja"}) {
		t.Errorf("a coleção recebida foi mexida: %+v", col)
	}
}

// O leitor do ambiente só falha pelo conteúdo do arquivo: é entrada
// inválida, com a frase dele, e nada é gravado.
func TestImportEnvironmentRejectsInvalidFile(t *testing.T) {
	cases := []struct{ name, file, msg string }{
		{"arquivo de globais", postmanGlobalsJSON, "este arquivo é de variáveis globais do Postman, não de ambiente"},
		{"JSON quebrado", `{"values": [`, "ler o arquivo de ambiente do Postman: unexpected end of JSON input"},
		{"sem values", `{"name":"x"}`, "o arquivo de ambiente do Postman não traz a lista values"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepo{}
			out, err := NewService(repo).ImportEnvironment(t.Context(), &collection.Collection{ID: "c1"}, []byte(tc.file))
			assertFailure(t, err, apperr.InvalidInput, tc.msg)
			if len(repo.calls) != 0 {
				t.Errorf("o arquivo recusado chegou ao banco: %q", repo.calls)
			}
			if out.Environment != nil || out.Warnings != nil || out.WarningDetails != nil {
				t.Errorf("com a recusa veio uma resposta: %+v", out)
			}
		})
	}
}

// Os avisos da leitura do ambiente saem no idioma de quem importou, nas duas
// listas e na mesma ordem — as frases e os mesmos avisos com código —, e o
// nome que a leitura inventa para o ambiente sem nome também.
func TestImportEnvironmentInCallerLocale(t *testing.T) {
	cases := map[i18n.Locale]struct{ warning, name string }{
		i18n.PtBR: {"2 variáveis sem nome foram ignoradas.", "Ambiente importado"},
		i18n.En:   {"2 unnamed variables were ignored.", "Imported environment"},
		i18n.Es:   {"Se ignoraron 2 variables sin nombre.", "Entorno importado"},
	}
	for l, want := range cases {
		repo := &fakeRepo{}
		out, err := NewService(repo).ImportEnvironment(withLocale(t, l), &collection.Collection{ID: "c1"}, []byte(unnamedVarsJSON))
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(out.Warnings, []string{want.warning}) {
			t.Errorf("%s: frases = %q, quer %q", l, out.Warnings, want.warning)
		}
		if len(out.WarningDetails) != 1 || out.WarningDetails[0].Code != postman.CodeRowUnnamed || out.WarningDetails[0].Message != want.warning {
			t.Errorf("%s: avisos = %+v", l, out.WarningDetails)
		}

		repo = &fakeRepo{}
		if _, err := NewService(repo).ImportEnvironment(withLocale(t, l), &collection.Collection{ID: "c1"}, []byte(`[{"key":"a","value":"1"}]`)); err != nil {
			t.Fatal(err)
		}
		if repo.created.Name != want.name {
			t.Errorf("%s: o ambiente sem nome foi gravado como %q, quer %q", l, repo.created.Name, want.name)
		}
	}
}

// postmanVarsFileJSON é o que se lê de um arquivo de ambiente ou de globais
// escrito para o Postman.
type postmanVarsFileJSON struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Values []struct {
		Key     string `json:"key"`
		Value   string `json:"value"`
		Type    string `json:"type"`
		Enabled bool   `json:"enabled"`
	} `json:"values"`
	Scope string `json:"_postman_variable_scope"`
}

// decodePostmanVarsFile decodifica um arquivo exportado, ou reprova.
func decodePostmanVarsFile(t *testing.T, content []byte) postmanVarsFileJSON {
	t.Helper()
	var f postmanVarsFileJSON
	if err := json.Unmarshal(content, &f); err != nil {
		t.Fatalf("o arquivo exportado não é JSON: %v\n%s", err, content)
	}
	return f
}

// O ambiente sai como arquivo do Postman — o nome, as variáveis com o valor
// em texto claro e a marca de segredo, o id sempre o mesmo para o mesmo
// ambiente —, com o nome de arquivo que o Postman dá.
func TestExportEnvironment(t *testing.T) {
	repo := &fakeRepo{}
	out, err := NewService(repo).ExportEnvironment(t.Context(), "e1")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"GetEnvironment e1"}; !slices.Equal(repo.calls, want) {
		t.Errorf("o repositório recebeu %q, quer %q", repo.calls, want)
	}
	if out.Filename != "Produção.postman_environment.json" {
		t.Errorf("nome do arquivo = %q", out.Filename)
	}
	exported := decodePostmanVarsFile(t, out.Content)
	if exported.Name != "Produção" || exported.Scope != postman.ScopeEnvironment || len(exported.Values) != 2 {
		t.Fatalf("arquivo = %+v", exported)
	}
	if v := exported.Values[0]; v.Key != "host" || v.Value != "https://api.exemplo.com" || v.Type != "default" || !v.Enabled {
		t.Errorf("a variável comum saiu %+v", v)
	}
	if v := exported.Values[1]; v.Key != "token" || v.Value != "s3gr3d0" || v.Type != "secret" {
		t.Errorf("a variável secreta saiu %+v; quer o valor em texto claro e o tipo secret", v)
	}

	// O id do arquivo sai do id do ambiente, e não do nome: dois ambientes de
	// mesmo nome não ganham o mesmo id, e o mesmo ambiente tem sempre o dele.
	byIDRaw, err := postman.WriteEnvironment(portable.Environment{Name: "Produção"}, postman.WriteOptions{ID: "e1"})
	if err != nil {
		t.Fatal(err)
	}
	byNameRaw, err := postman.WriteEnvironment(portable.Environment{Name: "Produção"}, postman.WriteOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if wantID := decodePostmanVarsFile(t, byIDRaw).ID; exported.ID != wantID || exported.ID == decodePostmanVarsFile(t, byNameRaw).ID {
		t.Errorf("id do arquivo = %q, quer o do ambiente e1 (%q)", exported.ID, wantID)
	}
}

// O nome do arquivo do ambiente é o nome dele já limpo; quando a limpeza não
// deixa nada, vale o nome padrão, no idioma de quem pediu.
func TestExportEnvironmentFilename(t *testing.T) {
	cases := []struct {
		name   string
		locale i18n.Locale
		want   string
	}{
		{"Homologação/../x", i18n.PtBR, "Homologação_.._x.postman_environment.json"},
		{".oculto", i18n.PtBR, "oculto.postman_environment.json"},
		{"...", i18n.PtBR, "ambiente.postman_environment.json"},
		{"...", i18n.En, "environment.postman_environment.json"},
		{"...", i18n.Es, "entorno.postman_environment.json"},
		// O nome que sobra da limpeza não é traduzido.
		{"dev", i18n.En, "dev.postman_environment.json"},
	}
	for _, tc := range cases {
		repo := &fakeRepo{env: &environment.Environment{ID: "e1", Name: tc.name}}
		out, err := NewService(repo).ExportEnvironment(withLocale(t, tc.locale), "e1")
		if err != nil || out.Filename != tc.want {
			t.Errorf("%q em %s: nome do arquivo = %q (%v), quer %q", tc.name, tc.locale, out.Filename, err, tc.want)
		}
	}
}

// O ambiente que o escritor do Postman não consegue escrever — o de nome em
// branco — é falha do servidor com a frase genérica, e a causa vai por fora,
// para o log de quem responde: a resposta não cita o que o escritor disse.
func TestExportEnvironmentUnwritable(t *testing.T) {
	for _, name := range []string{"", "   ", "\t"} {
		repo := &fakeRepo{env: &environment.Environment{ID: "e1", Name: name}}
		out, err := NewService(repo).ExportEnvironment(t.Context(), "e1")
		if err == nil {
			t.Fatalf("o ambiente de nome %q foi exportado: %+v", name, out)
		}
		// A causa é o erro do escritor, como ele o devolve.
		_, cause := postman.WriteEnvironment(portable.Environment{Name: name}, postman.WriteOptions{ID: "e1"})
		if cause == nil || cause.Error() != "escrever o ambiente do Postman: o ambiente não tem nome" {
			t.Fatalf("o escritor do Postman respondeu %v ao nome %q", cause, name)
		}
		// A causa é um erro novo a cada chamada do escritor: confere-se pelo
		// texto, que é o que vai para o log.
		if got, want := err.Error(), "falha interna ao exportar o ambiente: "+cause.Error(); got != want {
			t.Errorf("o erro inteiro = %q, quer %q", got, want)
		}
		var appErr *apperr.Error
		if !errors.As(err, &appErr) || appErr.Kind != apperr.Internal || appErr.Err.Error() != "falha interna ao exportar o ambiente" {
			t.Errorf("a falha classificada = %+v, quer a do servidor com a frase genérica", appErr)
		}
		if out.Filename != "" || out.Content != nil {
			t.Errorf("com a falha veio um arquivo: %+v", out)
		}
	}
}

// As globais do arquivo são mescladas nas que existem, e a resposta é a
// leitura de depois da mesclagem, com o relato do que ela fez. Cada variável
// do arquivo vira uma definição que diz sempre se está ligada e a descrição
// — o que o arquivo diz vale —, e a marca de segredo só quando o arquivo a
// traz: importar marca, e nunca desmarca.
func TestImportGlobals(t *testing.T) {
	saved := environment.Globals{Variables: []shared.KeyValue{{Key: "host", Value: "https://api.exemplo.com", Enabled: true}}, UpdatedAt: createdAt}
	report := shared.MergeReport{Created: []string{"token", "velha"}, Overwritten: []string{"host"}}
	repo := &fakeRepo{globals: saved, report: report}
	out, err := NewService(repo).ImportGlobals(t.Context(), []byte(postmanGlobalsJSON))
	if err != nil {
		t.Fatal(err)
	}
	// A mesclagem primeiro, e depois a leitura que responde.
	if want := []string{"MergeGlobalVariables [host token velha]", "GetGlobals"}; !slices.Equal(repo.calls, want) {
		t.Errorf("o repositório recebeu %q, quer %q", repo.calls, want)
	}
	want := []shared.VariablePatch{
		{Key: "host", Value: "https://api.exemplo.com", Enabled: new(true), Description: new("")},
		{Key: "token", Value: "s3gr3d0", Enabled: new(true), Description: new(""), Secret: new(true)},
		{Key: "velha", Value: "x", Enabled: new(false), Description: new("não se usa mais")},
	}
	if !reflect.DeepEqual(repo.patches, want) {
		t.Errorf("a mesclagem recebeu %s\nquer %s", formatPatches(repo.patches), formatPatches(want))
	}
	for _, p := range repo.patches {
		if p.Remove {
			t.Errorf("a importação mandou apagar %q", p.Key)
		}
	}
	// As globais da resposta são as lidas depois, e não as que a mesclagem
	// devolveu; o relato é o dela.
	if !reflect.DeepEqual(out.Globals, saved) {
		t.Errorf("globais = %+v\nquer %+v", out.Globals, saved)
	}
	if !reflect.DeepEqual(out.Report.MergeReport, report) {
		t.Errorf("relato = %+v, quer %+v", out.Report.MergeReport, report)
	}
	if out.Report.Warnings == nil || len(out.Report.Warnings) != 0 || out.Report.WarningDetails == nil || len(out.Report.WarningDetails) != 0 {
		t.Errorf("avisos = %#v e %#v; quer as duas listas vazias, e não nulas", out.Report.Warnings, out.Report.WarningDetails)
	}
}

// formatPatches escreve as definições de variável com o que há atrás de cada
// ponteiro, para a mensagem do teste.
func formatPatches(patches []shared.VariablePatch) string {
	b, _ := json.Marshal(patches)
	return string(b)
}

// As variáveis do arquivo chegam à mesclagem cada uma com os ponteiros dela:
// a definição de uma não divide o valor de ligada nem a descrição com a de
// outra.
func TestImportGlobalsDoesNotSharePointers(t *testing.T) {
	repo := &fakeRepo{}
	file := `{"values":[{"key":"a","value":"1","enabled":true,"description":"da a"},{"key":"b","value":"2","enabled":false,"description":"da b","type":"secret"},{"key":"c","value":"3","enabled":true,"type":"secret"}]}`
	if _, err := NewService(repo).ImportGlobals(t.Context(), []byte(file)); err != nil {
		t.Fatal(err)
	}
	if len(repo.patches) != 3 {
		t.Fatalf("a mesclagem recebeu %s", formatPatches(repo.patches))
	}
	a, b, c := repo.patches[0], repo.patches[1], repo.patches[2]
	if !*a.Enabled || *b.Enabled || !*c.Enabled || *a.Description != "da a" || *b.Description != "da b" || *c.Description != "" {
		t.Errorf("a mesclagem recebeu %s", formatPatches(repo.patches))
	}
	if a.Secret != nil || b.Secret == nil || !*b.Secret || c.Secret == nil || !*c.Secret {
		t.Errorf("a marca de segredo: %s", formatPatches(repo.patches))
	}
	if a.Enabled == c.Enabled || a.Description == b.Description || b.Secret == c.Secret {
		t.Errorf("duas variáveis dividem um ponteiro: %p %p, %p %p, %p %p", a.Enabled, c.Enabled, a.Description, b.Description, b.Secret, c.Secret)
	}
}

// A variável que o arquivo traz sem valor é definida vazia, e não apagada:
// importar nunca manda apagar uma global, nem a que já existia com valor.
func TestImportGlobalsSetsEmptyValueWithoutRemoving(t *testing.T) {
	repo := &fakeRepo{}
	file := `{"values":[{"key":"vazia","value":"","enabled":true},{"key":"sem-valor","enabled":false},{"key":"cheia","value":"1"}]}`
	if _, err := NewService(repo).ImportGlobals(t.Context(), []byte(file)); err != nil {
		t.Fatal(err)
	}
	want := []shared.VariablePatch{
		{Key: "vazia", Value: "", Enabled: new(true), Description: new("")},
		{Key: "sem-valor", Value: "", Enabled: new(false), Description: new("")},
		{Key: "cheia", Value: "1", Enabled: new(true), Description: new("")},
	}
	if !reflect.DeepEqual(repo.patches, want) {
		t.Errorf("a mesclagem recebeu %s\nquer %s", formatPatches(repo.patches), formatPatches(want))
	}
	for _, p := range repo.patches {
		if p.Remove {
			t.Errorf("a importação mandou apagar %q", p.Key)
		}
	}
}

// A chave e o valor de cada variável chegam à mesclagem como o arquivo os
// traz: a caixa da chave e os espaços do valor são da pessoa, e duas chaves
// que só diferem na caixa são duas variáveis.
func TestImportGlobalsPreservesKeyAndValueVerbatim(t *testing.T) {
	repo := &fakeRepo{}
	file := `{"values":[{"key":"Host","value":"  com espaços  ","enabled":true},{"key":"host","value":"OUTRO","enabled":true}]}`
	if _, err := NewService(repo).ImportGlobals(t.Context(), []byte(file)); err != nil {
		t.Fatal(err)
	}
	want := []shared.VariablePatch{
		{Key: "Host", Value: "  com espaços  ", Enabled: new(true), Description: new("")},
		{Key: "host", Value: "OUTRO", Enabled: new(true), Description: new("")},
	}
	if !reflect.DeepEqual(repo.patches, want) {
		t.Errorf("a mesclagem recebeu %s\nquer %s", formatPatches(repo.patches), formatPatches(want))
	}
}

// O leitor das globais só falha pelo conteúdo do arquivo: é entrada
// inválida, com a frase dele, e nada é gravado nem lido.
func TestImportGlobalsRejectsInvalidFile(t *testing.T) {
	cases := []struct{ name, file, msg string }{
		{"arquivo de ambiente", postmanEnvironmentJSON, "este arquivo é de ambiente do Postman, não de variáveis globais"},
		{"JSON quebrado", `{"values": [`, "ler o arquivo de variáveis globais do Postman: unexpected end of JSON input"},
		{"sem values", `{"name":"x"}`, "o arquivo de variáveis globais do Postman não traz a lista values"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepo{}
			out, err := NewService(repo).ImportGlobals(t.Context(), []byte(tc.file))
			assertFailure(t, err, apperr.InvalidInput, tc.msg)
			if len(repo.calls) != 0 {
				t.Errorf("o arquivo recusado chegou ao banco: %q", repo.calls)
			}
			if out.Globals.Variables != nil || out.Report.Warnings != nil || out.Report.WarningDetails != nil {
				t.Errorf("com a recusa veio uma resposta: %+v", out)
			}
		})
	}
}

// Os avisos da leitura das globais saem no idioma de quem importou, nas duas
// listas do relato.
func TestImportGlobalsInCallerLocale(t *testing.T) {
	msgs := map[i18n.Locale]string{
		i18n.PtBR: "2 variáveis sem nome foram ignoradas.",
		i18n.En:   "2 unnamed variables were ignored.",
		i18n.Es:   "Se ignoraron 2 variables sin nombre.",
	}
	for l, want := range msgs {
		repo := &fakeRepo{}
		out, err := NewService(repo).ImportGlobals(withLocale(t, l), []byte(unnamedVarsJSON))
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(out.Report.Warnings, []string{want}) {
			t.Errorf("%s: frases = %q, quer %q", l, out.Report.Warnings, want)
		}
		if d := out.Report.WarningDetails; len(d) != 1 || d[0].Code != postman.CodeRowUnnamed || d[0].Message != want {
			t.Errorf("%s: avisos = %+v", l, d)
		}
		// A variável sem nome não chega à mesclagem.
		if wantCalls := []string{"MergeGlobalVariables [host]", "GetGlobals"}; !slices.Equal(repo.calls, wantCalls) {
			t.Errorf("%s: o repositório recebeu %q, quer %q", l, repo.calls, wantCalls)
		}
	}
}

// As globais saem como arquivo do Postman, com o nome de arquivo de sempre —
// o mesmo em qualquer idioma, porque não é nome de coisa nenhuma da pessoa.
func TestExportGlobals(t *testing.T) {
	saved := environment.Globals{Variables: []shared.KeyValue{
		{Key: "host", Value: "https://api.exemplo.com", Enabled: true},
		{Key: "chave", Value: "abc", Enabled: true, Secret: true},
	}}
	for _, l := range []i18n.Locale{i18n.PtBR, i18n.En, i18n.Es} {
		repo := &fakeRepo{globals: saved}
		out, err := NewService(repo).ExportGlobals(withLocale(t, l))
		if err != nil {
			t.Fatal(err)
		}
		if want := []string{"GetGlobals"}; !slices.Equal(repo.calls, want) {
			t.Errorf("o repositório recebeu %q, quer %q", repo.calls, want)
		}
		if out.Filename != "globais.postman_globals.json" {
			t.Errorf("%s: nome do arquivo = %q", l, out.Filename)
		}
		exported := decodePostmanVarsFile(t, out.Content)
		if exported.Name != "Globals" || exported.Scope != postman.ScopeGlobals || len(exported.Values) != 2 ||
			exported.Values[0].Key != "host" || exported.Values[1].Key != "chave" || exported.Values[1].Type != "secret" || exported.Values[1].Value != "abc" {
			t.Errorf("%s: arquivo = %+v", l, exported)
		}
	}
}

// Os arquivos de ambiente e de globais levam TODAS as variáveis, na ordem em
// que estão gravadas: a desligada vai junto, marcada como desligada — quem
// importa o arquivo de volta tem de recebê-la. As variáveis dos outros testes
// de exportação estão todas ligadas, e não distinguiriam a exportação que
// levasse só as que valem.
func TestExportsIncludeDisabledVariables(t *testing.T) {
	vars := []shared.KeyValue{
		{Key: "host", Value: "https://api.exemplo.com", Enabled: true},
		{Key: "velha", Value: "x", Description: "não se usa mais"},
		{Key: "token", Value: "s3gr3d0", Enabled: true, Secret: true},
		{Key: "secreta-e-desligada", Value: "y", Secret: true},
	}
	repo := &fakeRepo{
		env:     &environment.Environment{ID: "e1", CollectionID: "c1", Name: "Produção", Variables: vars},
		globals: environment.Globals{Variables: vars},
	}
	s := NewService(repo)
	envFile, err := s.ExportEnvironment(t.Context(), "e1")
	if err != nil {
		t.Fatal(err)
	}
	globalsFile, err := s.ExportGlobals(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for label, content := range map[string][]byte{"ambiente": envFile.Content, "globais": globalsFile.Content} {
		exported := decodePostmanVarsFile(t, content)
		var got []string
		for _, v := range exported.Values {
			got = append(got, fmt.Sprintf("%s ligada=%t tipo=%s", v.Key, v.Enabled, v.Type))
		}
		want := []string{"host ligada=true tipo=default", "velha ligada=false tipo=default", "token ligada=true tipo=secret", "secreta-e-desligada ligada=false tipo=secret"}
		if !slices.Equal(got, want) {
			t.Errorf("o arquivo de %s leva %q\nquer %q", label, got, want)
		}
	}
}

// O escritor das globais recebe as variáveis que o repositório devolveu, e
// nenhuma opção: o id do arquivo é o de sempre.
func TestExportGlobalsPassesVariablesToWriter(t *testing.T) {
	saved := environment.Globals{Variables: []shared.KeyValue{{Key: "host", Value: "h", Enabled: true}}}
	s := NewService(&fakeRepo{globals: saved})
	var received []shared.KeyValue
	var opts *postman.WriteOptions
	s.writeGlobals = func(vars []shared.KeyValue, o postman.WriteOptions) ([]byte, error) {
		received, opts = vars, &o
		return []byte("o arquivo, como o escritor o devolveu"), nil
	}
	out, err := s.ExportGlobals(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(received, saved.Variables) || opts == nil || *opts != (postman.WriteOptions{}) {
		t.Errorf("o escritor recebeu %+v e %+v", received, opts)
	}
	// O conteúdo é o que o escritor devolveu, sem tirar nem pôr.
	if string(out.Content) != "o arquivo, como o escritor o devolveu" {
		t.Errorf("conteúdo = %q", out.Content)
	}
}

// O defeito do escritor das globais é falha do servidor com a frase
// genérica, e a causa vai por fora, para o log de quem responde.
func TestExportGlobalsWriterFailure(t *testing.T) {
	cause := errors.New("escrever o arquivo de variáveis globais do Postman: json: tipo que não se escreve")
	s := NewService(&fakeRepo{})
	s.writeGlobals = func([]shared.KeyValue, postman.WriteOptions) ([]byte, error) { return []byte("pela metade"), cause }
	out, err := s.ExportGlobals(t.Context())
	assertGenericError(t, err, "falha interna ao exportar as globais", cause)
	if out.Filename != "" || out.Content != nil {
		t.Errorf("com a falha veio um arquivo: %+v", out)
	}
}

// As frases genéricas das três exportações se deixam traduzir: saem no
// idioma de quem pediu, sem a causa.
func TestGenericMessagesAreTranslated(t *testing.T) {
	cause := errors.New("defeito do conversor")
	texts := map[string]map[i18n.Locale]string{
		"ambiente": {i18n.En: "internal error exporting the environment", i18n.Es: "error interno al exportar el entorno"},
		"globais":  {i18n.En: "internal error exporting the globals", i18n.Es: "error interno al exportar las globales"},
		"coleção":  {i18n.En: "internal error exporting the collection", i18n.Es: "error interno al exportar la colección"},
		"arquivo":  {i18n.En: "internal error importing the file", i18n.Es: "error interno al importar el archivo"},
	}
	failures := map[string]func(*Service) error{
		"ambiente": func(s *Service) error {
			s.repo = &fakeRepo{env: &environment.Environment{ID: "e1", Name: " "}}
			_, err := s.ExportEnvironment(t.Context(), "e1")
			return err
		},
		"globais": func(s *Service) error {
			s.writeGlobals = func([]shared.KeyValue, postman.WriteOptions) ([]byte, error) { return nil, cause }
			_, err := s.ExportGlobals(t.Context())
			return err
		},
		"coleção": func(s *Service) error {
			s.export = func(portable.Collection, postman.ExportOptions) ([]byte, []portable.Warning, error) {
				return nil, nil, cause
			}
			_, err := s.ExportCollection(t.Context(), "c1", "postman", false)
			return err
		},
		"arquivo": func(s *Service) error {
			s.load = func([]byte, string, i18n.Locale) (importer.Result, error) { return importer.Result{}, cause }
			_, err := s.ImportCollection(t.Context(), []byte(`{}`), "", "", false)
			return err
		},
	}
	for label, fail := range failures {
		err := fail(NewService(&fakeRepo{}))
		var appErr *apperr.Error
		if !errors.As(err, &appErr) {
			t.Fatalf("%s: o erro não tem tipo: %v", label, err)
		}
		for l, want := range texts[label] {
			// A resposta exibe a causa do primeiro *apperr.Error.
			if got := i18n.Localize(appErr.Err, l); got != want {
				t.Errorf("%s em %s: a frase = %q, quer %q", label, l, got, want)
			}
		}
	}
}

// O nome livre de uma coleção ou de um ambiente vira um nome de arquivo
// seguro (a marca de direção vai escrita pelo código dela, e não solta no
// texto).
func TestSafeFilename(t *testing.T) {
	cases := []struct{ input, want string }{
		{"Loja API", "Loja API"},
		{"../../etc/passwd", "_.._etc_passwd"},
		{`a\b:c*d?e"f<g>h|i`, "a_b_c_d_e_f_g_h_i"},
		{".oculto", "oculto"},
		{"  ", "padrao"},
		{"...", "padrao"},
		{"fatura\u202etxt.exe", "fatura_txt.exe"},
		{"linha\nnova", "linha_nova"},
		{"Coleção ✓", "Coleção ✓"},
		{strings.Repeat("a", 300), strings.Repeat("a", maxFilenameLength)},
	}
	for _, tc := range cases {
		if got := safeFilename(tc.input, "padrao"); got != tc.want {
			t.Errorf("safeFilename(%q) = %q, quer %q", tc.input, got, tc.want)
		}
	}
}

// As bordas da limpeza do nome de arquivo, que a tabela de sempre não tinha:
// o teto é em caracteres, e não em bytes; o corte vem antes de aparar; cada
// classe de caractere que some; e o que sobra depois de aparar.
func TestSafeFilenameEdgeCases(t *testing.T) {
	if maxFilenameLength != 100 {
		t.Errorf("maxFilenameLength = %d, quer 100", maxFilenameLength)
	}
	cases := []struct{ name, input, want string }{
		{"vazio", "", "padrao"},
		{"no teto, inteiro", strings.Repeat("a", 100), strings.Repeat("a", 100)},
		{"um além do teto", strings.Repeat("a", 100) + "b", strings.Repeat("a", 100)},
		{"o teto conta caracteres, e não bytes", strings.Repeat("ã", 150), strings.Repeat("ã", 100)},
		{"o teto conta o caractere trocado", strings.Repeat("/", 150), strings.Repeat("_", 100)},
		// O corte vem antes de aparar: os espaços e os pontos que ficam na
		// ponta depois dele saem, e o nome fica mais curto que o teto.
		{"aparado depois do corte", strings.Repeat("a", 98) + " .mais", strings.Repeat("a", 98)},
		{"só o que se apara, além do teto", strings.Repeat(" ", 100) + "nome", "padrao"},
		{"byte que não é UTF-8", "a\xffb", "a_b"},
		{"o caractere de substituição, escrito", "a\ufffdb", "a_b"},
		{"controle C0", "a\x00b\x1fc", "a_b_c"},
		{"DEL e controle C1", "a\x7fb\u0085c", "a_b_c"},
		{"marca de formato (junção de largura zero)", "a\u200db", "a_b"},
		{"marca de direção", "a\u200eb\u200fc", "a_b_c"},
		{"separador de linha e de parágrafo", "a\u2028b\u2029c", "a_b_c"},
		{"tabulação", "a\tb", "a_b"},
		{"barra e contrabarra", `a/b\c`, "a_b_c"},
		{"os outros que os sistemas recusam", `a:b*c?d"e<f>g|h`, "a_b_c_d_e_f_g_h"},
		{"ponto no meio fica", "v1.2.json", "v1.2.json"},
		{"pontos nas duas pontas saem", "..nome..", "nome"},
		{"espaços nas duas pontas saem", "  nome  ", "nome"},
		{"espaço depois do ponto da ponta", ". nome .", "nome"},
		{"ponto depois do espaço da ponta", " .nome. ", "nome"},
		{"só pontos e espaços", " . . ", "padrao"},
		{"espaço no meio fica", "minha coleção", "minha coleção"},
		{"emoji e acento ficam", "API 🚀 ção", "API 🚀 ção"},
	}
	for _, tc := range cases {
		if got := safeFilename(tc.input, "padrao"); got != tc.want {
			t.Errorf("%s: safeFilename(%q) = %q, quer %q", tc.name, tc.input, got, tc.want)
		}
	}
	// O padrão é devolvido como veio, sem limpeza: é texto do próprio Resqui.
	if got := safeFilename("", "../x"); got != "../x" {
		t.Errorf("o padrão foi mexido: %q", got)
	}
}

// Cada chamada ao repositório que falha vira a falha com o contexto de
// sempre: o não encontrado, com "<contexto>: não encontrado", e a falha
// qualquer, do servidor, com "<contexto>: <causa>" e a causa alcançável. O
// repositório recebeu o que vinha antes e a chamada que falhou, e nada
// depois dela.
func TestRepositoryErrors(t *testing.T) {
	col := &collection.Collection{ID: "c1"}
	reads := []string{"GetCollection c1", "ListFolders c1", "ListRequests c1", "ListEnvironments c1", "ListMocks c1", "ListFlows c1", "GetMockConfig c1"}
	cases := []struct {
		name   string
		method string // o método do repositório que falha
		label  string
		call   func(s *Service) error
		calls  []string // o que o repositório recebeu até a falha
	}{
		{
			"buscar a coleção do ambiente", "GetCollection", "buscar coleção",
			func(s *Service) error { _, err := s.GetCollection(t.Context(), "c1"); return err },
			[]string{"GetCollection c1"},
		},
		{
			"criar o ambiente importado", "CreateEnvironment", "criar ambiente",
			func(s *Service) error {
				_, err := s.ImportEnvironment(t.Context(), col, []byte(postmanEnvironmentJSON))
				return err
			},
			[]string{`CreateEnvironment c1 "Produção"`},
		},
		{
			"buscar o ambiente a exportar", "GetEnvironment", "buscar ambiente",
			func(s *Service) error { _, err := s.ExportEnvironment(t.Context(), "e1"); return err },
			[]string{"GetEnvironment e1"},
		},
		{
			"mesclar as globais importadas", "MergeGlobalVariables", "importar globais",
			func(s *Service) error { _, err := s.ImportGlobals(t.Context(), []byte(postmanGlobalsJSON)); return err },
			[]string{"MergeGlobalVariables [host token velha]"},
		},
		{
			"ler as globais depois de mesclar", "GetGlobals", "buscar globais",
			func(s *Service) error { _, err := s.ImportGlobals(t.Context(), []byte(postmanGlobalsJSON)); return err },
			[]string{"MergeGlobalVariables [host token velha]", "GetGlobals"},
		},
		{
			"buscar as globais a exportar", "GetGlobals", "buscar globais",
			func(s *Service) error { _, err := s.ExportGlobals(t.Context()); return err },
			[]string{"GetGlobals"},
		},
		{
			"gravar a coleção importada", "ImportCollection", "importar coleção",
			func(s *Service) error {
				_, err := s.ImportCollection(t.Context(), []byte(`{"format":"resqui/collection@2","name":"R","items":[]}`), "", "", false)
				return err
			},
			[]string{`ImportCollection "R"`},
		},
		{"exportar: buscar a coleção", "GetCollection", "buscar coleção", exportCollection(t, "resqui"), reads[:1]},
		{"exportar: listar as pastas", "ListFolders", "listar pastas", exportCollection(t, "resqui"), reads[:2]},
		{"exportar: listar as requisições", "ListRequests", "listar requisições", exportCollection(t, "postman"), reads[:3]},
		{"exportar: listar os ambientes", "ListEnvironments", "listar ambientes", exportCollection(t, ""), reads[:4]},
		{"exportar: listar os mocks", "ListMocks", "listar mocks", exportCollection(t, "resqui"), reads[:5]},
		{"exportar: listar os fluxos", "ListFlows", "listar fluxos", exportCollection(t, "postman"), reads[:6]},
		{"exportar: buscar a configuração do mock", "GetMockConfig", "buscar configuração do mock", exportCollection(t, "resqui"), reads[:7]},
	}
	cause := errors.New("disco cheio")
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepo{failures: map[string]error{tc.method: shared.ErrNotFound}}
			assertFailure(t, tc.call(NewService(repo)), apperr.NotFound, tc.label+": não encontrado")
			if !slices.Equal(repo.calls, tc.calls) {
				t.Errorf("no não encontrado, o repositório recebeu %q, quer %q", repo.calls, tc.calls)
			}

			repo = &fakeRepo{failures: map[string]error{tc.method: cause}}
			err := tc.call(NewService(repo))
			assertFailure(t, err, apperr.Internal, tc.label+": disco cheio")
			if !errors.Is(err, cause) {
				t.Errorf("a causa não é alcançável em %v", err)
			}
			if !slices.Equal(repo.calls, tc.calls) {
				t.Errorf("na falha, o repositório recebeu %q, quer %q", repo.calls, tc.calls)
			}
		})
	}
}

// exportCollection devolve a chamada que exporta a coleção c1 no formato
// dado, para as tabelas.
func exportCollection(t *testing.T, format string) func(*Service) error {
	return func(s *Service) error {
		_, err := s.ExportCollection(t.Context(), "c1", format, false)
		return err
	}
}

// A lista de serviços que falha na exportação sai com o erro do repositório
// como veio, sem contexto a mais — ele já diz o que falhou —, e é sempre
// falha do servidor: uma listagem não tem não encontrado, e nem a sentinela
// dele muda isso.
func TestExportCollectionServicesListFailure(t *testing.T) {
	reads := []string{"GetCollection c1", "ListFolders c1", "ListRequests c1", "ListEnvironments c1", "ListMocks c1", "ListFlows c1", "GetMockConfig c1", "ListServices c1 content=true"}
	for _, cause := range []error{errors.New("listar serviços: disco cheio"), shared.ErrNotFound} {
		repo := &fakeRepo{failures: map[string]error{"ListServices": cause}}
		_, err := NewService(repo).ExportCollection(t.Context(), "c1", "", false)
		assertFailure(t, err, apperr.Internal, cause.Error())
		if !errors.Is(err, cause) {
			t.Errorf("a causa não é alcançável em %v", err)
		}
		if !slices.Equal(repo.calls, reads) {
			t.Errorf("o repositório recebeu %q, quer %q", repo.calls, reads)
		}
	}
}

// O que o repositório recusa na gravação da coleção importada por ser do
// pedido — o teto e os conflitos de serviço — é conflito, com a frase dele,
// sem o contexto.
func TestImportCollectionRepositoryRejection(t *testing.T) {
	for _, sentinel := range []error{domsvc.ErrServiceLimit, domsvc.ErrServiceConflict} {
		repo := &fakeRepo{failures: map[string]error{"ImportCollection": sentinel}}
		_, err := NewService(repo).ImportCollection(t.Context(), []byte(`{"format":"resqui/collection@2","name":"R","items":[]}`), "", "", false)
		assertFailure(t, err, apperr.Conflict, sentinel.Error())
		if !errors.Is(err, sentinel) {
			t.Errorf("a sentinela não é alcançável em %v", err)
		}
	}
}

// O arquivo exportado e a coleção exportada não são JSON da API: são o que o
// serviço entrega a quem responde, e nenhum campo deles tem nome JSON. O
// teste fixa isso, para ninguém serializar um deles por engano achando que é
// a resposta — a resposta é o arquivo, com o nome no cabeçalho.
func TestExportedTypesHaveNoTags(t *testing.T) {
	for _, typ := range []reflect.Type{reflect.TypeFor[ExportedFile](), reflect.TypeFor[ExportedCollection]()} {
		for field := range typ.Fields() {
			if field.Tag != "" {
				t.Errorf("%s.%s tem a marca %q; o tipo não é corpo de rota nenhuma", typ.Name(), field.Name, field.Tag)
			}
		}
	}
	// Só um dos dois vem na coleção exportada: o documento, que quem responde
	// serializa, ou o arquivo já escrito. O zero não tem nenhum.
	var empty ExportedCollection
	if empty.Document != nil || empty.Content != nil || empty.Warnings != nil || empty.Filename != "" {
		t.Errorf("a coleção exportada vazia = %+v", empty)
	}
}
