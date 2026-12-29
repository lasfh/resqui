package postman

import (
	"errors"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

// byLocale é o texto esperado em cada um dos três idiomas.
type byLocale map[i18n.Locale]string

// warningByCode devolve a frase do primeiro aviso com o código, no idioma l.
func warningByCode(t *testing.T, ws []portable.Warning, code string, l i18n.Locale) string {
	t.Helper()
	for _, w := range portable.Localize(ws, l) {
		if w.Code == code {
			return w.Message
		}
	}
	t.Fatalf("sem aviso %s em %+v", code, ws)
	return ""
}

// Os avisos da leitura saem em português no Message, como sempre, e no
// idioma pedido por portable.Localize — com o lugar ("Em %q", "Na
// requisição") e as frases de singular e plural traduzidos juntos.
func TestImportWarningsInRequestedLocale(t *testing.T) {
	raw := []byte(`{"info":{"name":"C","schema":"` + SchemaV21 + `"},"item":[42,
		{"name":"R","request":{"method":"GET","url":"http://x","header":[{"key":"","value":"v"},{"key":"","value":"w"}]},
		 "event":[{"listen":"prerequest","script":{"src":"http://a","exec":["x"]}}]}]}`)
	_, ws, err := Import(raw)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		code string
		want byLocale
	}{
		{CodeItemInvalid, byLocale{
			i18n.PtBR: `Em "item 1", o item não pôde ser lido e foi ignorado.`,
			i18n.En:   `In "item 1", the item could not be read and was ignored.`,
			i18n.Es:   `En "item 1", el elemento no se pudo leer y se ignoró.`,
		}},
		{CodeRowUnnamed, byLocale{
			i18n.PtBR: `Em "R", 2 linhas sem nome (headers, campos ou variáveis) foram ignoradas.`,
			i18n.En:   `In "R", 2 unnamed rows (headers, fields or variables) were ignored.`,
			i18n.Es:   `En "R", se ignoraron 2 filas sin nombre (headers, campos o variables).`,
		}},
		{CodeScriptsDropped, byLocale{
			i18n.PtBR: `Em "R", o script de pré-requisição vem de um endereço externo (src), que o Resqui não busca, e não foi importado.`,
			i18n.En:   `In "R", the pre-request script comes from an external address (src), which Resqui does not fetch, and was not imported.`,
			i18n.Es:   `En "R", el script de pre-solicitud viene de una dirección externa (src), que Resqui no descarga, y no se importó.`,
		}},
	}
	for _, c := range cases {
		for l, want := range c.want {
			if got := warningByCode(t, ws, c.code, l); got != want {
				t.Errorf("%s em %s:\n got %q\nquer %q", c.code, l, got, want)
			}
		}
		// O Message cru continua o português de sempre.
		if got := warningByCode(t, ws, c.code, i18n.PtBR); got != c.want[i18n.PtBR] {
			t.Errorf("%s: Message mudou: %q", c.code, got)
		}
	}
}

// Numa requisição só, o lugar sem caminho é "Na requisição", traduzido junto
// com a frase, e o singular tem a sua própria frase.
func TestRequestFromJSONWarningWithoutPathInLocale(t *testing.T) {
	_, ws, err := RequestFromJSON([]byte(`{"method":"GET","url":"http://x","header":[{"key":"","value":"v"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	want := byLocale{
		i18n.PtBR: "Na requisição, 1 linha sem nome (header, campo ou variável) foi ignorada.",
		i18n.En:   "In the request, 1 unnamed row (header, field or variable) was ignored.",
		i18n.Es:   "En la solicitud, se ignoró 1 fila sin nombre (header, campo o variable).",
	}
	for l, q := range want {
		if got := warningByCode(t, ws, CodeRowUnnamed, l); got != q {
			t.Errorf("%s: got %q, quer %q", l, got, q)
		}
	}
}

// Os avisos da escrita: a frase de dois períodos (herdados e desligados) e o
// plural saem no idioma pedido, sem mudar o português.
func TestExportWarningsInRequestedLocale(t *testing.T) {
	c := portable.Collection{
		Format: portable.Format, Name: "C",
		Headers: []shared.KeyValue{
			{Key: "X-A", Value: "1", Enabled: true},
			{Key: "X-B", Value: "2", Enabled: false},
		},
		Flows:    []portable.Flow{{Name: "f1"}, {Name: "f2"}},
		Services: []portable.Service{{Name: "api"}},
		Items: []portable.Node{{Type: portable.TypeRequest, Name: "R", Method: "GET", URL: "http://x",
			Options: &collection.RequestOptions{HTTPVersion: ptr(collection.HTTPVersion3)}}},
	}
	_, ws, err := Export(c, ExportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		code string
		want byLocale
	}{
		{CodeExportHeadersInherited, byLocale{
			i18n.PtBR: "O header da coleção e das pastas foi copiado para cada requisição: o Postman não tem headers herdados. 1 desligado ficou de fora.",
			i18n.En:   "The collection and folder header was copied to each request: Postman has no inherited headers. 1 disabled header was left out.",
			i18n.Es:   "El header de la colección y de las carpetas se copió a cada solicitud: Postman no tiene headers heredados. 1 header desactivado quedó fuera.",
		}},
		{CodeExportFlows, byLocale{
			i18n.PtBR: "Os 2 fluxos não existem no Postman e ficaram de fora.",
			i18n.En:   "The 2 flows do not exist in Postman and were left out.",
			i18n.Es:   "Los 2 flujos no existen en Postman y quedaron fuera.",
		}},
		{CodeExportServices, byLocale{
			i18n.PtBR: "O serviço em contêiner não existe numa coleção do Postman e ficou de fora.",
			i18n.En:   "The container service does not exist in a Postman collection and was left out.",
			i18n.Es:   "El servicio en contenedor no existe en una colección de Postman y quedó fuera.",
		}},
		{CodeExportHTTPVersion, byLocale{
			i18n.PtBR: `Em "R", a versão do HTTP foi exportada como automática: o formato do Postman não tem HTTP/3.`,
			i18n.En:   `In "R", the HTTP version was exported as automatic: the Postman format has no HTTP/3.`,
			i18n.Es:   `En "R", la versión de HTTP se exportó como automática: el formato de Postman no tiene HTTP/3.`,
		}},
	}
	for _, cs := range cases {
		for l, q := range cs.want {
			if got := warningByCode(t, ws, cs.code, l); got != q {
				t.Errorf("%s em %s:\n got %q\nquer %q", cs.code, l, got, q)
			}
		}
	}
}

// Os erros de leitura continuam com o texto de sempre em Error(), saem
// traduzidos por i18n.Localize, e o escopo entra na frase traduzido também.
func TestReadErrorsInLocale(t *testing.T) {
	cases := []struct {
		name string
		err  func() error
		want byLocale
	}{
		{"coleção v1", func() error {
			_, _, err := Import([]byte(`{"id":"x","name":"C","order":[],"requests":[]}`))
			return err
		}, byLocale{
			i18n.PtBR: "esta é uma coleção no formato antigo (v1) do Postman; exporte novamente escolhendo Collection v2.1",
			i18n.En:   "this is a collection in the old Postman format (v1); export it again choosing Collection v2.1",
			i18n.Es:   "esta es una colección en el formato antiguo (v1) de Postman; vuelve a exportarla eligiendo Collection v2.1",
		}},
		{"escopo trocado", func() error {
			_, _, err := ReadGlobals([]byte(`{"_postman_variable_scope":"environment","values":[]}`))
			return err
		}, byLocale{
			i18n.PtBR: "este arquivo é de ambiente do Postman, não de variáveis globais",
			i18n.En:   "this file is a Postman environment file, not a Postman global variables file",
			i18n.Es:   "este archivo es de entorno de Postman, no de variables globales",
		}},
		{"ambiente sem nome", func() error {
			_, err := WriteEnvironment(portable.Environment{}, WriteOptions{})
			return err
		}, byLocale{
			i18n.PtBR: "escrever o ambiente do Postman: o ambiente não tem nome",
			i18n.En:   "write the Postman environment: the environment has no name",
			i18n.Es:   "escribir el entorno de Postman: el entorno no tiene nombre",
		}},
	}
	for _, c := range cases {
		err := c.err()
		if err == nil {
			t.Fatalf("%s: sem erro", c.name)
		}
		if err.Error() != c.want[i18n.PtBR] {
			t.Errorf("%s: Error() mudou: %q", c.name, err.Error())
		}
		for l, q := range c.want {
			if got := i18n.Localize(err, l); got != q {
				t.Errorf("%s em %s:\n got %q\nquer %q", c.name, l, got, q)
			}
		}
	}
}

// O limite de forma continua reconhecível por errors.Is depois da conversão,
// e a frase traduzida traz a causa traduzida também.
func TestShapeLimitInLocale(t *testing.T) {
	err := checkShape([]byte(`[` + strings.Repeat(`{},`, MaxElements) + `{}]`))
	if !errors.Is(err, errShape) {
		t.Fatalf("err = %v", err)
	}
	if got := i18n.Localize(err, i18n.En); !strings.HasPrefix(got, "the document exceeds the size limits: a list has more than") {
		t.Errorf("en: %q", got)
	}
	if got := i18n.Localize(err, i18n.Es); !strings.HasPrefix(got, "el documento supera los límites de tamaño: una lista tiene más de") {
		t.Errorf("es: %q", got)
	}
}

// O ambiente sem nome ganha um nome no idioma de quem importa: ele fica
// gravado e aparece na lista de ambientes. ReadEnvironment é o pt-BR.
func TestUnnamedEnvironmentInLocale(t *testing.T) {
	raw := []byte(`{"values": [{"key": "k", "value": "v"}], "_postman_variable_scope": "environment"}`)
	want := map[i18n.Locale]string{
		i18n.PtBR: "Ambiente importado",
		i18n.En:   "Imported environment",
		i18n.Es:   "Entorno importado",
	}
	for l, name := range want {
		env, _, err := ReadEnvironmentLocalized(raw, l)
		if err != nil || env.Name != name {
			t.Errorf("%s: nome = %q, err = %v; quer %q", l, env.Name, err, name)
		}
	}
	if env, _, _ := ReadEnvironment(raw); env.Name != want[i18n.PtBR] {
		t.Errorf("ReadEnvironment: %q", env.Name)
	}
}
