package middleware

import (
	"net/http"
	"strings"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// LangQueryParam escolhe o idioma pela URL. É o caminho do WebSocket: o
// navegador não deixa pôr header nenhum no aperto de mão, e a interface manda
// o idioma como ?lang=.
const LangQueryParam = "lang"

// Locale põe no contexto do pedido o idioma de quem chamou, para as
// respostas de erro (handler.WriteLocalizedError) e para tudo que roda dentro
// do pedido (i18n.FromContext) saírem nele.
func Locale(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := i18n.WithLocale(r.Context(), requestLocale(r))
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// requestLocale segue i18n.Match: ?lang= vence Accept-Language; sem nenhum
// dos dois, o padrão é pt-BR. Idiomas não suportados caem em inglês.
func requestLocale(r *http.Request) i18n.Locale {
	if lang := r.URL.Query().Get(LangQueryParam); lang != "" {
		return i18n.Match(lang)
	}
	// Um header repetido vale como a lista das linhas unidas (RFC 9110,
	// seção 5.3); o Match limita o tamanho do que lê.
	return i18n.Match(strings.Join(r.Header.Values("Accept-Language"), ","))
}
