package auth

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"encoding/json/jsontext"
	"hash"
	"io"
	"net/http"
	"strings"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// b64url é o base64url SEM padding da RFC 7515 §2.
func b64url(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// jwtSigningInput é ASCII(BASE64URL(header) || '.' || BASE64URL(payload)). Os
// bytes do header e do payload entram como estão: a assinatura cobre a
// serialização exata, espaços e ordem de chaves incluídos.
func jwtSigningInput(headerJSON, payloadJSON []byte) string {
	return b64url(headerJSON) + "." + b64url(payloadJSON)
}

type jwtAlg struct {
	family  string // HS, RS, PS, ES
	hash    crypto.Hash
	newHash func() hash.Hash
	curve   elliptic.Curve
	octets  int // tamanho de R e de S em bytes (ES)
}

// jwtAlgorithms são os doze que o Postman oferece. `none` não existe.
var jwtAlgorithms = []string{"HS256", "HS384", "HS512", "RS256", "RS384", "RS512",
	"PS256", "PS384", "PS512", "ES256", "ES384", "ES512"}

func jwtAlgOf(alg string) (jwtAlg, bool) {
	if len(alg) != 5 {
		return jwtAlg{}, false
	}
	a := jwtAlg{family: alg[:2]}
	switch alg[2:] {
	case "256":
		a.hash, a.newHash, a.curve, a.octets = crypto.SHA256, sha256.New, elliptic.P256(), 32
	case "384":
		a.hash, a.newHash, a.curve, a.octets = crypto.SHA384, sha512.New384, elliptic.P384(), 48
	case "512":
		// ES512 usa a curva P-521 (521 bits, 66 bytes), não uma "P-512".
		a.hash, a.newHash, a.curve, a.octets = crypto.SHA512, sha512.New, elliptic.P521(), 66
	default:
		return jwtAlg{}, false
	}
	switch a.family {
	case "HS", "RS", "PS", "ES":
		return a, true
	}
	return jwtAlg{}, false
}

// jwtSign assina a entrada. key é []byte (HS*), *rsa.PrivateKey (RS*, PS*)
// ou *ecdsa.PrivateKey (ES*). O erro nunca carrega material da chave.
func jwtSign(alg, signingInput string, key any) ([]byte, error) {
	a, ok := jwtAlgOf(alg)
	if !ok {
		return nil, i18n.New("jwt: algoritmo não suportado")
	}
	h := a.newHash()
	h.Write([]byte(signingInput))
	digest := h.Sum(nil)

	switch a.family {
	case "HS":
		secret, ok := key.([]byte)
		if !ok {
			return nil, i18n.New("jwt: o algoritmo pede um segredo")
		}
		m := hmac.New(a.newHash, secret)
		m.Write([]byte(signingInput))
		return m.Sum(nil), nil
	case "RS", "PS":
		k, ok := key.(*rsa.PrivateKey)
		if !ok {
			return nil, i18n.New("jwt: o algoritmo pede uma chave privada RSA")
		}
		var sig []byte
		var err error
		if a.family == "RS" {
			sig, err = rsa.SignPKCS1v15(rand.Reader, k, a.hash, digest)
		} else {
			// RFC 7518 §3.5: o sal tem o tamanho da saída do hash, MGF1 com o
			// mesmo hash.
			sig, err = rsa.SignPSS(rand.Reader, k, a.hash, digest,
				&rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash, Hash: a.hash})
		}
		if err != nil {
			return nil, i18n.New("jwt: a chave RSA não conseguiu assinar")
		}
		return sig, nil
	default: // ES
		k, ok := key.(*ecdsa.PrivateKey)
		if !ok {
			return nil, i18n.New("jwt: o algoritmo pede uma chave privada EC")
		}
		if k.Curve != a.curve {
			return nil, i18n.New("jwt: a curva da chave não é a do algoritmo")
		}
		r, s, err := ecdsa.Sign(rand.Reader, k, digest)
		if err != nil {
			return nil, i18n.New("jwt: a chave EC não conseguiu assinar")
		}
		// RFC 7518 §3.4: R || S, cada um em big-endian com largura FIXA. O DER
		// de SignASN1 não serve, e cortar os zeros à esquerda (big.Int.Bytes)
		// produz um token inválido a cada cento e poucas assinaturas — o tipo
		// de defeito que passa em todos os testes e aparece em produção.
		sig := make([]byte, 2*a.octets)
		r.FillBytes(sig[:a.octets])
		s.FillBytes(sig[a.octets:])
		return sig, nil
	}
}

// jwtCompact devolve header.payload.assinatura.
func jwtCompact(alg string, headerJSON, payloadJSON []byte, key any) (string, error) {
	input := jwtSigningInput(headerJSON, payloadJSON)
	sig, err := jwtSign(alg, input, key)
	if err != nil {
		return "", err
	}
	return input + "." + b64url(sig), nil
}

// jwtHeader compacta o header do usuário e garante "alg" com o valor certo,
// preservando a ordem das chaves que ele escreveu. O algoritmo escolhido
// sempre vence o que estiver no JSON, e header vazio vira {"alg":"..."} — sem
// "typ", como no Postman.
//
// A reescrita é feita token a token (jsontext), e não decodificando para um
// mapa: um mapa perderia a ordem, e a assinatura cobre os bytes exatos.
func jwtHeader(userHeader []byte, alg string) ([]byte, error) {
	invalidErr := i18n.New("jwt: o header precisa ser um objeto JSON válido")
	if len(bytes.TrimSpace(userHeader)) == 0 {
		userHeader = []byte("{}")
	}
	dec := jsontext.NewDecoder(bytes.NewReader(userHeader))
	var out bytes.Buffer
	enc := jsontext.NewEncoder(&out)
	if dec.PeekKind() != '{' {
		return nil, invalidErr
	}
	dec.ReadToken()
	enc.WriteToken(jsontext.BeginObject)
	seen := false
	for dec.PeekKind() != '}' {
		tk, err := dec.ReadToken()
		if err != nil {
			return nil, invalidErr
		}
		name := tk.String() // o Token só vale até a próxima leitura
		value, err := dec.ReadValue()
		if err != nil {
			return nil, invalidErr
		}
		enc.WriteToken(jsontext.String(name))
		if name == "alg" {
			enc.WriteToken(jsontext.String(alg))
			seen = true
			continue
		}
		if err := enc.WriteValue(value); err != nil {
			return nil, invalidErr
		}
	}
	if !seen {
		enc.WriteToken(jsontext.String("alg"))
		enc.WriteToken(jsontext.String(alg))
	}
	if err := enc.WriteToken(jsontext.EndObject); err != nil {
		return nil, invalidErr
	}
	// Depois do objeto não pode sobrar nada.
	dec.ReadToken()
	if _, err := dec.ReadToken(); err != io.EOF {
		return nil, invalidErr
	}
	return bytes.TrimSpace(out.Bytes()), nil
}

// jwtPayload compacta o payload SEM reinterpretá-lo: o Postman faz JSON.parse
// seguido de JSON.stringify, que estraga número grande (12345678901234567890
// vira 12345678901234567000). Vazio vale {}. Nada é acrescentado — nem iat,
// nem exp.
func jwtPayload(text string) (string, bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "{}", true
	}
	var b bytes.Buffer
	if !strings.HasPrefix(text, "{") || json.Compact(&b, []byte(text)) != nil {
		return "", false
	}
	return b.String(), true
}

// jwtScheme gera um JWT assinado e o anexa.
type jwtScheme struct {
	alg string
	// secret é a chave dos HS*, já decodificada quando veio em base64. Fica
	// num Secret justamente por ser material derivado: num []byte, sairia em
	// decimal num %v do esquema.
	secret     Secret
	privateKey crypto.Signer // *rsa.PrivateKey ou *ecdsa.PrivateKey

	header  string
	payload string

	inQuery bool
	prefix  string
	param   string
}

func newJWT(r *reader) *jwtScheme {
	// O nome do algoritmo vale em qualquer caixa, como as opções dos outros
	// esquemas; no token ele sai na grafia da RFC 7518.
	j := &jwtScheme{alg: strings.ToUpper(r.text("algorithm")), prefix: r.prefix(), param: r.text("queryParamKey")}
	j.inQuery = r.oneOf("addTokenTo", "header", "header", "queryParam", "queryParams", "query") != "header"
	if j.param == "" {
		j.param = "token"
	}
	if !j.inQuery {
		r.headerSafe("headerPrefix")
	}

	a, ok := jwtAlgOf(j.alg)
	switch {
	case j.alg == "":
		r.missing("algorithm")
	case !ok:
		r.invalid("algorithm", "não reconhecido; use um de: %s", strings.Join(jwtAlgorithms, ", "))
	case a.family == "HS":
		j.secret = r.requireSecret("secret")
		if r.boolean("isSecretBase64Encoded") && !j.secret.IsZero() {
			raw, ok := fromBase64(j.secret.Reveal())
			if !ok {
				r.invalid("secret", "não é base64 válido")
			}
			j.secret = NewSecret(string(raw))
		}
	default:
		j.privateKey = r.privateKey("privateKey", a, j.alg)
	}

	header, err := jwtHeader([]byte(r.raw("header")), j.alg)
	if err != nil {
		r.invalid("header", "não é um objeto JSON válido")
	}
	j.header = string(header)
	if j.payload, ok = jwtPayload(r.raw("payload")); !ok {
		r.invalid("payload", "não é um objeto JSON válido")
	}
	return j
}

// privateKey lê e confere a chave de um algoritmo assimétrico.
func (r *reader) privateKey(key string, a jwtAlg, alg string) crypto.Signer {
	if strings.TrimSpace(r.p[key]) == "" {
		r.missing(key)
		return nil
	}
	k, err := parsePrivateKey([]byte(r.p[key]))
	if err != nil {
		r.reject(key, err)
		return nil
	}
	if reason := checkKey(a, alg, k); reason != nil {
		r.reject(key, reason)
		return nil
	}
	return k
}

// token assina de novo a cada chamada: PS* e ES* são aleatórios, e o custo dos
// demais não justifica guardar um token que é credencial.
func (j *jwtScheme) token() (string, error) {
	var key any = j.privateKey
	if j.privateKey == nil {
		key = []byte(j.secret.Reveal())
	}
	return jwtCompact(j.alg, []byte(j.header), []byte(j.payload), key)
}

func (j *jwtScheme) sign(req *http.Request) error {
	tok, err := j.token()
	if err != nil {
		return err
	}
	if j.inQuery {
		req.URL.RawQuery = setPair(req.URL.RawQuery, j.param, tok)
		return nil
	}
	req.Header.Set("Authorization", withPrefix(j.prefix, tok))
	return nil
}
