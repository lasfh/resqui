// Package network reúne os tipos da configuração de exposição na rede do
// Resqui. Por padrão o servidor escuta apenas em loopback (127.0.0.1); ao
// habilitar a opção na interface, o listener passa a escutar em todas as
// interfaces de rede (sem filtragem por IP).
package network

import (
	"net"
	"net/netip"
	"sort"
)

// Settings é a preferência persistida do computador para exposição na rede.
type Settings struct {
	AllowLAN bool `json:"allowLAN"`
}

// Status é o estado efetivo da exposição de rede devolvido pela API à
// interface.
type Status struct {
	AllowLAN  bool     `json:"allowLAN"`
	Available bool     `json:"available"`
	Managed   bool     `json:"managed"`
	Addresses []string `json:"addresses"`
}

// LocalNetworkIPs descobre os IPs unicast das interfaces ativas da máquina
// (exceto loopback e link-local), apenas para exibir URLs copiáveis na
// interface quando a exposição na rede está ativa.
func LocalNetworkIPs() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	seen := make(map[netip.Addr]struct{})
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var raw net.IP
			switch v := a.(type) {
			case *net.IPNet:
				raw = v.IP
			case *net.IPAddr:
				raw = v.IP
			default:
				continue
			}
			ip, ok := netip.AddrFromSlice(raw)
			if !ok {
				continue
			}
			ip = ip.Unmap()
			if !ip.IsValid() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() {
				continue
			}
			seen[ip] = struct{}{}
		}
	}
	if len(seen) == 0 {
		return nil
	}
	list := make([]netip.Addr, 0, len(seen))
	for ip := range seen {
		list = append(list, ip)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Is4() != list[j].Is4() {
			return list[i].Is4()
		}
		return list[i].Compare(list[j]) < 0
	})
	out := make([]string, len(list))
	for i, ip := range list {
		out[i] = ip.String()
	}
	return out
}
