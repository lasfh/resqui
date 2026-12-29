package auth

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net/http"
	"strings"
	"testing"
)

// jwtVerify confere uma assinatura. Só existe nos testes: PS* e ES* são
// aleatórios, e o vetor da RFC não se reproduz — verifica-se.
func jwtVerify(alg, signingInput string, sig []byte, key any) error {
	a, ok := jwtAlgOf(alg)
	if !ok {
		return errors.New("algoritmo não suportado")
	}
	h := a.newHash()
	h.Write([]byte(signingInput))
	digest := h.Sum(nil)
	switch a.family {
	case "HS":
		m := hmac.New(a.newHash, key.([]byte))
		m.Write([]byte(signingInput))
		if !hmac.Equal(m.Sum(nil), sig) {
			return errors.New("assinatura HMAC não confere")
		}
		return nil
	case "RS":
		return rsa.VerifyPKCS1v15(key.(*rsa.PublicKey), a.hash, digest, sig)
	case "PS":
		return rsa.VerifyPSS(key.(*rsa.PublicKey), a.hash, digest, sig, &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash})
	default:
		if len(sig) != 2*a.octets {
			return errors.New("assinatura ECDSA com tamanho errado")
		}
		r, s := new(big.Int).SetBytes(sig[:a.octets]), new(big.Int).SetBytes(sig[a.octets:])
		if !ecdsa.Verify(key.(*ecdsa.PublicKey), digest, r, s) {
			return errors.New("assinatura ECDSA não confere")
		}
		return nil
	}
}

func fromB64(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		t.Fatalf("base64url inválido: %v", err)
	}
	return b
}

func bigB64(t *testing.T, s string) *big.Int { return new(big.Int).SetBytes(fromB64(t, s)) }

// Header e payload da RFC 7515 A.1, com as quebras \r\n que fazem parte do
// vetor.
const (
	rfc7515Header  = "{\"typ\":\"JWT\",\r\n \"alg\":\"HS256\"}"
	rfc7515Payload = "{\"iss\":\"joe\",\r\n \"exp\":1300819380,\r\n \"http://example.com/is_root\":true}"
	rfc7515PayB64  = "eyJpc3MiOiJqb2UiLA0KICJleHAiOjEzMDA4MTkzODAsDQogImh0dHA6Ly9leGFtcGxlLmNvbS9pc19yb290Ijp0cnVlfQ"
	rfc7515A1Key   = "AyM1SysPpbyDfgZld3umj1qzKObwVMkoqQ-EstJQLr_T-1qS0gZH75aKtMN3Yj0iPS4hcgUuTwjAzZr1Z9CAow"
)

func TestJWTRFC7515A1HS256(t *testing.T) {
	input := jwtSigningInput([]byte(rfc7515Header), []byte(rfc7515Payload))
	if want := "eyJ0eXAiOiJKV1QiLA0KICJhbGciOiJIUzI1NiJ9." + rfc7515PayB64; input != want {
		t.Fatalf("entrada =\n%s\nquer\n%s", input, want)
	}
	key := fromB64(t, rfc7515A1Key)
	if len(key) != 64 {
		t.Fatalf("chave com %d bytes", len(key))
	}
	tok, err := jwtCompact("HS256", []byte(rfc7515Header), []byte(rfc7515Payload), key)
	if err != nil {
		t.Fatal(err)
	}
	if want := input + ".dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"; tok != want {
		t.Errorf("token =\n%s\nquer\n%s", tok, want)
	}
	// "secret base64 encoded": a mesma chave nos dois alfabetos, com e sem
	// padding.
	for _, encoded := range []string{base64.StdEncoding.EncodeToString(key), rfc7515A1Key, base64.RawStdEncoding.EncodeToString(key)} {
		if raw, ok := fromBase64(encoded); !ok || string(raw) != string(key) {
			t.Errorf("fromBase64 não devolveu a chave para uma das grafias")
		}
	}
}

// rfc7515A2Key monta a chave RSA de 2048 bits da RFC 7515 A.2 a partir do
// JWK publicado.
func rfc7515A2Key(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	k := &rsa.PrivateKey{
		PublicKey: rsa.PublicKey{
			N: bigB64(t, "ofgWCuLjybRlzo0tZWJjNiuSfb4p4fAkd_wWJcyQoTbji9k0l8W26mPddxHmfHQp-Vaw-4qPCJrcS2mJPMEzP1Pt0Bm4d4QlL-yRT-SFd2lZS-pCgNMsD1W_YpRPEwOWvG6b32690r2jZ47soMZo9wGzjb_7OMg0LOL-bSf63kpaSHSXndS5z5rexMdbBYUsLA9e-KXBdQOS-UTo7WTBEMa2R2CapHg665xsmtdVMTBQY4uDZlxvb3qCo5ZwKh9kG4LT6_I5IhlJH7aGhyxXFvUK-DWNmoudF8NAco9_h9iaGNj8q2ethFkMLs91kzk2PAcDTW9gb54h4FRWyuXpoQ"),
			E: 65537,
		},
		D: bigB64(t, "Eq5xpGnNCivDflJsRQBXHx1hdR1k6Ulwe2JZD50LpXyWPEAeP88vLNO97IjlA7_GQ5sLKMgvfTeXZx9SE-7YwVol2NXOoAJe46sui395IW_GO-pWJ1O0BkTGoVEn2bKVRUCgu-GjBVaYLU6f3l9kJfFNS3E0QbVdxzubSu3Mkqzjkn439X0M_V51gfpRLI9JYanrC4D4qAdGcopV_0ZHHzQlBjudU2QvXt4ehNYTCBr6XCLQUShb1juUO1ZdiYoFaFQT5Tw8bGUl_x_jTj3ccPDVZFD9pIuhLhBOneufuBiB4cS98l2SR_RQyGWSeWjnczT0QU91p1DhOVRuOopznQ"),
		Primes: []*big.Int{
			bigB64(t, "4BzEEOtIpmVdVEZNCqS7baC4crd0pqnRH_5IB3jw3bcxGn6QLvnEtfdUdiYrqBdss1l58BQ3KhooKeQTa9AB0Hw_Py5PJdTJNPY8cQn7ouZ2KKDcmnPGBY5t7yLc1QlQ5xHdwW1VhvKn-nXqhJTBgIPgtldC-KDV5z-y2XDwGUc"),
			bigB64(t, "uQPEfgmVtjL0Uyyx88GZFF1fOunH3-7cepKmtH4pxhtCoHqpWmT8YAmZxaewHgHAjLYsp1ZSe7zFYHj7C6ul7TjeLQeZD_YwD66t62wDmpe_HlB-TnBA-njbglfIsRLtXlnDzQkv5dTltRJ11BKBBypeeF6689rjcJIDEz9RWdc"),
		},
	}
	k.Precompute()
	if err := k.Validate(); err != nil {
		t.Fatalf("chave RSA da RFC 7515 A.2 inválida (transcrição?): %v", err)
	}
	return k
}

const rfc7515A2Sig = "cC4hiUPoj9Eetdgtv3hF80EGrhuB__dzERat0XF9g2VtQgr9PJbu3XOiZj5RZmh7AAuHIm4Bh-0Qc_lF5YKt_O8W2Fp5jujGbds9uJdbF9CUAr7t1dnZcAcQjbKBYNX4BAynRFdiuB--f_nZLgrnbyTyWzO75vRK5h6xBArLIARNPvkSjtQBMHlb1L07Qe7K0GarZRmB_eSN9383LcOLn6_dO--xi12jzDwusC-eOkHWEsqtFZESc6BfI7noOPqvhJ1phCnvWh6IeYI2w9QOYEUipUTI8np6LbgGY9Fs98rqVt5AXLIhWkWywlVmtVrBp0igcN_IoypGlUPQGe77Rw"

// TestJWTRFC7515A2RS256: PKCS#1 v1.5 é determinístico, e a assinatura da RFC
// sai byte a byte.
func TestJWTRFC7515A2RS256(t *testing.T) {
	key := rfc7515A2Key(t)
	header := []byte(`{"alg":"RS256"}`)
	if got := b64url(header); got != "eyJhbGciOiJSUzI1NiJ9" {
		t.Fatalf("header = %s", got)
	}
	tok, err := jwtCompact("RS256", header, []byte(rfc7515Payload), key)
	if err != nil {
		t.Fatal(err)
	}
	if want := "eyJhbGciOiJSUzI1NiJ9." + rfc7515PayB64 + "." + rfc7515A2Sig; tok != want {
		t.Errorf("token =\n%s\nquer\n%s", tok, want)
	}
	if err := jwtVerify("RS256", "eyJhbGciOiJSUzI1NiJ9."+rfc7515PayB64, fromB64(t, rfc7515A2Sig), &key.PublicKey); err != nil {
		t.Errorf("a assinatura da RFC não verifica: %v", err)
	}
}

// ecKey monta uma chave EC a partir de d e confere que o ponto público
// derivado é o (x, y) publicado.
func ecKey(t *testing.T, curve elliptic.Curve, x, y, d string) *ecdsa.PrivateKey {
	t.Helper()
	k, err := ecdsa.ParseRawPrivateKey(curve, fromB64(t, d))
	if err != nil {
		t.Fatalf("d inválido: %v", err)
	}
	point := append([]byte{4}, append(fromB64(t, x), fromB64(t, y)...)...)
	pub, err := ecdsa.ParseUncompressedPublicKey(curve, point)
	if err != nil {
		t.Fatalf("(x, y) inválido: %v", err)
	}
	if !pub.Equal(&k.PublicKey) {
		t.Fatalf("(x, y) não corresponde a d")
	}
	return k
}

// rfc7515A3Key é a chave P-256 da RFC 7515 A.3.
func rfc7515A3Key(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	return ecKey(t, elliptic.P256(),
		"f83OJ3D2xF1Bg8vub9tLe1gHMzV76e8Tus9uPHvRVEU",
		"x_FEzRu9m36HLN_tue659LNpXW6pCyStikYjKIWI5a0",
		"jpsQnnGQmL-YBIffH1136cspYG6-0iY7X1fCE9-E9LI")
}

// TestJWTRFC7515A3ES256: ECDSA é aleatório — a assinatura da RFC não se
// reproduz, mas tem de verificar; e a nossa tem de verificar e ter 64 bytes.
func TestJWTRFC7515A3ES256(t *testing.T) {
	key := rfc7515A3Key(t)
	input := "eyJhbGciOiJFUzI1NiJ9." + rfc7515PayB64
	if got := jwtSigningInput([]byte(`{"alg":"ES256"}`), []byte(rfc7515Payload)); got != input {
		t.Fatalf("entrada = %s", got)
	}
	rfcSig := fromB64(t, "DtEhU3ljbEg8L38VWAfUAqOyKAM6-Xx-F4GawxaepmXFCgfTjDxw5djxLa8ISlSApmWQxfKTUJqPP3-Kg6NU1Q")
	if len(rfcSig) != 64 {
		t.Fatalf("assinatura com %d bytes, quer 64", len(rfcSig))
	}
	if err := jwtVerify("ES256", input, rfcSig, &key.PublicKey); err != nil {
		t.Errorf("a assinatura da RFC 7515 A.3 não verifica: %v", err)
	}
	ours, err := jwtSign("ES256", input, key)
	if err != nil || len(ours) != 64 {
		t.Fatalf("assinar: %v (len %d)", err, len(ours))
	}
	if err := jwtVerify("ES256", input, ours, &key.PublicKey); err != nil {
		t.Errorf("a nossa assinatura não verifica: %v", err)
	}
}

// TestJWTRFC7515A4ES512: ES512 usa a curva P-521, e a assinatura tem 132 bytes.
func TestJWTRFC7515A4ES512(t *testing.T) {
	key := ecKey(t, elliptic.P521(),
		"AekpBQ8ST8a8VcfVOTNl353vSrDCLLJXmPk06wTjxrrjcBpXp5EOnYG_NjFZ6OvLFV1jSfS9tsz4qUxcWceqwQGk",
		"ADSmRA43Z1DSNx_RvcLI87cdL07l6jQyyBXMoxVg_l2Th-x3S1WDhjDly79ajL4Kkd0AZMaZmh9ubmf63e3kyMj2",
		"AY5pb7A0UFiB3RELSD64fTLOSV_jazdF7fLYyuTw8lOfRhWg6Y6rUrPAxerEzgdRhajnu0ferB0d53vM9mE15j2C")
	input := jwtSigningInput([]byte(`{"alg":"ES512"}`), []byte("Payload"))
	if input != "eyJhbGciOiJFUzUxMiJ9.UGF5bG9hZA" {
		t.Fatalf("entrada = %s", input)
	}
	rfcSig := fromB64(t, "AdwMgeerwtHoh-l192l60hp9wAHZFVJbLfD_UxMi70cwnZOYaRI1bKPWROc-mZZqwqT2SI-KGDKB34XO0aw_7XdtAG8GaSwFKdCAPZgoXD2YBJZCPEX3xKpRwcdOO8KpEHwJjyqOgzDO7iKvU8vcnwNrmxYbSW9ERBXukOXolLzeO_Jn")
	if len(rfcSig) != 132 {
		t.Fatalf("assinatura com %d bytes, quer 132", len(rfcSig))
	}
	if err := jwtVerify("ES512", input, rfcSig, &key.PublicKey); err != nil {
		t.Errorf("a assinatura da RFC 7515 A.4 não verifica: %v", err)
	}
	ours, err := jwtSign("ES512", input, key)
	if err != nil || len(ours) != 132 {
		t.Fatalf("assinar: %v (len %d)", err, len(ours))
	}
	if err := jwtVerify("ES512", input, ours, &key.PublicKey); err != nil {
		t.Errorf("a nossa assinatura não verifica: %v", err)
	}
	// Curva errada para o algoritmo tem de ser recusada antes de assinar.
	if _, err := jwtSign("ES256", input, key); err == nil {
		t.Error("ES256 com chave P-521 deveria falhar")
	}
}

func TestJWTRFC7520HS256(t *testing.T) {
	// RFC 7520 §4.4. Os apóstrofos de "It’s" e "there’s" são U+2019; o de
	// "don't" é ASCII.
	payload := "It’s a dangerous business, Frodo, going out your door. You step onto the road, and if you don't keep your feet, there’s no knowing where you might be swept off to."
	header := `{"alg":"HS256","kid":"018c0ae5-4d9b-471b-bfd6-eef314bc7037"}`
	key := fromB64(t, "hJtXIZ2uSN5kbQfbtTNWbpdmhkV8FJG-Onbc6mxCcYg")
	tok, err := jwtCompact("HS256", []byte(header), []byte(payload), key)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(tok, ".")
	if want := "eyJhbGciOiJIUzI1NiIsImtpZCI6IjAxOGMwYWU1LTRkOWItNDcxYi1iZmQ2LWVlZjMxNGJjNzAzNyJ9"; parts[0] != want {
		t.Errorf("header = %s, quer %s", parts[0], want)
	}
	if want := "s0h6KThzkfBBBkLspW1h84VsJZFTsPPqMDA7g1Md7p0"; parts[2] != want {
		t.Errorf("assinatura = %s, quer %s", parts[2], want)
	}
}

func TestJWTHeader(t *testing.T) {
	for in, want := range map[string]string{
		"":              `{"alg":"RS256"}`,
		"  ":            `{"alg":"RS256"}`,
		`{"typ":"JWT"}`: `{"typ":"JWT","alg":"RS256"}`,
		"{\"typ\":\"JWT\",\r\n \"alg\":\"HS256\"}": `{"typ":"JWT","alg":"RS256"}`,
		// O alg do usuário é trocado ONDE ESTAVA; o resto fica na ordem dele.
		`{"kid":"k1", "alg":"none", "x":[1, 2]}`:       `{"kid":"k1","alg":"RS256","x":[1,2]}`,
		`{"n":12345678901234567890,"o":{"b":1,"a":2}}`: `{"n":12345678901234567890,"o":{"b":1,"a":2},"alg":"RS256"}`,
	} {
		got, err := jwtHeader([]byte(in), "RS256")
		if err != nil || string(got) != want {
			t.Errorf("jwtHeader(%q) = %q, %v; quer %q", in, got, err, want)
		}
	}
	for _, bad := range []string{`[1]`, `"x"`, `{"a":}`, `{"a":1`, `{"a":1} sobra`, `{"a":1}{"b":2}`, `null`} {
		if got, err := jwtHeader([]byte(bad), "RS256"); err == nil {
			t.Errorf("jwtHeader(%q) deveria falhar, deu %q", bad, got)
		}
	}
}

func TestJWTPayload(t *testing.T) {
	for in, want := range map[string]string{
		"": "{}", " \n": "{}",
		"{\n  \"sub\": \"ana\",\n  \"n\": 12345678901234567890\n}": `{"sub":"ana","n":12345678901234567890}`,
		`{"b":1, "a":[1, 2], "t":"é <tag>"}`:                       `{"b":1,"a":[1,2],"t":"é <tag>"}`,
	} {
		if got, ok := jwtPayload(in); !ok || got != want {
			t.Errorf("jwtPayload(%q) = %q, %v; quer %q", in, got, ok, want)
		}
	}
	for _, bad := range []string{`[1]`, `"texto"`, `12`, `{`, `{"a":1}}`} {
		if got, ok := jwtPayload(bad); ok {
			t.Errorf("jwtPayload(%q) deveria falhar, deu %q", bad, got)
		}
	}
}

// TestJWTFixedWidthES garante R e S com largura fixa mesmo quando começam por
// zero — o defeito clássico de quem converte com big.Int.Bytes(), que só
// aparece numa a cada cento e poucas assinaturas.
func TestJWTFixedWidthES(t *testing.T) {
	key := rfc7515A3Key(t)
	zeros := 0
	for range 2000 {
		sig, err := jwtSign("ES256", "a.b", key)
		if err != nil || len(sig) != 64 {
			t.Fatalf("assinatura com %d bytes: %v", len(sig), err)
		}
		if sig[0] == 0 || sig[32] == 0 {
			zeros++
			if err := jwtVerify("ES256", "a.b", sig, &key.PublicKey); err != nil {
				t.Fatalf("assinatura com zero à esquerda não verifica: %v", err)
			}
		}
	}
	t.Logf("%d de 2000 assinaturas tinham R ou S começando por 0x00 (esperado em torno de 16), todas com 64 bytes", zeros)
}

// generatedKeys são as chaves que os testes de JWT, ASAP e OAuth 1 usam. Não
// são vetor de nada: servem para assinar aqui e verificar aqui.
type generatedKeys struct {
	rsa        *rsa.PrivateKey
	p256, p384 *ecdsa.PrivateKey
	p521       *ecdsa.PrivateKey
}

// testKeys gera as chaves uma vez só (RSA de 2048 bits é lento). Não é
// seguro entre goroutines; nenhum teste deste pacote usa t.Parallel.
var testKeys = func() func(t *testing.T) generatedKeys {
	var k generatedKeys
	var done bool
	return func(t *testing.T) generatedKeys {
		t.Helper()
		if done {
			return k
		}
		var err error
		if k.rsa, err = rsa.GenerateKey(rand.Reader, 2048); err != nil {
			t.Fatal(err)
		}
		for curve, dst := range map[elliptic.Curve]**ecdsa.PrivateKey{elliptic.P256(): &k.p256, elliptic.P384(): &k.p384, elliptic.P521(): &k.p521} {
			if *dst, err = ecdsa.GenerateKey(curve, rand.Reader); err != nil {
				t.Fatal(err)
			}
		}
		done = true
		return k
	}
}()

func pemOf(t *testing.T, blockType string, der []byte, err error) string {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: blockType, Bytes: der}))
}

func pkcs8(t *testing.T, key any) string {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(key)
	return pemOf(t, "PRIVATE KEY", der, err)
}

func sec1(t *testing.T, key *ecdsa.PrivateKey) string {
	t.Helper()
	der, err := x509.MarshalECPrivateKey(key)
	return pemOf(t, "EC PRIVATE KEY", der, err)
}

func jwtParts(t *testing.T, tok string) (header, payload string, input string, sig []byte) {
	t.Helper()
	p := strings.Split(tok, ".")
	if len(p) != 3 {
		t.Fatalf("token com %d partes", len(p))
	}
	return string(fromB64(t, p[0])), string(fromB64(t, p[1])), p[0] + "." + p[1], fromB64(t, p[2])
}

// TestJWTTwelveAlgorithms assina pela API com cada algoritmo e verifica com a
// chave pública. Os vetores acima e a conferência com OpenSSL validam a
// implementação; aqui se detecta troca de hash, curva ou formato de chave.
func TestJWTTwelveAlgorithms(t *testing.T) {
	k := testKeys(t)
	pkcs1 := pemOf(t, "RSA PRIVATE KEY", x509.MarshalPKCS1PrivateKey(k.rsa), nil)
	// O `openssl ecparam -genkey` sem -noout escreve um bloco EC PARAMETERS
	// antes da chave; o parser tem de pular.
	withParamsPEM := "-----BEGIN EC PARAMETERS-----\nBgUrgQQAIg==\n-----END EC PARAMETERS-----\n" + sec1(t, k.p384)
	cases := []struct {
		alg, key string
		pub      any
	}{
		{"RS256", pkcs8(t, k.rsa), &k.rsa.PublicKey}, {"RS384", pkcs1, &k.rsa.PublicKey}, {"RS512", pkcs8(t, k.rsa), &k.rsa.PublicKey},
		{"PS256", pkcs1, &k.rsa.PublicKey}, {"PS384", pkcs8(t, k.rsa), &k.rsa.PublicKey}, {"PS512", pkcs8(t, k.rsa), &k.rsa.PublicKey},
		{"ES256", sec1(t, k.p256), &k.p256.PublicKey}, {"ES384", withParamsPEM, &k.p384.PublicKey}, {"ES512", pkcs8(t, k.p521), &k.p521.PublicKey},
	}
	for _, tc := range cases {
		t.Run(tc.alg, func(t *testing.T) {
			sch := newScheme(t, KindJWT, Params{"algorithm": tc.alg, "privateKey": tc.key, "payload": `{"sub":"teste"}`}, Options{})
			req, _ := http.NewRequest("GET", "https://api.example.com/", nil)
			if err := sch.Sign(req); err != nil {
				t.Fatal(err)
			}
			tok, ok := strings.CutPrefix(req.Header.Get("Authorization"), "Bearer ")
			if !ok {
				t.Fatalf("sem prefixo Bearer")
			}
			header, payload, input, sig := jwtParts(t, tok)
			if header != `{"alg":"`+tc.alg+`"}` || payload != `{"sub":"teste"}` {
				t.Errorf("header %s payload %s", header, payload)
			}
			if err := jwtVerify(tc.alg, input, sig, tc.pub); err != nil {
				t.Error(err)
			}
		})
	}
	for _, alg := range []string{"HS256", "HS384", "HS512"} {
		sch := newScheme(t, KindJWT, Params{"algorithm": alg, "secret": "segredo de teste"}, Options{})
		req, _ := http.NewRequest("GET", "https://api.example.com/", nil)
		if err := sch.Sign(req); err != nil {
			t.Fatal(err)
		}
		header, payload, input, sig := jwtParts(t, strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer "))
		if err := jwtVerify(alg, input, sig, []byte("segredo de teste")); err != nil || header != `{"alg":"`+alg+`"}` || payload != "{}" {
			t.Errorf("%s: %v (header %s, payload %s)", alg, err, header, payload)
		}
	}
}

func TestJWTViaAPI(t *testing.T) {
	// RFC 7515 A.1 pela API: o segredo em base64 é DECODIFICADO antes de virar
	// chave, e o payload já compacto passa intacto. O header da RFC tem
	// quebras de linha, que a compactação tira — por isso a assinatura é
	// outra, e o que se confere é que ela verifica com a chave da RFC.
	sch := newScheme(t, KindJWT, Params{"algorithm": "HS256", "secret": rfc7515A1Key, "isSecretBase64Encoded": "true",
		"header": rfc7515Header, "payload": rfc7515Payload}, Options{})
	req, _ := http.NewRequest("GET", "https://api.example.com/r?x=1", nil)
	req.Header.Set("Authorization", "Basic escrito-a-mao")
	if err := sch.Sign(req); err != nil {
		t.Fatal(err)
	}
	header, payload, input, sig := jwtParts(t, strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer "))
	if header != `{"typ":"JWT","alg":"HS256"}` || payload != `{"iss":"joe","exp":1300819380,"http://example.com/is_root":true}` {
		t.Errorf("header %s payload %s", header, payload)
	}
	if err := jwtVerify("HS256", input, sig, fromB64(t, rfc7515A1Key)); err != nil {
		t.Error(err)
	}

	// A ordem das chaves do usuário e o número grande ficam intactos; o
	// Postman, que reinterpreta o JSON, mandaria 12345678901234567000.
	sch = newScheme(t, KindJWT, Params{"algorithm": "HS256", "secret": "segredo", "header": `{"typ":"JWT", "kid":"k1"}`,
		"payload": "{\n  \"sub\": \"ana\",\n  \"n\": 12345678901234567890\n}", "headerPrefix": "  Token "}, Options{})
	req, _ = http.NewRequest("GET", "https://api.example.com/r?x=1", nil)
	if err := sch.Sign(req); err != nil {
		t.Fatal(err)
	}
	tok, ok := strings.CutPrefix(req.Header.Get("Authorization"), "Token ")
	header, payload, _, _ = jwtParts(t, tok)
	if !ok || header != `{"typ":"JWT","kid":"k1","alg":"HS256"}` || payload != `{"sub":"ana","n":12345678901234567890}` {
		t.Errorf("prefixo ok=%v header %s payload %s", ok, header, payload)
	}

	// headerPrefix presente e vazio manda o token puro.
	sch = newScheme(t, KindJWT, Params{"algorithm": "HS256", "secret": "segredo", "headerPrefix": ""}, Options{})
	if err := sch.Sign(req); err != nil {
		t.Fatal(err)
	}
	if got := req.Header.Get("Authorization"); strings.Contains(got, " ") || strings.Count(got, ".") != 2 {
		t.Errorf("sem prefixo: %q", got)
	}

	// Na query ("queryParam", no singular — o oauth2 escreve no plural): o
	// parâmetro de mesmo nome é substituído e o resto da query não é tocado.
	k := testKeys(t)
	sch = newScheme(t, KindJWT, Params{"algorithm": "PS256", "privateKey": pkcs8(t, k.rsa), "payload": `{"a":1}`,
		"addTokenTo": "queryParam", "queryParamKey": "jwt"}, Options{})
	req, _ = http.NewRequest("GET", "https://api.example.com/r?z=1&jwt=velho&a=b+c", nil)
	if err := sch.Sign(req); err != nil {
		t.Fatal(err)
	}
	rest, tok, ok := strings.Cut(req.URL.RawQuery, "&jwt=")
	_, _, input, sig = jwtParts(t, tok)
	if !ok || rest != "z=1&a=b+c" || req.Header.Get("Authorization") != "" {
		t.Errorf("query = %s", req.URL.RawQuery)
	}
	if err := jwtVerify("PS256", input, sig, &k.rsa.PublicKey); err != nil {
		t.Errorf("PS256 na query: %v", err)
	}
	// O nome padrão do parâmetro é "token".
	sch = newScheme(t, KindJWT, Params{"algorithm": "HS256", "secret": "s", "addTokenTo": "queryParam"}, Options{})
	req, _ = http.NewRequest("GET", "https://api.example.com/r", nil)
	if err := sch.Sign(req); err != nil || !strings.HasPrefix(req.URL.RawQuery, "token=ey") {
		t.Errorf("query = %s (%v)", req.URL.RawQuery, err)
	}
}

// TestJWTInvalidConfig: o que está errado aparece ao configurar, com o
// nome do campo e sem nada do material.
func TestJWTInvalidConfig(t *testing.T) {
	k := testKeys(t)
	const marker = "MATERIAL-SECRETO"
	encrypted := "-----BEGIN RSA PRIVATE KEY-----\nProc-Type: 4,ENCRYPTED\nDEK-Info: AES-256-CBC,00\n\n" + base64.StdEncoding.EncodeToString([]byte(marker)) + "\n-----END RSA PRIVATE KEY-----"
	encryptedP8 := "-----BEGIN ENCRYPTED PRIVATE KEY-----\n" + base64.StdEncoding.EncodeToString([]byte(marker)) + "\n-----END ENCRYPTED PRIVATE KEY-----"
	ed25519 := "-----BEGIN PRIVATE KEY-----\nMC4CAQAwBQYDK2VwBCIEIJ1hsZ3v/VpguoRK9JLsLMREScVpezJpGXA7rAMcrn9g\n-----END PRIVATE KEY-----"

	for name, tc := range map[string]struct {
		p       Params
		field   string
		missing bool
		says    string
	}{
		"sem algoritmo":           {Params{"secret": "x"}, "algorithm", true, ""},
		"algoritmo none":          {Params{"algorithm": "none", "secret": "x"}, "algorithm", false, "use um de"},
		"HS sem segredo":          {Params{"algorithm": "HS256"}, "secret", true, ""},
		"segredo que não é b64":   {Params{"algorithm": "HS256", "secret": "@@" + marker + "@@", "isSecretBase64Encoded": "true"}, "secret", false, "base64"},
		"RS sem chave":            {Params{"algorithm": "RS256"}, "privateKey", true, ""},
		"PEM ilegível":            {Params{"algorithm": "RS256", "privateKey": "-----BEGIN PRIVATE KEY-----\n" + base64.StdEncoding.EncodeToString([]byte(marker)) + "\n-----END PRIVATE KEY-----"}, "privateKey", false, "PKCS#8"},
		"texto que não é PEM":     {Params{"algorithm": "RS256", "privateKey": marker}, "privateKey", false, "bloco PEM"},
		"PKCS#1 cifrado":          {Params{"algorithm": "RS256", "privateKey": encrypted}, "privateKey", false, "cifrada"},
		"PKCS#8 cifrado":          {Params{"algorithm": "RS256", "privateKey": encryptedP8}, "privateKey", false, "cifrada"},
		"curva errada":            {Params{"algorithm": "ES256", "privateKey": pkcs8(t, k.p384)}, "privateKey", false, "P-256"},
		"EC onde se pede RSA":     {Params{"algorithm": "PS256", "privateKey": sec1(t, k.p256)}, "privateKey", false, "RSA"},
		"RSA onde se pede EC":     {Params{"algorithm": "ES512", "privateKey": pkcs8(t, k.rsa)}, "privateKey", false, "EC"},
		"Ed25519":                 {Params{"algorithm": "RS256", "privateKey": ed25519}, "privateKey", false, "RSA ou EC"},
		"payload não é objeto":    {Params{"algorithm": "HS256", "secret": "x", "payload": `["` + marker + `"]`}, "payload", false, "JSON"},
		"payload inválido":        {Params{"algorithm": "HS256", "secret": "x", "payload": `{"a":` + marker}, "payload", false, "JSON"},
		"header inválido":         {Params{"algorithm": "HS256", "secret": "x", "header": `{"` + marker}, "header", false, "JSON"},
		"destino desconhecido":    {Params{"algorithm": "HS256", "secret": "x", "addTokenTo": marker}, "addTokenTo", false, "use um de"},
		"prefixo com quebra":      {Params{"algorithm": "HS256", "secret": "x", "headerPrefix": "Bearer\r\n" + marker}, "headerPrefix", false, "quebra de linha"},
		"booleano que não é bool": {Params{"algorithm": "HS256", "secret": "x", "isSecretBase64Encoded": marker}, "isSecretBase64Encoded", false, "true nem false"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := New(KindJWT, tc.p, Options{})
			var ce *ConfigError
			if !errors.As(err, &ce) || len(ce.Fields) != 1 {
				t.Fatalf("erro = %v, quer um ConfigError de um campo", err)
			}
			f := ce.Fields[0]
			if f.Field != tc.field || f.Missing != tc.missing || !strings.Contains(f.Reason, tc.says) {
				t.Errorf("campo %q (falta=%v): %q", f.Field, f.Missing, f.Reason)
			}
			if errors.Is(err, ErrIncomplete) != tc.missing {
				t.Errorf("errors.Is(ErrIncomplete) = %v, quer %v", !tc.missing, tc.missing)
			}
			if strings.Contains(err.Error(), marker) || strings.Contains(err.Error(), base64.StdEncoding.EncodeToString([]byte(marker))) {
				t.Error("o erro repetiu o valor do campo")
			}
		})
	}
}

// TestNoEscapeHTML: o JSON de um token não vai para dentro de HTML, e um
// número grande numa claim não pode perder precisão.
func TestNoEscapeHTML(t *testing.T) {
	b, err := noEscapeHTML(map[string]any{"u": "a<b>&c", "n": json.Number("12345678901234567890")})
	if err != nil || string(b) != `{"n":12345678901234567890,"u":"a<b>&c"}` {
		t.Errorf("noEscapeHTML = %s, %v", b, err)
	}
}
