package mockserver

import "testing"

// Garante que Path remove host e porta mesmo sem esquema nem credencial,
// evitando que `{{host}}:8080/x` vire `/:8080/x` (interpretado como variável).
func TestPathStripsHostAndPortWithoutScheme(t *testing.T) {
	cases := map[string]string{
		"{{base}}:8080/ws/login":       "/ws/login",
		"{{host}}:{{port}}/ws/login":   "/ws/login",
		"{{base}}:8080?x=1":            "/",
		"{{base}}:id/x":                "/:id/x",
		"{{base}}/:id":                 "/:id",
		"intranet.corp:8443/ws/login":  "/ws/login",
		"VAZOU.intranet.corp/ws/login": "/ws/login",
		"localhost:3000/ws/login#x":    "/ws/login",
		"localhost:{{port}}/ws/login":  "/ws/login",
		"localhost/ws":                 "/ws",
		"[::1]:8080/ws/login":          "/ws/login",
		"api.exemplo.com":              "/",
		"pedidos/1":                    "/pedidos/1",
		":id/x":                        "/:id/x",
		"/x/{{id}}":                    "/x/{{id}}",
	}
	for url, want := range cases {
		if got := Path(url); got != want {
			t.Errorf("Path(%q) = %q, want %q", url, got, want)
		}
	}
}
