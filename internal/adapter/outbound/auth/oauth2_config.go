package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Os fluxos do OAuth 2.0, com os nomes que o Postman grava em grant_type — que
// não são os do protocolo: na rede, password_credentials vai como "password" e
// authorization_code_with_pkce como "authorization_code".
const (
	GrantAuthorizationCode     = "authorization_code"
	GrantAuthorizationCodePKCE = "authorization_code_with_pkce"
	GrantImplicit              = "implicit"
	GrantPassword              = "password_credentials"
	GrantClientCredentials     = "client_credentials"
)

// Onde um parâmetro avulso do OAuth 2.0 é enviado (o send_as do Postman).
const (
	SendInBody   = "request_body"
	SendInURL    = "request_url"
	SendInHeader = "request_header"
)

// OAuth2Param é um parâmetro avulso de um dos pedidos do fluxo — os
// authRequestParams, tokenRequestParams e refreshRequestParams do Postman.
type OAuth2Param struct {
	Key   string
	Value string
	// SendAs é SendInBody, SendInURL ou SendInHeader. No pedido de
	// autorização tudo vai na URL: é uma navegação do navegador, sem corpo nem
	// header que se possa escolher.
	SendAs string
}

// Doer é quem envia os pedidos ao servidor de autorização. A interface é
// declarada aqui porque quem a consome é este pacote; *http.Client a atende.
type Doer interface {
	Do(*http.Request) (*http.Response, error)
}

// OAuth2Config é a configuração de um cliente OAuth 2.0, já resolvida. Diz
// como o token é OBTIDO; como ele é anexado à requisição é assunto de
// New("oauth2", ...).
type OAuth2Config struct {
	// TokenName é o rótulo que o usuário deu ao token. Entra na chave de
	// cache: é o que permite guardar dois tokens da mesma configuração — o de
	// um usuário comum e o de um administrador, por exemplo.
	TokenName string
	// GrantType é um dos Grant*.
	GrantType string

	// AuthURL é o endpoint de autorização (só os fluxos com navegador) e
	// TokenURL o de token; os dois entram na chave de cache, porque o mesmo
	// cliente em outro servidor é outro token.
	AuthURL  string
	TokenURL string
	// RefreshURL vazia usa TokenURL.
	RefreshURL string

	// ClientID identifica o cliente e entra na chave de cache; ClientSecret
	// não entra (ver CacheKey) e só sai daqui no pedido de token.
	ClientID     string
	ClientSecret Secret
	// Scope é a lista separada por espaço; a ordem não muda a chave de cache.
	Scope string
	// State é o que o usuário escreveu no campo. Quem conduz a autorização
	// deve preferir NewState: um valor fixo não protege o retorno.
	State       string
	RedirectURI string
	// ClientAuthInBody manda client_id e client_secret no corpo do pedido em
	// vez de no Authorization: Basic (client_authentication = "body").
	ClientAuthInBody bool

	// Username e Password são do fluxo de senha.
	Username string
	Password Secret

	// ChallengeMethod é o método do PKCE: "S256" (padrão) ou "plain".
	ChallengeMethod string
	// CodeVerifier, quando o usuário o fixou; vazio manda gerar um por
	// autorização, que é o certo.
	CodeVerifier Secret

	AuthParams    []OAuth2Param
	TokenParams   []OAuth2Param
	RefreshParams []OAuth2Param

	// HTTP envia os pedidos desta configuração. nil usa o cliente do
	// TokenManager. Existe para que o pedido de token saia com as mesmas
	// opções da requisição — verificação de TLS desligada para um servidor de
	// desenvolvimento, por exemplo. Não entra na chave de cache.
	HTTP Doer
}

// OAuth2FromParams lê a configuração dos parâmetros do bloco oauth2, com as
// chaves do Postman: tokenName, grant_type, authUrl, accessTokenUrl,
// refreshTokenUrl, clientId, clientSecret, scope, state, redirect_uri,
// client_authentication, username, password, challengeAlgorithm,
// code_verifier, authRequestParams, tokenRequestParams, refreshRequestParams
// e os legados audience e resource.
//
// A leitura é tolerante com o que falta — uma configuração que só anexa um
// token colado à mão não tem URL nenhuma — e só recusa o que está malformado.
// O que cada operação exige é conferido por ela.
func OAuth2FromParams(p Params) (OAuth2Config, error) {
	r := &reader{kind: KindOAuth2, p: p}
	c := OAuth2Config{
		TokenName: r.text("tokenName"),
		// Sem grant_type, o padrão é o do aplicativo do Postman.
		GrantType: r.oneOf("grant_type", GrantAuthorizationCode, GrantAuthorizationCode,
			GrantAuthorizationCodePKCE, GrantImplicit, GrantPassword, GrantClientCredentials),
		AuthURL: r.url("authUrl"), TokenURL: r.url("accessTokenUrl"), RefreshURL: r.url("refreshTokenUrl"),
		ClientID: r.text("clientId"), ClientSecret: r.secret("clientSecret"),
		Scope: r.text("scope"), State: r.text("state"), RedirectURI: r.text("redirect_uri"),
		ClientAuthInBody: r.oneOf("client_authentication", "header", "header", "body") == "body",
		Username:         r.raw("username"), Password: r.secret("password"),
		ChallengeMethod: r.oneOf("challengeAlgorithm", "S256", "S256", "plain"),
		CodeVerifier:    r.secret("code_verifier"),
		AuthParams:      r.extraParams("authRequestParams", SendInURL),
		TokenParams:     r.extraParams("tokenRequestParams", SendInBody),
		RefreshParams:   r.extraParams("refreshRequestParams", SendInBody),
	}
	if v := c.CodeVerifier.Reveal(); v != "" && !validVerifier(v) {
		r.invalid("code_verifier", "tem de ter de 43 a 128 caracteres entre letras, dígitos, '-', '.', '_' e '~'")
	}
	// audience e resource são a forma antiga dos parâmetros avulsos. Vão nos
	// dois pedidos: há servidor que os quer na autorização e servidor que os
	// quer na troca, e quem não os conhece os ignora.
	for _, key := range []string{"audience", "resource"} {
		for _, value := range r.legacy(key) {
			c.AuthParams = append(c.AuthParams, OAuth2Param{Key: key, Value: value, SendAs: SendInURL})
			c.TokenParams = append(c.TokenParams, OAuth2Param{Key: key, Value: value, SendAs: SendInBody})
		}
	}
	return c, r.err()
}

// url lê um endereço http ou https. O erro do url.Parse não é repassado: ele
// repete a entrada, e uma URL de token pode trazer segredo na query.
func (r *reader) url(key string) string {
	v := r.text(key)
	if v == "" {
		return ""
	}
	u, err := url.Parse(v)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		r.invalid(key, "não é uma URL http ou https")
	}
	return v
}

// maxExtraParams limita as listas *RequestParams. O valor vem de arquivo
// importado, e nenhuma configuração de verdade chega perto disso.
const maxExtraParams = 200

// extraParams lê uma lista *RequestParams, que chega como o JSON
// compacto de `[{"key","value","enabled","send_as"}]`. Item desligado fica de
// fora; chave repetida entra todas as vezes.
func (r *reader) extraParams(key, defaultDest string) []OAuth2Param {
	text := strings.TrimSpace(r.p[key])
	if text == "" {
		return nil
	}
	var items []struct {
		Key     string `json:"key"`
		Value   any    `json:"value"`
		Enabled *bool  `json:"enabled"`
		SendAs  string `json:"send_as"`
	}
	if err := json.Unmarshal([]byte(text), &items); err != nil {
		r.invalid(key, "tem de ser uma lista JSON de {key, value, enabled, send_as}")
		return nil
	}
	if len(items) > maxExtraParams {
		r.invalid(key, "tem itens demais")
		return nil
	}
	var out []OAuth2Param
	for _, it := range items {
		if it.Key == "" || (it.Enabled != nil && !*it.Enabled) {
			continue
		}
		dest := it.SendAs
		switch dest {
		case SendInBody, SendInURL, SendInHeader:
		case "":
			dest = defaultDest
		default:
			r.invalid(key, "traz um send_as desconhecido; use request_body, request_url ou request_header")
			return nil
		}
		out = append(out, OAuth2Param{Key: it.Key, Value: jsonText(it.Value), SendAs: dest})
	}
	return out
}

// jsonText converte o valor de um parâmetro avulso em texto: o que não for
// string vai na forma do JSON.
func jsonText(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

// legacy lê audience e resource, que em exportações antigas aparecem ora como
// texto, ora como um objeto `{<id>: <valor>}`.
func (r *reader) legacy(key string) []string {
	v := r.text(key)
	if v == "" {
		return nil
	}
	if !strings.HasPrefix(v, "{") {
		return []string{v}
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(v), &obj); err != nil {
		return []string{v}
	}
	var out []string
	for _, id := range slices.Sorted(maps.Keys(obj)) {
		if text := jsonText(obj[id]); text != "" {
			out = append(out, text)
		}
	}
	return out
}

// Interactive diz se o fluxo depende de uma pessoa num navegador. Os outros
// dois (client_credentials e password_credentials) o TokenManager resolve
// sozinho.
func (c OAuth2Config) Interactive() bool {
	return c.GrantType != GrantClientCredentials && c.GrantType != GrantPassword
}

// wireGrant traduz o nome do Postman no grant_type do protocolo.
func (c OAuth2Config) wireGrant() string {
	switch c.GrantType {
	case GrantPassword:
		return "password"
	case GrantAuthorizationCodePKCE, "":
		return GrantAuthorizationCode
	}
	return c.GrantType
}

// CacheKey identifica o token desta configuração: é a chave com que ele é
// guardado. Duas configurações que pedem o mesmo token ao mesmo servidor dão a
// mesma chave, em qualquer execução — é um SHA-256 de campos em ordem fixa.
//
// Entram o fluxo, as URLs de autorização e de token, o cliente, o escopo (sem
// depender da ordem), o usuário do fluxo de senha, o rótulo e os parâmetros
// avulsos. NÃO entram o segredo do cliente nem a senha: a chave vai para a
// coluna de uma tabela e pode acabar num log, e o hash de uma senha fraca é um
// convite a adivinhá-la. Trocar o segredo, portanto, não invalida o token
// guardado — ele continua sendo do mesmo cliente.
func (c OAuth2Config) CacheKey() string {
	h := sha256.New()
	field := func(label, value string) { fmt.Fprintf(h, "%s=%d:%s\n", label, len(value), value) }
	field("v", "1")
	field("grant", c.wireGrant())
	field("authUrl", c.AuthURL)
	field("tokenUrl", c.TokenURL)
	field("clientId", c.ClientID)
	scopes := strings.Fields(c.Scope)
	slices.Sort(scopes)
	field("scope", strings.Join(scopes, " "))
	if c.GrantType == GrantPassword {
		field("username", c.Username)
	}
	field("tokenName", c.TokenName)
	for _, list := range [][]OAuth2Param{c.AuthParams, c.TokenParams} {
		field("params", strconv.Itoa(len(list)))
		for _, p := range list {
			field("k", p.Key)
			field("v", p.Value)
			field("as", p.SendAs)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// NewState gera o state de uma autorização: 128 bits aleatórios. Ele é a
// única proteção da rota de retorno, que por natureza não exige o token da
// API — sem ele, qualquer página aberta no navegador injetaria um code. Quem
// conduz o fluxo o usa uma vez só, com validade, e o compara em tempo
// constante.
func NewState() string {
	var b [16]byte
	rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}

// newVerifier gera um code_verifier de 43 caracteres (32 bytes aleatórios em
// base64url), o tamanho recomendado pela RFC 7636 §4.1.
func newVerifier() string {
	var b [32]byte
	rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}

// validVerifier confere a gramática da RFC 7636 §4.1.
func validVerifier(v string) bool {
	if len(v) < 43 || len(v) > 128 {
		return false
	}
	return strings.Trim(v, alphanumeric+"-._~") == ""
}

// pkceChallenge deriva o code_challenge. S256 é BASE64URL(SHA256(verifier));
// plain é o próprio verifier — e por isso só vale por escolha explícita.
func pkceChallenge(verifier, method string) (string, bool) {
	switch method {
	case "S256", "":
		s := sha256.Sum256([]byte(verifier))
		return base64.RawURLEncoding.EncodeToString(s[:]), true
	case "plain":
		return verifier, true
	}
	return "", false
}

// AuthCodeURL monta a URL que o navegador do usuário abre para autorizar
// (RFC 6749 §4.1.1), com PKCE (RFC 7636). Devolve também o code_verifier que
// corresponde ao desafio posto na URL: quem conduz o fluxo o guarda junto do
// state e o entrega a TokenManager.Exchange.
//
// state é obrigatório; use NewState. redirectURI é o endereço em que o Resqui
// espera o retorno; vazio usa o da configuração. O mesmo valor tem de ir para
// Exchange — o servidor compara os dois.
//
// A query que authUrl já trouxer é preservada. No fluxo implícito a URL pede
// response_type=token e não há verifier: o token volta no fragmento, e
// ParseRedirect sabe lê-lo de uma URL colada.
func (c OAuth2Config) AuthCodeURL(state, redirectURI string) (string, Secret, error) {
	r := &reader{kind: KindOAuth2}
	if c.AuthURL == "" {
		r.missing("authUrl")
	}
	if c.ClientID == "" {
		r.missing("clientId")
	}
	if c.GrantType == GrantClientCredentials || c.GrantType == GrantPassword {
		r.invalid("grant_type", "é de um fluxo sem navegador: não há URL de autorização")
	}
	if err := r.err(); err != nil {
		return "", Secret{}, err
	}
	if state == "" {
		return "", Secret{}, i18n.Errorf("montar URL de autorização: state vazio")
	}
	u, err := url.Parse(c.AuthURL)
	if err != nil {
		return "", Secret{}, &ConfigError{Kind: KindOAuth2, Fields: []FieldError{invalidField("authUrl", i18n.New("não é uma URL http ou https"))}}
	}
	if redirectURI == "" {
		redirectURI = c.RedirectURI
	}

	ours := []pair{{"response_type", "code"}, {"client_id", c.ClientID}}
	if redirectURI != "" {
		ours = append(ours, pair{"redirect_uri", redirectURI})
	}
	if c.Scope != "" {
		ours = append(ours, pair{"scope", c.Scope})
	}
	ours = append(ours, pair{"state", state})

	var verifier Secret
	if c.GrantType == GrantImplicit {
		ours[0].value = "token"
	} else {
		// PKCE sempre, também no authorization_code simples: a RFC 9700 o
		// recomenda para todo cliente, e um servidor que não o conhece ignora
		// os dois parâmetros (RFC 6749 §3.1).
		verifier = c.CodeVerifier
		if verifier.IsZero() {
			verifier = NewSecret(newVerifier())
		}
		challenge, ok := pkceChallenge(verifier.Reveal(), c.ChallengeMethod)
		if !ok {
			return "", Secret{}, &ConfigError{Kind: KindOAuth2, Fields: []FieldError{invalidField("challengeAlgorithm", i18n.Errorf("não reconhecido; use um de: %s", "S256, plain"))}}
		}
		method := c.ChallengeMethod
		if method == "" {
			method = "S256"
		}
		ours = append(ours, pair{"code_challenge", challenge}, pair{"code_challenge_method", method})
	}
	for _, p := range c.AuthParams {
		ours = append(ours, pair{p.Key, p.Value})
	}

	// O que authUrl já trazia fica; só sai o que vamos escrever de novo.
	names := make([]string, len(ours))
	parts := make([]string, len(ours))
	for i, p := range ours {
		names[i] = p.name
		parts[i] = percentEncode(p.name) + "=" + percentEncode(p.value)
	}
	u.RawQuery = joinPairs(removePairs(u.RawQuery, names...), strings.Join(parts, "&"))
	return u.String(), verifier, nil
}
