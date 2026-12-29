package codegen

import (
	"strconv"
	"strings"
)

// generatePython escreve o Requests do Python.
func generatePython(p *preparedRequest) (string, error) {
	var c codeBuilder
	c.line("import requests")
	c.blank()
	c.line("url = %s", pyString(p.url))
	c.blank()

	args := []string{"headers=headers"}
	headers := p.withContentType()
	switch p.body.Kind {
	case BodyRaw, BodyGraphQL:
		literal := inLines(p.body.Raw, pyWithQuote(quoteFor(p.body.Raw)), "", "    ")
		if strings.Contains(literal, "\n") {
			literal = "(\n    " + literal + "\n)"
		}
		// Um str no data é codificado em latin-1 pelo http.client e quebra
		// com qualquer caractere fora dele; em bytes vai o UTF-8 que o
		// Resqui mandaria.
		if !isASCII(p.body.Raw) {
			literal += `.encode("utf-8")`
		}
		c.line("payload = %s", literal)
		args = append(args, "data=payload")

	case BodyURLEncoded:
		headers = p.withoutDefaultContentType()
		// Lista de pares e não dicionário: guarda a ordem e os repetidos.
		c.line("payload = [")
		for _, f := range p.body.Fields {
			c.line("    (%s, %s),", pyString(f.Name), pyString(f.Value))
		}
		c.line("]")
		args = append(args, "data=payload")

	case BodyMultipart:
		headers = p.withoutContentType()
		// Tudo em files, os campos de texto com nome de arquivo None: é
		// assim que o Requests manda os campos na ordem em que vieram, e o
		// único jeito de dar tipo a um campo de texto.
		c.line("files = [")
		for _, f := range p.body.Fields {
			switch {
			case f.IsFile:
				ct := ""
				if f.ContentType != "" {
					ct = ", " + pyString(f.ContentType)
				}
				c.line("    (%s, (%s, open(%s, \"rb\")%s)),", pyString(f.Name), pyString(f.FileName), pyString(f.FilePath), ct)
			case f.ContentType != "":
				c.line("    (%s, (None, %s, %s)),", pyString(f.Name), pyString(f.Value), pyString(f.ContentType))
			default:
				c.line("    (%s, (None, %s)),", pyString(f.Name), pyString(f.Value))
			}
		}
		c.line("]")
		args = append(args, "files=files")

	case BodyBinary:
		c.line("payload = open(%s, \"rb\")", pyString(p.body.BinaryPath))
		args = append(args, "data=payload")
	}
	if p.hasBody() {
		c.blank()
	}

	// Dicionário: nomes repetidos viram uma linha com a lista.
	if len(headers) == 0 {
		c.line("headers = {}")
	} else {
		c.line("headers = {")
		for _, h := range mergeDuplicateHeaders(headers) {
			c.line("    %s: %s,", pyString(h.Name), pyHeaderValue(h.Value))
		}
		c.line("}")
	}
	c.blank()

	// O Requests segue redirecionamentos, verifica o certificado e espera
	// para sempre; só o que difere disso entra.
	if !p.opts.FollowRedirects {
		args = append(args, "allow_redirects=False")
	}
	if p.opts.SkipTLSVerify {
		args = append(args, "verify=False")
	}
	if p.opts.TimeoutSeconds > 0 {
		args = append(args, "timeout="+strconv.Itoa(p.opts.TimeoutSeconds))
	}
	if p.opts.HTTPVersion == HTTPVersion2 || p.opts.HTTPVersion == HTTPVersion3 {
		c.line("# %s", p.translate("O Requests só fala HTTP/1.1."))
	}
	c.line("response = requests.request(")
	c.line("    %s,", pyString(p.method))
	c.line("    url,")
	for _, a := range args {
		c.line("    %s,", a)
	}
	c.line(")")
	c.blank()
	c.line("print(response.text)")
	return c.String(), nil
}

func isASCII(s string) bool {
	for i := range len(s) {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}
