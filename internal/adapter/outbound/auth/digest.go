package auth

import (
	"crypto/md5"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"hash"
	"net/http"
	"strings"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// digestParams é tudo que entra na conta de um Authorization: Digest
// (RFC 7616, compatível com a 2617 e a 2069).
type digestParams struct {
	Username  string
	Password  string
	Realm     string
	Nonce     string
	URI       string // request-target, igual ao que vai na linha da requisição
	Method    string
	Algorithm string // "", MD5, MD5-sess, SHA-256, SHA-256-sess, SHA-512-256, SHA-512-256-sess
	QOP       string // "", auth, auth-int
	NC        string // 8 dígitos hex; só com qop
	CNonce    string
	Opaque    string
	Userhash  bool
	Body      []byte // só entra em auth-int
}

// digestAlgorithms são os nomes aceitos, na grafia da RFC 7616.
var digestAlgorithms = []string{"MD5", "MD5-sess", "SHA-256", "SHA-256-sess", "SHA-512-256", "SHA-512-256-sess"}

// digestHash devolve a função de hash do algoritmo e se a variante é -sess. O
// nome é comparado sem diferenciar maiúsculas, e ausente vale MD5.
//
// SHA-512-256 é o SHA-512/256 da FIPS 180-4 §6.7, e NÃO o SHA-512 cortado em
// 256 bits: os valores impressos na RFC 7616 §3.9.2 saíram do hash cortado e
// estão errados (errata 4897).
func digestHash(algorithm string) (newHash func() hash.Hash, sess, ok bool) {
	alg := strings.ToUpper(strings.TrimSpace(algorithm))
	if alg == "" {
		alg = "MD5"
	}
	if base, trimmed := strings.CutSuffix(alg, "-SESS"); trimmed {
		alg, sess = base, true
	}
	switch alg {
	case "MD5":
		return md5.New, sess, true
	case "SHA-256":
		return sha256.New, sess, true
	case "SHA-512-256":
		return sha512.New512_256, sess, true
	}
	return nil, false, false
}

// digestResponse calcula o campo response e o valor que vai em username: o
// próprio nome, ou o hash dele quando o servidor pediu userhash.
func digestResponse(p digestParams) (response, usernameField string, err error) {
	newHash, sess, ok := digestHash(p.Algorithm)
	if !ok {
		return "", "", i18n.New("digest: algoritmo não suportado")
	}
	H := func(s string) string {
		h := newHash()
		h.Write([]byte(s))
		return hex.EncodeToString(h.Sum(nil))
	}

	// A1 usa SEMPRE o nome real, mesmo com userhash (RFC 7616 §3.4.4).
	ha1 := H(p.Username + ":" + p.Realm + ":" + p.Password)
	if sess {
		ha1 = H(ha1 + ":" + p.Nonce + ":" + p.CNonce)
	}

	a2 := p.Method + ":" + p.URI
	if p.QOP == "auth-int" {
		h := newHash()
		h.Write(p.Body)
		a2 += ":" + hex.EncodeToString(h.Sum(nil))
	}
	ha2 := H(a2)

	switch p.QOP {
	case "auth", "auth-int":
		response = H(ha1 + ":" + p.Nonce + ":" + p.NC + ":" + p.CNonce + ":" + p.QOP + ":" + ha2)
	case "":
		// Forma legada da RFC 2069: sem qop, sem nc, sem cnonce.
		response = H(ha1 + ":" + p.Nonce + ":" + ha2)
	default:
		return "", "", i18n.New("digest: qop não suportado")
	}

	usernameField = p.Username
	if p.Userhash {
		usernameField = H(p.Username + ":" + p.Realm)
	}
	return response, usernameField, nil
}

// quoteDigest põe o valor entre aspas escapando \ e ".
func quoteDigest(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// digestAuthorization monta o valor do header. algorithm, qop e nc vão SEM
// aspas (RFC 7616 §3.4: "MUST NOT generate the quoted string syntax").
func digestAuthorization(p digestParams) (string, error) {
	resp, user, err := digestResponse(p)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("Digest username=" + quoteDigest(user))
	b.WriteString(", realm=" + quoteDigest(p.Realm))
	b.WriteString(", nonce=" + quoteDigest(p.Nonce))
	b.WriteString(", uri=" + quoteDigest(p.URI))
	if p.Algorithm != "" {
		b.WriteString(", algorithm=" + p.Algorithm)
	}
	b.WriteString(", response=" + quoteDigest(resp))
	if p.Opaque != "" {
		b.WriteString(", opaque=" + quoteDigest(p.Opaque))
	}
	if p.QOP != "" {
		b.WriteString(", qop=" + p.QOP)
	}
	// Com qop vão nc e cnonce. Sem qop mas com -sess eles vão também: o A1 de
	// uma variante -sess depende do cnonce, e sem ele no header o servidor não
	// tem como refazer a conta. A combinação é mal definida na RFC 2617 (a
	// 7616 tornou o qop obrigatório); o Postman faz o mesmo para MD5-sess, e o
	// curl simplesmente desiste.
	if _, sess, _ := digestHash(p.Algorithm); p.QOP != "" || sess {
		b.WriteString(", nc=" + p.NC)
		b.WriteString(", cnonce=" + quoteDigest(p.CNonce))
	}
	if p.Userhash {
		b.WriteString(", userhash=true")
	}
	return b.String(), nil
}

// pickQOP escolhe entre as opções que o servidor ofereceu em qop="...", que é
// uma LISTA. auth vem primeiro porque não depende do corpo; auth-int só
// quando é a única. Sem opção conhecida, a resposta é a forma legada.
func pickQOP(offered string) string {
	hasAuth, hasInt := false, false
	for op := range strings.SplitSeq(offered, ",") {
		switch strings.ToLower(strings.TrimSpace(op)) {
		case "auth":
			hasAuth = true
		case "auth-int":
			hasInt = true
		}
	}
	switch {
	case hasAuth:
		return "auth"
	case hasInt:
		return "auth-int"
	}
	return ""
}

// digest é o esquema Digest. Os campos de realm em diante são os que o usuário
// pode pré-preencher; com realm e nonce presentes a primeira ida já sai
// assinada, como no Postman.
type digest struct {
	user     string
	password Secret

	realm, nonce, algorithm, qop, nc, cnonce, opaque string

	// noRetry desliga a segunda ida (disableRetryRequest).
	noRetry bool
	opts    Options
}

func newDigest(r *reader, opts Options) *digest {
	d := &digest{
		user: r.raw("username"), password: r.secret("password"),
		realm: r.raw("realm"), nonce: r.raw("nonce"), opaque: r.raw("opaque"), cnonce: r.raw("clientNonce"),
		algorithm: r.oneOf("algorithm", "MD5", digestAlgorithms...),
		qop:       r.oneOf("qop", "", "auth", "auth-int"),
		noRetry:   r.boolean("disableRetryRequest"),
		opts:      opts,
	}
	if d.user == "" {
		r.missing("username")
	}
	// A RFC pede exatamente oito dígitos hexadecimais; um "1" escrito à mão é
	// completado em vez de recusado.
	if nc := r.text("nonceCount"); nc != "" {
		if len(nc) > 8 || strings.Trim(nc, "0123456789abcdefABCDEF") != "" {
			r.invalid("nonceCount", "tem de ser um número hexadecimal de até 8 dígitos")
		} else {
			d.nc = strings.Repeat("0", 8-len(nc)) + nc
		}
	}
	r.headerSafe("username", "realm", "nonce", "opaque", "clientNonce")
	return d
}

func (d *digest) prefilled() bool { return d.realm != "" && d.nonce != "" }

// newCnonce gera o cnonce: 128 bits em hexadecimal. O Postman usa oito
// caracteres alfanuméricos; o valor é opaco para o servidor.
func newCnonce() string { return randomHex(16) }

// fromUser monta os parâmetros a partir do que foi pré-preenchido.
func (d *digest) fromUser() digestParams {
	p := digestParams{
		Username: d.user, Password: d.password.Reveal(), Realm: d.realm, Nonce: d.nonce,
		Algorithm: d.algorithm, QOP: d.qop, NC: d.nc, CNonce: d.cnonce, Opaque: d.opaque,
	}
	d.fill(&p)
	return p
}

// fromChallenge monta os parâmetros a partir do desafio do servidor. O algoritmo
// é o do desafio, e não o configurado: quem sabe o que vai conferir é ele.
func (d *digest) fromChallenge(ch challenge) digestParams {
	p := digestParams{
		Username: d.user, Password: d.password.Reveal(),
		Realm: ch.Params["realm"], Nonce: ch.Params["nonce"], Opaque: ch.Params["opaque"],
		Algorithm: ch.Params["algorithm"],
		QOP:       pickQOP(ch.Params["qop"]),
		Userhash:  strings.EqualFold(ch.Params["userhash"], "true"),
	}
	d.fill(&p)
	return p
}

// fill preenche nc e cnonce quando a conta precisa deles.
func (d *digest) fill(p *digestParams) {
	if _, sess, _ := digestHash(p.Algorithm); p.QOP == "" && !sess {
		return
	}
	if p.NC == "" {
		p.NC = "00000001"
	}
	if p.CNonce == "" {
		p.CNonce = d.opts.nonce(newCnonce)
	}
}

// sign só funciona com realm e nonce pré-preenchidos; sem eles a credencial
// depende do desafio, e quem quer a conversa completa usa Wrap.
func (d *digest) sign(req *http.Request) error {
	if !d.prefilled() {
		return ErrNeedsChallenge
	}
	return signDigest(req, d.fromUser())
}

func (d *digest) wrap(base http.RoundTripper, o WrapOptions) http.RoundTripper {
	return &digestTransport{base: base, d: d, o: o, sc: scope{follow: o.FollowAuth}}
}

// signDigest tira método, uri e corpo da própria requisição e põe o header.
func signDigest(req *http.Request, p digestParams) error {
	p.Method = req.Method
	p.URI = req.URL.RequestURI()
	if p.QOP == "auth-int" {
		body, err := readBody(req)
		if err != nil {
			return err
		}
		p.Body = body
	}
	h, err := digestAuthorization(p)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", h)
	return nil
}
