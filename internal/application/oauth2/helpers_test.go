package oauth2

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/auth"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/shared"
	"github.com/lasfh/resqui/internal/domain/variable"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

// callerMarkKey é a chave de um valor que só o contexto entregue à
// operação leva, e tudo o que sai dele (o idioma do pedido viaja assim).
type callerMarkKey struct{}

// callLog é o que os dublês de um teste dividem: as chamadas que receberam, na
// ordem em que vieram — do repositório e do gerente de tokens, e é isso que
// deixa conferir a ordem entre os dois —, a falha combinada para cada método
// e como estava o contexto de cada chamada. Tem trava: há teste que chama o
// serviço de duas goroutines.
type callLog struct {
	mu sync.Mutex
	// failures é o erro que cada método devolve, pelo nome do método.
	failures map[string]error
	// calls é o que o serviço pediu: "Método argumentos".
	calls []string
	// contexts é como chegou o contexto de cada chamada, na ordem de
	// calls: "Método: vale" ou "Método: caiu", com o que mais houver a
	// dizer dele (ver describeContext).
	contexts []string
}

// describeContext descreve um contexto como os testes o conferem: se ainda
// vale, se saiu do de quem pediu (leva a marca dele) e se tem prazo — o da
// troca do code, ou outro.
func describeContext(ctx context.Context) string {
	state := "vale"
	if ctx.Err() != nil {
		state = "caiu"
	}
	if ctx.Value(callerMarkKey{}) == nil {
		state += ", e não saiu do contexto de quem pediu"
	}
	if deadline, ok := ctx.Deadline(); ok {
		// O prazo da troca acabou de ser contado: falta quase todo ele.
		if rem := time.Until(deadline); rem > exchangeTimeout-10*time.Second && rem <= exchangeTimeout {
			state += ", com o prazo da troca"
		} else {
			state += fmt.Sprintf(", com outro prazo (%s)", rem.Round(time.Second))
		}
	}
	return state
}

// record guarda a chamada, com o estado do contexto dela, e devolve a falha
// combinada para o método (a primeira palavra), se houver.
func (l *callLog) record(ctx context.Context, format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	method, _, _ := strings.Cut(call, " ")
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls = append(l.calls, call)
	l.contexts = append(l.contexts, method+": "+describeContext(ctx))
	return l.failures[method]
}

// recorded devolve uma cópia das chamadas anotadas até agora.
func (l *callLog) recorded() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.calls)
}

// seenContexts devolve uma cópia do estado dos contextos anotados até agora.
func (l *callLog) seenContexts() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.contexts)
}

// fakeRepo é o oauth2Repo dos testes. Tem a coleção c1 — da
// pessoa, ou de um agente quando fromAgent —, o ambiente e1, que é dela, o
// ambiente e2, de outra coleção, e as globais. A variável base existe nos
// três lugares, com um valor em cada: é por ela que os testes veem de onde
// veio o valor resolvido. A coleção tem ainda a variável fluxo, com o nome
// de um fluxo (o de senha): é por ela que se vê que o próprio grant_type é
// resolvido.
type fakeRepo struct {
	*callLog
	// fromAgent faz de c1 uma coleção criada por um agente: não confiável.
	fromAgent bool
}

// GetCollection devolve a coleção c1, ou shared.ErrNotFound para outro id.
func (r *fakeRepo) GetCollection(ctx context.Context, id string) (*collection.Collection, error) {
	if err := r.record(ctx, "GetCollection %s", id); err != nil {
		return nil, err
	}
	if id != "c1" {
		return nil, shared.ErrNotFound
	}
	c := &collection.Collection{ID: "c1", Name: "Loja", Variables: []shared.KeyValue{
		{Key: "base", Value: "https://colecao.test", Enabled: true},
		{Key: "cliente", Value: "da-colecao", Enabled: true},
		{Key: "fluxo", Value: auth.GrantPassword, Enabled: true},
	}}
	if r.fromAgent {
		c.Origin = collection.OriginMCP
	}
	return c, nil
}

// GetEnvironment devolve e1 (c1), e2 (outra coleção) ou shared.ErrNotFound.
func (r *fakeRepo) GetEnvironment(ctx context.Context, id string) (*environment.Environment, error) {
	if err := r.record(ctx, "GetEnvironment %s", id); err != nil {
		return nil, err
	}
	switch id {
	case "e1":
		return &environment.Environment{ID: "e1", CollectionID: "c1", Name: "dev", Variables: []shared.KeyValue{
			{Key: "base", Value: "https://ambiente.test", Enabled: true},
		}}, nil
	case "e2":
		return &environment.Environment{ID: "e2", CollectionID: "c2", Name: "de outra"}, nil
	}
	return nil, shared.ErrNotFound
}

// GetGlobals devolve as globais: a base delas e um segredo que só elas têm.
func (r *fakeRepo) GetGlobals(ctx context.Context) (environment.Globals, error) {
	if err := r.record(ctx, "GetGlobals"); err != nil {
		return environment.Globals{}, err
	}
	return environment.Globals{Variables: []shared.KeyValue{
		{Key: "base", Value: "https://globais.test", Enabled: true},
		{Key: "segredo", Value: "das-globais", Enabled: true},
	}}, nil
}

// summarizeConfig escreve o que os testes conferem de uma configuração já
// resolvida: o fluxo, a URL de token, o cliente e, quando há, o segredo do
// cliente, o rótulo do token e o usuário e a senha do fluxo de senha.
func summarizeConfig(cfg auth.OAuth2Config) string {
	s := fmt.Sprintf("grant=%s token=%s cliente=%s", cfg.GrantType, cfg.TokenURL, cfg.ClientID)
	if !cfg.ClientSecret.IsZero() {
		s += " segredo=" + cfg.ClientSecret.Reveal()
	}
	if cfg.TokenName != "" {
		s += " nome=" + cfg.TokenName
	}
	if cfg.Username != "" {
		s += " usuario=" + cfg.Username
	}
	if !cfg.Password.IsZero() {
		s += " senha=" + cfg.Password.Reveal()
	}
	return s
}

// fakeTokenManager é o tokenManager dos testes (e o sourceTokenManager): faz
// as vezes do auth.TokenManager sem banco e sem rede. Devolve o token
// guardado, ou o que o provedor daria, e anota no diário cada chamada que
// recebe — com a coleção que o contexto traz marcada, entre colchetes, e a
// configuração resolvida.
type fakeTokenManager struct {
	*callLog
	// stored é o token guardado, para qualquer configuração; nil é nenhum.
	stored *auth.Token
	// next é o que o provedor daria: o que Token devolve nos fluxos sem
	// navegador quando não há guardado, e o que Refresh e Exchange devolvem.
	next auth.Token
	// onExchange, se houver, roda dentro de Exchange antes de ele responder: é
	// por onde um teste segura a troca no meio.
	onExchange func()
}

// Stored devolve o guardado, se houver.
func (m *fakeTokenManager) Stored(ctx context.Context, cfg auth.OAuth2Config) (auth.Token, bool, error) {
	if err := m.record(ctx, "Stored [%s] %s", TokenCollectionFromContext(ctx), summarizeConfig(cfg)); err != nil {
		return auth.Token{}, false, err
	}
	if m.stored == nil {
		return auth.Token{}, false, nil
	}
	return *m.stored, true, nil
}

// Token devolve o guardado; sem ele, o next nos fluxos sem navegador e
// auth.ErrInteractionRequired nos outros, como o gerente de verdade.
func (m *fakeTokenManager) Token(ctx context.Context, cfg auth.OAuth2Config) (auth.Token, error) {
	if err := m.record(ctx, "Token [%s] %s", TokenCollectionFromContext(ctx), summarizeConfig(cfg)); err != nil {
		return auth.Token{}, err
	}
	switch {
	case m.stored != nil:
		return *m.stored, nil
	case cfg.Interactive():
		return auth.Token{}, auth.ErrInteractionRequired
	}
	return m.next, nil
}

// Refresh devolve o next.
func (m *fakeTokenManager) Refresh(ctx context.Context, cfg auth.OAuth2Config) (auth.Token, error) {
	if err := m.record(ctx, "Refresh [%s] %s", TokenCollectionFromContext(ctx), summarizeConfig(cfg)); err != nil {
		return auth.Token{}, err
	}
	return m.next, nil
}

// Forget anota o pedido de apagar.
func (m *fakeTokenManager) Forget(ctx context.Context, cfg auth.OAuth2Config) error {
	return m.record(ctx, "Forget [%s] %s", TokenCollectionFromContext(ctx), summarizeConfig(cfg))
}

// Save anota o token que recebeu para guardar, pelo valor e pelo tipo.
func (m *fakeTokenManager) Save(ctx context.Context, cfg auth.OAuth2Config, t auth.Token) error {
	return m.record(ctx, "Save [%s] %s acesso=%s tipo=%s", TokenCollectionFromContext(ctx), summarizeConfig(cfg), t.AccessToken.Reveal(), t.TokenType)
}

// Exchange anota o code, se veio o verifier e o redirect da troca, e devolve
// o next.
func (m *fakeTokenManager) Exchange(ctx context.Context, cfg auth.OAuth2Config, code string, verifier auth.Secret, redirectURI string) (auth.Token, error) {
	withVerifier := "com verifier"
	if verifier.IsZero() {
		withVerifier = "sem verifier"
	}
	err := m.record(ctx, "Exchange [%s] %s code=%s %s redirect=%s", TokenCollectionFromContext(ctx), summarizeConfig(cfg), code, withVerifier, redirectURI)
	if m.onExchange != nil {
		m.onExchange()
	}
	if err != nil {
		return auth.Token{}, err
	}
	return m.next, nil
}

// Cached devolve o guardado, se houver: é o que a TokenSource usa.
func (m *fakeTokenManager) Cached(ctx context.Context, cfg auth.OAuth2Config) (auth.Token, bool, error) {
	if err := m.record(ctx, "Cached [%s] %s", TokenCollectionFromContext(ctx), summarizeConfig(cfg)); err != nil {
		return auth.Token{}, false, err
	}
	if m.stored == nil {
		return auth.Token{}, false, nil
	}
	return *m.stored, true, nil
}

// Os valores fixos dos testes.
const (
	// resquiCallbackURL é o endereço da rota de retorno que o handler entregaria.
	resquiCallbackURL = "http://127.0.0.1:7117/oauth2/callback"
	// freshTokenValue é o valor do token que o provedor de mentira dá. Nenhuma
	// resposta do serviço pode trazê-lo.
	freshTokenValue = "acesso-novo-0123456789"
	// storedTokenValue é o valor do token que o gerente de mentira tem guardado.
	storedTokenValue = "acesso-guardado-0123456789"
	// dynamicTimestamp é a hora (em segundos desde 1970) do gerador de
	// variáveis dinâmicas que o serviço dos testes recebe: com ela, o
	// {{$timestamp}} resolvido tem valor certo, e os testes veem que o gerador
	// usado é o que o serviço recebeu.
	dynamicTimestamp = 1798020000
)

// obtainedAt é quando os tokens dos testes foram obtidos, num fuso que não é o
// UTC: as datas saem em UTC na resposta.
var obtainedAt = time.Date(2026, 12, 23, 7, 0, 0, 0, time.FixedZone("BRT", -3*60*60))

// providerToken devolve o token que o provedor de mentira dá: com validade de
// uma hora, escopo e refresh token.
func providerToken() auth.Token {
	return auth.Token{
		AccessToken: auth.NewSecret(freshTokenValue), RefreshToken: auth.NewSecret("refresh-novo"),
		TokenType: "Bearer", Scope: "leitura", ObtainedAt: obtainedAt, ExpiresAt: obtainedAt.Add(time.Hour),
	}
}

// storedToken devolve o token que o gerente de mentira tem guardado: sem
// validade informada, sem escopo e sem refresh token.
func storedToken() *auth.Token {
	return &auth.Token{AccessToken: auth.NewSecret(storedTokenValue), TokenType: "bearer", ObtainedAt: obtainedAt}
}

// freshTokenInfo é o que as respostas contam do token do provedor de mentira.
func freshTokenInfo() dto.TokenInfo {
	expires := obtainedAt.Add(time.Hour).UTC()
	return dto.TokenInfo{TokenType: "Bearer", Scope: "leitura", ExpiresAt: &expires, ObtainedAt: obtainedAt.UTC(), HasRefreshToken: true}
}

// storedTokenInfo é o que as respostas contam do token guardado.
func storedTokenInfo() dto.TokenInfo {
	return dto.TokenInfo{TokenType: "bearer", ObtainedAt: obtainedAt.UTC()}
}

// sameTokenInfo diz se got conta o mesmo que want: os campos, com as datas
// comparadas como instantes e pelo fuso (têm de estar em UTC).
func sameTokenInfo(got *dto.TokenInfo, want dto.TokenInfo) bool {
	if got == nil || got.TokenType != want.TokenType || got.Scope != want.Scope || got.HasRefreshToken != want.HasRefreshToken {
		return false
	}
	if !got.ObtainedAt.Equal(want.ObtainedAt) || got.ObtainedAt.Location() != time.UTC {
		return false
	}
	if (got.ExpiresAt == nil) != (want.ExpiresAt == nil) {
		return false
	}
	return got.ExpiresAt == nil || (got.ExpiresAt.Equal(*want.ExpiresAt) && got.ExpiresAt.Location() == time.UTC)
}

// makeAuth devolve uma autenticação OAuth 2.0 com o fluxo e os parâmetros
// dados (pares chave, valor), além do cliente de sempre.
func makeAuth(grant string, pairs ...string) collection.Auth {
	params := map[string]string{"grant_type": grant, "clientId": "cliente"}
	for i := 0; i+1 < len(pairs); i += 2 {
		params[pairs[i]] = pairs[i+1]
	}
	return collection.Auth{Type: collection.AuthOAuth2, Params: params}
}

// nonInteractiveAuth é a autenticação do fluxo client_credentials, com a URL de
// token escrita com a variável base.
func nonInteractiveAuth() collection.Auth {
	return makeAuth(auth.GrantClientCredentials, "accessTokenUrl", "{{base}}/token", "clientSecret", "s3gr3do")
}

// interactiveAuth é a autenticação do fluxo de código com PKCE.
func interactiveAuth(pairs ...string) collection.Auth {
	base := []string{"authUrl", "https://provedor.test/authorize", "accessTokenUrl", "https://provedor.test/token"}
	return makeAuth(auth.GrantAuthorizationCodePKCE, append(base, pairs...)...)
}

// implicitAuth é a autenticação do fluxo implícito, que não tem URL de token.
func implicitAuth() collection.Auth {
	return makeAuth(auth.GrantImplicit, "authUrl", "https://provedor.test/authorize")
}

// testFixture é um serviço montado sobre os dublês, com o diário e o log que eles
// escrevem.
type testFixture struct {
	svc *Service
	*callLog
	repo    *fakeRepo
	manager *fakeTokenManager
	// log é o que o serviço registrou.
	log *bytes.Buffer
}

// newFixture monta o serviço sobre um repositório e um gerente de mentira
// que dividem o diário, um gerador de dinâmicas com o relógio parado em
// dynamicTimestamp e um log que o teste lê. failures é o erro de cada
// método, dos dois dublês.
func newFixture(failures map[string]error) *testFixture {
	log := &callLog{failures: failures}
	f := &testFixture{
		callLog: log, repo: &fakeRepo{callLog: log},
		manager: &fakeTokenManager{callLog: log, next: providerToken()}, log: &bytes.Buffer{},
	}
	dynamic := &variable.Generator{Now: func() time.Time { return time.Unix(dynamicTimestamp, 0) }}
	f.svc = NewService(f.repo, f.manager, dynamic, slog.New(slog.NewTextHandler(f.log, nil)))
	return f
}

// requestCtx devolve o contexto de quem pede uma operação: o do teste, com a
// marca que os dublês procuram.
func requestCtx(t *testing.T) context.Context {
	t.Helper()
	return context.WithValue(t.Context(), callerMarkKey{}, t.Name())
}

// openAuth abre uma autorização com navegador para a autenticação a, fora de
// coleção ou na coleção dada, e devolve o state e a URL dela.
func (f *testFixture) openAuth(t *testing.T, a collection.Auth, collectionID string) (state, url string) {
	t.Helper()
	got, err := f.svc.Token(requestCtx(t), dto.OAuth2Payload{Auth: a, CollectionID: collectionID}, resquiCallbackURL)
	if err != nil || got.State == "" || got.AuthURL == "" || got.Token != nil {
		t.Fatalf("abrir a autorização = %+v, %v", got, err)
	}
	return got.State, got.AuthURL
}

// pendingStatus devolve a situação da autorização como a rota de pendência a
// conta, em português; é fatal se ela não existe.
func (f *testFixture) pendingStatus(t *testing.T, state string) dto.AuthorizationStatus {
	t.Helper()
	st, err := f.svc.Pending(requestCtx(t), state)
	if err != nil {
		t.Fatalf("a autorização %s sumiu: %v", state, err)
	}
	return st
}

// assertFailure confere que err é a falha do tipo e com a mensagem dados.
func assertFailure(t *testing.T, err error, kind apperr.Kind, msg string) {
	t.Helper()
	if err == nil {
		t.Fatalf("sem erro; queria %q", msg)
	}
	if err.Error() != msg {
		t.Errorf("mensagem = %q, quer %q", err.Error(), msg)
	}
	if got := apperr.KindOf(err); got != kind {
		t.Errorf("tipo = %d, quer %d", got, kind)
	}
}

// assertCalls confere o que os dublês receberam, na ordem.
func assertCalls(t *testing.T, l *callLog, want ...string) {
	t.Helper()
	if got := l.recorded(); !slices.Equal(got, want) {
		t.Errorf("os dublês receberam\n  %s\nquer\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}
