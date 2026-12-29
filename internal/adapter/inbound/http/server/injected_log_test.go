package server

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Verifica por AST que o código de produção das camadas internas da API usa o
// logger injetado (log), e não slog global, pacote log, fmt.Print* ou println,
// sempre com a variante *Context quando há context.Context ou *http.Request.

// slogPackageFuncs são as funções de pacote do log/slog que escrevem no log
// padrão do processo, ou que o trocam.
var slogPackageFuncs = map[string]bool{
	"Debug": true, "Info": true, "Warn": true, "Error": true,
	"DebugContext": true, "InfoContext": true, "WarnContext": true, "ErrorContext": true,
	"Log": true, "LogAttrs": true, "Default": true, "SetDefault": true, "With": true,
}

// nonContextLogMethods são os métodos do *slog.Logger que registram sem contexto.
var nonContextLogMethods = map[string]bool{"Debug": true, "Info": true, "Warn": true, "Error": true}

// hasContextInScope diz se a função recebe um context.Context ou um
// *http.Request: é o caso em que o registro tem de usar a variante com
// contexto.
func hasContextInScope(fnType *ast.FuncType) bool {
	if fnType == nil || fnType.Params == nil {
		return false
	}
	for _, p := range fnType.Params.List {
		t := p.Type
		if star, ok := t.(*ast.StarExpr); ok {
			t = star.X
		}
		sel, ok := t.(*ast.SelectorExpr)
		if !ok {
			continue
		}
		if pkg, ok := sel.X.(*ast.Ident); ok && (pkg.Name == "context" && sel.Sel.Name == "Context" || pkg.Name == "http" && sel.Sel.Name == "Request") {
			return true
		}
	}
	return false
}

func lineOf(fset *token.FileSet, n ast.Node) string {
	p := fset.Position(n.Pos())
	return p.Filename + ":" + strconv.Itoa(p.Line)
}

// outsideInjectedLog retorna desvios de log com arquivo:linha e o total de
// chamadas válidas com contexto (análise sintática pelo nome log/slog/fmt).
func outsideInjectedLog(fset *token.FileSet, f *ast.File) (findings []string, calls int) {
	// imports é como o arquivo chama cada pacote que importa.
	imports := map[string]string{}
	for _, imp := range f.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		name := path[strings.LastIndex(path, "/")+1:]
		if imp.Name != nil {
			name = imp.Name.Name
		}
		imports[name] = path
		if path == "log" {
			findings = append(findings, lineOf(fset, imp)+": importa o pacote log")
		}
	}
	report := func(n ast.Node, msg string) {
		findings = append(findings, lineOf(fset, n)+": "+msg)
	}
	// stack são as funções em volta do nó visitado, da de fora para a de dentro.
	var stack []*ast.FuncType
	var visit func(n ast.Node) bool
	visit = func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncDecl:
			stack = append(stack, x.Type)
			if x.Body != nil {
				ast.Inspect(x.Body, visit)
			}
			stack = stack[:len(stack)-1]
			return false
		case *ast.FuncLit:
			stack = append(stack, x.Type)
			ast.Inspect(x.Body, visit)
			stack = stack[:len(stack)-1]
			return false
		case *ast.CallExpr:
			if id, ok := x.Fun.(*ast.Ident); ok && (id.Name == "print" || id.Name == "println") {
				report(x, id.Name+" escreve na saída de erro do processo")
			}
			sel, ok := x.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); ok {
				switch {
				case imports[pkg.Name] == "log/slog" && slogPackageFuncs[sel.Sel.Name]:
					report(x, "slog."+sel.Sel.Name+" usa o log padrão do processo, e não o logger injetado")
				case imports[pkg.Name] == "fmt" && strings.HasPrefix(sel.Sel.Name, "Print"):
					report(x, "fmt."+sel.Sel.Name+" escreve na saída padrão do processo")
				}
			}
			// O logger injetado chama-se sempre log: o parâmetro, ou o campo
			// de quem o guarda (h.log, s.log).
			isLog := false
			switch r := sel.X.(type) {
			case *ast.Ident:
				isLog = r.Name == "log" && imports["log"] == ""
			case *ast.SelectorExpr:
				isLog = r.Sel.Name == "log"
			}
			if !isLog {
				return true
			}
			switch {
			case strings.HasSuffix(sel.Sel.Name, "Context") && nonContextLogMethods[strings.TrimSuffix(sel.Sel.Name, "Context")]:
				calls++
			case nonContextLogMethods[sel.Sel.Name]:
				if slices.ContainsFunc(stack, hasContextInScope) {
					report(x, "registra com "+sel.Sel.Name+" tendo um contexto à mão: use "+sel.Sel.Name+"Context")
				}
			}
		}
		return true
	}
	ast.Inspect(f, visit)
	return findings, calls
}

// TestOutsideInjectedLogReportsEachViolation confere a própria conferência, num
// arquivo de mentira com um desvio de cada tipo e com o que não é desvio.
func TestOutsideInjectedLogReportsEachViolation(t *testing.T) {
	const src = `package p

import (
	"context"
	"fmt"
	"log"
	"log/slog"
	"net/http"
)

type h struct{ log *slog.Logger }

func (h *h) certo(ctx context.Context, w http.ResponseWriter) {
	h.log.WarnContext(ctx, "com contexto")
	fmt.Fprintf(w, "a resposta não é log")
	_ = slog.New(slog.DiscardHandler)
}

func semContextoNenhum(log *slog.Logger) { log.Info("sem contexto à mão: pode") }

func (h *h) errado(ctx context.Context, r *http.Request) {
	slog.Info("global")
	slog.ErrorContext(ctx, "global com contexto")
	log.Printf("pacote log")
	fmt.Println("saída padrão")
	println("embutida")
	h.log.Error("sem contexto, com ele à mão")
	func() { h.log.Debug("dentro de uma função anônima") }()
}

func tambemErrado(r *http.Request, registro *h) { registro.log.Warn("o pedido tem contexto") }
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	findings, calls := outsideInjectedLog(fset, f)
	if calls != 1 {
		t.Errorf("%d registros do jeito certo contados, quer 1", calls)
	}
	want := []string{
		"p.go:6: importa o pacote log",
		"p.go:22: slog.Info usa o log padrão do processo, e não o logger injetado",
		"p.go:23: slog.ErrorContext usa o log padrão do processo, e não o logger injetado",
		"p.go:25: fmt.Println escreve na saída padrão do processo",
		"p.go:26: println escreve na saída de erro do processo",
		"p.go:27: registra com Error tendo um contexto à mão: use ErrorContext",
		"p.go:28: registra com Debug tendo um contexto à mão: use DebugContext",
		"p.go:31: registra com Warn tendo um contexto à mão: use WarnContext",
	}
	if strings.Join(findings, "\n") != strings.Join(want, "\n") {
		t.Errorf("achados:\n  %s\nquer:\n  %s", strings.Join(findings, "\n  "), strings.Join(want, "\n  "))
	}
}

// TestAPILoggingUsesInjectedLogger lê o código de produção das camadas
// internas da API (domain, application, adapter/inbound/http,
// adapter/outbound/sqlite e infrastructure) e reprova o que registra fora do
// logger injetado, ou sem o contexto que tem à mão.
func TestAPILoggingUsesInjectedLogger(t *testing.T) {
	internals := filepath.Join("..", "..", "..", "..")
	files, logCalls := 0, 0
	for _, root := range []string{"domain", "application", filepath.Join("adapter", "inbound", "http"), filepath.Join("adapter", "outbound", "sqlite"), "infrastructure"} {
		err := filepath.WalkDir(filepath.Join(internals, root), func(name string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if d.Name() == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				return nil
			}
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, name, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			files++
			findings, calls := outsideInjectedLog(fset, f)
			logCalls += calls
			for _, finding := range findings {
				t.Error(filepath.ToSlash(finding))
			}
			return nil
		})
		if err != nil {
			t.Fatalf("ler internal/%s: %v", root, err)
		}
	}
	// Um diretório que mudou de lugar, ou o logger que passou a ter outro
	// nome, não pode deixar o teste passar sem ter lido nada.
	if files < 100 || logCalls < 20 {
		t.Errorf("%d arquivos lidos e %d registros de log achados: a leitura quebrou", files, logCalls)
	}
}
