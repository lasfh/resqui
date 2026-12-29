package auth

import (
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"hash"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// oauth1BaseURI é o "base string URI" da RFC 5849 §3.4.1.2: esquema e host em
// minúsculas, porta só quando não é a padrão do esquema, caminho como vai na
// linha da requisição, sem query nem fragmento.
func oauth1BaseURI(u *url.URL) string {
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	if strings.Contains(host, ":") { // IPv6 literal
		host = "[" + host + "]"
	}
	if p := u.Port(); p != "" && !(scheme == "http" && p == "80") && !(scheme == "https" && p == "443") {
		host += ":" + p
	}
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	return scheme + "://" + host + path
}

// oauth1NormalizeParams é a §3.4.1.3.2: codifica nome e valor, ordena pelos
// bytes do nome codificado e depois do valor codificado, junta com = e &.
// oauth_signature e realm ficam de fora.
func oauth1NormalizeParams(params []pair) string {
	pairs := make([][2]string, 0, len(params))
	for _, p := range params {
		if p.name == "oauth_signature" || p.name == "realm" {
			continue
		}
		pairs = append(pairs, [2]string{percentEncode(p.name), percentEncode(p.value)})
	}
	slices.SortFunc(pairs, func(a, b [2]string) int {
		if c := strings.Compare(a[0], b[0]); c != 0 {
			return c
		}
		return strings.Compare(a[1], b[1])
	})
	var b strings.Builder
	for i, p := range pairs {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(p[0] + "=" + p[1])
	}
	return b.String()
}

// oauth1BaseString é a §3.4.1.1. params junta os parâmetros oauth_* e, quando
// é o caso, os do corpo de formulário; os da query de u entram aqui. Tudo
// chega DECODIFICADO: um "+" da query ou do corpo é espaço, e volta como %20
// (e, na base string, %2520 — a dupla codificação é a correta).
func oauth1BaseString(method string, u *url.URL, params []pair) string {
	all := append(parseForm(u.RawQuery), params...)
	return strings.ToUpper(method) + "&" + percentEncode(oauth1BaseURI(u)) + "&" +
		percentEncode(oauth1NormalizeParams(all))
}

// oauth1Methods são os sete métodos de assinatura que o Postman oferece. Só
// HMAC-SHA1, RSA-SHA1 e PLAINTEXT estão na RFC; os demais são extensão de fato.
var oauth1Methods = []string{"HMAC-SHA1", "HMAC-SHA256", "HMAC-SHA512", "RSA-SHA1", "RSA-SHA256", "RSA-SHA512", "PLAINTEXT"}

func oauth1Hash(signatureMethod string) (func() hash.Hash, crypto.Hash, bool) {
	switch {
	case strings.HasSuffix(signatureMethod, "-SHA1"):
		return sha1.New, crypto.SHA1, true
	case strings.HasSuffix(signatureMethod, "-SHA256"):
		return sha256.New, crypto.SHA256, true
	case strings.HasSuffix(signatureMethod, "-SHA512"):
		return sha512.New, crypto.SHA512, true
	}
	return nil, 0, false
}

// oauth1Sign devolve o valor CRU de oauth_signature, antes do percent-encode
// que ele leva ao viajar. key só é usada nos métodos RSA.
func oauth1Sign(signatureMethod, baseString, consumerSecret, tokenSecret string, key *rsa.PrivateKey) (string, error) {
	// O & vai sempre, mesmo com o segredo do token vazio.
	secret := percentEncode(consumerSecret) + "&" + percentEncode(tokenSecret)
	if signatureMethod == "PLAINTEXT" {
		return secret, nil // a própria chave: só serve sobre TLS
	}
	newHash, h, ok := oauth1Hash(signatureMethod)
	switch {
	case ok && strings.HasPrefix(signatureMethod, "HMAC-"):
		mac := hmac.New(newHash, []byte(secret))
		mac.Write([]byte(baseString))
		return base64.StdEncoding.EncodeToString(mac.Sum(nil)), nil
	case ok && strings.HasPrefix(signatureMethod, "RSA-"):
		if key == nil {
			return "", i18n.New("oauth1: o método pede uma chave privada RSA")
		}
		d := newHash()
		d.Write([]byte(baseString))
		// RSASSA-PKCS1-v1_5 (§3.4.3): determinístico, por isso dá para comparar
		// com os vetores.
		sig, err := rsa.SignPKCS1v15(rand.Reader, key, h, d.Sum(nil))
		if err != nil {
			return "", i18n.New("oauth1: a chave RSA não conseguiu assinar")
		}
		return base64.StdEncoding.EncodeToString(sig), nil
	}
	return "", i18n.New("oauth1: método de assinatura não suportado")
}

// oauth1BodyHash é o oauth_body_hash (extensão OAuth Request Body Hash):
// base64 do hash do corpo, com o hash do método de assinatura. Não existe
// para PLAINTEXT.
func oauth1BodyHash(signatureMethod string, body []byte) (string, bool) {
	newHash, _, ok := oauth1Hash(signatureMethod)
	if !ok {
		return "", false
	}
	h := newHash()
	h.Write(body)
	return base64.StdEncoding.EncodeToString(h.Sum(nil)), true
}

// oauth1AuthorizationHeader monta `OAuth realm="...", k="v", ...` (§3.5.1). Só
// entram parâmetros oauth_*; realm vem primeiro, é um quoted-string comum e
// não participa da assinatura. raw manda os valores sem percent-encode
// (disableHeaderEncoding).
func oauth1AuthorizationHeader(realm string, params []pair, raw bool) string {
	var parts []string
	if realm != "" {
		parts = append(parts, `realm="`+strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(realm)+`"`)
	}
	for _, p := range params {
		if !strings.HasPrefix(p.name, "oauth_") {
			continue
		}
		value := p.value
		if !raw {
			value = percentEncode(value)
		}
		parts = append(parts, percentEncode(p.name)+`="`+value+`"`)
	}
	return "OAuth " + strings.Join(parts, ", ")
}

// oauth1Names são os parâmetros que pertencem ao esquema: os que houver na
// query ou no corpo, de uma assinatura anterior ou escritos à mão, saem antes
// de assinar — senão entrariam duas vezes na base string.
var oauth1Names = []string{
	"oauth_consumer_key", "oauth_token", "oauth_signature_method", "oauth_timestamp", "oauth_nonce",
	"oauth_version", "oauth_callback", "oauth_verifier", "oauth_body_hash", "oauth_signature",
}

// oauth1 é o esquema OAuth 1.0a (RFC 5849).
type oauth1 struct {
	consumerKey    string
	consumerSecret Secret
	token          Secret
	tokenSecret    Secret
	method         string
	key            *rsa.PrivateKey // só nos métodos RSA

	callback, verifier, realm, version string
	// timestamp e nonce vêm preenchidos nas coleções que o Postman exporta;
	// com valor, são usados como estão (e o servidor recusa o timestamp velho).
	timestamp, nonce string

	// inHeader põe os parâmetros no Authorization; sem ele vão para o corpo
	// (POST e PUT com formulário) ou para a query.
	inHeader bool
	// withBodyHash acrescenta oauth_body_hash quando o corpo não é formulário.
	withBodyHash bool
	// withEmpty mantém na assinatura os parâmetros oauth_* sem valor.
	withEmpty bool
	// noEncode manda os valores do header sem percent-encode.
	noEncode bool
	opts     Options
}

func newOAuth1(r *reader, opts Options) *oauth1 {
	o := &oauth1{
		consumerKey: r.require("consumerKey"), consumerSecret: r.secret("consumerSecret"),
		token: r.secret("token"), tokenSecret: r.secret("tokenSecret"),
		method:   r.oneOf("signatureMethod", "HMAC-SHA1", oauth1Methods...),
		callback: r.text("callback"), verifier: r.text("verifier"), realm: r.raw("realm"), version: r.text("version"),
		timestamp: r.text("timestamp"), nonce: r.text("nonce"),
		inHeader: r.boolean("addParamsToHeader"), withBodyHash: r.boolean("includeBodyHash"),
		withEmpty: r.boolean("addEmptyParamsToSign"), noEncode: r.boolean("disableHeaderEncoding"),
		opts: opts,
	}
	if strings.HasPrefix(o.method, "RSA-") {
		// O alg só empresta ao conferidor a exigência de RSA com tamanho mínimo.
		if k := r.privateKey("privateKey", jwtAlg{family: "RS"}, o.method); k != nil {
			o.key = k.(*rsa.PrivateKey)
		}
	}
	if o.inHeader {
		r.headerSafe("realm")
		if o.noEncode {
			r.headerSafe("consumerKey", "token", "callback", "verifier", "version", "timestamp", "nonce")
		}
	}
	return o
}

func (o *oauth1) sign(req *http.Request) error {
	// O esquema é dono do Authorization em qualquer dos três destinos, como
	// no Postman: um header escrito à mão não convive com os parâmetros.
	req.Header.Del("Authorization")
	req.URL.RawQuery = removePairs(req.URL.RawQuery, oauth1Names...)

	// O corpo entra na assinatura, parâmetro a parâmetro, só quando é um
	// formulário (§3.4.1.3.1); qualquer outro corpo fica de fora, ou entra
	// inteiro pelo hash.
	form := hasBody(req) && isForm(req)
	var body []byte
	if form || (o.withBodyHash && hasBody(req)) {
		var err error
		if body, err = readBody(req); err != nil {
			return err
		}
	}
	if form {
		if cleaned := removePairs(string(body), oauth1Names...); cleaned != string(body) {
			body = []byte(cleaned)
			replaceBody(req, body)
		}
	}

	ts, nonce := o.timestamp, o.nonce
	if ts == "" {
		ts = strconv.FormatInt(o.opts.now().Unix(), 10)
	}
	if nonce == "" {
		// Onze caracteres alfanuméricos, como o Postman gera.
		nonce = o.opts.nonce(func() string { return randomText(11) })
	}

	// Os seis parâmetros de base entram sempre que têm valor — ou sempre, com
	// addEmptyParamsToSign. Os três opcionais só entram com valor.
	var oauth []pair
	base := func(name, value string) {
		if value != "" || o.withEmpty {
			oauth = append(oauth, pair{name, value})
		}
	}
	optional := func(name, value string) {
		if value != "" {
			oauth = append(oauth, pair{name, value})
		}
	}
	base("oauth_consumer_key", o.consumerKey)
	base("oauth_token", o.token.Reveal())
	base("oauth_signature_method", o.method)
	base("oauth_timestamp", ts)
	base("oauth_nonce", nonce)
	base("oauth_version", o.version)
	if o.withBodyHash && !form {
		// Sem corpo, o hash é o da sequência vazia.
		if h, ok := oauth1BodyHash(o.method, body); ok {
			optional("oauth_body_hash", h)
		}
	}
	optional("oauth_callback", o.callback)
	optional("oauth_verifier", o.verifier)

	signed := oauth
	if form {
		signed = append(slices.Clone(oauth), parseForm(string(body))...)
	}
	sig, err := oauth1Sign(o.method, oauth1BaseString(req.Method, signedURL(req), signed),
		o.consumerSecret.Reveal(), o.tokenSecret.Reveal(), o.key)
	if err != nil {
		return err
	}
	oauth = append(oauth, pair{"oauth_signature", sig})

	// RFC 5849 §3.5: os parâmetros vão para um lugar só. A ordem de escolha é
	// a do Postman: header se pedido; senão o corpo, quando ele é formulário e
	// o método é POST ou PUT; senão a query.
	if o.inHeader {
		req.Header.Set("Authorization", oauth1AuthorizationHeader(o.realm, oauth, o.noEncode))
		return nil
	}
	pairs := make([]string, len(oauth))
	for i, p := range oauth {
		pairs[i] = percentEncode(p.name) + "=" + percentEncode(p.value)
	}
	joined := strings.Join(pairs, "&")
	method := strings.ToUpper(req.Method)
	if form && (method == http.MethodPost || method == http.MethodPut) {
		replaceBody(req, []byte(joinPairs(string(body), joined)))
		return nil
	}
	req.URL.RawQuery = joinPairs(req.URL.RawQuery, joined)
	return nil
}
