package auth

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// minParams tem, para cada tipo, o menor conjunto de parâmetros com que
// New aceita criar o esquema.
func minParams(t *testing.T) map[string]Params {
	t.Helper()
	k := testKeys(t)
	return map[string]Params{
		KindNone:     {},
		KindBearer:   {"token": "tok"},
		KindBasic:    {"username": "u", "password": "p"},
		KindAPIKey:   {"key": "X-Api-Key", "value": "v"},
		KindDigest:   {"username": "u", "password": "p"},
		KindOAuth1:   {"consumerKey": "ck"},
		KindOAuth2:   {"accessToken": "tok"},
		KindAWSv4:    {"accessKey": "AKID", "secretKey": "s"},
		KindHawk:     {"authId": "id", "authKey": "k"},
		KindNTLM:     {"username": "u", "password": "p"},
		KindJWT:      {"algorithm": "HS256", "secret": "s"},
		KindEdgeGrid: {"clientToken": "c", "accessToken": "a", "clientSecret": "s"},
		KindASAP:     {"kid": "a/b", "iss": "a", "aud": "b", "privateKey": pkcs8(t, k.rsa)},
	}
}

func TestNewCoversAllKinds(t *testing.T) {
	mins := minParams(t)
	if got := Kinds(); len(got) != len(mins) || !slices.IsSorted(got) {
		t.Fatalf("Kinds() = %v", got)
	}
	for _, kind := range Kinds() {
		p, ok := mins[kind]
		if !ok {
			t.Fatalf("tipo %s sem caso de teste", kind)
		}
		// O nome do tipo é tolerante com caixa e espaços.
		s, err := New(" "+strings.ToUpper(kind)+" ", p, Options{})
		if err != nil {
			t.Errorf("%s: %v", kind, err)
			continue
		}
		if s.Kind() != kind {
			t.Errorf("Kind() = %q, quer %q", s.Kind(), kind)
		}
		// Sign e Wrap existem para todos: quem consome declara as interfaces
		// de que precisa, e o Signer cabe nelas.
		var _ interface{ Sign(*http.Request) error } = s
		var _ interface {
			Wrap(http.RoundTripper, WrapOptions) http.RoundTripper
		} = s
		if s.Wrap(nil, WrapOptions{}) == nil {
			t.Errorf("%s: Wrap devolveu nil", kind)
		}
		if got := fmt.Sprintf("%v|%s", s, s); got != "auth.Signer("+kind+")|auth.Signer("+kind+")" {
			t.Errorf("%s impresso como %q", kind, got)
		}
	}

	// "noauth" é o nome do Postman para "none".
	if s, err := New("noauth", nil, Options{}); err != nil || s.Kind() != KindNone {
		t.Errorf("noauth: %v", err)
	}
	// Herança não é esquema: quem chama resolve antes. E o que não se conhece
	// é erro, não requisição sem credencial.
	for _, kind := range []string{"inherit", "", "kerberos"} {
		if s, err := New(kind, Params{"token": "t"}, Options{}); err == nil || s != nil {
			t.Errorf("New(%q) deveria falhar", kind)
		}
	}
}

// TestNoAuth: "none" não assina nada, mas o transporte dele ainda entrega
// OnRequest para que o httpclient.Runner registre o que foi enviado.
func TestNoAuth(t *testing.T) {
	var received http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { received = r.Header.Clone() }))
	defer srv.Close()
	calls := 0
	cli := &http.Client{Transport: newScheme(t, KindNone, nil, Options{}).Wrap(testTransport(t), WrapOptions{
		OnRequest: func(*http.Request) { calls++ },
	})}
	req, _ := http.NewRequest("GET", srv.URL, nil)
	req.Header.Set("Authorization", "Bearer escrito-a-mao")
	resp, err := cli.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if calls != 1 || received.Get("Authorization") != "Bearer escrito-a-mao" {
		t.Errorf("OnRequest %d vez(es); Authorization %q", calls, received.Get("Authorization"))
	}
}

func TestBasicRFC7617(t *testing.T) {
	for _, c := range []struct{ user, pass, want string }{
		{"Aladdin", "open sesame", "Basic QWxhZGRpbjpvcGVuIHNlc2FtZQ=="}, // RFC 7617 §2
		{"test", "123£", "Basic dGVzdDoxMjPCow=="},                       // RFC 7617 §2.1 (UTF-8)
		{"", "só a senha", "Basic OnPDsyBhIHNlbmhh"},
		{" com espaço ", "", "Basic IGNvbSBlc3Bhw6dvIDo="},
	} {
		req, _ := http.NewRequest("GET", "http://example.com/", nil)
		req.Header.Set("Authorization", "Bearer escrito-a-mao")
		if err := newScheme(t, KindBasic, Params{"username": c.user, "password": c.pass}, Options{}).Sign(req); err != nil {
			t.Fatal(err)
		}
		if got := req.Header.Get("Authorization"); got != c.want {
			t.Errorf("Basic(%q) = %s, quer %s", c.user, got, c.want)
		}
	}
	// Sem usuário e sem senha não há credencial: nada muda. (O Postman
	// mandaria `Basic Og==`.)
	req, _ := http.NewRequest("GET", "http://example.com/", nil)
	req.Header.Set("Authorization", "Bearer escrito-a-mao")
	newScheme(t, KindBasic, Params{}, Options{}).Sign(req)
	if got := req.Header.Get("Authorization"); got != "Bearer escrito-a-mao" {
		t.Errorf("Basic vazio mexeu no header: %q", got)
	}
}

func TestBearerAndAPIKey(t *testing.T) {
	newReq := func() *http.Request {
		req, _ := http.NewRequest("GET", "https://api.example.com/r?b=2&api_key=velha&a=1+1", nil)
		req.Header.Set("Authorization", "Basic escrito-a-mao")
		return req
	}

	req := newReq()
	newScheme(t, KindBearer, Params{"token": "tok en"}, Options{}).Sign(req)
	if got := req.Header.Get("Authorization"); got != "Bearer tok en" {
		t.Errorf("bearer = %q", got)
	}
	// Sem token, o que o usuário escreveu à mão fica.
	req = newReq()
	newScheme(t, KindBearer, Params{}, Options{}).Sign(req)
	if got := req.Header.Get("Authorization"); got != "Basic escrito-a-mao" {
		t.Errorf("bearer vazio = %q", got)
	}

	// API key no header (o padrão, e o que vale para qualquer `in` que não
	// seja "query").
	for _, in := range []string{"", "header", "cookie"} {
		req = newReq()
		newScheme(t, KindAPIKey, Params{"key": "X-Api-Key", "value": "abc", "in": in}, Options{}).Sign(req)
		if req.Header.Get("X-Api-Key") != "abc" || req.URL.RawQuery != "b=2&api_key=velha&a=1+1" {
			t.Errorf("in=%q: header %q, query %q", in, req.Header.Get("X-Api-Key"), req.URL.RawQuery)
		}
	}
	// Na query: o parâmetro de mesmo nome sai, o novo entra no fim, e o resto
	// fica byte a byte — sem reordenar nem trocar "+" por "%20".
	req = newReq()
	newScheme(t, KindAPIKey, Params{"key": "api_key", "value": "a b&c=d/é", "in": "QUERY"}, Options{}).Sign(req)
	if got, want := req.URL.RawQuery, "b=2&a=1+1&api_key=a%20b%26c%3Dd%2F%C3%A9"; got != want {
		t.Errorf("query = %q, quer %q", got, want)
	}
	if req.Header.Get("X-Api-Key") != "" || req.Header.Get("Authorization") != "Basic escrito-a-mao" {
		t.Error("API key na query não mexe em header")
	}
	// Sem nome não há onde pôr o valor: nada acontece, como sempre foi.
	req = newReq()
	if err := newScheme(t, KindAPIKey, Params{"value": "abc"}, Options{}).Sign(req); err != nil || len(req.Header) != 1 || req.URL.RawQuery != "b=2&api_key=velha&a=1+1" {
		t.Errorf("API key sem nome: %v, headers %v", err, req.Header)
	}

	for name, tc := range map[string]struct {
		kind  string
		p     Params
		field string
	}{
		"token colado com Enter":         {KindBearer, Params{"token": "tok\n"}, "token"},
		"nome de header com espaço":      {KindAPIKey, Params{"key": "X Api Key", "value": "v"}, "key"},
		"nome de header com dois-pontos": {KindAPIKey, Params{"key": "X-Api-Key:", "value": "v"}, "key"},
		"valor de header com quebra":     {KindAPIKey, Params{"key": "X-Api-Key", "value": "a\r\nb"}, "value"},
	} {
		_, err := New(tc.kind, tc.p, Options{})
		var ce *ConfigError
		if !errors.As(err, &ce) || len(ce.Fields) != 1 || ce.Fields[0].Field != tc.field {
			t.Errorf("%s: erro = %v", name, err)
		}
	}
	// Na query o nome e o valor são codificados: não há o que recusar.
	if _, err := New(KindAPIKey, Params{"key": "minha chave", "value": "a\nb", "in": "query"}, Options{}); err != nil {
		t.Errorf("API key na query com espaço e quebra: %v", err)
	}
}

// TestConfigError: New confere tudo antes de devolver, e o erro diz cada
// campo — nunca o valor.
func TestConfigError(t *testing.T) {
	_, err := New(KindAWSv4, Params{"region": "us-east-1", "addAuthDataToQuery": "VALOR-INVALIDO"}, Options{})
	var ce *ConfigError
	if !errors.As(err, &ce) || ce.Kind != KindAWSv4 || len(ce.Fields) != 3 {
		t.Fatalf("erro = %v", err)
	}
	want := "configurar autenticação awsv4: campo accessKey obrigatório; campo secretKey obrigatório; campo addAuthDataToQuery não é true nem false"
	if err.Error() != want {
		t.Errorf("mensagem = %q\n      quer %q", err.Error(), want)
	}
	// Com um valor inválido no meio, o erro já não é só de campo faltando.
	if errors.Is(err, ErrIncomplete) {
		t.Error("ErrIncomplete só vale quando TODOS os problemas são de campo vazio")
	}
	_, err = New(KindAWSv4, Params{}, Options{})
	if !errors.Is(err, ErrIncomplete) || !errors.As(err, &ce) || !ce.Fields[0].Missing {
		t.Errorf("só campos faltando: %v", err)
	}
	if errors.Is(&ConfigError{Kind: "x"}, ErrIncomplete) || errors.Is(err, ErrNeedsChallenge) {
		t.Error("Is tem de ser específico")
	}

	// Para cada tipo, tirar os parâmetros obrigatórios dá ErrIncomplete — e a
	// requisição não é enviada sem assinatura em silêncio.
	for _, kind := range []string{KindDigest, KindOAuth1, KindAWSv4, KindHawk, KindNTLM, KindJWT, KindEdgeGrid, KindASAP} {
		if _, err := New(kind, Params{}, Options{}); !errors.Is(err, ErrIncomplete) {
			t.Errorf("%s sem parâmetros: %v", kind, err)
		}
	}
	// Já os que só anexam um valor não têm o que exigir.
	for _, kind := range []string{KindNone, KindBearer, KindBasic, KindAPIKey, KindOAuth2} {
		if _, err := New(kind, nil, Options{}); err != nil {
			t.Errorf("%s sem parâmetros: %v", kind, err)
		}
	}

	// Números e listas inválidos citam o campo.
	for name, tc := range map[string]struct {
		kind  string
		p     Params
		field string
	}{
		"hawk: timestamp":           {KindHawk, Params{"authId": "a", "authKey": "k", "timestamp": "ontem"}, "timestamp"},
		"hawk: algoritmo":           {KindHawk, Params{"authId": "a", "authKey": "k", "algorithm": "md5"}, "algorithm"},
		"hawk: ext com quebra":      {KindHawk, Params{"authId": "a", "authKey": "k", "extraData": "a\nb"}, "extraData"},
		"edgegrid: maxBodySize":     {KindEdgeGrid, Params{"clientToken": "c", "accessToken": "a", "clientSecret": "s", "maxBodySize": "muito"}, "maxBodySize"},
		"edgegrid: headersToSign":   {KindEdgeGrid, Params{"clientToken": "c", "accessToken": "a", "clientSecret": "s", "headersToSign": `["a",`}, "headersToSign"},
		"edgegrid: baseURL":         {KindEdgeGrid, Params{"clientToken": "c", "accessToken": "a", "clientSecret": "s", "baseURL": "http://"}, "baseURL"},
		"digest: algoritmo":         {KindDigest, Params{"username": "u", "algorithm": "SHA-1"}, "algorithm"},
		"digest: qop":               {KindDigest, Params{"username": "u", "qop": "auth-conf"}, "qop"},
		"digest: nonceCount":        {KindDigest, Params{"username": "u", "nonceCount": "xyz"}, "nonceCount"},
		"digest: nonceCount grande": {KindDigest, Params{"username": "u", "nonceCount": "123456789"}, "nonceCount"},
		"aws: região com quebra":    {KindAWSv4, Params{"accessKey": "a", "secretKey": "s", "region": "us\neast"}, "region"},
	} {
		_, err := New(tc.kind, tc.p, Options{})
		if !errors.As(err, &ce) || len(ce.Fields) != 1 || ce.Fields[0].Field != tc.field || ce.Fields[0].Missing {
			t.Errorf("%s: erro = %v", name, err)
		}
	}
}

func TestStringListAndRandom(t *testing.T) {
	for in, want := range map[string][]string{
		"": nil, "  ": nil, "a": {"a"}, " a , b,,c ": {"a", "b", "c"}, `["a"," b ",""]`: {"a", "b"}, "[]": {},
	} {
		got, ok := stringList(in)
		if !ok || !slices.Equal(got, want) {
			t.Errorf("stringList(%q) = %q, %v; quer %q", in, got, ok, want)
		}
	}
	if _, ok := stringList(`["a"`); ok {
		t.Error("lista JSON quebrada deveria falhar")
	}

	seen := map[string]bool{}
	for range 200 {
		s := randomText(11)
		if len(s) != 11 || strings.Trim(s, alphanumeric) != "" || seen[s] {
			t.Fatalf("randomText: %q", s)
		}
		seen[s] = true
	}
	if h := randomHex(16); len(h) != 32 || strings.Trim(h, "0123456789abcdef") != "" {
		t.Errorf("randomHex: %q", h)
	}
	if u := newUUID(); len(u) != 36 || u[14] != '4' {
		t.Errorf("newUUID: %q", u)
	}
}

func TestRemoveAndSetPairs(t *testing.T) {
	for _, c := range []struct{ raw, want string }{
		{"", ""},
		{"a=1", "a=1"},
		{"x=1", ""},
		{"a=1&x=2&b=3&x&%78=4&X=5", "a=1&b=3&X=5"}, // o nome é comparado decodificado, e é sensível à caixa
		{"a=1&&b=%zz&flag", "a=1&&b=%zz&flag"},     // o que não é o alvo fica byte a byte
	} {
		if got := removePairs(c.raw, "x"); got != c.want {
			t.Errorf("removePairs(%q) = %q, quer %q", c.raw, got, c.want)
		}
	}
	if got := setPair("a=1&k=velho", "k", "novo valor"); got != "a=1&k=novo%20valor" {
		t.Errorf("setPair = %q", got)
	}
	if got := setPair("", "k k", "v"); got != "k%20k=v" {
		t.Errorf("setPair em query vazia = %q", got)
	}
}
