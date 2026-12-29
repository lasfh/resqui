package codegen

import (
	"slices"
	"strings"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// generateJava escreve o OkHttp 4 em Java, no formato do Postman: as instruções
// para colar num método, sem a classe em volta.
//
// O OkHttp recusa GET e HEAD com corpo (lança exceção na montagem), e é a
// única recusa deste alvo: escrever o código sabendo que ele vai falhar seria
// pior do que dizer logo.
func generateJava(p *preparedRequest) (string, error) {
	if p.hasBody() && (p.method == "GET" || p.method == "HEAD") {
		return "", i18n.Errorf("%w: o OkHttp não envia corpo em %s", ErrUnsupported, p.method)
	}
	var c codeBuilder

	c.line("OkHttpClient client = new OkHttpClient().newBuilder()")
	if !p.opts.FollowRedirects {
		c.line("    .followRedirects(false)")
		c.line("    .followSslRedirects(false)")
	}
	if p.opts.TimeoutSeconds > 0 {
		c.line("    .callTimeout(%d, TimeUnit.SECONDS)", p.opts.TimeoutSeconds)
	}
	switch {
	case p.opts.HTTPVersion == HTTPVersion11:
		c.line("    .protocols(Arrays.asList(Protocol.HTTP_1_1))")
	case p.opts.HTTPVersion == HTTPVersion2 && strings.HasPrefix(strings.ToLower(p.url), "http://"):
		c.line("    .protocols(Arrays.asList(Protocol.H2_PRIOR_KNOWLEDGE))")
	}
	c.line("    .build();")
	if p.opts.HTTPVersion == HTTPVersion3 {
		c.line("// %s", p.translate("O OkHttp não fala HTTP/3: este código negocia HTTP/2 ou HTTP/1.1."))
	}
	if p.opts.SkipTLSVerify {
		c.line("// %s", p.translate("O OkHttp não tem atalho para desligar a verificação do certificado:"))
		c.line("// %s", p.translate("é preciso um sslSocketFactory e um hostnameVerifier próprios no builder."))
	}

	// O tipo vai no RequestBody: o OkHttp troca o header Content-Type pelo
	// tipo do corpo, então mandar os dois seria escrever um que não vale. Sem
	// corpo não há o que trocar, e o header vai como veio.
	headers := p.withoutContentType()
	if !p.hasBody() {
		headers = p.headers
	}
	bodyExpr := "null"
	switch p.body.Kind {
	case BodyRaw, BodyGraphQL:
		c.line("MediaType mediaType = %s;", javaMediaType(p.contentType))
		c.line("RequestBody body = RequestBody.create(%s, mediaType);", inLines(p.body.Raw, javaString, "+", "    "))
		bodyExpr = "body"

	case BodyURLEncoded:
		// O FormBody tem tipo fixo, e o OkHttp troca o header pelo tipo do
		// corpo; com outro tipo (um charset, por exemplo), o formulário vai já
		// codificado.
		if p.contentType != formContentType {
			c.line("RequestBody body = RequestBody.create(%s, %s);",
				javaString(encodeForm(p.body.Fields)), javaMediaType(p.contentType))
			bodyExpr = "body"
			break
		}
		c.line("RequestBody body = new FormBody.Builder()")
		for _, f := range p.body.Fields {
			c.line("    .add(%s, %s)", javaString(f.Name), javaString(f.Value))
		}
		c.line("    .build();")
		bodyExpr = "body"

	case BodyMultipart:
		c.line("RequestBody body = new MultipartBody.Builder().setType(MultipartBody.FORM)")
		for _, f := range p.body.Fields {
			switch {
			case f.IsFile:
				c.line("    .addFormDataPart(%s, %s,", javaString(f.Name), javaString(f.FileName))
				c.line("        RequestBody.create(new File(%s), %s))", javaString(f.FilePath), javaMediaType(firstNonEmpty(f.ContentType, "application/octet-stream")))
			case f.ContentType != "":
				c.line("    .addFormDataPart(%s, null,", javaString(f.Name))
				c.line("        RequestBody.create(%s, %s))", javaString(f.Value), javaMediaType(f.ContentType))
			default:
				c.line("    .addFormDataPart(%s, %s)", javaString(f.Name), javaString(f.Value))
			}
		}
		c.line("    .build();")
		bodyExpr = "body"

	case BodyBinary:
		c.line("MediaType mediaType = %s;", javaMediaType(p.contentType))
		c.line("RequestBody body = RequestBody.create(new File(%s), mediaType);", javaString(p.body.BinaryPath))
		bodyExpr = "body"

	default:
		// POST, PUT e PATCH sem corpo também são recusados pelo OkHttp; um
		// corpo vazio é o que o Resqui mandaria.
		if slices.Contains([]string{"POST", "PUT", "PATCH", "PROPPATCH", "REPORT"}, p.method) {
			c.line("RequestBody body = RequestBody.create(new byte[0], null);")
			bodyExpr = "body"
		}
	}

	c.line("Request request = new Request.Builder()")
	c.line("    .url(%s)", javaString(p.url))
	c.line("    .method(%s, %s)", javaString(p.method), bodyExpr)
	for _, h := range headers {
		c.line("    .addHeader(%s, %s)", javaString(h.Name), javaString(h.Value))
	}
	c.line("    .build();")
	c.line("Response response = client.newCall(request).execute();")
	c.line("System.out.println(response.body().string());")
	return c.String(), nil
}

// javaMediaType escreve o MediaType de um tipo, ou null quando não há tipo
// (e aí o OkHttp não manda Content-Type).
func javaMediaType(contentType string) string {
	if contentType == "" {
		return "null"
	}
	return "MediaType.parse(" + javaString(contentType) + ")"
}
