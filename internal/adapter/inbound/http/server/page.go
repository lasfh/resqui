package server

import (
	"io/fs"
	"net"
	"net/http"
	"strings"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// spaHandler serve os arquivos do frontend, caindo em index.html para as
// rotas do lado do cliente.
func (s *Server) spaHandler() http.Handler {
	files := http.FileServer(http.FS(s.assets))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/")
		if path == "" {
			path = "index.html"
		}
		if _, err := fs.Stat(s.assets, path); err != nil {
			path = "index.html"
			r = r.Clone(r.Context())
			r.URL.Path = "/"
		}
		if path == "index.html" {
			s.serveIndex(w, r)
			return
		}
		files.ServeHTTP(w, r)
	})
}

// serveIndex entrega o index.html estático, sem nenhum token ou script inline.
//
// A autenticação da interface acontece por cookie HttpOnly (navegador) ou por
// sessão efêmera entregue via postMessage (iframe do VS Code). Assim o HTML
// não carrega credenciais e a CSP pode bloquear qualquer script inline.
func (s *Server) serveIndex(w http.ResponseWriter, r *http.Request) {
	html, err := fs.ReadFile(s.assets, "index.html")
	if err != nil {
		s.log.ErrorContext(r.Context(), "não foi possível ler o index.html embutido", "error", err)
		l := i18n.FromContext(r.Context())
		w.Header().Set("Content-Language", string(l))
		w.Header().Add("Vary", "Accept-Language")
		http.Error(w, i18n.T(l, "interface indisponível"), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", contentSecurityPolicy(r.Host, s.cfg.FrameAncestors))
	if len(s.cfg.FrameAncestors) == 0 {
		// Para os navegadores que ainda não leem frame-ancestors. Com a
		// moldura liberada ele sai: só sabe dizer DENY ou SAMEORIGIN, e o
		// Chromium o ignora ao lado de um frame-ancestors de qualquer jeito.
		w.Header().Set("X-Frame-Options", "DENY")
	}
	if _, err := w.Write(html); err != nil {
		s.log.DebugContext(r.Context(), "falha ao escrever a página", "error", err)
	}
}

// contentSecurityPolicy monta a Content-Security-Policy da interface.
//
// A página mostra conteúdo que vem de fora — corpos de resposta e descrições
// em Markdown de coleções importadas. A política é a segunda linha de defesa:
//
//   - script só do próprio binário (script-src 'self'), sem nenhum inline;
//   - conexões só com o próprio resqui;
//   - frame-ancestors 'none': outra página não consegue emoldurar a interface e
//     conduzir cliques nela. A exceção é quem a embute de propósito
//     (Config.FrameAncestors), e só ela entra na lista.
//
// Imagem, estilo, fonte e mídia de fora ficam liberados de propósito: a prévia
// de uma resposta HTML é um iframe srcdoc, que herda esta política, e sem isso
// ela deixaria de carregar o que a página de verdade carrega.
func contentSecurityPolicy(host string, ancestors []string) string {
	connections := "'self'"
	if h := hostDeSocket(host); h != "" {
		// 'self' já cobre ws:// na mesma origem nos navegadores atuais; a
		// forma explícita é para os que ainda não fazem essa equivalência.
		connections += " ws://" + h + " wss://" + h
	}
	return strings.Join([]string{
		"default-src 'self'",
		"script-src 'self'",
		"connect-src " + connections,
		"style-src 'self' 'unsafe-inline' http: https:",
		"img-src 'self' data: blob: http: https:",
		"font-src 'self' data: http: https:",
		"media-src 'self' data: blob: http: https:",
		"object-src 'none'",
		"base-uri 'none'",
		"form-action 'self'",
		frameAncestors(ancestors),
	}, "; ")
}

// frameAncestors escreve a diretiva: 'none' quando ninguém pode emoldurar.
func frameAncestors(ancestors []string) string {
	if len(ancestors) == 0 {
		return "frame-ancestors 'none'"
	}
	return "frame-ancestors " + strings.Join(ancestors, " ")
}

// hostDeSocket devolve o Host da requisição se ele puder entrar numa política
// como está, ou vazio. O valor vem de um header: só passa o que é nome ou IPv4
// com porta numérica, para que nada ali consiga acrescentar uma diretiva. IPv6
// fica de fora porque a gramática da política não tem como escrevê-lo.
func hostDeSocket(host string) string {
	name, port, err := net.SplitHostPort(host)
	if err != nil {
		name, port = host, ""
	}
	if name == "" {
		return ""
	}
	for _, c := range name {
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '.' && c != '-' {
			return ""
		}
	}
	for _, c := range port {
		if c < '0' || c > '9' {
			return ""
		}
	}
	return host
}
