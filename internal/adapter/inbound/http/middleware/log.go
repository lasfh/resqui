package middleware

import (
	"log/slog"
	"net/http"
	"strings"
)

// Logging registra, em nível de depuração, cada pedido à API: o método e o
// caminho, com o segmento secreto trocado (ver redactPathForLog). A consulta da
// URL não vai para o log, e com ela o ?token=.
//
// É o middleware mais de dentro: só vê o pedido que passou pelo Host, pela
// origem e pelo token. Sem logger nada é registrado.
func Logging(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if log == nil {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				log.DebugContext(r.Context(), "requisição", "method", r.Method, "path", redactPathForLog(r.URL.Path))
			}
			next.ServeHTTP(w, r)
		})
	}
}

// PendingOAuthPrefix é o começo das rotas que levam o state de OAuth 2.0 no
// caminho.
const PendingOAuthPrefix = "/api/oauth2/pending/"

// secretPrefixes são os começos de caminho cujo segmento seguinte é uma
// credencial e não pode ir para o log: o state de uma autorização pendente é o
// que protege a rota de retorno, e quem o lesse no log poderia entregar a ela
// um code seu enquanto ele vale.
var secretPrefixes = []string{PendingOAuthPrefix}

// redactPathForLog troca por ••• o segmento secreto do caminho, mantendo o
// resto, que é o que diz qual rota foi chamada.
func redactPathForLog(path string) string {
	for _, prefix := range secretPrefixes {
		rest, ok := strings.CutPrefix(path, prefix)
		if !ok {
			continue
		}
		if _, after, hasSlash := strings.Cut(rest, "/"); hasSlash {
			return prefix + "•••/" + after
		}
		if rest == "" {
			return path
		}
		return prefix + "•••"
	}
	return path
}
