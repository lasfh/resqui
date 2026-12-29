package curl

import (
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// bodyPart é um pedaço do corpo, vindo de uma opção de dados (`-d` e parentes).
type bodyPart struct {
	kind dataKind
	text string
	// file é o caminho de onde o curl leria o conteúdo. O importador não
	// lê: a peça fica sem texto, e quem chama avisa.
	file string
	// name é a parte antes do `=` (ou do `@`) num `--data-urlencode`.
	name string
}

// encoded devolve a peça como o curl a poria no corpo ou na query.
func (p bodyPart) encoded() string {
	if p.kind != dataURLEncode {
		return p.text
	}
	if p.name != "" {
		return p.name + "=" + curlURLEncode(p.text)
	}
	return curlURLEncode(p.text)
}

// curlURLEncode aplica a codificação do `--data-urlencode`: só letras,
// dígitos e `-._~` passam; espaço vira `+` e o resto, `%XX`.
func curlURLEncode(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	b.Grow(len(s))
	for i := range len(s) {
		c := s[i]
		switch {
		case (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '.' || c == '_' || c == '~':
			b.WriteByte(c)
		case c == ' ':
			b.WriteByte('+')
		default:
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&0x0f])
		}
	}
	return b.String()
}

// parseURLEncodedPart lê o argumento de um `--data-urlencode` (ou `--url-query`),
// nas cinco formas do manual: `conteúdo`, `=conteúdo`, `nome=conteúdo`,
// `@arquivo` e `nome@arquivo`. O `=` é procurado primeiro, como no curl.
func parseURLEncodedPart(arg string) bodyPart {
	p := bodyPart{kind: dataURLEncode}
	if name, content, ok := strings.Cut(arg, "="); ok {
		p.name, p.text = name, content
		return p
	}
	if name, file, ok := strings.Cut(arg, "@"); ok {
		p.name, p.file = name, file
		return p
	}
	p.text = arg
	return p
}

// stdinText devolve o que o comando receberia pela entrada padrão, quando
// isso está escrito no próprio comando (here-document ou here-string).
func stdinText(split splitResult) (string, bool) {
	if split.stdin == nil {
		return "", false
	}
	text := strings.ReplaceAll(*split.stdin, "\x00", "")
	return strings.ToValidUTF8(text, "\uFFFD"), true
}

// bodyParts resolve as opções de dados. `@arquivo` nunca é lido; `@-` é a entrada
// padrão, que só tem conteúdo quando veio no comando.
func (c *parsedCommand) bodyParts(split splitResult) []bodyPart {
	var out []bodyPart
	for _, d := range c.data {
		switch d.kind {
		case dataRaw:
			out = append(out, bodyPart{kind: d.kind, text: d.text})

		case dataURLEncode:
			p := parseURLEncodedPart(d.text)
			if p.file == "-" {
				if in, ok := stdinText(split); ok {
					p.file, p.text = "", in
				}
			}
			out = append(out, p)

		default: // dataCommon, dataBinary, dataJSON
			path, isFile := strings.CutPrefix(d.text, "@")
			if !isFile {
				out = append(out, bodyPart{kind: d.kind, text: d.text})
				continue
			}
			if in, ok := stdinText(split); ok && path == "-" {
				if d.kind == dataCommon {
					// De um arquivo, `-d` tira as quebras de linha; é o que
					// separa `-d @x` de `--data-binary @x`.
					in = strings.NewReplacer("\r", "", "\n", "").Replace(in)
				}
				out = append(out, bodyPart{kind: d.kind, text: in})
				continue
			}
			out = append(out, bodyPart{kind: d.kind, file: path})
		}
	}
	return out
}

// inputSourceName descreve, para um aviso, de onde o conteúdo viria. Volta como
// erro do i18n, que entra na frase pelo %s e é traduzido junto com ela.
func inputSourceName(split splitResult, path string) error {
	if path == "-" {
		if split.stdinFromFile {
			return i18n.New("da entrada padrão (um arquivo redirecionado com <)")
		}
		return i18n.New("da entrada padrão")
	}
	return i18n.Errorf("do arquivo %s", quoteForWarning(path))
}

// buildBody monta o corpo da requisição. Pode mexer nos headers (o Content-Type
// que o curl mandaria, o que o multipart dispensa) e na URL (`-G`).
func (c *parsedCommand) buildBody(split splitResult, hs *headerList, rawURL *string, warn *warnings) collection.Body {
	parts := c.bodyParts(split)

	// `-G` leva tudo para a query, e a requisição fica sem corpo.
	if c.get {
		var queryParts []string
		for _, p := range parts {
			if p.file != "" {
				warn.add("Um parâmetro viria %s, que o Resqui não lê: ele ficou de fora da query.", inputSourceName(split, p.file))
				continue
			}
			queryParts = append(queryParts, p.encoded())
		}
		*rawURL = appendQuery(*rawURL, strings.Join(queryParts, "&"))
		if len(c.fields) > 0 {
			warn.add("O comando pede -G e também um formulário (-F): o formulário foi ignorado.")
		}
		return collection.Body{Mode: collection.BodyNone}
	}

	if len(c.fields) > 0 {
		if len(parts) > 0 {
			warn.add("O comando mistura -d e -F, o que o curl recusa: ficou o formulário (-F).")
		}
		// O boundary é escolhido no envio; o Content-Type do comando, se
		// houver, apontaria para um que não existe mais.
		hs.remove("Content-Type")
		return collection.Body{Mode: collection.BodyMultipart, Fields: c.parseMultipartFields(warn)}
	}

	if len(parts) == 0 {
		return c.buildUploadBody(split, warn)
	}

	// O que viria de arquivo sai da conta: se era tudo, o corpo é um arquivo a
	// escolher; se era parte, o resto segue sem ela.
	var known []bodyPart
	for _, p := range parts {
		if p.file == "" {
			known = append(known, p)
		}
	}
	if len(known) == 0 {
		warn.add("O corpo viria %s, que o Resqui não lê: escolha o arquivo no corpo da requisição.", inputSourceName(split, parts[0].file))
		return collection.Body{Mode: collection.BodyBinary}
	}
	for _, p := range parts {
		if p.file != "" {
			warn.add("Parte do corpo viria %s, que o Resqui não lê: essa parte ficou de fora.", inputSourceName(split, p.file))
		}
	}

	hasJSON := false
	for _, p := range known {
		hasJSON = hasJSON || p.kind == dataJSON
	}
	if hasJSON {
		// `--json` é atalho para o corpo cru mais os dois headers.
		if !hs.has("Content-Type") {
			hs.append("Content-Type", "application/json")
		}
		if !hs.has("Accept") {
			hs.append("Accept", "application/json")
		}
		return collection.Body{Mode: collection.BodyRaw, RawType: "json", Raw: joinParts(known)}
	}

	ct, hasCT := hs.get("Content-Type")
	media := mediaTypeOf(ct)

	switch {
	case !hasCT || media == "application/x-www-form-urlencoded":
		if fields, ok := parseFormFields(known); ok {
			return collection.Body{Mode: collection.BodyForm, Fields: fields}
		}
		// Não é um formulário, embora o curl o mande com esse rótulo: o texto
		// vai inteiro, e o header diz o que o curl diria. Dividir em campos e
		// codificar de novo mudaria os bytes — um JSON viraria uma chave.
		text := joinParts(known)
		if !hasCT {
			hs.append("Content-Type", "application/x-www-form-urlencoded")
			warn.add("O comando envia dados com -d sem dizer o tipo: o curl os marca como formulário (application/x-www-form-urlencoded), e esse header foi acrescentado para a requisição sair igual. Troque-o se o servidor espera outro tipo.")
		}
		return collection.Body{Mode: collection.BodyRaw, RawType: sniffRawType(text), Raw: text}

	case media == "multipart/form-data":
		// É como o navegador copia um formulário com arquivo: o multipart já
		// montado dentro de um --data-raw.
		if fields, ok := parseRawMultipart(joinParts(known), ct, warn); ok {
			hs.remove("Content-Type")
			return collection.Body{Mode: collection.BodyMultipart, Fields: fields}
		}
	}

	text := joinParts(known)
	if media == "application/json" {
		if g, ok := parseGraphQLBody(text); ok {
			return collection.Body{Mode: collection.BodyGraphQL, GraphQL: g}
		}
	}
	return collection.Body{Mode: collection.BodyRaw, RawType: rawTypeFromMedia(media, text), Raw: text}
}

// buildUploadBody trata o `-T`, quando não há outra opção de dados.
func (c *parsedCommand) buildUploadBody(split splitResult, warn *warnings) collection.Body {
	if c.upload == nil {
		return collection.Body{Mode: collection.BodyNone}
	}
	if in, ok := stdinText(split); ok && *c.upload == "-" {
		return collection.Body{Mode: collection.BodyRaw, RawType: sniffRawType(in), Raw: in}
	}
	warn.add("O corpo viria %s (-T), que o Resqui não lê: escolha o arquivo no corpo da requisição.", inputSourceName(split, *c.upload))
	return collection.Body{Mode: collection.BodyBinary}
}

// joinParts une as peças como o curl: com `&` entre elas, menos antes de um
// `--json`, que é concatenado direto.
func joinParts(parts []bodyPart) string {
	var b strings.Builder
	for i, p := range parts {
		if i > 0 && p.kind != dataJSON {
			b.WriteByte('&')
		}
		b.WriteString(p.encoded())
	}
	return b.String()
}

// mediaTypeOf devolve só o tipo de um Content-Type, em minúsculas e sem
// parâmetros: `Application/JSON; charset=utf-8` vira `application/json`.
func mediaTypeOf(contentType string) string {
	media, _, _ := strings.Cut(contentType, ";")
	return strings.ToLower(strings.TrimSpace(media))
}

// rawTypeFromMedia escolhe o tipo do corpo cru a partir do Content-Type.
func rawTypeFromMedia(media, text string) string {
	switch {
	case media == "application/json" || strings.HasSuffix(media, "+json"):
		return "json"
	case media == "text/html":
		return "html"
	case strings.HasSuffix(media, "/xml") || strings.HasSuffix(media, "+xml"):
		return "xml"
	case strings.HasSuffix(media, "/javascript") || strings.HasSuffix(media, "/ecmascript"):
		return "javascript"
	case media == "" || media == "application/x-www-form-urlencoded":
		return sniffRawType(text)
	}
	return "text"
}

// sniffRawType adivinha o tipo quando o comando não diz.
func sniffRawType(text string) string {
	trimmed := strings.TrimSpace(text)
	switch {
	case looksLikeJSON(trimmed):
		return "json"
	case strings.HasPrefix(trimmed, "<"):
		return "xml"
	}
	return "text"
}

func looksLikeJSON(trimmed string) bool {
	if !strings.HasPrefix(trimmed, "{") && !strings.HasPrefix(trimmed, "[") {
		return false
	}
	return json.Valid([]byte(trimmed))
}

// parseFormFields divide os dados em campos de formulário, quando eles são
// mesmo um formulário. Nome e valor são decodificados, porque o Resqui codifica
// de novo no envio.
//
// O segundo valor é falso quando o texto não tem cara de formulário: nenhum
// `=`, um JSON, um XML, uma quebra de linha, um `%` que não é código. Nesses
// casos dividir e recodificar trocaria o que é enviado, e o corpo fica cru.
func parseFormFields(parts []bodyPart) ([]collection.BodyField, bool) {
	var fields []collection.BodyField
	hasPair := false

	for _, p := range parts {
		if p.kind == dataURLEncode {
			// O conteúdo chega sem codificar; só o nome vem codificado.
			if p.name == "" {
				fields = append(fields, collection.BodyField{Key: p.text, Type: collection.FieldText, Enabled: true})
				hasPair = true
				continue
			}
			name, err := url.QueryUnescape(p.name)
			if err != nil || !isValidFieldText(name) {
				return nil, false
			}
			fields = append(fields, collection.BodyField{Key: name, Type: collection.FieldText, Value: p.text, Enabled: true})
			hasPair = true
			continue
		}

		trimmed := strings.TrimSpace(p.text)
		if strings.ContainsAny(p.text, "\r\n") || strings.HasPrefix(trimmed, "<") || looksLikeJSON(trimmed) {
			return nil, false
		}
		for pair := range strings.SplitSeq(p.text, "&") {
			if pair == "" {
				continue
			}
			key, val, hasEq := strings.Cut(pair, "=")
			key, errKey := url.QueryUnescape(key)
			val, errVal := url.QueryUnescape(val)
			if errKey != nil || errVal != nil || !isValidFieldText(key) || !isValidFieldText(val) {
				return nil, false
			}
			hasPair = hasPair || (hasEq && key != "")
			fields = append(fields, collection.BodyField{Key: key, Type: collection.FieldText, Value: val, Enabled: true})
			if len(fields) > maxFields {
				return nil, false
			}
		}
	}
	if !hasPair {
		return nil, false
	}
	return fields, true
}

// isValidFieldText diz se s pode morar num campo do rascunho: UTF-8 válido e sem byte
// nulo. Um `%FF` decodificado não é texto, e guardá-lo como campo trocaria o
// byte pelo sinal de substituição — o corpo cru o preserva como foi escrito.
func isValidFieldText(s string) bool {
	return utf8.ValidString(s) && strings.IndexByte(s, 0) < 0
}

// parseMultipartFields traduz os `-F` e `--form-string` em campos de multipart.
func (c *parsedCommand) parseMultipartFields(warn *warnings) []collection.BodyField {
	fields := make([]collection.BodyField, 0, len(c.fields))
	for _, f := range c.fields {
		name, content, ok := strings.Cut(f.text, "=")
		if !ok {
			warn.add("Um -F sem `=` não é um campo de formulário e foi ignorado.")
			continue
		}
		field := collection.BodyField{Key: name, Type: collection.FieldText, Enabled: true}

		switch {
		case f.literal:
			field.Value = content

		case strings.HasPrefix(content, "@"):
			// `@caminho` anexa o arquivo. O campo fica à espera de um: o
			// caminho só vale na máquina de quem escreveu o comando.
			part := parseFormPart(content[1:], true)
			field.Type = collection.FieldFile
			field.ContentType = part.contentType
			field.Description = "arquivo original: " + truncate(part.value, 200)
			warn.add("O campo %s envia o arquivo %s, que o Resqui não lê: escolha o arquivo no campo.", quoteForWarning(name), quoteForWarning(part.value))
			if part.multiFile {
				warn.add("O campo %s envia mais de um arquivo: só há lugar para um, anexe os outros em campos de mesmo nome.", quoteForWarning(name))
			}

		case strings.HasPrefix(content, "<"):
			// `<caminho` manda o conteúdo do arquivo como texto do campo.
			part := parseFormPart(content[1:], false)
			field.ContentType = part.contentType
			warn.add("O campo %s leria o valor do arquivo %s, que o Resqui não abre: o campo ficou vazio.", quoteForWarning(name), quoteForWarning(part.value))

		default:
			part := parseFormPart(content, false)
			field.Value = part.value
			field.ContentType = part.contentType
			if part.hasFilename {
				// Com `;filename=`, o curl manda o texto como se fosse um
				// arquivo; o servidor o veria como upload.
				warn.add("O campo %s manda o texto como um arquivo (;filename=), o que o Resqui não reproduz: ficou um campo de texto.", quoteForWarning(name))
			}
		}
		fields = append(fields, field)
	}
	return fields
}

func truncate(s string, maxLen int) string {
	if utf8.RuneCountInString(s) <= maxLen {
		return s
	}
	return string([]rune(s)[:maxLen]) + "…"
}

// formPart é o conteúdo de um `-F` depois de separado dos atributos.
type formPart struct {
	value string
	// contentType é o `;type=`, o Content-Type da parte.
	contentType string
	// multiFile: havia uma lista `@a,b`.
	multiFile bool
	// hasFilename: havia um `;filename=`, o nome com que o curl envia a parte.
	hasFilename bool
}

// parseFormPart separa o valor de um `-F` dos atributos que o curl aceita
// depois dele (`;type=`, `;filename=`, `;headers=`, `;encoder=`). O valor
// acaba no primeiro `;` — ou na primeira `,`, numa lista de arquivos —, a não
// ser que venha entre aspas duplas.
func parseFormPart(s string, fileList bool) formPart {
	var p formPart
	isEnd := func(c byte) bool { return c == ';' || (fileList && c == ',') }

	s = strings.TrimLeft(s, " \t")
	var rest string
	p.value, rest = readFormWord(s, isEnd)

	inType := false
	for strings.HasPrefix(rest, ";") {
		rest = strings.TrimLeft(rest[1:], " \t")
		var w string
		switch {
		case !inType && p.contentType == "" && hasPrefixFold(rest, "type="):
			w, rest = readFormWord(rest[len("type="):], isEnd)
			p.contentType = strings.TrimSpace(w)
			inType = true
		case hasPrefixFold(rest, "filename="), hasPrefixFold(rest, "headers="),
			hasPrefixFold(rest, "encoder="):
			// O nome com que o arquivo é enviado e os headers da parte não têm
			// onde morar num campo do Resqui.
			p.hasFilename = p.hasFilename || hasPrefixFold(rest, "filename=")
			_, rest = readFormWord(rest[strings.IndexByte(rest, '=')+1:], isEnd)
			inType = false
		case inType:
			// Depois de `type=`, um `;x=y` desconhecido é parâmetro do tipo:
			// `type=text/plain;charset=utf-8`.
			w, rest = readFormWord(rest, isEnd)
			p.contentType += ";" + strings.TrimSpace(w)
		default:
			_, rest = readFormWord(rest, isEnd)
		}
	}
	p.multiFile = strings.HasPrefix(rest, ",")
	return p
}

func hasPrefixFold(s, prefix string) bool {
	_, ok := cutPrefixFold(s, prefix)
	return ok
}

// readFormWord lê uma palavra do conteúdo de um `-F`: entre aspas duplas,
// com `\"` e `\\` como escapes, ou solta, até o caractere de fim.
func readFormWord(s string, isEnd func(byte) bool) (w, rest string) {
	if strings.HasPrefix(s, `"`) {
		var b strings.Builder
		i := 1
		for i < len(s) && s[i] != '"' {
			if s[i] == '\\' && i+1 < len(s) && (s[i+1] == '"' || s[i+1] == '\\') {
				i++
			}
			b.WriteByte(s[i])
			i++
		}
		if i < len(s) {
			i++ // a aspa que fecha
			for i < len(s) && !isEnd(s[i]) {
				i++
			}
			return b.String(), s[i:]
		}
		// Aspa que não fecha: o curl trata como texto comum.
	}
	i := 0
	for i < len(s) && !isEnd(s[i]) {
		i++
	}
	return strings.TrimRight(s[:i], " \t"), s[i:]
}

// parseRawMultipart abre um corpo multipart que já veio montado no
// comando e devolve os campos. O conteúdo de uma parte de arquivo é
// descartado: os arquivos do Resqui moram num depósito próprio, que o
// importador não alimenta.
func parseRawMultipart(body, contentType string, warn *warnings) ([]collection.BodyField, bool) {
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil || params["boundary"] == "" {
		return nil, false
	}
	reader := multipart.NewReader(strings.NewReader(body), params["boundary"])

	var fields []collection.BodyField
	for {
		part, err := reader.NextRawPart()
		if err == io.EOF {
			break
		}
		if err != nil || len(fields) >= maxFields {
			return nil, false
		}
		name := part.FormName()
		field := collection.BodyField{Key: name, Type: collection.FieldText, Enabled: true}

		if fileName := part.FileName(); fileName != "" {
			field.Type = collection.FieldFile
			field.ContentType = part.Header.Get("Content-Type")
			field.Description = "arquivo original: " + truncate(fileName, 200)
			warn.add("O campo %s envia o arquivo %s: escolha o arquivo no campo (o conteúdo que veio no comando não foi guardado).", quoteForWarning(name), quoteForWarning(fileName))
		} else {
			// O corpo inteiro já passou pelo teto de Parse; a parte é menor.
			val, err := io.ReadAll(part)
			if err != nil {
				return nil, false
			}
			field.Value = strings.ToValidUTF8(string(val), "\uFFFD")
			field.ContentType = part.Header.Get("Content-Type")
		}
		fields = append(fields, field)
	}
	if len(fields) == 0 {
		return nil, false
	}
	return fields, true
}

// parseGraphQLBody reconhece um corpo JSON que é uma operação GraphQL: um
// objeto com `query` em texto e, no máximo, `variables` e `operationName`.
//
// O Postman para por aí. Aqui a consulta precisa também ter cara de GraphQL,
// porque `{"query": "sapatos"}` é o corpo de muita API de busca, e abrir o
// editor de GraphQL para ela seria um palpite errado apresentado como certeza.
func parseGraphQLBody(text string) (*collection.GraphQLBody, bool) {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &doc); err != nil {
		return nil, false
	}
	var g collection.GraphQLBody
	for key, val := range doc {
		switch key {
		case "query":
			if json.Unmarshal(val, &g.Query) != nil {
				return nil, false
			}
		case "operationName":
			var name *string
			if json.Unmarshal(val, &name) != nil {
				return nil, false
			}
			if name != nil {
				g.OperationName = *name
			}
		case "variables":
			trimmed := strings.TrimSpace(string(val))
			if trimmed == "null" {
				continue
			}
			if !strings.HasPrefix(trimmed, "{") {
				return nil, false
			}
			// Fica o texto como veio: é nele que as {{variáveis}} são
			// resolvidas antes do envio.
			g.Variables = trimmed
		default:
			return nil, false
		}
	}

	query := strings.TrimSpace(g.Query)
	for _, prefix := range []string{"{", "query", "mutation", "subscription", "fragment", "#"} {
		if strings.HasPrefix(query, prefix) {
			return &g, true
		}
	}
	return nil, false
}
