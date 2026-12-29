package auth

import (
	"bytes"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestOAuth1PercentEncode(t *testing.T) {
	// Tabela "Parameter Encoding" dos casos de teste do wiki do OAuth (OAuth
	// Core 1.0 §5.1), mais os reservados que o encodeURIComponent deixa passar
	// e os pares da RFC 5849 §3.4.1.3.
	for in, want := range map[string]string{
		"abcABC123": "abcABC123", "-._~": "-._~", "%": "%25", "+": "%2B", "&=*": "%26%3D%2A",
		"\n": "%0A", " ": "%20", "\x7f": "%7F", "\u0080": "%C2%80", "、": "%E3%80%81",
		"!'()*": "%21%27%28%29%2A", "r b": "r%20b", "=%3D": "%3D%253D", "c@": "c%40",
	} {
		if got := percentEncode(in); got != want {
			t.Errorf("percentEncode(%q) = %q, quer %q", in, got, want)
		}
	}
}

func TestOAuth1BaseURI(t *testing.T) {
	// RFC 5849 §3.4.1.2 (os dois primeiros são os exemplos da própria RFC).
	for in, want := range map[string]string{
		"http://EXAMPLE.COM:80/r%20v/X?id=123":   "http://example.com/r%20v/X",
		"https://www.example.net:8080/?q=1":      "https://www.example.net:8080/",
		"HTTPS://Example.com:443":                "https://example.com/",
		"http://example.com:443/a":               "http://example.com:443/a",
		"https://photos.example.net/initiate#fr": "https://photos.example.net/initiate",
		"http://[::1]:8080/x":                    "http://[::1]:8080/x",
	} {
		if got := oauth1BaseURI(mustURL(t, in)); got != want {
			t.Errorf("oauth1BaseURI(%q) = %q, quer %q", in, got, want)
		}
	}
}

func TestOAuth1Normalization(t *testing.T) {
	// Casos "Normalize Request Parameters" do wiki (OAuth Core 1.0 §9.1.1).
	for in, want := range map[string]string{
		"name": "name=", "a=b": "a=b", "a=b&c=d": "a=b&c=d",
		"a=x!y&a=x+y": "a=x%20y&a=x%21y", "x!y=a&x=a": "x=a&x%21y=a",
	} {
		if got := oauth1NormalizeParams(parseForm(in)); got != want {
			t.Errorf("normalizar(%q) = %q, quer %q", in, got, want)
		}
	}
}

// rfc5849Example3 é a requisição da RFC 5849 §3.1/§3.4.1: query na URL e corpo
// de formulário, com nome repetido, valor vazio e "+".
func rfc5849Example3(t *testing.T) (*url.URL, []pair) {
	u := mustURL(t, "http://example.com/request?b5=%3D%253D&a3=a&c%40=&a2=r%20b")
	params := []pair{
		{"oauth_consumer_key", "9djdj82h48djs9d2"},
		{"oauth_token", "kkk9d7dh3k39sjv7"},
		{"oauth_signature_method", "HMAC-SHA1"},
		{"oauth_timestamp", "137131201"},
		{"oauth_nonce", "7d8f3e4a"},
	}
	return u, append(params, parseForm("c2&a3=2+q")...) // corpo form-urlencoded
}

func TestOAuth1RFC5849Section3(t *testing.T) {
	u, params := rfc5849Example3(t)

	wantNorm := "a2=r%20b&a3=2%20q&a3=a&b5=%3D%253D&c%40=&c2=&oauth_consumer_key=9dj" +
		"dj82h48djs9d2&oauth_nonce=7d8f3e4a&oauth_signature_method=HMAC-SHA1" +
		"&oauth_timestamp=137131201&oauth_token=kkk9d7dh3k39sjv7"
	if got := oauth1NormalizeParams(append(parseForm(u.RawQuery), params...)); got != wantNorm {
		t.Errorf("§3.4.1.3.2 normalizado =\n%s\nquer\n%s", got, wantNorm)
	}

	wantBase := "POST&http%3A%2F%2Fexample.com%2Frequest&a2%3Dr%2520b%26a3%3D2%2520q" +
		"%26a3%3Da%26b5%3D%253D%25253D%26c%2540%3D%26c2%3D%26oauth_consumer_" +
		"key%3D9djdj82h48djs9d2%26oauth_nonce%3D7d8f3e4a%26oauth_signature_m" +
		"ethod%3DHMAC-SHA1%26oauth_timestamp%3D137131201%26oauth_token%3Dkkk" +
		"9d7dh3k39sjv7"
	base := oauth1BaseString("POST", u, params)
	if base != wantBase {
		t.Fatalf("§3.4.1.1 base string =\n%s\nquer\n%s", base, wantBase)
	}

	// Errata 2550 (Verified): a assinatura impressa na RFC foi calculada como
	// se o método fosse GET. Os segredos vêm da própria errata.
	sig, err := oauth1Sign("HMAC-SHA1", base, "j49sk3j29djd", "dh893hdasih9", nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := "r6/TJjbCOr97/+UU0NsvSne7s5g="; sig != want {
		t.Errorf("assinatura (POST, errata 2550) = %s, quer %s", sig, want)
	}
	// Esquecer o encode do valor da assinatura no header é o erro mais comum.
	if got, want := percentEncode(sig), "r6%2FTJjbCOr97%2F%2BUU0NsvSne7s5g%3D"; got != want {
		t.Errorf("assinatura codificada = %s, quer %s", got, want)
	}
	sigGET, _ := oauth1Sign("HMAC-SHA1", oauth1BaseString("GET", u, params), "j49sk3j29djd", "dh893hdasih9", nil)
	if want := "bYT5CMsGcbgUdFHObYMEfcx6bsw="; sigGET != want {
		t.Errorf("assinatura impressa na RFC (GET) = %s, quer %s", sigGET, want)
	}
}

// TestOAuth1MethodsWithoutOfficialVector trava os métodos que a RFC não cobre, sobre
// a base string da §3.4.1.1 (valores conferidos contra OpenSSL `dgst -hmac` e
// `dgst -sign`, ambos determinísticos).
func TestOAuth1MethodsWithoutOfficialVector(t *testing.T) {
	u, params := rfc5849Example3(t)
	base := oauth1BaseString("POST", u, params)
	key := wikiKey(t)
	for method, want := range map[string]string{
		"HMAC-SHA256": "lIfydhbOitvsm4DvUwgM0NdR1Mzd08HnXI+q+EG0QKo=",
		"HMAC-SHA512": "RKWkyty/iIQv+x55z7Y5GbLshaBePNBOxQ4ff7HBEDx1Tqd7XmyvZ7ymqcr8tg1VQPsoJhslOowtfjTdhTBnnQ==",
		"RSA-SHA1":    "Xflh6L25E9GT5Wg5u+C4LUaS2cbebUIkz5oy5Pf1PQWMgNAGG+q0gHwjslbDKEBkENghony7BQgD/TpHcDnrDKWziOU2UbfrjdbUK3Ofx3fKhZpbDvfp+6DP0R0n91UZEJJIWizvKA1HMFUeuVGiei9XJsMK/HMZCu1c64CKwek=",
		"RSA-SHA256":  "tDocy+CDVhf0Qp77J8ehxBpyhuAF3Uxz+8Up/bDhAhvPOCazephha4NkSkXBANpJg4HGHtbfZK4D39+cH+dvwbQbJujw455Dy+vYckKTW5vwIeTFGTO4xfJo4upNkPL52y5aJcdGTqPVax6FSzSKvmFr7ve5WbXXy8ndBrN4koE=",
		"RSA-SHA512":  "KL9v2d0TFomKpvkOhxmu22//N2cgjfq1tfriEa8pNKUKnPSo3V5MUInSxjEImGccBkjabLt6L7d3yezKoc2cMUQ2jX1tAf9UBbwhzKrKT7uwjsG3BL3++XrkqX48m8Y7zStz5dfWqy3hL/vCZlp+Y0ZAkXbjOwkelcW5sidDook=",
	} {
		sig, err := oauth1Sign(method, base, "j49sk3j29djd", "dh893hdasih9", key)
		if err != nil || sig != want {
			t.Errorf("%s = %s (%v)\n   quer %s", method, sig, err, want)
		}
	}
	if _, err := oauth1Sign("HMAC-MD5", base, "a", "b", nil); err == nil {
		t.Error("método desconhecido deveria falhar")
	}
	if _, err := oauth1Sign("RSA-SHA1", base, "a", "b", nil); err == nil {
		t.Error("RSA sem chave deveria falhar")
	}
}

func TestOAuth1RFC5849Section1_2(t *testing.T) {
	cases := []struct {
		name, method, url string
		params            []pair
		tokenSecret       string
		want              string
	}{
		{
			name: "credenciais temporárias", method: "POST", url: "https://photos.example.net/initiate",
			params: []pair{
				{"oauth_consumer_key", "dpf43f3p2l4k3l03"}, {"oauth_signature_method", "HMAC-SHA1"},
				{"oauth_timestamp", "137131200"}, {"oauth_nonce", "wIjqoS"},
				{"oauth_callback", "http://printer.example.com/ready"},
			},
			want: "74KNZJeDHnMBp0EMJ9ZHt/XKycU=",
		},
		{
			name: "troca por token", method: "POST", url: "https://photos.example.net/token",
			params: []pair{
				{"oauth_consumer_key", "dpf43f3p2l4k3l03"}, {"oauth_token", "hh5s93j4hdidpola"},
				{"oauth_signature_method", "HMAC-SHA1"}, {"oauth_timestamp", "137131201"},
				{"oauth_nonce", "walatlh"}, {"oauth_verifier", "hfdp7dh39dks9884"},
			},
			tokenSecret: "hdhd0244k9j7ao03",
			want:        "gKgrFCywp7rO0OXSjdot/IHF7IU=",
		},
		{
			name: "recurso protegido", method: "GET", url: "http://photos.example.net/photos?file=vacation.jpg&size=original",
			params: []pair{
				{"oauth_consumer_key", "dpf43f3p2l4k3l03"}, {"oauth_token", "nnch734d00sl2jdk"},
				{"oauth_signature_method", "HMAC-SHA1"}, {"oauth_timestamp", "137131202"},
				{"oauth_nonce", "chapoH"},
			},
			tokenSecret: "pfkkdhi9sl3r4s00",
			want:        "MdpQcU8iPSUjWoN/UDMsK2sui9I=",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			base := oauth1BaseString(c.method, mustURL(t, c.url), c.params)
			sig, err := oauth1Sign("HMAC-SHA1", base, "kd94hf93k423kf44", c.tokenSecret, nil)
			if err != nil {
				t.Fatal(err)
			}
			if sig != c.want {
				t.Errorf("assinatura = %s, quer %s\nbase: %s", sig, c.want, base)
			}
		})
	}
}

func TestOAuth1HeaderRFC5849(t *testing.T) {
	// §1.2: o header do pedido de credenciais temporárias.
	params := []pair{
		{"oauth_consumer_key", "dpf43f3p2l4k3l03"}, {"oauth_signature_method", "HMAC-SHA1"},
		{"oauth_timestamp", "137131200"}, {"oauth_nonce", "wIjqoS"},
		{"oauth_callback", "http://printer.example.com/ready"},
		{"oauth_signature", "74KNZJeDHnMBp0EMJ9ZHt/XKycU="},
		{"nao_oauth", "fica de fora"},
	}
	want := `OAuth realm="Photos", oauth_consumer_key="dpf43f3p2l4k3l03", oauth_signature_method="HMAC-SHA1", ` +
		`oauth_timestamp="137131200", oauth_nonce="wIjqoS", ` +
		`oauth_callback="http%3A%2F%2Fprinter.example.com%2Fready", ` +
		`oauth_signature="74KNZJeDHnMBp0EMJ9ZHt%2FXKycU%3D"`
	if got := oauth1AuthorizationHeader("Photos", params, false); got != want {
		t.Errorf("header =\n%s\nquer\n%s", got, want)
	}
	// disableHeaderEncoding manda os valores como estão.
	if got := oauth1AuthorizationHeader("", params, true); !strings.Contains(got, `oauth_callback="http://printer.example.com/ready"`) ||
		!strings.HasSuffix(got, `oauth_signature="74KNZJeDHnMBp0EMJ9ZHt/XKycU="`) || strings.Contains(got, "realm") {
		t.Errorf("sem codificar: %s", got)
	}
}

func TestOAuth1Core10(t *testing.T) {
	// OAuth Core 1.0 Apêndice A.5.1/A.5.2 (também nos casos HMAC-SHA1 do wiki).
	base := "GET&http%3A%2F%2Fphotos.example.net%2Fphotos&file%3Dvacation.jpg%26oauth_consumer_key%3Ddpf43f3p2l4k3l03%26oauth_nonce%3Dkllo9940pd9333jh%26oauth_signature_method%3DHMAC-SHA1%26oauth_timestamp%3D1191242096%26oauth_token%3Dnnch734d00sl2jdk%26oauth_version%3D1.0%26size%3Doriginal"
	got := oauth1BaseString("GET", mustURL(t, "http://photos.example.net/photos?file=vacation.jpg&size=original"), []pair{
		{"oauth_consumer_key", "dpf43f3p2l4k3l03"}, {"oauth_token", "nnch734d00sl2jdk"},
		{"oauth_signature_method", "HMAC-SHA1"}, {"oauth_timestamp", "1191242096"},
		{"oauth_nonce", "kllo9940pd9333jh"}, {"oauth_version", "1.0"},
	})
	if got != base {
		t.Fatalf("base =\n%s\nquer\n%s", got, base)
	}
	hmacs := []struct{ cs, ts, base, want string }{
		{"kd94hf93k423kf44", "pfkkdhi9sl3r4s00", base, "tR3+Ty81lMeYAr/Fid0kMTYa/WM="},
		{"cs", "", "bs", "egQqG5AJep5sJ7anhXju1unge2I="},
		{"cs", "ts", "bs", "VZVjXceV7JgPq/dOTnNmEfO0Fv8="},
	}
	for _, c := range hmacs {
		sig, _ := oauth1Sign("HMAC-SHA1", c.base, c.cs, c.ts, nil)
		if sig != c.want {
			t.Errorf("HMAC-SHA1(%q,%q) = %s, quer %s", c.cs, c.ts, sig, c.want)
		}
	}
	// OAuth Core 1.0 §9.4.1: PLAINTEXT. A terceira coluna é o valor cru; a
	// quarta, como ele viaja depois do percent-encode do transporte.
	plain := []struct{ cs, ts, raw, wire string }{
		{"djr9rjt0jd78jf88", "jjd999tj88uiths3", "djr9rjt0jd78jf88&jjd999tj88uiths3", "djr9rjt0jd78jf88%26jjd999tj88uiths3"},
		{"djr9rjt0jd78jf88", "jjd99$tj88uiths3", "djr9rjt0jd78jf88&jjd99%24tj88uiths3", "djr9rjt0jd78jf88%26jjd99%2524tj88uiths3"},
		{"djr9rjt0jd78jf88", "", "djr9rjt0jd78jf88&", "djr9rjt0jd78jf88%26"},
	}
	for _, c := range plain {
		sig, _ := oauth1Sign("PLAINTEXT", "", c.cs, c.ts, nil)
		if sig != c.raw || percentEncode(sig) != c.wire {
			t.Errorf("PLAINTEXT(%q,%q) = %q / %q, quer %q / %q", c.cs, c.ts, sig, percentEncode(sig), c.raw, c.wire)
		}
	}
}

// oauthWikiRSAKey é a chave de teste (PKCS#8, 1024 bits) do caso RSA-SHA1 do
// wiki do OAuth. É pública e só serve para teste.
const oauthWikiRSAKey = `-----BEGIN PRIVATE KEY-----
MIICdgIBADANBgkqhkiG9w0BAQEFAASCAmAwggJcAgEAAoGBALRiMLAh9iimur8V
A7qVvdqxevEuUkW4K+2KdMXmnQbG9Aa7k7eBjK1S+0LYmVjPKlJGNXHDGuy5Fw/d
7rjVJ0BLB+ubPK8iA/Tw3hLQgXMRRGRXXCn8ikfuQfjUS1uZSatdLB81mydBETlJ
hI6GH4twrbDJCR2Bwy/XWXgqgGRzAgMBAAECgYBYWVtleUzavkbrPjy0T5FMou8H
X9u2AC2ry8vD/l7cqedtwMPp9k7TubgNFo+NGvKsl2ynyprOZR1xjQ7WgrgVB+mm
uScOM/5HVceFuGRDhYTCObE+y1kxRloNYXnx3ei1zbeYLPCHdhxRYW7T0qcynNmw
rn05/KO2RLjgQNalsQJBANeA3Q4Nugqy4QBUCEC09SqylT2K9FrrItqL2QKc9v0Z
zO2uwllCbg0dwpVuYPYXYvikNHHg+aCWF+VXsb9rpPsCQQDWR9TT4ORdzoj+Nccn
qkMsDmzt0EfNaAOwHOmVJ2RVBspPcxt5iN4HI7HNeG6U5YsFBb+/GZbgfBT3kpNG
WPTpAkBI+gFhjfJvRw38n3g/+UeAkwMI2TJQS4n8+hid0uus3/zOjDySH3XHCUno
cn1xOJAyZODBo47E+67R4jV1/gzbAkEAklJaspRPXP877NssM5nAZMU0/O/NGCZ+
3jPgDUno6WbJn5cqm8MqWhW1xGkImgRk+fkDBquiq4gPiT898jusgQJAd5Zrr6Q8
AO/0isr/3aa6O6NLQxISLKcPDk2NOccAfS/xOtfOz4sJYM3+Bs4Io9+dZGSDCA54
Lw03eHTNQghS0A==
-----END PRIVATE KEY-----`

func wikiKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	block, _ := pem.Decode([]byte(oauthWikiRSAKey))
	if block == nil {
		t.Fatal("PEM inválido")
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return k.(*rsa.PrivateKey)
}

func TestOAuth1RSASHA1Wiki(t *testing.T) {
	key := wikiKey(t)
	// Sim, "vacaction" com o erro de digitação: é assim no caso de teste.
	base := "GET&http%3A%2F%2Fphotos.example.net%2Fphotos&file%3Dvacaction.jpg%26oauth_consumer_key%3Ddpf43f3p2l4k3l03%26oauth_nonce%3D13917289812797014437%26oauth_signature_method%3DRSA-SHA1%26oauth_timestamp%3D1196666512%26oauth_version%3D1.0%26size%3Doriginal"
	got := oauth1BaseString("GET", mustURL(t, "http://photos.example.net/photos?file=vacaction.jpg&size=original"), []pair{
		{"oauth_consumer_key", "dpf43f3p2l4k3l03"}, {"oauth_signature_method", "RSA-SHA1"},
		{"oauth_timestamp", "1196666512"}, {"oauth_nonce", "13917289812797014437"}, {"oauth_version", "1.0"},
	})
	if got != base {
		t.Fatalf("base =\n%s\nquer\n%s", got, base)
	}
	sig, err := oauth1Sign("RSA-SHA1", base, "ignorado", "ignorado", key)
	if err != nil {
		t.Fatal(err)
	}
	want := "jvTp/wX1TYtByB1m+Pbyo0lnCOLIsyGCH7wke8AUs3BpnwZJtAuEJkvQL2/9n4s5wUmUl4aCI4BwpraNx4RtEXMe5qg5T1LVTGliMRpKasKsW//e+RinhejgCuzoH26dyF8iY2ZZ/5D1ilgeijhV/vBka5twt399mXwaYdCwFYE="
	if sig != want {
		t.Errorf("RSA-SHA1 =\n%s\nquer\n%s", sig, want)
	}

	// O mesmo caso pela API, com a chave em PEM.
	sch := newScheme(t, KindOAuth1, Params{"consumerKey": "dpf43f3p2l4k3l03", "signatureMethod": "RSA-SHA1",
		"privateKey": oauthWikiRSAKey, "timestamp": "1196666512", "nonce": "13917289812797014437", "version": "1.0",
		"addParamsToHeader": "true"}, Options{})
	req, _ := http.NewRequest("GET", "http://photos.example.net/photos?file=vacaction.jpg&size=original", nil)
	if err := sch.Sign(req); err != nil {
		t.Fatal(err)
	}
	if got := req.Header.Get("Authorization"); !strings.HasSuffix(got, `oauth_signature="`+percentEncode(want)+`"`) {
		t.Errorf("pela API: %s", got)
	}
}

func TestOAuth1BodyHash(t *testing.T) {
	// Exemplos da extensão OAuth Request Body Hash (draft-eaton-oauth-bodyhash)
	// para SHA-1; os de SHA-256 e SHA-512 foram conferidos contra o OpenSSL.
	for _, c := range []struct{ method, body, want string }{
		{"HMAC-SHA1", "Hello World!", "Lve95gjOVATpfV8EL5X4nxwjKHE="},
		{"RSA-SHA1", "", "2jmj7l5rSw0yVb/vlWAYkK/YBwk="},
		{"HMAC-SHA256", "Hello World!", "f4OxZX/x/FO5LcGBSKHWXfwtSx+j1ncoSt3SABJtkGk="},
		{"RSA-SHA512", "Hello World!", "hhhE1nBOhXP+w02WfiC8/vPUJM9IvgTm3AjyvVjHKXQzcQFerYkcw88cnTS0kmS1EHUbH/nlN5N7xGtdb/TsyA=="},
	} {
		got, ok := oauth1BodyHash(c.method, []byte(c.body))
		if !ok || got != c.want {
			t.Errorf("body hash %s(%q) = %q, quer %q", c.method, c.body, got, c.want)
		}
	}
	if _, ok := oauth1BodyHash("PLAINTEXT", nil); ok {
		t.Error("PLAINTEXT não tem hash de corpo")
	}
}

// TestOAuth1XExample é o exemplo "Creating a signature" da documentação da
// API do X/Twitter: query na URL e corpo de formulário com espaço, "+", "," e
// "!". A página já publicou dois valores, conforme o host do exemplo.
func TestOAuth1XExample(t *testing.T) {
	params := []pair{
		{"oauth_consumer_key", "xvz1evFS4wEEPTGEFPHBog"},
		{"oauth_nonce", "kYjzVBB8Y0ZFabxSWbWovY3uYSQ2pTgmZeNu2VS4cg"},
		{"oauth_signature_method", "HMAC-SHA1"},
		{"oauth_timestamp", "1318622958"},
		{"oauth_token", "370773112-GmHxMAgYyLbNEtIKZeRNFsMKPR9EyMZeS9weJAEb"},
		{"oauth_version", "1.0"},
		{"status", "Hello Ladies + Gentlemen, a signed OAuth request!"},
	}
	const cs, ts = "kAcSOqF21Fu85e7zjz7ZN2U4ZRhfV3WpwPAoE3Z7kBw", "LswwdoUaIvS8ltyTt5jkRh4J50vUPVVHtR2YPi5kE"

	// Versão antiga da página (api.twitter.com).
	oldURL := mustURL(t, "https://api.twitter.com/1.1/statuses/update.json?include_entities=true")
	base := oauth1BaseString("post", oldURL, params)
	wantBase := "POST&https%3A%2F%2Fapi.twitter.com%2F1.1%2Fstatuses%2Fupdate.json&include_entities%3Dtrue%26oauth_consumer_key%3Dxvz1evFS4wEEPTGEFPHBog%26oauth_nonce%3DkYjzVBB8Y0ZFabxSWbWovY3uYSQ2pTgmZeNu2VS4cg%26oauth_signature_method%3DHMAC-SHA1%26oauth_timestamp%3D1318622958%26oauth_token%3D370773112-GmHxMAgYyLbNEtIKZeRNFsMKPR9EyMZeS9weJAEb%26oauth_version%3D1.0%26status%3DHello%2520Ladies%2520%252B%2520Gentlemen%252C%2520a%2520signed%2520OAuth%2520request%2521"
	if base != wantBase {
		t.Fatalf("base =\n%s\nquer\n%s", base, wantBase)
	}
	if sig, _ := oauth1Sign("HMAC-SHA1", base, cs, ts, nil); sig != "hCtSmYh+iHYCEqBWrE7C7hYmtUk=" {
		t.Errorf("api.twitter.com: assinatura = %s, quer hCtSmYh+iHYCEqBWrE7C7hYmtUk=", sig)
	}
	// Versão atual (api.x.com).
	currentURL := mustURL(t, "https://api.x.com/1.1/statuses/update.json?include_entities=true")
	if sig, _ := oauth1Sign("HMAC-SHA1", oauth1BaseString("POST", currentURL, params), cs, ts, nil); sig != "Ls93hJiZbQ3akF3HF3x1Bz8/zU4=" {
		t.Errorf("api.x.com: assinatura = %s, quer Ls93hJiZbQ3akF3HF3x1Bz8/zU4=", sig)
	}

	// E pela API, com o corpo de verdade: o "+" do formulário é espaço.
	sch := newScheme(t, KindOAuth1, Params{"consumerKey": "xvz1evFS4wEEPTGEFPHBog", "consumerSecret": cs,
		"token": "370773112-GmHxMAgYyLbNEtIKZeRNFsMKPR9EyMZeS9weJAEb", "tokenSecret": ts,
		"nonce": "kYjzVBB8Y0ZFabxSWbWovY3uYSQ2pTgmZeNu2VS4cg", "timestamp": "1318622958", "version": "1.0",
		"addParamsToHeader": "true"}, Options{})
	req, _ := http.NewRequest("POST", currentURL.String(), strings.NewReader("status=Hello+Ladies+%2B+Gentlemen%2C+a+signed+OAuth+request%21"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=utf-8")
	if err := sch.Sign(req); err != nil {
		t.Fatal(err)
	}
	if got := req.Header.Get("Authorization"); !strings.HasSuffix(got, `oauth_signature="Ls93hJiZbQ3akF3HF3x1Bz8%2FzU4%3D"`) {
		t.Errorf("pela API: %s", got)
	}
}

// rfc5849Params são os da requisição da §3.1, com os segredos da errata 2550.
var rfc5849Params = Params{"consumerKey": "9djdj82h48djs9d2", "consumerSecret": "j49sk3j29djd",
	"token": "kkk9d7dh3k39sjv7", "tokenSecret": "dh893hdasih9", "realm": "Example",
	"timestamp": "137131201", "nonce": "7d8f3e4a"}

// TestOAuth1ViaAPI aciona os vetores da RFC 5849 por uma *http.Request e
// confere os três destinos dos parâmetros (§3.5): header, query e corpo.
func TestOAuth1ViaAPI(t *testing.T) {
	// §1.2: acesso ao recurso protegido, com o header completo.
	sch := newScheme(t, KindOAuth1, Params{"consumerKey": "dpf43f3p2l4k3l03", "consumerSecret": "kd94hf93k423kf44",
		"token": "nnch734d00sl2jdk", "tokenSecret": "pfkkdhi9sl3r4s00", "realm": "Photos",
		"timestamp": "137131202", "nonce": "chapoH", "addParamsToHeader": "true"}, Options{})
	req, _ := http.NewRequest("GET", "http://photos.example.net/photos?file=vacation.jpg&size=original", nil)
	if err := sch.Sign(req); err != nil {
		t.Fatal(err)
	}
	want := `OAuth realm="Photos", oauth_consumer_key="dpf43f3p2l4k3l03", oauth_token="nnch734d00sl2jdk", ` +
		`oauth_signature_method="HMAC-SHA1", oauth_timestamp="137131202", oauth_nonce="chapoH", ` +
		`oauth_signature="MdpQcU8iPSUjWoN%2FUDMsK2sui9I%3D"`
	if got := req.Header.Get("Authorization"); got != want {
		t.Errorf("§1.2:\n got %s\nquer %s", got, want)
	}

	// §3.1 (com a errata 2550): query mais corpo de formulário.
	const target = "http://example.com/request?b5=%3D%253D&a3=a&c%40=&a2=r%20b"
	const body = "c2&a3=2+q"
	const signature = "r6%2FTJjbCOr97%2F%2BUU0NsvSne7s5g%3D"
	newReq := func() *http.Request {
		req, _ := http.NewRequest("POST", target, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Authorization", "Bearer escrito-a-mao")
		return req
	}

	t.Run("no header", func(t *testing.T) {
		req := newReq()
		if err := newScheme(t, KindOAuth1, withParams(rfc5849Params, "addParamsToHeader", "true"), Options{}).Sign(req); err != nil {
			t.Fatal(err)
		}
		if got := req.Header.Get("Authorization"); !strings.HasPrefix(got, `OAuth realm="Example", oauth_consumer_key="9djdj82h48djs9d2", `) ||
			!strings.HasSuffix(got, `oauth_signature="`+signature+`"`) {
			t.Errorf("header: %s", got)
		}
		if b, _ := io.ReadAll(req.Body); string(b) != body || req.URL.RawQuery != "b5=%3D%253D&a3=a&c%40=&a2=r%20b" {
			t.Errorf("corpo ou query foram tocados: %q / %q", b, req.URL.RawQuery)
		}
	})

	// Sem addParamsToHeader, POST com formulário: os parâmetros vão para o
	// corpo, e Body, GetBody e ContentLength mudam juntos. A assinatura é a
	// mesma do header.
	t.Run("no corpo", func(t *testing.T) {
		req := newReq()
		sch := newScheme(t, KindOAuth1, rfc5849Params, Options{})
		for range 2 { // assinar de novo não acumula parâmetros
			if err := sch.Sign(req); err != nil {
				t.Fatal(err)
			}
		}
		next, _ := io.ReadAll(req.Body)
		if !bytes.HasPrefix(next, []byte("c2&a3=2+q&oauth_consumer_key=9djdj82h48djs9d2&oauth_token=kkk9d7dh3k39sjv7&")) ||
			!bytes.HasSuffix(next, []byte("&oauth_signature="+signature)) || req.ContentLength != int64(len(next)) ||
			bytes.Count(next, []byte("oauth_signature=")) != 1 {
			t.Errorf("no corpo: %s (ContentLength %d)", next, req.ContentLength)
		}
		other, _ := req.GetBody()
		if got, _ := io.ReadAll(other); !bytes.Equal(got, next) {
			t.Error("GetBody não devolve o corpo novo")
		}
		if req.Header.Get("Authorization") != "" || strings.Contains(req.URL.RawQuery, "oauth_") {
			t.Errorf("os parâmetros foram para mais de um lugar: %q / %q", req.Header.Get("Authorization"), req.URL.RawQuery)
		}
	})

	// O mesmo corpo num GET não recebe os parâmetros: vão para a query, sem
	// reordenar o que já estava lá.
	t.Run("na query", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "http://photos.example.net/photos?file=vacation.jpg&size=original&oauth_nonce=velho", nil)
		sch := newScheme(t, KindOAuth1, Params{"consumerKey": "dpf43f3p2l4k3l03", "consumerSecret": "kd94hf93k423kf44",
			"token": "nnch734d00sl2jdk", "tokenSecret": "pfkkdhi9sl3r4s00", "timestamp": "137131202", "nonce": "chapoH"}, Options{})
		for range 2 {
			if err := sch.Sign(req); err != nil {
				t.Fatal(err)
			}
		}
		want := "file=vacation.jpg&size=original&oauth_consumer_key=dpf43f3p2l4k3l03&oauth_token=nnch734d00sl2jdk" +
			"&oauth_signature_method=HMAC-SHA1&oauth_timestamp=137131202&oauth_nonce=chapoH&oauth_signature=MdpQcU8iPSUjWoN%2FUDMsK2sui9I%3D"
		if req.URL.RawQuery != want {
			t.Errorf("query =\n%s\nquer\n%s", req.URL.RawQuery, want)
		}
	})

	// oauth_body_hash num corpo que não é formulário (valor do draft da
	// extensão), antes do callback e do verifier, como o Postman ordena.
	t.Run("hash do corpo", func(t *testing.T) {
		sch := newScheme(t, KindOAuth1, withParams(rfc5849Params, "addParamsToHeader", "true",
			"includeBodyHash", "true", "callback", "oob", "version", "1.0"), Options{})
		req, _ := http.NewRequest("POST", "http://example.com/x", strings.NewReader("Hello World!"))
		req.Header.Set("Content-Type", "text/plain")
		if err := sch.Sign(req); err != nil {
			t.Fatal(err)
		}
		if got := req.Header.Get("Authorization"); !strings.Contains(got, `oauth_version="1.0", oauth_body_hash="Lve95gjOVATpfV8EL5X4nxwjKHE%3D", oauth_callback="oob", oauth_signature="`) {
			t.Errorf("body hash: %s", got)
		}
		// Sem corpo, o hash é o da sequência vazia; com formulário, não há hash.
		req, _ = http.NewRequest("GET", "http://example.com/x", nil)
		sch.Sign(req)
		if got := req.Header.Get("Authorization"); !strings.Contains(got, `oauth_body_hash="2jmj7l5rSw0yVb%2FvlWAYkK%2FYBwk%3D"`) {
			t.Errorf("sem corpo: %s", got)
		}
		req = newReq()
		sch.Sign(req)
		if got := req.Header.Get("Authorization"); strings.Contains(got, "oauth_body_hash") {
			t.Errorf("formulário não leva body hash: %s", got)
		}
		// O hash precisa do corpo: sem GetBody, erro.
		req, _ = http.NewRequest("POST", "http://example.com/x", io.NopCloser(strings.NewReader("corpo")))
		if err := sch.Sign(req); !errors.Is(err, ErrBodyNotReplayable) {
			t.Errorf("erro = %v, quer ErrBodyNotReplayable", err)
		}
	})

	// Sem body hash e sem formulário o corpo nem é lido: a falta de GetBody
	// não atrapalha.
	t.Run("corpo que não entra na assinatura", func(t *testing.T) {
		req, _ := http.NewRequest("POST", "http://example.com/x", io.NopCloser(strings.NewReader(`{"a":1}`)))
		req.Header.Set("Content-Type", "application/json")
		if err := newScheme(t, KindOAuth1, withParams(rfc5849Params, "addParamsToHeader", "true"), Options{}).Sign(req); err != nil {
			t.Errorf("erro = %v", err)
		}
	})

	// timestamp e nonce gerados: segundos Unix e onze alfanuméricos.
	t.Run("gerados", func(t *testing.T) {
		sch := newScheme(t, KindOAuth1, Params{"consumerKey": "ck", "signatureMethod": "plaintext", "consumerSecret": "a&b",
			"addParamsToHeader": "true"}, Options{Now: func() time.Time { return time.Unix(1700000000, 0) }})
		req, _ := http.NewRequest("GET", "https://example.com/", nil)
		if err := sch.Sign(req); err != nil {
			t.Fatal(err)
		}
		pattern := regexp.MustCompile(`^OAuth oauth_consumer_key="ck", oauth_signature_method="PLAINTEXT", oauth_timestamp="1700000000", oauth_nonce="[A-Za-z0-9]{11}", oauth_signature="a%2526b%26"$`)
		if got := req.Header.Get("Authorization"); !pattern.MatchString(got) {
			t.Errorf("header gerado: %s", got)
		}
	})

	// addEmptyParamsToSign mantém os seis parâmetros de base mesmo vazios, na
	// assinatura e no header; callback e verifier só entram com valor.
	t.Run("parâmetros vazios", func(t *testing.T) {
		p := Params{"consumerKey": "ck", "consumerSecret": "cs", "timestamp": "1", "nonce": "n", "addParamsToHeader": "true"}
		req, _ := http.NewRequest("GET", "https://example.com/", nil)
		newScheme(t, KindOAuth1, p, Options{}).Sign(req)
		without := req.Header.Get("Authorization")
		newScheme(t, KindOAuth1, withParams(p, "addEmptyParamsToSign", "true"), Options{}).Sign(req)
		with := req.Header.Get("Authorization")
		if strings.Contains(without, "oauth_token") || !strings.Contains(with, `oauth_token="", `) || !strings.Contains(with, `oauth_version="", `) ||
			strings.Contains(with, "oauth_callback") {
			t.Errorf("sem: %s\ncom: %s", without, with)
		}
		if a, b := without[strings.Index(without, "oauth_signature="):], with[strings.Index(with, "oauth_signature="):]; a == b {
			t.Error("os parâmetros vazios deveriam mudar a assinatura")
		}
	})
}

func TestOAuth1InvalidConfig(t *testing.T) {
	k := testKeys(t)
	for name, tc := range map[string]struct {
		p       Params
		field   string
		missing bool
	}{
		"sem consumerKey":        {Params{}, "consumerKey", true},
		"método desconhecido":    {Params{"consumerKey": "k", "signatureMethod": "HMAC-MD5"}, "signatureMethod", false},
		"RSA sem chave":          {Params{"consumerKey": "k", "signatureMethod": "RSA-SHA256"}, "privateKey", true},
		"RSA com chave EC":       {Params{"consumerKey": "k", "signatureMethod": "RSA-SHA1", "privateKey": sec1(t, k.p256)}, "privateKey", false},
		"realm com quebra":       {Params{"consumerKey": "k", "realm": "a\nb", "addParamsToHeader": "true"}, "realm", false},
		"booleano que não é":     {Params{"consumerKey": "k", "includeBodyHash": "talvez"}, "includeBodyHash", false},
		"valor cru com quebra":   {Params{"consumerKey": "k", "callback": "a\r\nX: y", "addParamsToHeader": "true", "disableHeaderEncoding": "true"}, "callback", false},
		"chave privada ilegível": {Params{"consumerKey": "k", "signatureMethod": "RSA-SHA1", "privateKey": "MATERIAL-SECRETO"}, "privateKey", false},
	} {
		_, err := New(KindOAuth1, tc.p, Options{})
		var ce *ConfigError
		if !errors.As(err, &ce) || len(ce.Fields) != 1 || ce.Fields[0].Field != tc.field || ce.Fields[0].Missing != tc.missing {
			t.Errorf("%s: erro = %v, quer só o campo %s (falta=%v)", name, err, tc.field, tc.missing)
		} else if strings.Contains(err.Error(), "MATERIAL") {
			t.Errorf("%s: o erro repetiu o valor", name)
		}
	}
	// A quebra de linha no callback só é problema quando ele vai cru para o
	// header: codificado, vira %0D%0A.
	if _, err := New(KindOAuth1, Params{"consumerKey": "k", "callback": "a\r\nb", "addParamsToHeader": "true"}, Options{}); err != nil {
		t.Errorf("callback codificado: %v", err)
	}
}
