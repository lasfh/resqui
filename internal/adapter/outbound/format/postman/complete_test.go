package postman

import (
	"reflect"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// TestImportCompleteCollection verifica que itens reais de coleções Postman não
// somem em silêncio na importação.
func TestImportCompleteCollection(t *testing.T) {
	doc, ws := importCollection(t, readFixture(t, "completo.postman_collection.json"))

	t.Run("I1 oauth2 da coleção com token já obtido", func(t *testing.T) {
		a := doc.Auth
		if a.Type != collection.AuthOAuth2 || a.Param("accessToken") != "{{access_token}}" || a.Param("headerPrefix") != "Token" {
			t.Errorf("auth = %+v", a)
		}
		if a.Param("useBrowser") != "false" || !strings.HasPrefix(a.Param("tokenRequestParams"), `[{"key":"audience"`) {
			t.Errorf("valores não textuais = %q, %q", a.Param("useBrowser"), a.Param("tokenRequestParams"))
		}
	})

	t.Run("I2 auth de pasta", func(t *testing.T) {
		admin := find(t, doc.Items, "Admin")
		if admin.Auth.Type != collection.AuthBasic || admin.Auth.Username != "{{adminUser}}" {
			t.Errorf("auth da pasta = %+v", admin.Auth)
		}
		if u := find(t, doc.Items, "Admin", "Usuário"); u.Auth.Type != collection.AuthInherit {
			t.Errorf("a filha deveria herdar da pasta: %+v", u.Auth)
		}
	})

	t.Run("I3 scripts nos três níveis", func(t *testing.T) {
		if doc.Scripts.PreRequest != "console.log('coleção 1');\nconsole.log('fim');\nconsole.log('coleção 2');" {
			t.Errorf("pré da coleção (sem \\r, dois eventos juntos) = %q", doc.Scripts.PreRequest)
		}
		if doc.Scripts.Test != "" {
			t.Errorf("exec [\"\"] não é script: %q", doc.Scripts.Test)
		}
		admin := find(t, doc.Items, "Admin")
		if admin.Scripts.PreRequest != "console.log('pasta');" || admin.Scripts.Test != "" {
			t.Errorf("scripts da pasta = %+v", admin.Scripts)
		}
		u := find(t, doc.Items, "Admin", "Usuário")
		if !strings.Contains(u.Scripts.Test, "pm.require") || u.Scripts.PreRequest != "" {
			t.Errorf("scripts da requisição = %+v", u.Scripts)
		}
		for _, want := range []struct{ code, path, substr string }{
			{CodeScriptsDropped, "Admin", "desligado"},
			{CodeScriptsDropped, "Admin/Usuário", "beforesend"},
			{CodeScriptsDropped, "Admin/Usuário", "src"},
			{CodeScriptPackages, "Admin/Usuário", "pm.require"},
		} {
			if !hasWarning(ws, want.code, want.path, want.substr) {
				t.Errorf("faltou o aviso %s em %s com %q", want.code, want.path, want.substr)
			}
		}
	})

	t.Run("I4 protocolProfileBehavior", func(t *testing.T) {
		if doc.Options.FollowRedirects {
			t.Error("followRedirects da coleção não foi lido")
		}
		u := find(t, doc.Items, "Admin", "Usuário")
		// strictSSL: false vem da pasta; protocolVersion, da requisição.
		if u.Options == nil || u.Options.SkipTLSVerify == nil || !*u.Options.SkipTLSVerify ||
			u.Options.HTTPVersion == nil || *u.Options.HTTPVersion != collection.HTTPVersion2 {
			t.Errorf("opções = %+v", u.Options)
		}
		if !hasWarning(ws, CodeBehaviorUnsupported, "", "tlsCipherSelection") ||
			!hasWarning(ws, CodeBehaviorUnsupported, "Admin/Usuário", "disabledSystemHeaders") {
			t.Errorf("faltaram os avisos de comportamento: %+v", ws)
		}
		// disableBodyPruning está ligado: o GET com corpo não avisa disso.
		if hasWarning(ws, CodeBodyPruned, "Admin/Usuário", "") {
			t.Error("com disableBodyPruning, nada de aviso de poda")
		}
	})

	t.Run("I5 descrições", func(t *testing.T) {
		u := find(t, doc.Items, "Admin", "Usuário")
		if u.Description != "Busca um usuário." {
			t.Errorf("descrição = %q", u.Description)
		}
		if u.Query[0].Description != "só os ativos" || u.PathVariables[0].Description != "id do usuário" {
			t.Errorf("descrições de linha = %+v / %+v", u.Query[0], u.PathVariables[0])
		}
		if doc.Variables[0].Description != "raiz da API" {
			t.Errorf("descrição de variável = %+v", doc.Variables[0])
		}
	})

	t.Run("I6 variáveis secret e não textuais", func(t *testing.T) {
		want := []shared.KeyValue{
			{Key: "baseUrl", Value: "{{protocolo}}://{{host}}/v1", Description: "raiz da API", Enabled: true},
			{Key: "senha", Enabled: true, Secret: true},
			{Key: "limite", Value: "10", Enabled: true},
			{Key: "filtro", Value: `{"ativo":true}`, Enabled: true},
			{Key: "por-id", Value: "antigo", Enabled: true},
		}
		if !reflect.DeepEqual(doc.Variables, want) {
			t.Errorf("variáveis:\n got  %+v\n quer %+v", doc.Variables, want)
		}
	})

	t.Run("I7 e I9 query e variáveis de caminho", func(t *testing.T) {
		u := find(t, doc.Items, "Admin", "Usuário")
		if u.URL != "{{baseUrl}}/users/:id/arquivos/:arquivo.json" {
			t.Errorf("URL = %q", u.URL)
		}
		if len(u.PathVariables) != 2 || u.PathVariables[1].Key != "arquivo" || u.PathVariables[1].Value != "contrato" {
			t.Errorf("variáveis de caminho (a segunda pelo id) = %+v", u.PathVariables)
		}
		if len(u.Query) != 2 || u.Query[0].Key != "ativo" || u.Query[1].Key != "campo" {
			t.Errorf("query = %+v", u.Query)
		}
		if hasWarning(ws, CodeURLRawIgnored, "Admin/Usuário", "") {
			t.Error("raw coerente com as partes não deveria avisar")
		}
	})

	t.Run("I8 exemplos", func(t *testing.T) {
		u := find(t, doc.Items, "Admin", "Usuário")
		if len(u.Examples) != 2 {
			t.Fatalf("exemplos = %+v", u.Examples)
		}
		e := u.Examples[0]
		want := collection.Example{
			Name: "Encontrado", Status: 200, StatusText: "OK", Language: "json", Body: "{\n  \"id\": 7\n}",
			Method: "GET", URL: "{{baseUrl}}/users/7/arquivos/contrato.json?ativo",
			Headers: []shared.KeyValue{
				{Key: "Content-Type", Value: "application/json; charset=utf-8", Enabled: true},
				{Key: "X-Request-Id", Value: "abc", Enabled: true},
			},
		}
		if !reflect.DeepEqual(e, want) {
			t.Errorf("exemplo:\n got  %+v\n quer %+v", e, want)
		}
		e2 := u.Examples[1]
		if e2.Status != 403 || e2.StatusText != "Forbidden" || e2.Body != "" || len(e2.Headers) != 1 {
			t.Errorf("segundo exemplo = %+v", e2)
		}
		for _, want := range []struct{ code, substr string }{
			{CodeExampleHeadersDropped, "Content-Encoding, Content-Length"},
			{CodeExampleCookiesDropped, "1 cookie"},
			{CodeExampleInvalid, "exemplo 3"},
		} {
			if !hasWarning(ws, want.code, "Admin/Usuário", want.substr) {
				t.Errorf("faltou o aviso %s com %q: %+v", want.code, want.substr, ws)
			}
		}
	})

	t.Run("I10 awsv4 e digest", func(t *testing.T) {
		aws := find(t, doc.Items, "Assinaturas", "AWS")
		if aws.Auth.Type != collection.AuthAWSv4 || aws.Auth.Param("region") != "sa-east-1" || aws.Auth.Param("secretKey") != "{{sk}}" {
			t.Errorf("awsv4 = %+v", aws.Auth)
		}
		if d := find(t, doc.Items, "Assinaturas", "Digest"); d.Auth.Type != collection.AuthDigest || d.Auth.Username != "u" {
			t.Errorf("digest = %+v", d.Auth)
		}
	})

	t.Run("I11 formdata com contentType e src em lista", func(t *testing.T) {
		up := find(t, doc.Items, "Upload")
		want := []collection.BodyField{
			{Key: "meta", Value: `{"a":1}`, ContentType: "application/json", Description: "metadados", Enabled: true},
			{Key: "fotos", Type: collection.FieldFile, Enabled: true},
		}
		if !reflect.DeepEqual(up.Body.Fields, want) {
			t.Errorf("campos = %+v", up.Body.Fields)
		}
		if !hasWarning(ws, CodeFileMissing, "Upload", "1 campo de arquivo") {
			t.Errorf("faltou o aviso do arquivo: %+v", ws)
		}
	})

	t.Run("I12 graphql com variables objeto e porta numérica", func(t *testing.T) {
		g := find(t, doc.Items, "GraphQL")
		if g.Body.Mode != collection.BodyGraphQL || g.Body.GraphQL.Variables != "{\n  \"id\": 7\n}" || g.Body.GraphQL.OperationName != "U" {
			t.Errorf("graphql = %+v", g.Body.GraphQL)
		}
		if g.URL != "{{baseUrl}}:8443/graphql" {
			t.Errorf("URL = %q", g.URL)
		}
	})

	t.Run("I13 corpo desligado", func(t *testing.T) {
		u := find(t, doc.Items, "Admin", "Usuário")
		if u.Body.Mode != collection.BodyRaw || u.Body.Raw != `{"q": 1}` {
			t.Errorf("corpo = %+v", u.Body)
		}
		if !hasWarning(ws, CodeBodyDisabled, "Admin/Usuário", "") {
			t.Error("faltou o aviso de corpo desligado")
		}
	})

	t.Run("I14 headers em texto", func(t *testing.T) {
		u := find(t, doc.Items, "Admin", "Usuário")
		want := []shared.KeyValue{
			{Key: "X-Trace", Value: "{{$randomUUID}}", Enabled: true},
			{Key: "Accept", Value: "application/json", Enabled: true},
		}
		if !reflect.DeepEqual(u.Headers, want) {
			t.Errorf("headers = %+v", u.Headers)
		}
	})

	t.Run("formas alternativas e itens estragados", func(t *testing.T) {
		if f := find(t, doc.Items, "Formulário em texto"); len(f.Body.Fields) != 2 || f.Body.Fields[1].Value != "dois" {
			t.Errorf("urlencoded em texto = %+v", f.Body)
		}
		s := find(t, doc.Items, "Só a URL")
		if s.Method != "GET" || s.URL != "{{baseUrl}}/ping" || len(s.Query) != 1 {
			t.Errorf("request em texto = %+v", s)
		}
		for _, want := range []struct{ code, path string }{
			{CodeItemEmpty, "Sem nada"}, {CodeItemInvalid, "Estragado"}, {CodeItemInvalid, "item 9"},
			{CodeVariableDropped, "Admin"}, {CodeRequestUnsupported, "Admin/Usuário"},
		} {
			if !hasWarning(ws, want.code, want.path, "") {
				t.Errorf("faltou o aviso %s em %q: %+v", want.code, want.path, ws)
			}
		}
		names := []string{}
		for _, n := range doc.Items {
			names = append(names, n.Name)
		}
		if strings.Join(names, "|") != "Admin|Assinaturas|GraphQL|Upload|Formulário em texto|Só a URL" {
			t.Errorf("o resto do arquivo deveria seguir na ordem: %v", names)
		}
	})

	// A árvore passa pela validação de quem grava.
	if _, err := portable.Validate(doc); err != nil {
		t.Errorf("validar: %v", err)
	}
}

// hasWarning procura um aviso pelo código, pelo caminho e por um trecho da frase.
func hasWarning(ws []portable.Warning, code, path, substr string) bool {
	for _, w := range ws {
		if w.Code == code && w.Path == path && strings.Contains(w.Message, substr) {
			return true
		}
	}
	return false
}

func TestImportEnvelopeAndBOM(t *testing.T) {
	raw := "\xEF\xBB\xBF" + `{"collection":{"info":{"name":"Da API"},"item":[{"name":"r","request":"http://x"}]}}`
	doc, _ := importCollection(t, []byte(raw))
	if doc.Name != "Da API" || len(doc.Items) != 1 {
		t.Errorf("coleção = %+v", doc)
	}
}

func TestImportLimits(t *testing.T) {
	t.Run("profundidade", func(t *testing.T) {
		raw := strings.Repeat(`{"name":"p","item":[`, portable.MaxDepth+1) + strings.Repeat(`]}`, portable.MaxDepth+1)
		_, _, err := Import([]byte(`{"info":{"name":"Fundo"},"item":[` + raw + `]}`))
		if err == nil || !strings.Contains(err.Error(), "níveis") {
			t.Errorf("erro = %v", err)
		}
	})
	t.Run("itens", func(t *testing.T) {
		// Em duas pastas, para nenhuma lista passar de MaxElements: o que
		// estoura aqui é a soma dos itens.
		half := strings.Repeat(`{"name":"p","item":[]},`, MaxItems/2) + `{"name":"p","item":[]}`
		var b strings.Builder
		b.WriteString(`{"info":{"name":"Muitos"},"item":[`)
		b.WriteString(`{"name":"A","item":[` + half + `]},{"name":"B","item":[` + half + `]}`)
		b.WriteString(`]}`)
		_, _, err := Import([]byte(b.String()))
		if err == nil || !strings.Contains(err.Error(), "itens") {
			t.Errorf("erro = %v", err)
		}
	})
	t.Run("avisos", func(t *testing.T) {
		var b strings.Builder
		b.WriteString(`{"info":{"name":"Ruim"},"item":[`)
		for i := range MaxWarnings + 10 {
			if i > 0 {
				b.WriteString(",")
			}
			b.WriteString(`{"name":"x"}`)
		}
		b.WriteString(`]}`)
		_, ws, err := Import([]byte(b.String()))
		if err != nil {
			t.Fatal(err)
		}
		if len(ws) != MaxWarnings+1 || ws[MaxWarnings].Code != CodeWarningsTruncated ||
			!strings.Contains(ws[MaxWarnings].Message, "10") {
			t.Errorf("avisos = %d, último = %+v", len(ws), ws[len(ws)-1])
		}
	})
}
