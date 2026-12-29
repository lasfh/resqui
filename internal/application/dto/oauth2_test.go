package dto

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/domain/collection"
)

func TestOAuth2JSON(t *testing.T) {
	obtained := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	expires := obtained.Add(time.Hour)
	full := &TokenInfo{TokenType: "Bearer", Scope: "leitura escrita", ExpiresAt: &expires, ObtainedAt: obtained, HasRefreshToken: true}
	const fullJSON = `{"tokenType":"Bearer","scope":"leitura escrita","expiresAt":"2026-12-23T11:00:00Z","obtainedAt":"2026-12-23T10:00:00Z","hasRefreshToken":true}`
	const redirectURI = "http://127.0.0.1:8080/oauth2/callback"

	cases := []struct {
		name string
		v    any
		want string
	}{
		{"o token com tudo", full, fullJSON},
		{
			"o token sem escopo nem validade",
			TokenInfo{TokenType: "bearer", ObtainedAt: obtained},
			`{"tokenType":"bearer","obtainedAt":"2026-12-23T10:00:00Z","hasRefreshToken":false}`,
		},
		{"o token sem nada", TokenInfo{}, `{"tokenType":"","obtainedAt":"0001-01-01T00:00:00Z","hasRefreshToken":false}`},

		{
			"o estado sem token guardado",
			TokenState{Grant: "client_credentials", RedirectURI: redirectURI},
			`{"grant":"client_credentials","interactive":false,"redirectUri":"` + redirectURI + `","cached":false}`,
		},
		{
			"o estado com o token guardado",
			TokenState{Grant: "authorization_code_with_pkce", Interactive: true, RedirectURI: redirectURI, Cached: true, Token: full},
			`{"grant":"authorization_code_with_pkce","interactive":true,"redirectUri":"` + redirectURI + `","cached":true,"token":` + fullJSON + `}`,
		},
		{"o estado sem nada", TokenState{}, `{"grant":"","interactive":false,"redirectUri":"","cached":false}`},

		{"o token obtido", AcquiredToken{Token: full}, `{"token":` + fullJSON + `}`},
		{
			"a autorização aberta, sem token",
			AcquiredToken{AuthURL: "https://provedor.test/authorize?state=s1", State: "s1"},
			`{"authUrl":"https://provedor.test/authorize?state=s1","state":"s1"}`,
		},
		{"o token obtido sem nada", AcquiredToken{}, `{}`},

		{"a autorização à espera do navegador", AuthorizationStatus{Status: AuthStatusPending}, `{"status":"pending"}`},
		{"a autorização concluída", AuthorizationStatus{Status: AuthStatusCompleted, Token: full}, `{"status":"done","token":` + fullJSON + `}`},
		{
			"a autorização que falhou",
			AuthorizationStatus{Status: AuthStatusFailed, Error: "servidor de autorização recusou o pedido (access_denied)"},
			`{"status":"error","error":"servidor de autorização recusou o pedido (access_denied)"}`,
		},
		{"a situação sem nada", AuthorizationStatus{}, `{"status":""}`},
	}
	for _, c := range cases {
		if got := toJSON(t, c.v); got != c.want {
			t.Errorf("%s:\n     %s\nquer %s", c.name, got, c.want)
		}
	}
}

func TestOAuth2PayloadJSON(t *testing.T) {
	const full = `{"auth":{"type":"oauth2","params":{"clientId":"cliente","grant_type":"client_credentials"}},` +
		`"collectionId":"c1","environmentId":"e1","force":true}`
	var payload OAuth2Payload
	if err := json.Unmarshal([]byte(full), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Auth.Type != collection.AuthOAuth2 || payload.Auth.Param("grant_type") != "client_credentials" || payload.Auth.Param("clientId") != "cliente" {
		t.Errorf("autenticação lida = %+v", payload.Auth)
	}
	if payload.CollectionID != "c1" || payload.EnvironmentID != "e1" || !payload.Force {
		t.Errorf("corpo lido = %+v", payload)
	}
	if got := toJSON(t, payload); got != full {
		t.Errorf("escrito = %s\n   quer %s", got, full)
	}

	var empty OAuth2Payload
	if err := json.Unmarshal([]byte(`{}`), &empty); err != nil {
		t.Fatal(err)
	}
	if empty.Auth.Type != "" || empty.CollectionID != "" || empty.EnvironmentID != "" || empty.Force {
		t.Errorf("corpo vazio lido = %+v", empty)
	}
	if got, want := toJSON(t, empty), `{"auth":{"type":""},"collectionId":"","environmentId":"","force":false}`; got != want {
		t.Errorf("vazio escrito = %s\n         quer %s", got, want)
	}
}

func TestAuthorizationStatusConstants(t *testing.T) {
	if AuthStatusPending != "pending" || AuthStatusCompleted != "done" || AuthStatusFailed != "error" {
		t.Errorf("situações = %q, %q e %q; quer pending, done e error", AuthStatusPending, AuthStatusCompleted, AuthStatusFailed)
	}
}
