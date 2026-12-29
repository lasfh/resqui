package codegen

import (
	"fmt"
	"go/format"
	"slices"
	"strings"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// generateGo escreve um programa Go completo, só com a biblioteca padrão — menos
// em HTTP/3, que ela não tem: aí o transporte é o da quic-go, a biblioteca que
// o Resqui usa. O texto passa pelo go/format antes de sair: além de deixar o
// código no estilo de sempre, é a garantia de que ele é Go válido — se não
// fosse, o erro apareceria aqui, e não no terminal de quem colou.
func generateGo(p *preparedRequest) (string, error) {
	imports := map[string]bool{"fmt": true, "io": true, "log": true, "net/http": true}
	var c codeBuilder

	c.line("endpoint := %s", goString(p.url))
	c.blank()

	isMultipart := false
	bodyExpr := "nil"
	headers := p.withContentType()
	switch p.body.Kind {
	case BodyRaw, BodyGraphQL:
		imports["strings"] = true
		c.line("payload := strings.NewReader(%s)", goText(p.body.Raw))
		bodyExpr = "payload"

	case BodyURLEncoded:
		imports["strings"], imports["net/url"] = true, true
		headers = p.withContentType() // o http.NewRequest não deduz o tipo
		c.line("form := url.Values{}")
		for _, f := range p.body.Fields {
			c.line("form.Add(%s, %s)", goString(f.Name), goString(f.Value))
		}
		c.line("payload := strings.NewReader(form.Encode())")
		bodyExpr = "payload"

	case BodyMultipart:
		imports["bytes"], imports["mime/multipart"] = true, true
		isMultipart = true
		c.line("payload := &bytes.Buffer{}")
		c.line("writer := multipart.NewWriter(payload)")
		for _, f := range p.body.Fields {
			writeGoPart(&c, f, imports)
		}
		c.line("if err := writer.Close(); err != nil {")
		c.line("log.Fatal(err)")
		c.line("}")
		bodyExpr = "payload"

	case BodyBinary:
		imports["bytes"], imports["os"] = true, true
		c.line("data, err := os.ReadFile(%s)", goString(p.body.BinaryPath))
		c.line("if err != nil {")
		c.line("log.Fatal(err)")
		c.line("}")
		c.line("payload := bytes.NewReader(data)")
		bodyExpr = "payload"
	}
	if p.hasBody() {
		c.blank()
	}

	c.line("req, err := http.NewRequest(%s, endpoint, %s)", goString(p.method), bodyExpr)
	c.line("if err != nil {")
	c.line("log.Fatal(err)")
	c.line("}")
	for _, h := range headers {
		if strings.EqualFold(h.Name, "Host") {
			// O net/http ignora o header Host: o que vale é req.Host.
			c.line("req.Host = %s", goString(h.Value))
			continue
		}
		c.line("req.Header.Add(%s, %s)", goString(h.Name), goString(h.Value))
	}
	if isMultipart {
		c.line("req.Header.Set(\"Content-Type\", writer.FormDataContentType())")
	}
	c.blank()

	writeGoClient(&c, p, imports)

	c.line("res, err := client.Do(req)")
	c.line("if err != nil {")
	c.line("log.Fatal(err)")
	c.line("}")
	c.line("defer res.Body.Close()")
	c.blank()
	c.line("body, err := io.ReadAll(res.Body)")
	c.line("if err != nil {")
	c.line("log.Fatal(err)")
	c.line("}")
	c.line("fmt.Println(string(body))")

	var file codeBuilder
	file.line("package main")
	file.blank()
	file.line("import (")
	names := make([]string, 0, len(imports))
	for name := range imports {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		file.line("%q", name)
	}
	if p.opts.HTTPVersion == HTTPVersion3 {
		// Num grupo à parte, como se separa o que é de fora da biblioteca padrão.
		file.blank()
		file.line("// %s", p.translate("O HTTP/3 não está na biblioteca padrão: go get github.com/quic-go/quic-go/http3"))
		file.line("%q", "github.com/quic-go/quic-go/http3")
	}
	file.line(")")
	file.blank()
	file.line("func main() {")
	file.b.WriteString(c.String())
	file.line("}")

	formatted, err := format.Source([]byte(file.String()))
	if err != nil {
		// Seria defeito deste gerador, e não da requisição: a mensagem não
		// repete o código, que pode ter segredos.
		return "", i18n.Errorf("gerar código: o código Go gerado não é válido: %w", err)
	}
	return string(formatted), nil
}

// writeGoPart escreve um campo do multipart.
func writeGoPart(c *codeBuilder, f Field, imports map[string]bool) {
	switch {
	case !f.IsFile && f.ContentType == "":
		c.line("if err := writer.WriteField(%s, %s); err != nil {", goString(f.Name), goString(f.Value))
		c.line("log.Fatal(err)")
		c.line("}")
		return
	case !f.IsFile:
		imports["mime"], imports["net/textproto"] = true, true
		c.line("{")
		c.line("h := make(textproto.MIMEHeader)")
		c.line("h.Set(\"Content-Disposition\", mime.FormatMediaType(\"form-data\", map[string]string{\"name\": %s}))", goString(f.Name))
		c.line("h.Set(\"Content-Type\", %s)", goString(f.ContentType))
		c.line("part, err := writer.CreatePart(h)")
		c.line("if err != nil {")
		c.line("log.Fatal(err)")
		c.line("}")
		c.line("if _, err := io.WriteString(part, %s); err != nil {", goString(f.Value))
		c.line("log.Fatal(err)")
		c.line("}")
		c.line("}")
		return
	}

	imports["os"] = true
	c.line("{")
	c.line("file, err := os.Open(%s)", goString(f.FilePath))
	c.line("if err != nil {")
	c.line("log.Fatal(err)")
	c.line("}")
	c.line("defer file.Close()")
	if f.ContentType == "" {
		c.line("part, err := writer.CreateFormFile(%s, %s)", goString(f.Name), goString(f.FileName))
	} else {
		imports["net/textproto"] = true
		c.line("h := make(textproto.MIMEHeader)")
		c.line("h.Set(\"Content-Disposition\", multipart.FileContentDisposition(%s, %s))", goString(f.Name), goString(f.FileName))
		c.line("h.Set(\"Content-Type\", %s)", goString(f.ContentType))
		c.line("part, err := writer.CreatePart(h)")
	}
	c.line("if err != nil {")
	c.line("log.Fatal(err)")
	c.line("}")
	c.line("if _, err := io.Copy(part, file); err != nil {")
	c.line("log.Fatal(err)")
	c.line("}")
	c.line("}")
}

// writeGoClient escreve o http.Client com o que difere do padrão do Go,
// que segue redirecionamentos, não tem tempo limite e negocia a versão.
func writeGoClient(c *codeBuilder, p *preparedRequest, imports map[string]bool) {
	var fields []string
	if p.opts.TimeoutSeconds > 0 {
		imports["time"] = true
		fields = append(fields, fmt.Sprintf("Timeout: %d * time.Second,", p.opts.TimeoutSeconds))
	}
	if !p.opts.FollowRedirects {
		fields = append(fields,
			"CheckRedirect: func(req *http.Request, via []*http.Request) error {",
			"return http.ErrUseLastResponse",
			"},")
	}
	needsTransport := p.opts.SkipTLSVerify || p.opts.HTTPVersion != ""
	if needsTransport {
		fields = append(fields, "Transport: transport,")
	}

	switch {
	case p.opts.HTTPVersion == HTTPVersion3:
		if p.opts.SkipTLSVerify {
			imports["crypto/tls"] = true
			c.line("transport := &http3.Transport{")
			c.line("TLSClientConfig: &tls.Config{InsecureSkipVerify: true},")
			c.line("}")
		} else {
			c.line("transport := &http3.Transport{}")
		}
		c.line("defer transport.Close()")
	case needsTransport:
		c.line("transport := http.DefaultTransport.(*http.Transport).Clone()")
		if p.opts.SkipTLSVerify {
			imports["crypto/tls"] = true
			c.line("transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}")
		}
		if p.opts.HTTPVersion != "" {
			c.line("transport.Protocols = new(http.Protocols)")
			switch {
			case p.opts.HTTPVersion == HTTPVersion11:
				c.line("transport.Protocols.SetHTTP1(true)")
			case strings.HasPrefix(strings.ToLower(p.url), "http://"):
				// Sem TLS, HTTP/2 é com conhecimento prévio (h2c).
				c.line("transport.Protocols.SetUnencryptedHTTP2(true)")
			default:
				c.line("transport.Protocols.SetHTTP2(true)")
			}
		}
	}
	if len(fields) == 0 {
		c.line("client := &http.Client{}")
	} else {
		c.line("client := &http.Client{")
		for _, field := range fields {
			c.line("%s", field)
		}
		c.line("}")
	}
	c.blank()
}
