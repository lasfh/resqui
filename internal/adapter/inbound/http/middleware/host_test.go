package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// withHost monta um pedido com o header Host dado.
func withHost(host string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	r.Host = host
	return r
}

// TestHostCheckBlocksDNSRebinding cobre o ataque em que um domínio do atacante
// passa a resolver para 127.0.0.1 e vira "mesma origem" para o navegador:
// passam localhost, os IPs literais e os nomes extras; qualquer outro nome é
// 421, e o pedido não chega à rota.
func TestHostCheckBlocksDNSRebinding(t *testing.T) {
	mw := HostCheck([]string{"resqui.local", "  Outro.Local "})
	cases := []struct {
		host     string
		allow    bool
		rejected string // o host como a mensagem o mostra
	}{
		{"localhost:8080", true, ""},
		{"localhost", true, ""},
		{"LocalHost:8080", true, ""},
		{"127.0.0.1:8080", true, ""},
		{"[::1]:8080", true, ""},
		{"[::1]", true, ""},
		{"192.168.0.10:8080", true, ""},
		{"resqui.local:8080", true, ""},
		{"RESQUI.LOCAL", true, ""},
		{"outro.local:7378", true, ""},
		{"", true, ""},
		{"attacker.example:8080", false, "attacker.example"},
		{"rebind.evil.com", false, "rebind.evil.com"},
		{"Rebind.Evil.COM:80", false, "rebind.evil.com"},
		{"localhost.evil.com", false, "localhost.evil.com"},
		{"evil-localhost", false, "evil-localhost"},
		{"resqui.local.evil.com:8080", false, "resqui.local.evil.com"},
	}
	for _, c := range cases {
		t.Run(c.host, func(t *testing.T) {
			rec, inner := serve(mw, withHost(c.host))
			if c.allow {
				if inner.calls != 1 || rec.Code != http.StatusOK {
					t.Errorf("Host %q foi recusado: status %d", c.host, rec.Code)
				}
				return
			}
			if inner.calls != 0 {
				t.Errorf("Host %q chegou à rota", c.host)
			}
			want := "host não reconhecido: " + c.rejected + " (use localhost ou o endereço IP)"
			if got := responseError(t, rec, http.StatusMisdirectedRequest, i18n.PtBR); got != want {
				t.Errorf("erro = %q, quer %q", got, want)
			}
		})
	}
}

// Sem nomes extras só passam localhost e os IPs: o nome que valeria como
// extra é recusado.
func TestHostCheckWithoutExtraHosts(t *testing.T) {
	mw := HostCheck(nil)
	if rec, inner := serve(mw, withHost("resqui.local:8080")); inner.calls != 0 || rec.Code != http.StatusMisdirectedRequest {
		t.Errorf("resqui.local sem estar na lista = %d", rec.Code)
	}
	if rec, inner := serve(mw, withHost("127.0.0.1:7378")); inner.calls != 1 {
		t.Errorf("127.0.0.1 = %d", rec.Code)
	}
}

// A recusa sai no idioma que o Locale pôs no contexto.
func TestHostCheckRejectsInRequestLocale(t *testing.T) {
	texts := map[i18n.Locale]string{
		i18n.PtBR: "host não reconhecido: rebind.evil.com (use localhost ou o endereço IP)",
		i18n.En:   "unrecognized host: rebind.evil.com (use localhost or the IP address)",
		i18n.Es:   "host no reconocido: rebind.evil.com (usa localhost o la dirección IP)",
	}
	for _, l := range locales {
		rec, _ := serve(HostCheck(nil), withLocale(withHost("rebind.evil.com"), l))
		if got := responseError(t, rec, http.StatusMisdirectedRequest, l); got != texts[l] {
			t.Errorf("em %s = %q, quer %q", l, got, texts[l])
		}
	}
}
