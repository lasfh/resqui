package script

import (
	"testing"
)

// A análise de URL por trás da classe URL (padrão WHATWG). Os casos saíram do
// comportamento descrito no padrão e conferido em navegadores e no Node; cada
// linha é uma entrada e o href que `new URL(entrada, base).href` devolve — ou
// vazio, quando o construtor lança.
func TestParseURL(t *testing.T) {
	cases := []struct{ input, base, href string }{
		{"https://exemplo.com", "", "https://exemplo.com/"},
		{"HTTPS://EXEMPLO.com:443/a", "", "https://exemplo.com/a"},
		{"http://exemplo.com:80/", "", "http://exemplo.com/"},
		{"http://exemplo.com:8080/a/b?x=1#h", "", "http://exemplo.com:8080/a/b?x=1#h"},
		{"https://ana:senha@exemplo.com/", "", "https://ana:senha@exemplo.com/"},
		{"https://exemplo.com/a/./b/../c", "", "https://exemplo.com/a/c"},
		{"https://exemplo.com/a/b/..", "", "https://exemplo.com/a/"},
		{"https://exemplo.com/%2e%2E/x", "", "https://exemplo.com/x"},
		{"https://exemplo.com/a b?c d#e f", "", "https://exemplo.com/a%20b?c%20d#e%20f"},
		{"https://exemplo.com/ação?q=é", "", "https://exemplo.com/a%C3%A7%C3%A3o?q=%C3%A9"},
		{"https://exemplo.com/100%/x", "", "https://exemplo.com/100%/x"},
		{"https://exemplo.com/{{id}}?a={{b}}", "", "https://exemplo.com/%7B%7Bid%7D%7D?a={{b}}"},
		{"https://{{host}}/x", "", "https://{{host}}/x"},
		{`https:\\exemplo.com\a\b`, "", "https://exemplo.com/a/b"},
		{"https:exemplo.com", "", "https://exemplo.com/"},
		{"  https://exemplo.com/a\n\tb  ", "", "https://exemplo.com/ab"},
		{"https://exemplo.com?x='1'", "", "https://exemplo.com/?x=%271%27"},
		{"https://[::1]:8443/x", "", "https://[::1]:8443/x"},
		{"http://exemplo.com:00080/", "", "http://exemplo.com/"},
		{"ws://exemplo.com/soquete", "", "ws://exemplo.com/soquete"},
		{"file:///etc/hosts", "", "file:///etc/hosts"},
		{"file:/etc/hosts", "", "file:///etc/hosts"},
		{"mailto:ana@exemplo.com", "", "mailto:ana@exemplo.com"},
		{"data:text/plain,oi mundo", "", "data:text/plain,oi mundo"},
		{"urn:isbn:0451450523", "", "urn:isbn:0451450523"},
		{"foo://bar/baz?q#f", "", "foo://bar/baz?q#f"},
		{"foo:/sem/host", "", "foo:/sem/host"},
		// Relativas.
		{"../c?d=1", "https://x.com/a/b", "https://x.com/c?d=1"},
		{"c", "https://x.com/a/b", "https://x.com/a/c"},
		{"/raiz", "https://x.com/a/b?q#h", "https://x.com/raiz"},
		{"?nova=1", "https://x.com/a/b?q#h", "https://x.com/a/b?nova=1"},
		{"#topo", "https://x.com/a/b?q", "https://x.com/a/b?q#topo"},
		{"", "https://x.com/a/b?q#h", "https://x.com/a/b?q"},
		{"//outro.com/z", "https://x.com/a", "https://outro.com/z"},
		{"https://absoluta.com/", "https://x.com/a", "https://absoluta.com/"},
		{"#f", "mailto:ana@exemplo.com", "mailto:ana@exemplo.com#f"},
		// Inválidas.
		{"não é url", "", ""},
		{"/relativa/sem/base", "", ""},
		{"https://", "", ""},
		{"https://exemplo.com:99999/", "", ""},
		{"https://exemplo.com:porta/", "", ""},
		{"https://exem plo.com/", "", ""},
		{"https://[::1/", "", ""},
		{"x", "mailto:ana@exemplo.com", ""},
		{"x", "também não é url", ""},
	}
	for _, c := range cases {
		var base *urlParts
		if c.base != "" {
			b, err := parseURL(c.base, nil)
			if err != nil {
				if c.href != "" {
					t.Errorf("%q com base %q: a base não analisou: %v", c.input, c.base, err)
				}
				continue
			}
			base = b
		}
		u, err := parseURL(c.input, base)
		got := ""
		if err == nil {
			got = u.href()
		}
		if got != c.href {
			t.Errorf("%q (base %q):\n got: %q\nwant: %q", c.input, c.base, got, c.href)
		}
	}
}

// Analisar o próprio href tem que dar o mesmo href: é o que garante que os
// setters, que reanalisam a URL atual, não a degradam a cada chamada.
func TestParseURLIsIdempotent(t *testing.T) {
	for _, input := range []string{
		"https://ana:s%40nha@exemplo.com:8443/a%20b/c?x=1&y=é#frag mento",
		"foo://bar/baz?q#f", "file:///a/b", "mailto:ana@exemplo.com?subject=oi", "https://exemplo.com/100%/x",
	} {
		u, err := parseURL(input, nil)
		if err != nil {
			t.Fatalf("%q: %v", input, err)
		}
		again, err := parseURL(u.href(), nil)
		if err != nil || again.href() != u.href() {
			t.Errorf("%q: href %q reanalisado deu %q (%v)", input, u.href(), again.href(), err)
		}
	}
}

func TestURLSetters(t *testing.T) {
	cases := []struct{ initial, part, value, href string }{
		{"https://exemplo.com/a?b#c", "protocol", "http", "http://exemplo.com/a?b#c"},
		{"https://exemplo.com/a", "protocol", "mailto", "https://exemplo.com/a"}, // especial não vira não especial
		{"https://exemplo.com:443/a", "protocol", "http:", "http://exemplo.com/a"},
		{"https://exemplo.com/", "username", "an a", "https://an%20a@exemplo.com/"},
		{"https://ana@exemplo.com/", "password", "s:@", "https://ana:s%3A%40@exemplo.com/"},
		{"https://exemplo.com:8080/a", "host", "outro.com", "https://outro.com:8080/a"},
		{"https://exemplo.com:8080/a", "host", "outro.com:9090", "https://outro.com:9090/a"},
		{"https://exemplo.com:8080/a", "hostname", "outro.com:9090", "https://exemplo.com:8080/a"},
		{"https://exemplo.com:8080/a", "hostname", "OUTRO.com", "https://outro.com:8080/a"},
		{"https://exemplo.com/a", "host", "", "https://exemplo.com/a"},
		{"https://exemplo.com/a", "port", "8443", "https://exemplo.com:8443/a"},
		{"https://exemplo.com:8443/a", "port", "", "https://exemplo.com/a"},
		{"https://exemplo.com:8443/a", "port", "443", "https://exemplo.com/a"},
		{"https://exemplo.com/a", "port", "99999", "https://exemplo.com/a"},
		{"https://exemplo.com/a", "port", "81abc", "https://exemplo.com:81/a"},
		{"https://exemplo.com/a?b", "pathname", "/x y/z?w#v", "https://exemplo.com/x%20y/z%3Fw%23v?b"},
		{"https://exemplo.com/a", "pathname", "sem-barra", "https://exemplo.com/sem-barra"},
		{"https://exemplo.com/a", "search", "?x=1&y=2", "https://exemplo.com/a?x=1&y=2"},
		{"https://exemplo.com/a?x=1", "search", "", "https://exemplo.com/a"},
		{"https://exemplo.com/a", "search", "a#b", "https://exemplo.com/a?a%23b"},
		{"https://exemplo.com/a", "hash", "topo", "https://exemplo.com/a#topo"},
		{"https://exemplo.com/a#x", "hash", "", "https://exemplo.com/a"},
		{"mailto:ana@exemplo.com", "pathname", "/x", "mailto:ana@exemplo.com"}, // caminho opaco não muda
		{"mailto:ana@exemplo.com", "host", "x.com", "mailto:ana@exemplo.com"},
	}
	for _, c := range cases {
		u, err := parseURL(c.initial, nil)
		if err != nil {
			t.Fatalf("%q: %v", c.initial, err)
		}
		u.set(c.part, c.value)
		if got := u.href(); got != c.href {
			t.Errorf("%q.%s = %q:\n got: %q\nwant: %q", c.initial, c.part, c.value, got, c.href)
		}
	}
}

func TestURLOrigin(t *testing.T) {
	for input, want := range map[string]string{
		"https://exemplo.com:8443/x": "https://exemplo.com:8443",
		"http://exemplo.com:80/x":    "http://exemplo.com",
		"file:///etc/hosts":          "null",
		"mailto:ana@exemplo.com":     "null",
	} {
		u, err := parseURL(input, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := u.origin(); got != want {
			t.Errorf("%q: origem %q, esperava %q", input, got, want)
		}
	}
}

// FuzzParseURL: qualquer texto como URL e como base nunca dá pânico, e o
// que é aceito continua sendo aceito quando reanalisado.
func FuzzParseURL(f *testing.F) {
	for _, s := range []string{"https://exemplo.com/a?b#c", "//x", "a:b", "http://[::1]:80", "%", "http://a/%zz", "foo:/..//x", "\\\\x", ""} {
		f.Add(s, "https://base.com/p/q")
		f.Add(s, "")
	}
	f.Fuzz(func(t *testing.T, input, base string) {
		var b *urlParts
		if base != "" {
			b, _ = parseURL(base, nil)
		}
		u, err := parseURL(input, b)
		if err != nil {
			return
		}
		href := u.href()
		again, err := parseURL(href, nil)
		if err != nil {
			t.Fatalf("%q (base %q) deu %q, que não analisa de novo: %v", input, base, href, err)
		}
		for _, part := range []string{"protocol", "username", "password", "host", "hostname", "port", "pathname", "search", "hash"} {
			again.set(part, input)
		}
	})
}
