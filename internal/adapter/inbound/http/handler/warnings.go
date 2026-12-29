package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/adapter/outbound/format/portable"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// WarningsHeader carrega os avisos de operações cuja resposta não tem campo
// próprio para eles, em JSON ASCII (\uXXXX fora do ASCII, já que headers não
// transportam UTF-8 com segurança).
const WarningsHeader = "X-Resqui-Warnings"

// Tetos para evitar cabeçalhos enormes recusados por proxies ou navegadores.
const (
	// MaxWarningsInHeader é o máximo de avisos individuais, fora o resumo.
	MaxWarningsInHeader = 100
	// maxWarningHeaderBytes é o teto do valor do header em bytes.
	maxWarningHeaderBytes = 16 << 10
)

// codeWarningsTruncated identifica o aviso de resumo quando há corte.
const codeWarningsTruncated = "warnings.truncated"

// WriteWarnings grava os avisos no WarningsHeader no idioma da requisição.
// Sempre escreve o header (mesmo vazio) para distinguir ausência de avisos de
// servidores antigos.
func WriteWarnings(w http.ResponseWriter, r *http.Request, warnings []portable.Warning) {
	l := i18n.FromContext(r.Context())
	w.Header().Set(WarningsHeader, warningsToASCII(l, portable.Localize(warnings, l)))
}

// warningsToASCII serializa os avisos para o header, cortando o que passar dos
// tetos e acrescentando um aviso, no idioma l, que diz quantos foram cortados.
func warningsToASCII(l i18n.Locale, warnings []portable.Warning) string {
	list := nonNil(warnings)
	for limit := min(len(list), MaxWarningsInHeader); ; limit /= 2 {
		part := list[:limit]
		if limit < len(list) {
			part = append(part[:limit:limit], portable.Warning{
				Code:    codeWarningsTruncated,
				Message: i18n.T(l, "mais %d aviso(s) não couberam na resposta.", len(list)-limit),
			})
		}
		text := jsonToASCII(part)
		if len(text) <= maxWarningHeaderBytes || limit == 0 {
			return text
		}
	}
}

// jsonToASCII escapa caracteres não-ASCII com \uXXXX (ou par substituto acima
// do BMP) para que o JSON possa trafegar em headers HTTP.
func jsonToASCII(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return "[]"
	}
	var b strings.Builder
	for _, r := range string(raw) {
		if r < utf8.RuneSelf {
			b.WriteRune(r)
			continue
		}
		if r > 0xFFFF {
			a, z := utf16.EncodeRune(r)
			fmt.Fprintf(&b, `\u%04x\u%04x`, a, z)
			continue
		}
		fmt.Fprintf(&b, `\u%04x`, r)
	}
	return b.String()
}

// nonNil garante [] em vez de null no JSON, reutilizando apperr.NonNilSlice.
func nonNil(warnings []portable.Warning) []portable.Warning {
	return apperr.NonNilSlice(warnings)
}
