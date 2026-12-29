package importer

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/openapi"
	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/domain/collection"
)

func readFixture(t *testing.T, filePath string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestLoadDispatchesByFormat(t *testing.T) {
	cases := []struct {
		name     string
		raw      []byte
		source   string
		kind     portable.Kind
		wantName string
	}{
		{"postman", readFixture(t, "../postman/testdata/exemplo.postman_collection.json"), SourcePostman, portable.KindPostmanCollection, "Loja API"},
		{"openapi", readFixture(t, "../openapi/testdata/exemplo.openapi.json"), SourceOpenAPI, portable.KindOpenAPI, ""},
		{"swagger", readFixture(t, "../openapi/testdata/exemplo.swagger.json"), SourceOpenAPI, portable.KindOpenAPI, ""},
		{"openapi em yaml", []byte("openapi: \"3.0.0\"\ninfo:\n  title: Y\npaths:\n  /ping:\n    get:\n      summary: Ping\n"), SourceOpenAPI, portable.KindOpenAPI, "Y"},
		{"resqui", readFixture(t, "../portable/testdata/exportado.resqui.json"), SourceResqui, portable.KindResqui, "Loja"},
		{"resqui sem format", []byte(`{"name":"Antiga","items":[{"type":"request","name":"r","url":"http://x"}]}`), SourceResqui, portable.KindResqui, "Antiga"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, err := Load(tc.raw)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if r.Source != tc.source || r.Kind != tc.kind {
				t.Errorf("source = %q, kind = %q", r.Source, r.Kind)
			}
			if tc.wantName != "" && r.Collection.Name != tc.wantName {
				t.Errorf("nome = %q, quer %q", r.Collection.Name, tc.wantName)
			}
			if r.Warnings == nil {
				t.Error("Warnings não pode ser nil")
			}
			for _, w := range r.Warnings {
				if w.Code == "" || w.Message == "" {
					t.Errorf("aviso sem código ou frase: %+v", w)
				}
			}
		})
	}
}

// TestLoadRejectsNonCollections: cada arquivo reconhecível que não é coleção
// volta como NotCollectionError, com o tipo e uma frase que diz o que ele é.
func TestLoadRejectsNonCollections(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		kind portable.Kind
		want string
	}{
		{"ambiente", `{"name":"Produção","values":[],"_postman_variable_scope":"environment"}`, portable.KindPostmanEnvironment, `ambiente do Postman ("Produção")`},
		{"globais", `{"name":"Globals","values":[],"_postman_variable_scope":"globals"}`, portable.KindPostmanGlobals, "variáveis globais do Postman"},
		{"postman v1", `{"id":"x","name":"Velha","order":[],"requests":[]}`, portable.KindPostmanCollectionV1, "Collection v2.1"},
		{"curl", "curl https://x.com/pedidos", portable.KindCurl, "importação de cURL"},
		{"desconhecido", `{"foo":"bar"}`, portable.KindUnknown, "arquivo não reconhecido"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Load([]byte(tc.raw))
			var refusalErr *NotCollectionError
			if !errors.As(err, &refusalErr) {
				t.Fatalf("erro = %v, quer NotCollectionError", err)
			}
			if refusalErr.Kind != tc.kind || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("kind = %q, erro = %q, quer conter %q", refusalErr.Kind, err, tc.want)
			}
		})
	}
}

func TestLoadContentErrors(t *testing.T) {
	cases := []struct {
		name, raw, want string
	}{
		{"nem json nem yaml", "isto: [não é\nnem yaml", "nem um YAML"},
		{"versão futura", `{"format":"resqui/collection@9","name":"X","items":[]}`, "versão mais nova"},
		{"tipo de item", `{"format":"resqui/collection@2","name":"X","items":[{"type":"coisa","name":"i"}]}`, "tipo de item desconhecido"},
		{"postman sem nome", `{"info":{"_postman_id":"x"},"item":[]}`, "não tem nome"},
		{"openapi sem caminhos", `{"openapi":"3.0.0","paths":{}}`, "nenhum caminho"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Load([]byte(tc.raw))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("erro = %v, quer conter %q", err, tc.want)
			}
		})
	}
}

// TestLoadCombinesValidationWarnings: o aviso de exemplos cortados vale para
// toda origem, e chega no mesmo Result que os avisos do conversor.
func TestLoadCombinesValidationWarnings(t *testing.T) {
	var examples strings.Builder
	for i := range collection.MaxExamples + 1 {
		if i > 0 {
			examples.WriteString(",")
		}
		fmt.Fprintf(&examples, `{"name":"e%d","status":200,"headers":[]}`, i)
	}
	raw := `{"format":"resqui/collection@2","name":"X","items":[{"type":"request","name":"R","examples":[` + examples.String() + `]}]}`
	r, err := Load([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Warnings) != 1 || r.Warnings[0].Code != portable.CodeExamplesTruncated || r.Warnings[0].Path != "R" {
		t.Errorf("avisos = %+v", r.Warnings)
	}
}

// TestLoadErrorsAreContentErrors: todo erro do arquivo é distinguível de uma
// falha interna, pelo tipo.
func TestLoadErrorsAreContentErrors(t *testing.T) {
	cases := map[string]string{
		"ilegível":      "isto: [não é\nnem yaml",
		"versão futura": `{"format":"resqui/collection@9","name":"X","items":[]}`,
		"tipo de item":  `{"format":"resqui/collection@2","name":"X","items":[{"type":"coisa","name":"i"}]}`,
		"openapi vazio": `{"openapi":"3.0.0","paths":{}}`,
		"ambiente":      `{"name":"P","values":[],"_postman_variable_scope":"environment"}`,
		"vazio":         " \n\t ",
		"fundo demais":  strings.Repeat("[", MaxNesting+1) + strings.Repeat("]", MaxNesting+1),
		"só espaço+BOM": "\xEF\xBB\xBF  ",
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Load([]byte(raw))
			if err == nil || !IsContentError(err) {
				t.Errorf("erro = %v (%T), quer erro de conteúdo", err, err)
			}
		})
	}
	var contentErr *ContentError
	_, err := Load([]byte("isto: [não é\nnem yaml"))
	if !errors.As(err, &contentErr) || !errors.Is(err, portable.ErrNotStructured) {
		t.Errorf("a causa deveria continuar acessível: %v", err)
	}
}

func TestLoadRejectsOversizedFile(t *testing.T) {
	raw := make([]byte, MaxSize+1)
	_, err := Load(raw)
	if !IsContentError(err) || !strings.Contains(err.Error(), "64 MiB") {
		t.Errorf("erro = %v", err)
	}
}

// TestLoadPanicIsInternalFailure: um defeito no conversor não derruba quem
// importa e não é confundido com arquivo inválido.
func TestLoadPanicIsInternalFailure(t *testing.T) {
	original := importOpenAPI
	t.Cleanup(func() { importOpenAPI = original })
	importOpenAPI = func([]byte) (portable.Collection, []portable.Warning, error) {
		panic("defeito simulado")
	}
	_, err := Load(readFixture(t, "../openapi/testdata/exemplo.openapi.json"))
	if err == nil || IsContentError(err) || !strings.Contains(err.Error(), "falha interna") {
		t.Errorf("erro = %v", err)
	}
}

func TestLoadNamedUsesFileName(t *testing.T) {
	untitled := []byte("openapi: 3.0.0\npaths:\n  /a:\n    get: {}\n")
	r, err := LoadNamed(untitled, "docs/pets.openapi.yaml")
	if err != nil || r.Collection.Name != "pets.openapi" {
		t.Errorf("nome = %q, erro = %v", r.Collection.Name, err)
	}
	// Com título, o título vence; sem nome de arquivo, o padrão do conversor.
	r, _ = LoadNamed([]byte("openapi: 3.0.0\ninfo: {title: Lojas}\npaths:\n  /a:\n    get: {}\n"), "x.yaml")
	if r.Collection.Name != "Lojas" {
		t.Errorf("nome = %q", r.Collection.Name)
	}
	r, _ = Load(untitled)
	if r.Collection.Name != openapi.DefaultName {
		t.Errorf("nome = %q", r.Collection.Name)
	}

	// Um .json quebrado diz onde, em vez de cair na tentativa de YAML.
	_, err = LoadNamed([]byte("{\n  \"name\": \"X\",\n  \"items\": [,]\n}"), "colecao.json")
	if !IsContentError(err) || !strings.Contains(err.Error(), "linha 3, coluna 13") {
		t.Errorf("erro = %v", err)
	}
}

// TestLoadOpenAPIYAMLPreservesOrder: o YAML chega ao conversor como foi
// escrito, e não pela conversão da detecção, que perde a ordem.
func TestLoadOpenAPIYAMLPreservesOrder(t *testing.T) {
	raw := "\xEF\xBB\xBFopenapi: 3.0.0\ninfo: {title: T, version: 1.0}\nservers: [{url: \"https://x\"}]\npaths:\n  /zebra:\n    get: {summary: Z}\n  /abelha:\n    get: {summary: A}\n  /meio:\n    get: {summary: M}\n"
	r, err := Load([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, n := range r.Collection.Items {
		names = append(names, n.Name)
	}
	if strings.Join(names, ",") != "Z,A,M" {
		t.Errorf("ordem = %v", names)
	}
}

// FuzzLoad: nenhum conteúdo derruba a importação; todo erro é do conteúdo (um
// erro interno, aqui, é defeito de conversor que o fuzz achou); o que ela
// aceita passou por Validate, então só tem nós de tipo conhecido.
func FuzzLoad(f *testing.F) {
	for _, seed := range []string{
		`{"format":"resqui/collection@2","name":"X","items":[{"type":"folder","name":"p","children":[{"type":"request","name":"r"}]}]}`,
		`{"info":{"name":"P","_postman_id":"1"},"item":[{"name":"r","request":{"method":"GET","url":"http://x/:id","header":[]}}]}`,
		`{"openapi":"3.0.0","info":{"title":"T"},"paths":{"/x/{id}":{"get":{"parameters":[{"name":"id","in":"path"}]}}}}`,
		"swagger: 2.0\npaths:\n  /a:\n    post: {}\n",
		"curl -X GET https://x",
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		r, err := Load(raw)
		if err != nil {
			if !IsContentError(err) {
				t.Fatalf("erro interno: %v", err)
			}
			return
		}
		var check func([]portable.Node)
		check = func(nodes []portable.Node) {
			for _, n := range nodes {
				if n.Type != portable.TypeFolder && n.Type != portable.TypeRequest {
					t.Fatalf("nó de tipo %q passou pela validação", n.Type)
				}
				check(n.Children)
			}
		}
		check(r.Collection.Items)
	})
}

// TestLoadDetectsWithBOMAndWhitespace: BOM, espaços e quebras de linha antes do
// conteúdo não mudam o que o arquivo é, em JSON e em YAML.
func TestLoadDetectsWithBOMAndWhitespace(t *testing.T) {
	const bom = "\xEF\xBB\xBF"
	resqui := `{"format":"resqui/collection@2","name":"R","items":[{"type":"request","name":"r","url":"http://x"}]}`
	yamlOAS := "openapi: 3.0.0\ninfo: {title: Y}\nservers: [{url: 'https://x'}]\npaths:\n  /b:\n    get: {summary: B}\n  /a:\n    get: {summary: A}\n"
	cases := []struct {
		name, raw string
		kind      portable.Kind
	}{
		{"json com BOM", bom + resqui, portable.KindResqui},
		{"json com espaços antes", "\n\n  \t" + resqui + "\n", portable.KindResqui},
		{"json com BOM e espaços", bom + " \r\n" + resqui, portable.KindResqui},
		{"yaml", yamlOAS, portable.KindOpenAPI},
		{"yaml com BOM", bom + yamlOAS, portable.KindOpenAPI},
		{"yaml com linhas em branco antes", "\n\n# comentário\n" + yamlOAS, portable.KindOpenAPI},
		{"postman com BOM", bom + string(readFixture(t, "../postman/testdata/exemplo.postman_collection.json")), portable.KindPostmanCollection},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, err := Load([]byte(tc.raw))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if r.Kind != tc.kind {
				t.Errorf("kind = %q, quer %q", r.Kind, tc.kind)
			}
			if tc.kind == portable.KindOpenAPI {
				var names []string
				for _, n := range r.Collection.Items {
					names = append(names, n.Name)
				}
				if strings.Join(names, ",") != "B,A" {
					t.Errorf("ordem = %v", names)
				}
			}
		})
	}
	for name, raw := range map[string]string{"vazio": "", "só BOM": bom, "só espaços": " \n\t\r\n"} {
		t.Run(name, func(t *testing.T) {
			_, err := Load([]byte(raw))
			if !IsContentError(err) || !strings.Contains(fmt.Sprint(err), "vazio") {
				t.Errorf("erro = %v", err)
			}
		})
	}
}

// TestLoadHostileYAMLFinishesQuickly: a detecção lê o YAML antes do conversor,
// então os documentos montados para explodir têm de parar ali também.
func TestLoadHostileYAMLFinishesQuickly(t *testing.T) {
	laughs := "a: &a [\"lol\",\"lol\",\"lol\",\"lol\",\"lol\",\"lol\",\"lol\",\"lol\",\"lol\"]\n"
	prev := "a"
	for _, letter := range []string{"b", "c", "d", "e", "f", "g", "h", "i"} {
		laughs += fmt.Sprintf("%s: &%s [*%s,*%s,*%s,*%s,*%s,*%s,*%s,*%s,*%s]\n", letter, letter,
			prev, prev, prev, prev, prev, prev, prev, prev, prev)
		prev = letter
	}
	block := "openapi: 3.0.0\npaths:\n  /x:\n    get: {}\nx:\n"
	for i := range 2000 {
		block += strings.Repeat(" ", 2*(i+1)) + "- \n"
	}
	cases := map[string]string{
		"bilhão de risos":      laughs + "openapi: 3.0.0\npaths:\n  /x:\n    get: {}\n",
		"fluxo fundo":          "openapi: 3.0.0\npaths: {/x: {get: {}}}\nx: " + strings.Repeat("[", 200_000) + strings.Repeat("]", 200_000) + "\n",
		"bloco fundo":          block,
		"âncora que se contém": "openapi: 3.0.0\npaths:\n  /x: &a\n    get: {summary: *a}\n",
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			_, err := Load([]byte(raw))
			if d := time.Since(start); d > 3*time.Second {
				t.Errorf("levou %v", d)
			}
			if err != nil && !IsContentError(err) {
				t.Errorf("erro interno: %v", err)
			}
		})
	}
}

// TestLoadYAMLWithNonJSONFloatValues: infinito e NaN são YAML válido
// (`maximum: .inf`, comum em schema numérico); o arquivo não pode ser recusado
// como "nem JSON nem YAML" por causa deles.
func TestLoadYAMLWithNonJSONFloatValues(t *testing.T) {
	raw := "openapi: 3.0.0\ninfo: {title: T}\nservers: [{url: 'https://x'}]\npaths:\n  /a:\n    get:\n      summary: A\n      parameters: [{name: q, in: query, schema: {type: number, maximum: .inf, minimum: -.Inf, default: .nan}}]\n"
	r, err := Load([]byte(raw))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if r.Kind != portable.KindOpenAPI || len(r.Collection.Items) != 1 {
		t.Errorf("kind = %q, itens = %d", r.Kind, len(r.Collection.Items))
	}
}
