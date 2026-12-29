package auth

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// TestTransportRedirects é a razão de a assinatura morar no
// transporte: num 307 com corpo, cada salto tem de chegar com assinatura
// válida para a URL dele; e nada do que o esquema põe pode chegar a outra
// origem — nem os headers que o cliente do Go não limpa sozinho.
func TestTransportRedirects(t *testing.T) {
	creds := awsCreds{SecretKey: awsParams["secretKey"]}
	type seenReq struct {
		host, path, body string
		h                http.Header
		sigOK            bool
	}
	var seen []seenReq
	var target string // destino do redirecionamento
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		v := seenReq{host: r.Host, path: r.URL.Path, body: string(body), h: r.Header.Clone()}
		if r.Header.Get("Authorization") != "" {
			received, recomputed := verifyAWS(r, body, creds)
			v.sigOK = received == recomputed
		}
		seen = append(seen, v)
		if r.URL.Path == "/inicio" {
			// 307 preserva método e corpo: o caso que exige reassinar com corpo.
			http.Redirect(w, r, target, http.StatusTemporaryRedirect)
		}
	}))
	defer srv.Close()
	otherHost := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
	sch := newScheme(t, KindAWSv4, withParams(awsParams, "sessionToken", "token-de-sessao"), Options{})

	send := func(t *testing.T, followAuth bool) (signedCount int) {
		t.Helper()
		seen = nil
		cli := &http.Client{Transport: sch.Wrap(testTransport(t), WrapOptions{
			FollowAuth: followAuth,
			OnRequest: func(r *http.Request) {
				if r.Header.Get("Authorization") != "" {
					signedCount++
				}
			},
		})}
		req, _ := http.NewRequest("POST", srv.URL+"/inicio", bytes.NewReader([]byte(`{"a":1}`)))
		req.Header.Set("Content-Type", "application/json")
		hostBefore, queryBefore := req.Host, req.URL.RawQuery
		resp, err := cli.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		// A requisição do chamador nunca recebe credencial: é o que impede o
		// vazamento nos saltos seguintes.
		if req.Header.Get("Authorization") != "" || req.Header.Get("X-Amz-Security-Token") != "" ||
			req.Host != hostBefore || req.URL.RawQuery != queryBefore {
			t.Error("a requisição original foi alterada pelo transporte")
		}
		return signedCount
	}

	t.Run("mesma origem: reassina para a URL nova, com o corpo", func(t *testing.T) {
		target = srv.URL + "/fim"
		if n := send(t, false); n != 2 {
			t.Errorf("%d requisições assinadas, quer 2", n)
		}
		if len(seen) != 2 || !seen[0].sigOK || !seen[1].sigOK {
			t.Fatalf("as duas idas deveriam chegar com assinatura válida: %d idas", len(seen))
		}
		if seen[1].path != "/fim" || seen[1].body != `{"a":1}` {
			t.Errorf("segunda ida: caminho %q, corpo %q", seen[1].path, seen[1].body)
		}
		if seen[0].h.Get("Authorization") == seen[1].h.Get("Authorization") {
			t.Error("a assinatura do segundo salto deveria ser outra (o caminho mudou)")
		}
	})

	t.Run("outra origem: nada de credencial segue", func(t *testing.T) {
		target = otherHost + "/fim"
		if n := send(t, false); n != 1 {
			t.Errorf("%d requisições assinadas, quer 1", n)
		}
		last := seen[len(seen)-1]
		if last.path != "/fim" {
			t.Fatalf("o redirecionamento não chegou")
		}
		for _, name := range []string{"Authorization", "X-Amz-Security-Token", "X-Amz-Date", "X-Amz-Content-Sha256"} {
			if last.h.Get(name) != "" {
				t.Errorf("%s vazou para a outra origem", name)
			}
		}
	})

	t.Run("outra origem com FollowAuth: reassina para o host novo", func(t *testing.T) {
		target = otherHost + "/fim"
		if n := send(t, true); n != 2 {
			t.Errorf("%d requisições assinadas, quer 2", n)
		}
		last := seen[len(seen)-1]
		if !last.sigOK || !strings.HasPrefix(last.host, "localhost:") {
			t.Errorf("segunda ida: host %s, assinatura válida=%v", last.host, last.sigOK)
		}
	})
}

// TestTransportQueryCredential: a API key posta na query também não
// acompanha a requisição a outra origem — a URL que o cliente guarda para
// resolver o redirecionamento é a original, sem ela.
func TestTransportQueryCredential(t *testing.T) {
	var queries []string
	var target string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.RawQuery)
		if r.URL.Path == "/inicio" {
			http.Redirect(w, r, target, http.StatusFound)
		}
	}))
	defer srv.Close()
	sch := newScheme(t, KindAPIKey, Params{"key": "api_key", "value": "chave", "in": "query"}, Options{})

	for _, c := range []struct{ name, dest, want string }{
		{"mesma origem", srv.URL + "/fim?z=1", "z=1&api_key=chave"},
		{"outra origem", strings.Replace(srv.URL, "127.0.0.1", "localhost", 1) + "/fim?z=1", "z=1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			queries, target = nil, c.dest
			cli := &http.Client{Transport: sch.Wrap(testTransport(t), WrapOptions{})}
			resp, err := cli.Get(srv.URL + "/inicio?a=1")
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if len(queries) != 2 || queries[0] != "a=1&api_key=chave" || queries[1] != c.want {
				t.Errorf("queries = %q, quer [a=1&api_key=chave %s]", queries, c.want)
			}
		})
	}
}

func TestScope(t *testing.T) {
	u := func(s string) *url.URL {
		p, err := url.Parse(s)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	for _, c := range []struct {
		initial, dest string
		want          bool
	}{
		{"https://api.example.com/a", "https://api.example.com/b?x=1", true},
		{"https://api.example.com/a", "https://API.Example.com:443/b", true}, // caixa e porta padrão
		{"http://api.example.com:80/a", "http://api.example.com/b", true},
		{"http://api.example.com/a", "https://api.example.com/b", true},       // promoção para TLS
		{"ws://api.example.com/a", "wss://api.example.com/b", true},           // idem, no socket
		{"https://api.example.com/a", "http://api.example.com/b", false},      // rebaixamento
		{"https://api.example.com/a", "https://outro.example.com/b", false},   // outro host
		{"https://api.example.com/a", "https://sub.api.example.com/b", false}, // subdomínio é outro host
		{"https://api.example.com/a", "https://api.example.com:8443/b", false},
		{"http://localhost:3000/a", "http://localhost:4000/b", false},  // outro serviço na mesma máquina
		{"http://localhost:3000/a", "https://localhost:3000/b", false}, // só a porta padrão é promoção
		{"http://api.example.com:8080/a", "https://api.example.com/b", false},
	} {
		sc := &scope{}
		if !sc.allows(u(c.initial)) {
			t.Fatalf("a primeira requisição sempre está no alcance: %s", c.initial)
		}
		if got := sc.allows(u(c.dest)); got != c.want {
			t.Errorf("%s → %s: allows = %v, quer %v", c.initial, c.dest, got, c.want)
		}
		if follow := (&scope{follow: true}); !follow.allows(u(c.initial)) || !follow.allows(u(c.dest)) {
			t.Errorf("com FollowAuth tudo está no alcance: %s → %s", c.initial, c.dest)
		}
	}
}

// roundTripFunc faz de uma função um http.RoundTripper.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// trackedBody registra se foi fechado.
type trackedBody struct {
	io.Reader
	closed bool
}

func (c *trackedBody) Close() error { c.closed = true; return nil }

// TestTransportClosesBodyOnFailure: quem implementa RoundTrip tem de
// fechar o corpo da requisição também quando devolve erro antes de enviar.
func TestTransportClosesBodyOnFailure(t *testing.T) {
	base := roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Error("a requisição não deveria ter saído")
		return nil, errors.New("não era para chegar aqui")
	})

	// AWS precisa ler o corpo, e este não tem GetBody.
	body := &trackedBody{Reader: strings.NewReader("corpo")}
	req, _ := http.NewRequest("POST", "https://example.amazonaws.com/", body)
	_, err := newScheme(t, KindAWSv4, awsParams, Options{}).Wrap(base, WrapOptions{}).RoundTrip(req)
	if !errors.Is(err, ErrBodyNotReplayable) || !body.closed {
		t.Errorf("erro = %v, corpo fechado = %v", err, body.closed)
	}
	if !strings.Contains(err.Error(), "awsv4") {
		t.Errorf("o erro deveria dizer qual esquema falhou: %v", err)
	}

	// NTLM sobre um transporte que não é *http.Transport: Wrap não devolve
	// erro, então quem explica é o transporte devolvido.
	body = &trackedBody{Reader: strings.NewReader("corpo")}
	req, _ = http.NewRequest("POST", "https://example.com/", body)
	ntlm := newScheme(t, KindNTLM, Params{"username": "u", "password": "p"}, Options{})
	_, err = ntlm.Wrap(base, WrapOptions{}).RoundTrip(req)
	if err == nil || !strings.Contains(err.Error(), "HTTP/1.1") || !body.closed {
		t.Errorf("erro = %v, corpo fechado = %v", err, body.closed)
	}
}
