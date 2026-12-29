package script

import (
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Este arquivo é a conversão entre texto e bytes que sustenta Buffer,
// TextEncoder, TextDecoder, atob e btoa. As classes são JavaScript; a
// conversão fica em Go porque é aqui que existem UTF-8, base64 e hexadecimal
// prontos e corretos — e porque um laço em JavaScript interpretado sobre um
// megabyte de dados levaria segundos.
//
// Um texto de JavaScript é uma sequência de unidades UTF-16, e não de runas:
// por isso as funções recebem []uint16. Converter antes para string de Go
// perderia os substitutos soltos, que em "latin1" e "utf16le" são dado válido.

// encodingName reduz os apelidos que o Node aceita a um nome só. Devolve
// vazio para o que não é conhecido.
func encodingName(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "utf8", "utf-8", "unicode-1-1-utf-8":
		return "utf8"
	case "hex":
		return "hex"
	case "base64":
		return "base64"
	case "base64url":
		return "base64url"
	case "latin1", "binary", "iso-8859-1", "iso8859-1", "l1", "windows-1252", "cp1252":
		// windows-1252 difere do latin1 só na faixa 0x80–0x9F; tratá-los como
		// um só erra aspas curvas e o sinal do euro, e acerta todo o resto.
		return "latin1"
	case "ascii", "us-ascii":
		return "ascii"
	case "utf16le", "utf-16le", "ucs2", "ucs-2", "utf-16":
		return "utf16le"
	}
	return ""
}

// textToBytes codifica as unidades UTF-16 de um texto de JavaScript.
// encoding já vem normalizada por encodingName.
//
// As codificações de transporte (hex, base64) seguem a tolerância do Node: o
// que não pertence ao alfabeto é ignorado ou encerra a leitura, em vez de
// lançar. Buffer.from(texto, 'base64') nunca falha lá, e scripts contam com
// isso.
func textToBytes(units []uint16, encoding string) ([]byte, error) {
	switch encoding {
	case "utf8":
		return []byte(string(utf16.Decode(units))), nil
	case "latin1", "ascii":
		// O Node guarda o byte baixo de cada unidade nas duas — "ascii" só
		// mascara na leitura.
		out := make([]byte, len(units))
		for i, u := range units {
			out[i] = byte(u)
		}
		return out, nil
	case "utf16le":
		out := make([]byte, 2*len(units))
		for i, u := range units {
			out[2*i], out[2*i+1] = byte(u), byte(u>>8)
		}
		return out, nil
	case "hex":
		out := make([]byte, 0, len(units)/2)
		for i := 0; i+1 < len(units); i += 2 {
			if units[i] > 0x7f || units[i+1] > 0x7f {
				break
			}
			hi, ok1 := hexValue(byte(units[i]))
			lo, ok2 := hexValue(byte(units[i+1]))
			if !ok1 || !ok2 {
				break
			}
			out = append(out, hi<<4|lo)
		}
		return out, nil
	case "base64", "base64url":
		return lenientBase64(units), nil
	}
	return nil, i18n.Errorf("codificação desconhecida: %s", encoding)
}

// lenientBase64 decodifica como o Node: aceita os dois alfabetos, ignora o
// que não é do alfabeto e para no primeiro preenchimento.
func lenientBase64(units []uint16) []byte {
	clean := make([]byte, 0, len(units))
	for _, u := range units {
		if u > 0x7f {
			continue
		}
		c := byte(u)
		if c == '=' {
			break
		}
		switch {
		case c == '-':
			c = '+'
		case c == '_':
			c = '/'
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '+', c == '/':
		default:
			continue
		}
		clean = append(clean, c)
	}
	// Um caractere sozinho no fim não forma byte nenhum.
	if len(clean)%4 == 1 {
		clean = clean[:len(clean)-1]
	}
	out := make([]byte, base64.RawStdEncoding.DecodedLen(len(clean)))
	// Depois do filtro só sobra alfabeto válido; se ainda assim o
	// decodificador reclamar, vale o que ele conseguiu ler.
	n, _ := base64.RawStdEncoding.Decode(out, clean)
	return out[:n]
}

// errInvalidBytes é o erro do modo "fatal" de TextDecoder.
var errInvalidBytes = errors.New("The encoded data was not valid for encoding utf-8")

// bytesToText decodifica bytes num texto de JavaScript, devolvido como
// unidades UTF-16. Em utf8, bytes inválidos viram U+FFFD — ou erro, quando
// fatal. stripBOM remove a marca de ordem de bytes do começo, que é o que
// TextDecoder faz por padrão e Buffer.toString não faz.
func bytesToText(b []byte, encoding string, fatal, stripBOM bool) ([]uint16, error) {
	switch encoding {
	case "utf8":
		if stripBOM && len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF {
			b = b[3:]
		}
		if fatal && !utf8.Valid(b) {
			return nil, errInvalidBytes
		}
		out := make([]uint16, 0, len(b))
		for len(b) > 0 {
			r, n := utf8.DecodeRune(b)
			b = b[n:]
			out = utf16.AppendRune(out, r)
		}
		return out, nil
	case "latin1":
		out := make([]uint16, len(b))
		for i, c := range b {
			out[i] = uint16(c)
		}
		return out, nil
	case "ascii":
		out := make([]uint16, len(b))
		for i, c := range b {
			out[i] = uint16(c & 0x7f)
		}
		return out, nil
	case "utf16le":
		if stripBOM && len(b) >= 2 && b[0] == 0xFF && b[1] == 0xFE {
			b = b[2:]
		}
		out := make([]uint16, len(b)/2)
		for i := range out {
			out[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
		}
		return out, nil
	case "hex":
		return asciiToUnits(hex.EncodeToString(b)), nil
	case "base64":
		return asciiToUnits(base64.StdEncoding.EncodeToString(b)), nil
	case "base64url":
		return asciiToUnits(base64.RawURLEncoding.EncodeToString(b)), nil
	}
	return nil, i18n.Errorf("codificação desconhecida: %s", encoding)
}

func asciiToUnits(s string) []uint16 {
	out := make([]uint16, len(s))
	for i := 0; i < len(s); i++ {
		out[i] = uint16(s[i])
	}
	return out
}

// binaryBtoa implementa btoa: cada unidade do texto é um byte, e uma unidade
// acima de 0xFF não tem byte que a represente. ok falso é o
// InvalidCharacterError do navegador.
func binaryBtoa(units []uint16) (string, bool) {
	b := make([]byte, len(units))
	for i, u := range units {
		if u > 0xff {
			return "", false
		}
		b[i] = byte(u)
	}
	return base64.StdEncoding.EncodeToString(b), true
}

// binaryAtob implementa atob pelo algoritmo "forgiving-base64 decode" do
// padrão: ignora espaços, aceita a falta do preenchimento e recusa todo o
// resto. É mais rígido que Buffer.from(texto, 'base64') de propósito — é assim
// nos navegadores, e é o que os scripts testam.
func binaryAtob(units []uint16) ([]uint16, bool) {
	clean := make([]byte, 0, len(units))
	for _, u := range units {
		if u > 0x7f {
			return nil, false
		}
		switch c := byte(u); c {
		case ' ', '\t', '\n', '\f', '\r':
		default:
			clean = append(clean, c)
		}
	}
	if len(clean)%4 == 0 {
		for range 2 {
			if n := len(clean); n > 0 && clean[n-1] == '=' {
				clean = clean[:n-1]
			}
		}
	}
	if len(clean)%4 == 1 {
		return nil, false
	}
	for _, c := range clean {
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '+' || c == '/') {
			return nil, false
		}
	}
	// Os bits que sobram no último grupo são descartados, como manda o
	// padrão — e é o que o decodificador de Go faz fora do modo estrito.
	out := make([]byte, base64.RawStdEncoding.DecodedLen(len(clean)))
	n, err := base64.RawStdEncoding.Decode(out, clean)
	if err != nil {
		return nil, false
	}
	outUnits := make([]uint16, n)
	for i := range n {
		outUnits[i] = uint16(out[i])
	}
	return outUnits, true
}
