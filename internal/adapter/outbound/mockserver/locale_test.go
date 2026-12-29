package mockserver

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

// O erro do mock vai para quem o consome: segue o Accept-Language do pedido,
// e sem ele sai em pt-BR, como antes. O campo do JSON não muda.
func TestServerExplainsInRequestLocale(t *testing.T) {
	base := testServer(t, []*dommock.Mock{mk("listar", "GET", "/pedidos", 200, "[]")})
	cases := []struct {
		acceptLanguage, want string
	}{
		{"", "nenhum mock casa com GET /nao-existe"},
		{"en-US,en;q=0.9", "no mock matches GET /nao-existe"},
		{"es-MX", "ningún mock coincide con GET /nao-existe"},
		{"fr", "no mock matches GET /nao-existe"},
	}
	for _, c := range cases {
		req, err := http.NewRequest(http.MethodGet, base+"/nao-existe", nil)
		if err != nil {
			t.Fatal(err)
		}
		if c.acceptLanguage != "" {
			req.Header.Set("Accept-Language", c.acceptLanguage)
		}
		// Sem conexão guardada para depois: o próximo teste do pacote sobe
		// outro servidor na mesma porta, e um POST dele que pegasse esta
		// conexão do pool falaria com um servidor já fechado.
		req.Close = true
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var body struct {
			Error string `json:"error"`
		}
		err = json.NewDecoder(resp.Body).Decode(&body)
		resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if body.Error != c.want {
			t.Errorf("Accept-Language %q: error = %q, want %q", c.acceptLanguage, body.Error, c.want)
		}
	}
}

// Os erros de Apply chegam à interface pela API, que os traduz pelo
// i18n.Localize; o Error() é o de sempre.
func TestApplyErrorsAreLocalized(t *testing.T) {
	m := NewManager("127.0.0.1", nil, nil)
	err := m.Apply(dommock.MockConfig{Enabled: true})
	if err == nil || err.Error() != "informe a coleção que o mock deve servir" {
		t.Fatalf("err = %v", err)
	}
	if got := i18n.Localize(err, i18n.En); got != "provide the collection the mock should serve" {
		t.Errorf("en = %q", got)
	}
	if got := i18n.Localize(err, i18n.Es); got != "indica la colección que el mock debe servir" {
		t.Errorf("es = %q", got)
	}
}
