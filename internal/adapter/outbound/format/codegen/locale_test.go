package codegen

import (
	"errors"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/i18n"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

// A recusa de um alvo continua sendo ErrUnsupported, com o mesmo Error(), e
// o motivo sai no idioma pedido por i18n.Localize.
func TestTargetUnsupportedLocalized(t *testing.T) {
	req := Request{Method: "GET", URL: "https://example.com", Body: Body{Kind: BodyRaw, Raw: "x"}}
	_, err := Generate("java-okhttp", req, Options{})
	if !errors.Is(err, ErrUnsupported) {
		t.Fatalf("err = %v", err)
	}
	want := map[i18n.Locale]string{
		i18n.PtBR: "gerar código: o alvo não consegue escrever esta requisição: o OkHttp não envia corpo em GET",
		i18n.En:   "generate code: the target cannot write this request: OkHttp does not send a body with GET",
		i18n.Es:   "generar código: el destino no puede escribir esta solicitud: OkHttp no envía cuerpo con GET",
	}
	if err.Error() != want[i18n.PtBR] {
		t.Errorf("Error() mudou: %q", err)
	}
	for l, w := range want {
		if got := i18n.Localize(err, l); got != w {
			t.Errorf("%s: %q", l, got)
		}
	}
}

// Os erros de entrada também: alvo desconhecido e URL em branco.
func TestInputErrorsLocalized(t *testing.T) {
	_, err := Generate("cobol", Request{URL: "https://example.com"}, Options{})
	if !errors.Is(err, ErrUnknownTarget) {
		t.Fatalf("err = %v", err)
	}
	if got := i18n.Localize(err, i18n.Es); got != `generar código: destino desconocido: "cobol"` {
		t.Errorf("es: %q", got)
	}
	_, err = Generate("curl", Request{URL: " "}, Options{})
	want := map[i18n.Locale]string{
		i18n.PtBR: "gerar código: a URL está em branco",
		i18n.En:   "generate code: the URL is blank",
		i18n.Es:   "generar código: la URL está en blanco",
	}
	for l, w := range want {
		if got := i18n.Localize(err, l); got != w {
			t.Errorf("%s: %q", l, got)
		}
	}
}

// O código gerado é o mesmo em todo idioma; só o que ele diz à pessoa — os
// comentários e o marcador do arquivo que não veio — sai em Options.Locale. O
// zero é pt-BR, o texto de sempre.
func TestCodeCommentsLocalized(t *testing.T) {
	cases := []struct {
		target string
		req    Request
		opts   Options
		want   map[i18n.Locale]string
	}{
		{"java-okhttp", Request{URL: "https://example.com"}, Options{SkipTLSVerify: true}, map[i18n.Locale]string{
			"":        "// O OkHttp não tem atalho para desligar a verificação do certificado:\n// é preciso um sslSocketFactory e um hostnameVerifier próprios no builder.",
			i18n.PtBR: "// O OkHttp não tem atalho para desligar a verificação do certificado:\n// é preciso um sslSocketFactory e um hostnameVerifier próprios no builder.",
			i18n.En:   "// OkHttp has no shortcut to turn off certificate verification:\n// you need your own sslSocketFactory and hostnameVerifier in the builder.",
			i18n.Es:   "// OkHttp no tiene un atajo para desactivar la verificación del certificado:\n// hace falta un sslSocketFactory y un hostnameVerifier propios en el builder.",
		}},
		{"python-requests", Request{URL: "https://example.com"}, Options{HTTPVersion: HTTPVersion2}, map[i18n.Locale]string{
			i18n.PtBR: "# O Requests só fala HTTP/1.1.",
			i18n.En:   "# Requests only speaks HTTP/1.1.",
			i18n.Es:   "# Requests solo habla HTTP/1.1.",
		}},
		{"python-requests", Request{URL: "https://example.com"}, Options{HTTPVersion: HTTPVersion3}, map[i18n.Locale]string{
			i18n.PtBR: "# O Requests só fala HTTP/1.1.",
			i18n.En:   "# Requests only speaks HTTP/1.1.",
			i18n.Es:   "# Requests solo habla HTTP/1.1.",
		}},
		{"java-okhttp", Request{URL: "https://example.com"}, Options{HTTPVersion: HTTPVersion3}, map[i18n.Locale]string{
			i18n.PtBR: "// O OkHttp não fala HTTP/3: este código negocia HTTP/2 ou HTTP/1.1.",
			i18n.En:   "// OkHttp does not speak HTTP/3: this code negotiates HTTP/2 or HTTP/1.1.",
			i18n.Es:   "// OkHttp no habla HTTP/3: este código negocia HTTP/2 o HTTP/1.1.",
		}},
		{"javascript-fetch", Request{URL: "https://example.com"}, Options{HTTPVersion: HTTPVersion3}, map[i18n.Locale]string{
			i18n.PtBR: "// O fetch não fixa a versão do HTTP: quem escolhe é o navegador.",
			i18n.En:   "// fetch cannot pin the HTTP version: the browser chooses it.",
			i18n.Es:   "// fetch no puede fijar la versión de HTTP: la elige el navegador.",
		}},
		{"nodejs-axios", Request{URL: "https://example.com"}, Options{HTTPVersion: HTTPVersion3}, map[i18n.Locale]string{
			i18n.PtBR: "// O Axios não fala HTTP/3: a requisição vai em HTTP/1.1.",
			i18n.En:   "// Axios does not speak HTTP/3: the request goes over HTTP/1.1.",
			i18n.Es:   "// Axios no habla HTTP/3: la solicitud va en HTTP/1.1.",
		}},
		{"php-curl", Request{URL: "https://example.com"}, Options{HTTPVersion: HTTPVersion3}, map[i18n.Locale]string{
			i18n.PtBR: "// O HTTP/3 pede o PHP 8.4 ou mais novo e uma libcurl compilada com ele.",
			i18n.En:   "// HTTP/3 needs PHP 8.4 or later and a libcurl built with it.",
			i18n.Es:   "// HTTP/3 requiere PHP 8.4 o posterior y una libcurl compilada con él.",
		}},
		{"go", Request{URL: "https://example.com"}, Options{HTTPVersion: HTTPVersion3}, map[i18n.Locale]string{
			i18n.PtBR: "// O HTTP/3 não está na biblioteca padrão: go get github.com/quic-go/quic-go/http3",
			i18n.En:   "// HTTP/3 is not in the standard library: go get github.com/quic-go/quic-go/http3",
			i18n.Es:   "// HTTP/3 no está en la biblioteca estándar: go get github.com/quic-go/quic-go/http3",
		}},
		{"csharp-httpclient", Request{URL: "https://example.com"}, Options{HTTPVersion: HTTPVersion3}, map[i18n.Locale]string{
			i18n.PtBR: "// O HTTP/3 pede o .NET 7 ou mais novo e, no Linux, o pacote libmsquic.",
			i18n.En:   "// HTTP/3 needs .NET 7 or later and, on Linux, the libmsquic package.",
			i18n.Es:   "// HTTP/3 requiere .NET 7 o posterior y, en Linux, el paquete libmsquic.",
		}},
		{"csharp-httpclient", Request{Method: "GET", URL: "https://example.com", Headers: []Header{{Name: "Content-Type", Value: "text/plain"}}}, Options{}, map[i18n.Locale]string{
			i18n.PtBR: "// O HttpClient só manda Content-Type junto de um corpo.",
			i18n.En:   "// HttpClient only sends Content-Type together with a body.",
			i18n.Es:   "// HttpClient solo envía Content-Type junto con un cuerpo.",
		}},
		{"javascript-fetch", Request{Method: "POST", URL: "https://example.com", Body: Body{Kind: BodyBinary}}, Options{}, map[i18n.Locale]string{
			i18n.PtBR: "// O arquivo vem de um <input type=\"file\">: troque fileInput pelo seu.\nconst file = fileInput.files[0]; // arquivo",
			i18n.En:   "// The file comes from an <input type=\"file\">: replace fileInput with yours.\nconst file = fileInput.files[0]; // file",
			i18n.Es:   "// El archivo viene de un <input type=\"file\">: reemplaza fileInput por el tuyo.\nconst file = fileInput.files[0]; // archivo",
		}},
		{"http", Request{Method: "POST", URL: "https://example.com", Body: Body{Kind: BodyBinary}}, Options{}, map[i18n.Locale]string{
			i18n.PtBR: "<conteúdo do arquivo arquivo>",
			i18n.En:   "<contents of file file>",
			i18n.Es:   "<contenido del archivo archivo>",
		}},
	}
	for _, c := range cases {
		var base string
		for l, snippet := range c.want {
			opts := c.opts
			opts.Locale = l
			code, err := Generate(c.target, c.req, opts)
			if err != nil {
				t.Fatalf("%s em %q: %v", c.target, l, err)
			}
			if !strings.Contains(code, snippet) {
				t.Errorf("%s em %q: falta %q em\n%s", c.target, l, snippet, code)
			}
			// Tirado o que é texto, o código é o mesmo em todo idioma.
			stripped := code
			for _, other := range c.want {
				stripped = strings.ReplaceAll(stripped, other, "<texto>")
			}
			if base == "" {
				base = stripped
			} else if stripped != base {
				t.Errorf("%s em %q: o código mudou com o idioma:\n%s\n---\n%s", c.target, l, stripped, base)
			}
		}
	}
}
