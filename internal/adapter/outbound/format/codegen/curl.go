package codegen

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// generateCurl gera o comando cURL com opções longas: usa `--form-string` (evita
// que valores iniciados por `@`/`<` leiam arquivos locais), explicita o método
// quando há corpo, usa `--head` para HEAD sem corpo, codifica nomes urlencoded
// e escreve header vazio como `Nome;` (para não suprimi-lo com `Nome:`).
func generateCurl(p *preparedRequest) (string, error) {
	c := newCommand(p.shell, "curl")

	switch {
	case p.method == "HEAD" && !p.hasBody():
		c.raw("--head")
	case p.method == "GET" && !p.hasBody():
	case p.method == "POST" && p.hasBody():
		// Corpo já implica POST.
	default:
		c.raw("--request")
		c.argIfNeeded(p.method)
	}
	// Sem --globoff, colchetes e chaves na URL são sequências para o curl
	// (`[1-10]` vira dez requisições).
	if strings.ContainsAny(p.url, "[]{}") {
		c.raw("--globoff")
	}
	if strings.HasPrefix(p.url, "-") {
		c.raw("--url")
	}
	c.arg(p.url)

	if p.opts.FollowRedirects {
		c.line("--location")
	}
	if p.opts.SkipTLSVerify {
		c.line("--insecure")
	}
	switch p.opts.HTTPVersion {
	case HTTPVersion11:
		c.line("--http1.1")
	case HTTPVersion2:
		// Sem TLS não há negociação: o Resqui fala HTTP/2 direto (h2c com
		// conhecimento prévio), e no curl isso tem nome próprio.
		if strings.HasPrefix(strings.ToLower(p.url), "http://") {
			c.line("--http2-prior-knowledge")
		} else {
			c.line("--http2")
		}
	case HTTPVersion3:
		// --http3 cai para outra versão quando o QUIC não conecta; o Resqui,
		// com a versão fixada, não cai.
		c.line("--http3-only")
	}
	if p.opts.TimeoutSeconds > 0 {
		c.line("--max-time")
		c.raw(strconv.Itoa(p.opts.TimeoutSeconds))
	}

	headers := p.withContentType()
	if p.body.Kind == BodyURLEncoded {
		headers = p.withoutDefaultContentType()
	}
	for _, h := range headers {
		if h.Value == "" {
			c.line("--header", h.Name+";")
		} else {
			c.line("--header", h.Name+": "+h.Value)
		}
	}
	// Com dados, o curl põe por conta própria um Content-Type de formulário.
	// Se o Resqui não mandaria tipo nenhum, o comando também não deve mandar.
	if p.contentType == "" && (p.body.Kind == BodyRaw || p.body.Kind == BodyBinary) {
		c.line("--header", "Content-Type:")
	}

	if err := curlBody(c, p); err != nil {
		return "", err
	}
	return c.String()
}

func curlBody(c *commandBuilder, p *preparedRequest) error {
	switch p.body.Kind {
	case BodyRaw, BodyGraphQL:
		// --data-raw e não --data: um corpo começando com @ seria lido como
		// nome de arquivo.
		c.line("--data-raw", p.body.Raw)

	case BodyURLEncoded:
		for _, f := range p.body.Fields {
			if f.Name == "" {
				// `=valor` no --data-urlencode manda só o valor, sem o `=`;
				// o Resqui manda `=valor`. Já codificado, vai como está.
				c.line("--data-raw", "="+url.QueryEscape(f.Value))
				continue
			}
			c.line("--data-urlencode", url.QueryEscape(f.Name)+"="+f.Value)
		}

	case BodyMultipart:
		for _, f := range p.body.Fields {
			if strings.Contains(f.Name, "=") {
				return i18n.Errorf("%w: o nome do campo %q tem `=`, que o curl lê como o fim do nome",
					ErrUnsupported, truncate(f.Name, 40))
			}
			if !f.IsFile && f.ContentType == "" {
				// O valor vai literal: nem @, nem <, nem ;type= são lidos.
				c.line("--form-string", f.Name+"="+f.Value)
				continue
			}
			part, err := curlPart(f)
			if err != nil {
				return err
			}
			c.line("--form", f.Name+"="+part)
		}

	case BodyBinary:
		c.line("--data-binary", "@"+avoidStdin(p.body.BinaryPath))
	}
	return nil
}

// curlPart escreve o que vem depois do `=` de um `--form`: o arquivo (ou o
// texto, entre aspas, quando ele tem tipo próprio) e os parâmetros.
func curlPart(f Field) (string, error) {
	var b strings.Builder
	if f.IsFile {
		b.WriteString("@" + formWord(avoidStdin(f.FilePath)))
		if f.FileName != baseName(f.FilePath) {
			b.WriteString(";filename=" + formWord(f.FileName))
		}
	} else {
		// Entre aspas o valor não é lido como arquivo, mesmo começando com @.
		b.WriteString(quoteFormValue(f.Value))
	}
	if f.ContentType != "" {
		// O curl lê o tipo como `principal/secundário` até o primeiro `;` ou
		// `,`, sem aspas: um tipo com parâmetros não tem como ir.
		major, minor, ok := strings.Cut(f.ContentType, "/")
		if !ok || major == "" || minor == "" || strings.ContainsAny(f.ContentType, " ;,\"\\") {
			return "", i18n.Errorf("%w: o tipo do campo %q tem parâmetros ou espaços, que o --form do curl não aceita",
				ErrUnsupported, truncate(f.Name, 40))
		}
		b.WriteString(";type=" + f.ContentType)
	}
	return b.String(), nil
}

// avoidStdin protege o arquivo chamado `-`: depois de um `@`, o curl o
// lê como a entrada padrão, e o comando ficaria parado esperando o teclado.
func avoidStdin(path string) string {
	if path == "-" {
		return "./-"
	}
	return path
}

// formWord devolve um caminho ou nome de arquivo como o --form do curl o
// lê: cru quando não tem separador, entre aspas quando tem.
func formWord(s string) string {
	if s != "" && !strings.ContainsAny(s, ";,\"\\ \t") {
		return s
	}
	return quoteFormValue(s)
}

// quoteFormValue cita para o --form do curl, que entende aspas duplas com
// `\"` e `\\` dentro.
func quoteFormValue(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}
