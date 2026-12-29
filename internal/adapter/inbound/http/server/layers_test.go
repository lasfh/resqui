package server

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/routes"
)

// Verifica os imports do código de produção em internal/ para garantir que as
// camadas hexagonais (domain, application, adapter, infrastructure) não sejam furadas.

const internalPrefix = "github.com/lasfh/resqui/internal/"

func withinPkg(p, root string) bool { return p == root || underPkg(p, root) }

func underPkg(p, root string) bool { return strings.HasPrefix(p, root+"/") }

// appSharedPackages são os pacotes de suporte da camada application que não são
// serviços de um único recurso HTTP.
var appSharedPackages = map[string]bool{
	"application/apperr":      true,
	"application/dto":         true,
	"application/llm":         true,
	"application/mockgen":     true,
	"application/engine":      true,
	"application/suiteengine": true,
}

// isConcreteStorageOrRuntimeAdapter identifica adaptadores de persistência ou
// runtime externo que a camada de aplicação nunca pode importar diretamente.
func isConcreteStorageOrRuntimeAdapter(imp string) bool {
	return withinPkg(imp, "adapter/inbound") ||
		withinPkg(imp, "adapter/outbound/sqlite") ||
		withinPkg(imp, "adapter/outbound/preferences") ||
		withinPkg(imp, "adapter/outbound/llm") ||
		withinPkg(imp, "adapter/outbound/mockjs") ||
		withinPkg(imp, "adapter/outbound/oci") ||
		withinPkg(imp, "adapter/outbound/containerservice")
}

// forbiddenImport diz por que pkg não pode importar imported, ou "" se
// pode. Os dois vêm pelo caminho de dentro de internal/ ("application/mock");
// o que não é de internal/ vem pelo caminho de importação inteiro ("net/http").
func forbiddenImport(pkg, imported string) string {
	const (
		domainPkg      = "domain"
		applicationPkg = "application"
		appDTO         = "application/dto"
		appErr         = "application/apperr"
		adaptersPkg    = "adapter"
		inbound        = "adapter/inbound"
		sqlitePkg      = "adapter/outbound/sqlite"
		httpDTO        = "adapter/inbound/http/dto"
		handlers       = "adapter/inbound/http/handler"
		middlewares    = "adapter/inbound/http/middleware"
		routesPkg      = "adapter/inbound/http/routes"
		serverPkg      = "adapter/inbound/http/server"
		infraPkg       = "infrastructure"
	)
	aboveHandler := withinPkg(imported, middlewares) || withinPkg(imported, routesPkg) || withinPkg(imported, serverPkg)

	switch {
	case withinPkg(pkg, domainPkg):
		if withinPkg(imported, applicationPkg) || withinPkg(imported, adaptersPkg) || withinPkg(imported, infraPkg) ||
			imported == "net/http" || imported == "database/sql" {
			return "o domínio não conhece application, adapters, infrastructure, net/http nem database/sql"
		}
	case withinPkg(pkg, infraPkg):
		if withinPkg(imported, applicationPkg) || withinPkg(imported, adaptersPkg) {
			return "a infraestrutura não conhece application nem adapters"
		}
	case pkg == appDTO:
		if imported == "net/http" || (underPkg(imported, applicationPkg) && imported != appDTO) || isConcreteStorageOrRuntimeAdapter(imported) {
			return "o dto de aplicação não conhece HTTP, serviços nem adaptadores de persistência/entrada"
		}
	case pkg == appErr:
		if imported == "net/http" || withinPkg(imported, adaptersPkg) ||
			(underPkg(imported, applicationPkg) && imported != appErr && imported != appDTO) {
			return "application/apperr não conhece HTTP, adapters nem serviços de recurso"
		}
	case underPkg(pkg, applicationPkg):
		if isConcreteStorageOrRuntimeAdapter(imported) {
			return "a camada de aplicação não conhece adaptadores de entrada, SQLite, preferências, LLM, mockjs nem containerservice"
		}
	case pkg == sqlitePkg:
		if withinPkg(imported, applicationPkg) || withinPkg(imported, inbound) || withinPkg(imported, "adapter/outbound/mockserver") {
			return "o adaptador SQLite só conhece o domínio"
		}
	case pkg == httpDTO:
		if imported == "net/http" || withinPkg(imported, applicationPkg) || imported == sqlitePkg ||
			withinPkg(imported, handlers) || aboveHandler {
			return "o dto HTTP só mapeia o domínio para JSON, sem depender de net/http, application, SQLite nem handlers"
		}
	case pkg == handlers:
		if imported == sqlitePkg ||
			(underPkg(imported, applicationPkg) && !appSharedPackages[imported]) ||
			underPkg(imported, handlers) || aboveHandler {
			return "a base dos handlers não conhece SQLite, serviços nem handlers de recurso, nem o que fica acima dela"
		}
	case underPkg(pkg, handlers):
		switch {
		case imported == sqlitePkg:
			return "o handler não conhece SQLite: fala com o serviço, por interface"
		case underPkg(imported, handlers) && imported != pkg:
			return "o handler de um recurso não conhece o de outro"
		case underPkg(imported, applicationPkg) && !appSharedPackages[imported] && imported != applicationPkg+"/"+path.Base(pkg):
			return "o handler só conhece, dos serviços de recurso, o pacote do próprio recurso"
		case aboveHandler:
			return "o handler não conhece o middleware, as rotas nem o servidor"
		}
	case pkg == middlewares:
		if imported == sqlitePkg ||
			(underPkg(imported, applicationPkg) && !appSharedPackages[imported]) ||
			underPkg(imported, handlers) || withinPkg(imported, routesPkg) || withinPkg(imported, serverPkg) {
			return "o middleware não conhece SQLite, serviços nem handlers de recurso, rotas nem servidor"
		}
	case pkg == routesPkg:
		if imported == sqlitePkg || withinPkg(imported, domainPkg) || withinPkg(imported, applicationPkg) || withinPkg(imported, serverPkg) {
			return "as rotas só conhecem os handlers e middlewares: nem domínio, nem aplicação, nem SQLite, nem servidor"
		}
	case pkg == serverPkg:
		if underPkg(imported, handlers) {
			return "o servidor não conhece o handler de um recurso: entrega os serviços às rotas, e são elas que montam os handlers"
		}
		if withinPkg(imported, "adapter/outbound/mockjs") || withinPkg(imported, "adapter/outbound/oci") || withinPkg(imported, "adapter/inbound/mcp") {
			return "o servidor não importa mockjs, oci nem mcp: os testes internos deles o sobem"
		}
	}
	return ""
}

// A regra das camadas, caso a caso: o que cada pacote pode importar e o que
// fura uma camada.
func TestForbiddenImportFollowsLayers(t *testing.T) {
	t.Parallel()
	cases := []struct {
		pkg, imported string
		forbidden     bool
	}{
		// Permitidos.
		{"domain/collection", "domain/i18n", false},
		{"domain/collection", "domain/shared", false},
		{"infrastructure/config", "domain/i18n", false},
		{"infrastructure/logging", "log/slog", false},
		{"application/dto", "domain/collection", false},
		{"application/apperr", "domain/shared", false},
		{"application/run", "application/apperr", false},
		{"application/run", "application/oauth2", false},
		{"application/run", "application/engine", false},
		{"adapter/outbound/sqlite", "domain/collection", false},
		{"adapter/inbound/http/dto", "domain/collection", false},
		{"adapter/inbound/http/handler", "application/apperr", false},
		{"adapter/inbound/http/handler", "net/http", false},
		{"adapter/inbound/http/handler/mock", "adapter/inbound/http/handler", false},
		{"adapter/inbound/http/handler/mock", "adapter/inbound/http/dto", false},
		{"adapter/inbound/http/handler/mock", "application/apperr", false},
		{"adapter/inbound/http/handler/mock", "application/mock", false},
		{"adapter/inbound/http/middleware", "adapter/inbound/http/handler", false},
		{"adapter/inbound/http/routes", "adapter/inbound/http/handler", false},
		{"adapter/inbound/http/routes", "adapter/inbound/http/handler/mock", false},
		{"adapter/inbound/http/server", "adapter/outbound/sqlite", false},
		{"adapter/inbound/http/server", "adapter/inbound/http/handler", false},
		{"adapter/inbound/http/server", "application/mock", false},
		// Proibidos.
		{"domain/collection", "application/dto", true},
		{"domain/collection", "adapter/outbound/sqlite", true},
		{"domain/collection", "infrastructure/config", true},
		{"domain/collection", "net/http", true},
		{"domain/collection", "database/sql", true},
		{"infrastructure/config", "application/collection", true},
		{"infrastructure/logging", "adapter/inbound/http/handler", true},
		{"application/dto", "net/http", true},
		{"application/dto", "application/collection", true},
		{"application/dto", "adapter/inbound/http/handler", true},
		{"application/dto", "adapter/outbound/sqlite", true},
		{"application/apperr", "net/http", true},
		{"application/apperr", "application/run", true},
		{"application/apperr", "adapter/outbound/sqlite", true},
		{"application/run", "adapter/outbound/sqlite", true},
		{"application/run", "adapter/inbound/http/handler", true},
		{"application/run", "adapter/inbound/http/handler/run", true},
		{"application/mock", "adapter/outbound/mockjs", true},
		{"application/service", "adapter/outbound/containerservice", true},
		{"application/service", "adapter/outbound/oci", true},
		{"adapter/outbound/sqlite", "application/dto", true},
		{"adapter/outbound/sqlite", "application/collection", true},
		{"adapter/outbound/sqlite", "adapter/inbound/http/handler", true},
		{"adapter/outbound/sqlite", "adapter/outbound/mockserver", true},
		{"adapter/inbound/http/dto", "net/http", true},
		{"adapter/inbound/http/dto", "application/collection", true},
		{"adapter/inbound/http/dto", "adapter/outbound/sqlite", true},
		{"adapter/inbound/http/handler", "adapter/outbound/sqlite", true},
		{"adapter/inbound/http/handler", "application/run", true},
		{"adapter/inbound/http/handler", "adapter/inbound/http/handler/run", true},
		{"adapter/inbound/http/handler", "adapter/inbound/http/middleware", true},
		{"adapter/inbound/http/handler/mock", "adapter/outbound/sqlite", true},
		{"adapter/inbound/http/handler/mock", "adapter/inbound/http/handler/service", true},
		{"adapter/inbound/http/handler/mock", "application/service", true},
		{"adapter/inbound/http/handler/mock", "adapter/inbound/http/middleware", true},
		{"adapter/inbound/http/handler/mock", "adapter/inbound/http/routes", true},
		{"adapter/inbound/http/handler/mock", "adapter/inbound/http/server", true},
		{"adapter/inbound/http/middleware", "adapter/outbound/sqlite", true},
		{"adapter/inbound/http/middleware", "application/sync", true},
		{"adapter/inbound/http/middleware", "adapter/inbound/http/handler/mock", true},
		{"adapter/inbound/http/middleware", "adapter/inbound/http/routes", true},
		{"adapter/inbound/http/routes", "adapter/outbound/sqlite", true},
		{"adapter/inbound/http/routes", "application/apperr", true},
		{"adapter/inbound/http/routes", "application/mock", true},
		{"adapter/inbound/http/routes", "application/dto", true},
		{"adapter/inbound/http/routes", "domain/collection", true},
		{"adapter/inbound/http/routes", "adapter/inbound/http/server", true},
		{"adapter/inbound/http/server", "adapter/inbound/http/handler/mock", true},
		{"adapter/inbound/http/server", "adapter/outbound/mockjs", true},
		{"adapter/inbound/http/server", "adapter/outbound/oci", true},
		{"adapter/inbound/http/server", "adapter/inbound/mcp", true},
	}
	for _, c := range cases {
		if reason := forbiddenImport(c.pkg, c.imported); (reason != "") != c.forbidden {
			t.Errorf("forbiddenImport(%q, %q) = %q; proibido deveria ser %v", c.pkg, c.imported, reason, c.forbidden)
		}
	}
}

// Nenhum pacote de internal/{domain,application,adapter,infrastructure}
// importa, no código de produção, o que a camada dele não pode (forbiddenImport).
func TestAPILayersOnlyImportAllowedPackages(t *testing.T) {
	internalDir := filepath.Join("..", "..", "..", "..")
	counts := map[string]int{}
	for _, top := range []string{"domain", "application", "adapter", "infrastructure"} {
		err := filepath.WalkDir(filepath.Join(internalDir, top), func(name string, d fs.DirEntry, err error) error {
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
			rel, err := filepath.Rel(internalDir, filepath.Dir(name))
			if err != nil {
				return err
			}
			pkg := filepath.ToSlash(rel)
			f, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			counts[pkg]++
			for _, imp := range f.Imports {
				impPath, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					return err
				}
				if reason := forbiddenImport(pkg, strings.TrimPrefix(impPath, internalPrefix)); reason != "" {
					t.Errorf("%s importa %q: %s", filepath.ToSlash(name), impPath, reason)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("ler os pacotes de internal/%s: %v", top, err)
		}
	}

	for _, fixed := range []string{
		"domain/shared", "domain/collection", "domain/i18n",
		"application/dto", "application/apperr",
		"adapter/outbound/sqlite",
		"adapter/inbound/http/dto", "adapter/inbound/http/handler",
		"adapter/inbound/http/middleware", "adapter/inbound/http/routes", "adapter/inbound/http/server",
		"infrastructure/config", "infrastructure/logging",
	} {
		if counts[fixed] == 0 {
			t.Errorf("nenhum arquivo de produção lido em internal/%s: a leitura das camadas quebrou", fixed)
		}
	}

	var handlers, services []string
	for pkg := range counts {
		if underPkg(pkg, "adapter/inbound/http/handler") {
			handlers = append(handlers, path.Base(pkg))
		}
		if underPkg(pkg, "application") && !appSharedPackages[pkg] {
			services = append(services, path.Base(pkg))
		}
	}
	slices.Sort(handlers)
	slices.Sort(services)

	var resources []string
	for field := range reflect.TypeFor[routes.Deps]().Fields() {
		p := strings.TrimPrefix(field.Type.PkgPath(), internalPrefix)
		if underPkg(p, "adapter/inbound/http/handler") && !slices.Contains(resources, path.Base(p)) {
			resources = append(resources, path.Base(p))
		}
	}
	slices.Sort(resources)
	if !slices.Equal(handlers, resources) || !slices.Equal(handlers, services) {
		t.Errorf("pacotes de handler lidos: %q\npacotes de serviço lidos: %q\nrecursos de routes.Deps: %q\nquer os três iguais", handlers, services, resources)
	}
}
