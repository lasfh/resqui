package httpclient

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/htmlindex"
	"golang.org/x/text/transform"
)

// decodedBody é o corpo da resposta pronto para o frontend.
type decodedBody struct {
	Text string
	// Base64 indica que Text é o conteúdo codificado, por não ser texto.
	Base64 bool
	// Charset nomeia a codificação de origem quando houve conversão para UTF-8,
	// para que a interface possa dizer de onde o texto veio.
	Charset string
}

// decodeBody transforma os bytes da resposta em algo exibível.
//
// A maioria das APIs responde em UTF-8 e o caminho é direto. Mas serviços mais
// antigos ainda respondem em ISO-8859-1 ou Windows-1252, e tratá-los como
// binário esconderia uma resposta perfeitamente legível.
func decodeBody(raw []byte, contentType string) decodedBody {
	if utf8.Valid(raw) {
		return decodedBody{Text: string(raw)}
	}

	// O charset declarado no cabeçalho é a informação mais confiável.
	if name := charsetFromContentType(contentType); name != "" {
		if text, ok := decodeCharset(raw, name); ok {
			return decodedBody{Text: text, Charset: name}
		}
	}

	// Sem charset declarado, um tipo textual ainda merece uma tentativa.
	// Windows-1252 é o palpite dos navegadores e cobre o Latin-1 na prática.
	if isTextual(contentType) {
		if text, ok := decodeCharset(raw, "windows-1252"); ok {
			return decodedBody{Text: text, Charset: "windows-1252"}
		}
	}

	return decodedBody{Text: base64.StdEncoding.EncodeToString(raw), Base64: true}
}

// charsetFromContentType extrai o parâmetro charset, ignorando UTF-8 (que já
// teria passado na validação) e cabeçalhos malformados.
func charsetFromContentType(contentType string) string {
	if contentType == "" {
		return ""
	}
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		// Cabeçalhos quebrados são comuns; tenta achar o charset na marra.
		if i := strings.Index(strings.ToLower(contentType), "charset="); i >= 0 {
			value := contentType[i+len("charset="):]
			value = strings.Trim(strings.Split(value, ";")[0], ` "'`)
			return normalizeCharset(value)
		}
		return ""
	}
	return normalizeCharset(params["charset"])
}

func normalizeCharset(name string) string {
	name = strings.TrimSpace(strings.ToLower(name))
	if name == "" || name == "utf-8" || name == "utf8" {
		return ""
	}
	return name
}

// decodeCharset converte raw para UTF-8. O segundo retorno é falso quando a
// codificação é desconhecida ou o resultado continua não sendo texto válido.
func decodeCharset(raw []byte, name string) (string, bool) {
	enc, err := htmlindex.Get(name)
	if err != nil || enc == encoding.Nop {
		return "", false
	}
	out, err := io.ReadAll(transform.NewReader(bytes.NewReader(raw), enc.NewDecoder()))
	if err != nil || !utf8.Valid(out) {
		return "", false
	}
	// Um decodificador que só produziu caracteres de substituição não ajudou.
	if bytes.Contains(out, []byte("�")) {
		return "", false
	}
	return string(out), true
}

// isTextual reconhece os tipos cujo corpo se espera legível.
func isTextual(contentType string) bool {
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		mediaType = strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	}
	if mediaType == "" {
		return false
	}
	if strings.HasPrefix(mediaType, "text/") {
		return true
	}
	for _, suffix := range []string{"json", "xml", "javascript", "yaml", "csv", "html", "x-www-form-urlencoded"} {
		if strings.Contains(mediaType, suffix) {
			return true
		}
	}
	return false
}
