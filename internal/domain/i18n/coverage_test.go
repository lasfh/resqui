package i18n_test

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/lasfh/resqui/internal/domain/i18n"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

// i18nImportPath é o import do pacote cujas chamadas o teste procura.
const i18nImportPath = "github.com/lasfh/resqui/internal/domain/i18n"

// translationLocales são os idiomas que todo texto precisa ter no catálogo:
// os suportados, menos o de origem (o português é a própria chave). Vêm de
// i18n.Supported() para um idioma novo entrar na cobrança sem que alguém
// precise lembrar desta lista.
var translationLocales = slices.DeleteFunc(i18n.Supported(), func(l i18n.Locale) bool { return l == i18n.PtBR })

// formatArgIndex diz qual argumento de cada função é o texto em português.
var formatArgIndex = map[string]int{"Errorf": 0, "New": 0, "T": 1, "Tc": 1}

// usage é um texto encontrado no código, com onde está.
type usage struct {
	where string // arquivo:linha, relativo à raiz do módulo
	text  string
}

// sourcePackage é o que o teste leu de um diretório de cmd/ ou internal/.
type sourcePackage struct {
	dir string
	// texts são os passados a i18n.Errorf, New, T e Tc.
	texts []usage
	// nonConstants são as chamadas ao i18n cujo texto não se resolve na
	// leitura: o catálogo não tem como ter a tradução de um texto variável.
	// O texto do usage aqui é o porquê.
	nonConstants []usage
	// leftovers são os fmt.Errorf e errors.New com texto em português.
	leftovers []usage
}

// catalogFile é o que o teste leu de internal/infrastructure/i18n/catalog/<pacote>.go.
type catalogFile struct {
	path    string
	partial bool
	// entries[idioma][chave] = tradução, como está no arquivo.
	entries map[i18n.Locale]map[string]string
	lines   map[i18n.Locale]map[string]int // linha de cada entrada, para a mensagem
	// issues é o que está fora do formato do doc.go.
	issues []string
}

// TestCoverage confere, pacote a pacote, que todo texto que passa pelo i18n
// tem tradução em en e es com os mesmos verbos, que o catálogo não guarda
// entrada sem uso e — nos pacotes que já têm catálogo — que não sobrou
// fmt.Errorf nem errors.New com texto em português. Um subteste por pacote,
// com o nome do diretório — ou por camada, onde os pacotes dela dividem um
// catálogo (handler e application; ver catalogKey):
//
//	go test ./internal/domain/i18n -run 'TestCoverage/^httpclient$'
//	go test ./internal/domain/i18n -run 'TestCoverage/^application$'
func TestCoverage(t *testing.T) {
	root := moduleRoot(t)
	pkgs := readPackages(t, root)
	catalogs := readCatalogs(t, root)

	// As recusas do Register vão para o subteste do pacote cujo catálogo
	// tem a chave; as que não têm dono, para o subteste "registro".
	reg := registry{lookup: i18n.Translation, rejections: map[string][]i18n.Rejection{}}
	var unowned []i18n.Rejection
	for _, r := range i18n.Rejections() {
		if r.Key == "" {
			unowned = append(unowned, r)
			continue
		}
		reg.rejections[r.Key] = append(reg.rejections[r.Key], r)
	}

	for _, name := range packageNames(pkgs, catalogs) {
		t.Run(name, func(t *testing.T) {
			rep := check(name, pkgs[name], catalogs[name], reg)
			for _, a := range rep.warnings {
				t.Log(a)
			}
			for _, f := range rep.failures {
				t.Error(f)
			}
			if rep.skip != "" {
				t.Skip(rep.skip)
			}
		})
	}
	t.Run("registro", func(t *testing.T) {
		for _, r := range unowned {
			t.Errorf("registro recusado: %v", r)
		}
	})
}

// packageNames junta, em ordem, os pacotes de origem e os catálogos sem
// pacote (que são um erro a acusar).
func packageNames(pkgs map[string]*sourcePackage, catalogs map[string]*catalogFile) []string {
	names := slices.Collect(maps.Keys(pkgs))
	for name := range catalogs {
		if _, ok := pkgs[name]; !ok {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// registry é o catálogo do programa como o teste o enxerga: o que entrou e o
// que foi recusado. É um valor, e não o i18n direto, para o teste do próprio
// conferidor usar um catálogo de mentira.
type registry struct {
	lookup     func(l i18n.Locale, key string) (string, bool)
	rejections map[string][]i18n.Rejection
}

// report é o resultado da conferência de um pacote.
type report struct {
	failures []string
	// warnings são as sobras de um pacote com conversão em andamento
	// (//i18n:parcial): aparecem com go test -v e não reprovam.
	warnings []string
	// skip diz por que não há o que conferir.
	skip string
}

func check(name string, p *sourcePackage, cat *catalogFile, reg registry) report {
	var rep report
	fail := func(format string, args ...any) { rep.failures = append(rep.failures, fmt.Sprintf(format, args...)) }
	if p == nil {
		fail("%s: catálogo de um pacote que não existe em cmd/ nem em internal/", cat.path)
		return rep
	}
	if cat == nil && len(p.texts) == 0 && len(p.nonConstants) == 0 {
		rep.skip = "sem catálogo e sem texto passado ao i18n"
		return rep
	}
	for _, u := range p.nonConstants {
		fail("%s: %s", u.where, u.text)
	}
	if cat == nil {
		fail("%s usa o i18n e não tem catálogo: crie internal/infrastructure/i18n/catalog/%s.go (formato em catalog/doc.go)", p.dir, name)
		for _, u := range p.texts {
			fail("%s: sem tradução: %q", u.where, u.text)
		}
		return rep
	}
	rep.failures = append(rep.failures, cat.issues...)

	// Cada texto usado tem entrada no catálogo do pacote, em cada idioma, e
	// a entrada confere com o original.
	used := map[string]bool{}
	for _, u := range p.texts {
		if used[u.text] {
			continue
		}
		used[u.text] = true
		for _, l := range translationLocales {
			translation, ok := cat.entries[l][u.text]
			if !ok {
				fail("%s: falta a tradução em %s de %q em %s", u.where, l, u.text, cat.path)
				continue
			}
			if err := i18n.CheckTranslation(u.text, translation); err != nil {
				fail("%s:%d: a tradução em %s de %q não serve: %v", cat.path, cat.lines[l][u.text], l, u.text, err)
			}
		}
	}

	// Cada entrada do arquivo tem quem a use, e entrou de fato no catálogo
	// do programa (o arquivo registra no init, com i18n.Register).
	for _, l := range slices.Sorted(maps.Keys(cat.entries)) {
		for _, key := range slices.Sorted(maps.Keys(cat.entries[l])) {
			line := cat.lines[l][key]
			if !used[key] {
				fail("%s:%d: entrada sem uso em %s: %q", cat.path, line, l, key)
				continue
			}
			rejected := false
			for _, r := range reg.rejections[key] {
				if r.Locale == l {
					rejected = true
					fail("%s:%d: o registro recusou a entrada: %v", cat.path, line, r)
				}
			}
			got, ok := reg.lookup(l, key)
			switch {
			case ok && got != cat.entries[l][key]:
				fail("%s:%d: em %s, %q está registrada como %q por outro arquivo; a mesma chave precisa da mesma tradução",
					cat.path, line, l, key, got)
			case !ok && !rejected:
				fail("%s:%d: %q está no arquivo mas não no catálogo do programa: o arquivo chama i18n.Register no init?",
					cat.path, line, key)
			}
		}
	}

	for _, u := range p.leftovers {
		if cat.partial {
			rep.warnings = append(rep.warnings, fmt.Sprintf("%s: falta converter: %q", u.where, u.text))
			continue
		}
		fail("%s: fmt.Errorf ou errors.New com texto em português: %q (use i18n.Errorf ou i18n.New, ou marque //i18n:keep com o porquê)", u.where, u.text)
	}
	return rep
}

// moduleRoot sobe a partir do diretório do teste até achar o go.mod.
func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod não encontrado acima do diretório do teste")
		}
		dir = parent
	}
}

// readPackages lê o código (sem os testes) de cada diretório de cmd/ e
// internal/, menos o próprio i18n. A chave é o nome do diretório, que é também
// o nome do arquivo de catálogo e do subteste; os pacotes de uma camada com um
// catálogo só (ver catalogKey) entram juntos, com o nome da camada.
func readPackages(t *testing.T, root string) map[string]*sourcePackage {
	t.Helper()
	byDir := map[string][]string{}
	for _, top := range []string{"cmd", "internal"} {
		if _, err := os.Stat(filepath.Join(root, top)); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(filepath.Join(root, top), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				name := d.Name()
				rel, _ := filepath.Rel(root, path)
				if name == "testdata" || name == "node_modules" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") ||
					rel == filepath.Join("internal", "domain", "i18n") ||
					rel == filepath.Join("internal", "infrastructure", "i18n") {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
				byDir[filepath.Dir(path)] = append(byDir[filepath.Dir(path)], path)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	pkgs := map[string]*sourcePackage{}
	// A ordem dos diretórios é a do nome, para o resultado (e a mensagem do
	// homônimo) não depender da ordem do mapa.
	for _, dir := range slices.Sorted(maps.Keys(byDir)) {
		rel, _ := filepath.Rel(root, dir)
		name, layer := catalogKey(rel)
		p := readPackage(t, root, rel, byDir[dir])
		other, ok := pkgs[name]
		switch {
		case !ok:
			if layer != "" {
				p.dir = layer
			}
			pkgs[name] = p
		case layer != "" && other.dir == layer:
			// Mais um pacote da mesma camada: o catálogo é um só, e o que
			// cada um passa ao i18n se soma.
			other.texts = append(other.texts, p.texts...)
			other.nonConstants = append(other.nonConstants, p.nonConstants...)
			other.leftovers = append(other.leftovers, p.leftovers...)
			slices.SortFunc(other.leftovers, func(a, b usage) int { return cmp.Compare(a.where, b.where) })
		default:
			t.Fatalf("%s e %s têm o mesmo nome: o catálogo de um seria o do outro", other.dir, rel)
		}
	}
	return pkgs
}

// sharedCatalogLayers são os diretórios cujos pacotes — o do próprio
// diretório e os de um nível abaixo — dividem um catálogo só com o nome da
// camada, evitando colisão entre nomes iguais em camadas diferentes
// (ex.: handler/collection e application/collection, ou application/mock e
// adapter/outbound/mockserver).
var sharedCatalogLayers = []string{
	filepath.Join("internal", "domain"),
	filepath.Join("internal", "application"),
	filepath.Join("internal", "adapter", "inbound", "http", "handler"),
}

// catalogKey é o nome do arquivo de catálogo (sem o .go) do pacote que
// mora em rel, caminho relativo à raiz do módulo: o nome do diretório, salvo
// nas camadas de sharedCatalogLayers, em que é o nome da camada. layer é o
// diretório da camada, ou vazio para o pacote que tem o catálogo só dele.
func catalogKey(rel string) (name, layer string) {
	for _, c := range sharedCatalogLayers {
		if rel == c || filepath.Dir(rel) == c {
			return filepath.Base(c), c
		}
	}
	return filepath.Base(rel), ""
}

func readPackage(t *testing.T, root, rel string, files []string) *sourcePackage {
	t.Helper()
	fset := token.NewFileSet()
	var parsed []*ast.File
	for _, a := range files {
		f, err := parser.ParseFile(fset, a, nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("ler %s: %v", a, err)
		}
		parsed = append(parsed, f)
	}
	p := &sourcePackage{dir: rel}
	r := resolver{consts: packageConsts(parsed)}
	helpers := packageHelpers(parsed)
	for _, f := range parsed {
		imports := importNames(f)
		kept := keptLines(fset, f)
		where := func(n ast.Node) string {
			pos := fset.Position(n.Pos())
			relFile, _ := filepath.Rel(root, pos.Filename)
			return fmt.Sprintf("%s:%d", relFile, pos.Line)
		}
		for _, imp := range f.Imports {
			if imp.Name != nil && imp.Name.Name == "." && imp.Path.Value == strconv.Quote(i18nImportPath) {
				p.nonConstants = append(p.nonConstants, usage{where(imp),
					"o i18n importado com ponto: o teste não reconhece as chamadas; importe com nome"})
			}
		}
		for _, decl := range f.Decls {
			// Os parâmetros da função em volta: o ajudante repassa o dele
			// ao i18n, e quem confere o texto é a chamada ao ajudante.
			params := map[string]bool{}
			if fd, ok := decl.(*ast.FuncDecl); ok && isHelper(helpers, fd) {
				for name := range paramsOf(fd) {
					params[name] = true
				}
			}
			called := map[ast.Expr]bool{}
			ast.Inspect(decl, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.CallExpr:
					called[n.Fun] = true
				case *ast.SelectorExpr:
					// i18n.Errorf como valor (f := i18n.Errorf): o texto que
					// passar por ele não tem como ser lido.
					if x, ok := n.X.(*ast.Ident); ok && !called[n] && x.Name == imports[i18nImportPath] && imports[i18nImportPath] != "" {
						if _, ok := formatArgIndex[n.Sel.Name]; ok {
							p.nonConstants = append(p.nonConstants, usage{where(n), fmt.Sprintf(
								"%s usado como valor, e não chamado: o texto que passar por ele não é conferido", types.ExprString(n))})
						}
					}
					return true
				}
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				if i, callee, ok := callFormatIndex(call, imports, helpers); ok {
					if len(call.Args) <= i {
						return true
					}
					arg := call.Args[i]
					if text, ok := r.text(arg, 0); ok {
						p.texts = append(p.texts, usage{where(call), text})
					} else if id, ok := arg.(*ast.Ident); !ok || !params[id.Name] {
						p.nonConstants = append(p.nonConstants, usage{where(call), fmt.Sprintf(
							"o texto passado a %s (%s) não é constante, e o catálogo não tem como traduzi-lo: use um literal, uma constante ou literais unidos com +",
							callee, types.ExprString(arg))})
					}
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				x, ok := sel.X.(*ast.Ident)
				if !ok || len(call.Args) == 0 {
					return true
				}
				if (x.Name == imports["fmt"] && sel.Sel.Name == "Errorf") || (x.Name == imports["errors"] && sel.Sel.Name == "New") {
					// O //i18n:keep vale na linha da chamada, na de cima e na
					// do texto (a chamada pode ocupar várias linhas).
					line, textLine := fset.Position(call.Pos()).Line, fset.Position(call.Args[0].Pos()).Line
					if kept[line] || kept[line-1] || kept[textLine] {
						return true
					}
					// Uma mensagem montada com + e um valor ("falhou: " + err.Error())
					// não se resolve inteira; os pedaços literais bastam para
					// reconhecer o português, e o … marca onde entra o valor.
					if text := r.pieces(call.Args[0], 0); looksPortuguese(text) {
						p.leftovers = append(p.leftovers, usage{where(call), text})
					}
				}
				return true
			})
		}
	}
	slices.SortFunc(p.leftovers, func(a, b usage) int { return cmp.Compare(a.where, b.where) })
	return p
}

// callFormatIndex diz se a chamada é ao i18n (Errorf, New, T, Tc) ou a um
// ajudante do pacote que repassa o formato a ele, qual argumento é o texto e
// como chamar a função na mensagem.
func callFormatIndex(call *ast.CallExpr, imports map[string]string, helpers map[string]int) (int, string, bool) {
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		if i, ok := helpers[fun.Name]; ok {
			return i, fun.Name, true
		}
	case *ast.SelectorExpr:
		x, ok := fun.X.(*ast.Ident)
		if !ok {
			// Método chamado num campo (s.avisos.add): o nome basta.
			if i, ok := helpers[fun.Sel.Name]; ok {
				return i, types.ExprString(fun), true
			}
			return 0, "", false
		}
		if x.Name == imports[i18nImportPath] && imports[i18nImportPath] != "" {
			i, ok := formatArgIndex[fun.Sel.Name]
			return i, types.ExprString(fun), ok
		}
		if slices.Contains(slices.Collect(maps.Values(imports)), x.Name) {
			return 0, "", false // função de outro pacote com o mesmo nome
		}
		if i, ok := helpers[fun.Sel.Name]; ok {
			return i, types.ExprString(fun), true
		}
	}
	return 0, "", false
}

// isHelper diz se fd é um dos ajudantes do pacote.
func isHelper(helpers map[string]int, fd *ast.FuncDecl) bool {
	_, ok := helpers[fd.Name.Name]
	return ok && !ast.IsExported(fd.Name.Name)
}

// paramsOf dá a posição de cada parâmetro com nome de fd.
func paramsOf(fd *ast.FuncDecl) map[string]int {
	params := map[string]int{}
	i := 0
	for _, field := range fd.Type.Params.List {
		if len(field.Names) == 0 {
			i++
			continue
		}
		for _, n := range field.Names {
			params[n.Name] = i
			i++
		}
	}
	return params
}

// packageHelpers acha as funções e os métodos do pacote que recebem o
// formato como parâmetro e o repassam ao i18n — ou a outro ajudante, por
// isso a volta até nada mudar. Para eles, o texto que o teste confere é o
// passado na chamada ao ajudante (avisos.add(code, path, "formato %s", v)).
// O método é reconhecido só pelo nome: sem os tipos, um método homônimo de
// outro tipo do mesmo pacote também seria cobrado. Só função não exportada
// vira ajudante: a exportada é chamada de outros pacotes, onde o teste não a
// procura, e o i18n dentro dela é acusado como texto não constante.
func packageHelpers(files []*ast.File) map[string]int {
	type candidate struct {
		decl    *ast.FuncDecl
		params  map[string]int
		imports map[string]string
	}
	var candidates []candidate
	for _, f := range files {
		imports := importNames(f)
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Body != nil && !ast.IsExported(fd.Name.Name) {
				candidates = append(candidates, candidate{fd, paramsOf(fd), imports})
			}
		}
	}
	helpers := map[string]int{}
	for changed := true; changed; {
		changed = false
		for _, c := range candidates {
			name := c.decl.Name.Name
			if _, exists := helpers[name]; exists {
				continue
			}
			ast.Inspect(c.decl.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				i, _, ok := callFormatIndex(call, c.imports, helpers)
				if !ok || len(call.Args) <= i {
					return true
				}
				if id, ok := call.Args[i].(*ast.Ident); ok {
					if p, ok := c.params[id.Name]; ok {
						helpers[name], changed = p, true
						return false
					}
				}
				return true
			})
		}
	}
	return helpers
}

// importNames devolve o nome local de cada import do arquivo.
func importNames(f *ast.File) map[string]string {
	names := map[string]string{}
	for _, imp := range f.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		name := path[strings.LastIndex(path, "/")+1:]
		if imp.Name != nil {
			name = imp.Name.Name
		}
		if name == "_" || name == "." {
			continue
		}
		names[path] = name
	}
	return names
}

// keptLines são as linhas com o comentário //i18n:keep: o texto ali, ou
// na linha seguinte, fica como está de propósito.
func keptLines(fset *token.FileSet, f *ast.File) map[int]bool {
	lines := map[int]bool{}
	for _, group := range f.Comments {
		for _, c := range group.List {
			if strings.HasPrefix(c.Text, "//i18n:keep") {
				lines[fset.Position(c.Pos()).Line] = true
			}
		}
	}
	return lines
}

// packageConsts junta as constantes do pacote — as de nível de pacote e
// as declaradas dentro de funções —, para o texto passado como constante (ou
// concatenado com uma) ser encontrado também. Sem os escopos, um nome
// declarado duas vezes com valores diferentes fica sem valor (nil): o texto
// que o usa é acusado como não constante, em vez de conferido com o errado.
func packageConsts(files []*ast.File) map[string]ast.Expr {
	consts := map[string]ast.Expr{}
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			gen, ok := n.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				return true
			}
			for _, spec := range gen.Specs {
				vs := spec.(*ast.ValueSpec)
				for i, name := range vs.Names {
					if i >= len(vs.Values) {
						continue
					}
					if prev, exists := consts[name.Name]; exists &&
						(prev == nil || types.ExprString(prev) != types.ExprString(vs.Values[i])) {
						consts[name.Name] = nil
						continue
					}
					consts[name.Name] = vs.Values[i]
				}
			}
			return false
		})
	}
	return consts
}

// resolver acha o texto de uma expressão constante de texto: literal,
// concatenação com + ou constante do pacote.
type resolver struct{ consts map[string]ast.Expr }

func (r resolver) text(e ast.Expr, depth int) (string, bool) {
	if depth > 32 {
		return "", false
	}
	switch e := e.(type) {
	case *ast.BasicLit:
		if e.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(e.Value)
		return s, err == nil
	case *ast.ParenExpr:
		return r.text(e.X, depth+1)
	case *ast.BinaryExpr:
		if e.Op != token.ADD {
			return "", false
		}
		a, okA := r.text(e.X, depth+1)
		b, okB := r.text(e.Y, depth+1)
		return a + b, okA && okB
	case *ast.Ident:
		if v, ok := r.consts[e.Name]; ok && v != nil {
			return r.text(v, depth+1)
		}
	}
	return "", false
}

// pieces é o texto de uma expressão com o que não é constante trocado por
// "…": `"falhou: " + err.Error()` dá "falhou: …".
func (r resolver) pieces(e ast.Expr, depth int) string {
	if s, ok := r.text(e, depth); ok {
		return s
	}
	if b, ok := e.(*ast.BinaryExpr); ok && b.Op == token.ADD && depth <= 32 {
		return r.pieces(b.X, depth+1) + r.pieces(b.Y, depth+1)
	}
	if p, ok := e.(*ast.ParenExpr); ok {
		return r.pieces(p.X, depth+1)
	}
	return "…"
}

// readCatalogs lê internal/infrastructure/i18n/catalog/*.go no formato do doc.go.
func readCatalogs(t *testing.T, root string) map[string]*catalogFile {
	t.Helper()
	dir := filepath.Join(root, "internal", "infrastructure", "i18n", "catalog")
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	catalogs := map[string]*catalogFile{}
	for _, a := range files {
		base := filepath.Base(a)
		if base == "doc.go" || strings.HasSuffix(base, "_test.go") {
			continue
		}
		catalogs[strings.TrimSuffix(base, ".go")] = readCatalog(t, root, a)
	}
	return catalogs
}

// blockLocale reconhece o primeiro argumento de Register: o nome da
// constante (i18n.En) leva ao idioma. O mapa sai das constantes Locale de
// locale.go, lidas com go/parser, filtradas pelos idiomas de tradução — assim
// o idioma novo é reconhecido pelo nome que ganhou lá, e o de origem continua
// recusado (não há catálogo de pt-BR).
var blockLocale = languageBlocks("locale.go", translationLocales)

// languageBlocks lê as constantes do tipo Locale declaradas no arquivo e
// devolve, para cada idioma pedido, o nome da sua constante. Um idioma sem
// constante fica de fora do mapa: o Register dele seria recusado, e
// TestEveryTranslationLocaleHasConstant diz por quê.
func languageBlocks(file string, locales []i18n.Locale) map[string]i18n.Locale {
	f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.SkipObjectResolution)
	if err != nil {
		return nil
	}
	blocks := map[string]i18n.Locale{}
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.CONST {
			continue
		}
		for _, spec := range g.Specs {
			v, ok := spec.(*ast.ValueSpec)
			if !ok || len(v.Names) != len(v.Values) {
				continue
			}
			if typ, ok := v.Type.(*ast.Ident); !ok || typ.Name != "Locale" {
				continue
			}
			for i, name := range v.Names {
				lit, ok := v.Values[i].(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					continue
				}
				val, err := strconv.Unquote(lit.Value)
				if err == nil && slices.Contains(locales, i18n.Locale(val)) {
					blocks[name.Name] = i18n.Locale(val)
				}
			}
		}
	}
	return blocks
}

// blockNames é a lista dos argumentos aceitos por Register, para a
// mensagem de recusa: "i18n.En ou i18n.Es".
func blockNames() string {
	names := slices.Sorted(maps.Keys(blockLocale))
	for i, n := range names {
		names[i] = "i18n." + n
	}
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " ou " + names[len(names)-1]
}

// TestEveryTranslationLocaleHasConstant: a derivação de blockLocale depende
// de locale.go declarar cada idioma como constante Locale com o valor literal.
// Se alguém declarar de outro jeito, o teste de cobertura recusaria todo
// Register daquele idioma com uma mensagem que não aponta a causa; este diz.
func TestEveryTranslationLocaleHasConstant(t *testing.T) {
	if len(translationLocales) == 0 {
		t.Fatal("i18n.Supported() não tem idioma além do de origem")
	}
	found := slices.Collect(maps.Values(blockLocale))
	for _, l := range translationLocales {
		if !slices.Contains(found, l) {
			t.Errorf("locale.go não declara %q como constante Locale com o valor literal", l)
		}
	}
	if len(blockLocale) != len(translationLocales) {
		t.Errorf("constantes achadas = %v, idiomas de tradução = %v", blockLocale, translationLocales)
	}
}

func readCatalog(t *testing.T, root, path string) *catalogFile {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("ler %s: %v", path, err)
	}
	rel, _ := filepath.Rel(root, path)
	cat := &catalogFile{path: rel, entries: map[i18n.Locale]map[string]string{}, lines: map[i18n.Locale]map[string]int{}}
	for _, group := range f.Comments {
		for _, c := range group.List {
			if strings.TrimSpace(c.Text) == "//i18n:parcial" {
				cat.partial = true
			}
		}
	}
	addIssue := func(n ast.Node, format string, args ...any) {
		cat.issues = append(cat.issues, fmt.Sprintf("%s:%d: ", rel, fset.Position(n.Pos()).Line)+fmt.Sprintf(format, args...))
	}
	r := resolver{}
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Register" {
			return true
		}
		if len(call.Args) != 2 {
			addIssue(call, "Register fora do formato do catalogo/doc.go")
			return false
		}
		var l i18n.Locale
		if s, ok := call.Args[0].(*ast.SelectorExpr); ok {
			l = blockLocale[s.Sel.Name]
		}
		if l == "" {
			addIssue(call, "o idioma do Register tem de ser %s", blockNames())
			return false
		}
		litMap, ok := call.Args[1].(*ast.CompositeLit)
		if !ok {
			addIssue(call, "o Register tem de receber o mapa literal, entrada por entrada")
			return false
		}
		if cat.entries[l] == nil {
			cat.entries[l] = map[string]string{}
			cat.lines[l] = map[string]int{}
		}
		for _, elt := range litMap.Elts {
			kv, ok := elt.(*ast.KeyValueExpr)
			if !ok {
				addIssue(elt, "entrada fora do formato chave: valor")
				continue
			}
			key, okK := r.text(kv.Key, 0)
			val, okV := r.text(kv.Value, 0)
			if !okK || !okV {
				addIssue(elt, "chave e tradução têm de ser texto literal")
				continue
			}
			if _, dup := cat.entries[l][key]; dup {
				addIssue(elt, "chave repetida em %s: %q", l, key)
			}
			cat.entries[l][key] = val
			cat.lines[l][key] = fset.Position(kv.Pos()).Line
		}
		return false
	})
	return cat
}

// Sinais de texto em português, para achar o fmt.Errorf e o errors.New que
// sobraram num pacote convertido. É uma heurística — as mensagens do Resqui
// não têm marca de idioma —, afinada nas mensagens que o código tem: letra
// acentuada, palavra que só o português usa, verbo no infinitivo abrindo a
// mensagem ou um trecho dela ("ler arquivo: %w", "asap: montar as claims",
// no formato "verbo objeto: causa" da casa) e particípio ("fluxo
// interrompido"). O que imita uma mensagem em inglês (a do Postman, a de um
// protocolo) é reconhecido pelas palavras do inglês e passa; o que ainda
// escapar aparece no teste da tela, em português no meio do inglês, e o
// //i18n:keep resolve o falso positivo.
var (
	formatVerb = regexp.MustCompile(`%[-+# 0]*(\[\d+\])?(\d+|\*)?(\.(\d+|\*)?)?(\[\d+\])?[a-zA-Z%]`)
	// portugueseWords não existem em inglês: decidem sozinhas.
	portugueseWords = wordSet("de da dos das na nos nas ao aos em um uma uns umas para pelo pela pelos pelas " +
		"com sem que ou mais foi seu sua nem como quando onde entre sobre o os deve pode precisa tem " +
		"ausente nulo nula vazio vazia falta fora fim linha coluna campo captura caminho barra arquivo pasta " +
		"corpo chave valor nome tipo esperado esperada")
	// ambiguousWords são do português e também do inglês: só contam quando
	// nada no texto é claramente inglês.
	ambiguousWords = wordSet("do no a as e se")
	// englishWords marcam a mensagem que imita uma em inglês.
	englishWords = wordSet("the is are was were not of to for with and an be been has have does did this " +
		"that from by at on it its or into while only already than cannot can must should invalid missing failed " +
		"unexpected unknown expected found too such required")
	// englishNouns terminam como um infinitivo do português e abrem
	// mensagens em inglês ("server error", "header too large").
	englishNouns = wordSet("server user header parameter number filter order buffer handler provider " +
		"folder writer reader marker timer peer layer worker owner answer other after never register cluster " +
		"container consumer identifier delimiter scanner parser encoder decoder sender receiver cipher signer " +
		"matcher error dir char var bar star clear year")
	portugueseSuffixes = []string{"ado", "ada", "ados", "adas", "ido", "ida", "idos", "idas", "ava", "avam", "agem"}
)

// wordSet é a lista de palavras separadas por espaço, como mapa.
func wordSet(words string) map[string]bool {
	m := map[string]bool{}
	for _, p := range strings.Fields(words) {
		m[p] = true
	}
	return m
}

func looksPortuguese(text string) bool {
	text = strings.ToLower(formatVerb.ReplaceAllString(text, " "))
	if strings.ContainsAny(text, "ãõçáéíóúâêôà") {
		return true
	}
	split := func(s string) []string {
		return strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) })
	}
	words := split(text)
	if slices.ContainsFunc(words, func(p string) bool { return portugueseWords[p] }) {
		return true
	}
	if slices.ContainsFunc(words, func(p string) bool { return englishWords[p] }) {
		return false
	}
	for _, p := range words {
		if ambiguousWords[p] {
			return true
		}
		if len(p) >= 5 && slices.ContainsFunc(portugueseSuffixes, func(s string) bool { return strings.HasSuffix(p, s) }) {
			return true
		}
	}
	// O infinitivo abre a mensagem ou um trecho dela, depois de um ":".
	for part := range strings.SplitSeq(text, ":") {
		if ps := split(part); len(ps) > 0 {
			p := ps[0]
			if len(p) >= 3 && !englishNouns[p] &&
				(strings.HasSuffix(p, "ar") || strings.HasSuffix(p, "er") || strings.HasSuffix(p, "ir")) {
				return true
			}
		}
	}
	return false
}

// A heurística tem de reconhecer as mensagens do Resqui e deixar passar as
// que imitam o Postman em inglês, os códigos de protocolo e as sem palavra.
func TestLooksPortuguese(t *testing.T) {
	cases := []struct {
		text string
		want bool
	}{
		{"assinar requisição: %w", true},
		{"ler csv: %w", true},
		{"importar cURL: %w", true},
		{"informe o fluxo", true},
		{"fluxo interrompido", true},
		{"JSON inesperado: %v", true},
		{"%w: uma lista tem mais de %d elementos", true},
		{"ntlm: esperava a mensagem tipo 2 (desafio)", true},
		{"Invalid URL", false},
		{"The encoded data was not valid for encoding utf-8", false},
		{"access_denied", false},
		{"pm.execution.skipRequest", false},
		{"%w: %d", false},
		{"%w em %s: %w", true},
		{"", false},
		// Os que escapavam da primeira versão, tirados do código.
		{"campo tree ausente", true},
		{"ServeMux nulo", true},
		{"falta a barra do caminho", true},
		{"{$} fora do fim", true},
		{"linha %d, coluna %d: %w", true},
		{"asap: montar as claims do token", true},
		{"captura %q: %w", true},
		// Inglês que parecia português.
		{"server error", false},
		{"user not found", false},
		{"header too large: %d", false},
		{"invalid header %q", false},
		{"parameter %s is required", false},
		{"do not retry", false},
		{"no such host", false},
		{"pattern %s (registered at %s) conflicts with pattern %s (registered at %s):\n%s", false},
	}
	for _, c := range cases {
		if got := looksPortuguese(c.text); got != c.want {
			t.Errorf("looksPortuguese(%q) = %v, quer %v", c.text, got, c.want)
		}
	}
}
