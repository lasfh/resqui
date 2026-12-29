package httpclient

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/textproto"
	"regexp"
	"strings"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// payload guarda o corpo já materializado, para poder informar Content-Length
// e devolver ao frontend exatamente o que foi enviado.
type payload struct {
	bytes  []byte
	binary bool
}

// reader devolve o corpo pronto para a requisição. É um *bytes.Reader de
// propósito: com ele o net/http preenche GetBody, e o corpo pode ser relido
// num redirecionamento 307/308 ou por quem assina a requisição.
func (p payload) reader() io.Reader {
	if len(p.bytes) == 0 {
		return nil
	}
	return bytes.NewReader(p.bytes)
}

// preview é o corpo como a tela o mostra; o binário vira um resumo no idioma
// l, porque os bytes não têm como aparecer.
func (p payload) preview(l i18n.Locale) string {
	if len(p.bytes) == 0 {
		return ""
	}
	if p.binary {
		return i18n.T(l, "<%d bytes binários>", len(p.bytes))
	}
	return string(p.bytes)
}

// builtBody é o corpo pronto para a rede junto do retrato estruturado dele.
type builtBody struct {
	payload
	contentType string
	resolved    ResolvedBody
}

var rawContentTypes = map[string]string{
	"json":       "application/json",
	"text":       "text/plain",
	"xml":        "application/xml",
	"html":       "text/html",
	"javascript": "application/javascript",
}

// buildBody materializa o corpo. writtenContentType é o primeiro Content-Type
// que a pessoa escreveu nos headers (vazio se nenhum): é ele que decide, num
// raw sem tipo, se o texto é JSON e perde os comentários.
func buildBody(b collection.Body, e expander, files map[string]File, writtenContentType string) (builtBody, error) {
	switch b.Mode {
	case collection.BodyRaw:
		content := e.expand(b.Raw)
		if shouldStripComments(b.RawType, writtenContentType, content) {
			content = stripJSONComments(content)
		}
		ct := rawContentTypes[b.RawType]
		if ct == "" {
			ct = "text/plain"
		}
		ct += "; charset=utf-8"
		return builtBody{
			payload:     payload{bytes: []byte(content)},
			contentType: ct,
			resolved:    ResolvedBody{Mode: collection.BodyRaw, Raw: content, ContentType: ct},
		}, nil

	case collection.BodyForm:
		return buildForm(b, e), nil

	case collection.BodyMultipart:
		return buildMultipart(b, e, files)

	case collection.BodyBinary:
		file, ok := files[b.FileID]
		if !ok {
			return builtBody{}, i18n.Errorf("escolha o arquivo a enviar no corpo")
		}
		// Corpo binário vai cru: sem envelope, sem nome de arquivo.
		return builtBody{
			payload:     payload{bytes: file.Content, binary: true},
			contentType: file.ContentType,
			resolved: ResolvedBody{Mode: collection.BodyBinary, ContentType: file.ContentType,
				FileID: b.FileID, FileName: file.Name},
		}, nil

	case collection.BodyGraphQL:
		return buildGraphQL(b.GraphQL, e)

	default: // none
		return builtBody{resolved: ResolvedBody{Mode: collection.BodyNone}}, nil
	}
}

// buildForm serializa um formulário urlencoded na ordem escrita, com chaves
// repetidas mantidas e espaço como %20 — o que o Postman manda. O url.Values
// do Go ordenaria os campos pelo nome e trocaria espaço por `+`; o servidor
// entenderia o mesmo, mas quem assina o corpo (OAuth 1.0) e quem compara a
// requisição com a do Postman, não.
//
// O valor de um campo é texto, e não um pedaço de URL: um `%` digitado é um
// `%` que o servidor deve receber, e por isso tudo é codificado.
func buildForm(b collection.Body, e expander) builtBody {
	const ct = "application/x-www-form-urlencoded"
	var parts []string
	resolved := ResolvedBody{Mode: collection.BodyForm, ContentType: ct}
	for _, f := range e.expandFields(b.Fields) {
		// Um formulário urlencoded não tem como carregar arquivo.
		if f.IsFile() {
			continue
		}
		parts = append(parts, encodeComponent(f.Key)+"="+encodeComponent(f.Value))
		resolved.Fields = append(resolved.Fields, ResolvedField{Name: f.Key, Value: f.Value})
	}
	return builtBody{
		payload:     payload{bytes: []byte(strings.Join(parts, "&"))},
		contentType: ct,
		resolved:    resolved,
	}
}

func buildMultipart(b collection.Body, e expander, files map[string]File) (builtBody, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	hasFile := false
	resolved := ResolvedBody{Mode: collection.BodyMultipart}

	for _, f := range e.expandFields(b.Fields) {
		if !f.IsFile() {
			part, err := createPart(w, f.Key, "", f.ContentType)
			if err != nil {
				return builtBody{}, err
			}
			if _, err := io.WriteString(part, f.Value); err != nil {
				return builtBody{}, i18n.Errorf("escrever o campo %q: %w", f.Key, err)
			}
			resolved.Fields = append(resolved.Fields, ResolvedField{
				Name: f.Key, Value: f.Value, ContentType: f.ContentType,
			})
			continue
		}
		file, ok := files[f.FileID]
		if !ok {
			return builtBody{}, i18n.Errorf("escolha o arquivo do campo %q", f.Key)
		}
		// O tipo escrito na linha vence o do arquivo guardado, como o
		// contentType de uma parte no Postman.
		contentType := f.ContentType
		if contentType == "" {
			contentType = file.ContentType
		}
		part, err := createPart(w, f.Key, file.Name, contentType)
		if err != nil {
			return builtBody{}, err
		}
		if _, err := part.Write(file.Content); err != nil {
			return builtBody{}, i18n.Errorf("escrever o campo %q: %w", f.Key, err)
		}
		hasFile = true
		resolved.Fields = append(resolved.Fields, ResolvedField{
			Name: f.Key, IsFile: true, FileID: f.FileID, FileName: file.Name, ContentType: contentType,
		})
	}

	if err := w.Close(); err != nil {
		return builtBody{}, i18n.Errorf("finalizar multipart: %w", err)
	}
	resolved.ContentType = w.FormDataContentType()
	return builtBody{
		payload:     payload{bytes: buf.Bytes(), binary: hasFile},
		contentType: resolved.ContentType,
		resolved:    resolved,
	}, nil
}

// createPart abre uma parte de multipart. filename vazio é um campo de texto.
// Não é o CreateFormFile do pacote porque ele fixaria application/octet-stream,
// perdendo o tipo real do arquivo, e não aceita tipo numa parte de texto.
func createPart(w *multipart.Writer, field, filename, contentType string) (io.Writer, error) {
	h := make(textproto.MIMEHeader)
	disposition := fmt.Sprintf(`form-data; name="%s"`, escapeQuotes(field))
	if filename != "" {
		disposition += fmt.Sprintf(`; filename="%s"`, escapeQuotes(filename))
	}
	h.Set("Content-Disposition", disposition)
	if contentType != "" {
		h.Set("Content-Type", contentType)
	}
	part, err := w.CreatePart(h)
	if err != nil {
		return nil, i18n.Errorf("montar o campo %q: %w", field, err)
	}
	return part, nil
}

// escapeQuotes protege aspas e barras no cabeçalho da parte, como faz o
// mime/multipart ao montar um Content-Disposition.
var headerEscaper = strings.NewReplacer("\\", "\\\\", `"`, "\\\"")

func escapeQuotes(s string) string { return headerEscaper.Replace(s) }

// buildGraphQL monta o JSON de uma operação GraphQL: `{query, operationName,
// variables}`, na ordem do Postman.
//
// As variáveis da operação são texto até aqui: as {{variáveis}} do Resqui são
// resolvidas dentro dele, e só então ele é lido como JSON. O Postman as insere
// cruas e manda um corpo quebrado quando o texto não é JSON; aqui isso é erro
// antes de sair, que é mais fácil de entender do que um 400 do servidor.
func buildGraphQL(g *collection.GraphQLBody, e expander) (builtBody, error) {
	const ct = "application/json"
	if g == nil {
		g = &collection.GraphQLBody{}
	}
	op := struct {
		Query         string          `json:"query"`
		OperationName string          `json:"operationName,omitempty"`
		Variables     json.RawMessage `json:"variables,omitempty"`
	}{
		Query:         e.expand(g.Query),
		OperationName: e.expand(g.OperationName),
	}
	if vars := strings.TrimSpace(e.expand(g.Variables)); vars != "" {
		if err := validateGraphQLVariables(vars); err != nil {
			return builtBody{}, err
		}
		op.Variables = json.RawMessage(vars)
	}
	if op.Query == "" && op.OperationName == "" && op.Variables == nil {
		// Uma operação vazia é corpo nenhum, como um raw vazio.
		return builtBody{contentType: ct, resolved: ResolvedBody{Mode: collection.BodyGraphQL, ContentType: ct}}, nil
	}

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	// Sem isto `<`, `>` e `&` da consulta sairiam como <, válidos mas
	// ilegíveis no painel do que foi enviado.
	enc.SetEscapeHTML(false)
	if err := enc.Encode(op); err != nil {
		return builtBody{}, i18n.Errorf("montar o corpo GraphQL: %w", err)
	}
	body := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	return builtBody{
		payload:     payload{bytes: body},
		contentType: ct,
		resolved:    ResolvedBody{Mode: collection.BodyGraphQL, Raw: string(body), ContentType: ct},
	}, nil
}

// validateGraphQLVariables confere que as variáveis resolvidas são um objeto
// JSON. A mensagem diz onde o texto quebrou, mas não repete nada dele — nem o
// texto do json.SyntaxError, que cita o caractere inesperado: ali pode estar
// o começo do valor de uma variável secreta.
func validateGraphQLVariables(text string) error {
	var v any
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		var syntaxErr *json.SyntaxError
		if errors.As(err, &syntaxErr) {
			return i18n.Errorf("as variáveis do GraphQL não são um JSON válido depois de resolver as {{variáveis}} (erro de sintaxe na posição %d)",
				syntaxErr.Offset)
		}
		return i18n.Errorf("as variáveis do GraphQL não são um JSON válido depois de resolver as {{variáveis}}")
	}
	if _, ok := v.(map[string]any); !ok && v != nil {
		return i18n.Errorf("as variáveis do GraphQL têm de ser um objeto JSON")
	}
	return nil
}

// jsonMediaType é a regra do postman-runtime para reconhecer um Content-Type JSON
// escrito à mão (application/json, application/vnd.api+json...).
var jsonMediaType = regexp.MustCompile(`^application/(\S+\+)?json`)

// shouldStripComments diz se o corpo raw perde os comentários antes de sair, nas
// mesmas condições do runtime do Postman: o tipo do raw é JSON — ou não há
// tipo e o Content-Type escrito é de JSON — e o texto tem `//` ou `/*`.
// É o que faz um corpo JSON comentado, que funciona no Postman, funcionar aqui.
func shouldStripComments(rawType, writtenContentType, text string) bool {
	if !strings.Contains(text, "//") && !strings.Contains(text, "/*") {
		return false
	}
	switch rawType {
	case "json":
		return true
	case "":
		return jsonMediaType.MatchString(strings.ToLower(strings.TrimSpace(writtenContentType)))
	default:
		return false
	}
}

// stripJSONComments remove `// ...` e `/* ... */` de um texto JSON, como a
// biblioteca strip-json-comments que o Postman usa: o que está dentro de uma
// string fica (um `"http://x"` não é comentário), a quebra de linha que
// encerra um comentário de linha fica, e o espaço que o comentário ocupava
// some. Um comentário de bloco sem fim leva o resto do texto.
func stripJSONComments(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	inString := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inString {
			b.WriteByte(c)
			switch c {
			case '\\':
				if i+1 < len(s) {
					i++
					b.WriteByte(s[i])
				}
			case '"':
				inString = false
			}
			continue
		}
		if c == '/' && i+1 < len(s) {
			switch s[i+1] {
			case '/':
				end := strings.IndexByte(s[i:], '\n')
				if end < 0 {
					return b.String()
				}
				end += i
				if s[end-1] == '\r' {
					end--
				}
				i = end - 1
				continue
			case '*':
				end := strings.Index(s[i+2:], "*/")
				if end < 0 {
					return b.String()
				}
				i += 2 + end + 1
				continue
			}
		}
		if c == '"' {
			inString = true
		}
		b.WriteByte(c)
	}
	return b.String()
}
