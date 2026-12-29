package mock

import (
	"strings"
	"testing"
)

func TestValidateMockProxyURL(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		url     string
		wantErr bool
	}{
		{"vazia", "", false},
		{"espacos", "   ", false},
		{"http valido", "http://localhost:3000/api", false},
		{"https valido", "https://api.exemplo.com", false},
		{"esquema invalido", "ftp://api.exemplo.com", true},
		{"sem esquema", "api.exemplo.com", true},
		{"sem host", "http:///api", true},
		{"com controle", "http://api.exemplo.com\n", true},
		{"longa demais", "https://a.com/" + strings.Repeat("x", MaxMockProxyURLBytes), true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			err := ValidateMockProxyURL(c.url)
			if (err != nil) != c.wantErr {
				t.Fatalf("ValidateMockProxyURL(%q) err = %v, querErr = %v", c.url, err, c.wantErr)
			}
		})
	}
}
