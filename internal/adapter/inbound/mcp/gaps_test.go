package mcp

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Testes de regressão da política de segredo do MCP.

// redactAuth não copia Username, Key nem In para tipos desconhecidos.
func TestGap1UnknownAuthShowsOnlyType(t *testing.T) {
	a := collection.Auth{Type: "tipo-do-futuro", Username: "conta-secreta", Key: "X-Chave", In: "header", Token: "t0k3n-qualquer"}
	a.SetParam("qualquerCoisa", "valor-qualquer")
	if got := shared.JSONOr(redactAuth(a), ""); got != `{"type":"tipo-do-futuro"}` {
		t.Errorf("tipo desconhecido devia sair só com o tipo, saiu %s", got)
	}

	// Um tipo conhecido que não usa usuário nem chave não os mostra, mesmo
	// preenchidos por engano.
	h := collection.Auth{Type: collection.AuthHawk, Username: "conta-secreta", Key: "X-Chave"}
	h.SetParam("authId", "id-publico")
	h.SetParam("authKey", "chave-hawk-literal")
	v := redactAuth(h)
	if v.Username != "" || v.Key != "" {
		t.Errorf("hawk não usa username nem key, e eles não deviam aparecer: %+v", v)
	}
	if v.Params["authId"] != "id-publico" {
		t.Errorf("o identificador do hawk devia aparecer: %+v", v)
	}
	if v.Secrets["authKey"] != redactedMark {
		t.Errorf("a chave do hawk devia constar como preenchida e oculta: %+v", v)
	}
}

// Para cada tipo conhecido: nenhum valor de parâmetro secreto sai, e nenhum
// nome da lista de visíveis é segredo para collection.AuthParamSecret.
func TestRedactAuthByTypeDoesNotLeakSecrets(t *testing.T) {
	const val = "valor-que-nao-pode-sair"
	for kind, secrets := range authSecretParams {
		for _, key := range authVisibleParams[kind] {
			if collection.AuthParamSecret(key) {
				t.Errorf("%s: %q está entre os visíveis, mas é segredo", kind, key)
			}
		}
		a := collection.Auth{Type: kind}
		for _, key := range secrets {
			a.SetParam(key, val)
		}
		// Os nomes de segredo de todos os tipos, para o que sobrou de um tipo
		// anterior também ficar de fora.
		for _, others := range authSecretParams {
			for _, key := range others {
				a.SetParam(key, val)
			}
		}
		a.SetParam("tokenSecret", val)
		a.SetParam("refresh_token", val)
		a.SetParam("id_token", val)
		if got := shared.JSONOr(redactAuth(a), ""); strings.Contains(got, val) {
			t.Errorf("%s vazou um segredo: %s", kind, got)
		}
		if got := authSecrets(a); !slices.Contains(got, val) {
			t.Errorf("%s: os segredos deviam ir para a ocultação por valor: %v", kind, got)
		}
	}
}

func TestRedactAuthShowsIdentifiers(t *testing.T) {
	a := collection.Auth{Type: collection.AuthOAuth2}
	a.SetParam("grant_type", "client_credentials")
	a.SetParam("accessTokenUrl", "https://login.exemplo.com/token?client_secret=literal")
	a.SetParam("clientId", "meu-app")
	a.SetParam("clientSecret", "{{segredo_do_app}}")
	a.SetParam("accessToken", "token-literal-obtido")
	v := redactAuth(a)
	if v.Params["grant_type"] != "client_credentials" || v.Params["clientId"] != "meu-app" {
		t.Errorf("os identificadores deviam aparecer: %+v", v.Params)
	}
	if strings.Contains(v.Params["accessTokenUrl"], "literal") {
		t.Errorf("a URL do provedor devia passar por redactURL: %q", v.Params["accessTokenUrl"])
	}
	if v.Secrets["clientSecret"] != "{{segredo_do_app}}" || v.Secrets["accessToken"] != redactedMark {
		t.Errorf("os segredos deviam vir como referência ou •••: %+v", v.Secrets)
	}
}

// toRequestView passa a URL salva por redactURL.
func TestGap2RequestPassesURLThroughRedactURL(t *testing.T) {
	v := toRequestView(i18n.PtBR, &collection.Request{URL: "https://x.exemplo.com/a?api_key=LITERAL-123&p={{pagina}}"}, 100, nil)
	if strings.Contains(v.URL, "LITERAL") || !strings.Contains(v.URL, "p={{pagina}}") {
		t.Errorf("a api key literal devia sumir e a referência ficar: %q", v.URL)
	}
}

// redactURL também mascara credenciais no caminho e no userinfo.
func TestGap3CredentialInPath(t *testing.T) {
	jwt := "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjMifQ.c2lnbmF0dXJh"
	cases := []struct {
		url, forbid, require string
	}{
		{"https://api.telegram.org/bot123456:AAEhBP0av18YbM2Kp9xZ/sendMessage", "AAEhBP0av18YbM2Kp9xZ", "/sendMessage"},
		{"https://api/token/abc123def456/info", "abc123def456", "/token/"},
		{"https://api/v1/" + jwt + "/x", jwt, "/v1/"},
		{"https://api/links/Zx9Kq2Lm7Np4Rt8Vw3Yb6Cd1Ef5Gh0JkLm/abrir", "Zx9Kq2Lm7Np4Rt8Vw3Yb6Cd1Ef5Gh0JkLm", "/abrir"},
		{"https://usuario:senha-literal@git.exemplo.com/repo.git", "senha-literal", "git.exemplo.com/repo.git"},
		{"https://ghp_TokenComoUsuario123@github.com/x", "ghp_TokenComoUsuario123", "github.com/x"},
		{"https://api/sessao;jsessionid=ABC123XYZ/x", "ABC123XYZ", "jsessionid="},
		{"https://app/retorno#access_token=valor-do-fragmento&state=1", "valor-do-fragmento", "state=1"},
	}
	for _, c := range cases {
		got := redactURL(c.url)
		if strings.Contains(got, c.forbid) || !strings.Contains(got, c.require) {
			t.Errorf("redactURL(%q) = %q", c.url, got)
		}
	}

	// O que é id, e não credencial, continua legível.
	for _, common := range []string{
		"https://api/pedidos/42/itens?pagina=2&ordem=desc",
		"https://api/pedidos/550e8400-e29b-41d4-a716-446655440000",
		"https://api/commits/9fceb02d0ae598e95dc970b74767f19372d61af8",
		"https://api/authors/42",
		"{{baseUrl}}/pedidos/{{id}}?token={{token}}",
		"https://api/blog/meu-artigo-sobre-apis-em-go-2026",
	} {
		if got := redactURL(common); got != common {
			t.Errorf("redactURL(%q) = %q, devia ficar igual", common, got)
		}
	}

	// A defesa principal do caminho é a ocultação por valor, que conhece o
	// token resolvido mesmo quando ele não tem cara de token.
	red := newRedactor()
	red.add("token-curto-mas-real")
	if got := cleanText("https://api/bottoken-curto-mas-real/enviar", red); strings.Contains(got, "token-curto-mas-real") {
		t.Errorf("o valor conhecido devia sumir do caminho: %q", got)
	}
}

// code, code_verifier, assertion, jwt, passwd, pwd, pin, otp e nonce são
// tratados como nomes sensíveis.
func TestGap4NewSensitiveNames(t *testing.T) {
	for _, n := range []string{"code", "Code", "code_verifier", "client_assertion", "assertion", "jwt",
		"passwd", "pwd", "pin", "otp", "nonce", "X-Hub-Signature", "hmac", "sig", "X-Bearer"} {
		if !sensitiveName(n) {
			t.Errorf("%q devia ser sensível", n)
		}
	}
	// code e pin só pelo nome inteiro.
	for _, n := range []string{"zipcode", "encoding", "pinned", "spin", "pagina", "Content-Type"} {
		if sensitiveName(n) {
			t.Errorf("%q não devia ser sensível", n)
		}
	}
	got := redactURL("https://app/retorno?code=codigo-de-autorizacao&state=xyz")
	if strings.Contains(got, "codigo-de-autorizacao") || !strings.Contains(got, "state=xyz") {
		t.Errorf("o code do OAuth devia sumir da URL: %q", got)
	}
}

// O erro de captura não cita o valor encontrado.
func TestGap5CaptureDoesNotQuoteValue(t *testing.T) {
	cases := map[string]string{
		`captura "code": "https://app/x?token=abc" não traz o parâmetro code`: `captura "code": "•••" não traz o parâmetro code`,
		`captura "id": "nao é url" não é uma URL: parse "x": erro`:            `captura "id": "•••" não é uma URL: parse "•••": erro`,
		`passo 2: captura "sessao": a resposta não trouxe o header X-Sessao`:  `passo 2: captura "sessao": a resposta não trouxe o header X-Sessao`,
		`o script de pré-requisição falhou`:                                   `o script de pré-requisição falhou`,
	}
	for input, want := range cases {
		if got := redactQuotes(input); got != want {
			t.Errorf("redactQuotes(%q) = %q, queria %q", input, got, want)
		}
	}
}

// O erro de rede não expõe a URL já resolvida com credenciais.
func TestGap6NetworkErrorWithoutCredential(t *testing.T) {
	red := newRedactor()
	red.add("valor-do-token-resolvido")
	rawErr := `Get "https://api/x/valor-do-token-resolvido?api_key=literal-da-query": dial tcp: conexão recusada`
	got := cleanText(rawErr, red)
	if strings.Contains(got, "valor-do-token-resolvido") || strings.Contains(got, "literal-da-query") {
		t.Errorf("o erro devia sair sem as credenciais: %q", got)
	}
	if !strings.Contains(got, "conexão recusada") {
		t.Errorf("o resto do erro devia continuar: %q", got)
	}
	if got := cleanText("Authorization: Bearer abcdefghij123", nil); strings.Contains(got, "abcdefghij123") {
		t.Errorf("credencial depois de Bearer devia sumir: %q", got)
	}
}

func TestRedactorFormsAndMinimum(t *testing.T) {
	red := newRedactor()
	red.add("s3nh4 com espaço/e+barra", "abc", "{{token}}", "  aparado-nas-pontas  ")
	text := strings.Join([]string{
		"cru: s3nh4 com espaço/e+barra",
		"query: " + url.QueryEscape("s3nh4 com espaço/e+barra"),
		"caminho: " + url.PathEscape("s3nh4 com espaço/e+barra"),
		"base64: " + base64.StdEncoding.EncodeToString([]byte("s3nh4 com espaço/e+barra")),
		"aparado: aparado-nas-pontas",
		"curto: abc fica",
		"ref: {{token}} fica",
	}, "\n")
	got := red.redact(text)
	for _, forbid := range []string{"s3nh4", "espa", "aparado-nas-pontas", base64.StdEncoding.EncodeToString([]byte("s3nh4 com espaço/e+barra"))} {
		if strings.Contains(got, forbid) {
			t.Errorf("%q devia ter sumido: %s", forbid, got)
		}
	}
	if !strings.Contains(got, "abc fica") || !strings.Contains(got, "{{token}} fica") {
		t.Errorf("valor curto e referência não são padrão de busca: %s", got)
	}

	// O mais longo primeiro: um segredo que contém outro sai inteiro.
	red = newRedactor()
	red.add("segredo", "segredo-maior-ainda")
	if got := red.redact("x segredo-maior-ainda y"); got != "x "+redactedMark+" y" {
		t.Errorf("o segredo mais longo devia sair inteiro: %q", got)
	}

	var nilRed *redactor
	if nilRed.redact("texto") != "texto" {
		t.Error("o redator nulo devolve o texto como veio")
	}
}

// A coleta resolve a credencial escrita como referência, e só registra
// variáveis secretas ou de nome sensível.
func TestCollectorResolvesReferences(t *testing.T) {
	c := newCollector(varScopes{
		globals:     []shared.KeyValue{{Key: "chave_global", Value: "valor-da-global-1", Enabled: true}},
		collection:  []shared.KeyValue{{Key: "cred", Value: "{{chave_global}}-sufixo", Enabled: true}, {Key: "baseUrl", Value: "https://api.exemplo.com", Enabled: true}},
		environment: []shared.KeyValue{{Key: "marcada", Value: "valor-marcado-secreto", Enabled: true, Secret: true}},
	}, nil)
	a := collection.Auth{Type: collection.AuthBearer, Token: "{{cred}}"}
	c.auth(a)
	got := c.red.redact("valor-da-global-1-sufixo | valor-marcado-secreto | https://api.exemplo.com")
	if got != redactedMark+" | "+redactedMark+" | https://api.exemplo.com" {
		t.Errorf("a credencial resolvida e a variável secreta deviam sumir, e a baseUrl ficar: %q", got)
	}
}

func TestReadEvents(t *testing.T) {
	stream := ": comentário\nevent: start\ndata: {\"a\":1}\n\nevent: request\ndata: linha1\ndata: linha2\n\nevent: done\ndata: {}"
	var kinds, payloads []string
	err := readEvents(strings.NewReader(stream), func(kind string, d []byte) error {
		kinds, payloads = append(kinds, kind), append(payloads, string(d))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(kinds, ",") != "start,request,done" || payloads[1] != "linha1\nlinha2" {
		t.Errorf("eventos lidos: %v %q", kinds, payloads)
	}
	stop := errors.New("pare")
	if err := readEvents(strings.NewReader(stream), func(string, []byte) error { return stop }); !errors.Is(err, stop) {
		t.Errorf("o erro de quem consome devia parar a leitura: %v", err)
	}
}

// Erro descoberto antes de a rodada começar chega como JSON comum, com status
// de erro, e vira erro da tool — não um fluxo vazio.
func TestStreamErrorBeforeEvents(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"a raiz do JSON de dados precisa ser uma lista"}`))
	}))
	defer srv.Close()
	cli := NewClient(strings.TrimPrefix(srv.URL, "http://"), "")
	err := cli.Stream(context.Background(), "/api/collections/c1/run", map[string]any{}, func(string, []byte) error {
		t.Error("nenhum evento devia chegar")
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "precisa ser uma lista") || statusOf(err) != http.StatusBadRequest {
		t.Errorf("o erro da API devia chegar com a mensagem e o status: %v", err)
	}
}

// A rodada que cai antes do done volta interrompida, com o que deu para contar.
func TestRunWithoutDoneIsAborted(t *testing.T) {
	c := newCollector(varScopes{}, nil)
	ev := runEvent{Type: "request"}
	ev.Item.Name = "Listar"
	v := toRunView([]runEvent{ev}, nil, errors.New("conexão caiu"), c)
	if !v.Aborted || !strings.Contains(v.Error, "sem o resumo") || len(v.Requests) != 1 {
		t.Errorf("a rodada incompleta devia ser relatada como tal: %+v", v)
	}
}
