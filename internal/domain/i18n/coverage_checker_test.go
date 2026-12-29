package i18n_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// fakeModule monta, num diretório temporário, um módulo com os erros que
// o teste de cobertura tem de acusar. O código só é lido, nunca compilado.
func fakeModule(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	files["go.mod"] = "module exemplo\n"
	for path, content := range files {
		dest := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dest, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

const fakeSource = `package foo

import (
	"errors"
	"fmt"

	tr "github.com/lasfh/resqui/internal/domain/i18n"
)

const prefixo = "usado "

func f(x string, err error) {
	_ = tr.Errorf(prefixo+"%s", x)
	_ = tr.T(tr.En, "verbo errado %d", 1)
	_ = tr.New("faltando nos dois")
	_ = tr.Errorf(x + "!")
	_ = tr.Tc(nil, "conflito")
	_ = fmt.Errorf("ler arquivo: %w", err)
	_ = errors.New("conteúdo inválido: " + x)
	_ = errors.New("Invalid URL")
	_ = errors.New("fluxo interrompido") //i18n:keep imita a mensagem de outro programa
	//i18n:keep código de protocolo
	_ = errors.New("ação negada")
}
`

const fakeCatalog = `package catalog

import "github.com/lasfh/resqui/internal/domain/i18n"

func init() {
	i18n.Register(i18n.En, map[string]string{
		"usado %s":        "used %s",
		"verbo errado %d": "wrong verb %s",
		"sem uso":         "unused",
		"conflito":        "conflict",
	})
	i18n.Register(i18n.Es, map[string]string{
		"usado %s":        "usado %s",
		"verbo errado %d": "verbo erróneo %d",
		"conflito":        "conflicto",
		"nada" + " junto": "nada" + " junto",
	})
	i18n.Register(i18n.Locale("fr"), map[string]string{})
	i18n.Register(i18n.En, outroMapa)
}
`

// O conferidor é o que impede uma trilha de esquecer uma tradução: ele
// mesmo precisa provar que acusa cada caso.
func TestCoverageReportsEveryIssue(t *testing.T) {
	root := fakeModule(t, map[string]string{
		"internal/foo/foo.go":                              fakeSource,
		"internal/foo/foo_test.go":                         "package foo\n\nimport \"errors\"\n\nvar _ = errors.New(\"não é cobrado no teste\")\n",
		"internal/bar/bar.go":                              "package bar\n\nimport \"github.com/lasfh/resqui/internal/domain/i18n\"\n\nvar E = i18n.New(\"sem catálogo\")\n",
		"internal/baz/baz.go":                              "package baz\n\nimport \"errors\"\n\nvar E = errors.New(\"sem catálogo, sem cobrança\")\n",
		"internal/infrastructure/i18n/catalog/foo.go":      fakeCatalog,
		"internal/infrastructure/i18n/catalog/fantasma.go": "package catalog\n",
		"internal/infrastructure/i18n/catalog/doc.go":      "package catalog\n",
		"internal/domain/i18n/i18n.go":                     "package i18n\n\nfunc f() { _ = New(\"o próprio i18n não é lido\") }\n",
		"cmd/resqui/testdata/x/x.go":                       "package x\n\nimport \"errors\"\n\nvar E = errors.New(\"testdata não é lido\")\n",
	})
	pkgs := readPackages(t, root)
	catalogs := readCatalogs(t, root)

	// O catálogo "do programa" de mentira: o que o arquivo tem, menos o
	// conflito, que outro arquivo teria registrado com outra tradução.
	reg := registry{
		lookup: func(l i18n.Locale, key string) (string, bool) {
			if key == "conflito" && l == i18n.Es {
				return "otro", true
			}
			v, ok := catalogs["foo"].entries[l][key]
			return v, ok
		},
		rejections: map[string][]i18n.Rejection{
			"verbo errado %d": {{Locale: i18n.En, Key: "verbo errado %d", Reason: "verbos diferentes"}},
		},
	}

	if got := packageNames(pkgs, catalogs); strings.Join(got, ",") != "bar,baz,fantasma,foo" {
		t.Errorf("pacotes lidos: %v", got)
	}

	foo := check("foo", pkgs["foo"], catalogs["foo"], reg)
	all := strings.Join(foo.failures, "\n")
	expected := []string{
		`internal/foo/foo.go:15: falta a tradução em en de "faltando nos dois"`,
		`internal/foo/foo.go:15: falta a tradução em es de "faltando nos dois"`,
		`internal/foo/foo.go:16: o texto passado a tr.Errorf (x + "!") não é constante`,
		`a tradução em en de "verbo errado %d" não serve`,
		`o registro recusou a entrada: en "verbo errado %d"`,
		`entrada sem uso em en: "sem uso"`,
		`entrada sem uso em es: "nada junto"`,
		`em es, "conflito" está registrada como "otro" por outro arquivo`,
		`o idioma do Register tem de ser i18n.En ou i18n.Es`,
		`o Register tem de receber o mapa literal`,
		`internal/foo/foo.go:18: fmt.Errorf ou errors.New com texto em português: "ler arquivo: %w"`,
		`internal/foo/foo.go:19: fmt.Errorf ou errors.New com texto em português: "conteúdo inválido: …"`,
	}
	for _, e := range expected {
		if !strings.Contains(all, e) {
			t.Errorf("faltou a falha %q; vieram:\n%s", e, all)
		}
	}
	for _, unexpected := range []string{`"usado %s"`, "Invalid URL", "fluxo interrompido", "ação negada", "não é cobrado"} {
		if strings.Contains(all, unexpected) {
			t.Errorf("falha indevida com %s:\n%s", unexpected, all)
		}
	}
	if len(foo.failures) != len(expected) {
		t.Errorf("%d falhas, quer %d:\n%s", len(foo.failures), len(expected), all)
	}

	bar := check("bar", pkgs["bar"], catalogs["bar"], reg)
	if len(bar.failures) != 2 || !strings.Contains(bar.failures[0], "não tem catálogo: crie internal/infrastructure/i18n/catalog/bar.go") {
		t.Errorf("bar: %q", bar.failures)
	}
	if baz := check("baz", pkgs["baz"], catalogs["baz"], reg); baz.skip == "" || len(baz.failures) != 0 {
		t.Errorf("baz deveria ser pulado sem falha: %+v", baz)
	}
	if ghost := check("fantasma", pkgs["fantasma"], catalogs["fantasma"], reg); len(ghost.failures) != 1 ||
		!strings.Contains(ghost.failures[0], "catálogo de um pacote que não existe") {
		t.Errorf("fantasma: %q", ghost.failures)
	}
	if _, ok := pkgs["i18n"]; ok {
		t.Error("o próprio i18n foi lido como pacote de origem")
	}
	if _, ok := pkgs["x"]; ok {
		t.Error("testdata foi lido como pacote de origem")
	}

	// Com //i18n:parcial as sobras viram aviso, e só elas.
	catalogs["foo"].partial = true
	partial := check("foo", pkgs["foo"], catalogs["foo"], reg)
	if len(partial.warnings) != 2 || len(partial.failures) != len(expected)-2 {
		t.Errorf("parcial: %d avisos e %d falhas:\n%s", len(partial.warnings), len(partial.failures), strings.Join(partial.failures, "\n"))
	}
}

// fakeSourceWithHelpers tem os jeitos de um texto chegar ao i18n sem ser um
// literal na própria chamada: constante local, ajudante do pacote (função e
// método, um repassando ao outro) — e os jeitos que o teste não tem como
// seguir, que ele acusa em vez de deixar passar.
const fakeSourceWithHelpers = `package qux

import (
	"context"
	"fmt"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

type avisos struct{ lista []string }

func (a *avisos) add(codigo, formato string, args ...any) {
	a.lista = append(a.lista, codigo+i18n.Tc(context.TODO(), formato, args...))
}

func avisar(a *avisos, formato string, args ...any) { a.add("x", formato, args...) }

func falhar(msg string) error { return i18n.New(msg) }

// Falhar é exportado: chamado de fora, o teste não veria o texto.
func Falhar(msg string) error { return i18n.New(msg) }

func g(a *avisos, s struct{ a *avisos }, variavel string) {
	const local = "constante local"
	_ = i18n.New(local)
	a.add("c", "pelo método %d", 1)
	s.a.add("c", "pelo método num campo")
	avisar(a, "pelo ajudante do ajudante")
	_ = falhar("pela função")
	_ = falhar(variavel + "")
	f := i18n.Errorf
	_ = f
	_ = fmt.Errorf("guardar %s", variavel) //i18n:keep de mentira
	_ = fmt.Errorf(
		"ler %s", //i18n:keep na linha do texto
		variavel)
}
`

func TestCoverageFollowsHelpersAndConsts(t *testing.T) {
	root := fakeModule(t, map[string]string{
		"internal/qux/qux.go":                         fakeSourceWithHelpers,
		"internal/qux/ponto.go":                       "package qux\n\nimport . \"github.com/lasfh/resqui/internal/domain/i18n\"\n\nvar E = New(\"invisível\")\n",
		"internal/infrastructure/i18n/catalog/qux.go": "package catalog\n",
	})
	pkgs := readPackages(t, root)
	catalogs := readCatalogs(t, root)
	reg := registry{lookup: func(i18n.Locale, string) (string, bool) { return "", false }}
	rep := check("qux", pkgs["qux"], catalogs["qux"], reg)
	all := strings.Join(rep.failures, "\n")

	var texts []string
	for _, u := range pkgs["qux"].texts {
		texts = append(texts, u.text)
	}
	slices.Sort(texts)
	want := []string{"constante local", "pela função", "pelo ajudante do ajudante", "pelo método %d", "pelo método num campo"}
	if !slices.Equal(texts, want) {
		t.Errorf("textos recolhidos = %q, quer %q", texts, want)
	}
	for _, e := range []string{
		`internal/qux/qux.go:21: o texto passado a i18n.New (msg) não é constante`,
		`internal/qux/qux.go:30: o texto passado a falhar (variavel + "") não é constante`,
		`internal/qux/qux.go:31: i18n.Errorf usado como valor`,
		`internal/qux/ponto.go:3: o i18n importado com ponto`,
		`internal/qux/qux.go:27: falta a tradução em en de "pelo método num campo"`,
	} {
		if !strings.Contains(all, e) {
			t.Errorf("faltou a falha %q; vieram:\n%s", e, all)
		}
	}
	// Os ajudantes repassam um parâmetro: não são texto não constante.
	for _, unexpected := range []string{"qux.go:12:", "qux.go:15:", "qux.go:17:", "guardar", "ler %s"} {
		if strings.Contains(all, unexpected) {
			t.Errorf("falha indevida com %s:\n%s", unexpected, all)
		}
	}
}

// A diretiva //i18n:parcial é lida do arquivo de catálogo.
func TestCoverageReadsPartialDirective(t *testing.T) {
	root := fakeModule(t, map[string]string{
		"internal/foo/foo.go":                         "package foo\n",
		"internal/infrastructure/i18n/catalog/foo.go": "package catalog\n\n// Mensagens de foo.\n//\n//i18n:parcial\nfunc init() {}\n",
	})
	if !readCatalogs(t, root)["foo"].partial {
		t.Error("a diretiva //i18n:parcial não foi lida")
	}
}

// Os pacotes de uma camada da API dividem um catálogo só: o handler e o
// serviço de um recurso têm o mesmo nome de diretório, e um recurso pode ter
// o nome de um pacote que já existe. Sem a regra da camada, o catálogo de um
// seria o do outro.
func TestCoverageMergesLayerPackages(t *testing.T) {
	withText := func(pkg, text string) string {
		return "package " + pkg + "\n\nimport \"github.com/lasfh/resqui/internal/domain/i18n\"\n\nvar E = i18n.New(\"" + text + "\")\n"
	}
	root := fakeModule(t, map[string]string{
		"internal/adapter/inbound/http/handler/handler.go":       withText("handler", "da ajuda comum"),
		"internal/adapter/inbound/http/handler/pedido/pedido.go": withText("pedido", "do handler de pedido"),
		"internal/application/pedido/pedido.go": "package pedido\n\nimport (\n\t\"errors\"\n\n\t\"github.com/lasfh/resqui/internal/domain/i18n\"\n)\n\n" +
			"var (\n\tE = i18n.New(\"do serviço de pedido\")\n\tS = errors.New(\"sobra em português\")\n)\n",
		"internal/application/mock/mock.go": withText("mock", "do serviço de mock"),
		// O homônimo de fora da camada continua com o catálogo dele.
		"internal/mock/mock.go": withText("mock", "do servidor de mock"),
		"internal/infrastructure/i18n/catalog/application.go": `package catalog

import "github.com/lasfh/resqui/internal/domain/i18n"

func init() {
	i18n.Register(i18n.En, map[string]string{
		"do serviço de mock":   "from the mock service",
		"do serviço de pedido": "from the order service",
	})
	i18n.Register(i18n.Es, map[string]string{
		"do serviço de mock":   "del servicio de mock",
		"do serviço de pedido": "del servicio de pedido",
	})
}
`,
	})
	pkgs := readPackages(t, root)
	catalogs := readCatalogs(t, root)

	if got := packageNames(pkgs, catalogs); strings.Join(got, ",") != "application,handler,mock" {
		t.Fatalf("pacotes lidos: %v", got)
	}
	textsOf := func(name string) []string {
		var texts []string
		for _, u := range pkgs[name].texts {
			texts = append(texts, u.text)
		}
		slices.Sort(texts)
		return texts
	}
	for name, want := range map[string]struct {
		dir   string
		texts []string
	}{
		"handler":     {"internal/adapter/inbound/http/handler", []string{"da ajuda comum", "do handler de pedido"}},
		"application": {"internal/application", []string{"do serviço de mock", "do serviço de pedido"}},
		"mock":        {"internal/mock", []string{"do servidor de mock"}},
	} {
		if got := filepath.ToSlash(pkgs[name].dir); got != want.dir {
			t.Errorf("%s: dir = %q, quer %q", name, got, want.dir)
		}
		if got := textsOf(name); !slices.Equal(got, want.texts) {
			t.Errorf("%s: textos = %q, quer %q", name, got, want.texts)
		}
	}

	// O catálogo da camada é cobrado pelo que os pacotes dela usam juntos, e
	// a sobra de um deles aparece na conferência da camada.
	reg := registry{lookup: func(l i18n.Locale, key string) (string, bool) {
		v, ok := catalogs["application"].entries[l][key]
		return v, ok
	}}
	rep := check("application", pkgs["application"], catalogs["application"], reg)
	if len(rep.failures) != 1 || !strings.Contains(rep.failures[0], `internal/application/pedido/pedido.go:11: fmt.Errorf ou errors.New com texto em português: "sobra em português"`) {
		t.Errorf("application: falhas = %q", rep.failures)
	}
	// A camada sem catálogo é acusada com o nome do arquivo que falta.
	missingCatalog := check("handler", pkgs["handler"], catalogs["handler"], reg)
	if len(missingCatalog.failures) != 3 || !strings.Contains(missingCatalog.failures[0], "internal/adapter/inbound/http/handler usa o i18n e não tem catálogo: crie internal/infrastructure/i18n/catalog/handler.go") {
		t.Errorf("handler: falhas = %q", missingCatalog.failures)
	}
}
