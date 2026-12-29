package network

import (
	"net/netip"
	"testing"
)

func TestLocalNetworkIPs(t *testing.T) {
	t.Parallel()
	ips := LocalNetworkIPs()
	seen := make(map[string]struct{}, len(ips))
	sawV6 := false
	for _, s := range ips {
		ip, err := netip.ParseAddr(s)
		if err != nil {
			t.Fatalf("LocalNetworkIPs retornou endereço inválido %q: %v", s, err)
		}
		if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() {
			t.Errorf("LocalNetworkIPs incluiu endereço inesperado: %s", s)
		}
		if _, dup := seen[s]; dup {
			t.Errorf("LocalNetworkIPs retornou endereço duplicado: %s", s)
		}
		seen[s] = struct{}{}
		if ip.Is4() && sawV6 {
			t.Errorf("LocalNetworkIPs não ordenou IPv4 antes de IPv6: %v", ips)
		}
		if ip.Is6() {
			sawV6 = true
		}
	}
}
