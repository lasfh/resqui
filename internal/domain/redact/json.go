package redact

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

// maxJSONDepth é o aninhamento que CleanJSON percorre. Um corpo de
// exemplo de verdade não chega perto disso; um feito para estourar a pilha cai
// no caminho de texto (WrittenBody), que não recursa.
const maxJSONDepth = 64

// errTooDeep e errInvalidShape param a leitura; nunca saem do pacote: CleanJSON
// devolve só ok falso.
var (
	errTooDeep      = errors.New("json fundo demais")  //i18n:keep sinal interno, nunca mostrado
	errInvalidShape = errors.New("json fora da forma") //i18n:keep sinal interno, nunca mostrado
)

// CleanJSON oculta o valor inteiro (incluindo objetos/listas) sob chaves
// sensíveis em um JSON válido, preservando apenas {{referências}} e a ordem
// das chaves. Strings que contêm JSON serializado também são limpas.
// Devolve ok=false quando text não é um único valor JSON válido.
func CleanJSON(text, mark string) (string, bool) {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var out bytes.Buffer
	if err := copyValue(dec, &out, mark, false, 0); err != nil {
		return "", false
	}
	// Um segundo valor depois do primeiro não é um corpo JSON.
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return "", false
	}
	return out.String(), true
}

// CleanJSONPrefix aplica CleanJSON a um JSON truncado até o último valor
// completo, evitando expor objetos aninhados sob chaves sensíveis caso caísse
// no fallback por texto. Devolve ok=false para erro de sintaxe ou não-JSON.
func CleanJSONPrefix(text, mark string) (string, bool) {
	if cleaned, ok := CleanJSON(text, mark); ok {
		return cleaned, true
	}
	if t := strings.TrimLeft(text, " \t\r\n"); t == "" || (t[0] != '{' && t[0] != '[') {
		return "", false
	}
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var out bytes.Buffer
	if err := copyValue(dec, &out, mark, false, 0); !truncatedAtEnd(err, dec, text) {
		// Erro de sintaxe no meio, ou um valor que terminou e algo depois
		// dele: não é o começo de um JSON.
		return "", false
	}
	return out.String(), true
}

// truncatedAtEnd diz se err, o erro da leitura de text por dec, é o do texto que
// acabou no meio de um valor — o corte —, e não um erro no meio.
func truncatedAtEnd(err error, dec *json.Decoder, text string) bool {
	var syntaxErr *json.SyntaxError
	switch {
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return true
	case errors.As(err, &syntaxErr):
		// O decodificador acusa "unexpected end of JSON input" quando o fim
		// chega onde ele esperava o fechamento de uma lista ou objeto (depois
		// de uma vírgula, às vezes): também é o corte.
		return strings.Trim(text[min(int(dec.InputOffset()), len(text)):], " \t\r\n,:") == ""
	}
	return false
}

// copyValue lê o próximo valor de dec e o escreve em out. secret diz que o
// valor está sob uma chave sensível e sai como a marca.
func copyValue(dec *json.Decoder, out *bytes.Buffer, mark string, secret bool, depth int) error {
	if depth > maxJSONDepth {
		return errTooDeep
	}
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	switch v := tok.(type) {
	case json.Delim:
		if secret {
			// O valor inteiro some; o que há dentro é lido e descartado.
			if err := skipUntil(dec, depth); err != nil {
				return err
			}
			writeJSONString(out, mark)
			return nil
		}
		switch v {
		case '{':
			out.WriteByte('{')
			for i := 0; dec.More(); i++ {
				key, err := dec.Token()
				if err != nil {
					return err
				}
				name, ok := key.(string)
				if !ok {
					return errInvalidShape
				}
				if i > 0 {
					out.WriteByte(',')
				}
				writeJSONString(out, name)
				out.WriteByte(':')
				if err := copyValue(dec, out, mark, SensitiveName(name), depth+1); err != nil {
					return err
				}
			}
			if _, err := dec.Token(); err != nil {
				return err
			}
			out.WriteByte('}')
		case '[':
			out.WriteByte('[')
			for i := 0; dec.More(); i++ {
				if i > 0 {
					out.WriteByte(',')
				}
				if err := copyValue(dec, out, mark, false, depth+1); err != nil {
					return err
				}
			}
			if _, err := dec.Token(); err != nil {
				return err
			}
			out.WriteByte(']')
		default:
			return errInvalidShape
		}
	case string:
		if secret && !OnlyReferences(v) {
			v = mark
		} else {
			v = cleanEmbeddedJSON(v, mark, depth)
		}
		writeJSONString(out, v)
	case json.Number:
		if secret {
			writeJSONString(out, mark)
		} else {
			out.WriteString(v.String())
		}
	case bool:
		if secret {
			writeJSONString(out, mark)
		} else if v {
			out.WriteString("true")
		} else {
			out.WriteString("false")
		}
	case nil:
		// null sob uma chave sensível não revela nada: fica.
		out.WriteString("null")
	}
	return nil
}

// cleanEmbeddedJSON limpa JSON serializado dentro de uma string (ex.: body
// de API Gateway/Lambda); truncados usam a mesma lógica de CleanJSONPrefix e
// aninhamento acima de maxJSONDepth vira mark.
func cleanEmbeddedJSON(v, mark string, depth int) string {
	t := strings.TrimSpace(v)
	if len(t) < 2 || (t[0] != '{' && t[0] != '[') {
		return v
	}
	dec := json.NewDecoder(strings.NewReader(t))
	dec.UseNumber()
	var out bytes.Buffer
	err := copyValue(dec, &out, mark, false, depth+1)
	switch {
	case errors.Is(err, errTooDeep):
		return mark
	case err == nil:
	case truncatedAtEnd(err, dec, t):
		return out.String()
	default:
		return WrittenBody(v, mark)
	}
	end := dec.InputOffset()
	if _, err := dec.Token(); errors.Is(err, io.EOF) {
		return out.String()
	}
	return out.String() + WrittenBody(t[end:], mark)
}

// skipUntil consome o resto de um objeto ou lista cujo delimitador de abertura
// já foi lido.
func skipUntil(dec *json.Decoder, depth int) error {
	nested := 1
	for nested > 0 {
		if depth+nested > maxJSONDepth {
			return errTooDeep
		}
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		if d, ok := tok.(json.Delim); ok {
			if d == '{' || d == '[' {
				nested++
			} else {
				nested--
			}
		}
	}
	return nil
}

// writeJSONString escreve s como string JSON, sem o escape de <, > e & — o
// texto é para ser lido, não posto numa página.
func writeJSONString(out *bytes.Buffer, s string) {
	out.WriteString(`"` + JSONString(s, false) + `"`)
}
