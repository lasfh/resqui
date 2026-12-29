package middleware

import "net/http"

// SecurityHeaders põe em toda resposta os headers que não dependem do que
// está sendo servido.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// O tipo declarado é o que vale: um JSON de resposta nunca deve ser
		// reinterpretado como HTML por um navegador prestativo.
		w.Header().Set("X-Content-Type-Options", "nosniff")
		// Fora do loopback o token vai na URL da interface; sem isto, clicar
		// num link de uma descrição o entregaria ao site de destino no Referer.
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}
