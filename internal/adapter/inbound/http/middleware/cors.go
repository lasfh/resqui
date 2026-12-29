package middleware

import (
	"net/http"
	"slices"
)

// viteHosts são os endereços do servidor de desenvolvimento do Vite, só
// com host e porta. É a lista única das origens de desenvolvimento: o CORS e
// o socket de controle partem dela, cada um na forma que usa, e assim as
// duas liberações não têm como se desencontrar.
var viteHosts = []string{"localhost:5173", "127.0.0.1:5173"}

// DevOrigins devolve as origens do servidor de desenvolvimento
// do Vite, como o navegador as manda no header Origin
// ("http://localhost:5173"). Em produção o frontend é servido pelo próprio
// binário e é mesma origem, então não há CORS nenhum a liberar.
func DevOrigins() []string {
	origins := make([]string, len(viteHosts))
	for i, h := range viteHosts {
		origins[i] = "http://" + h
	}
	return origins
}

// DevHosts devolve as mesmas origens só com host e porta
// ("localhost:5173"), que é a forma dos padrões de origem do aperto de mão
// de um WebSocket: é com ela que se libera o Vite para o socket de controle,
// do mesmo jeito que o CORS o libera para as rotas comuns.
func DevHosts() []string {
	return slices.Clone(viteHosts)
}

// CORS libera apenas as origens do servidor de desenvolvimento, e só quando
// isso foi pedido explicitamente (allowDevOrigins). Sem essa liberação, um
// site aberto no navegador do usuário não consegue ler as respostas da API.
//
// Todo OPTIONS termina aqui, sem corpo: 204 para a origem liberada, 403 para
// qualquer outra.
func CORS(allowDevOrigins bool) func(http.Handler) http.Handler {
	origins := DevOrigins()
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			allowed := allowDevOrigins && slices.Contains(origins, origin)

			if allowed {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
				// Accept-Language leva o idioma da interface. Com um valor
				// curto e simples o navegador nem o declara no preflight; fora da
				// regra estreita do Fetch para valor seguro, declara, e sem ele
				// na lista o pedido seria barrado.
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Accept-Language, "+TokenHeader+", "+ClientHeader)
				w.Header().Set("Access-Control-Max-Age", "600")
			}
			// A resposta varia conforme a origem; sem isso um cache poderia
			// entregar a versão liberada para outra origem.
			w.Header().Add("Vary", "Origin")

			if r.Method == http.MethodOptions {
				status := http.StatusForbidden
				if allowed {
					status = http.StatusNoContent
				}
				w.WriteHeader(status)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
