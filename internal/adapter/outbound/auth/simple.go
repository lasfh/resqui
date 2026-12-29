package auth

import (
	"net/http"
	"strings"
)

// Os quatro esquemas deste arquivo só põem um valor pronto no lugar certo:
// não assinam nada e não leem o corpo.

// bearer põe `Authorization: Bearer <token>`.
type bearer struct{ token Secret }

func newBearer(r *reader) *bearer {
	r.headerSafe("token")
	return &bearer{token: r.secret("token")}
}

// Sem token não há o que mandar, e o Authorization que o usuário tiver
// escrito à mão fica como está — é o que o Postman faz e o que o Resqui já
// fazia.
func (b *bearer) sign(req *http.Request) error {
	if b.token.IsZero() {
		return nil
	}
	req.Header.Set("Authorization", "Bearer "+b.token.Reveal())
	return nil
}

// basic é o HTTP Basic da RFC 7617: usuário e senha em UTF-8.
type basic struct {
	user     string
	password Secret
}

func newBasic(r *reader) *basic {
	return &basic{user: r.raw("username"), password: r.secret("password")}
}

func (b *basic) sign(req *http.Request) error {
	if b.user == "" && b.password.IsZero() {
		return nil
	}
	req.SetBasicAuth(b.user, b.password.Reveal())
	return nil
}

// apiKey põe uma chave num header ou num parâmetro da query.
type apiKey struct {
	name    string
	value   Secret
	inQuery bool
}

func newAPIKey(r *reader) *apiKey {
	// Qualquer coisa que não seja "query" vale como header, como no Postman.
	a := &apiKey{name: r.text("key"), value: r.secret("value"), inQuery: strings.EqualFold(r.text("in"), "query")}
	if !a.inQuery {
		if a.name != "" && !isToken(a.name) {
			r.invalid("key", "não é um nome de header válido")
		}
		r.headerSafe("value")
	}
	return a
}

// Sem nome não há onde pôr o valor.
func (a *apiKey) sign(req *http.Request) error {
	if a.name == "" {
		return nil
	}
	if a.inQuery {
		req.URL.RawQuery = setPair(req.URL.RawQuery, a.name, a.value.Reveal())
		return nil
	}
	req.Header.Set(a.name, a.value.Reveal())
	return nil
}

// isToken diz se s é um token da RFC 9110 §5.6.2, que é o que um nome de
// header tem de ser.
func isToken(s string) bool {
	for i := 0; i < len(s); i++ {
		if !isTchar(s[i]) {
			return false
		}
	}
	return s != ""
}

// oauth2Attach põe na requisição um token OAuth 2.0 que já existe. Obtê-lo e
// renová-lo é trabalho do TokenManager.
type oauth2Attach struct {
	token   Secret
	inQuery bool
	prefix  string
}

func newOAuth2(r *reader) *oauth2Attach {
	// O Postman escreve "queryParams" aqui e "queryParam" no jwt; aceitar as
	// duas grafias nos dois poupa um erro que ninguém entenderia.
	dest := r.oneOf("addTokenTo", "header", "header", "queryParams", "queryParam", "query")
	o := &oauth2Attach{token: r.secret("accessToken"), inQuery: dest != "header", prefix: r.prefix()}
	if strings.EqualFold(r.text("tokenType"), "mac") {
		// O Postman, diante de um token MAC, envia a requisição sem credencial
		// nenhuma. Dizer que não é suportado é mais útil do que um 401.
		r.invalid("tokenType", "mac não é suportado; só tokens do tipo bearer")
	}
	if !o.inQuery {
		r.headerSafe("accessToken", "headerPrefix")
	}
	return o
}

// O esquema é dono do Authorization e do parâmetro access_token: o que houver
// escrito à mão sai antes, nos dois modos, como no Postman. O nome do
// parâmetro é sempre access_token (RFC 6750 §2.3).
func (o *oauth2Attach) sign(req *http.Request) error {
	if o.token.IsZero() {
		return nil
	}
	req.Header.Del("Authorization")
	if o.inQuery {
		req.URL.RawQuery = setPair(req.URL.RawQuery, "access_token", o.token.Reveal())
		return nil
	}
	req.URL.RawQuery = removePairs(req.URL.RawQuery, "access_token")
	req.Header.Set("Authorization", withPrefix(o.prefix, o.token.Reveal()))
	return nil
}

// prefix lê headerPrefix. A chave ausente vale Bearer; presente, vale o que
// estiver escrito, e vazio (ou só espaços) manda o token sem prefixo.
func (r *reader) prefix() string {
	v, ok := r.p["headerPrefix"]
	if !ok {
		return "Bearer"
	}
	return strings.TrimSpace(v)
}

func withPrefix(prefix, token string) string {
	if prefix == "" {
		return token
	}
	return prefix + " " + token
}
