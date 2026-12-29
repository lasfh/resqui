package httpclient

import (
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/lasfh/resqui/internal/adapter/outbound/auth"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// A autenticação mora em internal/adapter/outbound/auth; aqui fica só a
// tradução do modelo para ela e o encaixe na montagem e no envio.
//
// Assina no transporte, e não na montagem, para que o esquema veja a
// requisição pronta, reassine redirecionamentos para a mesma origem (sem
// vazar credenciais fora de Authorization para outra origem) e trate os
// desafios intermediários de Digest e NTLM.

// legacyAuthKeysByType diz quais dos seis parâmetros que moram nos campos
// planos do Auth (token, username, password, key, value, in) pertencem a cada
// tipo. Trocar o tipo de uma requisição não apaga o que estava preenchido, e
// ParamKeys não olha o tipo: sem este filtro, o token que sobrou de quando a
// requisição era bearer iria como `token` de um OAuth 1.
var legacyAuthKeysByType = map[string][]string{
	collection.AuthBearer: {"token"},
	collection.AuthBasic:  {"username", "password"},
	collection.AuthAPIKey: {"key", "value", "in"},
	collection.AuthDigest: {"username", "password"},
	collection.AuthNTLM:   {"username", "password"},
	collection.AuthOAuth1: {"token"},
	collection.AuthOAuth2: {"username", "password"},
}

// legacyAuthKeys são os seis nomes que atendem pelos campos planos. Uma cópia
// deles perdida em Params não vale — é a regra de collection.Auth.Param.
var legacyAuthKeys = []string{"in", "key", "password", "token", "username", "value"}

// authParams traduz a autenticação (já com as variáveis resolvidas) nos
// parâmetros que internal/adapter/outbound/auth lê, com os nomes de atributo do Postman.
//
// Os de Params vão todos, inclusive os vazios: em headerPrefix a chave
// presente e vazia quer dizer "sem prefixo", e a ausente quer dizer Bearer.
// Dos seis antigos, só os do tipo em vigor.
func authParams(a collection.Auth) auth.Params {
	p := make(auth.Params, len(a.Params)+3)
	for k, v := range a.Params {
		if k != "" && !slices.Contains(legacyAuthKeys, k) {
			p[k] = v
		}
	}
	for _, k := range legacyAuthKeysByType[a.Type] {
		if v := a.Param(k); v != "" {
			p[k] = v
		}
	}
	return p
}

// effectiveAuthType devolve o tipo que vai para internal/adapter/outbound/auth. Herança que chegou
// até aqui sem ser resolvida (a coleção não tem autenticação) é não
// autenticar.
//
// A api key de query também vira none: ela já foi posta na URL por
// resolveSpecURL, no lugar do parâmetro de mesmo nome que a pessoa tiver
// escrito, e não no fim, que é onde internal/adapter/outbound/auth a poria. A posição faz parte
// do que o Resqui sempre mandou (TestRunQueryAPIKeyEncoded), e a
// credencial na URL não segue um redirecionamento: a URL do salto seguinte é
// a que o servidor escreveu.
func effectiveAuthType(a collection.Auth) string {
	switch {
	case a.Type == "" || a.Type == collection.AuthInherit:
		return collection.AuthNone
	case isQueryAPIKey(a):
		return collection.AuthNone
	}
	return a.Type
}

// isQueryAPIKey diz se a autenticação é uma api key que vai na query. É a
// mesma regra de internal/adapter/outbound/auth (`in` sem diferenciar caixa), e as duas pontas
// que a consultam — effectiveAuthType, que tira o esquema, e resolveSpecURL, que
// põe a chave na URL — têm de concordar: se uma dissesse sim e a outra não, a
// credencial sumiria sem erro nenhum.
func isQueryAPIKey(a collection.Auth) bool {
	return a.Type == collection.AuthAPIKey && strings.EqualFold(strings.TrimSpace(a.In), "query")
}

// newAuthSigner monta o esquema de autenticação da execução. O erro é o
// *auth.ConfigError do pacote, que cita os campos e nunca os valores: ele
// chega à tela como o erro da execução, e é por ele que a pessoa sabe qual
// campo corrigir.
func newAuthSigner(a collection.Auth, o auth.Options) (*auth.Signer, error) {
	authType := effectiveAuthType(a)
	if authType == collection.AuthNone {
		return auth.New(auth.KindNone, nil, o)
	}
	return auth.New(authType, authParams(a), o)
}

// warnNeedsChallenge é o que o retrato diz quando o esquema não consegue assinar
// sem conversar com o servidor. O retrato segue sem a credencial em vez de
// falhar: exportar para cURL uma requisição Digest ainda é útil, e o curl tem
// --digest e --ntlm para fazer a conversa do lado de lá.
const warnNeedsChallenge = "a autenticação %s depende do desafio do servidor: o retrato vai sem a credencial, que só existe no envio"

// applyAuth assina req para o retrato (Preview e Resolve) e leva para a
// lista ordenada de headers o que a assinatura mudou: um header que já estava
// na lista troca de valor no lugar — é assim que a autenticação sempre
// sobrescreveu um Authorization escrito à mão —, e um header novo entra na
// posição pos, depois dos cookies e antes do User-Agent, onde a autenticação
// sempre entrou. Os novos vão em ordem alfabética, já que o http.Header não
// guarda ordem e o retrato precisa sair igual a cada montagem.
//
// Devolve os avisos do retrato; o erro é o da assinatura.
func applyAuth(s *auth.Signer, req *http.Request, lines *headerList, pos int) ([]string, error) {
	before, hostBefore := req.Header.Clone(), req.Host
	if err := s.Sign(req); err != nil {
		if errors.Is(err, auth.ErrNeedsChallenge) {
			// O aviso sai no idioma de quem pediu o retrato, que viaja no
			// contexto da requisição montada.
			return []string{i18n.Tc(req.Context(), warnNeedsChallenge, s.Kind())}, nil
		}
		return nil, err
	}

	names := make([]string, 0, len(before)+len(req.Header))
	for name := range before {
		names = append(names, name)
	}
	for name := range req.Header {
		if _, ok := before[name]; !ok {
			names = append(names, name)
		}
	}
	slices.Sort(names)

	// replaced são os nomes que já estavam na lista e mudaram de valor (nil
	// quando a assinatura os tirou); added, os que a assinatura criou.
	replaced := map[string][]string{}
	var added headerList
	for _, name := range names {
		values := req.Header[name]
		if slices.Equal(before[name], values) {
			continue
		}
		if _, exists := lines.get(name); exists {
			replaced[strings.ToLower(name)] = values
			continue
		}
		for _, v := range values {
			added = append(added, Header{Name: name, Value: v})
		}
	}
	if req.Host != hostBefore {
		// A AWS tira a porta padrão do Host para assinar o mesmo valor que
		// vai na rede; o retrato tem de mostrar esse valor.
		if _, exists := lines.get("Host"); exists {
			replaced["host"] = []string{req.Host}
		} else {
			added = append(added, Header{Name: "Host", Value: req.Host})
		}
	}

	// Uma passada só: os novos entram em pos, e cada nome trocado volta no
	// lugar da primeira linha que tinha — o Authorization escrito à mão
	// continua onde a pessoa o pôs, agora com o valor do esquema.
	out := make(headerList, 0, len(*lines)+len(added))
	done := map[string]bool{}
	for i, h := range *lines {
		if i == pos {
			out = append(out, added...)
		}
		key := strings.ToLower(h.Name)
		values, isReplaced := replaced[key]
		if !isReplaced {
			out = append(out, h)
			continue
		}
		if !done[key] {
			done[key] = true
			for _, v := range values {
				out = append(out, Header{Name: h.Name, Value: v})
			}
		}
	}
	if pos >= len(*lines) {
		out = append(out, added...)
	}
	*lines = out
	return nil, nil
}

// signedBody devolve o corpo que a assinatura deixou em req, quando ela o
// trocou — o OAuth 1 com os parâmetros no corpo de um formulário acrescenta
// os oauth_* a ele. O tamanho é o que denuncia a troca: os esquemas só
// acrescentam, e o mesmo tamanho é o mesmo corpo.
func signedBody(req *http.Request, original []byte) ([]byte, bool) {
	if req.GetBody == nil || req.ContentLength == int64(len(original)) {
		return nil, false
	}
	rc, err := req.GetBody()
	if err != nil {
		return nil, false
	}
	defer rc.Close()
	// O corpo é o que o próprio runner montou mais o que o esquema somou; o
	// teto é só o de qualquer corpo, contra um GetBody que não acabe.
	b, err := io.ReadAll(io.LimitReader(rc, maxBodyBytes+1))
	if err != nil {
		return nil, false
	}
	return b, true
}

// outgoingRequest é o retrato de uma requisição no momento em que sai para a rede, já
// assinada. Tirado na hora porque a requisição segue com o transporte, e lê-la
// depois seria ler o que outro dono pode estar mexendo.
type outgoingRequest struct {
	method, url, host string
	header            http.Header
	contentLength     int64
	getBody           func() (io.ReadCloser, error)
	urlHost           string
}

// requestTracker acompanha uma execução por dentro do http.Client: conta os saltos de
// redirecionamento e guarda o retrato da última ida do primeiro salto. É a
// última, e não a primeira, porque no Digest e no NTLM a requisição sai mais
// de uma vez, e a que leva a credencial é a final. É do primeiro salto porque
// o retrato da tela é o da requisição que a pessoa montou; os saltos seguintes
// vão para onde o servidor mandou.
type requestTracker struct {
	base http.RoundTripper

	mu   sync.Mutex
	hops int
	last *outgoingRequest
}

// RoundTrip conta o salto e passa adiante. O http.Client chama o transporte
// uma vez por salto, sempre em sequência, então o contador diz em qual salto
// estão as idas que o esquema avisar por onRequest.
func (t *requestTracker) RoundTrip(req *http.Request) (*http.Response, error) {
	t.mu.Lock()
	t.hops++
	t.mu.Unlock()
	return t.base.RoundTrip(req)
}

// onRequest é o WrapOptions.OnRequest: recebe cada ida já assinada.
func (t *requestTracker) onRequest(req *http.Request) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.hops > 1 {
		return
	}
	t.last = &outgoingRequest{
		method: req.Method, url: req.URL.String(), host: req.Host, urlHost: req.URL.Host,
		header: req.Header.Clone(), contentLength: req.ContentLength, getBody: req.GetBody,
	}
}

// snapshot devolve a última ida do primeiro salto, ou nil se nada saiu.
func (t *requestTracker) snapshot() *outgoingRequest {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.last
}

// toExecuted converte a ida no retrato da tela. aeWritten diz se a pessoa
// escreveu um Accept-Encoding: o padrão é do transporte, como o
// Content-Length, e fica fora do retrato — é o que deixa o Preview igual ao
// Run. O Host aparece quando foi escrito à mão, como sempre, ou quando o
// esquema o mudou (a AWS tira a porta padrão para assinar o que vai na rede).
// l é o idioma do resumo de um corpo binário, que a tela mostra no lugar dele.
func (o *outgoingRequest) toExecuted(body payload, aeWritten, hostWritten bool, l i18n.Locale) execution.ExecutedRequest {
	h := o.header
	if !aeWritten {
		h.Del("Accept-Encoding")
	}
	if o.host != "" && (hostWritten || o.host != o.urlHost) {
		h["Host"] = []string{o.host}
	}
	out := execution.ExecutedRequest{Method: o.method, URL: o.url, Headers: h, Body: body.preview(l)}
	if b, ok := signedBody(&http.Request{GetBody: o.getBody, ContentLength: o.contentLength}, body.bytes); ok {
		out.Body = payload{bytes: b, binary: body.binary}.preview(l)
	}
	return out
}
