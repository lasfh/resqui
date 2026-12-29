package oauth2

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/auth"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
	"github.com/lasfh/resqui/internal/domain/variable"
)

// As frases que as operações devolvem, uma vez só.
const (
	// msgNotFound é a recusa das rotas de pendência ao state que não existe.
	msgNotFound = "autorização não encontrada ou expirada; peça o token de novo"
	// msgStateMismatch é a recusa à URL colada que é de outra autorização.
	msgStateMismatch = "a URL colada não é o retorno desta autorização (o state não confere)"
	// msgTokenInjected é a falha da autorização de um fluxo de código cujo
	// retorno trouxe um token pronto.
	msgTokenInjected = "o retorno trouxe um token pronto, mas este fluxo só aceita o código de autorização"
	// msgMissingCodeOrToken é a recusa do auth à URL de retorno que não traz nada.
	msgMissingCodeOrToken = "ler URL de retorno: ela não trouxe code nem token"
)

// exchangeLogPattern é o registro que a troca que falha deixa no log, inteiro:
// a hora, o nível, o texto de sempre e a causa.
var exchangeLogPattern = regexp.MustCompile(`^time=\S+ level=WARN msg="a troca do código OAuth 2\.0 falhou" error="sem rede"\n$`)

// tokenOps são as três operações que recebem o corpo das rotas de
// token e o resolvem do mesmo jeito, antes de mais nada.
var tokenOps = map[string]func(context.Context, *Service, dto.OAuth2Payload) error{
	"Status": func(ctx context.Context, s *Service, p dto.OAuth2Payload) error {
		_, err := s.Status(ctx, p, resquiCallbackURL)
		return err
	},
	"Token": func(ctx context.Context, s *Service, p dto.OAuth2Payload) error {
		_, err := s.Token(ctx, p, resquiCallbackURL)
		return err
	},
	"Forget": func(ctx context.Context, s *Service, p dto.OAuth2Payload) error { return s.Forget(ctx, p) },
}

// O estado conta o que há guardado, sem pedir token a ninguém: o fluxo, se
// ele depende de navegador, o retorno deste Resqui como veio de quem atende,
// e o que se pode saber do token — nunca o valor.
func TestStatus(t *testing.T) {
	// Sem token guardado.
	f := newFixture(nil)
	status, err := f.svc.Status(requestCtx(t), dto.OAuth2Payload{Auth: nonInteractiveAuth(), CollectionID: "c1"}, resquiCallbackURL)
	if err != nil {
		t.Fatal(err)
	}
	if status != (dto.TokenState{Grant: "client_credentials", RedirectURI: resquiCallbackURL}) {
		t.Errorf("sem token = %+v", status)
	}
	assertCalls(t, f.callLog, "GetCollection c1", "GetGlobals",
		"Stored [c1] grant=client_credentials token=https://colecao.test/token cliente=cliente segredo=s3gr3do")

	// Com token guardado, num fluxo com navegador, fora de coleção.
	f = newFixture(nil)
	f.manager.stored = storedToken()
	status, err = f.svc.Status(requestCtx(t), dto.OAuth2Payload{Auth: interactiveAuth()}, "http://[::1]:9/oauth2/callback")
	if err != nil {
		t.Fatal(err)
	}
	if status.Grant != "authorization_code_with_pkce" || !status.Interactive || status.RedirectURI != "http://[::1]:9/oauth2/callback" || !status.Cached {
		t.Errorf("com token = %+v", status)
	}
	if !sameTokenInfo(status.Token, storedTokenInfo()) {
		t.Errorf("token = %+v, quer %+v", status.Token, storedTokenInfo())
	}
	assertCalls(t, f.callLog, "GetGlobals",
		"Stored [] grant=authorization_code_with_pkce token=https://provedor.test/token cliente=cliente")

	// O force é aceito e ignorado: o estado não busca nem renova.
	f = newFixture(nil)
	if _, err := f.svc.Status(requestCtx(t), dto.OAuth2Payload{Auth: nonInteractiveAuth(), Force: true}, resquiCallbackURL); err != nil {
		t.Fatal(err)
	}
	assertCalls(t, f.callLog, "GetGlobals",
		"Stored [] grant=client_credentials token=https://globais.test/token cliente=cliente segredo=s3gr3do")

	// O fluxo que a resposta diz é o da configuração lida, e não o texto do
	// corpo: sem grant_type, vale o padrão, que depende de navegador.
	f = newFixture(nil)
	status, err = f.svc.Status(requestCtx(t), dto.OAuth2Payload{Auth: collection.Auth{Type: collection.AuthOAuth2}}, resquiCallbackURL)
	if err != nil || status != (dto.TokenState{Grant: "authorization_code", Interactive: true, RedirectURI: resquiCallbackURL}) {
		t.Errorf("sem fluxo no corpo = %+v, %v; quer o padrão (authorization_code)", status, err)
	}

	// A falha ao ler o guardado ganha o contexto de sempre.
	diskErr := errors.New("disco cheio")
	f = newFixture(map[string]error{"Stored": diskErr})
	status, err = f.svc.Status(requestCtx(t), dto.OAuth2Payload{Auth: nonInteractiveAuth()}, resquiCallbackURL)
	assertFailure(t, err, apperr.Internal, "ler o token guardado: disco cheio")
	if !errors.Is(err, diskErr) || status != (dto.TokenState{}) {
		t.Errorf("falha ao ler = %+v, %v", status, err)
	}
}

// O que se conta de um token: o tipo, o escopo, as datas em UTC e se há
// refresh token. A validade que o servidor não informou fica de fora, e o
// valor do token não tem onde aparecer.
func TestTokenInfo(t *testing.T) {
	info := tokenInfo(providerToken())
	if !sameTokenInfo(info, freshTokenInfo()) {
		t.Errorf("info = %+v (vence %v), quer %+v", info, info.ExpiresAt, freshTokenInfo())
	}
	if text := fmt.Sprintf("%+v %v", *info, info.ExpiresAt); strings.Contains(text, freshTokenValue) || strings.Contains(text, "refresh-novo") {
		t.Errorf("a info traz o valor de um token: %s", text)
	}

	without := tokenInfo(*storedToken())
	if without.ExpiresAt != nil || without.HasRefreshToken || without.Scope != "" {
		t.Errorf("sem validade, escopo nem refresh token = %+v", without)
	}
	// O token sem nada: as datas zeradas, e nenhuma validade.
	if empty := tokenInfo(auth.Token{}); *empty != (dto.TokenInfo{}) {
		t.Errorf("token vazio = %+v", empty)
	}
}

// Nos fluxos sem navegador o token é buscado e devolvido — o guardado, ou um
// novo —, e com force é renovado, sem passar pelo guardado. Nenhuma
// autorização é aberta.
func TestTokenNonInteractive(t *testing.T) {
	cases := []struct {
		name   string
		force  bool
		cached bool
		want   dto.TokenInfo
		call   string
	}{
		{"busca um novo", false, false, freshTokenInfo(), "Token"},
		{"usa o guardado", false, true, storedTokenInfo(), "Token"},
		{"com force, renova", true, false, freshTokenInfo(), "Refresh"},
		{"com force e guardado, renova assim mesmo", true, true, freshTokenInfo(), "Refresh"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(nil)
			if tc.cached {
				f.manager.stored = storedToken()
			}
			got, err := f.svc.Token(requestCtx(t), dto.OAuth2Payload{Auth: nonInteractiveAuth(), CollectionID: "c1", EnvironmentID: "e1", Force: tc.force}, resquiCallbackURL)
			if err != nil {
				t.Fatal(err)
			}
			if got.AuthURL != "" || got.State != "" || !sameTokenInfo(got.Token, tc.want) {
				t.Errorf("obtido = %+v (token %+v)", got, got.Token)
			}
			assertCalls(t, f.callLog, "GetCollection c1", "GetEnvironment e1", "GetGlobals",
				tc.call+" [c1] grant=client_credentials token=https://ambiente.test/token cliente=cliente segredo=s3gr3do")
			if n := len(f.svc.authorizations.list); n != 0 {
				t.Errorf("%d autorizações abertas num fluxo sem navegador", n)
			}
		})
	}
}

// A falha ao falar com o provedor: a configuração incompleta é entrada
// inválida, com a mensagem do auth como veio; o resto é falha externa, com a
// frase de sempre e a causa só como texto — a cadeia é cortada de propósito.
func TestAuthServerError(t *testing.T) {
	configErr := &auth.ConfigError{Kind: auth.KindOAuth2, Fields: []auth.FieldError{{Field: "accessTokenUrl", Reason: "obrigatório", Missing: true}}}
	wrapped := fmt.Errorf("obter token: %w", configErr)
	networkErr := errors.New("dial tcp 127.0.0.1:1: connection refused")
	rejection := &auth.OAuth2Error{Status: 401, Code: "invalid_client"}

	for name, cause := range map[string]error{"direta": configErr, "embrulhada": wrapped} {
		err := authServerError(cause)
		assertFailure(t, err, apperr.InvalidInput, cause.Error())
		if !errors.Is(err, cause) {
			t.Errorf("configuração %s: a causa se perdeu: %v", name, err)
		}
	}

	err := authServerError(networkErr)
	assertFailure(t, err, apperr.ExternalFailure, "obter o token OAuth 2.0: dial tcp 127.0.0.1:1: connection refused")
	if errors.Is(err, networkErr) {
		t.Error("a causa da falha externa ficou alcançável pela cadeia")
	}
	for locale, want := range map[i18n.Locale]string{
		i18n.En: "get the OAuth 2.0 token: dial tcp 127.0.0.1:1: connection refused",
		i18n.Es: "obtener el token OAuth 2.0: dial tcp 127.0.0.1:1: connection refused",
	} {
		if got := i18n.Localize(err, locale); got != want {
			t.Errorf("em %s = %q, quer %q", locale, got, want)
		}
	}

	err = authServerError(rejection)
	assertFailure(t, err, apperr.ExternalFailure, "obter o token OAuth 2.0: servidor de autorização recusou o pedido (HTTP 401, invalid_client)")
	// A recusa do provedor, que o auth sabe traduzir, sai traduzida dentro da
	// frase.
	if got, want := i18n.Localize(err, i18n.En), "get the OAuth 2.0 token: authorization server rejected the request (HTTP 401, invalid_client)"; got != want {
		t.Errorf("em inglês = %q, quer %q", got, want)
	}
}

// As falhas do gerente em cada ponto de Token viram a falha classificada, e
// depois delas nada mais acontece: nenhuma autorização é aberta.
func TestTokenWhenManagerFails(t *testing.T) {
	networkErr := errors.New("sem rede")
	configErr := &auth.ConfigError{Kind: auth.KindOAuth2, Fields: []auth.FieldError{{Field: "accessTokenUrl", Reason: "obrigatório", Missing: true}}}
	cases := []struct {
		name     string
		payload  dto.OAuth2Payload
		failures map[string]error
		kind     apperr.Kind
		msg      string
		calls    []string
	}{
		{
			"sem navegador, o provedor falha",
			dto.OAuth2Payload{Auth: nonInteractiveAuth()}, map[string]error{"Token": networkErr},
			apperr.ExternalFailure, "obter o token OAuth 2.0: sem rede",
			[]string{"GetGlobals", "Token [] grant=client_credentials token=https://globais.test/token cliente=cliente segredo=s3gr3do"},
		},
		{
			"sem navegador, a configuração não basta",
			dto.OAuth2Payload{Auth: nonInteractiveAuth()}, map[string]error{"Token": configErr},
			apperr.InvalidInput, configErr.Error(),
			[]string{"GetGlobals", "Token [] grant=client_credentials token=https://globais.test/token cliente=cliente segredo=s3gr3do"},
		},
		{
			"sem navegador e com force, a renovação falha",
			dto.OAuth2Payload{Auth: nonInteractiveAuth(), Force: true}, map[string]error{"Refresh": networkErr},
			apperr.ExternalFailure, "obter o token OAuth 2.0: sem rede",
			[]string{"GetGlobals", "Refresh [] grant=client_credentials token=https://globais.test/token cliente=cliente segredo=s3gr3do"},
		},
		{
			// A falha que não é "é preciso o navegador" não abre autorização:
			// renovar o guardado deu errado, e é isso que a pessoa tem de ver.
			"com navegador, a renovação do guardado falha",
			dto.OAuth2Payload{Auth: interactiveAuth()}, map[string]error{"Token": networkErr},
			apperr.ExternalFailure, "obter o token OAuth 2.0: sem rede",
			[]string{"GetGlobals", "Token [] grant=authorization_code_with_pkce token=https://provedor.test/token cliente=cliente"},
		},
		{
			"com navegador, a configuração não basta para renovar",
			dto.OAuth2Payload{Auth: interactiveAuth()}, map[string]error{"Token": configErr},
			apperr.InvalidInput, configErr.Error(),
			[]string{"GetGlobals", "Token [] grant=authorization_code_with_pkce token=https://provedor.test/token cliente=cliente"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(tc.failures)
			got, err := f.svc.Token(requestCtx(t), tc.payload, resquiCallbackURL)
			assertFailure(t, err, tc.kind, tc.msg)
			if got != (dto.AcquiredToken{}) {
				t.Errorf("com erro, devolveu %+v", got)
			}
			assertCalls(t, f.callLog, tc.calls...)
			if n := len(f.svc.authorizations.list); n != 0 {
				t.Errorf("%d autorizações abertas depois da falha", n)
			}
		})
	}
}

// Nos fluxos com navegador, o guardado ainda bom é devolvido sem abrir nada;
// sem ele, ou com force, abre-se uma autorização: a URL para a pessoa abrir —
// com o retorno deste Resqui, o state novo e o desafio do PKCE — e o state
// para acompanhar.
func TestTokenInteractive(t *testing.T) {
	// O guardado ainda bom.
	f := newFixture(nil)
	f.manager.stored = storedToken()
	got, err := f.svc.Token(requestCtx(t), dto.OAuth2Payload{Auth: interactiveAuth(), CollectionID: "c1"}, resquiCallbackURL)
	if err != nil {
		t.Fatal(err)
	}
	if got.AuthURL != "" || got.State != "" || !sameTokenInfo(got.Token, storedTokenInfo()) {
		t.Errorf("com o guardado = %+v (token %+v)", got, got.Token)
	}
	assertCalls(t, f.callLog, "GetCollection c1", "GetGlobals",
		"Token [c1] grant=authorization_code_with_pkce token=https://provedor.test/token cliente=cliente")
	if n := len(f.svc.authorizations.list); n != 0 {
		t.Errorf("%d autorizações abertas com um token guardado", n)
	}

	// Sem guardado: o gerente diz que é preciso o navegador, e a autorização
	// abre.
	f = newFixture(nil)
	got, err = f.svc.Token(requestCtx(t), dto.OAuth2Payload{Auth: interactiveAuth("scope", "leitura escrita"), CollectionID: "c1"}, resquiCallbackURL)
	if err != nil {
		t.Fatal(err)
	}
	if got.Token != nil || got.State == "" {
		t.Fatalf("sem guardado = %+v", got)
	}
	assertCalls(t, f.callLog, "GetCollection c1", "GetGlobals",
		"Token [c1] grant=authorization_code_with_pkce token=https://provedor.test/token cliente=cliente")
	u, err := url.Parse(got.AuthURL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if u.Scheme+"://"+u.Host+u.Path != "https://provedor.test/authorize" || q.Get("response_type") != "code" || q.Get("client_id") != "cliente" ||
		q.Get("redirect_uri") != resquiCallbackURL || q.Get("scope") != "leitura escrita" || q.Get("state") != got.State ||
		q.Get("code_challenge") == "" || q.Get("code_challenge_method") != "S256" {
		t.Errorf("URL de autorização = %s", got.AuthURL)
	}
	// O que ficou guardado para a troca: a configuração, o verifier do
	// desafio, o retorno e a coleção.
	if len(f.svc.authorizations.list) != 1 {
		t.Fatalf("%d autorizações abertas, quer 1", len(f.svc.authorizations.list))
	}
	x := f.svc.authorizations.list[0]
	if x.state != got.State || x.cfg.ClientID != "cliente" || x.cfg.Scope != "leitura escrita" || x.verifier.IsZero() ||
		x.redirect != resquiCallbackURL || x.collectionID != "c1" || x.stateLabel != dto.AuthStatusPending || x.exchanging {
		t.Errorf("autorização guardada = %+v", x)
	}
	if st := f.pendingStatus(t, got.State); st != (dto.AuthorizationStatus{Status: dto.AuthStatusPending}) {
		t.Errorf("a recém-aberta = %+v", st)
	}

	// "É preciso o navegador" vale também embrulhado: o gerente que tentou
	// renovar e não tinha como devolve a sentinela dentro de outro erro.
	f = newFixture(map[string]error{"Token": fmt.Errorf("renovar o token: %w", auth.ErrInteractionRequired)})
	got, err = f.svc.Token(requestCtx(t), dto.OAuth2Payload{Auth: interactiveAuth()}, resquiCallbackURL)
	if err != nil || got.Token != nil || got.State == "" || len(f.svc.authorizations.list) != 1 {
		t.Errorf("com a sentinela embrulhada = %+v, %v; quer a autorização aberta", got, err)
	}

	// Com force, nem se pergunta pelo guardado.
	f = newFixture(nil)
	f.manager.stored = storedToken()
	got, err = f.svc.Token(requestCtx(t), dto.OAuth2Payload{Auth: interactiveAuth(), Force: true}, resquiCallbackURL)
	if err != nil || got.Token != nil || got.State == "" || got.AuthURL == "" {
		t.Fatalf("com force = %+v, %v", got, err)
	}
	assertCalls(t, f.callLog, "GetGlobals")
	if x := f.svc.authorizations.list[0]; x.collectionID != "" {
		t.Errorf("fora de coleção, a autorização ficou com a coleção %q", x.collectionID)
	}
}

// Cada autorização tem um state novo, que ninguém adivinha a partir do
// anterior: 128 bits sorteados.
func TestEachAuthorizationGetsFreshState(t *testing.T) {
	f := newFixture(nil)
	seen := map[string]bool{}
	for range MaxPendingAuthorizations {
		state, _ := f.openAuth(t, interactiveAuth(), "")
		if len(state) < 22 || seen[state] {
			t.Fatalf("state %q: curto ou repetido", state)
		}
		seen[state] = true
	}
}

// Quando a autenticação traz um redirect_uri próprio, é ele que vai na
// autorização e na troca: trocar pelo deste Resqui faria o provedor recusar.
func TestTokenWithCustomRedirectURI(t *testing.T) {
	f := newFixture(nil)
	state, authURL := f.openAuth(t, interactiveAuth("redirect_uri", "https://oauth.exemplo/callback"), "")
	u, _ := url.Parse(authURL)
	if got := u.Query().Get("redirect_uri"); got != "https://oauth.exemplo/callback" {
		t.Errorf("redirect_uri da autorização = %q", got)
	}
	if x := f.svc.authorizations.list[0]; x.redirect != "https://oauth.exemplo/callback" {
		t.Errorf("redirect guardado para a troca = %q", x.redirect)
	}
	// A troca leva o mesmo endereço.
	if _, err := f.svc.Paste(requestCtx(t), state, "https://oauth.exemplo/callback?code=c0d1g0&state="+state); err != nil {
		t.Fatal(err)
	}
	calls := f.recorded()
	if last := calls[len(calls)-1]; !strings.HasSuffix(last, "code=c0d1g0 com verifier redirect=https://oauth.exemplo/callback") {
		t.Errorf("a troca foi %q", last)
	}
}

// O fluxo implícito pede o token direto (response_type=token) e não tem
// verifier: não há troca a fazer.
func TestTokenImplicitGrant(t *testing.T) {
	f := newFixture(nil)
	state, authURL := f.openAuth(t, implicitAuth(), "")
	u, _ := url.Parse(authURL)
	q := u.Query()
	if q.Get("response_type") != "token" || q.Get("state") != state || q.Get("redirect_uri") != resquiCallbackURL || q.Has("code_challenge") {
		t.Errorf("URL de autorização = %s", authURL)
	}
	if x := f.svc.authorizations.list[0]; !x.verifier.IsZero() || x.cfg.GrantType != auth.GrantImplicit {
		t.Errorf("autorização guardada = %+v", x)
	}
}

// A autorização que não se consegue montar é entrada inválida, com a
// mensagem do auth, e não fica nada aberto.
func TestTokenWithInvalidAuthCodeURL(t *testing.T) {
	f := newFixture(nil)
	// Sem authUrl: a leitura dos parâmetros aceita, e quem recusa é a
	// montagem da URL.
	payload := dto.OAuth2Payload{Auth: makeAuth(auth.GrantAuthorizationCode, "accessTokenUrl", "https://provedor.test/token")}
	got, err := f.svc.Token(requestCtx(t), payload, resquiCallbackURL)
	assertFailure(t, err, apperr.InvalidInput, "configurar autenticação oauth2: campo authUrl obrigatório")
	if got != (dto.AcquiredToken{}) || len(f.svc.authorizations.list) != 0 {
		t.Errorf("recusada, e devolveu %+v com %d autorizações abertas", got, len(f.svc.authorizations.list))
	}
	if got, want := i18n.Localize(err, i18n.En), "configure oauth2 authentication: field authUrl is required"; got != want {
		t.Errorf("em inglês = %q, quer %q", got, want)
	}
}

// Além do teto de pendentes, pedir o token responde a recusa da lista como
// veio (muitos pedidos), depois de ter perguntado pelo guardado; a autorização
// que não coube não fica em lugar nenhum.
func TestTokenBeyondMaxPending(t *testing.T) {
	f := newFixture(nil)
	for range MaxPendingAuthorizations {
		f.openAuth(t, interactiveAuth(), "")
	}
	got, err := f.svc.Token(requestCtx(t), dto.OAuth2Payload{Auth: interactiveAuth()}, resquiCallbackURL)
	assertFailure(t, err, apperr.TooManyRequests, "há autorizações demais à espera do navegador; conclua ou aguarde alguns minutos")
	if got != (dto.AcquiredToken{}) || len(f.svc.authorizations.list) != MaxPendingAuthorizations {
		t.Errorf("além do teto: %+v, com %d na lista", got, len(f.svc.authorizations.list))
	}
	// Uma que termina devolve a vaga.
	first := f.svc.authorizations.list[0].state
	if _, err := f.svc.Paste(requestCtx(t), first, "http://127.0.0.1/cb?code=c&state="+first); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Token(requestCtx(t), dto.OAuth2Payload{Auth: interactiveAuth(), Force: true}, resquiCallbackURL); err != nil {
		t.Errorf("com uma concluída, a nova não coube: %v", err)
	}
}

// Esquecer apaga o token da configuração, na coleção dela; a falha ganha o
// contexto de sempre. O force é aceito e ignorado.
func TestForget(t *testing.T) {
	f := newFixture(nil)
	if err := f.svc.Forget(requestCtx(t), dto.OAuth2Payload{Auth: nonInteractiveAuth(), CollectionID: "c1", Force: true}); err != nil {
		t.Fatal(err)
	}
	assertCalls(t, f.callLog, "GetCollection c1", "GetGlobals",
		"Forget [c1] grant=client_credentials token=https://colecao.test/token cliente=cliente segredo=s3gr3do")

	diskErr := errors.New("disco cheio")
	f = newFixture(map[string]error{"Forget": diskErr})
	err := f.svc.Forget(requestCtx(t), dto.OAuth2Payload{Auth: interactiveAuth()})
	assertFailure(t, err, apperr.Internal, "apagar o token guardado: disco cheio")
	if !errors.Is(err, diskErr) {
		t.Errorf("a causa se perdeu: %v", err)
	}
	assertCalls(t, f.callLog, "GetGlobals", "Forget [] grant=authorization_code_with_pkce token=https://provedor.test/token cliente=cliente")
}

// A autenticação do corpo é resolvida como uma execução a resolveria: a
// coleção, o ambiente por cima dela, as globais por baixo — e essas só numa
// coleção confiável —, e as dinâmicas por último. É o que faz a chave do
// token calculada aqui ser a que o engine calcula ao enviar.
func TestResolveOAuth2ConfigMatchesExecution(t *testing.T) {
	// Os parâmetros citam o que cada escopo tem: base (os três), cliente (só
	// a coleção), segredo (só as globais) e uma dinâmica.
	a := makeAuth(auth.GrantClientCredentials,
		"accessTokenUrl", "{{base}}/token", "clientId", "{{cliente}}", "clientSecret", "{{segredo}}", "tokenName", "{{$timestamp}}")
	cases := []struct {
		name      string
		payload   dto.OAuth2Payload
		fromAgent bool
		calls     []string
	}{
		{
			"avulsa: só as globais",
			dto.OAuth2Payload{Auth: a},
			false,
			[]string{"GetGlobals", "Stored [] grant=client_credentials token=https://globais.test/token cliente={{cliente}} segredo=das-globais nome=1798020000"},
		},
		{
			"na coleção: ela vence as globais",
			dto.OAuth2Payload{Auth: a, CollectionID: "c1"},
			false,
			[]string{"GetCollection c1", "GetGlobals", "Stored [c1] grant=client_credentials token=https://colecao.test/token cliente=da-colecao segredo=das-globais nome=1798020000"},
		},
		{
			"com o ambiente: ele vence a coleção",
			dto.OAuth2Payload{Auth: a, CollectionID: "c1", EnvironmentID: "e1"},
			false,
			[]string{"GetCollection c1", "GetEnvironment e1", "GetGlobals", "Stored [c1] grant=client_credentials token=https://ambiente.test/token cliente=da-colecao segredo=das-globais nome=1798020000"},
		},
		{
			// As globais nem são lidas: o que as cita fica como está escrito.
			"na coleção de um agente: sem as globais",
			dto.OAuth2Payload{Auth: a, CollectionID: "c1", EnvironmentID: "e1"},
			true,
			[]string{"GetCollection c1", "GetEnvironment e1", "Stored [c1] grant=client_credentials token=https://ambiente.test/token cliente=da-colecao segredo={{segredo}} nome=1798020000"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// O gerador das dinâmicas é o que o serviço recebeu, com o relógio
			// parado (newFixture): é dele que sai o valor do {{$timestamp}}.
			f := newFixture(nil)
			f.repo.fromAgent = tc.fromAgent
			if _, err := f.svc.Status(requestCtx(t), tc.payload, resquiCallbackURL); err != nil {
				t.Fatal(err)
			}
			assertCalls(t, f.callLog, tc.calls...)
		})
	}
}

// Os parâmetros da autenticação são lidos como a autenticação os dá
// (ParamKeys e Param), e não direto do mapa: o usuário e a senha do fluxo de
// senha moram nos campos antigos dela (Username e Password), fora de Params,
// e são resolvidos como os outros — quem lesse só o mapa calcularia a chave
// do token sem eles, e a tela e a execução deixariam de achar o mesmo token.
// E todo parâmetro é resolvido, o próprio fluxo inclusive.
func TestResolveOAuth2ConfigReadsLegacyAuthFields(t *testing.T) {
	a := collection.Auth{
		Type: collection.AuthOAuth2, Username: "{{cliente}}", Password: "{{segredo}}",
		Params: map[string]string{
			"grant_type": "{{fluxo}}", "accessTokenUrl": "{{base}}/token", "clientId": "cliente",
			// A cópia perdida no mapa de um campo antigo não vale: quem diz o
			// usuário é o campo.
			"username": "do-mapa",
		},
	}
	for name, op := range tokenOps {
		t.Run(name, func(t *testing.T) {
			f := newFixture(nil)
			if err := op(requestCtx(t), f.svc, dto.OAuth2Payload{Auth: a, CollectionID: "c1"}); err != nil {
				t.Fatal(err)
			}
			calls := f.recorded()
			want := "[c1] grant=password_credentials token=https://colecao.test/token cliente=cliente usuario=da-colecao senha=das-globais"
			if len(calls) != 3 || calls[0] != "GetCollection c1" || calls[1] != "GetGlobals" || !strings.HasSuffix(calls[2], " "+want) {
				t.Errorf("os dublês receberam\n  %s\nquer a coleção, as globais e o gerente com\n  %s", strings.Join(calls, "\n  "), want)
			}
		})
	}

	// O fluxo que a resposta diz é o resolvido.
	f := newFixture(nil)
	status, err := f.svc.Status(requestCtx(t), dto.OAuth2Payload{Auth: a, CollectionID: "c1"}, resquiCallbackURL)
	if err != nil || status != (dto.TokenState{Grant: auth.GrantPassword, RedirectURI: resquiCallbackURL}) {
		t.Errorf("estado = %+v, %v; quer o fluxo de senha, sem navegador", status, err)
	}
	// Sem a coleção a variável do fluxo não existe: o que está escrito não é
	// fluxo nenhum, e a recusa é a dos parâmetros.
	_, err = f.svc.Status(requestCtx(t), dto.OAuth2Payload{Auth: a}, resquiCallbackURL)
	if apperr.KindOf(err) != apperr.InvalidInput || err == nil || !strings.Contains(err.Error(), "campo grant_type não reconhecido") {
		t.Errorf("sem a variável do fluxo = %v; quer a recusa do grant_type", err)
	}
}

// O gerador das dinâmicas que o serviço usa é o que NewService recebeu.
func TestNewServiceStoresDependencies(t *testing.T) {
	log := &callLog{}
	repo, manager, dynamic := &fakeRepo{callLog: log}, &fakeTokenManager{callLog: log}, &variable.Generator{}
	s := NewService(repo, manager, dynamic, nil)
	if s.repo != oauth2Repo(repo) || s.tokens != tokenManager(manager) || s.dynamic != dynamic {
		t.Error("o serviço não ficou com o repositório, o gerente e o gerador que recebeu")
	}
	if s.authorizations == nil || len(s.authorizations.list) != 0 {
		t.Error("o serviço novo não nasceu com a lista de autorizações vazia")
	}
	// Cada serviço tem a lista dele.
	if other := NewService(repo, manager, dynamic, nil); other.authorizations == s.authorizations {
		t.Error("dois serviços dividem a mesma lista de autorizações")
	}
}

// As recusas ao corpo das rotas de token, na ordem de sempre e iguais nas
// três operações: o tipo da autenticação antes de qualquer leitura; a coleção;
// o ambiente; o ambiente de outra coleção; as globais; e, por último, os
// parâmetros que não formam uma configuração. Depois de uma recusa nada mais
// é lido, e o gerente de tokens não é chamado.
func TestResolveOAuth2ConfigRejectsInOrder(t *testing.T) {
	malformed := makeAuth("voar")
	cases := []struct {
		name    string
		payload dto.OAuth2Payload
		kind    apperr.Kind
		msg     string
		calls   []string
	}{
		{
			// O tipo vem antes de tudo: nem a coleção que não existe é procurada.
			"não é OAuth 2.0",
			dto.OAuth2Payload{Auth: collection.Auth{Type: "bearer", Token: "t"}, CollectionID: "nada", EnvironmentID: "nada"},
			apperr.InvalidInput, "a autenticação não é OAuth 2.0", nil,
		},
		{
			"sem tipo nenhum",
			dto.OAuth2Payload{},
			apperr.InvalidInput, "a autenticação não é OAuth 2.0", nil,
		},
		{
			// A coleção vem antes do ambiente e dos parâmetros.
			"a coleção não existe",
			dto.OAuth2Payload{Auth: malformed, CollectionID: "nada", EnvironmentID: "nada"},
			apperr.NotFound, "buscar coleção: não encontrado", []string{"GetCollection nada"},
		},
		{
			"o ambiente não existe",
			dto.OAuth2Payload{Auth: malformed, CollectionID: "c1", EnvironmentID: "nada"},
			apperr.NotFound, "buscar ambiente: não encontrado", []string{"GetCollection c1", "GetEnvironment nada"},
		},
		{
			"o ambiente é de outra coleção",
			dto.OAuth2Payload{Auth: malformed, CollectionID: "c1", EnvironmentID: "e2"},
			apperr.InvalidInput, "o ambiente informado é de outra coleção", []string{"GetCollection c1", "GetEnvironment e2"},
		},
		{
			// Sem coleção, qualquer ambiente é "de outra": o ambiente é sempre
			// de uma.
			"o ambiente sem a coleção dele",
			dto.OAuth2Payload{Auth: malformed, EnvironmentID: "e1"},
			apperr.InvalidInput, "o ambiente informado é de outra coleção", []string{"GetEnvironment e1"},
		},
		{
			// Os parâmetros são conferidos por último, depois de tudo lido.
			"os parâmetros não formam uma configuração",
			dto.OAuth2Payload{Auth: malformed, CollectionID: "c1", EnvironmentID: "e1"},
			apperr.InvalidInput,
			"configurar autenticação oauth2: campo grant_type não reconhecido; use um de: authorization_code, authorization_code_with_pkce, implicit, password_credentials, client_credentials",
			[]string{"GetCollection c1", "GetEnvironment e1", "GetGlobals"},
		},
	}
	for name, op := range tokenOps {
		for _, tc := range cases {
			t.Run(name+"/"+tc.name, func(t *testing.T) {
				f := newFixture(nil)
				assertFailure(t, op(requestCtx(t), f.svc, tc.payload), tc.kind, tc.msg)
				assertCalls(t, f.callLog, tc.calls...)
			})
		}
	}
}

// As recusas ao corpo saem no idioma de quem pediu, com as traduções de
// sempre.
func TestConfigRejectionsLocalized(t *testing.T) {
	f := newFixture(nil)
	cases := []struct {
		payload dto.OAuth2Payload
		en, es  string
	}{
		{dto.OAuth2Payload{}, "the authentication is not OAuth 2.0", "la autenticación no es OAuth 2.0"},
		{
			dto.OAuth2Payload{Auth: nonInteractiveAuth(), CollectionID: "c1", EnvironmentID: "e2"},
			"the given environment belongs to another collection", "el entorno indicado es de otra colección",
		},
	}
	for _, tc := range cases {
		_, err := f.svc.Status(requestCtx(t), tc.payload, resquiCallbackURL)
		if got := i18n.Localize(err, i18n.En); got != tc.en {
			t.Errorf("em inglês = %q, quer %q", got, tc.en)
		}
		if got := i18n.Localize(err, i18n.Es); got != tc.es {
			t.Errorf("em espanhol = %q, quer %q", got, tc.es)
		}
	}
}

// O erro do auth para os parâmetros malformados chega inteiro: quem responde
// o traduz, e quem quiser olha os campos.
func TestParamRejectionPreservesAuthConfigError(t *testing.T) {
	f := newFixture(nil)
	_, err := f.svc.Status(requestCtx(t), dto.OAuth2Payload{Auth: makeAuth(auth.GrantClientCredentials, "accessTokenUrl", "ftp://x")}, resquiCallbackURL)
	assertFailure(t, err, apperr.InvalidInput, "configurar autenticação oauth2: campo accessTokenUrl não é uma URL http ou https")
	if cfgErr, ok := errors.AsType[*auth.ConfigError](err); !ok || len(cfgErr.Fields) != 1 || cfgErr.Fields[0].Field != "accessTokenUrl" {
		t.Errorf("o erro do auth não chegou inteiro: %v", err)
	}
}

// shared.ErrNotFound vira apperr.NotFound; demais falhas viram apperr.Internal.
func TestRepositoryErrors(t *testing.T) {
	diskErr := errors.New("disco cheio")
	full := dto.OAuth2Payload{Auth: nonInteractiveAuth(), CollectionID: "c1", EnvironmentID: "e1"}
	reads := []struct {
		method string // o método do repositório que falha
		label  string // o começo da mensagem
		calls  []string
	}{
		{"GetCollection", "buscar coleção", []string{"GetCollection c1"}},
		{"GetEnvironment", "buscar ambiente", []string{"GetCollection c1", "GetEnvironment e1"}},
		{"GetGlobals", "buscar variáveis globais", []string{"GetCollection c1", "GetEnvironment e1", "GetGlobals"}},
	}
	for name, op := range tokenOps {
		for _, r := range reads {
			t.Run(name+"/"+r.method, func(t *testing.T) {
				f := newFixture(map[string]error{r.method: shared.ErrNotFound})
				assertFailure(t, op(requestCtx(t), f.svc, full), apperr.NotFound, r.label+": não encontrado")
				assertCalls(t, f.callLog, r.calls...)

				f = newFixture(map[string]error{r.method: diskErr})
				err := op(requestCtx(t), f.svc, full)
				assertFailure(t, err, apperr.Internal, r.label+": disco cheio")
				if !errors.Is(err, diskErr) {
					t.Errorf("a causa se perdeu: %v", err)
				}
				assertCalls(t, f.callLog, r.calls...)
			})
		}
	}

	// O gerente de tokens, lendo e apagando o guardado.
	managerOps := []struct {
		name   string
		method string
		label  string
		call   func(context.Context, *Service) error
	}{
		{"Status", "Stored", "ler o token guardado", func(ctx context.Context, s *Service) error {
			return tokenOps["Status"](ctx, s, full)
		}},
		{"Forget", "Forget", "apagar o token guardado", func(ctx context.Context, s *Service) error {
			return tokenOps["Forget"](ctx, s, full)
		}},
	}
	for _, op := range managerOps {
		t.Run(op.name+"/"+op.method, func(t *testing.T) {
			f := newFixture(map[string]error{op.method: shared.ErrNotFound})
			assertFailure(t, op.call(requestCtx(t), f.svc), apperr.NotFound, op.label+": não encontrado")

			f = newFixture(map[string]error{op.method: diskErr})
			err := op.call(requestCtx(t), f.svc)
			assertFailure(t, err, apperr.Internal, op.label+": disco cheio")
			if !errors.Is(err, diskErr) {
				t.Errorf("a causa se perdeu: %v", err)
			}
		})
	}
}

// A pendência conta como está a autorização; a que não existe é não
// encontrada, com a frase de sempre.
func TestPending(t *testing.T) {
	f := newFixture(nil)
	st, err := f.svc.Pending(requestCtx(t), "nao-existe")
	assertFailure(t, err, apperr.NotFound, msgNotFound)
	if st != (dto.AuthorizationStatus{}) {
		t.Errorf("não encontrada, e devolveu %+v", st)
	}
	for locale, want := range map[i18n.Locale]string{
		i18n.En: "authorization not found or expired; request the token again",
		i18n.Es: "autorización no encontrada o caducada; vuelve a pedir el token",
	} {
		if got := i18n.Localize(err, locale); got != want {
			t.Errorf("em %s = %q, quer %q", locale, got, want)
		}
	}
	// Sem state, também: o vazio não casa com nada.
	if _, err := f.svc.Pending(requestCtx(t), ""); apperr.KindOf(err) != apperr.NotFound {
		t.Errorf("sem state = %v", err)
	}

	state, _ := f.openAuth(t, interactiveAuth(), "")
	if st := f.pendingStatus(t, state); st != (dto.AuthorizationStatus{Status: dto.AuthStatusPending}) {
		t.Errorf("à espera = %+v", st)
	}
	// Consultar não gasta a autorização nem chama ninguém.
	before := len(f.recorded())
	for range 3 {
		f.pendingStatus(t, state)
	}
	if len(f.recorded()) != before {
		t.Errorf("consultar a pendência chamou os dublês: %q", f.recorded()[before:])
	}

	if _, err := f.svc.Paste(requestCtx(t), state, "http://127.0.0.1/cb?code=c0d1g0&state="+state); err != nil {
		t.Fatal(err)
	}
	st = f.pendingStatus(t, state)
	if st.Status != dto.AuthStatusCompleted || st.Error != "" || !sameTokenInfo(st.Token, freshTokenInfo()) {
		t.Errorf("concluída = %+v (token %+v)", st, st.Token)
	}
}

// A falha de uma autorização sai no idioma de quem consulta — o do contexto
// do pedido —, e não no de quem a concluiu.
func TestPendingInCallerLocale(t *testing.T) {
	f := newFixture(nil)
	state, _ := f.openAuth(t, interactiveAuth(), "")
	// Quem conclui é um navegador em espanhol.
	pasted, err := f.svc.Paste(i18n.WithLocale(requestCtx(t), i18n.Es), state, "http://127.0.0.1/cb?access_token=injetado&state="+state)
	if err != nil {
		t.Fatal(err)
	}
	const (
		es = "la redirección trajo un token ya emitido, pero este flujo solo acepta el código de autorización"
		en = "the redirect returned a token directly, but this flow only accepts the authorization code"
	)
	if pasted != (dto.AuthorizationStatus{Status: dto.AuthStatusFailed, Error: es}) {
		t.Errorf("a resposta de quem colou = %+v, quer a falha em espanhol", pasted)
	}
	for locale, want := range map[i18n.Locale]string{i18n.PtBR: msgTokenInjected, i18n.En: en, i18n.Es: es} {
		st, err := f.svc.Pending(i18n.WithLocale(requestCtx(t), locale), state)
		if err != nil || st != (dto.AuthorizationStatus{Status: dto.AuthStatusFailed, Error: want}) {
			t.Errorf("em %s = %+v, %v; quer a falha %q", locale, st, err, want)
		}
	}
	// Sem idioma no contexto, o português.
	if st := f.pendingStatus(t, state); st.Error != msgTokenInjected {
		t.Errorf("sem idioma = %q", st.Error)
	}
	// E colar de novo, em inglês, devolve o mesmo desfecho em inglês.
	again, err := f.svc.Paste(i18n.WithLocale(requestCtx(t), i18n.En), state, "qualquer coisa")
	if err != nil || again != (dto.AuthorizationStatus{Status: dto.AuthStatusFailed, Error: en}) {
		t.Errorf("colar de novo = %+v, %v", again, err)
	}
}

// Colar a URL de retorno, na ordem de sempre: o state que não existe; a
// autorização que já terminou (devolve o desfecho, sem olhar a URL); a URL
// que não é um retorno; a que é de outra autorização; e só então a troca.
// Nenhuma recusa gasta a autorização: a colagem certa, depois, ainda conclui.
func TestPasteRejectsInOrder(t *testing.T) {
	f := newFixture(nil)
	// O state vem antes da URL: a que não se lê nem é olhada.
	st, err := f.svc.Paste(requestCtx(t), "nao-existe", "::::")
	assertFailure(t, err, apperr.NotFound, msgNotFound)
	if st != (dto.AuthorizationStatus{}) {
		t.Errorf("não encontrada, e devolveu %+v", st)
	}
	if _, err := f.svc.Paste(requestCtx(t), "", "http://127.0.0.1/cb?code=c&state="); apperr.KindOf(err) != apperr.NotFound {
		t.Errorf("sem state = %v", err)
	}

	state, _ := f.openAuth(t, interactiveAuth(), "c1")
	before := f.recorded()
	rejections := []struct {
		name string
		url  string
		msg  string
	}{
		{"não é uma URL", "::::", "ler URL de retorno: não é uma URL de retorno de autorização"},
		{"vazia", "", msgMissingCodeOrToken},
		{"sem code nem token", "http://127.0.0.1/cb?state=" + state, msgMissingCodeOrToken},
		// A URL que não se lê vem antes do state: a que não traz nada e é de
		// outra autorização é recusada pelo que falta.
		{"sem code nem token, de outra autorização", "http://127.0.0.1/cb?state=outro", msgMissingCodeOrToken},
		{"de outra autorização", "http://127.0.0.1/cb?code=c&state=outro", msgStateMismatch},
		{"sem state", "http://127.0.0.1/cb?code=c", msgStateMismatch},
		{"o state com sobra", "http://127.0.0.1/cb?code=c&state=" + state + "x", msgStateMismatch},
		// A recusa do provedor também tem de ser desta autorização.
		{"a recusa do provedor a outra autorização", "http://127.0.0.1/cb?error=access_denied&state=outro", msgStateMismatch},
		{"a recusa do provedor sem state", "http://127.0.0.1/cb?error=access_denied", msgStateMismatch},
		{"o token de outra autorização", "http://127.0.0.1/cb#access_token=abc&state=outro", msgStateMismatch},
	}
	for _, r := range rejections {
		t.Run(r.name, func(t *testing.T) {
			st, err := f.svc.Paste(requestCtx(t), state, r.url)
			assertFailure(t, err, apperr.InvalidInput, r.msg)
			if st != (dto.AuthorizationStatus{}) {
				t.Errorf("recusada, e devolveu %+v", st)
			}
			if x := f.svc.authorizations.list[0]; x.exchanging || x.stateLabel != dto.AuthStatusPending {
				t.Errorf("a recusa gastou a autorização: %+v", x)
			}
		})
	}
	assertCalls(t, f.callLog, before...)

	// A colagem certa ainda conclui.
	st, err = f.svc.Paste(requestCtx(t), state, "  http://127.0.0.1/cb?code=c0d1g0&state="+state+"\n")
	if err != nil || st.Status != dto.AuthStatusCompleted || !sameTokenInfo(st.Token, freshTokenInfo()) {
		t.Fatalf("a colagem certa = %+v, %v", st, err)
	}
	exchanges := f.recorded()[len(before):]
	if len(exchanges) != 1 || exchanges[0] != "Exchange [c1] grant=authorization_code_with_pkce token=https://provedor.test/token cliente=cliente code=c0d1g0 com verifier redirect="+resquiCallbackURL {
		t.Errorf("a troca foi %q", exchanges)
	}

	// Terminada, colar de novo devolve o desfecho, com qualquer URL — a que
	// não se lê, a de outra autorização —, e não troca mais nada.
	for _, rawURL := range []string{"::::", "", "http://127.0.0.1/cb?code=outro&state=outro", "http://127.0.0.1/cb?code=outro&state=" + state} {
		st, err := f.svc.Paste(requestCtx(t), state, rawURL)
		if err != nil || st.Status != dto.AuthStatusCompleted || !sameTokenInfo(st.Token, freshTokenInfo()) {
			t.Errorf("colar %q na concluída = %+v, %v", rawURL, st, err)
		}
	}
	if n := len(f.recorded()) - len(before); n != 1 {
		t.Errorf("%d chamadas ao gerente depois de concluída, quer só a da troca", n)
	}
}

// A recusa da URL que não é um retorno sai no idioma de quem colou, com as
// traduções do auth.
func TestPasteRejectionsLocalized(t *testing.T) {
	f := newFixture(nil)
	state, _ := f.openAuth(t, interactiveAuth(), "")
	_, err := f.svc.Paste(requestCtx(t), state, "http://127.0.0.1/cb")
	if got, want := i18n.Localize(err, i18n.En), "read redirect URL: it has neither code nor token"; got != want {
		t.Errorf("em inglês = %q, quer %q", got, want)
	}
	_, err = f.svc.Paste(requestCtx(t), state, "http://127.0.0.1/cb?code=c&state=outro")
	for locale, want := range map[i18n.Locale]string{
		i18n.En: "the pasted URL is not the redirect of this authorization (the state does not match)",
		i18n.Es: "la URL pegada no es la redirección de esta autorización (el state no coincide)",
	} {
		if got := i18n.Localize(err, locale); got != want {
			t.Errorf("em %s = %q, quer %q", locale, got, want)
		}
	}
}

// O que cada retorno faz com a autorização, pelas duas portas — a URL colada
// e a rota de retorno: o code é trocado no servidor; o token do fluxo
// implícito é guardado como veio; a recusa do provedor e o token pronto num
// fluxo de código terminam em falha, sem chamar o gerente; e a troca que
// falha fica registrada na autorização e no log.
func TestRedirectFinishesAuthorization(t *testing.T) {
	noNetwork := errors.New("sem rede")
	cases := []struct {
		name         string
		auth         collection.Auth
		collectionID string
		// redirect é o que vem depois de "?" ou "#" na URL, sem o state.
		redirect string
		failures map[string]error
		outcome  CallbackOutcome
		status   string
		errMsg   string // a falha registrada, em português
		// call é a que o gerente recebe; vazia é nenhuma.
		call string
		// warnings é quantos registros o log ganha.
		warnings int
	}{
		{
			name: "o code é trocado", auth: interactiveAuth(), collectionID: "c1", redirect: "?code=c0d1g0",
			outcome: OutcomeCompleted, status: dto.AuthStatusCompleted,
			call: "Exchange [c1] grant=authorization_code_with_pkce token=https://provedor.test/token cliente=cliente code=c0d1g0 com verifier redirect=" + resquiCallbackURL,
		},
		{
			name: "o code de uma autorização avulsa", auth: interactiveAuth(), redirect: "?code=c0d1g0",
			outcome: OutcomeCompleted, status: dto.AuthStatusCompleted,
			call: "Exchange [] grant=authorization_code_with_pkce token=https://provedor.test/token cliente=cliente code=c0d1g0 com verifier redirect=" + resquiCallbackURL,
		},
		{
			name: "a troca falha", auth: interactiveAuth(), collectionID: "c1", redirect: "?code=c0d1g0", failures: map[string]error{"Exchange": noNetwork},
			outcome: OutcomeFailed, status: dto.AuthStatusFailed, errMsg: "sem rede",
			call:     "Exchange [c1] grant=authorization_code_with_pkce token=https://provedor.test/token cliente=cliente code=c0d1g0 com verifier redirect=" + resquiCallbackURL,
			warnings: 1,
		},
		{
			name: "o provedor recusa", auth: interactiveAuth(), redirect: "?error=access_denied&error_description=nao+quis",
			outcome: OutcomeFailed, status: dto.AuthStatusFailed, errMsg: "servidor de autorização recusou o pedido (access_denied): nao quis",
		},
		{
			// A injeção de token: quem montou a URL sabe o state, e não pode
			// entregar um token que não veio da troca.
			name: "um token pronto num fluxo de código", auth: interactiveAuth(), redirect: "?access_token=injetado&token_type=bearer",
			outcome: OutcomeFailed, status: dto.AuthStatusFailed, errMsg: msgTokenInjected,
		},
		{
			name: "um token pronto, no fragmento, num fluxo de código", auth: interactiveAuth(), redirect: "#access_token=injetado&token_type=bearer",
			outcome: OutcomeFailed, status: dto.AuthStatusFailed, errMsg: msgTokenInjected,
		},
		{
			// Só o fluxo implícito recebe o token pronto: o de código sem PKCE
			// no nome é de código do mesmo jeito.
			name:     "um token pronto num fluxo de código simples",
			auth:     makeAuth(auth.GrantAuthorizationCode, "authUrl", "https://provedor.test/authorize", "accessTokenUrl", "https://provedor.test/token"),
			redirect: "?access_token=injetado&token_type=bearer",
			outcome:  OutcomeFailed, status: dto.AuthStatusFailed, errMsg: msgTokenInjected,
		},
		{
			name: "o token do fluxo implícito é guardado", auth: implicitAuth(), collectionID: "c1", redirect: "#access_token=do-fragmento&token_type=bearer&expires_in=60",
			outcome: OutcomeCompleted, status: dto.AuthStatusCompleted,
			call: "Save [c1] grant=implicit token= cliente=cliente acesso=do-fragmento tipo=bearer",
		},
		{
			name: "guardar o token do fluxo implícito falha", auth: implicitAuth(), redirect: "#access_token=do-fragmento&token_type=bearer", failures: map[string]error{"Save": noNetwork},
			outcome: OutcomeFailed, status: dto.AuthStatusFailed, errMsg: "sem rede",
			call:     "Save [] grant=implicit token= cliente=cliente acesso=do-fragmento tipo=bearer",
			warnings: 1,
		},
		{
			// No fluxo implícito, um code não tem o que fazer: o gerente é
			// quem recusa a troca.
			name: "um code no fluxo implícito vai para a troca", auth: implicitAuth(), redirect: "?code=c0d1g0",
			outcome: OutcomeCompleted, status: dto.AuthStatusCompleted,
			call: "Exchange [] grant=implicit token= cliente=cliente code=c0d1g0 sem verifier redirect=" + resquiCallbackURL,
		},
	}
	entryPoints := map[string]func(*testing.T, *testFixture, string, string) CallbackOutcome{
		// O navegador não manda o fragmento ao servidor: pela rota de retorno
		// o caso com "#" só chega num pedido escrito à mão. O serviço lê a
		// URL do mesmo jeito pelas duas portas.
		"rota de retorno": func(t *testing.T, f *testFixture, state, redirect string) CallbackOutcome {
			outcome, err := f.svc.Callback(requestCtx(t), state, "/oauth2/callback"+redirect+"&state="+state)
			if err != nil {
				t.Fatalf("Callback devolveu erro: %v", err)
			}
			return outcome
		},
		"URL colada": func(t *testing.T, f *testFixture, state, redirect string) CallbackOutcome {
			st, err := f.svc.Paste(requestCtx(t), state, "http://127.0.0.1/cb"+redirect+"&state="+state)
			if err != nil {
				t.Fatalf("Paste devolveu erro: %v", err)
			}
			// A colagem devolve a situação: o desfecho é o que ela diz.
			if st != f.pendingStatus(t, state) {
				t.Errorf("a colagem devolveu %+v, e a pendência diz %+v", st, f.pendingStatus(t, state))
			}
			if st.Status == dto.AuthStatusCompleted {
				return OutcomeCompleted
			}
			return OutcomeFailed
		},
	}
	for entry, submit := range entryPoints {
		for _, tc := range cases {
			t.Run(entry+"/"+tc.name, func(t *testing.T) {
				f := newFixture(tc.failures)
				state, _ := f.openAuth(t, tc.auth, tc.collectionID)
				before := len(f.recorded())

				if got := submit(t, f, state, tc.redirect); got != tc.outcome {
					t.Errorf("desfecho = %d, quer %d", got, tc.outcome)
				}
				st := f.pendingStatus(t, state)
				if st.Status != tc.status || st.Error != tc.errMsg || (st.Token != nil) != (tc.status == dto.AuthStatusCompleted) {
					t.Errorf("situação = %+v, quer %s com a falha %q", st, tc.status, tc.errMsg)
				}
				var want []string
				if tc.call != "" {
					want = []string{tc.call}
				}
				if got := f.recorded()[before:]; fmt.Sprint(got) != fmt.Sprint(want) {
					t.Errorf("o gerente recebeu %q, quer %q", got, want)
				}
				if got := strings.Count(f.log.String(), "\n"); got != tc.warnings {
					t.Errorf("%d registros no log, quer %d:\n%s", got, tc.warnings, f.log.String())
				}
				// O aviso inteiro: o nível, o texto e a causa, e mais nada — nem
				// o code, nem o state.
				if tc.warnings == 1 && !exchangeLogPattern.MatchString(f.log.String()) {
					t.Errorf("registro = %s", f.log.String())
				}
			})
		}
	}
}

// O token do fluxo implícito é guardado com o que a URL trouxe: o tipo, o
// escopo e a validade contada de agora — pela URL colada e pela rota de
// retorno (aonde o fragmento só chega num pedido escrito à mão).
func TestImplicitTokenExpiryStartsNow(t *testing.T) {
	const fragment = "#access_token=do-fragmento&token_type=bearer&scope=leitura&expires_in=60&state="
	entryPoints := map[string]func(*testFixture, string) error{
		"URL colada": func(f *testFixture, state string) error {
			_, err := f.svc.Paste(requestCtx(t), state, "http://127.0.0.1/cb"+fragment+state)
			return err
		},
		"rota de retorno": func(f *testFixture, state string) error {
			_, err := f.svc.Callback(requestCtx(t), state, "/oauth2/callback?"+fragment+state)
			return err
		},
	}
	for entry, submit := range entryPoints {
		t.Run(entry, func(t *testing.T) {
			f := newFixture(nil)
			state, _ := f.openAuth(t, implicitAuth(), "")
			before := time.Now()
			err := submit(f, state)
			after := time.Now()
			st := f.pendingStatus(t, state)
			if err != nil || st.Status != dto.AuthStatusCompleted || st.Token == nil {
				t.Fatalf("situação = %+v, %v", st, err)
			}
			info := st.Token
			if info.TokenType != "bearer" || info.Scope != "leitura" || info.HasRefreshToken || info.ExpiresAt == nil {
				t.Fatalf("token = %+v", info)
			}
			if info.ObtainedAt.Before(before.Add(-time.Second)) || info.ObtainedAt.After(after) || info.ObtainedAt.Location() != time.UTC {
				t.Errorf("obtido em %v, quer agora (entre %v e %v), em UTC", info.ObtainedAt, before, after)
			}
			if got := info.ExpiresAt.Sub(info.ObtainedAt); got != time.Minute {
				t.Errorf("vale por %v, quer 1 min", got)
			}
		})
	}
}

// O zero do desfecho é a recusa: quem devolver um desfecho sem dizer qual não
// diz, com isso, que a autorização foi concluída. E os quatro são diferentes.
func TestZeroOutcomeIsUnrecognized(t *testing.T) {
	var zero CallbackOutcome
	if zero != OutcomeUnrecognized {
		t.Errorf("o zero do desfecho é %d, quer o não reconhecido (%d)", zero, OutcomeUnrecognized)
	}
	seen := map[CallbackOutcome]bool{}
	for _, o := range []CallbackOutcome{OutcomeUnrecognized, OutcomeIncomplete, OutcomeFailed, OutcomeCompleted} {
		if seen[o] {
			t.Errorf("o desfecho %d aparece duas vezes", o)
		}
		seen[o] = true
	}
}

// O retorno que a rota não reconhece: o state que não existe, o vazio, o de
// uma autorização que já terminou (bem ou mal) e o da vencida. Nada é trocado.
func TestCallbackUnrecognized(t *testing.T) {
	f := newFixture(nil)
	check := func(name, state, rawURL string) {
		t.Helper()
		before := len(f.recorded())
		outcome, err := f.svc.Callback(requestCtx(t), state, rawURL)
		if err != nil || outcome != OutcomeUnrecognized {
			t.Errorf("%s = %d, %v; quer não reconhecido", name, outcome, err)
		}
		if got := f.recorded()[before:]; len(got) != 0 {
			t.Errorf("%s: o gerente foi chamado: %q", name, got)
		}
	}
	check("o state que não existe", "nao-existe", "/oauth2/callback?code=c&state=nao-existe")
	check("sem state", "", "/oauth2/callback?code=c")
	check("sem nada", "", "/oauth2/callback")

	// O state vale uma vez: concluída, o retorno repetido não troca nada.
	state, _ := f.openAuth(t, interactiveAuth(), "")
	callbackURL := "/oauth2/callback?code=c0d1g0&state=" + state
	if outcome, _ := f.svc.Callback(requestCtx(t), state, callbackURL); outcome != OutcomeCompleted {
		t.Fatalf("o primeiro retorno = %d", outcome)
	}
	check("o retorno repetido", state, callbackURL)

	// A que falhou também não volta a valer.
	failed, _ := f.openAuth(t, interactiveAuth(), "")
	if outcome, _ := f.svc.Callback(requestCtx(t), failed, "/oauth2/callback?error=access_denied&state="+failed); outcome != OutcomeFailed {
		t.Fatalf("a recusa do provedor = %d", outcome)
	}
	check("o retorno depois da recusa", failed, "/oauth2/callback?code=c&state="+failed)

	// E a vencida.
	expired, _ := f.openAuth(t, interactiveAuth(), "")
	now := time.Now().Add(authorizationTTL + time.Second)
	f.svc.authorizations.now = func() time.Time { return now }
	check("o retorno da vencida", expired, "/oauth2/callback?code=c&state="+expired)
}

// O retorno sem code nem erro (o fluxo implícito, cujo token ficou no
// fragmento, que o navegador não manda) é incompleto e não gasta a
// autorização: a pessoa ainda pode colar a URL.
func TestIncompleteCallbackDoesNotConsumeAuthorization(t *testing.T) {
	f := newFixture(nil)
	state, _ := f.openAuth(t, implicitAuth(), "")
	before := len(f.recorded())
	incomplete := []string{
		"/oauth2/callback?state=" + state,
		"/oauth2/callback?state=" + state + "&code=",
		// Longa demais para ser um retorno: o auth nem a lê.
		"/oauth2/callback?state=" + state + "&code=" + strings.Repeat("c", 16<<10),
	}
	for _, rawURL := range incomplete {
		outcome, err := f.svc.Callback(requestCtx(t), state, rawURL)
		if err != nil || outcome != OutcomeIncomplete {
			t.Errorf("%.60s = %d, %v; quer incompleto", rawURL, outcome, err)
		}
	}
	if x := f.svc.authorizations.list[0]; x.exchanging || x.stateLabel != dto.AuthStatusPending {
		t.Errorf("o retorno incompleto gastou a autorização: %+v", x)
	}
	if got := f.recorded()[before:]; len(got) != 0 {
		t.Errorf("o gerente foi chamado: %q", got)
	}
	// A URL colada, com o fragmento, conclui.
	st, err := f.svc.Paste(requestCtx(t), state, "http://127.0.0.1:7117/oauth2/callback?state="+state+"#access_token=do-fragmento&token_type=bearer")
	if err != nil || st.Status != dto.AuthStatusCompleted {
		t.Errorf("colar depois do retorno incompleto = %+v, %v", st, err)
	}
}

// Na rota de retorno, a autorização é a do state que quem atende leu da
// consulta; o state que a URL inteira repete não é conferido de novo — é o
// mesmo, por construção.
func TestCallbackUsesProvidedState(t *testing.T) {
	f := newFixture(nil)
	state, _ := f.openAuth(t, interactiveAuth(), "")
	other, _ := f.openAuth(t, interactiveAuth(), "")
	outcome, err := f.svc.Callback(requestCtx(t), state, "/oauth2/callback?code=c0d1g0&state="+other)
	if err != nil || outcome != OutcomeCompleted {
		t.Fatalf("desfecho = %d, %v", outcome, err)
	}
	if st := f.pendingStatus(t, state); st.Status != dto.AuthStatusCompleted {
		t.Errorf("a autorização do state recebido = %+v", st)
	}
	if st := f.pendingStatus(t, other); st.Status != dto.AuthStatusPending {
		t.Errorf("a outra autorização = %+v, quer intocada", st)
	}
}

// Dois retornos com o mesmo state ao mesmo tempo: só o primeiro troca. O
// segundo, que chega com a troca em curso, não troca nada — pela rota de
// retorno é "não concluída" (a autorização ainda não tem desfecho a mostrar),
// e pela colagem é a situação de agora, pendente.
func TestConcurrentCallbacksExchangeOnce(t *testing.T) {
	f := newFixture(nil)
	state, _ := f.openAuth(t, interactiveAuth(), "")
	inExchange, release := make(chan struct{}), make(chan struct{})
	// Só a primeira troca é segurada: uma segunda, que não pode existir,
	// passa direto, e o teste a conta no fim sem esperar nada.
	var firstOnce sync.Once
	f.manager.onExchange = func() {
		firstOnce.Do(func() {
			close(inExchange)
			<-release
		})
	}
	callbackURL := "/oauth2/callback?code=c0d1g0&state=" + state

	first := make(chan CallbackOutcome, 1)
	go func() {
		outcome, _ := f.svc.Callback(requestCtx(t), state, callbackURL)
		first <- outcome
	}()
	select {
	case <-inExchange:
	case <-time.After(10 * time.Second):
		t.Fatal("o primeiro retorno não chegou à troca")
	}

	// Com a troca do primeiro em curso.
	if outcome, err := f.svc.Callback(requestCtx(t), state, callbackURL); err != nil || outcome != OutcomeFailed {
		t.Errorf("o segundo retorno, com a troca em curso = %d, %v; quer não concluído", outcome, err)
	}
	if st, err := f.svc.Paste(requestCtx(t), state, "http://127.0.0.1/cb?code=outro&state="+state); err != nil || st != (dto.AuthorizationStatus{Status: dto.AuthStatusPending}) {
		t.Errorf("colar com a troca em curso = %+v, %v; quer pendente", st, err)
	}

	close(release)
	select {
	case outcome := <-first:
		if outcome != OutcomeCompleted {
			t.Errorf("o primeiro retorno = %d, quer concluído", outcome)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("o primeiro retorno não voltou")
	}
	exchanges := 0
	for _, call := range f.recorded() {
		if strings.HasPrefix(call, "Exchange ") {
			exchanges++
		}
	}
	if exchanges != 1 {
		t.Errorf("%d trocas, quer 1: %q", exchanges, f.recorded())
	}
}

// A troca que passa do fim da validade perde o desfecho — a autorização já
// saiu da lista —, e nada quebra: o retorno não foi concluído, e a pendência
// não existe mais.
func TestExchangeFinishingAfterTTL(t *testing.T) {
	f := newFixture(nil)
	state, _ := f.openAuth(t, interactiveAuth(), "")
	f.manager.onExchange = func() {
		now := time.Now().Add(authorizationTTL + time.Second)
		f.svc.authorizations.now = func() time.Time { return now }
	}
	outcome, err := f.svc.Callback(requestCtx(t), state, "/oauth2/callback?code=c0d1g0&state="+state)
	if err != nil || outcome != OutcomeFailed {
		t.Errorf("desfecho = %d, %v; quer não concluído", outcome, err)
	}
	if _, err := f.svc.Pending(requestCtx(t), state); apperr.KindOf(err) != apperr.NotFound {
		t.Errorf("a pendência da vencida = %v, quer não encontrada", err)
	}

	// Pela colagem é igual: a resposta é a situação relida depois da troca, e
	// a da autorização que já saiu da lista é a vazia — sem erro.
	f = newFixture(nil)
	state, _ = f.openAuth(t, interactiveAuth(), "")
	f.manager.onExchange = func() {
		now := time.Now().Add(authorizationTTL + time.Second)
		f.svc.authorizations.now = func() time.Time { return now }
	}
	st, err := f.svc.Paste(requestCtx(t), state, "http://127.0.0.1/cb?code=c0d1g0&state="+state)
	if err != nil || st != (dto.AuthorizationStatus{}) {
		t.Errorf("colar com a troca que passou da validade = %+v, %v; quer a situação vazia", st, err)
	}
}
