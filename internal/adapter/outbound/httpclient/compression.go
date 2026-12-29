package httpclient

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// O runner sempre escreve o Accept-Encoding da requisição, e por isso o
// net/http nunca descomprime a resposta sozinho: ele só o faz quando foi ele
// quem anunciou o gzip. Antes, um Accept-Encoding escrito à mão — comum em
// coleções copiadas do navegador — fazia o corpo comprimido chegar à tela
// como lixo. Agora gzip e deflate são desfeitos aqui, venha o header de quem
// vier, e o que não se sabe desfazer é avisado em vez de mostrado como texto.

// responseEncodings lê o Content-Encoding na ordem em que as
// codificações foram aplicadas, sem `identity`.
func responseEncodings(h http.Header) []string {
	var out []string
	for _, line := range h.Values("Content-Encoding") {
		for _, item := range strings.Split(line, ",") {
			item = strings.ToLower(strings.TrimSpace(item))
			if item != "" && item != "identity" {
				out = append(out, item)
			}
		}
	}
	return out
}

// canDecompress diz se todas as codificações têm decodificador.
func canDecompress(encodings []string) bool {
	for _, c := range encodings {
		switch c {
		case "gzip", "x-gzip", "deflate":
		default:
			return false
		}
	}
	return true
}

// encodingWarning é o aviso, no idioma l, para a resposta que veio numa
// codificação sem decodificador (br, zstd, compress...).
func encodingWarning(encodings []string, l i18n.Locale) string {
	return i18n.T(l, "a resposta veio com Content-Encoding %q, que o Resqui não sabe descomprimir: o corpo aparece como chegou",
		strings.Join(encodings, ", "))
}

// decompressedReader embrulha r com os decodificadores, da última
// codificação aplicada para a primeira. Serve ao fluxo SSE, lido aos poucos.
func decompressedReader(r io.Reader, encodings []string) (io.Reader, error) {
	for i := len(encodings) - 1; i >= 0; i-- {
		var err error
		r, err = decoderFor(r, encodings[i])
		if err != nil {
			return nil, err
		}
	}
	return r, nil
}

// decompressedStream é decompressedReader para um fluxo SSE: os
// decodificadores só são abertos na primeira leitura. Abrir já leria o
// cabeçalho do gzip, e o início do fluxo — com status e headers, que a tela
// mostra na hora — esperaria o servidor mandar o primeiro evento.
func decompressedStream(r io.Reader, encodings []string) io.Reader {
	return &lazyReader{open: func() (io.Reader, error) { return decompressedReader(r, encodings) }}
}

type lazyReader struct {
	open func() (io.Reader, error)
	r    io.Reader
	err  error
}

func (l *lazyReader) Read(p []byte) (int, error) {
	if l.r == nil && l.err == nil {
		l.r, l.err = l.open()
		if l.err != nil {
			l.err = i18n.Errorf("descomprimir o fluxo: %w", l.err)
		}
	}
	if l.err != nil {
		return 0, l.err
	}
	return l.r.Read(p)
}

// decoderFor abre um leitor para uma codificação. deflate, pelo RFC 9110,
// é zlib; mas há servidores que mandam o deflate cru, sem o envelope, e os
// navegadores aceitam os dois — aqui também.
func decoderFor(r io.Reader, encoding string) (io.Reader, error) {
	switch encoding {
	case "gzip", "x-gzip":
		return gzip.NewReader(r)
	case "deflate":
		var head [2]byte
		n, err := io.ReadFull(r, head[:])
		r = io.MultiReader(bytes.NewReader(head[:n]), r)
		if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
			return nil, err
		}
		if n == 2 && (uint16(head[0])<<8|uint16(head[1]))%31 == 0 && head[0]&0x0f == 8 {
			return zlib.NewReader(r)
		}
		return flate.NewReader(r), nil
	default:
		return nil, i18n.Errorf("codificação %q sem decodificador", encoding)
	}
}

// decompress desfaz as codificações de um corpo já lido. limit é o teto do
// resultado: um corpo comprimido pequeno pode virar gigabytes, e o que passar
// dele é cortado como uma resposta grande qualquer. inputTruncated diz que o
// corpo comprimido já chegou cortado — aí o fim inesperado do stream é a
// consequência do corte, e não defeito da resposta.
//
// Se o corpo não se descomprime, volta como veio, com o motivo no aviso, no
// idioma locale: a tela mostra os bytes e diz por quê, em vez de esconder a
// resposta.
func decompress(raw []byte, encodings []string, limit int, inputTruncated bool, locale i18n.Locale) (out []byte, truncated bool, warning string) {
	if len(encodings) == 0 || len(raw) == 0 {
		return raw, false, ""
	}
	if !canDecompress(encodings) {
		return raw, false, encodingWarning(encodings, locale)
	}
	r, err := decompressedReader(bytes.NewReader(raw), encodings)
	if err != nil {
		return raw, false, i18n.T(locale, "não foi possível descomprimir a resposta (%s): %v", strings.Join(encodings, ", "), err)
	}
	out, err = io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if len(out) > limit {
		return out, true, ""
	}
	if err != nil {
		if inputTruncated && len(out) > 0 {
			return out, true, ""
		}
		return raw, false, i18n.T(locale, "não foi possível descomprimir a resposta (%s): %v", strings.Join(encodings, ", "), err)
	}
	return out, inputTruncated, ""
}
