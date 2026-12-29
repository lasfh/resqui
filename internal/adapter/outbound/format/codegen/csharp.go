package codegen

import (
	"slices"
	"strings"
)

// contentHeaders são os headers que o HttpClient só aceita no
// HttpContent: postos na requisição, o TryAddWithoutValidation os recusa em
// silêncio e eles não vão.
var contentHeaders = []string{
	"allow", "content-disposition", "content-encoding", "content-language",
	"content-location", "content-md5", "content-range", "content-type",
	"expires", "last-modified",
}

func isContentHeader(name string) bool {
	return slices.Contains(contentHeaders, strings.ToLower(name))
}

// generateCSharp escreve um Program.cs com instruções de nível superior (C# 9
// ou mais novo, .NET 5 ou mais novo): pode ser rodado como está, com
// `dotnet run`.
func generateCSharp(p *preparedRequest) (string, error) {
	usings := map[string]bool{"System": true, "System.Net.Http": true}
	var c codeBuilder

	c.line("var handler = new HttpClientHandler")
	c.line("{")
	c.line("    AllowAutoRedirect = %t,", p.opts.FollowRedirects)
	if p.opts.SkipTLSVerify {
		c.line("    ServerCertificateCustomValidationCallback = HttpClientHandler.DangerousAcceptAnyServerCertificateValidator,")
	}
	c.line("};")
	c.line("var client = new HttpClient(handler);")
	// O HttpClient desiste em 100 segundos por padrão; sem tempo limite nas
	// opções, é sem tempo limite.
	if p.opts.TimeoutSeconds > 0 {
		c.line("client.Timeout = TimeSpan.FromSeconds(%d);", p.opts.TimeoutSeconds)
	} else {
		c.line("client.Timeout = System.Threading.Timeout.InfiniteTimeSpan;")
	}
	c.blank()

	c.line("var request = new HttpRequestMessage(new HttpMethod(%s), %s);", csString(p.method), csString(p.url))
	switch p.opts.HTTPVersion {
	case HTTPVersion11:
		usings["System.Net"] = true
		c.line("request.Version = HttpVersion.Version11;")
		c.line("request.VersionPolicy = HttpVersionPolicy.RequestVersionExact;")
	case HTTPVersion2:
		usings["System.Net"] = true
		c.line("request.Version = HttpVersion.Version20;")
		c.line("request.VersionPolicy = HttpVersionPolicy.RequestVersionExact;")
	case HTTPVersion3:
		// .NET 7 ou mais novo: no 6 o HTTP/3 era prévia, atrás de uma chave.
		// Sem isso, ou sem o QUIC do sistema, a exceção do .NET não diz o que
		// falta; por isso o requisito vai escrito no código.
		usings["System.Net"] = true
		c.line("// %s", p.translate("O HTTP/3 pede o .NET 7 ou mais novo e, no Linux, o pacote libmsquic."))
		c.line("request.Version = HttpVersion.Version30;")
		c.line("request.VersionPolicy = HttpVersionPolicy.RequestVersionExact;")
	}

	// O tipo do corpo é escrito no próprio conteúdo, abaixo; sem corpo, ele
	// entra na lista dos que não têm onde ir.
	var deferred []Header
	if !p.hasBody() && p.contentTypeInHeader {
		deferred = append(deferred, Header{Name: "Content-Type"})
	}
	for _, h := range p.withoutContentType() {
		if isContentHeader(h.Name) {
			deferred = append(deferred, h)
			continue
		}
		c.line("request.Headers.TryAddWithoutValidation(%s, %s);", csString(h.Name), csString(h.Value))
	}

	setContentType := func() {
		usings["System.Net.Http.Headers"] = true
		if p.contentType == "" {
			c.line("content.Headers.ContentType = null;")
		} else {
			c.line("content.Headers.ContentType = MediaTypeHeaderValue.Parse(%s);", csString(p.contentType))
		}
	}
	switch p.body.Kind {
	case BodyRaw, BodyGraphQL:
		c.line("var content = new StringContent(%s);", inLines(p.body.Raw, csString, "+", "    "))
		setContentType()

	case BodyURLEncoded:
		usings["System.Collections.Generic"] = true
		c.line("var content = new FormUrlEncodedContent(new[]")
		c.line("{")
		for _, f := range p.body.Fields {
			c.line("    new KeyValuePair<string, string>(%s, %s),", csString(f.Name), csString(f.Value))
		}
		c.line("});")
		if p.contentType != formContentType {
			setContentType()
		}

	case BodyMultipart:
		usings["System.Net.Http.Headers"] = true
		c.line("var content = new MultipartFormDataContent();")
		for _, f := range p.body.Fields {
			if f.IsFile {
				usings["System.IO"] = true
				ct := firstNonEmpty(f.ContentType, "application/octet-stream")
				c.line("content.Add(new StreamContent(File.OpenRead(%s))", csString(f.FilePath))
				c.line("{")
				c.line("    Headers = { ContentType = MediaTypeHeaderValue.Parse(%s) },", csString(ct))
				c.line("}, %s, %s);", csString(f.Name), csString(f.FileName))
				continue
			}
			// O StringContent põe text/plain por conta própria; o Resqui não
			// manda tipo num campo de texto que não tem um.
			ct := "null"
			if f.ContentType != "" {
				ct = "MediaTypeHeaderValue.Parse(" + csString(f.ContentType) + ")"
			}
			c.line("content.Add(new StringContent(%s)", csString(f.Value))
			c.line("{")
			c.line("    Headers = { ContentType = %s },", ct)
			c.line("}, %s);", csString(f.Name))
		}

	case BodyBinary:
		usings["System.IO"] = true
		c.line("var content = new ByteArrayContent(File.ReadAllBytes(%s));", csString(p.body.BinaryPath))
		setContentType()
	}

	if p.hasBody() {
		for _, h := range deferred {
			c.line("content.Headers.TryAddWithoutValidation(%s, %s);", csString(h.Name), csString(h.Value))
		}
		c.line("request.Content = content;")
	} else if len(deferred) > 0 {
		names := make([]string, len(deferred))
		for i, h := range deferred {
			names[i] = h.Name
		}
		c.line("// %s", p.translate("O HttpClient só manda %s junto de um corpo.", singleLineComment(strings.Join(names, ", "))))
	}
	c.blank()
	c.line("var response = await client.SendAsync(request);")
	c.line("Console.WriteLine(await response.Content.ReadAsStringAsync());")

	var file codeBuilder
	names := make([]string, 0, len(usings))
	for u := range usings {
		names = append(names, u)
	}
	slices.Sort(names)
	for _, u := range names {
		file.line("using %s;", u)
	}
	file.blank()
	file.b.WriteString(c.String())
	return file.String(), nil
}
