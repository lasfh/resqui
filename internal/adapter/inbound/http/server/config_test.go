package server

import "testing"

// IsLoopback só aceita endereços da própria máquina (localhost e loopback
// IPv4/IPv6). Vazio, curingas, IPs de rede e demais nomes retornam false.
func TestIsLoopback(t *testing.T) {
	cases := map[string]bool{
		// A própria máquina.
		"127.0.0.1:8080":   true,
		"127.0.0.1:7378":   true,
		"127.0.0.1:0":      true,
		"127.0.0.1":        true,
		"127.8.9.10:7378":  true,
		"localhost:8080":   true,
		"localhost":        true,
		"[::1]:8080":       true,
		"[::1]":            true,
		"::1":              true,
		"::ffff:127.0.0.1": true,
		// Todas as interfaces.
		"":             false,
		":8080":        false,
		"0.0.0.0":      false,
		"0.0.0.0:8080": false,
		"0.0.0.0:7378": false,
		"::":           false,
		"[::]":         false,
		"[::]:8080":    false,
		"[::]:7378":    false,
		// A rede.
		"192.168.0.5:80":      false,
		"10.0.0.5:7378":       false,
		"[2001:db8::1]:7378":  false,
		"resqui.local:7378":   false,
		"localhost.evil:7378": false,
	}
	for addr, want := range cases {
		if got := IsLoopback(addr); got != want {
			t.Errorf("IsLoopback(%q) = %v, quer %v", addr, got, want)
		}
	}
}
