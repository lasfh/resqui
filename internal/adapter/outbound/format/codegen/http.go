package codegen

import (
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/url"
	"strconv"
	"strings"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// defaultBoundary é o boundary do multipart quando a requisição não traz um.
// Fixo, para que gerar duas vezes dê o mesmo texto.
const defaultBoundary = "----ResquiFormBoundary7MA4YWxkTrZu0gW"

// generateHTTP escreve a mensagem HTTP/1.1 como ela sairia na rede, com CRLF no
// fim de cada linha, para que o texto possa ser mandado como está (por um
// `nc`, por exemplo) e lido por qualquer analisador estrito.
//
// O que não dá para escrever é o conteúdo de um arquivo, que não está aqui:
// no lugar dele vai um marcador, e a mensagem sai sem Content-Length — com um
// tamanho inventado ela pareceria pronta para enviar, e não está.
func generateHTTP(p *preparedRequest) (string, error) {
	u, err := url.Parse(p.url)
	if err == nil && u.Host == "" && !strings.Contains(p.url, "://") {
		// A URL sem esquema é aceita pelo Resqui (que supõe http://).
		u, err = url.Parse("http://" + p.url)
	}
	if err != nil || u.Host == "" {
		return "", i18n.New("gerar código: a URL não tem um endereço de servidor que a mensagem HTTP possa citar")
	}

	body, knownLength, multipartCT := httpBody(p)

	var b strings.Builder
	b.WriteString(p.method + " " + requestTarget(u) + " HTTP/1.1\r\n")

	// O Host vem primeiro, como mandam os clientes; se a requisição já traz
	// um, é ele que vale.
	host, hasHost := headerValue(p.headers, "Host")
	if !hasHost {
		host = u.Host
	}
	b.WriteString("Host: " + host + "\r\n")
	for _, h := range p.withContentType() {
		if !strings.EqualFold(h.Name, "Host") {
			b.WriteString(h.Name + ": " + h.Value + "\r\n")
		}
	}
	if multipartCT != "" {
		b.WriteString("Content-Type: " + multipartCT + "\r\n")
	}
	if p.hasBody() && knownLength {
		b.WriteString("Content-Length: " + strconv.Itoa(len(body)) + "\r\n")
	}
	b.WriteString("\r\n")
	b.WriteString(body)
	return b.String(), nil
}

// requestTarget escreve o alvo da linha de requisição (caminho e query). O Go
// guarda a query como foi digitada, e um espaço ou um acento nela iria cru
// para a linha — que o espaço divide em três partes, e que nenhum servidor
// estrito lê. Aqui todo byte que não pode aparecer num alvo vai em %XX, como
// faz o navegador; o que já estava codificado fica como está.
func requestTarget(u *url.URL) string {
	target := u.RequestURI()
	var b strings.Builder
	for i := range len(target) {
		c := target[i]
		if c <= ' ' || c >= 0x7f || strings.IndexByte("\"<>\\^`{|}", c) >= 0 {
			fmt.Fprintf(&b, "%%%02X", c)
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

// httpBody devolve o corpo como vai na rede, se o tamanho dele é conhecido
// (não é quando há arquivo) e, no multipart, o Content-Type com o boundary.
func httpBody(p *preparedRequest) (body string, knownLength bool, multipartCT string) {
	switch p.body.Kind {
	case BodyRaw, BodyGraphQL:
		return p.body.Raw, true, ""
	case BodyURLEncoded:
		return encodeForm(p.body.Fields), true, ""
	case BodyBinary:
		return filePlaceholder(p, p.body.BinaryPath), false, ""
	case BodyMultipart:
		return httpMultipart(p)
	}
	return "", true, ""
}

// encodeForm codifica os campos na ordem em que vieram — url.Values
// ordenaria pelo nome.
func encodeForm(fields []Field) string {
	parts := make([]string, len(fields))
	for i, f := range fields {
		parts[i] = url.QueryEscape(f.Name) + "=" + url.QueryEscape(f.Value)
	}
	return strings.Join(parts, "&")
}

// filePlaceholder é o que a mensagem HTTP crua mostra no lugar do conteúdo
// de um arquivo, que o gerador não tem.
func filePlaceholder(p *preparedRequest, path string) string {
	return p.translate("<conteúdo do arquivo %s>", path)
}

// httpMultipart monta o corpo multipart. O boundary é o do Content-Type que
// veio com a requisição, quando há um válido, e não pode aparecer em nenhum
// valor — se aparecer, ganha um sufixo até não aparecer mais.
func httpMultipart(p *preparedRequest) (string, bool, string) {
	boundary := defaultBoundary
	if _, params, err := mime.ParseMediaType(p.multipartContentType); err == nil && isValidBoundary(params["boundary"]) {
		boundary = params["boundary"]
	}
	for i := 0; boundaryAppears(p.body.Fields, boundary); i++ {
		boundary = defaultBoundary + strconv.Itoa(i)
	}

	var b strings.Builder
	known := true
	for _, f := range p.body.Fields {
		b.WriteString("--" + boundary + "\r\n")
		disposition := `form-data; name="` + escapeParam(f.Name) + `"`
		if f.IsFile {
			disposition += `; filename="` + escapeParam(f.FileName) + `"`
		}
		b.WriteString("Content-Disposition: " + disposition + "\r\n")
		ct := f.ContentType
		if f.IsFile && ct == "" {
			ct = "application/octet-stream" // o que o Resqui manda sem tipo
		}
		if ct != "" {
			b.WriteString("Content-Type: " + ct + "\r\n")
		}
		b.WriteString("\r\n")
		if f.IsFile {
			b.WriteString(filePlaceholder(p, f.FilePath))
			known = false
		} else {
			b.WriteString(f.Value)
		}
		b.WriteString("\r\n")
	}
	b.WriteString("--" + boundary + "--\r\n")
	// FormatMediaType põe o boundary entre aspas quando ele tem espaço ou
	// outro caractere que não pode ir solto num parâmetro.
	return b.String(), known, mime.FormatMediaType("multipart/form-data", map[string]string{"boundary": boundary})
}

// isValidBoundary diz se o boundary que veio no Content-Type respeita a RFC
// 2046 (de 1 a 70 caracteres de um alfabeto restrito, sem espaço no fim). A
// regra é a do mime/multipart do Go, que é quem monta o corpo no Resqui: um
// boundary que ele recusaria não é o que o Resqui mandaria.
func isValidBoundary(boundary string) bool {
	return boundary != "" && multipart.NewWriter(io.Discard).SetBoundary(boundary) == nil
}

func boundaryAppears(fields []Field, boundary string) bool {
	for _, f := range fields {
		if strings.Contains(f.Value, boundary) || strings.Contains(f.Name, boundary) {
			return true
		}
	}
	return false
}

// escapeParam escreve o valor de um parâmetro do Content-Disposition
// como o mime/multipart do Go — que é quem monta o corpo no Resqui.
func escapeParam(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\r", "%0D", "\n", "%0A").Replace(s)
}
