package mock

import (
	"regexp"
	"strings"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Program representa o pacote executável de mocks com código de uma coleção:
// manipuladores ativos, estado inicial JSON compartilhado e flag de confiança da coleção.
type Program struct {
	CollectionID string
	Trusted      bool
	Sources      []Source
	Seed         string
}

// Source define um único manipulador de mock com código e seu padrão de rota.
type Source struct {
	MockID string
	Method string
	Path   string
	Code   string
}

// ServiceError representa um erro mapeável para HTTP produzido por um serviço
// em contêiner ou pela camada de roteamento do proxy reverso.
type ServiceError struct {
	Status     int
	RetryAfter time.Duration
	State      string
	Text       func(locale i18n.Locale) string
}

// Error devolve o texto do erro no idioma padrão (pt-BR).
func (e *ServiceError) Error() string {
	if e.Text != nil {
		return e.Text(i18n.PtBR)
	}
	return "service error"
}

// urlPortPattern casa uma porta literal ou um placeholder {{variável}} de porta.
const urlPortPattern = `(?:[0-9]{1,5}|\{\{[^{}]*\}\})`

var (
	hostPattern     = regexp.MustCompile(`(?i)^(?:\[[0-9a-f:.]+\]|localhost|[a-z0-9-]+(?:\.[a-z0-9-]+)+)(?::` + urlPortPattern + `)?$|^[a-z0-9.-]+:` + urlPortPattern + `$`)
	basePortPattern = regexp.MustCompile(`^:` + urlPortPattern)
)

// PathFromURL extrai o caminho do endpoint de mock de uma URL de requisição
// (absoluta, relativa ao esquema, prefixada por variável ou relativa),
// removendo credenciais, autoridade, query string e fragmento e normalizando as barras.
func PathFromURL(url string) string {
	if i := strings.IndexAny(url, "?#"); i != -1 {
		url = url[:i]
	}
	url = strings.TrimSpace(url)

	if i := strings.Index(url, "://"); i != -1 {
		return afterAuthority(url[i+3:])
	}
	if strings.HasPrefix(url, "//") {
		return afterAuthority(url[2:])
	}
	if first, _, _ := strings.Cut(url, "/"); !strings.HasPrefix(url, "/") &&
		(strings.Contains(first, "@") || hostPattern.MatchString(first)) {
		return afterAuthority(url)
	}
	if strings.HasPrefix(url, "{{") {
		if end := strings.Index(url, "}}"); end != -1 {
			rest := url[end+2:]
			if port := basePortPattern.FindString(rest); port != "" &&
				(len(port) == len(rest) || rest[len(port)] == '/') {
				rest = rest[len(port):]
			}
			return normalizePath(rest)
		}
	}
	return normalizePath(url)
}

func afterAuthority(rest string) string {
	slash := strings.Index(rest, "/")
	if slash == -1 {
		return "/"
	}
	return normalizePath(rest[slash:])
}

func normalizePath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return "/"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	if len(p) > 1 {
		p = strings.TrimRight(p, "/")
		if p == "" {
			return "/"
		}
	}
	return p
}
