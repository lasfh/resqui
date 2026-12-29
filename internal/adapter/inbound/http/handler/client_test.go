package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIsMCPRequest(t *testing.T) {
	cases := []struct {
		value string
		want  bool
	}{
		{ClientMCP, true},
		{"MCP", true},
		{"Mcp", true},
		{"  mcp\t", true},
		{"", false},
		{"interface", false},
		{"mcp2", false},
		{"m cp", false},
	}
	for _, c := range cases {
		r := httptest.NewRequest(http.MethodPost, "/api/collections", nil)
		r.Header.Set(ClientHeader, c.value)
		if got := IsMCPRequest(r); got != c.want {
			t.Errorf("%s: %q = %v, quer %v", ClientHeader, c.value, got, c.want)
		}
	}

	if IsMCPRequest(httptest.NewRequest(http.MethodPost, "/api/collections", nil)) {
		t.Error("pedido sem o header foi tomado por chamada do MCP")
	}
	r := httptest.NewRequest(http.MethodPost, "/api/collections", nil)
	r.Header.Set("x-resqui-client", "mcp")
	if !IsMCPRequest(r) {
		t.Error("o header em minúsculas não foi reconhecido")
	}
	if ClientHeader != "X-Resqui-Client" || ClientMCP != "mcp" {
		t.Errorf("o header mudou: %q = %q", ClientHeader, ClientMCP)
	}
}
