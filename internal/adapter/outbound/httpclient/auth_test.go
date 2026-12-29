package httpclient

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/lasfh/resqui/internal/adapter/outbound/auth"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// authVerifier recebe a requisição e o corpo e diz se a credencial confere.
type authVerifier func(r *http.Request, body []byte) error

// verifyingServer responde 200 quando a credencial confere e 401 com o
// motivo quando não; guarda o que recebeu para o teste olhar depois.
func verifyingServer(t *testing.T, verify authVerifier) (*httptest.Server, *[]receivedRequest) {
	t.Helper()
	var mu sync.Mutex
	var requests []receivedRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		requests = append(requests, receivedRequest{method: r.Method, requestURI: r.RequestURI, rawQuery: r.URL.RawQuery,
			host: r.Host, header: r.Header.Clone(), body: string(body)})
		mu.Unlock()
		if err := verify(r, body); err != nil {
			http.Error(w, err.Error(), http.StatusUnauthorized)
			return
		}
		io.WriteString(w, "ok")
	}))
	t.Cleanup(srv.Close)
	return srv, &requests
}

// fixedAuthOptions torna a assinatura reprodutível.
var fixedAuthOptions = auth.Options{
	Now:      func() time.Time { return time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC) },
	NewNonce: func() string { return "nonce-fixo" },
}

// Cada esquema de uma ida só, de ponta a ponta: o servidor refaz a conta com
// o que recebeu, as variáveis dos parâmetros são resolvidas, e o retrato do
// que foi enviado traz a credencial.
func TestRunSignsEachSinglePassScheme(t *testing.T) {
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(ecKey)
	if err != nil {
		t.Fatal(err)
	}
	pemEC := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	otherEC, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err = x509.MarshalPKCS8PrivateKey(otherEC)
	if err != nil {
		t.Fatal(err)
	}
	pemOther := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))

	jsonBody := collection.Body{Mode: collection.BodyRaw, RawType: "json", Raw: `{"n":"{{n}}"}`}
	formBody := collection.Body{Mode: collection.BodyForm, Fields: []collection.BodyField{field("a", "1 2", true), field("b", "{{n}}", true)}}
	vars := Vars{"ak": "AKIDEXEMPLO", "sk": "segredo-aws", "n": "valor", "cs": "segredo do consumidor", "u": "ana"}

	cases := []struct {
		name   string
		method string
		path   string
		body   collection.Body
		auth   collection.Auth
		verify authVerifier
		// prefix do Authorization no retrato; vazio quando a credencial vai
		// na query.
		prefix string
		// wrong troca parâmetros por valores que o servidor tem de recusar:
		// é a prova de que o verify confere alguma coisa.
		wrong map[string]string
	}{
		{
			name: "awsv4", method: "POST", path: "/recurso/a?b=2&a=1", body: jsonBody,
			auth: collection.Auth{Type: collection.AuthAWSv4, Params: map[string]string{
				"accessKey": "{{ak}}", "secretKey": "{{sk}}", "region": "sa-east-1", "service": "execute-api",
				"sessionToken": "sessao-temporaria"}},
			verify: func(r *http.Request, body []byte) error {
				if r.Header.Get("X-Amz-Security-Token") != "sessao-temporaria" {
					return fmt.Errorf("sem o token de sessão")
				}
				if !strings.Contains(r.Header.Get("Authorization"), "Credential=AKIDEXEMPLO/") {
					return fmt.Errorf("a chave de acesso não foi resolvida")
				}
				return verifySigV4(r, body, "segredo-aws")
			},
			prefix: "AWS4-HMAC-SHA256 ",
			wrong:  map[string]string{"secretKey": "outro"},
		},
		{
			name: "oauth1 no header", method: "GET", path: "/fotos?tamanho=original&arquivo=f%C3%A9rias.jpg",
			auth: collection.Auth{Type: collection.AuthOAuth1, Token: "tok-do-usuario", Params: map[string]string{
				"consumerKey": "chave", "consumerSecret": "{{cs}}", "tokenSecret": "segredo do token",
				"signatureMethod": "HMAC-SHA1", "addParamsToHeader": "true", "realm": "Fotos"}},
			verify: func(r *http.Request, body []byte) error {
				if !strings.Contains(r.Header.Get("Authorization"), `oauth_token="tok-do-usuario"`) {
					return fmt.Errorf("o token (campo plano) não foi junto: %s", r.Header.Get("Authorization"))
				}
				return verifyOAuth1(r, body, "segredo do consumidor", "segredo do token")
			},
			prefix: "OAuth ",
			wrong:  map[string]string{"consumerSecret": "outro"},
		},
		{
			name: "oauth1 no corpo", method: "POST", path: "/status", body: formBody,
			auth: collection.Auth{Type: collection.AuthOAuth1, Params: map[string]string{
				"consumerKey": "chave", "consumerSecret": "{{cs}}", "signatureMethod": "HMAC-SHA1"}},
			verify: func(r *http.Request, body []byte) error {
				if !strings.Contains(string(body), "oauth_signature=") || !strings.HasPrefix(string(body), "a=1%202&b=valor&") {
					return fmt.Errorf("os parâmetros não foram para o corpo: %s", body)
				}
				return verifyOAuth1(r, body, "segredo do consumidor", "")
			},
			wrong: map[string]string{"consumerSecret": "outro"},
		},
		{
			name: "hawk", method: "POST", path: "/recurso/1?b=1", body: jsonBody,
			auth: collection.Auth{Type: collection.AuthHawk, Params: map[string]string{
				"authId": "{{u}}", "authKey": "chave-hawk", "algorithm": "sha256", "includePayloadHash": "true",
				"extraData": "algum-dado"}},
			verify: func(r *http.Request, body []byte) error {
				if !strings.Contains(r.Header.Get("Authorization"), `id="ana"`) {
					return fmt.Errorf("authId não resolvido")
				}
				return verifyHawk(r, body, "chave-hawk")
			},
			prefix: "Hawk ",
			wrong:  map[string]string{"authKey": "outra"},
		},
		{
			name: "jwt", method: "GET", path: "/eu",
			auth: collection.Auth{Type: collection.AuthJWT, Params: map[string]string{
				"algorithm": "HS256", "secret": "segredo-jwt", "payload": `{"sub":"{{u}}","admin":true}`,
				"addTokenTo": "header", "headerPrefix": "Bearer"}},
			verify: func(r *http.Request, _ []byte) error {
				tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
				if !ok {
					return fmt.Errorf("sem Bearer")
				}
				claims, err := verifyJWTHS256(tok, "segredo-jwt")
				if err != nil {
					return err
				}
				if claims["sub"] != "ana" || claims["admin"] != true {
					return fmt.Errorf("claims = %v", claims)
				}
				return nil
			},
			prefix: "Bearer ",
			wrong:  map[string]string{"secret": "outro"},
		},
		{
			name: "jwt na query", method: "GET", path: "/eu?x=1",
			auth: collection.Auth{Type: collection.AuthJWT, Params: map[string]string{
				"algorithm": "HS256", "secret": "segredo-jwt", "payload": `{"sub":"ana"}`,
				"addTokenTo": "queryParam", "queryParamKey": "jwt"}},
			verify: func(r *http.Request, _ []byte) error {
				_, err := verifyJWTHS256(r.URL.Query().Get("jwt"), "segredo-jwt")
				return err
			},
			wrong: map[string]string{"secret": "outro"},
		},
		{
			name: "edgegrid", method: "POST", path: "/ccu/v3?x=1", body: jsonBody,
			auth: collection.Auth{Type: collection.AuthEdgeGrid, Params: map[string]string{
				"clientToken": "akab-cliente", "accessToken": "akab-acesso", "clientSecret": "segredo-edge"}},
			verify: func(r *http.Request, body []byte) error {
				return verifyEdgeGrid(r, body, "segredo-edge")
			},
			prefix: "EG1-HMAC-SHA256 ",
			wrong:  map[string]string{"clientSecret": "outro"},
		},
		{
			name: "asap", method: "GET", path: "/servico",
			auth: collection.Auth{Type: collection.AuthASAP, Params: map[string]string{
				"alg": "ES256", "iss": "emissor", "aud": "{{u}}", "kid": "emissor/chave-1", "privateKey": pemEC}},
			verify: func(r *http.Request, _ []byte) error {
				tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
				if !ok {
					return fmt.Errorf("sem Bearer")
				}
				hdr, claims, err := verifyES256(tok, &ecKey.PublicKey)
				if err != nil {
					return err
				}
				if hdr["kid"] != "emissor/chave-1" || claims["iss"] != "emissor" || claims["aud"] != "ana" {
					return fmt.Errorf("token = %v %v", hdr, claims)
				}
				return nil
			},
			prefix: "Bearer ",
			wrong:  map[string]string{"privateKey": pemOther},
		},
		{
			name: "oauth2 anexado", method: "GET", path: "/eu",
			auth: collection.Auth{Type: collection.AuthOAuth2, Params: map[string]string{"accessToken": "tok-{{u}}", "headerPrefix": ""}},
			verify: func(r *http.Request, _ []byte) error {
				// headerPrefix presente e vazio manda o token sem prefixo.
				if r.Header.Get("Authorization") != "tok-ana" {
					return fmt.Errorf("Authorization = %q", r.Header.Get("Authorization"))
				}
				return nil
			},
			prefix: "tok-",
			wrong:  map[string]string{"accessToken": "outro"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv, requests := verifyingServer(t, c.verify)
			resp := New().Run(context.Background(), Spec{
				Method: c.method, URL: srv.URL + c.path, Body: c.body, Auth: c.auth, Vars: vars,
			})
			if resp.Error != "" || resp.Status != http.StatusOK {
				t.Fatalf("status %d, erro %q, corpo %q", resp.Status, resp.Error, resp.Body)
			}
			if len(*requests) != 1 {
				t.Fatalf("%d idas; queria 1", len(*requests))
			}
			// O retrato é o que saiu: a mesma credencial que o servidor recebeu.
			sent := strings.Join(resp.Request.Headers["Authorization"], "")
			if received := (*requests)[0].header.Get("Authorization"); sent != received || !strings.HasPrefix(sent, c.prefix) {
				t.Errorf("retrato %q, recebido %q", sent, received)
			}
			if !strings.HasSuffix(resp.Request.URL, (*requests)[0].requestURI) {
				t.Errorf("URL do retrato %q, linha de requisição %q", resp.Request.URL, (*requests)[0].requestURI)
			}
			if c.body.Mode != "" && resp.Request.Body != (*requests)[0].body {
				t.Errorf("corpo do retrato %q, recebido %q", resp.Request.Body, (*requests)[0].body)
			}

			bad := c.auth
			bad.Params = maps.Clone(c.auth.Params)
			maps.Copy(bad.Params, c.wrong)
			resp = New().Run(context.Background(), Spec{
				Method: c.method, URL: srv.URL + c.path, Body: c.body, Auth: bad, Vars: vars,
			})
			if resp.Status != http.StatusUnauthorized {
				t.Errorf("com %v o servidor devia recusar; status %d", c.wrong, resp.Status)
			}
		})
	}
}

// digestServer desafia de verdade (RFC 7616 com MD5 e qop=auth): nonce
// novo a cada desafio, resposta conferida pela conta da RFC. Com stale, a
// primeira resposta assinada recebe stale=true e um nonce novo, como um
// servidor cujo nonce venceu.
type digestServer struct {
	username, password, realm string
	stale                     bool

	mu        sync.Mutex
	nonces    map[string]bool
	sentStale bool
	requests  int
	bodies    []string
	cookies   []string
	noChannel bool
}

func (s *digestServer) challenge(w http.ResponseWriter, stale bool) {
	nonce := hex.EncodeToString([]byte(fmt.Sprintf("n%d", len(s.nonces))))
	s.nonces[nonce] = true
	v := fmt.Sprintf(`Digest realm="%s", qop="auth", algorithm=MD5, nonce="%s", opaque="op"`, s.realm, nonce)
	if stale {
		v += ", stale=true"
	}
	w.Header().Set("WWW-Authenticate", v)
	http.SetCookie(w, &http.Cookie{Name: "desafio", Value: "visto", Path: "/"})
	w.WriteHeader(http.StatusUnauthorized)
}

func (s *digestServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests++
	s.cookies = append(s.cookies, r.Header.Get("Cookie"))
	authz, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Digest ")
	if !ok {
		s.challenge(w, false)
		return
	}
	p := parseQuotedPairs(authz)
	if !s.nonces[p["nonce"]] {
		s.challenge(w, false)
		return
	}
	if s.stale && !s.sentStale {
		s.sentStale = true
		delete(s.nonces, p["nonce"])
		s.challenge(w, true)
		return
	}
	want := digestResponse(s.username, s.realm, s.password, r.Method, r.RequestURI, p["nonce"], p["nc"], p["cnonce"])
	if p["uri"] != r.RequestURI || p["response"] != want || p["username"] != s.username || p["opaque"] != "op" {
		s.challenge(w, false)
		return
	}
	s.bodies = append(s.bodies, string(body))
	io.WriteString(w, "ok")
}

// Digest: o desafio é respondido dentro do transporte, o corpo vai de novo,
// stale vale uma ida a mais, o cookie do 401 chega ao jar e à ida seguinte, e
// o retrato é a ida que levou a credencial.
func TestRunDigestHandshake(t *testing.T) {
	for _, stale := range []bool{false, true} {
		t.Run(fmt.Sprintf("stale=%v", stale), func(t *testing.T) {
			s := &digestServer{username: "{{u}}", password: "s3nh@ com espaço", realm: "api@resqui", stale: stale, nonces: map[string]bool{}}
			s.username = "ana"
			srv := httptest.NewServer(s)
			t.Cleanup(srv.Close)
			jar := NewJar(nil)

			resp := New().Run(context.Background(), Spec{
				Method: "POST", URL: srv.URL + "/dados?x=1",
				Body: collection.Body{Mode: collection.BodyRaw, RawType: "text", Raw: "corpo que volta"},
				Auth: collection.Auth{Type: collection.AuthDigest, Username: "{{u}}", Password: "{{p}}"},
				Vars: Vars{"u": "ana", "p": "s3nh@ com espaço"}, Jar: jar,
			})
			if resp.Error != "" || resp.Status != http.StatusOK {
				t.Fatalf("status %d, erro %q", resp.Status, resp.Error)
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			want := 2
			if stale {
				want = 3
			}
			if s.requests != want || len(s.bodies) != 1 || s.bodies[0] != "corpo que volta" {
				t.Errorf("idas = %d (queria %d), corpos = %q", s.requests, want, s.bodies)
			}
			if s.cookies[len(s.cookies)-1] != "desafio=visto" {
				t.Errorf("o cookie do desafio não voltou: %q", s.cookies)
			}
			if c, _ := jar.CookiesFor(srv.URL); len(c) != 1 || c[0].Name != "desafio" {
				t.Errorf("o jar não recebeu o cookie do 401: %+v", c)
			}
			if a := strings.Join(resp.Request.Headers["Authorization"], ""); !strings.HasPrefix(a, `Digest username="ana"`) {
				t.Errorf("o retrato não mostra a ida autenticada: %q", a)
			}
		})
	}
}

// Senha errada: uma resposta ao desafio e o 401 volta como veio, sem
// insistir (insistir bloqueia conta).
func TestRunDigestWrongPasswordDoesNotRetry(t *testing.T) {
	s := &digestServer{username: "ana", password: "certa", realm: "r", nonces: map[string]bool{}}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	resp := New().Run(context.Background(), Spec{Method: "GET", URL: srv.URL,
		Auth: collection.Auth{Type: collection.AuthDigest, Username: "ana", Password: "errada"}})
	if resp.Status != http.StatusUnauthorized || resp.Error != "" {
		t.Fatalf("status %d, erro %q", resp.Status, resp.Error)
	}
	if s.requests != 2 {
		t.Errorf("idas = %d; queria 2", s.requests)
	}
}

// ntlmServer guarda o desafio POR CONEXÃO, como o IIS, e só aceita a tipo 3
// que chega pelo socket que recebeu a tipo 2.
type ntlmServer struct {
	username, password string

	mu         sync.Mutex
	challenges map[string][]byte
	exchanges  []string
	domain     string
	body       string
}

func (s *ntlmServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	defer s.mu.Unlock()
	deny := func() {
		w.Header().Set("WWW-Authenticate", "NTLM")
		w.WriteHeader(http.StatusUnauthorized)
	}
	b64, ok := strings.CutPrefix(r.Header.Get("Authorization"), "NTLM ")
	if !ok {
		s.exchanges = append(s.exchanges, "sem-credencial")
		deny()
		return
	}
	m, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(m) < 12 {
		deny()
		return
	}
	switch m[8] {
	case 1:
		s.exchanges = append(s.exchanges, "tipo1")
		challenge := make([]byte, 8)
		rand.Read(challenge)
		s.challenges[r.RemoteAddr] = challenge
		w.Header().Set("WWW-Authenticate", "NTLM "+base64.StdEncoding.EncodeToString(ntlmChallenge(challenge)))
		w.WriteHeader(http.StatusUnauthorized)
	case 3:
		s.exchanges = append(s.exchanges, "tipo3")
		challenge, ok := s.challenges[r.RemoteAddr]
		if !ok {
			deny() // tipo 3 numa conexão que não recebeu desafio
			return
		}
		delete(s.challenges, r.RemoteAddr)
		domain, err := verifyNTLMv2(m, challenge, s.username, s.password)
		if err != nil {
			deny()
			return
		}
		s.domain, s.body = domain, string(body)
		io.WriteString(w, "ok")
	default:
		deny()
	}
}

// O MD4 do servidor de teste confere com a suíte da RFC 1320 §A.5.
func TestTestServerMD4(t *testing.T) {
	for in, want := range map[string]string{
		"":    "31d6cfe0d16ae931b73c59d7e0c089c0",
		"abc": "a448017aaf21d8525fc10ae87aa6729d",
		"12345678901234567890123456789012345678901234567890123456789012345678901234567890": "e33b4ddc9c38f2199c3e7b164fcc0536",
	} {
		if got := hex.EncodeToString(md4([]byte(in))); got != want {
			t.Errorf("md4(%q) = %s; quer %s", in, got, want)
		}
	}
}

// NTLM: as três idas, a tipo 3 pela conexão do desafio, o corpo nas três, e
// a resposta conferida com o NTOWFv2 do lado do servidor. Com HTTP/2 forçado
// não há como garantir a conexão, e o erro diz por quê.
func TestRunNTLMHandshake(t *testing.T) {
	s := &ntlmServer{username: "ana", password: "S3nh@ com espaço", challenges: map[string][]byte{}}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	ntlm := collection.Auth{Type: collection.AuthNTLM, Username: "{{u}}", Password: "S3nh@ com espaço", Params: map[string]string{"domain": "CORP"}}

	resp := New().Run(context.Background(), Spec{Method: "PUT", URL: srv.URL + "/doc", Auth: ntlm, Vars: Vars{"u": "ana"},
		Body: collection.Body{Mode: collection.BodyRaw, RawType: "text", Raw: "conteúdo"}})
	if resp.Error != "" || resp.Status != http.StatusOK {
		t.Fatalf("status %d, erro %q", resp.Status, resp.Error)
	}
	if strings.Join(s.exchanges, ",") != "sem-credencial,tipo1,tipo3" || s.domain != "CORP" || s.body != "conteúdo" {
		t.Errorf("trocas %v, domínio %q, corpo %q", s.exchanges, s.domain, s.body)
	}
	if a := strings.Join(resp.Request.Headers["Authorization"], ""); !strings.HasPrefix(a, "NTLM ") {
		t.Errorf("o retrato não mostra a tipo 3: %q", a)
	}

	// Senha errada: o servidor recusa a tipo 3 e o 401 volta como resposta.
	bad := ntlm
	bad.Password = "outra"
	if resp := New().Run(context.Background(), Spec{Method: "GET", URL: srv.URL, Auth: bad, Vars: Vars{"u": "ana"}}); resp.Status != http.StatusUnauthorized {
		t.Errorf("senha errada: status %d, erro %q", resp.Status, resp.Error)
	}

	resp = New().Run(context.Background(), Spec{Method: "GET", URL: srv.URL, Auth: ntlm, Vars: Vars{"u": "ana"},
		Options: Options{HTTPVersion: HTTP2}})
	if !strings.Contains(resp.Error, "HTTP/1.1") {
		t.Errorf("erro = %q", resp.Error)
	}
}

// Redirecionamento para outra origem não leva credencial nenhuma — nem o
// Authorization, que o Go já tiraria se o host fosse outro, nem o token de
// sessão da AWS e a api key em header próprio, que ele não tira. Para a mesma
// origem, a requisição é assinada de novo para o caminho novo.
func TestRunRedirectDoesNotLeakCredentials(t *testing.T) {
	var other receivedRequest
	foreign := recordingServer(t, &other, nil)

	cases := []struct {
		name   string
		auth   collection.Auth
		leaked []string
	}{
		{"awsv4", collection.Auth{Type: collection.AuthAWSv4, Params: map[string]string{
			"accessKey": "AK", "secretKey": "sk", "sessionToken": "sessao"}},
			[]string{"Authorization", "X-Amz-Security-Token", "X-Amz-Date", "X-Amz-Content-Sha256"}},
		{"apikey", collection.Auth{Type: collection.AuthAPIKey, Key: "X-Api-Key", APIValue: "chave-secreta"}, []string{"X-Api-Key"}},
		{"bearer", collection.Auth{Type: collection.AuthBearer, Token: "tok"}, []string{"Authorization"}},
		{"hawk", collection.Auth{Type: collection.AuthHawk, Params: map[string]string{"authId": "id", "authKey": "k"}}, []string{"Authorization"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			other = receivedRequest{}
			var mu sync.Mutex
			var seen []string
			origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				mu.Lock()
				seen = append(seen, r.URL.Path+" "+r.Header.Get("Authorization")+r.Header.Get("X-Api-Key"))
				mu.Unlock()
				if c.name == "awsv4" {
					if err := verifySigV4(r, body, "sk"); err != nil {
						http.Error(w, err.Error(), http.StatusUnauthorized)
						return
					}
				}
				switch r.URL.Path {
				case "/a":
					http.Redirect(w, r, "/b", http.StatusTemporaryRedirect)
				case "/b":
					// Outra origem: mesmo IP, outra porta — o Go a trataria
					// como o mesmo host e deixaria o Authorization passar.
					http.Redirect(w, r, foreign.URL+"/destino", http.StatusTemporaryRedirect)
				}
			}))
			t.Cleanup(origin.Close)

			resp := New().Run(context.Background(), Spec{Method: "POST", URL: origin.URL + "/a", Auth: c.auth,
				Body:    collection.Body{Mode: collection.BodyRaw, RawType: "text", Raw: "corpo"},
				Options: Options{FollowRedirects: true}})
			if resp.Error != "" || resp.Status != http.StatusOK {
				t.Fatalf("status %d, erro %q, corpo %q", resp.Status, resp.Error, resp.Body)
			}
			if other.path != "/destino" || other.body != "corpo" {
				t.Fatalf("o redirecionamento não chegou ao destino: %+v", other)
			}
			for _, h := range c.leaked {
				if v := other.header.Get(h); v != "" {
					t.Errorf("%s vazou para a outra origem", h)
				}
			}
			mu.Lock()
			defer mu.Unlock()
			if len(seen) != 2 || strings.HasSuffix(seen[0], " ") || strings.HasSuffix(seen[1], " ") || seen[0] == seen[1] && c.name == "awsv4" {
				t.Errorf("as duas idas à origem tinham de ir assinadas (e a da AWS, diferentes): %q", seen)
			}
			// O retrato é o da requisição montada, com a credencial.
			if !strings.HasSuffix(resp.Request.URL, "/a") {
				t.Errorf("retrato = %q", resp.Request.URL)
			}
		})
	}
}

// A herança chega pela CollectionAuth: a pasta (ou a coleção) com Hawk
// assina a requisição que herda.
func TestRunInheritedAuthOtherType(t *testing.T) {
	srv, _ := verifyingServer(t, func(r *http.Request, body []byte) error { return verifyHawk(r, body, "k") })
	resp := New().Run(context.Background(), Spec{Method: "GET", URL: srv.URL + "/x",
		Auth:           collection.Auth{Type: collection.AuthInherit},
		CollectionAuth: collection.Auth{Type: collection.AuthHawk, Params: map[string]string{"authId": "id", "authKey": "k"}}})
	if resp.Status != http.StatusOK {
		t.Fatalf("status %d, erro %q, corpo %q", resp.Status, resp.Error, resp.Body)
	}
}

// Configuração quebrada não envia nada: vira o erro da execução, citando o
// campo, e nenhum valor entra na mensagem.
func TestRunConfigErrorMentionsField(t *testing.T) {
	var got receivedRequest
	srv := recordingServer(t, &got, nil)
	cases := []struct {
		auth   collection.Auth
		fields []string
	}{
		{collection.Auth{Type: collection.AuthAWSv4, Params: map[string]string{"accessKey": "AKIAVALORSECRETO"}}, []string{"secretKey"}},
		{collection.Auth{Type: collection.AuthJWT, Params: map[string]string{"algorithm": "XS999", "secret": "SEGREDOJWT"}}, []string{"algorithm"}},
		{collection.Auth{Type: collection.AuthHawk, Params: map[string]string{"authId": "ID", "authKey": "CHAVEHAWK", "algorithm": "md5"}}, []string{"algorithm"}},
		{collection.Auth{Type: collection.AuthBearer, Token: "TOKEN\ncom quebra"}, []string{"token"}},
		{collection.Auth{Type: "desconhecido"}, []string{"desconhecido"}},
	}
	for _, c := range cases {
		got = receivedRequest{}
		resp := New().Run(context.Background(), Spec{Method: "GET", URL: srv.URL, Auth: c.auth})
		if resp.Error == "" || got.method != "" {
			t.Errorf("%s: a requisição saiu (erro %q)", c.auth.Type, resp.Error)
			continue
		}
		for _, f := range c.fields {
			if !strings.Contains(resp.Error, f) {
				t.Errorf("%s: o erro não cita %s: %q", c.auth.Type, f, resp.Error)
			}
		}
		for _, secret := range []string{"AKIAVALORSECRETO", "SEGREDOJWT", "CHAVEHAWK", "TOKEN"} {
			if strings.Contains(resp.Error, secret) {
				t.Errorf("%s: o erro carrega um valor: %q", c.auth.Type, resp.Error)
			}
		}
		if _, err := New().Preview(context.Background(), Spec{Method: "GET", URL: srv.URL, Auth: c.auth}); err == nil {
			t.Errorf("%s: o Preview aceitou a configuração quebrada", c.auth.Type)
		}
	}
}

// O retrato resolvido (o que a geração de código consome) sai assinado nos
// esquemas de uma ida, com o header novo no lugar em que a autenticação
// sempre entrou, e é o mesmo que vai na rede quando relógio e nonce são os
// mesmos.
func TestResolveAndPreviewAreSigned(t *testing.T) {
	srv, requests := verifyingServer(t, func(r *http.Request, body []byte) error {
		return verifyOAuth1(r, body, "cs", "")
	})
	spec := Spec{Method: "GET", URL: srv.URL + "/x?q=1", Headers: []shared.KeyValue{kv("X-Antes", "1", true)},
		Auth: collection.Auth{Type: collection.AuthOAuth1, Params: map[string]string{
			"consumerKey": "ck", "consumerSecret": "cs", "addParamsToHeader": "true"}},
		AuthOptions: fixedAuthOptions}

	r, err := New().Resolve(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, h := range r.Headers {
		names = append(names, h.Name)
	}
	if strings.Join(names, ",") != "X-Antes,Authorization,User-Agent,Accept" {
		t.Errorf("ordem = %v", names)
	}
	preview, err := New().Preview(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	resp := New().Run(context.Background(), spec)
	if resp.Status != http.StatusOK {
		t.Fatalf("status %d: %s", resp.Status, resp.Body)
	}
	received := (*requests)[0].header.Get("Authorization")
	if a := strings.Join(preview.Headers["Authorization"], ""); a != received || r.Headers[1].Value != received {
		t.Errorf("prévia %q, resolvido %q, enviado %q", a, r.Headers[1].Value, received)
	}

	// Um Authorization escrito à mão é trocado no lugar em que está.
	spec.Headers = []shared.KeyValue{kv("Authorization", "à mão", true), kv("X-Depois", "1", true)}
	r, err = New().Resolve(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if r.Headers[0].Name != "Authorization" || r.Headers[0].Value != received || r.Headers[1].Name != "X-Depois" {
		t.Errorf("headers = %+v", r.Headers)
	}
}

// Credencial que vai na query ou no corpo aparece no retrato resolvido: na
// URL, e nos campos do formulário.
func TestResolveWithCredentialInQueryAndBody(t *testing.T) {
	r, err := New().Resolve(context.Background(), Spec{Method: "GET", URL: "http://api.exemplo.test/eu?a=1",
		Auth: collection.Auth{Type: collection.AuthJWT, Params: map[string]string{
			"algorithm": "HS256", "secret": "s", "addTokenTo": "queryParam", "queryParamKey": "jwt"}}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(r.URL, "http://api.exemplo.test/eu?a=1&jwt=ey") {
		t.Errorf("URL = %q", r.URL)
	}

	r, err = New().Resolve(context.Background(), Spec{Method: "POST", URL: "http://api.exemplo.test/status",
		Body: collection.Body{Mode: collection.BodyForm, Fields: []collection.BodyField{field("texto", "olá mundo", true)}},
		Auth: collection.Auth{Type: collection.AuthOAuth1, Params: map[string]string{"consumerKey": "ck", "consumerSecret": "cs"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range r.Body.Fields {
		names = append(names, f.Name)
	}
	if len(r.Body.Fields) < 2 || r.Body.Fields[0] != (ResolvedField{Name: "texto", Value: "olá mundo"}) ||
		!strings.Contains(strings.Join(names, ","), "oauth_signature") {
		t.Errorf("campos = %+v", r.Body.Fields)
	}
}

// Digest sem realm e nonce e NTLM só assinam depois do desafio: o retrato
// sai sem a credencial e diz por quê. Digest com realm e nonce pré-preenchidos
// já sai assinado.
func TestResolveChallengeDependentScheme(t *testing.T) {
	cases := []struct {
		auth    collection.Auth
		hasWarn bool
	}{
		{collection.Auth{Type: collection.AuthDigest, Username: "u", Password: "p"}, true},
		{collection.Auth{Type: collection.AuthNTLM, Username: "u", Password: "p"}, true},
		{collection.Auth{Type: collection.AuthDigest, Username: "u", Password: "p", Params: map[string]string{"realm": "r", "nonce": "n"}}, false},
	}
	for _, c := range cases {
		r, err := New().Resolve(context.Background(), Spec{Method: "GET", URL: "http://h/x", Auth: c.auth})
		if err != nil {
			t.Fatalf("%s: %v", c.auth.Type, err)
		}
		_, hasAuth := headerList(r.Headers).get("Authorization")
		if c.hasWarn != (len(r.Warnings) == 1) || hasAuth == c.hasWarn {
			t.Errorf("%s: avisos %q, com Authorization %v", c.auth.Type, r.Warnings, hasAuth)
		}
	}
}

// Do mesmo tipo só vão as chaves antigas que são dele: o token que sobrou de
// quando a requisição era bearer não vira o token de um OAuth 1.
func TestAuthParamsSelectsKeysForType(t *testing.T) {
	a := collection.Auth{Type: collection.AuthHawk, Token: "sobra", Username: "sobra", Params: map[string]string{
		"authId": "id", "token": "copia-perdida", "headerPrefix": ""}}
	p := authParams(a)
	if _, ok := p["token"]; ok {
		t.Errorf("token de outro tipo foi junto: %v", p)
	}
	if _, ok := p["username"]; ok {
		t.Errorf("username de outro tipo foi junto: %v", p)
	}
	if v, ok := p["headerPrefix"]; !ok || v != "" {
		t.Error("headerPrefix presente e vazio tem de chegar presente e vazio")
	}
	a.Type = collection.AuthOAuth1
	if authParams(a)["token"] != "sobra" {
		t.Error("o token do OAuth 1 mora no campo plano")
	}
}

// WebSocket: o aperto de mão é assinado pelo mesmo transporte, com os
// esquemas de uma ida e com o Digest; o NTLM é recusado com a explicação.
func TestSocketSignsHandshake(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	accept := func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err == nil {
			c.CloseNow()
		}
	}
	jwtSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if _, err := verifyJWTHS256(tok, "s"); err != nil {
			http.Error(w, err.Error(), http.StatusUnauthorized)
			return
		}
		accept(w, r)
	}))
	t.Cleanup(jwtSrv.Close)
	dig := &digestServer{username: "ana", password: "p", realm: "r", nonces: map[string]bool{}}
	digSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Digest ") {
			dig.ServeHTTP(w, r)
			return
		}
		p := parseQuotedPairs(strings.TrimPrefix(r.Header.Get("Authorization"), "Digest "))
		if p["response"] != digestResponse("ana", "r", "p", "GET", r.RequestURI, p["nonce"], p["nc"], p["cnonce"]) {
			http.Error(w, "resposta errada", http.StatusUnauthorized)
			return
		}
		accept(w, r)
	}))
	t.Cleanup(digSrv.Close)

	cases := []struct {
		name string
		url  string
		auth collection.Auth
	}{
		{"jwt", wsURL(jwtSrv), collection.Auth{Type: collection.AuthJWT, Params: map[string]string{"algorithm": "HS256", "secret": "s"}}},
		{"digest", wsURL(digSrv), collection.Auth{Type: collection.AuthDigest, Username: "ana", Password: "p"}},
	}
	for _, c := range cases {
		session, opened, err := New().OpenSocket(ctx, Spec{URL: c.url + "/sala", Auth: c.auth})
		if err != nil {
			t.Fatalf("%s: %v (%+v)", c.name, err, opened)
		}
		session.Shutdown()
		if len(opened.Request.Headers["Authorization"]) != 1 {
			t.Errorf("%s: o retrato do aperto de mão não mostra a credencial: %v", c.name, opened.Request.Headers)
		}
		if _, ok := opened.Request.Headers["Sec-Websocket-Key"]; ok {
			t.Errorf("%s: header da biblioteca no retrato", c.name)
		}
	}

	_, opened, err := New().OpenSocket(ctx, Spec{URL: wsURL(jwtSrv), Auth: collection.Auth{Type: collection.AuthNTLM, Username: "u", Password: "p"}})
	if err == nil || opened == nil || !strings.Contains(opened.Error, "NTLM") {
		t.Errorf("NTLM no socket: err %v, resposta %+v", err, opened)
	}
}

// O cache de transportes tem teto: passado dele, sai o usado há mais tempo, e
// os usados há pouco ficam.
func TestTransportCacheLimit(t *testing.T) {
	var c transportCache
	first := c.get(resolvedTransport{key: transportKey{version: "v0"}}, nil)
	for i := 1; i < maxTransports+10; i++ {
		c.get(resolvedTransport{key: transportKey{version: HTTPVersion(fmt.Sprint("v", i))}}, nil)
		c.get(resolvedTransport{key: transportKey{version: "v0"}}, nil) // sempre o mais recente
	}
	if c.size() != maxTransports {
		t.Errorf("tamanho = %d; teto %d", c.size(), maxTransports)
	}
	if c.get(resolvedTransport{key: transportKey{version: "v0"}}, nil) != first {
		t.Error("o transporte usado há pouco foi descartado")
	}
	r := New()
	if r.transport(Options{}) != r.transport(Options{HTTPVersion: HTTPAuto}) {
		t.Error("versão vazia e auto deviam dar o mesmo transporte")
	}
}
