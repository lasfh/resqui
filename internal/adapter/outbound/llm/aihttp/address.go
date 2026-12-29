package aihttp

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// ErrLocalBase indica base local inválida; não repete o valor para não expor
// credenciais eventualmente presentes na URL.
var ErrLocalBase = i18n.New("o endereço do servidor tem de ser desta máquina — http://127.0.0.1, http://[::1] ou http://localhost, com a porta — e sem usuário, caminho ou parâmetros")

// ErrBase é a base de destino fixo (ou de teste) que não é uma URL http(s)
// absoluta e limpa. É defeito de quem monta o cliente, não da pessoa.
var ErrBase = i18n.New("o endereço do servidor de IA não é uma URL http(s) sem usuário, parâmetros ou fragmento")

// ErrRoute é a rota fora da forma fixa (ver RouteURL). Também é defeito de
// quem chama: as rotas são constantes dos clientes.
var ErrRoute = i18n.New("a rota do servidor de IA não é um caminho fixo")

// maxLocalBase acompanha ai.NormalizeAILocalBaseURL.
const maxLocalBase = 200

// IsLoopbackHost aceita exatamente 127.0.0.1, ::1 ou localhost (já sem porta
// nem colchetes), recusando formas alternativas como 127.1, 0x7f.0.0.1,
// localhost., ::ffff:127.0.0.1, zona IPv6 e maiúsculas.
func IsLoopbackHost(host string) bool {
	switch host {
	case "127.0.0.1", "::1", "localhost":
		return true
	}
	return false
}

// CheckLocalBase revalida a base local normalizada na montagem do pedido
// (segunda trava após ai.NormalizeAILocalBaseURL; a terceira é LoopbackOnly).
// A regra é repetida aqui para manter o pacote folha sem importar internal/domain/ai.
func CheckLocalBase(base string) (*url.URL, error) {
	if len(base) == 0 || len(base) > maxLocalBase {
		return nil, ErrLocalBase
	}
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Opaque != "" || u.User != nil ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "" ||
		(u.Path != "" && u.Path != "/") || u.RawPath != "" || !IsLoopbackHost(u.Hostname()) {
		return nil, ErrLocalBase
	}
	if !validPort(u.Port()) {
		return nil, ErrLocalBase
	}
	return u, nil
}

// validPort diz se a porta é um número de 1 a 65535, só com dígitos e sem
// zero à esquerda (a forma gravada não tem). O url.Parse aceita 0 e 99999.
func validPort(p string) bool {
	if p == "" || len(p) > 5 || p[0] == '0' || strings.TrimLeft(p, "0123456789") != "" {
		return false
	}
	n, err := strconv.Atoi(p)
	return err == nil && n >= 1 && n <= 65535
}

// routePattern é a forma de uma rota: segmentos de letras minúsculas,
// dígitos, ponto, hífen e sublinhado, separados por "/", sem segmento vazio
// nem começado por ponto (o que tira "." e ".."). Não cabe nela %, ?, #, ":"
// nem maiúscula — nada que um id de modelo traga —, e é o que garante que só
// texto fixo vai no caminho.
var routePattern = regexp.MustCompile(`^[a-z0-9_-][a-z0-9._-]*(/[a-z0-9_-][a-z0-9._-]*)*$`)

// RouteURL junta uma rota fixa à base http(s), impedindo que dados externos
// (como IDs de modelo) entrem no caminho da URL. Para bases locais, use LocalURL.
func RouteURL(base, route string) (string, error) {
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Opaque != "" ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "" {
		return "", ErrBase
	}
	return joinRoute(u, route)
}

// LocalURL é RouteURL para a base de um servidor desta máquina: confere a
// base com CheckLocalBase (ErrLocalBase) e junta a rota.
//
//	LocalURL(cfg.BaseURL, "/api/tags")  // http://127.0.0.1:11434/api/tags
func LocalURL(base, route string) (string, error) {
	u, err := CheckLocalBase(base)
	if err != nil {
		return "", err
	}
	return joinRoute(u, route)
}

// joinRoute põe a rota conferida depois do caminho da base. A base é copiada:
// quem passou a sua não a vê mudar.
func joinRoute(base *url.URL, route string) (string, error) {
	trimmed := strings.TrimPrefix(route, "/")
	if !routePattern.MatchString(trimmed) {
		return "", ErrRoute
	}
	u := *base
	u.Path = strings.TrimSuffix(u.Path, "/") + "/" + trimmed
	u.RawPath = ""
	return u.String(), nil
}
