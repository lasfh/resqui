package auth

import (
	"bytes"
	"crypto"
	"encoding/json"
	"maps"
	"net/http"
	"strings"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// asap é o Atlassian S2S Authentication Protocol: um JWT de vida curta, com
// cabeçalho e claims fixos, enviado como `Authorization: Bearer <jwt>` (a
// especificação proíbe corpo e query).
type asap struct {
	alg string
	kid string
	key crypto.Signer
	// claims são as que valem para todo token: iss, sub e aud, mais as extras
	// do usuário. iat, exp e jti entram a cada assinatura, a menos que as
	// extras já os tragam.
	claims map[string]any
	ttl    time.Duration
	opts   Options
}

// asapAlgorithms: só assimétricos — a especificação proíbe `none` e os HS*.
var asapAlgorithms = []string{"RS256", "RS384", "RS512", "PS256", "PS384", "PS512", "ES256", "ES384", "ES512"}

func newASAP(r *reader, opts Options) *asap {
	a := &asap{alg: r.oneOf("alg", "RS256", asapAlgorithms...), opts: opts, claims: map[string]any{}}

	// As claims extras vencem os campos soltos, como no Postman: é por elas
	// que se escreve o que o campo não comporta — uma audiência em lista, por
	// exemplo.
	if text := strings.TrimSpace(r.raw("claims")); text != "" {
		dec := json.NewDecoder(strings.NewReader(text))
		dec.UseNumber() // um número grande numa claim não pode perder precisão
		if err := dec.Decode(&a.claims); err != nil || a.claims == nil || dec.More() {
			r.invalid("claims", "não é um objeto JSON válido")
			a.claims = map[string]any{}
		}
	}
	setDefault := func(claim, field string, value any) {
		if _, has := a.claims[claim]; has {
			return
		}
		if text, ok := value.(string); ok && text == "" {
			if field != "" {
				r.missing(field)
			}
			return
		}
		a.claims[claim] = value
	}
	setDefault("iss", "iss", r.text("iss"))
	setDefault("aud", "aud", audience(r.text("aud")))
	// Sem sub o Postman escreve o próprio emissor; a especificação diz que o
	// receptor assumiria o mesmo.
	if iss, ok := a.claims["iss"].(string); ok {
		setDefault("sub", "", r.text("sub"))
		setDefault("sub", "", iss)
	}

	// exp, no Postman, é a duração em segundos, e não o instante.
	secs := r.integer("exp", 3600)
	if secs <= 0 {
		r.invalid("exp", "tem de ser a vida do token em segundos, maior que zero")
	}
	a.ttl = time.Duration(secs) * time.Second

	var keyKid string
	if strings.TrimSpace(r.raw("privateKey")) == "" {
		r.missing("privateKey")
	} else if key, kid, err := parseKeyOrDataURI(r.raw("privateKey")); err != nil {
		r.reject("privateKey", err)
	} else if alg, _ := jwtAlgOf(a.alg); checkKey(alg, a.alg, key) != nil {
		r.reject("privateKey", checkKey(alg, a.alg, key))
	} else {
		a.key, keyKid = key, kid
	}

	// O kid vai no cabeçalho, e não entre as claims.
	a.kid = r.text("kid")
	if fromJSON, ok := a.claims["kid"].(string); ok && fromJSON != "" {
		a.kid = fromJSON
	}
	delete(a.claims, "kid")
	switch {
	case a.kid == "" && keyKid == "":
		r.missing("kid")
	case a.kid == "":
		a.kid = keyKid
	case keyKid != "" && keyKid != a.kid:
		r.invalid("privateKey", "traz um kid diferente do configurado")
	}
	return a
}

// audience aceita uma lista JSON no campo aud: a especificação permite várias
// audiências, e o campo de texto do Postman só comporta uma.
func audience(v string) any {
	if strings.HasPrefix(v, "[") {
		var list []string
		if json.Unmarshal([]byte(v), &list) == nil && len(list) > 0 {
			return list
		}
	}
	return v
}

func (a *asap) sign(req *http.Request) error {
	now := a.opts.now()
	claims := maps.Clone(a.claims)
	setDefault := func(claim string, value any) {
		if _, has := claims[claim]; !has {
			claims[claim] = value
		}
	}
	setDefault("iat", now.Unix())
	setDefault("exp", now.Add(a.ttl).Unix())
	setDefault("jti", a.opts.nonce(newUUID))

	header, err := noEscapeHTML(struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}{a.alg, a.kid})
	if err != nil {
		return i18n.New("asap: montar o cabeçalho do token")
	}
	payload, err := noEscapeHTML(claims)
	if err != nil {
		return i18n.New("asap: montar as claims do token")
	}
	tok, err := jwtCompact(a.alg, header, payload, a.key)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	return nil
}

// noEscapeHTML serializa sem trocar <, > e & por < e afins: o JSON de um
// JWT não vai para dentro de HTML, e o escape só o deixaria diferente do que
// as outras bibliotecas produzem.
func noEscapeHTML(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSpace(b.Bytes()), nil
}
