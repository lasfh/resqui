package mockgen

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"
)

// A forma de um corpo JSON: as chaves, na ordem em que foram escritas, e o
// tipo de cada valor — `{"nome":"<string>","itens":[{"id":"<number>"}]}`. É o
// que o mock precisa saber do corpo do pedido sem levar nenhum valor dele.

const (
	// maxShapeDepth é até onde a forma desce; mais fundo vira "<…>".
	maxShapeDepth = 8
	// maxShape é o tamanho da forma escrita.
	maxShape = 2 << 10
	// maxShapeInput é o maior corpo lido para tirar a forma.
	maxShapeInput = 256 << 10
)

// looseRefPattern acha uma {{variável}} escrita no lugar de um valor,
// fora de aspas — `{"id": {{pedidoId}}}`, comum no Postman —, que deixa o
// texto fora do JSON.
var looseRefPattern = regexp.MustCompile(`([:\[,]\s*)\{\{([^{}"]*)\}\}`)

var errTooDeep = errors.New("forma funda demais") //i18n:keep sinal interno, nunca mostrado

// jsonShape devolve a forma de um corpo JSON; ok falso quando o texto não é
// JSON nem depois de pôr aspas nas {{referências}} soltas.
func jsonShape(text string) (string, bool) {
	text = strings.TrimSpace(text)
	if text == "" || len(text) > maxShapeInput {
		return "", false
	}
	shape, ok := readShape(text)
	if !ok {
		shape, ok = readShape(looseRefPattern.ReplaceAllString(text, `$1"{{$2}}"`))
	}
	if !ok {
		return "", false
	}
	if len(shape) > maxShape {
		shape = truncateUTF8(shape, maxShape) + " […]"
	}
	return shape, true
}

func readShape(text string) (string, bool) {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var out bytes.Buffer
	if err := writeShape(dec, &out, 0); err != nil {
		return "", false
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return "", false
	}
	return out.String(), true
}

func writeShape(dec *json.Decoder, out *bytes.Buffer, depth int) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	switch v := tok.(type) {
	case json.Delim:
		if depth >= maxShapeDepth {
			out.WriteString(`"<…>"`)
			return skipValue(dec)
		}
		if v == '{' {
			out.WriteByte('{')
			for i := 0; dec.More(); i++ {
				key, err := dec.Token()
				if err != nil {
					return err
				}
				name, _ := key.(string)
				if i > 0 {
					out.WriteByte(',')
				}
				b, _ := json.Marshal(name)
				out.Write(b)
				out.WriteByte(':')
				if err := writeShape(dec, out, depth+1); err != nil {
					return err
				}
			}
			_, err := dec.Token()
			out.WriteByte('}')
			return err
		}
		// Lista: a forma do primeiro item, que costuma ser a de todos.
		out.WriteByte('[')
		if dec.More() {
			if err := writeShape(dec, out, depth+1); err != nil {
				return err
			}
			for dec.More() {
				var rest json.RawMessage
				if err := dec.Decode(&rest); err != nil {
					return err
				}
			}
		}
		_, err := dec.Token()
		out.WriteByte(']')
		return err
	case string:
		out.WriteString(`"<string>"`)
	case json.Number:
		out.WriteString(`"<number>"`)
	case bool:
		out.WriteString(`"<boolean>"`)
	case nil:
		out.WriteString("null")
	}
	return nil
}

// graphqlStringPattern acha as strings escritas numa consulta GraphQL: as de
// bloco ("""…""") e as comuns, com escapes.
var graphqlStringPattern = regexp.MustCompile(`"""(?s:.*?)"""|"(?:[^"\\\n]|\\.)*"`)

// graphqlNumberPattern acha um número escrito como valor de argumento ou de
// campo de objeto (depois de dois-pontos): `first: 10`, `cpf: 12345678900`.
var graphqlNumberPattern = regexp.MustCompile(`(:\s*)-?[0-9][0-9.eE+-]*`)

// graphqlShape é a forma de uma consulta GraphQL: os campos, os argumentos e
// as $variáveis como estão, e os valores escritos — strings e números —
// trocados pelo tipo. É o que o mock precisa saber da consulta sem levar o
// que nela é dado da pessoa.
func graphqlShape(query string) string {
	query = graphqlStringPattern.ReplaceAllString(query, `"<string>"`)
	return graphqlNumberPattern.ReplaceAllString(query, "${1}<number>")
}

// skipValue consome o resto de um objeto ou lista já aberto.
func skipValue(dec *json.Decoder) error {
	for depth := 1; depth > 0; {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		if d, ok := tok.(json.Delim); ok {
			if d == '{' || d == '[' {
				depth++
				if depth > 10000 {
					return errTooDeep
				}
			} else {
				depth--
			}
		}
	}
	return nil
}

// A forma de um corpo que não é texto para ler: o multipart, de que vão só os
// nomes dos campos, e o binário, de que vai só o tamanho.

// maxMultipartFields é quantos nomes de campo de um multipart vão.
const maxMultipartFields = 50

// dispositionPattern acha a linha Content-Disposition de uma parte de
// multipart; fieldNamePattern, o nome do campo nela, entre aspas ou não
// (`name=token`, que alguns clientes escrevem), em qualquer posição — também
// depois do filename. O nome do arquivo não vai: o de um arquivo enviado pode
// ser um dado pessoal; só se diz que o campo traz um.
var (
	dispositionPattern = regexp.MustCompile(`(?im)^content-disposition:([^\r\n]*)\r?$`)
	fieldNamePattern   = regexp.MustCompile(`(?i);\s*name\s*=\s*(?:"([^"\r\n]*)"|([^;\s"]+))`)
	fileParamPattern   = regexp.MustCompile(`(?i);\s*filename\*?\s*=`)
)

// multipartFields reconhece um corpo multipart/form-data — a primeira linha é
// o delimitador (`--` e o boundary) e há ao menos uma parte com
// Content-Disposition — e devolve os nomes dos campos, com " (file)" nos que
// trazem arquivo. Os valores nunca saem: um campo `token` de um formulário é
// o token.
func multipartFields(body string) ([]string, bool) {
	first, _, _ := strings.Cut(strings.TrimLeft(body, "\r\n"), "\n")
	first = strings.TrimRight(first, "\r")
	if len(first) < 3 || !strings.HasPrefix(first, "--") || strings.ContainsAny(first, " \t") {
		return nil, false
	}
	matches := dispositionPattern.FindAllStringSubmatch(body, -1)
	if len(matches) == 0 {
		return nil, false
	}
	var fields []string
	for i, match := range matches {
		if i == maxMultipartFields {
			fields = append(fields, "…")
			break
		}
		// Sem nome que se leia, o campo vai como "?": o corpo continua
		// multipart, e o valor continua fora.
		name := "?"
		if n := fieldNamePattern.FindStringSubmatch(match[1]); n != nil {
			name = n[1] + n[2]
		}
		if fileParamPattern.MatchString(match[1]) {
			name += " (file)"
		}
		fields = append(fields, name)
	}
	return fields, true
}

// isBinary diz se o corpo não é texto: UTF-8 inválido ou um caractere de
// controle que texto nenhum tem (fora tab, quebras de linha e form feed). Um
// corpo assim não se limpa pela forma — não há chave nem linha para ler —, e
// por isso não vai.
func isBinary(body string) bool {
	if !utf8.ValidString(body) {
		return true
	}
	for _, r := range body {
		if r < 0x20 && r != '\t' && r != '\n' && r != '\r' && r != '\f' || r == 0x7f {
			return true
		}
	}
	return false
}
