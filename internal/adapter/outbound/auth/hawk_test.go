package auth

import (
	"errors"
	"hash"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

func mustURL(t *testing.T, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// bodyHashFn adapta um corpo em memória ao que hawkPayloadHash espera.
func bodyHashFn(body string) func(hash.Hash) error {
	return func(h hash.Hash) error { _, err := io.WriteString(h, body); return err }
}

// Credenciais do exemplo da documentação do Hawk (API.md, "Protocol Example").
const (
	hawkID  = "dh37fgj492je"
	hawkKey = "werxhqb98rpaxn39848xrunpaw3489ruxnpa98w4rxn"
)

func TestHawkDocumentationExample(t *testing.T) {
	p := hawkParams{ID: hawkID, Key: hawkKey, Algorithm: "sha256", Method: "GET",
		URL:       mustURL(t, "http://example.com:8000/resource/1?b=1&a=2"),
		Timestamp: 1353832234, Nonce: "j4h3g2", Ext: "some-app-ext-data"}

	wantNorm := "hawk.1.header\n1353832234\nj4h3g2\nGET\n/resource/1?b=1&a=2\nexample.com\n8000\n\nsome-app-ext-data\n"
	if got := hawkNormalized(p); got != wantNorm {
		t.Fatalf("normalizada =\n%q\nquer\n%q", got, wantNorm)
	}
	h, err := hawkAuthorization(p)
	if err != nil {
		t.Fatal(err)
	}
	want := `Hawk id="dh37fgj492je", ts="1353832234", nonce="j4h3g2", ext="some-app-ext-data", mac="6R4rV5iE+NPoym+WwjeHzjAGXUtLNIxmo1vpMofpLAE="`
	if h != want {
		t.Errorf("header =\n%s\nquer\n%s", h, want)
	}
}

func TestHawkPayloadExample(t *testing.T) {
	// Documentação do Hawk, "Payload Validation".
	hash, err := hawkPayloadHash("sha256", "text/plain", bodyHashFn("Thank you for flying Hawk"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "Yi9LfIIFRtBEPt74PVmbTF/xVAwPn7ub15ePICfgnuY="; hash != want {
		t.Fatalf("hash do corpo = %s, quer %s", hash, want)
	}
	// Content-Type com parâmetros e maiúsculas dá o mesmo hash.
	if other, _ := hawkPayloadHash("sha256", "Text/Plain; charset=utf-8", bodyHashFn("Thank you for flying Hawk")); other != hash {
		t.Errorf("normalização do tipo: %s != %s", other, hash)
	}
	p := hawkParams{ID: hawkID, Key: hawkKey, Algorithm: "sha256", Method: "POST",
		URL:       mustURL(t, "http://example.com:8000/resource/1?b=1&a=2"),
		Timestamp: 1353832234, Nonce: "j4h3g2", Ext: "some-app-ext-data", Hash: hash}
	wantNorm := "hawk.1.header\n1353832234\nj4h3g2\nPOST\n/resource/1?b=1&a=2\nexample.com\n8000\nYi9LfIIFRtBEPt74PVmbTF/xVAwPn7ub15ePICfgnuY=\nsome-app-ext-data\n"
	if got := hawkNormalized(p); got != wantNorm {
		t.Fatalf("normalizada =\n%q\nquer\n%q", got, wantNorm)
	}
	h, _ := hawkAuthorization(p)
	want := `Hawk id="dh37fgj492je", ts="1353832234", nonce="j4h3g2", hash="Yi9LfIIFRtBEPt74PVmbTF/xVAwPn7ub15ePICfgnuY=", ext="some-app-ext-data", mac="aSe1DERmZuRl3pI36/9BdZmnErTw3sNzOOAUlfeKjVw="`
	if h != want {
		t.Errorf("header =\n%s\nquer\n%s", h, want)
	}
}

// TestHawkDerived cobre o que a documentação não exemplifica: app e dlg,
// sha1, porta padrão e ext com caracteres a escapar. O mac não tem fonte
// oficial: é o valor da função de referência, travado contra regressão.
func TestHawkDerived(t *testing.T) {
	base := hawkParams{ID: hawkID, Key: hawkKey, Method: "GET", Timestamp: 1353832234, Nonce: "j4h3g2"}

	p := base
	p.URL, p.Algorithm, p.App, p.Dlg = mustURL(t, "https://Example.COM/resource/1?b=1&a=2"), "sha1", "app-1", "dlg-1"
	wantNorm := "hawk.1.header\n1353832234\nj4h3g2\nGET\n/resource/1?b=1&a=2\nexample.com\n443\n\n\napp-1\ndlg-1\n"
	if got := hawkNormalized(p); got != wantNorm {
		t.Errorf("normalizada =\n%q\nquer\n%q", got, wantNorm)
	}
	h, _ := hawkAuthorization(p)
	if want := `Hawk id="dh37fgj492je", ts="1353832234", nonce="j4h3g2", mac="NLeBLoUsj4FFvd1O2eEdua5XU1s=", app="app-1", dlg="dlg-1"`; h != want {
		t.Errorf("sha1 + app + dlg:\n%s\nquer\n%s", h, want)
	}

	p = base
	p.URL, p.App = mustURL(t, "http://example.com"), "so-app"
	if got, want := hawkNormalized(p), "hawk.1.header\n1353832234\nj4h3g2\nGET\n/\nexample.com\n80\n\n\nso-app\n\n"; got != want {
		t.Errorf("app sem dlg: %q, quer %q", got, want)
	}

	// Na string normalizada o ext escapa \ e quebra de linha; no header, \ e ".
	p = base
	p.URL, p.Ext = mustURL(t, "http://example.com:8000/x"), "a\\b\n\"c\""
	if got, want := hawkNormalized(p), "hawk.1.header\n1353832234\nj4h3g2\nGET\n/x\nexample.com\n8000\n\na\\\\b\\n\"c\"\n"; got != want {
		t.Errorf("ext escapado: %q, quer %q", got, want)
	}
	p.Ext = `a\b"c"`
	if h, _ = hawkAuthorization(p); !strings.Contains(h, `ext="a\\b\"c\""`) {
		t.Errorf("ext no header: %s", h)
	}
	if _, err := hawkMAC(hawkParams{Algorithm: "md5", URL: p.URL}); err == nil {
		t.Error("algoritmo desconhecido deveria falhar")
	}
}

// TestHawkViaAPI aciona os dois exemplos da documentação por uma
// *http.Request, com os parâmetros do Postman.
func TestHawkViaAPI(t *testing.T) {
	p := Params{"authId": hawkID, "authKey": hawkKey, "algorithm": "sha256", "extraData": "some-app-ext-data",
		"timestamp": "1353832234", "nonce": "j4h3g2", "user": "ignorado"}
	req, _ := http.NewRequest("GET", "http://example.com:8000/resource/1?b=1&a=2", nil)
	if err := newScheme(t, KindHawk, p, Options{}).Sign(req); err != nil {
		t.Fatal(err)
	}
	if got, want := req.Header.Get("Authorization"), `Hawk id="dh37fgj492je", ts="1353832234", nonce="j4h3g2", ext="some-app-ext-data", mac="6R4rV5iE+NPoym+WwjeHzjAGXUtLNIxmo1vpMofpLAE="`; got != want {
		t.Errorf("GET:\n got %s\nquer %s", got, want)
	}

	// O host assinado é o do header Host, que pode não ser o da URL.
	req, _ = http.NewRequest("GET", "http://127.0.0.1:9/resource/1?b=1&a=2", nil)
	req.Host = "example.com:8000"
	if err := newScheme(t, KindHawk, p, Options{}).Sign(req); err != nil {
		t.Fatal(err)
	}
	if got := req.Header.Get("Authorization"); !strings.HasSuffix(got, `mac="6R4rV5iE+NPoym+WwjeHzjAGXUtLNIxmo1vpMofpLAE="`) {
		t.Errorf("Host sobrescrito: %s", got)
	}

	delete(p, "algorithm") // o padrão é sha256
	p["includePayloadHash"] = "true"
	withPayload := newScheme(t, KindHawk, p, Options{})
	req, _ = http.NewRequest("POST", "http://example.com:8000/resource/1?b=1&a=2", strings.NewReader("Thank you for flying Hawk"))
	req.Header.Set("Content-Type", "text/plain")
	if err := withPayload.Sign(req); err != nil {
		t.Fatal(err)
	}
	if got, want := req.Header.Get("Authorization"), `Hawk id="dh37fgj492je", ts="1353832234", nonce="j4h3g2", hash="Yi9LfIIFRtBEPt74PVmbTF/xVAwPn7ub15ePICfgnuY=", ext="some-app-ext-data", mac="aSe1DERmZuRl3pI36/9BdZmnErTw3sNzOOAUlfeKjVw="`; got != want {
		t.Errorf("POST:\n got %s\nquer %s", got, want)
	}
	// O corpo continua inteiro depois de assinado.
	if b, _ := io.ReadAll(req.Body); string(b) != "Thank you for flying Hawk" {
		t.Errorf("o corpo foi consumido pela assinatura: %q", b)
	}
	req, _ = http.NewRequest("POST", "http://example.com/", io.NopCloser(strings.NewReader("corpo")))
	if err := withPayload.Sign(req); !errors.Is(err, ErrBodyNotReplayable) {
		t.Errorf("erro = %v, quer ErrBodyNotReplayable", err)
	}

	// Sem timestamp e nonce nos parâmetros, saem do relógio e do gerador: seis
	// alfanuméricos, como no Postman.
	generated := newScheme(t, KindHawk, Params{"authId": "id", "authKey": "k", "app": "a", "delegation": "d"},
		Options{Now: func() time.Time { return time.Unix(1700000000, 0) }})
	req, _ = http.NewRequest("GET", "https://example.com/", nil)
	if err := generated.Sign(req); err != nil {
		t.Fatal(err)
	}
	pattern := regexp.MustCompile(`^Hawk id="id", ts="1700000000", nonce="[A-Za-z0-9]{6}", mac="[A-Za-z0-9+/=]+", app="a", dlg="d"$`)
	if got := req.Header.Get("Authorization"); !pattern.MatchString(got) {
		t.Errorf("header gerado: %s", got)
	}
}
