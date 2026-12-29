package httpclient

import (
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/publicsuffix"

	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Jar é o guarda-cookies de uma execução: recebe o que as respostas mandaram
// guardar e devolve, a cada requisição, o que aquele endereço deve receber.
// Quem o chama é o net/http, inclusive a cada redirecionamento, então as regras
// aqui são as do RFC 6265 — domínio, caminho, validade e Secure.
//
// Não é o net/http/cookiejar porque aquele não deixa ler o que guardou: sem
// enxergar o conteúdo não haveria como gravá-lo no banco entre execuções, nem
// como mostrá-lo na tela. O estado de partida vem do banco e o que mudou volta
// para lá pelo Changes.
type Jar struct {
	mu      sync.Mutex
	cookies map[cookieKey]execution.JarCookie
	upsert  map[cookieKey]bool
	remove  map[cookieKey]bool
	// now existe para os testes fixarem o relógio.
	now func() time.Time
}

// cookieKey é a identidade de um cookie no RFC 6265.
type cookieKey struct{ domain, path, name string }

// NewJar cria um jar já com os cookies guardados da coleção. Os que venceram
// ficam de fora: eles não seriam enviados de qualquer jeito, e carregá-los só
// faria o jar crescer.
func NewJar(stored []execution.JarCookie) *Jar {
	j := &Jar{
		cookies: make(map[cookieKey]execution.JarCookie, len(stored)),
		upsert:  map[cookieKey]bool{},
		remove:  map[cookieKey]bool{},
		now:     time.Now,
	}
	now := time.Now()
	for _, c := range stored {
		if c.Expired(now) {
			continue
		}
		j.cookies[cookieKeyOf(c)] = c
	}
	return j
}

func cookieKeyOf(c execution.JarCookie) cookieKey {
	return cookieKey{domain: c.Domain, path: c.Path, name: c.Name}
}

// SetCookies guarda os Set-Cookie de uma resposta. Um cookie recusado pelas
// regras de domínio é ignorado em silêncio, como faz um navegador — a resposta
// continua mostrando na aba Cookies tudo que o servidor mandou.
func (j *Jar) SetCookies(u *url.URL, cookies []*http.Cookie) {
	if u == nil {
		return
	}
	now := j.now()
	host := canonicalHost(u.Host)

	j.mu.Lock()
	defer j.mu.Unlock()
	for _, c := range cookies {
		item, ok := acceptCookie(host, u.Path, c, now)
		if !ok {
			continue
		}
		k := cookieKeyOf(item)
		// Max-Age negativo e data no passado são os dois jeitos de um servidor
		// pedir que o cookie seja apagado.
		if c.MaxAge < 0 || item.Expired(now) {
			delete(j.cookies, k)
			delete(j.upsert, k)
			j.remove[k] = true
			continue
		}
		item.UpdatedAt = shared.NewTimestamp(now)
		j.cookies[k] = item
		j.upsert[k] = true
		delete(j.remove, k)
	}
}

// Cookies devolve, para este endereço, os cookies guardados que valem nele.
func (j *Jar) Cookies(u *url.URL) []*http.Cookie {
	if u == nil {
		return nil
	}
	now := j.now()
	host := canonicalHost(u.Host)
	secure := u.Scheme == "https"
	path := u.Path
	if !strings.HasPrefix(path, "/") {
		path = "/"
	}

	j.mu.Lock()
	defer j.mu.Unlock()

	var matched []execution.JarCookie
	for _, c := range j.cookies {
		if c.Expired(now) || (c.Secure && !secure) {
			continue
		}
		if !matchDomain(host, c) || !matchPath(path, c.Path) {
			continue
		}
		matched = append(matched, c)
	}
	// A ordem é a do RFC: caminho mais específico primeiro e, no empate, o mais
	// antigo. Servidores desleixados leem só o primeiro de cada nome.
	slices.SortFunc(matched, func(a, b execution.JarCookie) int {
		if d := len(b.Path) - len(a.Path); d != 0 {
			return d
		}
		return a.UpdatedAt.Compare(b.UpdatedAt.Time)
	})

	out := make([]*http.Cookie, 0, len(matched))
	for _, c := range matched {
		out = append(out, &http.Cookie{Name: c.Name, Value: c.Value})
	}
	return out
}

// Changes devolve o que esta execução mudou: os cookies a gravar e os a
// apagar. Só o delta, e não o jar inteiro, para que duas execuções ao mesmo
// tempo não desfaçam uma o trabalho da outra ao voltar para o banco.
func (j *Jar) Changes() (upsert, remove []execution.JarCookie) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for k := range j.upsert {
		upsert = append(upsert, j.cookies[k])
	}
	for k := range j.remove {
		remove = append(remove, execution.JarCookie{Domain: k.domain, Path: k.path, Name: k.name})
	}
	return upsert, remove
}

// acceptCookie aplica a um Set-Cookie as regras de domínio, caminho e validade,
// devolvendo o cookie pronto para guardar.
func acceptCookie(host, urlPath string, c *http.Cookie, now time.Time) (execution.JarCookie, bool) {
	if c == nil || c.Name == "" || host == "" {
		return execution.JarCookie{}, false
	}

	item := execution.JarCookie{
		Name: c.Name, Value: c.Value, Secure: c.Secure, HTTPOnly: c.HttpOnly,
		SameSite: sameSiteName(c.SameSite),
	}

	domain := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(c.Domain), "."))
	switch {
	case domain == "":
		item.Domain, item.HostOnly = host, true
	case !matchDomainSuffix(host, domain):
		// Cookie para outro domínio que não o da resposta: é o caso clássico de
		// um servidor tentando escrever na casa do vizinho.
		return execution.JarCookie{}, false
	case isTooBroadDomain(host, domain):
		return execution.JarCookie{}, false
	default:
		item.Domain = domain
	}

	item.Path = c.Path
	if !strings.HasPrefix(item.Path, "/") {
		item.Path = defaultCookiePath(urlPath)
	}

	switch {
	case c.MaxAge > 0:
		item.Expires = shared.NewTimestamp(now.Add(time.Duration(c.MaxAge) * time.Second))
	case c.MaxAge < 0:
		// Pedido de remoção; quem chama trata pelo MaxAge, e a data no passado
		// mantém o item coerente caso ele acabe olhado por outro caminho.
		item.Expires = shared.NewTimestamp(now.Add(-time.Second))
	case !c.Expires.IsZero():
		item.Expires = shared.NewTimestamp(c.Expires)
	}
	return item, true
}

// isTooBroadDomain recusa um cookie escrito para um sufixo público inteiro —
// `.com`, `.co.uk` —, que valeria em todo site debaixo dele. Um host que é ele
// mesmo o sufixo (`localhost`) continua podendo escrever para si.
func isTooBroadDomain(host, domain string) bool {
	if host == domain || net.ParseIP(host) != nil {
		return false
	}
	suffix, _ := publicsuffix.PublicSuffix(domain)
	return suffix == domain
}

// matchDomain diz se o cookie guardado vale para este host.
func matchDomain(host string, c execution.JarCookie) bool {
	if c.HostOnly {
		return host == c.Domain
	}
	return matchDomainSuffix(host, c.Domain)
}

// matchDomainSuffix é o domain-match do RFC 6265: o host é o domínio ou termina nele
// depois de um ponto. Um IP só casa consigo mesmo.
func matchDomainSuffix(host, domain string) bool {
	if host == domain {
		return true
	}
	if domain == "" || net.ParseIP(host) != nil {
		return false
	}
	return strings.HasSuffix(host, "."+domain)
}

// matchPath é o path-match do RFC 6265.
func matchPath(reqPath, cookiePath string) bool {
	if cookiePath == "" || reqPath == cookiePath {
		return true
	}
	if !strings.HasPrefix(reqPath, cookiePath) {
		return false
	}
	return strings.HasSuffix(cookiePath, "/") || reqPath[len(cookiePath)] == '/'
}

// defaultCookiePath é o default-path do RFC 6265: o diretório do recurso pedido.
func defaultCookiePath(p string) string {
	if !strings.HasPrefix(p, "/") {
		return "/"
	}
	i := strings.LastIndex(p, "/")
	if i <= 0 {
		return "/"
	}
	return p[:i]
}

// canonicalHost tira a porta, o ponto final e as maiúsculas do host.
func canonicalHost(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	return strings.Trim(host, "[]")
}

// Os métodos abaixo dão ao script (pm.cookies.jar()) o mesmo guarda-cookies
// que as requisições usam, endereçado por URL como no Postman. Tudo que eles
// mudam entra no mesmo delta de Changes: um cookie que o script grava antes
// do login vai para o banco junto dos que o servidor mandou.

// CookiesFor devolve, com os atributos, os cookies guardados que iriam numa
// requisição para rawURL — mesmas regras de domínio, caminho, Secure e
// validade do envio, na mesma ordem.
func (j *Jar) CookiesFor(rawURL string) ([]execution.JarCookie, error) {
	u, err := parseCookieURL(rawURL)
	if err != nil {
		return nil, err
	}
	now := j.now()
	host := canonicalHost(u.Host)
	secure := u.Scheme == "https"
	path := u.Path
	if !strings.HasPrefix(path, "/") {
		path = "/"
	}

	j.mu.Lock()
	defer j.mu.Unlock()
	var out []execution.JarCookie
	for _, c := range j.cookies {
		if c.Expired(now) || (c.Secure && !secure) {
			continue
		}
		if matchDomain(host, c) && matchPath(path, c.Path) {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b execution.JarCookie) int {
		if d := len(b.Path) - len(a.Path); d != 0 {
			return d
		}
		return a.UpdatedAt.Compare(b.UpdatedAt.Time)
	})
	return out, nil
}

// SetCookie guarda um cookie como se ele tivesse chegado num Set-Cookie de
// uma resposta de rawURL: as mesmas regras valem, e um cookie para outro
// domínio é recusado com erro — o script precisa saber que nada foi gravado.
// Domain vazio é cookie só daquele host; Expires zerado é cookie de sessão; um
// Expires no passado apaga o cookie.
func (j *Jar) SetCookie(rawURL string, c execution.JarCookie) error {
	u, err := parseCookieURL(rawURL)
	if err != nil {
		return err
	}
	hc := &http.Cookie{
		Name: c.Name, Value: c.Value, Domain: c.Domain, Path: c.Path,
		Expires: c.Expires.Time, Secure: c.Secure, HttpOnly: c.HTTPOnly,
		SameSite: parseSameSite(c.SameSite),
	}
	now := j.now()
	item, ok := acceptCookie(canonicalHost(u.Host), u.Path, hc, now)
	if !ok {
		return i18n.Errorf("guardar cookie %q: não vale para %s", c.Name, canonicalHost(u.Host))
	}
	// Um script pode pedir hostOnly mesmo escrevendo o domínio (é como o
	// Postman descreve um cookie); só vale quando o domínio é o próprio host.
	if c.HostOnly && item.Domain == canonicalHost(u.Host) {
		item.HostOnly = true
	}

	k := cookieKeyOf(item)
	j.mu.Lock()
	defer j.mu.Unlock()
	if item.Expired(now) {
		j.forget(k)
		return nil
	}
	item.UpdatedAt = shared.NewTimestamp(now)
	j.cookies[k] = item
	j.upsert[k] = true
	delete(j.remove, k)
	return nil
}

// RemoveCookie apaga os cookies de nome name do domínio de rawURL, em
// qualquer caminho — é o pm.cookies.jar().unset do Postman.
func (j *Jar) RemoveCookie(rawURL, name string) error {
	return j.deleteForDomain(rawURL, func(c execution.JarCookie) bool { return c.Name == name })
}

// ClearCookies apaga todos os cookies que valem para o domínio de rawURL — o
// pm.cookies.jar().clear do Postman. Cookies de outros domínios ficam.
func (j *Jar) ClearCookies(rawURL string) error {
	return j.deleteForDomain(rawURL, func(execution.JarCookie) bool { return true })
}

func (j *Jar) deleteForDomain(rawURL string, match func(execution.JarCookie) bool) error {
	u, err := parseCookieURL(rawURL)
	if err != nil {
		return err
	}
	host := canonicalHost(u.Host)
	j.mu.Lock()
	defer j.mu.Unlock()
	for k, c := range j.cookies {
		if matchDomain(host, c) && match(c) {
			j.forget(k)
		}
	}
	return nil
}

// forget tira um cookie do jar e registra a remoção no delta. Quem chama
// segura o mutex.
func (j *Jar) forget(k cookieKey) {
	delete(j.cookies, k)
	delete(j.upsert, k)
	j.remove[k] = true
}

// parseCookieURL lê a URL que um script passou. Sem esquema vale http, como numa
// execução; sem host não há domínio a que o cookie pertença.
func parseCookieURL(rawURL string) (*url.URL, error) {
	raw := strings.TrimSpace(rawURL)
	if i := strings.Index(raw, "://"); i < 0 || strings.ContainsAny(raw[:i], "/?#") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, i18n.Errorf("ler a URL do cookie: %w", err)
	}
	if canonicalHost(u.Host) == "" {
		return nil, i18n.Errorf("ler a URL do cookie: falta o domínio")
	}
	return u, nil
}

// parseSameSite é o inverso de sameSiteName.
func parseSameSite(name string) http.SameSite {
	switch strings.ToLower(name) {
	case execution.SameSiteLax:
		return http.SameSiteLaxMode
	case execution.SameSiteStrict:
		return http.SameSiteStrictMode
	case execution.SameSiteNone:
		return http.SameSiteNoneMode
	default:
		return http.SameSiteDefaultMode
	}
}
