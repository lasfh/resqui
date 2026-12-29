package middleware

import (
	"net"
	"net/http"
	"strings"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// HostCheck barra DNS rebinding, em que um domínio controlado pelo atacante
// passa a resolver para 127.0.0.1 e o navegador o trata como mesma origem.
//
// O ataque precisa de um *nome* que o atacante controle; um IP literal não pode
// ser reapontado. Por isso a regra é aceitar endereços numéricos e os nomes
// locais conhecidos, recusando qualquer outro nome.
//
// extraHosts são os nomes aceitos além de localhost e dos IPs literais, sem
// distinguir maiúsculas. A lista é lida uma vez, aqui: tem de estar pronta
// quando o servidor monta a cadeia.
func HostCheck(extraHosts []string) func(http.Handler) http.Handler {
	allowed := map[string]bool{"localhost": true, "": true}
	for _, h := range extraHosts {
		allowed[strings.ToLower(strings.TrimSpace(h))] = true
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			host := r.Host
			if h, _, err := net.SplitHostPort(host); err == nil {
				host = h
			}
			host = strings.ToLower(strings.Trim(host, "[]"))

			if allowed[host] || net.ParseIP(host) != nil {
				next.ServeHTTP(w, r)
				return
			}
			handler.WriteLocalizedError(w, r, http.StatusMisdirectedRequest,
				i18n.Errorf("host não reconhecido: %s (use localhost ou o endereço IP)", host))
		})
	}
}
