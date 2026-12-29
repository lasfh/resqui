package auth

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

// sentinelSecret é o valor posto em todo campo sensível dos testes de
// vazamento. Basta ele (ou uma forma derivada dele) aparecer numa saída para
// o teste falhar.
const sentinelSecret = "SEGREDO-QUE-NAO-PODE-VAZAR"

// secretForms lista os jeitos de o segredo aparecer impresso: como texto,
// em hexadecimal (%x de um []byte), em base64 (o que o usuário escreveu no
// JWT com isSecretBase64Encoded) e como a lista de bytes que o %v imprime de
// um []byte — que é como vazaria um material derivado guardado sem cuidado.
func secretForms(extras ...string) []string {
	return append([]string{
		sentinelSecret,
		hex.EncodeToString([]byte(sentinelSecret)),
		base64.StdEncoding.EncodeToString([]byte(sentinelSecret)),
		strings.Trim(fmt.Sprint([]byte(sentinelSecret)), "[]"),
	}, extras...)
}

// formatAllWays passa v por todos os caminhos de formatação que um log
// de depuração costuma usar.
func formatAllWays(v any) string {
	var b bytes.Buffer
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x"} {
		fmt.Fprintf(&b, verb+"\n", v)
	}
	if j, err := json.Marshal(v); err == nil {
		b.Write(j)
	}
	slog.New(slog.NewTextHandler(&b, nil)).Info("x", "v", v)
	slog.New(slog.NewJSONHandler(&b, nil)).Info("x", "v", v)
	return b.String()
}

// inAllLocales junta a mensagem de err em cada idioma suportado. A
// tradução remonta a frase com os argumentos guardados na criação do erro:
// um argumento que levasse o segredo apareceria ali mesmo que o português
// tivesse sido conferido.
func inAllLocales(err error) string {
	var b strings.Builder
	for _, l := range i18n.Supported() {
		b.WriteString(i18n.Localize(err, l) + "\n")
	}
	return b.String()
}

func assertNoLeak(t *testing.T, where, output string, forbidden []string) {
	t.Helper()
	for _, p := range forbidden {
		if strings.Contains(output, p) {
			// Não imprime a saída: ela contém o segredo, e o teste não pode ser
			// ele mesmo o vazamento que procura.
			t.Errorf("%s: o segredo apareceu numa saída de %d bytes", where, len(output))
			return
		}
	}
}

// TestNothingLeaksFromSchemes percorre todos os esquemas com o segredo em cada
// campo sensível e imprime de todo jeito o Signer, o esquema interno (que o
// fmt abre por reflexão, campos não exportados inclusive) e o transporte de
// Wrap — antes e depois de assinar, que é quando o material derivado (chave
// HMAC decodificada, chave privada lida, chave de assinatura do dia) existe.
func TestNothingLeaksFromSchemes(t *testing.T) {
	k := testKeys(t)
	pemRSA := pkcs8(t, k.rsa)
	pemEC := sec1(t, k.p256)
	// A chave privada vaza se aparecer o PEM ou o expoente privado.
	pemLine := strings.Split(pemRSA, "\n")[3]
	forbidden := secretForms(pemLine, k.rsa.D.String(), k.rsa.D.Text(16),
		strings.Split(pemEC, "\n")[2], k.p256.D.String())

	s := sentinelSecret
	cases := []struct {
		name, kind string
		p          Params
	}{
		{"bearer", KindBearer, Params{"token": s}},
		{"basic", KindBasic, Params{"username": "u", "password": s}},
		{"apikey no header", KindAPIKey, Params{"key": "X-Api-Key", "value": s}},
		{"apikey na query", KindAPIKey, Params{"key": "k", "value": s, "in": "query"}},
		{"digest pré-preenchido", KindDigest, Params{"username": "u", "password": s, "realm": "r", "nonce": "n", "qop": "auth"}},
		{"oauth1 HMAC", KindOAuth1, Params{"consumerKey": "ck", "consumerSecret": s, "token": s, "tokenSecret": s}},
		{"oauth1 RSA", KindOAuth1, Params{"consumerKey": "ck", "signatureMethod": "RSA-SHA256", "privateKey": pemRSA, "token": s}},
		{"oauth2", KindOAuth2, Params{"accessToken": s}},
		{"awsv4", KindAWSv4, Params{"accessKey": "AKID", "secretKey": s, "sessionToken": s, "region": "us-east-1", "service": "s3"}},
		{"awsv4 pré-assinada", KindAWSv4, Params{"accessKey": "AKID", "secretKey": s, "sessionToken": s, "addAuthDataToQuery": "true"}},
		{"hawk", KindHawk, Params{"authId": "id", "authKey": s}},
		{"ntlm", KindNTLM, Params{"username": "u", "password": s}},
		{"jwt HS com base64", KindJWT, Params{"algorithm": "HS256", "secret": base64.StdEncoding.EncodeToString([]byte(s)), "isSecretBase64Encoded": "true"}},
		{"jwt HS", KindJWT, Params{"algorithm": "HS512", "secret": s}},
		{"jwt RS", KindJWT, Params{"algorithm": "RS256", "privateKey": pemRSA}},
		{"jwt ES", KindJWT, Params{"algorithm": "ES256", "privateKey": pemEC}},
		{"edgegrid", KindEdgeGrid, Params{"clientToken": s, "accessToken": s, "clientSecret": s}},
		{"asap", KindASAP, Params{"kid": "a/b", "iss": "a", "aud": "b", "privateKey": pemRSA}},
	}
	covered := map[string]bool{KindNone: true}
	for _, tc := range cases {
		covered[tc.kind] = true
		sig := newScheme(t, tc.kind, tc.p, Options{})
		rt := sig.Wrap(nil, WrapOptions{})
		assertNoLeak(t, tc.name+" (antes de assinar)", formatAllWays(sig)+formatAllWays(sig.scheme)+formatAllWays(rt), forbidden)

		req, _ := http.NewRequest("POST", "https://api.example.com/r?a=1", strings.NewReader(`{"x":1}`))
		if err := sig.Sign(req); err != nil && tc.kind != KindNTLM {
			t.Fatalf("%s: %v", tc.name, err)
		}
		assertNoLeak(t, tc.name+" (depois de assinar)", formatAllWays(sig)+formatAllWays(sig.scheme)+formatAllWays(rt), forbidden)
	}
	for _, kind := range Kinds() {
		if !covered[kind] {
			t.Errorf("tipo %s sem caso no teste de vazamento", kind)
		}
	}
}

// TestErrorsDoNotLeakSecret: o valor recusado por New, ou o que fez Sign
// falhar, nunca volta na mensagem — ela cita o campo.
func TestErrorsDoNotLeakSecret(t *testing.T) {
	s := sentinelSecret
	forbidden := secretForms()
	for name, tc := range map[string]struct {
		kind string
		p    Params
	}{
		"bearer com quebra":             {KindBearer, Params{"token": s + "\n"}},
		"apikey com quebra":             {KindAPIKey, Params{"key": "X-Api-Key", "value": s + "\r\n"}},
		"jwt base64 inválido":           {KindJWT, Params{"algorithm": "HS256", "secret": s + "!!", "isSecretBase64Encoded": "true"}},
		"jwt chave que não é PEM":       {KindJWT, Params{"algorithm": "RS256", "privateKey": s}},
		"jwt header quebrado":           {KindJWT, Params{"algorithm": "HS256", "secret": s, "header": `{"x":"` + s}},
		"asap chave que não é PEM":      {KindASAP, Params{"kid": "a/b", "iss": "a", "aud": "b", "privateKey": s}},
		"asap claims quebrado":          {KindASAP, Params{"kid": "a/b", "iss": "a", "aud": "b", "privateKey": s, "claims": `{"` + s}},
		"oauth1 RSA com chave inválida": {KindOAuth1, Params{"consumerKey": "ck", "signatureMethod": "RSA-SHA1", "privateKey": s}},
		"awsv4 sem chave de acesso":     {KindAWSv4, Params{"secretKey": s, "sessionToken": s}},
		"hawk algoritmo inválido":       {KindHawk, Params{"authId": "id", "authKey": s, "algorithm": s}},
		"digest algoritmo inválido":     {KindDigest, Params{"username": "u", "password": s, "algorithm": s}},
		"edgegrid sem token":            {KindEdgeGrid, Params{"clientSecret": s, "maxBodySize": s}},
	} {
		_, err := New(tc.kind, tc.p, Options{})
		if err == nil {
			t.Errorf("%s: deveria falhar", name)
			continue
		}
		assertNoLeak(t, name, err.Error()+formatAllWays(err)+inAllLocales(err), forbidden)
		// Sem tradução, conferir o inglês e o espanhol seria conferir o
		// português de novo.
		if i18n.Localize(err, i18n.En) == err.Error() || i18n.Localize(err, i18n.Es) == err.Error() {
			t.Errorf("%s: a mensagem não foi traduzida", name)
		}
	}

	// Sign que precisa do corpo e não tem como relê-lo: o erro é claro e não
	// carrega nada da credencial.
	for _, kind := range []string{KindAWSv4, KindHawk, KindEdgeGrid} {
		p := map[string]Params{
			KindAWSv4:    {"accessKey": "AKID", "secretKey": s},
			KindHawk:     {"authId": "id", "authKey": s, "includePayloadHash": "true"},
			KindEdgeGrid: {"clientToken": s, "accessToken": s, "clientSecret": s},
		}[kind]
		req, _ := http.NewRequest("POST", "https://api.example.com/", io.NopCloser(strings.NewReader("corpo")))
		req.GetBody = nil
		err := newScheme(t, kind, p, Options{}).Sign(req)
		if !errors.Is(err, ErrBodyNotReplayable) {
			t.Errorf("%s sem GetBody: erro = %v", kind, err)
			continue
		}
		assertNoLeak(t, kind+" sem GetBody", err.Error()+inAllLocales(err), forbidden)
	}
}

// TestOAuth2DoesNotLeak cobre o lado do OAuth 2.0: configuração, token, chave de
// cache, gerenciador, armazenamento e os erros do servidor de autorização —
// inclusive a resposta de erro que traz um token no corpo, que é o caso que
// faria um log de "corpo inesperado" vazar.
func TestOAuth2DoesNotLeak(t *testing.T) {
	s := sentinelSecret
	forbidden := secretForms()

	cfg, err := OAuth2FromParams(Params{
		"grant_type": GrantClientCredentials, "accessTokenUrl": "https://as.example.com/token",
		"authUrl": "https://as.example.com/auth", "clientId": "cliente", "clientSecret": s,
		"username": "u", "password": s, "code_verifier": s + s + s,
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(cfg.CacheKey(), s) {
		t.Error("CacheKey expõe o segredo")
	}
	interactive := cfg
	interactive.GrantType = GrantAuthorizationCodePKCE
	authURL, verifier, err := interactive.AuthCodeURL("estado", "http://127.0.0.1:7378/cb")
	if err != nil {
		t.Fatal(err)
	}
	tok := Token{AccessToken: NewSecret(s), RefreshToken: NewSecret(s), IDToken: NewSecret(s), TokenType: "Bearer", ExpiresAt: time.Now().Add(time.Hour)}
	store := NewMemoryTokenStore()
	m := NewTokenManager(store, Options{})
	if err := m.Save(context.Background(), cfg, tok); err != nil {
		t.Fatal(err)
	}
	output := formatAllWays(cfg) + formatAllWays(&cfg) + formatAllWays(tok) +
		formatAllWays(verifier) + formatAllWays(m) + formatAllWays(store)
	assertNoLeak(t, "configuração, token e armazenamento", output, forbidden)
	// A URL de autorização leva o desafio do PKCE, derivado do verifier, mas
	// nunca o verifier: é ele que prova, na troca, quem pediu o código.
	assertNoLeak(t, "URL de autorização", authURL, forbidden)

	// Servidor de autorização que responde erro com um token no corpo, e
	// sucesso com um corpo que não é JSON: nada disso entra na mensagem.
	for name, reply := range map[string]struct {
		status int
		body   string
	}{
		"erro com token no corpo": {http.StatusBadRequest, `{"error":"invalid_client","error_description":"recusado","access_token":"` + s + `"}`},
		"corpo que não é JSON":    {http.StatusOK, `<html>` + s + `</html>`},
		"erro sem JSON":           {http.StatusInternalServerError, s},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(reply.status)
			io.WriteString(w, reply.body)
		}))
		c := cfg
		c.TokenURL = srv.URL
		_, err := NewTokenManager(NewMemoryTokenStore(), Options{}).Token(context.Background(), c)
		srv.Close()
		if err == nil {
			t.Errorf("%s: deveria falhar", name)
			continue
		}
		assertNoLeak(t, name, err.Error()+formatAllWays(err)+inAllLocales(err), forbidden)
	}
}
