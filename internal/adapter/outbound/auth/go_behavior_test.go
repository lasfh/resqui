package auth

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// Os testes deste arquivo prendem comportamentos da stdlib do Go em que o
// desenho do pacote se apoia. Se uma versão nova do Go mudar algum, o teste
// indica qual premissa deixou de valer.

// TestGoClientErrorIncludesQuery: o erro do http.Client contém a URL inteira,
// query incluída; o erro interno (url.Error.Err), não. É por isso que
// credencial na query (API key, token, URL pré-assinada) obriga quem loga a
// desembrulhar o *url.Error.
func TestGoClientErrorIncludesQuery(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	addr := srv.URL
	srv.Close() // porta fechada: a conexão falha
	cli := &http.Client{Transport: testTransport(t)}
	_, err := cli.Get(addr + "/r?api_key=marcador-na-query")
	var ue *url.Error
	if !errors.As(err, &ue) {
		t.Fatalf("erro = %T, quer *url.Error", err)
	}
	if !strings.Contains(err.Error(), "marcador-na-query") {
		t.Error("o erro do cliente deixou de trazer a query: a precaução de desembrulhar pode ter ficado desnecessária")
	}
	if strings.Contains(ue.Err.Error(), "marcador-na-query") {
		t.Error("o erro interno passou a trazer a query: desembrulhar o *url.Error já não basta")
	}
}

// TestGoCrossHostRedirect: num redirecionamento para outro host o cliente
// tira Authorization, mas mantém headers próprios de credencial; e o
// transporte é chamado de novo a cada salto. Os três juntos são o motivo de o
// pacote assinar um clone dentro do transporte.
func TestGoCrossHostRedirect(t *testing.T) {
	var other http.Header
	dest := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { other = r.Header.Clone() }))
	defer dest.Close()
	// 127.0.0.1 e localhost são hosts diferentes para o cliente.
	toOtherHost := strings.Replace(dest.URL, "127.0.0.1", "localhost", 1)
	src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, toOtherHost+"/fim", http.StatusTemporaryRedirect)
	}))
	defer src.Close()

	hops := 0
	base := testTransport(t)
	cli := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		hops++
		return base.RoundTrip(r)
	})}
	req, _ := http.NewRequest("GET", src.URL, nil)
	req.Header.Set("Authorization", "Bearer x")
	req.Header.Set("X-Api-Key", "k")
	req.Header.Set("X-Amz-Security-Token", "s")
	resp, err := cli.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if hops != 2 {
		t.Errorf("transporte chamado %d vez(es), quer 2: reassinar por salto depende disso", hops)
	}
	if other.Get("Authorization") != "" {
		t.Error("o cliente passou a levar Authorization para outro host")
	}
	if other.Get("X-Api-Key") == "" || other.Get("X-Amz-Security-Token") == "" {
		t.Log("o cliente passou a tirar headers próprios num salto entre hosts; a guarda do transporte continua valendo")
	}
}

// TestGoHostHeaderIgnored: Header["Host"] não vai para a rede; vale req.Host.
// Os assinadores que cobrem o host (AWS, Hawk, EdgeGrid, OAuth 1) leem req.Host
// por isso.
func TestGoHostHeaderIgnored(t *testing.T) {
	var received string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { received = r.Host }))
	defer srv.Close()
	cli := &http.Client{Transport: testTransport(t)}

	req, _ := http.NewRequest("GET", srv.URL, nil)
	req.Header.Set("Host", "escrito.example.com")
	resp, err := cli.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if received == "escrito.example.com" {
		t.Error("o cliente passou a respeitar Header[\"Host\"]")
	}

	req, _ = http.NewRequest("GET", srv.URL, nil)
	req.Host = "de.verdade.example.com"
	resp, err = cli.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if received != "de.verdade.example.com" {
		t.Errorf("req.Host não chegou: %q", received)
	}
}

// A premissa de que o fmt não chama Format por campo não exportado é travada
// em secret_test.go (TestSecretInUnexportedField).
