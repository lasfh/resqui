package oauth2

import (
	"context"
	"errors"

	"github.com/lasfh/resqui/internal/adapter/outbound/auth"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Os dois adaptadores com que quem monta o servidor liga o gerente de tokens
// (auth.TokenManager) às duas pontas dele: o banco, onde os tokens ficam
// guardados (DBTokenStore), e o engine, que pede o token ao enviar
// (TokenSource). O gerente é um só para as rotas daqui e para o engine.

// tokensRepo é o que DBTokenStore usa do repositório. Declarada aqui, por
// quem consome, só com os métodos usados.
type tokensRepo interface {
	GetOAuthToken(ctx context.Context, key string) ([]byte, bool, error)
	PutOAuthToken(ctx context.Context, key string, token []byte) error
	DeleteOAuthToken(ctx context.Context, key string) error
}

// DBTokenStore é o auth.TokenStore sobre o banco: a chave do gerente ganha o
// prefixo da coleção que está no contexto.
type DBTokenStore struct{ repo tokensRepo }

// NewDBTokenStore devolve o auth.TokenStore sobre o repositório.
func NewDBTokenStore(repo tokensRepo) DBTokenStore {
	return DBTokenStore{repo: repo}
}

// storageKey devolve a chave do banco para a chave do gerente: com o prefixo da
// coleção que marcou o contexto (WithTokenCollection), ou o da requisição
// avulsa.
func (t DBTokenStore) storageKey(ctx context.Context, key string) string {
	return NormalizeTokenPrefix(TokenCollectionFromContext(ctx)) + key
}

// Get devolve o bloco guardado para a chave, na coleção do contexto.
func (t DBTokenStore) Get(ctx context.Context, key string) ([]byte, bool, error) {
	return t.repo.GetOAuthToken(ctx, t.storageKey(ctx, key))
}

// Put guarda o bloco para a chave, na coleção do contexto.
func (t DBTokenStore) Put(ctx context.Context, key string, token []byte) error {
	return t.repo.PutOAuthToken(ctx, t.storageKey(ctx, key), token)
}

// Delete apaga o bloco da chave, na coleção do contexto.
func (t DBTokenStore) Delete(ctx context.Context, key string) error {
	return t.repo.DeleteOAuthToken(ctx, t.storageKey(ctx, key))
}

// sourceTokenManager é o que TokenSource usa do gerente de tokens. Declarado
// aqui, por quem consome; quem implementa é *auth.TokenManager.
type sourceTokenManager interface {
	// Token devolve um token válido: o guardado, o renovado ou, nos fluxos
	// sem navegador, um novo; nos outros, auth.ErrInteractionRequired.
	Token(ctx context.Context, cfg auth.OAuth2Config) (auth.Token, error)
	// Cached devolve o guardado se ele ainda vale, sem rede e sem renovar.
	Cached(ctx context.Context, cfg auth.OAuth2Config) (auth.Token, bool, error)
}

// TokenSource adapta sourceTokenManager para engine.TokenSource. Chamadas ao
// servidor de autorização sempre verificam TLS e não seguem redirects,
// independente das opções da requisição.
type TokenSource struct{ manager sourceTokenManager }

// NewTokenSource devolve a engine.TokenSource sobre o gerente de tokens.
func NewTokenSource(manager sourceTokenManager) TokenSource {
	return TokenSource{manager: manager}
}

// Token devolve o access token para os parâmetros. O erro vai para a tela
// como está (Response.Error), e por isso nunca carrega valor: o auth só cita
// campos e o que o servidor declarou como erro.
func (s TokenSource) Token(ctx context.Context, params map[string]string) (string, error) {
	cfg, err := auth.OAuth2FromParams(auth.Params(params))
	if err != nil {
		return "", err
	}
	t, err := s.manager.Token(ctx, cfg)
	if errors.Is(err, auth.ErrInteractionRequired) {
		return "", i18n.New(`não há token guardado para esta configuração: use "Obter token" na aba de autenticação para autorizar pelo navegador`)
	}
	if err != nil {
		return "", err
	}
	return t.AccessToken.Reveal(), nil
}

// CachedToken devolve o token guardado e ainda válido, sem rede e sem fluxo
// (ver engine.TokenSource). Parâmetros que não formam uma configuração valem
// como "sem token": quem monta a prévia não tem a quem mostrar esse erro, e o
// envio o mostrará.
func (s TokenSource) CachedToken(ctx context.Context, params map[string]string) (string, bool, error) {
	cfg, err := auth.OAuth2FromParams(auth.Params(params))
	if err != nil {
		return "", false, nil
	}
	t, ok, err := s.manager.Cached(ctx, cfg)
	if err != nil || !ok {
		return "", false, err
	}
	return t.AccessToken.Reveal(), true, nil
}
