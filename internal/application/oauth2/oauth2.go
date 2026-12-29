// Package oauth2 gerencia obtenção, acompanhamento e remoção de tokens OAuth 2.0
// sobre auth.TokenManager (compartilhado com o engine).
//
// O retorno do provedor ocorre fora de /api e é protegido por state aleatório,
// de uso único, comparado em tempo constante e com validade curta. Nenhum valor
// de token sai nas respostas (apenas dto.TokenInfo).
package oauth2

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/auth"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/application/engine"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/variable"
)

const (
	// authorizationTTL é quanto uma autorização iniciada espera pelo
	// retorno. É o que se leva para entrar com senha e segundo fator; mais que
	// isso só alarga a janela de um state vazado.
	authorizationTTL = 10 * time.Minute
	// resultRetentionTTL mantém o desfecho consultável depois do retorno,
	// para a tela que consulta de tempos em tempos ainda o encontrar.
	resultRetentionTTL = 2 * time.Minute
	// MaxPendingAuthorizations limita as autorizações à espera de retorno. A
	// rota que as cria exige o token da API, mas um cliente com defeito em
	// laço não pode encher a memória.
	MaxPendingAuthorizations = 16
	// maxStoredAuthorizations limita a lista inteira, pendentes e concluídas
	// (ver authorizations.open).
	maxStoredAuthorizations = 4 * MaxPendingAuthorizations
	// exchangeTimeout limita a troca do code, feita sem o prazo de quem chamou: o
	// navegador que fecha a aba no meio não pode deixar a troca pela metade.
	exchangeTimeout = 45 * time.Second
)

// oauth2Repo é o que o serviço usa do repositório. Declarada aqui, por quem
// consome, só com os métodos usados: o contexto em que os parâmetros da
// autenticação se resolvem.
type oauth2Repo interface {
	GetCollection(ctx context.Context, id string) (*collection.Collection, error)
	GetEnvironment(ctx context.Context, id string) (*environment.Environment, error)
	GetGlobals(ctx context.Context) (environment.Globals, error)
}

// tokenManager é o que o serviço usa do gerente de tokens. Declarado aqui,
// por quem consome; quem implementa é *auth.TokenManager — o mesmo que o
// engine usa pela TokenSource, e é isso que faz o token obtido pela tela
// ser o que a execução seguinte encontra.
type tokenManager interface {
	// Stored devolve o token guardado, sem tocar a rede e sem olhar a
	// validade.
	Stored(ctx context.Context, cfg auth.OAuth2Config) (auth.Token, bool, error)
	// Token devolve um token válido: o guardado, o renovado ou, nos fluxos
	// sem navegador, um novo; nos outros, auth.ErrInteractionRequired.
	Token(ctx context.Context, cfg auth.OAuth2Config) (auth.Token, error)
	// Refresh força a troca do token guardado por um novo.
	Refresh(ctx context.Context, cfg auth.OAuth2Config) (auth.Token, error)
	// Forget apaga o token guardado.
	Forget(ctx context.Context, cfg auth.OAuth2Config) error
	// Save guarda um token obtido por fora (o do fluxo implícito).
	Save(ctx context.Context, cfg auth.OAuth2Config, t auth.Token) error
	// Exchange troca o código de autorização por um token e o guarda.
	Exchange(ctx context.Context, cfg auth.OAuth2Config, code string, verifier auth.Secret, redirectURI string) (auth.Token, error)
}

// CallbackOutcome é como terminou um retorno do provedor (Callback). É o que o
// handler recebe para escolher a página que o navegador vai mostrar.
type CallbackOutcome int

const (
	// OutcomeUnrecognized é o retorno que não corresponde a nenhuma
	// autorização em andamento: o state não existe, veio vazio, venceu ou já
	// foi usado. É o zero de propósito: sem desfecho dito, nada foi concluído.
	OutcomeUnrecognized CallbackOutcome = iota
	// OutcomeIncomplete é o retorno de uma autorização em andamento que não
	// trouxe code nem erro. Não a consome: a pessoa ainda pode colar a URL.
	OutcomeIncomplete
	// OutcomeFailed é o retorno que terminou sem token guardado: o
	// provedor recusou, a troca falhou ou outro retorno já tinha tomado a
	// autorização. O motivo a tela lê pela pendência.
	OutcomeFailed
	// OutcomeCompleted é o retorno que terminou com o token guardado.
	OutcomeCompleted
)

// Service tem as regras do OAuth 2.0. É um só por servidor, porque guarda o
// que atravessa os pedidos — as autorizações à espera do navegador —, e serve
// a vários pedidos ao mesmo tempo: a lista delas tem a trava dela.
type Service struct {
	repo oauth2Repo
	// tokens obtém e guarda os tokens. É o mesmo gerente que o engine usa
	// como TokenSource.
	tokens tokenManager
	// dynamic gera as variáveis dinâmicas; é o mesmo gerador do engine, para
	// os parâmetros resolvidos aqui sortearem pela mesma regra.
	dynamic *variable.Generator
	log     *slog.Logger
	// authorizations são os fluxos com navegador em andamento.
	authorizations *authorizations
}

// NewService devolve o serviço sobre o repositório, o gerente de tokens, o
// gerador das variáveis dinâmicas e o log do servidor, sem autorização
// nenhuma em andamento. O gerente e o gerador são os mesmos do engine: é o que
// faz a chave do token calculada aqui ser a que a execução calcula.
func NewService(repo oauth2Repo, tokens tokenManager, dynamic *variable.Generator, log *slog.Logger) *Service {
	return &Service{repo: repo, tokens: tokens, dynamic: dynamic, log: log, authorizations: newAuthorizations()}
}

// tokenInfo devolve o que se pode contar de t sem o valor dele: o tipo, o
// escopo, as datas em UTC e se há refresh token. A validade fica de fora
// quando o servidor não a informou.
func tokenInfo(t auth.Token) *dto.TokenInfo {
	info := &dto.TokenInfo{
		TokenType: t.TokenType, Scope: t.Scope, ObtainedAt: t.ObtainedAt.UTC(),
		HasRefreshToken: !t.RefreshToken.IsZero(),
	}
	if !t.ExpiresAt.IsZero() {
		expiresAt := t.ExpiresAt.UTC()
		info.ExpiresAt = &expiresAt
	}
	return info
}

// resolveOAuth2Config resolve a autenticação do corpo como uma execução resolveria:
// variáveis da coleção, do ambiente e das globais (essas só numa coleção
// confiável), e as dinâmicas. Assim a chave do token é a mesma que o engine
// calcula ao enviar.
func (s *Service) resolveOAuth2Config(ctx context.Context, payload dto.OAuth2Payload) (auth.OAuth2Config, error) {
	if payload.Auth.Type != collection.AuthOAuth2 {
		return auth.OAuth2Config{}, apperr.Fail(apperr.InvalidInput, i18n.New("a autenticação não é OAuth 2.0"))
	}
	var engCtx engine.Context
	if payload.CollectionID != "" {
		col, err := s.repo.GetCollection(ctx, payload.CollectionID)
		if err != nil {
			return auth.OAuth2Config{}, apperr.FromRepository(err, i18n.New("buscar coleção"))
		}
		engCtx.Collection = col
	}
	if payload.EnvironmentID != "" {
		env, err := s.repo.GetEnvironment(ctx, payload.EnvironmentID)
		if err != nil {
			return auth.OAuth2Config{}, apperr.FromRepository(err, i18n.New("buscar ambiente"))
		}
		if env.CollectionID != payload.CollectionID {
			return auth.OAuth2Config{}, apperr.Fail(apperr.InvalidInput, i18n.New("o ambiente informado é de outra coleção"))
		}
		engCtx.Environment = env
	}
	if engCtx.Collection == nil || engCtx.Collection.Trusted() {
		globals, err := s.repo.GetGlobals(ctx)
		if err != nil {
			return auth.OAuth2Config{}, apperr.FromRepository(err, i18n.New("buscar variáveis globais"))
		}
		engCtx.Globals = globals.Variables
	}
	lookup := variable.WithDynamic(engine.NewScopes(engCtx, nil, nil).Lookup(), s.dynamic)
	params := auth.Params{}
	for _, k := range payload.Auth.ParamKeys() {
		params[k] = variable.Expand(payload.Auth.Param(k), lookup)
	}
	cfg, err := auth.OAuth2FromParams(params)
	if err != nil {
		return auth.OAuth2Config{}, apperr.Fail(apperr.InvalidInput, err)
	}
	return cfg, nil
}

// authServerError classifica uma falha ao falar com o provedor:
// configuração incompleta é entrada inválida (400); o resto (recusa do
// provedor, rede) é falha externa (502), porque quem falhou foi o servidor do
// outro lado.
func authServerError(err error) error {
	if _, ok := errors.AsType[*auth.ConfigError](err); ok {
		return apperr.Fail(apperr.InvalidInput, err)
	}
	return apperr.Fail(apperr.ExternalFailure, i18n.Errorf("obter o token OAuth 2.0: %v", err))
}

// Status conta o que há guardado para a configuração, sem tocar a rede.
// redirectURL é o endereço da rota de retorno deste Resqui, que quem atende o
// pedido tira da conexão: vai na resposta como veio.
func (s *Service) Status(ctx context.Context, payload dto.OAuth2Payload, redirectURL string) (dto.TokenState, error) {
	cfg, err := s.resolveOAuth2Config(ctx, payload)
	if err != nil {
		return dto.TokenState{}, err
	}
	t, ok, err := s.tokens.Stored(WithTokenCollection(ctx, payload.CollectionID), cfg)
	if err != nil {
		return dto.TokenState{}, apperr.FromRepository(err, i18n.New("ler o token guardado"))
	}
	resp := dto.TokenState{Grant: cfg.GrantType, Interactive: cfg.Interactive(), RedirectURI: redirectURL, Cached: ok}
	if ok {
		resp.Token = tokenInfo(t)
	}
	return resp, nil
}

// Token obtém/renova o token ou, em fluxos com navegador sem token válido (ou
// com Force), inicia uma autorização. Usa o redirect_uri da coleção quando
// presente (concluído via Paste); senão usa redirectURL.
func (s *Service) Token(ctx context.Context, payload dto.OAuth2Payload, redirectURL string) (dto.AcquiredToken, error) {
	cfg, err := s.resolveOAuth2Config(ctx, payload)
	if err != nil {
		return dto.AcquiredToken{}, err
	}
	ctx = WithTokenCollection(ctx, payload.CollectionID)

	if !cfg.Interactive() {
		acquire := s.tokens.Token
		if payload.Force {
			acquire = s.tokens.Refresh
		}
		t, err := acquire(ctx, cfg)
		if err != nil {
			return dto.AcquiredToken{}, authServerError(err)
		}
		return dto.AcquiredToken{Token: tokenInfo(t)}, nil
	}

	if !payload.Force {
		t, err := s.tokens.Token(ctx, cfg)
		if err == nil {
			return dto.AcquiredToken{Token: tokenInfo(t)}, nil
		}
		if !errors.Is(err, auth.ErrInteractionRequired) {
			return dto.AcquiredToken{}, authServerError(err)
		}
	}

	redirect := cfg.RedirectURI
	if redirect == "" {
		redirect = redirectURL
	}
	state := auth.NewState()
	url, verifier, err := cfg.AuthCodeURL(state, redirect)
	if err != nil {
		return dto.AcquiredToken{}, authServerError(err)
	}
	authz := &authorization{state: state, cfg: cfg, verifier: verifier, redirect: redirect, collectionID: payload.CollectionID}
	if err := s.authorizations.open(authz); err != nil {
		return dto.AcquiredToken{}, err
	}
	return dto.AcquiredToken{AuthURL: url, State: state}, nil
}

// Forget apaga o token guardado para a configuração.
func (s *Service) Forget(ctx context.Context, payload dto.OAuth2Payload) error {
	cfg, err := s.resolveOAuth2Config(ctx, payload)
	if err != nil {
		return err
	}
	if err := s.tokens.Forget(WithTokenCollection(ctx, payload.CollectionID), cfg); err != nil {
		return apperr.FromRepository(err, i18n.New("apagar o token guardado"))
	}
	return nil
}

// Pending conta como está uma autorização iniciada. A falha de uma que não
// deu certo sai no idioma de quem consulta (o do contexto), e não no de quem
// a concluiu.
func (s *Service) Pending(ctx context.Context, state string) (dto.AuthorizationStatus, error) {
	status, ok := s.authorizations.status(state)
	if !ok {
		return dto.AuthorizationStatus{}, apperr.Fail(apperr.NotFound,
			i18n.New("autorização não encontrada ou expirada; peça o token de novo"))
	}
	return status.inLocale(i18n.FromContext(ctx)), nil
}

// Paste conclui manualmente uma autorização a partir da URL colada (necessário
// no fluxo implícito ou com redirect_uri externo). Falhas de troca saem na
// situação retornada, não como erro.
func (s *Service) Paste(ctx context.Context, state, rawURL string) (dto.AuthorizationStatus, error) {
	status, ok := s.authorizations.status(state)
	if !ok {
		return dto.AuthorizationStatus{}, apperr.Fail(apperr.NotFound,
			i18n.New("autorização não encontrada ou expirada; peça o token de novo"))
	}
	l := i18n.FromContext(ctx)
	if status.Status != dto.AuthStatusPending {
		return status.inLocale(l), nil
	}

	redirect, redirectErr := auth.ParseRedirect(rawURL, time.Now())
	if _, rejected := errors.AsType[*auth.OAuth2Error](redirectErr); redirectErr != nil && !rejected {
		return dto.AuthorizationStatus{}, apperr.Fail(apperr.InvalidInput, redirectErr)
	}
	// A URL colada tem de ser a resposta DESTA autorização: aceitar outro
	// state guardaria um token que ninguém pediu aqui.
	if !redirect.StateMatches(state) {
		return dto.AuthorizationStatus{}, apperr.Fail(apperr.InvalidInput,
			i18n.New("a URL colada não é o retorno desta autorização (o state não confere)"))
	}
	s.finishRedirect(ctx, state, redirect, redirectErr)
	status, _ = s.authorizations.status(state)
	return status.inLocale(l), nil
}

// finishRedirect toma a autorização (uso único) e faz a troca: o token do
// fluxo implícito é guardado como veio; o code é trocado no servidor.
func (s *Service) finishRedirect(ctx context.Context, state string, redirect auth.Redirect, rejection error) {
	authz, ok := s.authorizations.take(state)
	if !ok {
		return
	}
	if rejection != nil {
		s.authorizations.finish(state, nil, rejection)
		return
	}
	// Impede injeção de token em fluxos de código (RFC 9700).
	if redirect.Token != nil && authz.cfg.GrantType != auth.GrantImplicit {
		s.authorizations.finish(state, nil, i18n.New(
			"o retorno trouxe um token pronto, mas este fluxo só aceita o código de autorização"))
		return
	}
	ctx, cancel := context.WithTimeout(WithTokenCollection(context.WithoutCancel(ctx), authz.collectionID), exchangeTimeout)
	defer cancel()
	var (
		t   auth.Token
		err error
	)
	if redirect.Token != nil {
		t = *redirect.Token
		err = s.tokens.Save(ctx, authz.cfg, t)
	} else {
		t, err = s.tokens.Exchange(ctx, authz.cfg, redirect.Code, authz.verifier, authz.redirect)
	}
	if err != nil {
		s.log.WarnContext(ctx, "a troca do código OAuth 2.0 falhou", "error", err)
	}
	s.authorizations.finish(state, &t, err)
}

// Callback processa o retorno do provedor protegido apenas por state. Falhas
// na troca ficam registradas na pendência e retornam como CallbackOutcome.
func (s *Service) Callback(ctx context.Context, state, rawURL string) (CallbackOutcome, error) {
	// State é de uso único: retornos repetidos são recusados.
	if status, ok := s.authorizations.status(state); !ok || state == "" || status.Status != dto.AuthStatusPending {
		return OutcomeUnrecognized, nil
	}
	redirect, err := auth.ParseRedirect(rawURL, time.Now())
	if _, rejected := errors.AsType[*auth.OAuth2Error](err); err != nil && !rejected {
		// Um retorno sem code nem erro (o fluxo implícito, cujo token ficou no
		// fragmento) não consome a autorização: a pessoa ainda pode colar a URL.
		return OutcomeIncomplete, nil
	}
	s.finishRedirect(ctx, state, redirect, err)
	status, _ := s.authorizations.status(state)
	if status.Status != dto.AuthStatusCompleted {
		return OutcomeFailed, nil
	}
	return OutcomeCompleted, nil
}
