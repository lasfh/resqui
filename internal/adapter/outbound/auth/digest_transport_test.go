package auth

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

// testTransport devolve um transporte próprio do teste, para que conexões
// ociosas não sobrevivam a ele nem se misturem com as de outro.
func testTransport(t *testing.T) *http.Transport {
	t.Helper()
	tr := &http.Transport{}
	t.Cleanup(tr.CloseIdleConnections)
	return tr
}

// newScheme cria um Signer ou derruba o teste.
func newScheme(t *testing.T, kind string, p Params, o Options) *Signer {
	t.Helper()
	s, err := New(kind, p, o)
	if err != nil {
		t.Fatalf("New(%s): %v", kind, err)
	}
	return s
}

// digestServer desafia e confere a resposta com a mesma função de
// referência; os vetores das RFCs em digest_test.go e a compatibilidade
// conferida com o curl evitam um teste circular.
type digestServer struct {
	user, pass, realm string
	alg, qop          string
	userhash          bool
	staleOnce         bool
	status            int // status do desafio; zero vale 401

	mu       sync.Mutex
	nonce    int
	received []string // valores de Authorization, na ordem
	reason   string   // por que recusou da última vez
}

func (s *digestServer) challenge(w http.ResponseWriter, stale bool) {
	s.nonce++
	h := fmt.Sprintf(`Digest realm=%q, nonce="nonce-%d", opaque="opaco"`, s.realm, s.nonce)
	if s.alg != "" {
		h += ", algorithm=" + s.alg
	}
	if s.qop != "" {
		h += fmt.Sprintf(", qop=%q", s.qop)
	}
	if s.userhash {
		h += ", userhash=true"
	}
	if stale {
		h += ", stale=true"
	}
	// Um Basic antes, para provar que o cliente escolhe o Digest.
	w.Header().Add("WWW-Authenticate", `Basic realm="outro"`)
	w.Header().Add("WWW-Authenticate", h)
	status := s.status
	if status == 0 {
		status = http.StatusUnauthorized
	}
	w.WriteHeader(status)
	io.WriteString(w, "desafio")
}

func (s *digestServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	authz := r.Header.Get("Authorization")
	s.received = append(s.received, authz)
	if !strings.HasPrefix(authz, "Digest ") {
		s.challenge(w, false)
		return
	}
	cs := parseChallenges([]string{authz})
	if len(cs) != 1 {
		s.reason = "Authorization ilegível"
		s.challenge(w, false)
		return
	}
	c := cs[0].Params
	if c["nonce"] != fmt.Sprintf("nonce-%d", s.nonce) {
		s.reason = "nonce velho"
		s.challenge(w, true)
		return
	}
	if s.staleOnce {
		s.staleOnce = false
		s.challenge(w, true)
		return
	}
	p := digestParams{
		Username: s.user, Password: s.pass, Realm: c["realm"], Nonce: c["nonce"],
		URI: c["uri"], Method: r.Method, Algorithm: c["algorithm"], QOP: c["qop"],
		NC: c["nc"], CNonce: c["cnonce"], Userhash: strings.EqualFold(c["userhash"], "true"),
		Body: body,
	}
	wantResp, wantUser, err := digestResponse(p)
	switch {
	case err != nil:
		s.reason = err.Error()
	case c["uri"] != r.URL.RequestURI():
		s.reason = "uri " + c["uri"] + " != " + r.URL.RequestURI()
	case c["username"] != wantUser:
		s.reason = "campo username não confere"
	case c["response"] != wantResp:
		s.reason = "response " + c["response"] + " != " + wantResp
	case s.qop != "" && c["qop"] == "":
		s.reason = "cliente ignorou o qop oferecido"
	default:
		s.reason = ""
		io.WriteString(w, "ok")
		return
	}
	s.challenge(w, false)
}

// TestDigestTransport roda a ida e volta inteira nas 56 combinações de
// algoritmo (os seis, mais o ausente), oferta de qop e userhash, com um POST
// de corpo e query — o caso em que uri, corpo e reenvio têm de estar certos.
func TestDigestTransport(t *testing.T) {
	for _, alg := range []string{"", "MD5", "MD5-sess", "SHA-256", "SHA-256-sess", "SHA-512-256", "SHA-512-256-sess"} {
		for _, qop := range []string{"", "auth", "auth-int", "auth, auth-int"} {
			for _, userhash := range []bool{false, true} {
				name := fmt.Sprintf("alg=%q qop=%q userhash=%v", alg, qop, userhash)
				t.Run(name, func(t *testing.T) {
					s := &digestServer{user: "Jäsøn Doe", pass: "Secret, or not?", realm: "api@example.org",
						alg: alg, qop: qop, userhash: userhash}
					srv := httptest.NewServer(s)
					defer srv.Close()

					var outgoing, intermediate []int
					sch := newScheme(t, KindDigest, Params{"username": s.user, "password": s.pass}, Options{})
					cli := &http.Client{Transport: sch.Wrap(testTransport(t), WrapOptions{
						OnRequest: func(r *http.Request) {
							outgoing = append(outgoing, len(r.Header.Get("Authorization")))
						},
						OnResponse: func(_ *http.Request, r *http.Response) {
							intermediate = append(intermediate, r.StatusCode)
						},
					})}
					resp, err := cli.Post(srv.URL+"/doe.json?a=1&b=%20x", "application/json", bytes.NewReader([]byte(`{"a":1}`)))
					if err != nil {
						t.Fatal(err)
					}
					defer resp.Body.Close()
					if resp.StatusCode != 200 {
						t.Fatalf("status %d: %s\nrecebidos: %q", resp.StatusCode, s.reason, s.received)
					}
					if len(s.received) != 2 || s.received[0] != "" {
						t.Errorf("esperava 2 idas, a primeira sem credencial; recebidos=%q", s.received)
					}
					if len(outgoing) != 2 || outgoing[0] != 0 || outgoing[1] == 0 {
						t.Errorf("OnRequest deveria ver as duas idas, a segunda assinada: %v", outgoing)
					}
					if fmt.Sprint(intermediate) != "[401]" {
						t.Errorf("OnResponse deveria ver só o desafio: %v", intermediate)
					}
				})
			}
		}
	}
}

func TestDigestTransportStaleWrongPasswordAndPrefilled(t *testing.T) {
	send := func(t *testing.T, s *digestServer, p Params, path string) *http.Response {
		t.Helper()
		srv := httptest.NewServer(s)
		t.Cleanup(srv.Close)
		cli := &http.Client{Transport: newScheme(t, KindDigest, p, Options{}).Wrap(testTransport(t), WrapOptions{})}
		resp, err := cli.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp
	}

	t.Run("stale=true refaz uma vez com o nonce novo", func(t *testing.T) {
		s := &digestServer{user: "u", pass: "p", realm: "r", alg: "SHA-256", qop: "auth", staleOnce: true}
		resp := send(t, s, Params{"username": "u", "password": "p"}, "/")
		if resp.StatusCode != 200 || len(s.received) != 3 {
			t.Fatalf("status %d, %d idas (queria 200 em 3): %s", resp.StatusCode, len(s.received), s.reason)
		}
	})

	// Insistir depois de um desafio sem stale é o que bloqueia conta.
	t.Run("senha errada: para na segunda ida", func(t *testing.T) {
		s := &digestServer{user: "u", pass: "p", realm: "r", alg: "SHA-256", qop: "auth"}
		resp := send(t, s, Params{"username": "u", "password": "errada"}, "/")
		if resp.StatusCode != 401 || len(s.received) != 2 {
			t.Fatalf("status %d, %d idas (queria 401 em 2)", resp.StatusCode, len(s.received))
		}
	})

	t.Run("realm e nonce pré-preenchidos: assina na primeira ida", func(t *testing.T) {
		s := &digestServer{user: "u", pass: "p", realm: "r", alg: "MD5", qop: "auth", nonce: 7}
		resp := send(t, s, Params{"username": "u", "password": "p", "realm": "r", "nonce": "nonce-7",
			"algorithm": "MD5", "qop": "auth", "disableRetryRequest": "true"}, "/x")
		if resp.StatusCode != 200 || len(s.received) != 1 {
			t.Fatalf("status %d, %d idas (queria 200 em 1): %s", resp.StatusCode, len(s.received), s.reason)
		}
	})

	t.Run("nonce pré-preenchido já velho: responde ao desafio novo", func(t *testing.T) {
		s := &digestServer{user: "u", pass: "p", realm: "r", alg: "MD5", qop: "auth", nonce: 9}
		resp := send(t, s, Params{"username": "u", "password": "p", "realm": "r", "nonce": "nonce-1", "qop": "auth"}, "/x")
		if resp.StatusCode != 200 || len(s.received) != 2 {
			t.Fatalf("status %d, %d idas (queria 200 em 2): %s", resp.StatusCode, len(s.received), s.reason)
		}
	})

	t.Run("disableRetryRequest devolve o desafio como veio", func(t *testing.T) {
		s := &digestServer{user: "u", pass: "p", realm: "r"}
		resp := send(t, s, Params{"username": "u", "password": "p", "disableRetryRequest": "true"}, "/")
		if resp.StatusCode != 401 || len(s.received) != 1 {
			t.Fatalf("status %d, %d idas (queria 401 em 1)", resp.StatusCode, len(s.received))
		}
	})

	// O Postman também responde a um desafio que chega com 403.
	t.Run("desafio com 403", func(t *testing.T) {
		s := &digestServer{user: "u", pass: "p", realm: "r", qop: "auth", status: http.StatusForbidden}
		resp := send(t, s, Params{"username": "u", "password": "p"}, "/")
		if resp.StatusCode != 200 || len(s.received) != 2 {
			t.Fatalf("status %d, %d idas (queria 200 em 2): %s", resp.StatusCode, len(s.received), s.reason)
		}
	})
}

// TestDigestWithoutGetBody: corpo que não se repete não pode ser reenviado. O
// desafio volta como veio, em vez de uma segunda ida com corpo vazio.
func TestDigestWithoutGetBody(t *testing.T) {
	s := &digestServer{user: "u", pass: "p", realm: "r", qop: "auth"}
	srv := httptest.NewServer(s)
	defer srv.Close()
	sch := newScheme(t, KindDigest, Params{"username": "u", "password": "p"}, Options{})
	cli := &http.Client{Transport: sch.Wrap(testTransport(t), WrapOptions{})}
	// io.NopCloser esconde o tipo do leitor: http.NewRequest não preenche GetBody.
	req, _ := http.NewRequest("POST", srv.URL+"/", io.NopCloser(strings.NewReader("corpo")))
	resp, err := cli.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 || len(s.received) != 1 {
		t.Errorf("status %d em %d idas; queria o 401 devolvido na primeira", resp.StatusCode, len(s.received))
	}
}

// TestDigestChallengeCookie: o jar do http.Client só vê a resposta que o
// transporte DEVOLVE. O Set-Cookie que vem no 401, consumido dentro do
// transporte, não entra no jar nem volta na segunda ida — e há servidor que
// amarra a sessão a ele. Com o jar entregue em WrapOptions, o transporte cuida
// disso.
func TestDigestChallengeCookie(t *testing.T) {
	s := &digestServer{user: "u", pass: "p", realm: "r", alg: "SHA-256", qop: "auth"}
	var secondTripCookie string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			http.SetCookie(w, &http.Cookie{Name: "sessao", Value: "dada-no-401", Path: "/"})
		} else {
			secondTripCookie = r.Header.Get("Cookie")
		}
		s.ServeHTTP(w, r)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	sch := newScheme(t, KindDigest, Params{"username": "u", "password": "p"}, Options{})

	t.Run("sem o jar o cookie se perde (comportamento do Go)", func(t *testing.T) {
		jar, _ := cookiejar.New(nil)
		cli := &http.Client{Jar: jar, Transport: sch.Wrap(testTransport(t), WrapOptions{})}
		resp, err := cli.Get(srv.URL + "/x")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if secondTripCookie != "" || len(jar.Cookies(u)) != 0 {
			t.Errorf("o jar do cliente passou a ver a resposta intermediária: WrapOptions.Jar pode ter deixado de ser necessário")
		}
	})

	t.Run("com o jar o cookie volta e fica guardado", func(t *testing.T) {
		s.nonce, s.received, secondTripCookie = 0, nil, ""
		jar, _ := cookiejar.New(nil)
		cli := &http.Client{Jar: jar, Transport: sch.Wrap(testTransport(t), WrapOptions{Jar: jar})}
		req, _ := http.NewRequest("GET", srv.URL+"/x", nil)
		// Um cookie escrito à mão tem de sobreviver intacto, inclusive o valor
		// que http.Cookie reescreveria.
		req.Header.Set("Cookie", `manual="a b"; sessao=antiga`)
		resp, err := cli.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("status %d: %s", resp.StatusCode, s.reason)
		}
		if secondTripCookie != `manual="a b"; sessao=dada-no-401` {
			t.Errorf("Cookie na segunda ida = %q", secondTripCookie)
		}
		if cs := jar.Cookies(u); len(cs) != 1 || cs[0].Value != "dada-no-401" {
			t.Errorf("jar = %v", cs)
		}
	})
}

// TestDigestOnlyAnswersInitialOrigin: um redirecionamento leva a requisição a
// outro servidor, que desafia. A resposta ao desafio carrega um hash da senha
// — não é para ele.
func TestDigestOnlyAnswersInitialOrigin(t *testing.T) {
	other := &digestServer{user: "u", pass: "p", realm: "r", qop: "auth"}
	otherSrv := httptest.NewServer(other)
	defer otherSrv.Close()
	// O mesmo endereço por outro nome de host: para o cliente é outra origem.
	dest := strings.Replace(otherSrv.URL, "127.0.0.1", "localhost", 1) + "/fim"
	src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, dest, http.StatusFound)
	}))
	defer src.Close()

	sch := newScheme(t, KindDigest, Params{"username": "u", "password": "p"}, Options{})
	for _, follow := range []bool{false, true} {
		other.received = nil
		cli := &http.Client{Transport: sch.Wrap(testTransport(t), WrapOptions{FollowAuth: follow})}
		resp, err := cli.Get(src.URL + "/inicio")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		wantStatus, wantTrips := 401, 1
		if follow {
			wantStatus, wantTrips = 200, 2
		}
		if resp.StatusCode != wantStatus || len(other.received) != wantTrips {
			t.Errorf("FollowAuth=%v: status %d em %d idas ao outro servidor; queria %d em %d",
				follow, resp.StatusCode, len(other.received), wantStatus, wantTrips)
		}
	}
}

func TestDigestSign(t *testing.T) {
	// Sem realm e nonce a credencial depende do desafio: Sign avisa, e o
	// preview sai sem ela.
	noChallenge := newScheme(t, KindDigest, Params{"username": "Mufasa", "password": "Circle of Life"}, Options{})
	req, _ := http.NewRequest("GET", "http://example.org/dir/index.html", nil)
	if err := noChallenge.Sign(req); !errors.Is(err, ErrNeedsChallenge) {
		t.Fatalf("erro = %v, quer ErrNeedsChallenge", err)
	}
	if req.Header.Get("Authorization") != "" {
		t.Error("nada deveria ter sido posto na requisição")
	}

	// Pré-preenchido, com os valores da RFC 7616 §3.9.1: o header sai igual
	// ao do vetor, com o cnonce vindo de Options.
	prefilled := newScheme(t, KindDigest, Params{
		"username": "Mufasa", "password": "Circle of Life", "realm": "http-auth@example.org",
		"nonce": "7ypf/xlj9XXwfDPEoM4URrv/xwf94BcCAzFZH4GiTo0v", "algorithm": "sha-256", "qop": "auth",
		"nonceCount": "1", "opaque": "FQhe/qaU925kfnzjCev0ciny7QMkPqMAFRtzCUYo5tdS",
	}, Options{NewNonce: func() string { return "f2/wE4q74E6zIJEtWaHKaf5wv/H5QzzpXusqGemxURZJ" }})
	if err := prefilled.Sign(req); err != nil {
		t.Fatal(err)
	}
	want := `Digest username="Mufasa", realm="http-auth@example.org", ` +
		`nonce="7ypf/xlj9XXwfDPEoM4URrv/xwf94BcCAzFZH4GiTo0v", uri="/dir/index.html", ` +
		`algorithm=SHA-256, response="753927fa0e85d155564e2e272a28d1802ca10daf4496794697cf8db5856cb6c1", ` +
		`opaque="FQhe/qaU925kfnzjCev0ciny7QMkPqMAFRtzCUYo5tdS", qop=auth, nc=00000001, ` +
		`cnonce="f2/wE4q74E6zIJEtWaHKaf5wv/H5QzzpXusqGemxURZJ"`
	if got := req.Header.Get("Authorization"); got != want {
		t.Errorf("header =\n%s\nquer\n%s", got, want)
	}

	// auth-int precisa do corpo: sem GetBody, erro em vez de hash errado.
	withBody := newScheme(t, KindDigest, Params{"username": "u", "password": "p", "realm": "r", "nonce": "n", "qop": "auth-int"}, Options{})
	req, _ = http.NewRequest("POST", "http://example.org/", io.NopCloser(strings.NewReader("corpo")))
	if err := withBody.Sign(req); !errors.Is(err, ErrBodyNotReplayable) {
		t.Errorf("erro = %v, quer ErrBodyNotReplayable", err)
	}
}
