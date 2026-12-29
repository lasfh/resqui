package mockserver

import (
	"context"
	"net/http"
	"net/http/httputil"
	neturl "net/url"
	"strings"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// UseProxyTransport define o http.RoundTripper usado pelo proxy fallback do
// servidor mock. Em produção, recebe httpclient.OutboundTransport() para que a
// trava anti-SSRF também proteja o proxy contra alcançar a própria API.
func (m *Manager) UseProxyTransport(tr http.RoundTripper) {
	m.mu.Lock()
	m.proxyTransport = tr
	m.mu.Unlock()
}

func (m *Manager) proxyRoundTripper() http.RoundTripper {
	m.mu.Lock()
	tr := m.proxyTransport
	m.mu.Unlock()
	if tr != nil {
		return tr
	}
	return http.DefaultTransport
}

// forwardProxyFallback repassa para o upstream configurado uma requisição
// que não casou com nenhum mock nem serviço da coleção.
func (m *Manager) forwardProxyFallback(w http.ResponseWriter, r *http.Request, target *neturl.URL, locale i18n.Locale, s *server) {
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	if s != nil {
		s.streams.enter()
		defer s.streams.leave()
		stop := context.AfterFunc(s.portLife, func() {
			cancel()
			_ = http.NewResponseController(w).SetReadDeadline(time.Unix(1, 0))
		})
		defer stop()
	}
	r = r.WithContext(ctx)

	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.Host = target.Host
			for name := range pr.Out.Header {
				if strings.HasPrefix(http.CanonicalHeaderKey(name), resquiPrefix) {
					delete(pr.Out.Header, name)
				}
			}
			filterProxyAcceptEncoding(pr.Out.Header)
		},
		Transport: m.proxyRoundTripper(),
		ModifyResponse: func(resp *http.Response) error {
			deleteCORS(resp.Header)
			writeCORS(resp.Header)
			resp.Header.Set(MockHeader, "proxy")
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, req *http.Request, err error) {
			if p := portDownError(s); p != nil {
				releaseRequest(w, req)
				writeCORS(w.Header())
				text := http.StatusText(errorStatus(p))
				if p.Message != nil {
					text = p.Message(locale)
				}
				m.writeJSONError(w, errorStatus(p), map[string]any{
					"error":  text,
					"origem": "resqui/mock",
				})
				return
			}
			if req.Context().Err() != nil {
				return
			}
			writeCORS(w.Header())
			m.writeJSONError(w, http.StatusBadGateway, map[string]any{
				"error":  i18n.T(locale, "falha ao encaminhar para o proxy do mock: %s", firstLine(err.Error())),
				"origem": "resqui/mock",
			})
		},
		ErrorLog: m.proxyLogger(),
	}
	proxy.ServeHTTP(w, r)
}

// filterProxyAcceptEncoding remove codificações sem decodificador no
// inspetor (como br e zstd) para que o upstream responda em gzip/deflate ou
// texto puro. Quando nada sobra, apaga o header e deixa o http.Transport
// negociar gzip e descomprimir automaticamente.
func filterProxyAcceptEncoding(h http.Header) {
	values := h.Values("Accept-Encoding")
	if len(values) == 0 {
		return
	}
	var kept []string
	for _, line := range values {
		for _, item := range strings.Split(line, ",") {
			item = strings.TrimSpace(item)
			name, _, _ := strings.Cut(item, ";")
			switch strings.ToLower(strings.TrimSpace(name)) {
			case "gzip", "x-gzip", "deflate", "identity":
				kept = append(kept, item)
			}
		}
	}
	if len(kept) == 0 {
		h.Del("Accept-Encoding")
		return
	}
	h.Set("Accept-Encoding", strings.Join(kept, ", "))
}

func parseProxyURL(enabled bool, raw string) (bool, *neturl.URL) {
	if !enabled {
		return false, nil
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false, nil
	}
	u, err := neturl.Parse(raw)
	if err != nil {
		return false, nil
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || u.Host == "" {
		return false, nil
	}
	return true, u
}
