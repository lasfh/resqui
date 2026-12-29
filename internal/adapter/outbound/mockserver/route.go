// Package mockserver serve uma coleção como se fosse a API de verdade,
// devolvendo as respostas de exemplo guardadas nas requisições.
package mockserver

import (
	"net/http"
	"strings"

	dommock "github.com/lasfh/resqui/internal/domain/mock"
)

// Route é um endpoint do mock: método e caminho, com os mocks que o atendem.
// São vários quando a mesma rota tem respostas alternativas — o achado e o
// não-encontrado do mesmo `/pedidos/{{id}}`, por exemplo.
type Route struct {
	Method string
	// Path é o padrão, com `{{var}}` e `:var` valendo por qualquer segmento.
	Path  string
	Mocks []dommock.Mock
}

// Path extrai de uma URL o caminho que o mock atende. Serve para sugerir o
// caminho de um mock a partir de uma requisição, e para a migração das
// respostas de exemplo que antes viviam dentro delas.
//
// A URL pode ser qualquer coisa que se escreve num cliente HTTP — absoluta,
// começando por uma variável, ou só o caminho —, então a extração é por texto:
// tentar interpretá-la como URL falharia justamente nos casos com `{{var}}`.
//
// A autoridade nunca entra no caminho, nem quando a URL vem sem esquema: a
// relativa ao esquema (`//usuario:senha@host/x`) e a que o Resqui, como o
// Postman, completa com http:// (`usuario:senha@host/x`, reconhecida pelo
// `@` no primeiro pedaço) perdem tudo até a primeira barra depois do host. É
// a mesma leitura de redact.URL: o caminho sai daqui para o contexto da IA e
// para o mock gerado, e não pode levar usuário, senha nem host.
//
// Sem esquema e sem credencial, o primeiro pedaço também é host quando tem a
// cara de um — um ponto, uma porta, colchetes ou localhost
// (`intranet.corp:8443/x`, `localhost:{{port}}/x`, `[::1]:8080/x`) —, porque a
// execução o completa com http://; `pedidos/1` escrito sem a barra continua
// caminho. A porta escrita logo depois da variável da base (`{{host}}:8080/x`,
// `{{host}}:{{port}}/x`) também sai: como segmento, `:8080` seria lido pelo
// servidor de mock como variável de caminho e casaria com qualquer coisa. É a
// mesma regra para o "Criar mock deste exemplo", para a migração e para a
// geração com IA, e as três dão a mesma rota.
func Path(url string) string {
	return dommock.PathFromURL(url)
}

func normalizePath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	// Uma barra final não distingue endpoint: /pedidos e /pedidos/ são o mesmo.
	if len(path) > 1 {
		path = strings.TrimRight(path, "/")
		if path == "" {
			return "/"
		}
	}
	return path
}

// RoutesOf agrupa os mocks ligados por método e caminho, preservando a ordem em
// que a coleção os lista: é ela que decide qual responde quando não se escolhe.
func RoutesOf(mocks []*dommock.Mock) []Route {
	out := []Route{}
	index := map[string]int{}
	for _, mk := range mocks {
		if mk == nil || !mk.Enabled {
			continue
		}
		clean := mk.Sanitized()
		clean.Path = normalizePath(clean.Path)
		key := clean.Method + " " + clean.Path
		if i, ok := index[key]; ok {
			out[i].Mocks = append(out[i].Mocks, clean)
			continue
		}
		index[key] = len(out)
		out = append(out, Route{Method: clean.Method, Path: clean.Path, Mocks: []dommock.Mock{clean}})
	}
	return out
}

// Match escolhe a rota que atende método e caminho, ou nil.
//
// Entre várias que servem, ganha a mais específica: um segmento literal vale
// mais que um `{{var}}` ou um `:var`, então `/pedidos/novo` prefere a rota
// literal à `/pedidos/{{id}}`. Empate fica com a primeira, que é a ordem da
// coleção.
func Match(routes []Route, method, path string) *Route {
	method = strings.ToUpper(method)
	target := pathSegments(normalizePath(path))

	best := -1
	var chosen *Route
	for i := range routes {
		if routes[i].Method != method {
			continue
		}
		points, ok := scoreMatch(pathSegments(routes[i].Path), target)
		if ok && points > best {
			best, chosen = points, &routes[i]
		}
	}
	return chosen
}

func pathSegments(path string) []string {
	if path == "/" {
		return nil
	}
	return strings.Split(strings.TrimPrefix(path, "/"), "/")
}

// scoreMatch compara padrão e caminho segmento a segmento, e devolve quanto o
// padrão é específico. Um `{{var}}` ou um `:var` casa com um segmento
// qualquer, menos vazio.
func scoreMatch(pattern, target []string) (int, bool) {
	if len(pattern) != len(target) {
		return 0, false
	}
	points := 0
	for i, seg := range pattern {
		if strings.HasPrefix(seg, "{{") && strings.HasSuffix(seg, "}}") {
			if target[i] == "" {
				return 0, false
			}
			points++
			continue
		}
		if suffix, ok := pathVariable(seg); ok {
			// O sufixo literal (`.json` em `:id.json`) tem de estar lá, e
			// sobrar ao menos um caractere para a variável.
			if len(target[i]) <= len(suffix) || !strings.HasSuffix(target[i], suffix) {
				return 0, false
			}
			points++
			continue
		}
		if seg != target[i] {
			return 0, false
		}
		points += 2
	}
	return points, true
}

// Params extrai do caminho pedido os valores dos segmentos variáveis do
// padrão de um mock — `{{nome}}` e `:nome` —, que o manipulador de um mock com
// código recebe em req.params. A regra de casamento é a de Match (mesmo
// número de segmentos, literal igual, sufixo de `:id.json` presente); se o
// caminho não casa com o padrão, o mapa sai vazio, nunca nil. O valor é o do
// segmento como o servidor o decodificou (r.URL.Path). Um nome repetido fica
// com o último valor, e um `{{}}` sem nome não entra.
func Params(pattern, path string) map[string]string {
	out := map[string]string{}
	p, target := pathSegments(normalizePath(pattern)), pathSegments(normalizePath(path))
	if _, ok := scoreMatch(p, target); !ok {
		return out
	}
	for i, seg := range p {
		if strings.HasPrefix(seg, "{{") && strings.HasSuffix(seg, "}}") && len(seg) >= 4 {
			if name := strings.TrimSpace(seg[2 : len(seg)-2]); name != "" {
				out[name] = target[i]
			}
			continue
		}
		if suffix, ok := pathVariable(seg); ok {
			name := strings.TrimSuffix(seg[1:], suffix)
			out[name] = strings.TrimSuffix(target[i], suffix)
		}
	}
	return out
}

// framingHeaders são os headers que dizem como a resposta viaja,
// e não o que ela é. Quem os escreve é o net/http: um Content-Length que não
// bate com o corpo deixa o cliente esperando bytes que nunca chegam, e um
// Transfer-Encoding copiado sai duplicado. Valem para todo mock.
var framingHeaders = map[string]bool{
	"Content-Length":    true,
	"Transfer-Encoding": true,
	"Connection":        true,
	"Keep-Alive":        true,
	"Upgrade":           true,
	"Trailer":           true,
	"Te":                true,
}

// FramingHeader diz se o header é de enquadramento ou de salto
// (Content-Length, Transfer-Encoding, Connection…), que o servidor de mock
// não copia de mock nenhum.
func FramingHeader(name string) bool {
	return framingHeaders[http.CanonicalHeaderKey(strings.TrimSpace(name))]
}

// AllowedHeader diz se um header devolvido pelo manipulador de um mock
// com código pode ir para o cliente. Além dos de enquadramento, ficam fora:
// Proxy-*, por serem de salto; Set-Cookie, porque cookie não separa porta em
// 127.0.0.1 e, somado ao CORS liberado, viraria um canal entre sites;
// Access-Control-*, porque o CORS do mock é do servidor; e X-Resqui-Mock, que
// o servidor reescreve dizendo quem respondeu. Name que não é token de HTTP
// também fica fora — o net/http o descartaria em silêncio.
func AllowedHeader(name string) bool {
	if !isValidHeaderName(name) {
		return false
	}
	c := http.CanonicalHeaderKey(name)
	switch {
	case framingHeaders[c], c == "Set-Cookie", c == http.CanonicalHeaderKey(MockHeader),
		strings.HasPrefix(c, "Proxy-"), strings.HasPrefix(c, "Access-Control-"):
		return false
	}
	return true
}

// isValidHeaderName confere o nome contra a gramática de token da RFC
// 9110, seção 5.6.2.
func isValidHeaderName(name string) bool {
	if name == "" || len(name) > 256 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0:
		default:
			return false
		}
	}
	return true
}

// pathVariable diz se o segmento é uma path variable no estilo do
// Postman — começa com `:` — e devolve o que vem depois do nome. A regra é a
// do SDK do Postman: o nome vai até o primeiro ponto, então `:id.json` é a
// variável `id` seguida do literal `.json`. Sem isso, o mock criado de uma
// requisição com `/pedidos/:id` exigiria que o cliente pedisse literalmente
// `/pedidos/:id`, e nunca casaria. Um `:` sozinho, ou seguido logo de ponto,
// não tem nome e continua literal.
func pathVariable(seg string) (suffix string, ok bool) {
	if !strings.HasPrefix(seg, ":") {
		return "", false
	}
	name := seg[1:]
	if i := strings.IndexByte(name, '.'); i != -1 {
		name, suffix = name[:i], name[i:]
	}
	if name == "" {
		return "", false
	}
	return suffix, true
}
