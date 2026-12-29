package auth

import (
	"crypto/sha512"
	"encoding/hex"
	"reflect"
	"strings"
	"testing"
)

func TestDigestRFCVectors(t *testing.T) {
	cases := []struct {
		name     string
		p        digestParams
		response string
		username string
	}{
		{
			name: "RFC 2617 §3.5 (MD5, qop=auth)",
			p: digestParams{
				Username: "Mufasa", Password: "Circle Of Life", Realm: "testrealm@host.com",
				Nonce: "dcd98b7102dd2f0e8b11d0f600bfb0c093", URI: "/dir/index.html", Method: "GET",
				Algorithm: "MD5", QOP: "auth", NC: "00000001", CNonce: "0a4f113b",
				Opaque: "5ccc069c403ebaf9f0171e9517f40e41",
			},
			response: "6629fae49393a05397450978507c4ef1",
			username: "Mufasa",
		},
		{
			// A senha é "Circle of Life", com "of" minúsculo (errata 4495).
			name: "RFC 7616 §3.9.1 (MD5, qop=auth)",
			p: digestParams{
				Username: "Mufasa", Password: "Circle of Life", Realm: "http-auth@example.org",
				Nonce: "7ypf/xlj9XXwfDPEoM4URrv/xwf94BcCAzFZH4GiTo0v", URI: "/dir/index.html", Method: "GET",
				Algorithm: "MD5", QOP: "auth", NC: "00000001",
				CNonce: "f2/wE4q74E6zIJEtWaHKaf5wv/H5QzzpXusqGemxURZJ",
				Opaque: "FQhe/qaU925kfnzjCev0ciny7QMkPqMAFRtzCUYo5tdS",
			},
			response: "8ca523f5e9506fed4657c9700eebdbec",
			username: "Mufasa",
		},
		{
			name: "RFC 7616 §3.9.1 (SHA-256, qop=auth)",
			p: digestParams{
				Username: "Mufasa", Password: "Circle of Life", Realm: "http-auth@example.org",
				Nonce: "7ypf/xlj9XXwfDPEoM4URrv/xwf94BcCAzFZH4GiTo0v", URI: "/dir/index.html", Method: "GET",
				Algorithm: "SHA-256", QOP: "auth", NC: "00000001",
				CNonce: "f2/wE4q74E6zIJEtWaHKaf5wv/H5QzzpXusqGemxURZJ",
				Opaque: "FQhe/qaU925kfnzjCev0ciny7QMkPqMAFRtzCUYo5tdS",
			},
			response: "753927fa0e85d155564e2e272a28d1802ca10daf4496794697cf8db5856cb6c1",
			username: "Mufasa",
		},
		{
			// Valores da ERRATA 4897 da RFC 7616 (SHA-512/256 de verdade). O
			// texto impresso da RFC traz outros números — ver
			// TestDigestRFC7616PrintedIsWrong.
			name: "RFC 7616 §3.9.2 + errata 4897 (SHA-512-256, userhash)",
			p: digestParams{
				Username: "Jäsøn Doe", Password: "Secret, or not?", Realm: "api@example.org",
				Nonce: "5TsQWLVdgBdmrQ0XsxbDODV+57QdFR34I9HAbC/RVvkK", URI: "/doe.json", Method: "GET",
				Algorithm: "SHA-512-256", QOP: "auth", NC: "00000001",
				CNonce:   "NTg6RKcb9boFIAS3KrFK9BGeh+iDa/sm6jUMp2wds69v",
				Opaque:   "HRPCssKJSGjCrkzDg8OhwpzCiGPChXYjwrI2QmXDnsOS",
				Userhash: true,
			},
			response: "3798d4131c277846293534c3edc11bd8a5e4cdcbff78b05db9d95eeb1cec68a5",
			username: "793263caabb707a56211940d90411ea4a575adeccb7e360aeb624ed06ece9b0b",
		},
		{
			// RFC 2069 §2.4 com a errata 749 (Verified): a resposta impressa na
			// RFC, e966c932a9242554e42c8ee200cec7f6, está errada.
			name: "RFC 2069 §2.4 + errata 749 (legado, sem qop)",
			p: digestParams{
				Username: "Mufasa", Password: "CircleOfLife", Realm: "testrealm@host.com",
				Nonce: "dcd98b7102dd2f0e8b11d0f600bfb0c093", URI: "/dir/index.html", Method: "GET",
			},
			response: "1949323746fe6a43ef61f9606e7febea",
			username: "Mufasa",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			resp, user, err := digestResponse(c.p)
			if err != nil {
				t.Fatal(err)
			}
			if resp != c.response {
				t.Errorf("response = %s\n        quer %s", resp, c.response)
			}
			if user != c.username {
				t.Errorf("username = %s\n        quer %s", user, c.username)
			}
		})
	}
}

// TestDigestRFC7616PrintedIsWrong mostra de onde saíram os números
// impressos na RFC 7616 §3.9.2: do SHA-512 CORTADO em 256 bits, que não é o
// SHA-512/256 (os valores iniciais são outros). Fica registrado para ninguém
// "consertar" o código copiando a RFC; os valores certos são os da errata 4897.
func TestDigestRFC7616PrintedIsWrong(t *testing.T) {
	H := func(s string) string {
		sum := sha512.Sum512([]byte(s))
		return hex.EncodeToString(sum[:32])
	}
	user, realm, pass := "Jäsøn Doe", "api@example.org", "Secret, or not?"
	nonce := "5TsQWLVdgBdmrQ0XsxbDODV+57QdFR34I9HAbC/RVvkK"
	cnonce := "NTg6RKcb9boFIAS3KrFK9BGeh+iDa/sm6jUMp2wds69v"
	ha1 := H(user + ":" + realm + ":" + pass)
	ha2 := H("GET:/doe.json")
	resp := H(ha1 + ":" + nonce + ":00000001:" + cnonce + ":auth:" + ha2)
	if want := "ae66e67d6b427bd3f120414a82e4acff38e8ecd9101d6c861229025f607a79dd"; resp != want {
		t.Errorf("response com SHA-512 cortado = %s, quer o impresso na RFC %s", resp, want)
	}
	if got, want := H(user+":"+realm), "488869477bf257147b804c45308cd62ac4e25eb717b12b298c79e62dcea254ec"; got != want {
		t.Errorf("username com SHA-512 cortado = %s, quer o impresso na RFC %s", got, want)
	}
}

// TestDigestDerived trava os dezoito valores da matriz algoritmo × qop.
// Só os dois de qop=auth em MD5 e SHA-256 têm vetor oficial (RFC 7616 §3.9.1);
// as fórmulas foram conferidas contra o curl em 50 das 56 combinações — o
// curl desiste de -sess sem qop e em auth-int usa o hash do corpo vazio.
func TestDigestDerived(t *testing.T) {
	base := digestParams{
		Username: "Mufasa", Password: "Circle of Life", Realm: "http-auth@example.org",
		Nonce: "7ypf/xlj9XXwfDPEoM4URrv/xwf94BcCAzFZH4GiTo0v", URI: "/dir/index.html", Method: "GET",
		NC: "00000001", CNonce: "f2/wE4q74E6zIJEtWaHKaf5wv/H5QzzpXusqGemxURZJ",
	}
	// Colunas: sem qop (GET), qop=auth (GET), qop=auth-int (POST, corpo {"a":1}).
	matrix := map[string][3]string{
		"MD5":              {"7b2cc3b30e75b4777ea31027084363fd", "8ca523f5e9506fed4657c9700eebdbec", "15b188edd42ec64280df76d316ec198e"},
		"MD5-sess":         {"37a7f42db2090a3fcac4e26e747d4fc8", "e783283f46242139c486a698fec7211d", "88238057a230c4cda6848fa9f786c0b9"},
		"SHA-256":          {"a1306b0595a6c7fe96c448631fb5cfbd5107bd1fe1da729d978dd7446b812363", "753927fa0e85d155564e2e272a28d1802ca10daf4496794697cf8db5856cb6c1", "193d6834c8f5b21e6b707fdd7de62ad0b3514493466cf33958098aa6d3836274"},
		"SHA-256-sess":     {"30bc0742357e535c85094121d22cf826b794be0667e19537beb7b28f2251c274", "2fd51b3a77ad75bad6afad6003e818d767133c46d9e2749e7f5232ae1ea3efd7", "b6ef89f80f15dd9624f086daa5d9840cb169851629b766a72c8948850462aa88"},
		"SHA-512-256":      {"93e9122020ea0624d2ca801426d5bfbeb93d10ff4cc24cb410af3920fa4730e7", "430d05014cecc49cab6fbe03176d41a1da86cbfe24a16580e22aaad928d960d0", "06b121e41adf2fd623c8ddee8e89fd12cec6e446a7b62239c23cf01195eadcc7"},
		"SHA-512-256-sess": {"7c70dbd9f483cbccedbd3e92ac246a9f2b712bed77914b52c3ae2254fdb2edba", "3f2a34f923c38b0fb26dce2fdfc2ce326c23cecf86fbb1444f3e51fbbc2cb92e", "306ebba0825ea7dfda90ddd6dfb6f59d7b1c3f835266af57e6cc032dc6a89b91"},
	}
	for _, alg := range digestAlgorithms {
		for i, qop := range []string{"", "auth", "auth-int"} {
			p := base
			p.Algorithm, p.QOP = alg, qop
			if qop == "auth-int" {
				p.Method = "POST"
				p.Body = []byte(`{"a":1}`)
			}
			resp, _, err := digestResponse(p)
			if err != nil {
				t.Fatal(err)
			}
			if resp != matrix[alg][i] {
				t.Errorf("%s qop=%q: response = %s, quer %s", alg, qop, resp, matrix[alg][i])
			}
		}
	}
	// O nome do algoritmo é comparado sem diferenciar maiúsculas.
	p := base
	p.Algorithm, p.QOP = "sha-256-SESS", "auth"
	if resp, _, _ := digestResponse(p); resp != matrix["SHA-256-sess"][1] {
		t.Errorf("algoritmo em outra caixa: %s", resp)
	}
	for _, bad := range []digestParams{{Algorithm: "SHA-512"}, {Algorithm: "MD5", QOP: "auth-conf"}} {
		if _, _, err := digestResponse(bad); err == nil {
			t.Errorf("%+v deveria ser recusado", bad)
		}
	}
}

func TestDigestHeader(t *testing.T) {
	// RFC 7616 §3.9.1, variante SHA-256. algorithm, qop e nc vão sem aspas.
	h, err := digestAuthorization(digestParams{
		Username: "Mufasa", Password: "Circle of Life", Realm: "http-auth@example.org",
		Nonce: "7ypf/xlj9XXwfDPEoM4URrv/xwf94BcCAzFZH4GiTo0v", URI: "/dir/index.html", Method: "GET",
		Algorithm: "SHA-256", QOP: "auth", NC: "00000001",
		CNonce: "f2/wE4q74E6zIJEtWaHKaf5wv/H5QzzpXusqGemxURZJ",
		Opaque: "FQhe/qaU925kfnzjCev0ciny7QMkPqMAFRtzCUYo5tdS",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `Digest username="Mufasa", realm="http-auth@example.org", ` +
		`nonce="7ypf/xlj9XXwfDPEoM4URrv/xwf94BcCAzFZH4GiTo0v", uri="/dir/index.html", ` +
		`algorithm=SHA-256, response="753927fa0e85d155564e2e272a28d1802ca10daf4496794697cf8db5856cb6c1", ` +
		`opaque="FQhe/qaU925kfnzjCev0ciny7QMkPqMAFRtzCUYo5tdS", qop=auth, nc=00000001, ` +
		`cnonce="f2/wE4q74E6zIJEtWaHKaf5wv/H5QzzpXusqGemxURZJ"`
	if h != want {
		t.Errorf("header =\n%s\nquer\n%s", h, want)
	}

	// Aspas e barra invertida no usuário e no realm são escapadas; -sess sem
	// qop leva nc e cnonce; userhash troca o campo username e avisa o servidor.
	h, err = digestAuthorization(digestParams{
		Username: `a"b\c`, Password: "p", Realm: `r"x`, Nonce: "n", URI: "/", Method: "GET",
		Algorithm: "MD5-sess", NC: "00000001", CNonce: "c", Userhash: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{`realm="r\"x"`, `, nc=00000001, cnonce="c"`, `, userhash=true`} {
		if !strings.Contains(h, part) {
			t.Errorf("faltou %s em %s", part, h)
		}
	}
	if strings.Contains(h, "qop=") || strings.Contains(h, `a"b`) {
		t.Errorf("header inesperado: %s", h)
	}
}

func TestParseChallenges(t *testing.T) {
	cases := []struct {
		name string
		in   []string
		want []challenge
	}{
		{
			name: "RFC 9110 §11.6.1 (dois desafios numa linha, aspas escapadas)",
			in:   []string{`Newauth realm="apps", type=1, title="Login to \"apps\"", Basic realm="simple"`},
			want: []challenge{
				{Scheme: "Newauth", Params: map[string]string{"realm": "apps", "type": "1", "title": `Login to "apps"`}},
				{Scheme: "Basic", Params: map[string]string{"realm": "simple"}},
			},
		},
		{
			name: "RFC 7616 §3.9.1 (duas linhas Digest, SHA-256 primeiro)",
			in: []string{
				`Digest realm="http-auth@example.org", qop="auth, auth-int", algorithm=SHA-256, nonce="7ypf/xlj9XXwfDPEoM4URrv/xwf94BcCAzFZH4GiTo0v", opaque="FQhe/qaU925kfnzjCev0ciny7QMkPqMAFRtzCUYo5tdS"`,
				`Digest realm="http-auth@example.org", qop="auth, auth-int", algorithm=MD5, nonce="7ypf/xlj9XXwfDPEoM4URrv/xwf94BcCAzFZH4GiTo0v", opaque="FQhe/qaU925kfnzjCev0ciny7QMkPqMAFRtzCUYo5tdS"`,
			},
			want: []challenge{
				{Scheme: "Digest", Params: map[string]string{
					"realm": "http-auth@example.org", "qop": "auth, auth-int", "algorithm": "SHA-256",
					"nonce": "7ypf/xlj9XXwfDPEoM4URrv/xwf94BcCAzFZH4GiTo0v", "opaque": "FQhe/qaU925kfnzjCev0ciny7QMkPqMAFRtzCUYo5tdS"}},
				{Scheme: "Digest", Params: map[string]string{
					"realm": "http-auth@example.org", "qop": "auth, auth-int", "algorithm": "MD5",
					"nonce": "7ypf/xlj9XXwfDPEoM4URrv/xwf94BcCAzFZH4GiTo0v", "opaque": "FQhe/qaU925kfnzjCev0ciny7QMkPqMAFRtzCUYo5tdS"}},
			},
		},
		{
			name: "IIS: Negotiate e NTLM sem parâmetros, em linhas separadas",
			in:   []string{"Negotiate", "NTLM"},
			want: []challenge{{Scheme: "Negotiate", Params: map[string]string{}}, {Scheme: "NTLM", Params: map[string]string{}}},
		},
		{
			name: "Negotiate, NTLM numa linha só",
			in:   []string{"Negotiate, NTLM"},
			want: []challenge{{Scheme: "Negotiate", Params: map[string]string{}}, {Scheme: "NTLM", Params: map[string]string{}}},
		},
		{
			name: "NTLM tipo 2 (token68 com padding)",
			in:   []string{"NTLM TlRMTVNTUAACAAAADAAMADgAAAAzgoriASNFZ4mrze8AAAAAAAAAACQAJABEAAAABgBwFwAAAA9TAGUAcgB2AGUAcgA="},
			want: []challenge{{Scheme: "NTLM", Token68: "TlRMTVNTUAACAAAADAAMADgAAAAzgoriASNFZ4mrze8AAAAAAAAAACQAJABEAAAABgBwFwAAAA9TAGUAcgB2AGUAcgA=", Params: map[string]string{}}},
		},
		{
			name: "Digest com stale e userhash sem aspas, seguido de Basic",
			in:   []string{`Digest realm="r", nonce="n==", stale=TRUE, userhash=true, charset=UTF-8, Basic realm="b, c"`},
			want: []challenge{
				{Scheme: "Digest", Params: map[string]string{"realm": "r", "nonce": "n==", "stale": "TRUE", "userhash": "true", "charset": "UTF-8"}},
				{Scheme: "Basic", Params: map[string]string{"realm": "b, c"}},
			},
		},
		{
			name: "Bearer com erro (RFC 6750 §3)",
			in:   []string{`Bearer realm="example", error="invalid_token", error_description="The access token expired"`},
			want: []challenge{{Scheme: "Bearer", Params: map[string]string{"realm": "example", "error": "invalid_token", "error_description": "The access token expired"}}},
		},
		{
			name: "valor sem aspas que não é token estrito, e parâmetro repetido (vale o primeiro)",
			in:   []string{`Digest nonce=abc/def==, realm=um, REALM=dois`},
			want: []challenge{{Scheme: "Digest", Params: map[string]string{"nonce": "abc/def==", "realm": "um"}}},
		},
		{name: "vazio e só separadores", in: []string{"", " , ,\t"}, want: nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := parseChallenges(c.in)
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("got  %#v\nquer %#v", got, c.want)
			}
		})
	}
}

func TestPickDigestAndQOP(t *testing.T) {
	cs := parseChallenges([]string{
		`Digest realm="x", algorithm=SHA3-999, nonce="a"`,
		`Digest realm="x", algorithm=SHA-512-256, nonce="b", qop="auth-int,auth"`,
		`Digest realm="x", nonce="c"`,
	})
	c, ok := pickDigest(cs)
	if !ok || c.Params["nonce"] != "b" {
		t.Fatalf("escolheu %#v", c)
	}
	if _, ok := pickDigest(parseChallenges([]string{`Basic realm="x"`, `Digest algorithm=SHA3-999, nonce="a"`})); ok {
		t.Error("sem Digest de algoritmo suportado não há o que escolher")
	}
	for in, want := range map[string]string{
		"auth": "auth", "auth-int": "auth-int", "auth, auth-int": "auth", "auth-int,auth": "auth",
		"": "", "AUTH": "auth", "token": "",
	} {
		if got := pickQOP(in); got != want {
			t.Errorf("pickQOP(%q) = %q, quer %q", in, got, want)
		}
	}
}

// FuzzParseChallenges: o header vem do servidor. Qualquer texto tem de ser
// lido sem pânico e sem laço, e sem inventar desafio sem esquema.
func FuzzParseChallenges(f *testing.F) {
	for _, s := range []string{
		`Newauth realm="apps", type=1, title="Login to \"apps\"", Basic realm="simple"`,
		"Negotiate, NTLM", "NTLM TlRMTVNTUAAC=", `Digest realm="r`, `Digest realm=`, "=,=,\"", `a b=c d="e\`, "\x00\xff ,",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		for _, c := range parseChallenges([]string{s}) {
			if c.Scheme == "" || c.Params == nil {
				t.Fatalf("desafio malformado a partir de %q: %#v", s, c)
			}
		}
	})
}
