package aihttp

import (
	"errors"
	"strings"
	"testing"
)

func TestCheckLocalBase(t *testing.T) {
	accepted := []string{
		"http://127.0.0.1:11434",
		"http://127.0.0.1:1234/",
		"http://[::1]:1234",
		"http://localhost:1",
		"https://localhost:65535",
	}
	for _, b := range accepted {
		if _, err := CheckLocalBase(b); err != nil {
			t.Errorf("CheckLocalBase(%q) = %v", b, err)
		}
	}
	rejected := []string{
		"",
		"http://127.0.0.1",
		"http://127.0.0.1:",
		"http://127.0.0.1:0",
		"http://127.0.0.1:65536",
		"http://127.0.0.1:99999",
		"http://127.0.0.1:080",
		"http://127.0.0.1:+80",
		"http://127.1:80",
		"http://0x7f.0.0.1:80",
		"http://2130706433:80",
		"http://localhost.:80",
		"http://LOCALHOST:80",
		"http://[::ffff:127.0.0.1]:80",
		"http://[::1%25lo0]:80",
		"http://127.0.0.2:80",
		"http://0.0.0.0:11434",
		"http://192.168.0.10:11434",
		"http://127.0.0.1:1234@evil.example",
		"http://evil.example#@127.0.0.1:80",
		"http://usuario:senha-inventada@127.0.0.1:80",
		"http://127.0.0.1:80/v1",
		"http://127.0.0.1:80/%2e",
		"http://127.0.0.1:80?x=1",
		"http://127.0.0.1:80?",
		"http://127.0.0.1:80#f",
		"ftp://127.0.0.1:21",
		"127.0.0.1:11434",
		"http:127.0.0.1:80",
		"http://127.0.0.1:80\n",
		"http://localhost:1234/" + strings.Repeat("a", 200),
	}
	for _, b := range rejected {
		_, err := CheckLocalBase(b)
		if !errors.Is(err, ErrLocalBase) {
			t.Errorf("CheckLocalBase(%q) = %v, queria ErrLocalBase", b, err)
			continue
		}
		if strings.Contains(err.Error(), "evil") || strings.Contains(err.Error(), "senha") {
			t.Errorf("a recusa de %q repete o valor: %v", b, err)
		}
	}
}

func TestRouteURLFixedPathOnly(t *testing.T) {
	cases := []struct{ base, route, want string }{
		{"https://api.openai.com/v1/", "responses", "https://api.openai.com/v1/responses"},
		{"https://api.openai.com/v1", "/models", "https://api.openai.com/v1/models"},
		{"http://127.0.0.1:5000/", "v1/models", "http://127.0.0.1:5000/v1/models"},
		{"http://127.0.0.1:11434", "/api/chat", "http://127.0.0.1:11434/api/chat"},
		{"http://127.0.0.1:1234", "api/v1/models", "http://127.0.0.1:1234/api/v1/models"},
	}
	for _, c := range cases {
		got, err := RouteURL(c.base, c.route)
		if err != nil || got != c.want {
			t.Errorf("RouteURL(%q, %q) = %q, %v; queria %q", c.base, c.route, got, err, c.want)
		}
	}
	badRoutes := []string{
		"", "/", "api/", "api//chat", "../x", "api/../x", "./x", "api/./x", ".hidden",
		"api/chat?x=1", "api/chat#f", "api/%2e%2e", "qwen3:8b", "Api/Chat",
		"api/show/hf.co/usuario/Repo-GGUF:Q4_K_M", "api/chat ", "api\\chat", "api/çhat",
	}
	for _, r := range badRoutes {
		if got, err := RouteURL("http://127.0.0.1:1", r); !errors.Is(err, ErrRoute) {
			t.Errorf("RouteURL(rota %q) = %q, %v; queria ErrRoute", r, got, err)
		}
	}
	badBases := []string{"", "/v1", "ftp://x/", "http://u@x/", "http://x/?a=1", "http://x/#f", "http:x", "http://"}
	for _, b := range badBases {
		if got, err := RouteURL(b, "models"); !errors.Is(err, ErrBase) {
			t.Errorf("RouteURL(base %q) = %q, %v; queria ErrBase", b, got, err)
		}
	}
}

func TestLocalURLChecksBase(t *testing.T) {
	got, err := LocalURL("http://127.0.0.1:11434", "/api/tags")
	if err != nil || got != "http://127.0.0.1:11434/api/tags" {
		t.Errorf("LocalURL = %q, %v", got, err)
	}
	got, err = LocalURL("http://[::1]:1234/", "api/v1/models")
	if err != nil || got != "http://[::1]:1234/api/v1/models" {
		t.Errorf("LocalURL IPv6 = %q, %v", got, err)
	}
	if _, err := LocalURL("http://192.168.0.10:11434", "/api/tags"); !errors.Is(err, ErrLocalBase) {
		t.Errorf("LocalURL fora da máquina = %v, queria ErrLocalBase", err)
	}
	if _, err := LocalURL("http://127.0.0.1:11434", "/api/../x"); !errors.Is(err, ErrRoute) {
		t.Errorf("LocalURL com rota ruim = %v, queria ErrRoute", err)
	}
}

func TestIsLoopbackHostExactList(t *testing.T) {
	for _, h := range []string{"127.0.0.1", "::1", "localhost"} {
		if !IsLoopbackHost(h) {
			t.Errorf("IsLoopbackHost(%q) = false", h)
		}
	}
	for _, h := range []string{"", "127.1", "127.0.0.2", "localhost.", "LOCALHOST", "::ffff:127.0.0.1", "[::1]", "::1%lo0", "0.0.0.0"} {
		if IsLoopbackHost(h) {
			t.Errorf("IsLoopbackHost(%q) = true", h)
		}
	}
}
