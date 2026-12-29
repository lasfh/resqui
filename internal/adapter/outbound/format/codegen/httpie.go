package codegen

import (
	"strconv"
	"strings"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// generateHTTPie escreve o comando do HTTPie 3.
//
// O HTTPie tem uma sintaxe própria para os itens da requisição — `Nome:valor`
// é header, `nome=valor` é campo, `nome@caminho` é arquivo, `:=` é JSON — e
// um valor com um desses separadores mudaria de sentido. Todo separador
// dentro de nome ou valor vai escapado com `\`, que é o escape do próprio
// HTTPie (antes do escape do shell, que vem por cima); ver httpieItem.
func generateHTTPie(p *preparedRequest) (string, error) {
	// O HTTPie só reconhece como método uma palavra de letras; qualquer outra
	// coisa ele toma pela URL, e a URL pelo primeiro item.
	if strings.ContainsFunc(p.method, func(r rune) bool { return (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') }) {
		return "", i18n.Errorf("%w: o HTTPie só aceita método feito de letras", ErrUnsupported)
	}
	if strings.HasPrefix(p.url, "-") {
		return "", i18n.Errorf("%w: o HTTPie leria a URL começando com - como uma opção", ErrUnsupported)
	}
	c := newCommand(p.shell, "http")

	if p.opts.FollowRedirects {
		c.raw("--follow")
	}
	if p.opts.SkipTLSVerify {
		c.raw("--verify=no")
	}
	if p.opts.TimeoutSeconds > 0 {
		c.raw("--timeout=" + strconv.Itoa(p.opts.TimeoutSeconds))
	}

	headers := p.withContentType()
	switch p.body.Kind {
	case BodyRaw, BodyGraphQL:
		// Numa palavra só, com o `=`: separado, um corpo começando com `-`
		// seria lido pelo argparse como outra opção.
		c.arg("--raw=" + p.body.Raw)
	case BodyURLEncoded:
		c.raw("--form")
	case BodyMultipart:
		headers = p.withoutContentType()
		c.raw("--multipart")
		for _, f := range p.body.Fields {
			if f.IsFile && f.FileName != baseName(f.FilePath) {
				return "", i18n.Errorf("%w: o HTTPie envia o arquivo com o nome que ele tem no disco, e o campo %q pede outro",
					ErrUnsupported, truncate(f.Name, 40))
			}
			if !f.IsFile && f.ContentType != "" {
				return "", i18n.Errorf("%w: o HTTPie não dá tipo a um campo de texto (%q)", ErrUnsupported, truncate(f.Name, 40))
			}
		}
	}

	c.argIfNeeded(p.method)
	c.arg(p.url)

	// Cada item é montado inteiro antes de ser citado: o escape do HTTPie
	// precisa ver onde o nome termina e o valor começa.
	addItem := func(parts ...string) {
		text, err := httpieItem(parts...)
		if err != nil {
			if c.err == nil {
				c.err = err
			}
			return
		}
		c.line(c.quoted(text))
	}
	for _, h := range headers {
		if h.Value == "" {
			// `Nome:` tira o header; `Nome;` manda vazio — como no curl.
			addItem(h.Name, ";")
			continue
		}
		addItem(h.Name, ":", h.Value)
	}
	// Sem tipo, o HTTPie mandaria o corpo cru como JSON.
	if p.contentType == "" && (p.body.Kind == BodyRaw || p.body.Kind == BodyBinary) {
		c.line(c.quoted("Content-Type:"))
	}

	switch p.body.Kind {
	case BodyURLEncoded:
		for _, f := range p.body.Fields {
			addItem(f.Name, "=", f.Value)
		}
	case BodyMultipart:
		for _, f := range p.body.Fields {
			if !f.IsFile {
				addItem(f.Name, "=", f.Value)
				continue
			}
			// O HTTPie separa o tipo do caminho pelo texto `;type=`, depois
			// de tirar os escapes: um caminho com esse texto não tem como ir.
			if strings.Contains(f.FilePath, ";type=") {
				return "", i18n.Errorf("%w: o caminho do arquivo do campo %q tem `;type=`, que o HTTPie lê como o tipo",
					ErrUnsupported, truncate(f.Name, 40))
			}
			if f.ContentType != "" {
				addItem(f.Name, "@", f.FilePath, ";type=", f.ContentType)
			} else {
				addItem(f.Name, "@", f.FilePath)
			}
		}
	case BodyBinary:
		// `@caminho` sozinho é o arquivo inteiro como corpo.
		addItem("", "@", p.body.BinaryPath)
	}
	return c.String()
}

// httpieSeparators são os caracteres que formam os separadores dos itens do
// HTTPie (`:`, `;`, `=`, `@` e as combinações `==`, `:=`, `=@`, `:=@`...).
const httpieSeparators = ":;=@"

// httpieItem monta um item a partir de pedaços que se alternam: texto (nome,
// valor, caminho), separador, texto, separador... O texto é escapado; o
// separador vai como está.
//
// O escape do HTTPie é só a barra antes de um caractere de separador; uma
// barra antes de qualquer outro caractere fica, ela e o caractere, e `\\` não
// é escape de nada (é o que o tokenize de httpie/cli/argtypes.py faz). Por
// isso a barra do texto vai crua, e não há como escrever uma barra seguida de
// um separador: ela se juntaria ao escape. Esse caso, e a barra no fim de um
// texto que um separador segue, são recusados em vez de mandar outra coisa.
func httpieItem(parts ...string) (string, error) {
	var b strings.Builder
	for i, part := range parts {
		if i%2 == 1 {
			b.WriteString(part)
			continue
		}
		for j := range len(part) {
			c := part[j]
			if c == '\\' {
				next := byte(0)
				if j+1 < len(part) {
					next = part[j+1]
				} else if i+1 < len(parts) {
					next = parts[i+1][0]
				}
				if next != 0 && strings.IndexByte(httpieSeparators, next) >= 0 {
					return "", i18n.Errorf("%w: o HTTPie não tem como escrever uma barra invertida seguida de %q",
						ErrUnsupported, string(next))
				}
			}
			if strings.IndexByte(httpieSeparators, c) >= 0 {
				b.WriteByte('\\')
			}
			b.WriteByte(c)
		}
	}
	return b.String(), nil
}
