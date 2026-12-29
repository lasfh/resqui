package codegen

import (
	"strings"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// generatePHP escreve a extensão cURL do PHP. Por baixo é a libcurl, e valem as
// mesmas regras do alvo curl: HEAD é CURLOPT_NOBODY, header vazio é `Nome;`,
// e corpo sem tipo precisa de `Content-Type:` para a libcurl não pôr o de
// formulário.
//
// O multipart vai num array, que não tem chave repetida nem tipo por campo de
// texto; nesses dois casos o alvo recusa em vez de mandar outra coisa. Um
// valor começando com `@` não é lido como arquivo: o PHP desligou isso na
// versão 7 (só CURLFile envia arquivo).
func generatePHP(p *preparedRequest) (string, error) {
	if p.body.Kind == BodyMultipart {
		if hasDuplicateNames(p.body.Fields) {
			return "", i18n.Errorf("%w: o multipart do PHP vai num array, que não aceita dois campos com o mesmo nome", ErrUnsupported)
		}
		for _, f := range p.body.Fields {
			if !f.IsFile && f.ContentType != "" {
				return "", i18n.Errorf("%w: o cURL do PHP não dá tipo a um campo de texto (%q)", ErrUnsupported, truncate(f.Name, 40))
			}
		}
	}

	var c codeBuilder
	c.line("<?php")
	c.blank()
	c.line("$curl = curl_init();")
	c.blank()
	c.line("curl_setopt_array($curl, [")
	c.line("    CURLOPT_URL => %s,", phpString(p.url))
	c.line("    CURLOPT_RETURNTRANSFER => true,")
	if p.method == "HEAD" {
		c.line("    CURLOPT_NOBODY => true,")
	} else {
		c.line("    CURLOPT_CUSTOMREQUEST => %s,", phpString(p.method))
	}
	c.line("    CURLOPT_FOLLOWLOCATION => %t,", p.opts.FollowRedirects)
	if p.opts.TimeoutSeconds > 0 {
		c.line("    CURLOPT_TIMEOUT => %d,", p.opts.TimeoutSeconds)
	}
	if p.opts.SkipTLSVerify {
		c.line("    CURLOPT_SSL_VERIFYPEER => false,")
		c.line("    CURLOPT_SSL_VERIFYHOST => 0,")
	}
	switch {
	case p.opts.HTTPVersion == HTTPVersion11:
		c.line("    CURLOPT_HTTP_VERSION => CURL_HTTP_VERSION_1_1,")
	case p.opts.HTTPVersion == HTTPVersion2 && strings.HasPrefix(strings.ToLower(p.url), "http://"):
		c.line("    CURLOPT_HTTP_VERSION => CURL_HTTP_VERSION_2_PRIOR_KNOWLEDGE,")
	case p.opts.HTTPVersion == HTTPVersion2:
		c.line("    CURLOPT_HTTP_VERSION => CURL_HTTP_VERSION_2_0,")
	}

	headers := p.withContentType()
	switch p.body.Kind {
	case BodyRaw, BodyGraphQL:
		c.line("    CURLOPT_POSTFIELDS => %s,", phpText(p.body.Raw, "        "))
	case BodyURLEncoded:
		headers = p.withoutDefaultContentType()
		// Já codificado e na ordem: http_build_query não repete chave.
		c.line("    CURLOPT_POSTFIELDS => %s,", phpString(encodeForm(p.body.Fields)))
	case BodyMultipart:
		c.line("    CURLOPT_POSTFIELDS => [")
		for _, f := range p.body.Fields {
			if f.IsFile {
				c.line("        %s => new CURLFile(%s, %s, %s),", phpString(f.Name), phpString(f.FilePath),
					phpString(f.ContentType), phpString(f.FileName))
			} else {
				c.line("        %s => %s,", phpString(f.Name), phpString(f.Value))
			}
		}
		c.line("    ],")
	case BodyBinary:
		c.line("    CURLOPT_POSTFIELDS => file_get_contents(%s),", phpString(p.body.BinaryPath))
	}

	headerLines := make([]string, 0, len(headers)+1)
	for _, h := range headers {
		if h.Value == "" {
			headerLines = append(headerLines, h.Name+";")
		} else {
			headerLines = append(headerLines, h.Name+": "+h.Value)
		}
	}
	if p.contentType == "" && (p.body.Kind == BodyRaw || p.body.Kind == BodyBinary) {
		headerLines = append(headerLines, "Content-Type:")
	}
	if len(headerLines) > 0 {
		c.line("    CURLOPT_HTTPHEADER => [")
		for _, l := range headerLines {
			c.line("        %s,", phpString(l))
		}
		c.line("    ],")
	}
	c.line("]);")
	if p.opts.HTTPVersion == HTTPVersion3 {
		// Fora do array: o curl_setopt_array para na primeira opção que a
		// libcurl recusa, e sem HTTP/3 compilado a requisição sairia em outra
		// versão, sem os headers e o corpo que viessem depois.
		c.line("// %s", p.translate("O HTTP/3 pede o PHP 8.4 ou mais novo e uma libcurl compilada com ele."))
		c.line("if (!curl_setopt($curl, CURLOPT_HTTP_VERSION, CURL_HTTP_VERSION_3ONLY)) {")
		c.line("    echo curl_error($curl), PHP_EOL;")
		c.line("    exit(1);")
		c.line("}")
	}
	c.blank()
	c.line("$response = curl_exec($curl);")
	c.line("if ($response === false) {")
	c.line("    echo curl_error($curl), PHP_EOL;")
	c.line("    exit(1);")
	c.line("}")
	c.blank()
	c.line("echo $response;")
	return c.String(), nil
}
