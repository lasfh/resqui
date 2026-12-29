package auth

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Cada teste deste arquivo cobre uma regressão ou garantia transversal do
// pacote — contexto, reaproveitamento de conexões e concorrência.

// fixedNonceDigestServer desafia sempre com o MESMO nonce, inclusive depois
// de uma resposta com senha errada — o que muitos servidores fazem enquanto o
// nonce não expira. Só ele distingue "nonce velho" de "senha errada".
type fixedNonceDigestServer struct {
	user, pass, realm, nonce string
	trips                    atomic.Int32
}

func (s *fixedNonceDigestServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.trips.Add(1)
	if cs := parseChallenges([]string{r.Header.Get("Authorization")}); len(cs) == 1 && strings.EqualFold(cs[0].Scheme, "Digest") {
		c := cs[0].Params
		want, _, err := digestResponse(digestParams{
			Username: s.user, Password: s.pass, Realm: c["realm"], Nonce: c["nonce"], URI: c["uri"],
			Method: r.Method, Algorithm: c["algorithm"], QOP: c["qop"], NC: c["nc"], CNonce: c["cnonce"],
		})
		if err == nil && c["nonce"] == s.nonce && c["response"] == want {
			io.WriteString(w, "ok")
			return
		}
	}
	w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Digest realm=%q, nonce=%q, qop="auth"`, s.realm, s.nonce))
	w.WriteHeader(http.StatusUnauthorized)
}

// TestDigestPrefilledDoesNotRetryWrongPassword: com realm e nonce
// pré-preenchidos a primeira ida já vai assinada. Se o servidor desafia de
// volta com o mesmo nonce e sem stale, a senha está errada — responder de novo
// seria uma segunda tentativa com a mesma senha. Com um nonce diferente, o
// pré-preenchido envelheceu e vale responder uma vez.
func TestDigestPrefilledDoesNotRetryWrongPassword(t *testing.T) {
	for _, c := range []struct {
		name, password, prefilledNonce string
		wantStatus                     int
		wantTrips                      int32
	}{
		{"senha errada, mesmo nonce: para na primeira", "errada", "fixo", 401, 1},
		{"senha certa, nonce velho: responde ao desafio", "p", "velho", 200, 2},
		{"senha errada, nonce velho: uma resposta e para", "errada", "velho", 401, 2},
		{"senha certa, nonce atual: uma ida só", "p", "fixo", 200, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := &fixedNonceDigestServer{user: "u", pass: "p", realm: "r", nonce: "fixo"}
			srv := httptest.NewServer(s)
			defer srv.Close()
			sch := newScheme(t, KindDigest, Params{"username": "u", "password": c.password, "realm": "r",
				"nonce": c.prefilledNonce, "qop": "auth"}, Options{})
			cli := &http.Client{Transport: sch.Wrap(testTransport(t), WrapOptions{})}
			resp, err := cli.Get(srv.URL + "/x")
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != c.wantStatus || s.trips.Load() != c.wantTrips {
				t.Errorf("status %d em %d idas; queria %d em %d", resp.StatusCode, s.trips.Load(), c.wantStatus, c.wantTrips)
			}
		})
	}
}

// TestDigestReusesConnection: o 401 intermediário é esvaziado antes de
// fechado, e a resposta ao desafio sai pela mesma conexão. Fechar sem ler
// faria o transporte derrubá-la — uma conexão a mais por requisição, e no
// NTLM, o fim do handshake.
func TestDigestReusesConnection(t *testing.T) {
	s := &digestServer{user: "u", pass: "p", realm: "r", alg: "SHA-256", qop: "auth"}
	var conns atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			// Um corpo de desafio grande o bastante para não chegar inteiro
			// junto com os headers: se o transporte não o ler, a conexão não
			// volta ao pool. Com 256 KiB a falha só aparecia em 4 de 5 rodadas.
			w.Header().Set("WWW-Authenticate", `Digest realm="r", nonce="nonce-1", qop="auth", algorithm=SHA-256`)
			s.mu.Lock()
			s.nonce = 1
			s.mu.Unlock()
			w.WriteHeader(http.StatusUnauthorized)
			w.Write(bytes.Repeat([]byte("x"), 900<<10)) // abaixo do teto de 1 MiB de drain
			return
		}
		s.ServeHTTP(w, r)
	}))
	srv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			conns.Add(1)
		}
	}
	srv.Start()
	defer srv.Close()

	sch := newScheme(t, KindDigest, Params{"username": "u", "password": "p"}, Options{})
	cli := &http.Client{Transport: sch.Wrap(testTransport(t), WrapOptions{})}
	resp, err := cli.Post(srv.URL+"/x", "text/plain", strings.NewReader("corpo"))
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status %d: %s", resp.StatusCode, s.reason)
	}
	if n := conns.Load(); n != 1 {
		t.Errorf("%d conexões abertas para uma ida e volta; queria 1", n)
	}
}

// TestWrapRespectsContext: o prazo do chamador vale em qualquer ida — a
// primeira, e também a que o esquema faz por conta própria depois do desafio.
// Um transporte que esquecesse o contexto no clone deixaria a requisição
// presa no servidor lento.
func TestWrapRespectsContext(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.Header.Get("Authorization"), "Digest ") || r.URL.Path == "/lento" {
			select { // a ida que deveria ser abandonada
			case <-r.Context().Done():
			case <-release:
			}
			return
		}
		w.Header().Set("WWW-Authenticate", `Digest realm="r", nonce="n", qop="auth"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	defer close(release) // roda antes de srv.Close: nenhum handler fica preso

	for _, c := range []struct {
		name, kind, path string
		p                Params
	}{
		{"digest: a resposta ao desafio", KindDigest, "/x", Params{"username": "u", "password": "p"}},
		{"awsv4: a única ida", KindAWSv4, "/lento", awsParams},
		{"ntlm: sem desafio NTLM, a primeira ida", KindNTLM, "/lento", Params{"username": "u", "password": "p"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			cli := &http.Client{Transport: newScheme(t, c.kind, c.p, Options{}).Wrap(testTransport(t), WrapOptions{})}
			ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer cancel()
			req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+c.path, nil)
			start := time.Now()
			resp, err := cli.Do(req)
			if err == nil {
				resp.Body.Close()
				t.Fatalf("status %d: deveria ter estourado o prazo", resp.StatusCode)
			}
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("erro = %v, quer context.DeadlineExceeded", err)
			}
			if d := time.Since(start); d > 5*time.Second {
				t.Errorf("demorou %v para desistir", d)
			}
		})
	}
}

// TestConcurrentSigner: o Signer promete ser imutável e servir a várias
// goroutines, e o transporte de Wrap é compartilhado pelos saltos de uma
// execução. Com -race, qualquer estado escondido (mapa de claims, chave
// derivada guardada, contador de nonce) aparece aqui.
func TestConcurrentSigner(t *testing.T) {
	k := testKeys(t) // gera as chaves antes: testKeys não é segura entre goroutines
	cases := map[string]struct {
		kind string
		p    Params
	}{
		"jwt ES256":    {KindJWT, Params{"algorithm": "ES256", "privateKey": sec1(t, k.p256), "payload": `{"a":1}`}},
		"jwt PS256":    {KindJWT, Params{"algorithm": "PS256", "privateKey": pkcs8(t, k.rsa), "addTokenTo": "queryParam"}},
		"awsv4":        {KindAWSv4, withParams(awsParams, "sessionToken", "tok")},
		"oauth1 corpo": {KindOAuth1, Params{"consumerKey": "ck", "consumerSecret": "cs", "includeBodyHash": "true", "addParamsToHeader": "true"}},
		"hawk":         {KindHawk, Params{"authId": "id", "authKey": "k", "includePayloadHash": "true"}},
		"edgegrid":     {KindEdgeGrid, Params{"clientToken": "c", "accessToken": "a", "clientSecret": "s", "headersToSign": "X-A"}},
		"asap":         {KindASAP, Params{"kid": "a/b", "iss": "a", "aud": "b", "privateKey": pkcs8(t, k.rsa), "claims": `{"x":[1,2]}`}},
		"digest":       {KindDigest, Params{"username": "u", "password": "p", "realm": "r", "nonce": "n", "qop": "auth-int"}},
		"apikey query": {KindAPIKey, Params{"key": "k", "value": "v", "in": "query"}},
	}
	var received atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		if r.Header.Get("Authorization") != "" || r.URL.Query().Get("k") != "" || r.URL.Query().Get("token") != "" {
			received.Add(1)
		}
	}))
	defer srv.Close()

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			received.Store(0)
			s := newScheme(t, tc.kind, tc.p, Options{})
			cli := &http.Client{Transport: s.Wrap(testTransport(t), WrapOptions{})}
			const goroutines, loops = 8, 10
			var wg sync.WaitGroup
			errs := make(chan error, 2*goroutines*loops)
			for range goroutines {
				wg.Go(func() {
					for range loops {
						// Sign numa requisição própria...
						req, _ := http.NewRequest("POST", srv.URL+"/r?a=1", bytes.NewReader([]byte(`{"x":1}`)))
						req.Header.Set("X-A", "valor")
						if err := s.Sign(req); err != nil {
							errs <- err
						}
						// ...e o mesmo transporte de Wrap para todas.
						req, _ = http.NewRequest("POST", srv.URL+"/r?a=1", bytes.NewReader([]byte(`{"x":1}`)))
						resp, err := cli.Do(req)
						if err != nil {
							errs <- err
							continue
						}
						resp.Body.Close()
					}
				})
			}
			wg.Wait()
			close(errs)
			for err := range errs {
				t.Error(err)
			}
			if n := received.Load(); n != goroutines*loops {
				t.Errorf("%d de %d requisições chegaram com credencial", n, goroutines*loops)
			}
		})
	}
}

// TestOAuth2AbsurdExpiresIn: expires_in vem do servidor. Um valor que não
// cabe em time.Duration faria o token nascer vencido ou com validade
// arbitrária, forçando o TokenManager a pedir outro a cada requisição.
func TestOAuth2AbsurdExpiresIn(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	capTime := now.Add(maxExpiresIn * time.Second)
	for _, c := range []struct {
		value string
		want  time.Time // zero: sem validade conhecida
	}{
		{`1e300`, capTime},
		{`"1e300"`, capTime},
		{`"Infinity"`, capTime},
		{`9223372036854775807`, capTime},
		{`"NaN"`, time.Time{}},
		{`1e400`, time.Time{}}, // nem cabe num float64: ilegível
		{`"-Infinity"`, time.Time{}},
		{`3600.9`, now.Add(3600 * time.Second)},
	} {
		tok, err := parseToken(200, "application/json", []byte(`{"access_token":"a","expires_in":`+c.value+`}`), now)
		if err != nil {
			t.Errorf("expires_in %s: %v", c.value, err)
			continue
		}
		if !tok.ExpiresAt.Equal(c.want) {
			t.Errorf("expires_in %s: vence em %v, quer %v", c.value, tok.ExpiresAt, c.want)
		}
		if !c.want.IsZero() && tok.Expired(now, refreshLeeway) {
			t.Errorf("expires_in %s: o token nasceu vencido", c.value)
		}
	}
	// O mesmo vale para o token que chega no fragmento do fluxo implícito.
	r, err := ParseRedirect("http://127.0.0.1/cb#access_token=a&expires_in=1e300", now)
	if err != nil || r.Token == nil || !r.Token.ExpiresAt.Equal(capTime) {
		t.Errorf("ParseRedirect: %+v, %v", r.Token, err)
	}
}

// TestMemoryTokenStoreZeroValue: um MemoryTokenStore declarado sem o
// construtor (campo de struct, var) não pode entrar em pânico no Put.
func TestMemoryTokenStoreZeroValue(t *testing.T) {
	var s MemoryTokenStore
	ctx := context.Background()
	if _, ok, err := s.Get(ctx, "k"); ok || err != nil {
		t.Fatalf("store vazio: ok=%v err=%v", ok, err)
	}
	if err := s.Put(ctx, "k", []byte("v")); err != nil {
		t.Fatal(err)
	}
	if b, ok, _ := s.Get(ctx, "k"); !ok || string(b) != "v" {
		t.Errorf("Get = %q, %v", b, ok)
	}
	if err := s.Delete(ctx, "k"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.Get(ctx, "k"); ok {
		t.Error("Delete não apagou")
	}
	// E o TokenManager funciona sobre ele.
	tm := NewTokenManager(&s, Options{})
	cfg := OAuth2Config{GrantType: GrantAuthorizationCode, ClientID: "c", TokenURL: "https://as.example/token"}
	if err := tm.Save(ctx, cfg, Token{AccessToken: NewSecret("a")}); err != nil {
		t.Fatal(err)
	}
	if tok, err := tm.Token(ctx, cfg); err != nil || tok.AccessToken.Reveal() != "a" {
		t.Errorf("Token = %v, %v", tok, err)
	}
}

// TestJWTAlgorithmCaseInsensitive: todas as outras opções de lista fechada
// do pacote (método do OAuth 1, algoritmo do Digest e do Hawk, alg do ASAP)
// aceitam qualquer caixa; o algoritmo do JWT recusava "hs256".
func TestJWTAlgorithmCaseInsensitive(t *testing.T) {
	s := newScheme(t, KindJWT, Params{"algorithm": " hs256 ", "secret": "s"}, Options{})
	req, _ := http.NewRequest("GET", "https://api.example.com/", nil)
	if err := s.Sign(req); err != nil {
		t.Fatal(err)
	}
	header, _, input, sig := jwtParts(t, strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer "))
	if header != `{"alg":"HS256"}` {
		t.Errorf("header = %s: o alg sai na grafia da RFC 7518", header)
	}
	if err := jwtVerify("HS256", input, sig, []byte("s")); err != nil {
		t.Error(err)
	}
	if _, err := New(KindJWT, Params{"algorithm": "hs257", "secret": "s"}, Options{}); err == nil {
		t.Error("algoritmo inexistente deveria continuar recusado")
	}
}

// TestRedirectStateMatches: o state é a única proteção da rota de retorno.
// Vazio nunca confere — nem com vazio —, e a comparação é exata.
func TestRedirectStateMatches(t *testing.T) {
	for _, c := range []struct {
		received, sent string
		want           bool
	}{
		{"abc", "abc", true},
		{"abc", "abd", false},
		{"abc", "abcd", false},
		{"ABC", "abc", false},
		{"", "", false},
		{"", "abc", false},
		{"abc", "", false},
	} {
		if got := (Redirect{State: c.received}).StateMatches(c.sent); got != c.want {
			t.Errorf("StateMatches(%q contra %q) = %v, quer %v", c.received, c.sent, got, c.want)
		}
	}
	// De ponta a ponta: o state que volta na URL é o que AuthCodeURL mandou.
	cfg, err := OAuth2FromParams(rfc6749Params)
	if err != nil {
		t.Fatal(err)
	}
	state := NewState()
	if _, _, err := cfg.AuthCodeURL(state, ""); err != nil {
		t.Fatal(err)
	}
	r, err := ParseRedirect("https://client.example.com/cb?code=c&state="+state, time.Now())
	if err != nil || !r.StateMatches(state) || r.StateMatches(NewState()) {
		t.Errorf("retorno legítimo: %v; forjado com outro state aceito: %v", err, r.StateMatches(NewState()))
	}
}

// TestRedirectDoesNotLeak: o retorno de autorização traz credenciais (o token do
// fluxo implícito) e texto de quem redirecionou. Nem o Redirect impresso nem
// o erro de um retorno com error=... podem mostrá-los.
func TestRedirectDoesNotLeak(t *testing.T) {
	s := sentinelSecret
	forbidden := secretForms()
	r, err := ParseRedirect("http://127.0.0.1/cb#access_token="+s+"&id_token="+s+"&state=x&expires_in=60", time.Now())
	if err != nil || r.Token == nil || r.Token.AccessToken.Reveal() != s {
		t.Fatalf("retorno implícito: %v", err)
	}
	assertNoLeak(t, "Redirect com token", formatAllWays(r)+formatAllWays(*r.Token), forbidden)

	// Um retorno de erro que, por descuido do servidor, também carrega um
	// token: a mensagem só leva error e error_description.
	_, err = ParseRedirect("http://127.0.0.1/cb?error=access_denied&error_description=negado&access_token="+s, time.Now())
	var oe *OAuth2Error
	if !errors.As(err, &oe) || oe.Code != "access_denied" {
		t.Fatalf("erro = %v", err)
	}
	assertNoLeak(t, "erro de retorno", err.Error()+formatAllWays(err), forbidden)

	// Os erros da conversa do Digest e do NTLM também não levam a senha.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			w.Header().Set("WWW-Authenticate", "NTLM")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		// Desafio NTLM que não é base64: a conversa falha no meio.
		w.Header().Set("WWW-Authenticate", "NTLM !!!não-é-base64")
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	cli := &http.Client{Transport: newScheme(t, KindNTLM, Params{"username": "u", "password": s}, Options{}).Wrap(testTransport(t), WrapOptions{})}
	if resp, err := cli.Get(srv.URL); err == nil {
		resp.Body.Close()
		t.Errorf("status %d: o desafio ilegível deveria ser erro", resp.StatusCode)
	} else {
		assertNoLeak(t, "erro do NTLM", err.Error(), forbidden)
	}
}
