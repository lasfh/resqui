package httpclient

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// applyCookies escreve o header Cookie a partir da lista da requisição.
//
// Os cookies da lista substituem os de mesmo nome que já venham num header
// Cookie escrito à mão (ou herdado da coleção), em vez de somar a eles: mandar
// o mesmo nome duas vezes deixa o servidor escolher qual vale, e a tela mostra
// as duas coisas como se fossem uma só. Nome que só existe no header é mantido.
//
// Com a lista preenchida, as linhas Cookie escritas à mão viram uma só: o
// RFC 6265 pede um único header Cookie, e a lista entra nele.
func applyCookies(h *headerList, cookies []shared.KeyValue) {
	added := cookies[:0:0]
	for _, kv := range cookies {
		if kv.Enabled && strings.TrimSpace(kv.Key) != "" {
			added = append(added, kv)
		}
	}
	if len(added) == 0 {
		return
	}

	replaced := make(map[string]bool, len(added))
	for _, kv := range added {
		replaced[strings.TrimSpace(kv.Key)] = true
	}

	var pairs []string
	for _, pair := range strings.Split(strings.Join(h.values("Cookie"), ";"), ";") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		name, _, _ := strings.Cut(pair, "=")
		if replaced[strings.TrimSpace(name)] {
			continue
		}
		pairs = append(pairs, pair)
	}
	for _, kv := range added {
		pairs = append(pairs, strings.TrimSpace(kv.Key)+"="+strings.TrimSpace(kv.Value))
	}
	h.set("Cookie", strings.Join(pairs, "; "))
}

// parseResponseCookies interpreta os Set-Cookie da resposta. Uma linha que o
// parser recusa entra só com Raw preenchido: é o que o servidor mandou, e
// escondê-la faria parecer que ele não mandou cookie nenhum.
func parseResponseCookies(h http.Header) []execution.ResponseCookie {
	lines := h.Values("Set-Cookie")
	if len(lines) == 0 {
		return nil
	}
	out := make([]execution.ResponseCookie, 0, len(lines))
	for _, line := range lines {
		item := execution.ResponseCookie{Raw: line}
		if c, err := http.ParseSetCookie(line); err == nil {
			item.Name, item.Value = c.Name, c.Value
			item.Domain, item.Path = c.Domain, c.Path
			item.Expires = shared.NewTimestamp(c.Expires)
			item.MaxAge, item.Secure, item.HTTPOnly = c.MaxAge, c.Secure, c.HttpOnly
			item.SameSite = sameSiteName(c.SameSite)
		}
		out = append(out, item)
	}
	return out
}

func sameSiteName(s http.SameSite) string {
	switch s {
	case http.SameSiteLaxMode:
		return execution.SameSiteLax
	case http.SameSiteStrictMode:
		return execution.SameSiteStrict
	case http.SameSiteNoneMode:
		return execution.SameSiteNone
	default:
		return ""
	}
}

// clientJar prepara o jar para esta execução, ou devolve nulo quando não há
// jar — um http.CookieJar nulo por dentro de uma interface não nula faria o
// net/http tentar usá-lo.
func clientJar(jar *Jar, h http.Header, host string) http.CookieJar {
	if jar == nil {
		return nil
	}
	explicit := map[string]bool{}
	// O header já está montado; ler dele pega tanto a lista de cookies da
	// requisição quanto um Cookie escrito à mão.
	for _, c := range (&http.Request{Header: h}).Cookies() {
		explicit[c.Name] = true
	}
	if len(explicit) == 0 {
		return jar
	}
	return filteredJar{Jar: jar, host: host, explicit: explicit}
}

// filteredJar esconde do cliente os cookies guardados cujo nome a
// requisição já manda à mão: o que está escrito na tela vence o que foi
// guardado, e mandar os dois deixaria o servidor escolher qual vale. Só no
// host de origem: um redirecionamento para outro host não leva o header
// Cookie escrito à mão, então lá não há o que esconder.
type filteredJar struct {
	*Jar
	host     string
	explicit map[string]bool
}

func (j filteredJar) Cookies(u *url.URL) []*http.Cookie {
	stored := j.Jar.Cookies(u)
	if u == nil || u.Host != j.host {
		return stored
	}
	out := stored[:0]
	for _, c := range stored {
		if !j.explicit[c.Name] {
			out = append(out, c)
		}
	}
	return out
}
