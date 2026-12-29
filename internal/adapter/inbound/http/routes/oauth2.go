package routes

import "github.com/lasfh/resqui/internal/adapter/inbound/http/handler/oauth2"

// registerOAuth2 registra as rotas de OAuth 2.0: obter, acompanhar e esquecer
// tokens.
func registerOAuth2(mux RouteRegistrar, h *oauth2.Handler) {
	mux.HandleFunc("POST /api/oauth2/token/status", h.Status)
	mux.HandleFunc("POST /api/oauth2/token", h.Token)
	mux.HandleFunc("DELETE /api/oauth2/token", h.Forget)
	mux.HandleFunc("GET /api/oauth2/pending/{state}", h.Pending)
	mux.HandleFunc("POST /api/oauth2/pending/{state}/paste", h.Paste)
	// O retorno do provedor fica FORA de /api: quem chama é o navegador,
	// mandado pelo provedor, sem o token da API. O state de uso único é o que
	// protege esta rota (ver internal/application/oauth2); Host e cabeçalhos de
	// segurança continuam valendo para ela como para o resto.
	mux.HandleFunc("GET /oauth2/callback", h.Callback)
}
