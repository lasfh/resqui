package codegen

import (
	"strconv"
	"strings"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// generateFetch escreve o fetch do navegador. O navegador decide sozinho sobre
// certificado e versão do HTTP, então essas opções não têm o que mudar aqui
// (fixar o HTTP/3 vira um comentário: sem ele, o código pareceria fixá-lo);
// redirecionamento e tempo limite têm. GET e HEAD com corpo são recusados: a
// especificação do fetch não os deixa sair.
func generateFetch(p *preparedRequest) (string, error) {
	if p.hasBody() && (p.method == "GET" || p.method == "HEAD") {
		// O fetch lança TypeError na hora; melhor dizer agora.
		return "", i18n.Errorf("%w: o fetch não envia corpo em %s", ErrUnsupported, p.method)
	}
	// A especificação do fetch proíbe estes três métodos (lança TypeError).
	if p.method == "CONNECT" || p.method == "TRACE" || p.method == "TRACK" {
		return "", i18n.Errorf("%w: o fetch não envia %s", ErrUnsupported, p.method)
	}
	var c codeBuilder

	headers := p.withContentType()
	switch p.body.Kind {
	case BodyURLEncoded:
		headers = p.withoutDefaultContentType()
	case BodyMultipart:
		headers = p.withoutContentType()
	}
	if len(headers) > 0 {
		// Headers e não um objeto: aceita nomes repetidos, como a rede.
		c.line("const myHeaders = new Headers();")
		for _, h := range headers {
			c.line("myHeaders.append(%s, %s);", jsString(h.Name), jsHeaderValue(h.Value))
		}
		c.blank()
	}

	bodyExpr := jsBody(&c, p, "fileInput.files[0]")

	c.line("const requestOptions = {")
	c.line("  method: %s,", jsString(p.method))
	if len(headers) > 0 {
		c.line("  headers: myHeaders,")
	}
	if bodyExpr != "" {
		c.line("  body: %s,", bodyExpr)
	}
	if p.opts.FollowRedirects {
		c.line(`  redirect: "follow",`)
	} else {
		c.line(`  redirect: "manual",`)
	}
	if p.opts.TimeoutSeconds > 0 {
		c.line("  signal: AbortSignal.timeout(%d),", p.opts.TimeoutSeconds*1000)
	}
	c.line("};")
	c.blank()
	if p.opts.HTTPVersion == HTTPVersion3 {
		c.line("// %s", p.translate("O fetch não fixa a versão do HTTP: quem escolhe é o navegador."))
	}
	c.line("fetch(%s, requestOptions)", jsString(p.url))
	c.line("  .then((response) => response.text())")
	c.line("  .then((result) => console.log(result))")
	c.line("  .catch((error) => console.error(error));")
	return c.String(), nil
}

// jsBody escreve a declaração do corpo (FormData, URLSearchParams ou o
// texto) e devolve a expressão que vai em `body`. fileExpr é a expressão que
// produz um arquivo — no navegador ele vem de um <input type="file">.
func jsBody(c *codeBuilder, p *preparedRequest, fileExpr string) string {
	switch p.body.Kind {
	case BodyRaw, BodyGraphQL:
		c.line("const raw = %s;", inLines(p.body.Raw, jsWithQuote(quoteFor(p.body.Raw)), "+", "  "))
		c.blank()
		return "raw"

	case BodyURLEncoded:
		c.line("const urlencoded = new URLSearchParams();")
		for _, f := range p.body.Fields {
			c.line("urlencoded.append(%s, %s);", jsString(f.Name), jsString(f.Value))
		}
		c.blank()
		return "urlencoded"

	case BodyMultipart:
		if hasFileField(p.body.Fields) {
			c.line("// %s", p.translate(`Os arquivos vêm de um <input type="file">: troque fileInput pelo seu.`))
		}
		c.line("const formdata = new FormData();")
		for _, f := range p.body.Fields {
			switch {
			case f.IsFile:
				c.line("formdata.append(%s, %s, %s);", jsString(f.Name), fileExpr, jsString(f.FileName))
			case f.ContentType != "":
				c.line("formdata.append(%s, new Blob([%s], { type: %s }));",
					jsString(f.Name), jsString(f.Value), jsString(f.ContentType))
			default:
				c.line("formdata.append(%s, %s);", jsString(f.Name), jsString(f.Value))
			}
		}
		c.blank()
		return "formdata"

	case BodyBinary:
		c.line("// %s", p.translate(`O arquivo vem de um <input type="file">: troque fileInput pelo seu.`))
		c.line("const file = %s; // %s", fileExpr, singleLineComment(p.body.BinaryPath))
		c.blank()
		return "file"
	}
	return ""
}

// generateAxios escreve o Axios no Node.js. Arquivos são lidos do disco com o
// fs, e o multipart usa o pacote form-data, como na documentação do Axios.
func generateAxios(p *preparedRequest) (string, error) {
	var c codeBuilder

	c.line(`const axios = require("axios");`)
	if p.body.Kind == BodyMultipart {
		c.line(`const FormData = require("form-data");`)
	}
	if p.body.Kind == BodyBinary || (p.body.Kind == BodyMultipart && hasFileField(p.body.Fields)) {
		c.line(`const fs = require("fs");`)
	}
	if p.opts.SkipTLSVerify {
		c.line(`const https = require("https");`)
	}
	c.blank()

	switch p.body.Kind {
	case BodyRaw, BodyGraphQL:
		c.line("const data = %s;", inLines(p.body.Raw, jsWithQuote(quoteFor(p.body.Raw)), "+", "  "))
		c.blank()
	case BodyURLEncoded:
		c.line("const data = new URLSearchParams();")
		for _, f := range p.body.Fields {
			c.line("data.append(%s, %s);", jsString(f.Name), jsString(f.Value))
		}
		c.blank()
	case BodyMultipart:
		c.line("const data = new FormData();")
		for _, f := range p.body.Fields {
			switch {
			case f.IsFile:
				extra := "filename: " + jsString(f.FileName)
				if f.ContentType != "" {
					extra += ", contentType: " + jsString(f.ContentType)
				}
				c.line("data.append(%s, fs.createReadStream(%s), { %s });", jsString(f.Name), jsString(f.FilePath), extra)
			case f.ContentType != "":
				c.line("data.append(%s, %s, { contentType: %s });", jsString(f.Name), jsString(f.Value), jsString(f.ContentType))
			default:
				c.line("data.append(%s, %s);", jsString(f.Name), jsString(f.Value))
			}
		}
		c.blank()
	case BodyBinary:
		c.line("const data = fs.createReadStream(%s);", jsString(p.body.BinaryPath))
		c.blank()
	}

	headers := p.withContentType()
	switch p.body.Kind {
	case BodyURLEncoded:
		headers = p.withoutDefaultContentType()
	case BodyMultipart:
		headers = p.withoutContentType()
	}
	// Um objeto não guarda dois valores para o mesmo nome.
	headers = mergeDuplicateHeaders(headers)

	c.line("const config = {")
	c.line("  method: %s,", jsString(strings.ToLower(p.method)))
	c.line("  url: %s,", jsString(p.url))
	if len(headers) > 0 || p.body.Kind == BodyMultipart {
		c.line("  headers: {")
		for _, h := range headers {
			c.line("    %s: %s,", jsString(h.Name), jsHeaderValue(h.Value))
		}
		if p.body.Kind == BodyMultipart {
			c.line("    ...data.getHeaders(),")
		}
		c.line("  },")
	}
	if p.hasBody() {
		c.line("  data: data,")
		c.line("  maxBodyLength: Infinity,")
	}
	if !p.opts.FollowRedirects {
		c.line("  maxRedirects: 0,")
	}
	if p.opts.TimeoutSeconds > 0 {
		c.line("  timeout: %s,", strconv.Itoa(p.opts.TimeoutSeconds*1000))
	}
	if p.opts.SkipTLSVerify {
		c.line("  httpsAgent: new https.Agent({ rejectUnauthorized: false }),")
	}
	c.line("};")
	c.blank()
	switch p.opts.HTTPVersion {
	case HTTPVersion2:
		c.line("// %s", p.translate("O Axios no Node.js só fala HTTP/1.1."))
	case HTTPVersion3:
		c.line("// %s", p.translate("O Axios não fala HTTP/3: a requisição vai em HTTP/1.1."))
	}
	c.line("axios.request(config)")
	c.line("  .then((response) => console.log(JSON.stringify(response.data)))")
	c.line("  .catch((error) => console.error(error));")
	return c.String(), nil
}

// hasFileField diz se algum campo envia arquivo.
func hasFileField(fields []Field) bool {
	for _, f := range fields {
		if f.IsFile {
			return true
		}
	}
	return false
}

// singleLineComment prepara um texto para ir num comentário de uma linha:
// sem quebra (que terminaria o comentário e deixaria o resto virar código).
func singleLineComment(s string) string {
	return strings.Map(func(r rune) rune {
		if !isVisible(r) {
			return '?'
		}
		return r
	}, s)
}
