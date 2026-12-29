package oauth2

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/auth"
	"github.com/lasfh/resqui/internal/application/engine"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Os dois adaptadores são o que o gerente de tokens e o engine esperam: é com
// eles que quem monta o servidor liga um ao banco e o outro ao gerente.
var (
	// _ confere que DBTokenStore é um auth.TokenStore.
	_ auth.TokenStore = DBTokenStore{}
	// _ confere que TokenSource é uma engine.TokenSource.
	_ engine.TokenSource = TokenSource{}
)

// fakeTokenDB é o tokensRepo dos testes: guarda os blocos num mapa, pela
// chave que recebeu, e anota no diário cada chamada, com o contexto dela.
type fakeTokenDB struct {
	*callLog
	// blobs é o que está guardado, pela chave do banco.
	blobs map[string][]byte
}

// newFakeTokenDB devolve um banco vazio. failures é o erro de cada método.
func newFakeTokenDB(failures map[string]error) *fakeTokenDB {
	return &fakeTokenDB{callLog: &callLog{failures: failures}, blobs: map[string][]byte{}}
}

// GetOAuthToken devolve o bloco da chave, se houver.
func (d *fakeTokenDB) GetOAuthToken(ctx context.Context, key string) ([]byte, bool, error) {
	if err := d.record(ctx, "GetOAuthToken %s", key); err != nil {
		return nil, false, err
	}
	blob, ok := d.blobs[key]
	return blob, ok, nil
}

// PutOAuthToken guarda o bloco na chave.
func (d *fakeTokenDB) PutOAuthToken(ctx context.Context, key string, token []byte) error {
	if err := d.record(ctx, "PutOAuthToken %s %s", key, token); err != nil {
		return err
	}
	d.blobs[key] = token
	return nil
}

// DeleteOAuthToken apaga o bloco da chave.
func (d *fakeTokenDB) DeleteOAuthToken(ctx context.Context, key string) error {
	if err := d.record(ctx, "DeleteOAuthToken %s", key); err != nil {
		return err
	}
	delete(d.blobs, key)
	return nil
}

// A chave do gerente ganha, no banco, o prefixo da coleção que marcou o
// contexto — ou o da requisição avulsa, no contexto que ninguém marcou e no
// marcado com a coleção vazia. As três operações usam a mesma chave, e o que
// o banco devolve volta como veio.
func TestDBTokenStoreScopesByContextCollection(t *testing.T) {
	cases := []struct {
		name   string
		ctx    context.Context
		prefix string
	}{
		{"na coleção", WithTokenCollection(requestCtx(t), "c1"), "c1:"},
		{"na coleção de id parecido", WithTokenCollection(requestCtx(t), "c10"), "c10:"},
		{"na avulsa", WithTokenCollection(requestCtx(t), ""), "avulsa:"},
		{"sem marca nenhuma", requestCtx(t), "avulsa:"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db := newFakeTokenDB(nil)
			store := NewDBTokenStore(db)
			key := tc.prefix + "abc"

			if blob, ok, err := store.Get(tc.ctx, "abc"); blob != nil || ok || err != nil {
				t.Errorf("Get do que não há = %q, %v, %v", blob, ok, err)
			}
			if err := store.Put(tc.ctx, "abc", []byte("bloco")); err != nil {
				t.Fatal(err)
			}
			if blob, ok, err := store.Get(tc.ctx, "abc"); string(blob) != "bloco" || !ok || err != nil {
				t.Errorf("Get do guardado = %q, %v, %v", blob, ok, err)
			}
			if err := store.Delete(tc.ctx, "abc"); err != nil {
				t.Fatal(err)
			}
			assertCalls(t, db.callLog,
				"GetOAuthToken "+key, "PutOAuthToken "+key+" bloco", "GetOAuthToken "+key, "DeleteOAuthToken "+key)
			if len(db.blobs) != 0 {
				t.Errorf("depois de apagar sobrou %v", slices.Collect(maps.Keys(db.blobs)))
			}
			// O contexto que chega ao banco é o que o gerente entregou.
			for _, seen := range db.seenContexts() {
				if seen != "GetOAuthToken: vale" && seen != "PutOAuthToken: vale" && seen != "DeleteOAuthToken: vale" {
					t.Errorf("o banco recebeu um contexto que não é o de quem pediu: %s", seen)
				}
			}
		})
	}
}

// A falha do banco volta como veio, sem contexto nem tipo: quem a embrulha é
// quem chamou o gerente.
func TestDBTokenStoreReturnsRawError(t *testing.T) {
	diskErr := errors.New("disco cheio")
	db := newFakeTokenDB(map[string]error{"GetOAuthToken": diskErr, "PutOAuthToken": diskErr, "DeleteOAuthToken": diskErr})
	store := NewDBTokenStore(db)
	ctx := WithTokenCollection(requestCtx(t), "c1")
	if blob, ok, err := store.Get(ctx, "abc"); err != diskErr || ok || blob != nil {
		t.Errorf("Get = %q, %v, %v", blob, ok, err)
	}
	if err := store.Put(ctx, "abc", []byte("x")); err != diskErr {
		t.Errorf("Put = %v", err)
	}
	if err := store.Delete(ctx, "abc"); err != diskErr {
		t.Errorf("Delete = %v", err)
	}
}

// Com o gerente de verdade por cima: o token guardado numa coleção fica sob o
// prefixo dela, com a chave que o gerente calcula da configuração; outra
// coleção e a requisição avulsa não o enxergam; e esquecer apaga só o dela.
func TestRealTokenManagerOverDBTokenStore(t *testing.T) {
	db := newFakeTokenDB(nil)
	manager := auth.NewTokenManager(NewDBTokenStore(db), auth.Options{})
	cfg, err := auth.OAuth2FromParams(auth.Params{
		"grant_type": auth.GrantImplicit, "authUrl": "https://provedor.test/authorize", "clientId": "cliente",
	})
	if err != nil {
		t.Fatal(err)
	}
	inCollection := func(id string) context.Context { return WithTokenCollection(requestCtx(t), id) }
	hasStored := func(id string) bool {
		t.Helper()
		_, ok, err := manager.Stored(inCollection(id), cfg)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}

	if err := manager.Save(inCollection("c1"), cfg, providerToken()); err != nil {
		t.Fatal(err)
	}
	if keys := slices.Collect(maps.Keys(db.blobs)); len(keys) != 1 || keys[0] != "c1:"+cfg.CacheKey() {
		t.Errorf("o banco guardou sob %q, quer c1: e a chave da configuração", keys)
	}
	if !hasStored("c1") || hasStored("c10") || hasStored("c") || hasStored("") {
		t.Errorf("guardado em c1=%v, c10=%v, c=%v, avulsa=%v; quer só em c1", hasStored("c1"), hasStored("c10"), hasStored("c"), hasStored(""))
	}

	if err := manager.Save(inCollection(""), cfg, providerToken()); err != nil {
		t.Fatal(err)
	}
	if _, ok := db.blobs["avulsa:"+cfg.CacheKey()]; !ok || len(db.blobs) != 2 {
		t.Errorf("o token da avulsa não ficou sob avulsa: — %q", slices.Sorted(maps.Keys(db.blobs)))
	}
	if err := manager.Forget(inCollection("c1"), cfg); err != nil {
		t.Fatal(err)
	}
	if hasStored("c1") || !hasStored("") {
		t.Errorf("esquecido em c1: guardado em c1=%v, na avulsa=%v", hasStored("c1"), hasStored(""))
	}
}

// clientParams são os parâmetros de um fluxo sem navegador, como o
// engine os entrega: já resolvidos.
func clientParams() map[string]string {
	return map[string]string{"grant_type": auth.GrantClientCredentials, "accessTokenUrl": "https://provedor.test/token", "clientId": "cliente"}
}

// authCodeParams são os de um fluxo com navegador.
func authCodeParams() map[string]string {
	return map[string]string{
		"grant_type": auth.GrantAuthorizationCodePKCE, "authUrl": "https://provedor.test/authorize",
		"accessTokenUrl": "https://provedor.test/token", "clientId": "cliente",
	}
}

// newTokenSource devolve a fonte de tokens sobre um gerente de mentira.
func newTokenSource(failures map[string]error) (TokenSource, *fakeTokenManager) {
	manager := &fakeTokenManager{callLog: &callLog{failures: failures}, next: providerToken()}
	return NewTokenSource(manager), manager
}

// A fonte entrega ao engine o valor do token que o gerente deu — o guardado,
// ou o novo —, pedido com a configuração lida dos parâmetros e no contexto que
// o engine mandou (é nele que vai a coleção).
func TestTokenSourceReturnsToken(t *testing.T) {
	src, manager := newTokenSource(nil)
	token, err := src.Token(WithTokenCollection(requestCtx(t), "c1"), clientParams())
	if err != nil || token != freshTokenValue {
		t.Errorf("Token = %q, %v; quer o novo", token, err)
	}
	manager.stored = storedToken()
	token, err = src.Token(requestCtx(t), clientParams())
	if err != nil || token != storedTokenValue {
		t.Errorf("Token com o guardado = %q, %v", token, err)
	}
	assertCalls(t, manager.callLog,
		"Token [c1] grant=client_credentials token=https://provedor.test/token cliente=cliente",
		"Token [] grant=client_credentials token=https://provedor.test/token cliente=cliente")
	if seen := manager.seenContexts(); !slices.Equal(seen, []string{"Token: vale", "Token: vale"}) {
		t.Errorf("o gerente recebeu os contextos %q, quer o de quem pediu", seen)
	}
}

// O que a fonte devolve no lugar do token: os parâmetros que não formam uma
// configuração, com o erro do auth e sem chamar o gerente; o fluxo que
// precisa do navegador, com a frase que manda a pessoa à aba de autenticação
// (e não a sentinela do auth); e qualquer outra falha do gerente, como veio.
func TestTokenSourceWhenUnavailable(t *testing.T) {
	src, manager := newTokenSource(nil)
	token, err := src.Token(requestCtx(t), map[string]string{"grant_type": "voar"})
	if _, ok := errors.AsType[*auth.ConfigError](err); !ok || token != "" {
		t.Errorf("parâmetros malformados = %q, %v; quer o erro de configuração do auth", token, err)
	}
	if len(manager.recorded()) != 0 {
		t.Errorf("com os parâmetros malformados o gerente foi chamado: %q", manager.recorded())
	}

	const noToken = `não há token guardado para esta configuração: use "Obter token" na aba de autenticação para autorizar pelo navegador`
	token, err = src.Token(requestCtx(t), authCodeParams())
	if token != "" || err == nil || err.Error() != noToken || errors.Is(err, auth.ErrInteractionRequired) {
		t.Errorf("fluxo com navegador sem token = %q, %v; quer %q", token, err, noToken)
	}
	for locale, want := range map[i18n.Locale]string{
		i18n.En: `no token stored for this configuration: use "Get token" in the authentication tab to authorize in the browser`,
		i18n.Es: `no hay ningún token guardado para esta configuración: usa «Obtener token» en la pestaña de autenticación para autorizar en el navegador`,
	} {
		if got := i18n.Localize(err, locale); got != want {
			t.Errorf("em %s = %q, quer %q", locale, got, want)
		}
	}
	// A sentinela embrulhada vale igual.
	src, _ = newTokenSource(map[string]error{"Token": errors.Join(errors.New("renovar"), auth.ErrInteractionRequired)})
	if _, err := src.Token(requestCtx(t), clientParams()); err == nil || err.Error() != noToken {
		t.Errorf("a sentinela embrulhada = %v", err)
	}

	rejection := &auth.OAuth2Error{Status: 401, Code: "invalid_client"}
	src, _ = newTokenSource(map[string]error{"Token": rejection})
	token, err = src.Token(requestCtx(t), clientParams())
	if token != "" || err != error(rejection) {
		t.Errorf("a recusa do provedor = %q, %v; quer o erro como veio", token, err)
	}
	// Com erro o token não sai, nem que o gerente o entregue junto.
	if token, err := NewTokenSource(errWithTokenManager{err: rejection}).Token(requestCtx(t), clientParams()); token != "" || err != error(rejection) {
		t.Errorf("com erro e token juntos = %q, %v; quer só o erro", token, err)
	}
}

// O token para a prévia (código gerado, WebSocket): o guardado e ainda bom,
// sem rede e sem fluxo. Parâmetros que não formam uma configuração valem como
// "sem token", sem erro e sem chamar o gerente; a falha do gerente volta como
// veio.
func TestTokenSourceCachedToken(t *testing.T) {
	src, manager := newTokenSource(nil)
	if token, ok, err := src.CachedToken(requestCtx(t), map[string]string{"grant_type": "voar"}); token != "" || ok || err != nil {
		t.Errorf("parâmetros malformados = %q, %v, %v; quer sem token e sem erro", token, ok, err)
	}
	if len(manager.recorded()) != 0 {
		t.Errorf("com os parâmetros malformados o gerente foi chamado: %q", manager.recorded())
	}

	if token, ok, err := src.CachedToken(requestCtx(t), authCodeParams()); token != "" || ok || err != nil {
		t.Errorf("sem guardado = %q, %v, %v", token, ok, err)
	}
	manager.stored = storedToken()
	token, ok, err := src.CachedToken(WithTokenCollection(requestCtx(t), "c1"), authCodeParams())
	if token != storedTokenValue || !ok || err != nil {
		t.Errorf("com o guardado = %q, %v, %v", token, ok, err)
	}
	// Só o guardado é consultado: a prévia não busca, não renova e não troca.
	assertCalls(t, manager.callLog,
		"Cached [] grant=authorization_code_with_pkce token=https://provedor.test/token cliente=cliente",
		"Cached [c1] grant=authorization_code_with_pkce token=https://provedor.test/token cliente=cliente")
	if seen := manager.seenContexts(); !slices.Equal(seen, []string{"Cached: vale", "Cached: vale"}) {
		t.Errorf("o gerente recebeu os contextos %q, quer o de quem pediu", seen)
	}

	diskErr := errors.New("disco cheio")
	src, manager = newTokenSource(map[string]error{"Cached": diskErr})
	manager.stored = storedToken()
	if token, ok, err := src.CachedToken(requestCtx(t), clientParams()); token != "" || ok || err != diskErr {
		t.Errorf("com o banco falhando = %q, %v, %v; quer o erro como veio", token, ok, err)
	}
	// Com erro o token não sai, nem que o gerente o entregue junto.
	both := NewTokenSource(errWithTokenManager{err: diskErr})
	if token, ok, err := both.CachedToken(requestCtx(t), clientParams()); token != "" || ok || err != diskErr {
		t.Errorf("com erro e token juntos = %q, %v, %v; quer só o erro", token, ok, err)
	}
}

// errWithTokenManager é um sourceTokenManager que devolve o token guardado e
// um erro ao mesmo tempo: o que o gerente de verdade não faz, e a fonte não
// pode depender de ele não fazer.
type errWithTokenManager struct {
	// err é o que as duas operações devolvem, junto com o token.
	err error
}

// Token devolve o token guardado e o erro.
func (m errWithTokenManager) Token(context.Context, auth.OAuth2Config) (auth.Token, error) {
	return *storedToken(), m.err
}

// Cached devolve o token guardado, diz que há, e devolve o erro.
func (m errWithTokenManager) Cached(context.Context, auth.OAuth2Config) (auth.Token, bool, error) {
	return *storedToken(), true, m.err
}
