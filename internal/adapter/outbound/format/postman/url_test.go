package postman

import (
	"reflect"
	"testing"
)

func TestSplitURL(t *testing.T) {
	cases := []struct {
		raw  string
		want urlParts
		text string // a recomposição com a query; vazio = igual a raw
	}{
		{raw: "{{baseUrl}}/users/:id", want: urlParts{Host: []string{"{{baseUrl}}"}, Path: []string{"users", ":id"}}},
		{
			raw: "https://api.x.com:8443/v1/a?x=1&flag&vazio=#h",
			want: urlParts{Protocol: "https", Host: []string{"api", "x", "com"}, Port: "8443", Path: []string{"v1", "a"},
				Query: []queryPair{{key: "x", value: "1"}, {key: "flag", null: true}, {key: "vazio"}}, HasQuery: true,
				Hash: "h"},
		},
		{raw: "localhost:3000/x", want: urlParts{Host: []string{"localhost"}, Port: "3000", Path: []string{"x"}}},
		{raw: "https://{{sub}}.api.com/", want: urlParts{Protocol: "https", Host: []string{"{{sub}}", "api", "com"}, Path: []string{""}}},
		// O ponto, a barra e o ? dentro de {{...}} não separam nada.
		{raw: "{{a.b/c?d}}/x?q={{e&f}}", want: urlParts{Host: []string{"{{a.b/c?d}}"}, Path: []string{"x"},
			Query: []queryPair{{key: "q", value: "{{e&f}}"}}, HasQuery: true}},
		{raw: "http://user:pa:ss@h/x", want: urlParts{Protocol: "http", User: "user", Password: "pa:ss", HasAuth: true,
			Host: []string{"h"}, Path: []string{"x"}}},
		{raw: "http://[::1]:8080/x", want: urlParts{Protocol: "http", Host: []string{"[::1]"}, Port: "8080", Path: []string{"x"}}},
		{raw: "http://[::1]/x", want: urlParts{Protocol: "http", Host: []string{"[::1]"}, Path: []string{"x"}}},
		{raw: "http://h/a//b/", want: urlParts{Protocol: "http", Host: []string{"h"}, Path: []string{"a", "", "b", ""}}},
		{raw: "  http://h", want: urlParts{Protocol: "http", Host: []string{"h"}}, text: "http://h"},
		{raw: `http:\\h\x`, want: urlParts{Protocol: "http", Host: []string{"h"}, Path: []string{"x"}}, text: "http://h/x"},
		{raw: "", want: urlParts{}},
		// Sem protocolo, a barra inicial é caminho sem host; com protocolo, as
		// barras a mais somem, como no SDK.
		{raw: "/users/:id", want: urlParts{Path: []string{"users", ":id"}}},
		{raw: "http:///x", want: urlParts{Protocol: "http", Host: []string{"x"}}, text: "http://x"},
		// Fragmento vazio não se escreve: o raw tem de bater com hash "".
		{raw: "http://h/x#", want: urlParts{Protocol: "http", Host: []string{"h"}, Path: []string{"x"}}, text: "http://h/x"},
	}
	for _, c := range cases {
		t.Run(c.raw, func(t *testing.T) {
			got := splitURL(c.raw)
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("splitURL(%q)\n got  %+v\n quer %+v", c.raw, got, c.want)
			}
			// Invariante: recompor as partes devolve o texto.
			want := c.text
			if want == "" {
				want = c.raw
			}
			if s := got.String(got.Query); s != want {
				t.Errorf("recomposição = %q, quer %q", s, want)
			}
		})
	}
}

func TestCutQuery(t *testing.T) {
	cases := []struct{ raw, base, query string }{
		{"http://h/x?a=1#f", "http://h/x#f", "a=1"},
		{"http://h/x#f?nao", "http://h/x#f?nao", ""},
		{"{{u?x}}/a?b", "{{u?x}}/a", "b"},
		{"http://h/x", "http://h/x", ""},
	}
	for _, c := range cases {
		base, pairs := cutQuery(c.raw)
		if base != c.base || joinQuery(pairs) != c.query {
			t.Errorf("cutQuery(%q) = %q, %q; quer %q, %q", c.raw, base, joinQuery(pairs), c.base, c.query)
		}
	}
}

// TestPathVariable confere a regra de variáveis de caminho do SDK do Postman.
func TestPathVariable(t *testing.T) {
	cases := []struct {
		segment, name, suffix string
		ok                    bool
	}{
		{":id", "id", "", true},
		{":id.json", "id", ".json", true},
		{":", "", "", false},
		{"a:id", "", "", false},
		{":id-name", "id-name", "", true},
		{":v1.2.x", "v1", ".2.x", true},
		{"id", "", "", false},
	}
	for _, c := range cases {
		name, suffix, ok := PathVariable(c.segment)
		if name != c.name || suffix != c.suffix || ok != c.ok {
			t.Errorf("PathVariable(%q) = %q, %q, %v", c.segment, name, suffix, ok)
		}
	}
}

// TestPathVariableNames: só o caminho conta — a porta e a query não — e o
// nome com prefixo comum não se confunde (o defeito do ReplaceAll antigo).
func TestPathVariableNames(t *testing.T) {
	got := PathVariableNames("http://localhost:8080/users/:user/orders/:userId/:user/a:x?q=:z#:h")
	if !reflect.DeepEqual(got, []string{"user", "userId"}) {
		t.Errorf("nomes = %v", got)
	}
}
