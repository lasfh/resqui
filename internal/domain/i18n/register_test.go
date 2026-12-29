package i18n_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// O catálogo é carregado uma vez na subida: Register só pode ser chamado no
// init dos arquivos de internal/infrastructure/i18n/catalog, para evitar
// disputa de lock e traduções dependentes da ordem de execução.
func TestRegisterOnlyInCatalogInit(t *testing.T) {
	root := moduleRoot(t)
	catalogDir := filepath.Join(root, "internal", "infrastructure", "i18n", "catalog")
	inInit := 0
	for _, top := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			inCatalog := filepath.Dir(path) == catalogDir
			for _, decl := range f.Decls {
				fd, _ := decl.(*ast.FuncDecl)
				isInit := fd != nil && fd.Recv == nil && fd.Name.Name == "init"
				ast.Inspect(decl, func(n ast.Node) bool {
					call, ok := n.(*ast.CallExpr)
					if !ok {
						return true
					}
					sel, ok := call.Fun.(*ast.SelectorExpr)
					if !ok || sel.Sel.Name != "Register" {
						return true
					}
					if x, ok := sel.X.(*ast.Ident); !ok || x.Name != "i18n" {
						return true
					}
					rel, _ := filepath.Rel(root, path)
					switch {
					case !inCatalog:
						t.Errorf("%s:%d: i18n.Register fora de internal/infrastructure/i18n/catalog", rel, fset.Position(call.Pos()).Line)
					case !isInit:
						t.Errorf("%s:%d: i18n.Register fora do init", rel, fset.Position(call.Pos()).Line)
					default:
						inInit++
					}
					return true
				})
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if inInit == 0 {
		t.Error("nenhum Register no init do catálogo: o teste não achou o que conferir")
	}
}
