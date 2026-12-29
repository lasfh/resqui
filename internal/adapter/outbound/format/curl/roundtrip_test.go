package curl

import (
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/codegen"
	"github.com/lasfh/resqui/internal/domain/collection"
)

// TestHTTPVersionRoundTrip: o comando que o Resqui gera, importado de volta,
// fixa a mesma versão do HTTP e não rende aviso. O gerador e o importador são
// pacotes que não se conhecem: uma opção que só um dos dois passasse a usar
// mudaria a versão em silêncio.
func TestHTTPVersionRoundTrip(t *testing.T) {
	cases := []struct{ version, url string }{
		{collection.HTTPVersion11, "https://x.test/"},
		{collection.HTTPVersion2, "https://x.test/"},
		{collection.HTTPVersion2, "http://x.test/"}, // sai como --http2-prior-knowledge
		{collection.HTTPVersion3, "https://x.test/"},
	}
	for _, c := range cases {
		t.Run(c.version+" em "+c.url, func(t *testing.T) {
			command, err := codegen.Generate("curl", codegen.Request{URL: c.url}, codegen.Options{HTTPVersion: c.version})
			if err != nil {
				t.Fatal(err)
			}
			req, warns := mustParse(t, command)
			assertNoWarnings(t, warns)
			if req.URL != c.url {
				t.Errorf("URL = %q, quer %q", req.URL, c.url)
			}
			if v := req.Options.HTTPVersion; v == nil || *v != c.version {
				t.Errorf("voltou %+v de\n%s", req.Options, command)
			}
		})
	}
}
