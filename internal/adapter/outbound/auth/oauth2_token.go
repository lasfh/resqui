package auth

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// ErrInteractionRequired é o que TokenManager.Token devolve quando não há
// token válido guardado e só uma pessoa, num navegador, consegue obter outro:
// os fluxos authorization_code e implicit. Quem tem interface conduz a
// autorização; chamadores sem interface repassam o erro.
var ErrInteractionRequired = i18n.New("auth: é preciso autorizar pelo navegador para obter o token")

// Token é a resposta de sucesso de um servidor de autorização (RFC 6749 §5.1),
// mais o id_token do OpenID Connect.
type Token struct {
	// Os três são credenciais, por isso Secret: um %v num Token não pode
	// mostrá-los. RefreshToken e IDToken ficam vazios quando o servidor não os
	// manda.
	AccessToken  Secret
	RefreshToken Secret
	IDToken      Secret
	// TokenType é o que o servidor disse: quase sempre "Bearer".
	TokenType string
	// Scope é o escopo concedido, que pode ser menor que o pedido.
	Scope string
	// ExpiresAt zero quer dizer que o servidor não informou validade.
	ExpiresAt time.Time
	// ObtainedAt é quando o token chegou; serve à interface ("obtido há…").
	ObtainedAt time.Time
}

// Expired diz se o token já venceu, com uma folga para o relógio e para o
// tempo de viagem da requisição. Sem validade informada, nunca é dado como
// vencido: o servidor é quem dirá, com um 401.
func (t Token) Expired(now time.Time, leeway time.Duration) bool {
	return !t.ExpiresAt.IsZero() && !now.Before(t.ExpiresAt.Add(-leeway))
}

// OAuth2Error é a resposta de erro de um servidor de autorização
// (RFC 6749 §5.2). Nunca carrega o corpo cru da resposta, que pode ecoar o
// segredo do cliente ou trazer um token: só o status e os campos `error`,
// `error_description` e `error_uri`, cortados e sem caracteres de controle.
type OAuth2Error struct {
	Status      int    // status HTTP; zero quando o erro veio numa URL de retorno
	Code        string // invalid_grant, invalid_client...
	Description string // error_description, já cortado
	URI         string // error_uri, já cortado

	// descErr é a Description escrita pelo próprio Resqui (resposta
	// ilegível, sem access_token), como erro do i18n para sair traduzida. A
	// que vem do servidor é texto de fora, e fica como veio em toda língua.
	descErr error
}

// localRefusal é o OAuth2Error cuja descrição é do Resqui, e não do servidor.
func localRefusal(status int, desc error) *OAuth2Error {
	return &OAuth2Error{Status: status, Description: desc.Error(), descErr: desc}
}

// Error monta a mensagem só com o que o servidor declarou como erro — status,
// código e descrição —, já limpos na leitura, para poder ir a log como está.
func (e *OAuth2Error) Error() string { return e.message().Error() }

// Unwrap devolve a mesma mensagem de Error, montada pelo i18n: é por ela que
// i18n.Localize traduz um OAuth2Error, que é um tipo daqui. Não há causa por
// trás, então errors.Is e errors.As não acham nada de novo nela.
func (e *OAuth2Error) Unwrap() error { return e.message() }

// message escolhe a frase inteira pelo que o servidor informou: uma frase
// por combinação, para cada língua pôr status, código e descrição onde a
// gramática dela pede.
func (e *OAuth2Error) message() error {
	var desc any = e.Description
	if e.descErr != nil && e.descErr.Error() == e.Description {
		desc = e.descErr
	}
	if e.Description == "" {
		switch {
		case e.Status != 0 && e.Code != "":
			return i18n.Errorf("servidor de autorização recusou o pedido (HTTP %d, %s)", e.Status, e.Code)
		case e.Status != 0:
			return i18n.Errorf("servidor de autorização recusou o pedido (HTTP %d)", e.Status)
		case e.Code != "":
			return i18n.Errorf("servidor de autorização recusou o pedido (%s)", e.Code)
		}
		return i18n.New("servidor de autorização recusou o pedido")
	}
	switch {
	case e.Status != 0 && e.Code != "":
		return i18n.Errorf("servidor de autorização recusou o pedido (HTTP %d, %s): %v", e.Status, e.Code, desc)
	case e.Status != 0:
		return i18n.Errorf("servidor de autorização recusou o pedido (HTTP %d): %v", e.Status, desc)
	case e.Code != "":
		return i18n.Errorf("servidor de autorização recusou o pedido (%s): %v", e.Code, desc)
	}
	return i18n.Errorf("servidor de autorização recusou o pedido: %v", desc)
}

// serverText prepara um campo de erro vindo de fora para entrar numa
// mensagem: sem caracteres de controle e com tamanho limitado.
func serverText(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, strings.TrimSpace(s))
	if runes := []rune(s); len(runes) > max {
		s = string(runes[:max]) + "…"
	}
	return s
}

// maxTokenResponse limita o que se lê do servidor de autorização. Uma
// resposta de token tem poucos kilobytes; o resto seria abuso.
const maxTokenResponse = 1 << 20

// tokenRequest monta o POST ao endpoint de token (RFC 6749 §4.1.3, §4.3.2,
// §4.4.2 e §6). grant traz grant_type e os parâmetros próprios do fluxo;
// extras são os parâmetros avulsos daquele pedido.
func (c OAuth2Config) tokenRequest(ctx context.Context, target string, grant url.Values, extras []OAuth2Param) (*http.Request, error) {
	u, err := url.Parse(target)
	if err != nil || u.Host == "" {
		return nil, &ConfigError{Kind: KindOAuth2, Fields: []FieldError{invalidField("accessTokenUrl", i18n.New("não é uma URL http ou https"))}}
	}
	form := url.Values{}
	for k, vs := range grant {
		form[k] = vs
	}
	headers := http.Header{}
	q := u.Query()
	modifiedURL := false
	for _, p := range extras {
		switch p.SendAs {
		case SendInURL:
			q.Add(p.Key, p.Value)
			modifiedURL = true
		case SendInHeader:
			headers.Add(p.Key, p.Value)
		default:
			form.Add(p.Key, p.Value)
		}
	}
	if modifiedURL {
		u.RawQuery = q.Encode()
	}
	useBasic := false
	switch {
	case c.ClientID == "":
		// Sem identificador não há cliente a autenticar.
	case c.ClientAuthInBody:
		form.Set("client_id", c.ClientID)
		if !c.ClientSecret.IsZero() {
			form.Set("client_secret", c.ClientSecret.Reveal())
		}
	case c.ClientSecret.IsZero():
		// Cliente público: não há o que pôr no Basic, e a RFC 6749 §4.1.3
		// manda o client_id ir no corpo.
		form.Set("client_id", c.ClientID)
	default:
		useBasic = true
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), strings.NewReader(form.Encode()))
	if err != nil {
		return nil, i18n.New("montar pedido de token: URL inválida")
	}
	for name, values := range headers {
		req.Header[name] = values
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if useBasic {
		// RFC 6749 §2.3.1: identificador e segredo passam por form-urlencode
		// ANTES do Basic. Só muda algo quando têm caracteres especiais.
		req.SetBasicAuth(url.QueryEscape(c.ClientID), url.QueryEscape(c.ClientSecret.Reveal()))
	}
	return req, nil
}

// seconds aceita expires_in como número ou como texto ("3600"), que é como
// alguns servidores o mandam apesar da RFC.
type seconds int64

// maxExpiresIn é o teto de expires_in. O valor vem do servidor: sem teto, um
// 1e30 (ou um "Infinity") estouraria a conversão para time.Duration, e o token
// nasceria vencido — ou com uma validade qualquer, conforme a arquitetura.
const maxExpiresIn = 100 * 365 * 24 * 60 * 60

// UnmarshalJSON lê o número ou o texto. Nunca falha: um expires_in ilegível,
// negativo ou absurdo não pode derrubar uma resposta que trouxe o token.
func (s *seconds) UnmarshalJSON(b []byte) error {
	text := strings.Trim(string(b), `"`)
	if text == "" || text == "null" {
		return nil
	}
	// n > 0 descarta também o NaN; o teto cuida do infinito.
	if n, err := strconv.ParseFloat(text, 64); err == nil && n > 0 {
		*s = seconds(min(n, maxExpiresIn))
	}
	// Um expires_in ilegível não derruba a resposta: o token fica sem
	// validade conhecida.
	return nil
}

// parseToken lê a resposta do endpoint de token. Aceita JSON (a regra)
// e form-urlencoded (o que o GitHub manda sem Accept: application/json).
func parseToken(status int, contentType string, body []byte, now time.Time) (Token, error) {
	var raw struct {
		AccessToken  string  `json:"access_token"`
		TokenType    string  `json:"token_type"`
		ExpiresIn    seconds `json:"expires_in"`
		RefreshToken string  `json:"refresh_token"`
		Scope        string  `json:"scope"`
		IDToken      string  `json:"id_token"`
		Error        string  `json:"error"`
		ErrorDesc    string  `json:"error_description"`
		ErrorURI     string  `json:"error_uri"`
	}
	unreadable := localRefusal(status, i18n.New("resposta ilegível do servidor de autorização"))
	mediaType, _, _ := mime.ParseMediaType(contentType)
	switch mediaType {
	case "application/x-www-form-urlencoded", "text/plain":
		v, err := url.ParseQuery(string(body))
		if err != nil {
			return Token{}, unreadable
		}
		raw.AccessToken, raw.TokenType = v.Get("access_token"), v.Get("token_type")
		raw.RefreshToken, raw.Scope, raw.IDToken = v.Get("refresh_token"), v.Get("scope"), v.Get("id_token")
		raw.Error, raw.ErrorDesc, raw.ErrorURI = v.Get("error"), v.Get("error_description"), v.Get("error_uri")
		raw.ExpiresIn.UnmarshalJSON([]byte(v.Get("expires_in")))
	default:
		if err := json.Unmarshal(body, &raw); err != nil {
			return Token{}, unreadable
		}
	}
	// Há servidor que devolve erro com 200: o campo error vale mais que o
	// status.
	if raw.Error != "" || status < 200 || status > 299 {
		return Token{}, &OAuth2Error{
			Status: status, Code: serverText(raw.Error, 100),
			Description: serverText(raw.ErrorDesc, 300), URI: serverText(raw.ErrorURI, 300),
		}
	}
	if raw.AccessToken == "" {
		return Token{}, localRefusal(status, i18n.New("a resposta não trouxe access_token"))
	}
	t := Token{
		AccessToken: NewSecret(raw.AccessToken), RefreshToken: NewSecret(raw.RefreshToken),
		IDToken: NewSecret(raw.IDToken), TokenType: raw.TokenType, Scope: raw.Scope, ObtainedAt: now,
	}
	if raw.ExpiresIn > 0 {
		t.ExpiresAt = now.Add(time.Duration(raw.ExpiresIn) * time.Second)
	}
	return t, nil
}

// requestToken envia o pedido de token e interpreta a resposta.
func requestToken(doer Doer, req *http.Request, now time.Time) (Token, error) {
	resp, err := doer.Do(req)
	if err != nil {
		// O erro do http.Client traz a URL inteira, query incluída — e a URL
		// de token pode levar parâmetro sensível. Só a causa segue adiante.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return Token{}, i18n.Errorf("pedir token ao servidor de autorização: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxTokenResponse))
	if err != nil {
		return Token{}, i18n.Errorf("ler resposta do servidor de autorização: %w", err)
	}
	return parseToken(resp.StatusCode, resp.Header.Get("Content-Type"), body, now)
}

// Redirect é o que um servidor de autorização devolveu na URL de retorno.
type Redirect struct {
	// Code é o código de autorização a trocar por token.
	Code string
	// State tem de ser conferido por quem conduz o fluxo, em tempo constante,
	// contra o que foi enviado.
	State string
	// Token só vem no fluxo implícito, em que o servidor entrega o token no
	// fragmento da URL em vez de um código.
	Token *Token
}

// StateMatches confere o state do retorno contra o que foi enviado, em tempo
// constante. Existe para que quem conduz o fluxo não precise lembrar das duas
// armadilhas: comparar com == (que vaza, pelo tempo, quantos bytes acertaram)
// e aceitar dois states vazios como iguais — sem state o retorno não tem
// proteção nenhuma.
func (r Redirect) StateMatches(sent string) bool {
	if sent == "" || r.State == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(r.State), []byte(sent)) == 1
}

// maxRedirectURL limita o que ParseRedirect aceita: a URL vem de fora.
const maxRedirectURL = 16 << 10

// ParseRedirect lê a URL para a qual o servidor de autorização mandou o
// navegador — a que chega na rota de retorno ou a que o usuário copiou da
// barra de endereços e colou. Entende a query (code e state) e o fragmento
// (o token do fluxo implícito). Um retorno de erro (RFC 6749 §4.1.2.1) vira
// *OAuth2Error, com o texto do servidor cortado: `error_description` é escrito
// por quem redirecionou, e não merece confiança.
//
// Conferir o state é de quem chama, com Redirect.StateMatches: este pacote não
// sabe qual foi enviado.
func ParseRedirect(rawURL string, now time.Time) (Redirect, error) {
	unreadable := i18n.New("ler URL de retorno: não é uma URL de retorno de autorização")
	if len(rawURL) > maxRedirectURL {
		return Redirect{}, unreadable
	}
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return Redirect{}, unreadable
	}
	q := u.Query()
	if frag, err := url.ParseQuery(u.EscapedFragment()); err == nil {
		for k, vs := range frag {
			if _, has := q[k]; !has {
				q[k] = vs
			}
		}
	}
	r := Redirect{Code: q.Get("code"), State: q.Get("state")}
	if e := q.Get("error"); e != "" {
		return r, &OAuth2Error{
			Code: serverText(e, 100), Description: serverText(q.Get("error_description"), 300),
			URI: serverText(q.Get("error_uri"), 300),
		}
	}
	if access := q.Get("access_token"); access != "" {
		t := Token{AccessToken: NewSecret(access), IDToken: NewSecret(q.Get("id_token")),
			TokenType: q.Get("token_type"), Scope: q.Get("scope"), ObtainedAt: now}
		var expiresIn seconds
		expiresIn.UnmarshalJSON([]byte(q.Get("expires_in")))
		if expiresIn > 0 {
			t.ExpiresAt = now.Add(time.Duration(expiresIn) * time.Second)
		}
		r.Token = &t
		return r, nil
	}
	if r.Code == "" {
		return r, i18n.New("ler URL de retorno: ela não trouxe code nem token")
	}
	return r, nil
}
