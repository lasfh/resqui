package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// TokenStore guarda os tokens OAuth 2.0 obtidos, por chave. A interface é
// declarada aqui porque quem a consome é o TokenManager deste pacote; quem a
// implementa de verdade é o banco, que trata o token como um bloco opaco — o
// formato é assunto do TokenManager.
//
// O bloco contém o token em claro. Ele fica fora do JSON da autenticação de
// propósito: muda a cada renovação e não pode viajar numa exportação.
type TokenStore interface {
	// Get devolve o bloco guardado; ok é falso quando não há nenhum.
	Get(ctx context.Context, key string) (token []byte, ok bool, err error)
	Put(ctx context.Context, key string, token []byte) error
	Delete(ctx context.Context, key string) error
}

// MemoryTokenStore é um TokenStore em memória, útil para testes e execuções
// sem banco. O valor zero já funciona sem pânico no primeiro Put.
type MemoryTokenStore struct {
	mu sync.Mutex
	m  map[string][]byte
}

// NewMemoryTokenStore cria um TokenStore vazio, em memória.
func NewMemoryTokenStore() *MemoryTokenStore {
	return &MemoryTokenStore{m: map[string][]byte{}}
}

// Get devolve uma cópia do bloco guardado.
func (s *MemoryTokenStore) Get(_ context.Context, key string) ([]byte, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.m[key]
	return append([]byte(nil), b...), ok, nil
}

// Put guarda uma cópia do bloco, substituindo o que houver na chave.
func (s *MemoryTokenStore) Put(_ context.Context, key string, token []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string][]byte{}
	}
	s.m[key] = append([]byte(nil), token...)
	return nil
}

// Delete apaga o bloco da chave; chave ausente não é erro.
func (s *MemoryTokenStore) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, key)
	return nil
}

// Format impede que um %v do store despeje os tokens: o mapa guarda os blocos
// em claro, e o fmt os imprimiria byte a byte.
func (s *MemoryTokenStore) Format(f fmt.State, _ rune) { fmt.Fprint(f, "auth.MemoryTokenStore") }

// LogValue faz o mesmo pelo slog.
func (s *MemoryTokenStore) LogValue() slog.Value { return slog.StringValue("auth.MemoryTokenStore") }

// refreshLeeway é quanto antes do vencimento um token já é renovado: o
// bastante para cobrir o relógio adiantado do servidor e a viagem da
// requisição que vai usá-lo. É o valor do Postman CLI.
const refreshLeeway = 60 * time.Second

// TokenManager entrega tokens OAuth 2.0 válidos: usa o que está guardado,
// renova o que está para vencer e busca um novo quando o fluxo não depende de
// ninguém. Pode ser usado por várias goroutines; para cada chave há no máximo
// um pedido ao servidor de cada vez.
type TokenManager struct {
	store TokenStore
	http  Doer
	now   func() time.Time

	mu    sync.Mutex
	locks map[string]*lock
}

// lock serializa os pedidos de uma chave. É um canal, e não um sync.Mutex,
// para que quem espera possa desistir quando o contexto acabar.
type lock struct {
	ch      chan struct{}
	waiters int
}

// NewTokenManager cria o gerente sobre um TokenStore (nil usa um em memória).
// De opts só interessa Now, que fixa o relógio nos testes.
//
// Os pedidos saem por um cliente HTTP próprio, com tempo limite de 30 s e que
// NÃO segue redirecionamento: um 307 no endpoint de token reenviaria o segredo
// do cliente para onde o servidor mandasse. OAuth2Config.HTTP troca o cliente
// de uma configuração.
func NewTokenManager(store TokenStore, opts Options) *TokenManager {
	if store == nil {
		store = NewMemoryTokenStore()
	}
	return &TokenManager{
		store: store,
		now:   opts.now,
		http:  tokenHTTPClient(nil),
		locks: map[string]*lock{},
	}
}

// tokenHTTPClient é o cliente dos pedidos de token: 30 s e sem seguir
// redirecionamento (ver NewTokenManager). rt nulo usa o transporte padrão.
func tokenHTTPClient(rt http.RoundTripper) *http.Client {
	return &http.Client{
		Transport:     rt,
		Timeout:       30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// UseTransport troca o transporte dos pedidos de token, mantendo o tempo
// limite e a recusa de redirecionamento. Existe porque a URL de token vem da
// coleção: quem roda o servidor passa o transporte com a trava que impede o
// Resqui de se conectar à própria API (httpclient.Runner.OutboundTransport). Chame antes
// do primeiro uso: o campo não é protegido contra troca concorrente.
func (m *TokenManager) UseTransport(rt http.RoundTripper) {
	m.http = tokenHTTPClient(rt)
}

// Format evita que um %v do gerente desça pelos campos.
func (m *TokenManager) Format(f fmt.State, _ rune) { fmt.Fprint(f, "auth.TokenManager") }

// storedToken é o formato do bloco entregue ao TokenStore. Os campos são
// texto puro porque aqui o valor precisa mesmo sair inteiro — Secret devolve a
// máscara a qualquer codificador.
type storedToken struct {
	V            int       `json:"v"`
	AccessToken  string    `json:"access_token"`
	TokenType    string    `json:"token_type,omitempty"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	IDToken      string    `json:"id_token,omitempty"`
	Scope        string    `json:"scope,omitempty"`
	ExpiresAt    time.Time `json:"expires_at,omitzero"`
	ObtainedAt   time.Time `json:"obtained_at,omitzero"`
}

func (m *TokenManager) load(ctx context.Context, key string) (Token, bool, error) {
	blob, ok, err := m.store.Get(ctx, key)
	if err != nil {
		return Token{}, false, i18n.Errorf("ler token guardado: %w", err)
	}
	if !ok {
		return Token{}, false, nil
	}
	var st storedToken
	// Um bloco que não se lê (de outra versão, ou estragado) vale como
	// ausente: o próximo token obtido o substitui.
	if json.Unmarshal(blob, &st) != nil || st.V != 1 || st.AccessToken == "" {
		return Token{}, false, nil
	}
	return Token{
		AccessToken: NewSecret(st.AccessToken), RefreshToken: NewSecret(st.RefreshToken), IDToken: NewSecret(st.IDToken),
		TokenType: st.TokenType, Scope: st.Scope, ExpiresAt: st.ExpiresAt, ObtainedAt: st.ObtainedAt,
	}, true, nil
}

func (m *TokenManager) save(ctx context.Context, key string, t Token) error {
	blob, err := json.Marshal(storedToken{
		V: 1, AccessToken: t.AccessToken.Reveal(), TokenType: t.TokenType, RefreshToken: t.RefreshToken.Reveal(),
		IDToken: t.IDToken.Reveal(), Scope: t.Scope, ExpiresAt: t.ExpiresAt, ObtainedAt: t.ObtainedAt,
	})
	if err != nil {
		return i18n.New("guardar token: não foi possível serializá-lo")
	}
	if err := m.store.Put(ctx, key, blob); err != nil {
		return i18n.Errorf("guardar token: %w", err)
	}
	return nil
}

// acquire toma a vez da chave e devolve a função que a libera.
func (m *TokenManager) acquire(ctx context.Context, key string) (func(), error) {
	m.mu.Lock()
	lk := m.locks[key]
	if lk == nil {
		lk = &lock{ch: make(chan struct{}, 1)}
		m.locks[key] = lk
	}
	lk.waiters++
	m.mu.Unlock()

	release := func() {
		m.mu.Lock()
		if lk.waiters--; lk.waiters == 0 {
			delete(m.locks, key)
		}
		m.mu.Unlock()
	}
	select {
	case lk.ch <- struct{}{}:
		return func() { <-lk.ch; release() }, nil
	case <-ctx.Done():
		release()
		return nil, i18n.Errorf("esperar a vez de obter o token: %w", ctx.Err())
	}
}

func (m *TokenManager) doer(cfg OAuth2Config) Doer {
	if cfg.HTTP != nil {
		return cfg.HTTP
	}
	return m.http
}

// Token devolve um token válido para a configuração.
//
// Usa o guardado enquanto ele não está a 60 s de vencer. Vencido, renova com o
// refresh token — uma renovação por chave de cada vez, porque com rotação de
// refresh token duas renovações simultâneas invalidam uma à outra. Sem token,
// ou sem como renovar, busca um novo nos fluxos client_credentials e
// password_credentials; nos demais devolve ErrInteractionRequired.
//
// Um invalid_grant na renovação apaga o token guardado: o refresh token
// morreu, e insistir nele só repetiria o erro. Qualquer outra falha deixa o
// que está guardado como está.
//
// Renovar é sempre antes de enviar, nunca em reação a um 401 da API — o
// Postman também não o faz.
func (m *TokenManager) Token(ctx context.Context, cfg OAuth2Config) (Token, error) {
	return m.get(ctx, cfg, false)
}

// Refresh força a troca do token guardado por um novo, sem esperar que ele
// vença: renova com o refresh token ou, nos fluxos sem navegador, pede outro.
// É o botão "renovar agora".
func (m *TokenManager) Refresh(ctx context.Context, cfg OAuth2Config) (Token, error) {
	return m.get(ctx, cfg, true)
}

func (m *TokenManager) get(ctx context.Context, cfg OAuth2Config, force bool) (Token, error) {
	key := cfg.CacheKey()
	if !force {
		// O caminho comum não espera ninguém: token guardado e ainda bom.
		if t, ok, err := m.load(ctx, key); err != nil {
			return Token{}, err
		} else if ok && !t.Expired(m.now(), refreshLeeway) {
			return t, nil
		}
	}
	unlock, err := m.acquire(ctx, key)
	if err != nil {
		return Token{}, err
	}
	defer unlock()

	// De novo, agora com a vez: quem estava na frente pode ter acabado de
	// renovar, e renovar outra vez gastaria o refresh token recém-trocado.
	stored, has, err := m.load(ctx, key)
	if err != nil {
		return Token{}, err
	}
	if has && !force && !stored.Expired(m.now(), refreshLeeway) {
		return stored, nil
	}

	if has && !stored.RefreshToken.IsZero() {
		next, err := m.refresh(ctx, cfg, stored)
		if err == nil {
			return next, m.save(ctx, key, next)
		}
		var refusal *OAuth2Error
		if !errors.As(err, &refusal) || refusal.Code != "invalid_grant" {
			return Token{}, i18n.Errorf("renovar token: %w", err)
		}
		if err := m.store.Delete(ctx, key); err != nil {
			return Token{}, i18n.Errorf("apagar token recusado: %w", err)
		}
		if cfg.Interactive() {
			return Token{}, i18n.Errorf("renovar token: %w: %w", ErrInteractionRequired, refusal)
		}
	}

	if cfg.Interactive() {
		return Token{}, ErrInteractionRequired
	}
	next, err := m.fetch(ctx, cfg)
	if err != nil {
		return Token{}, i18n.Errorf("obter token: %w", err)
	}
	return next, m.save(ctx, key, next)
}

// fetch obtém um token novo num fluxo sem navegador.
func (m *TokenManager) fetch(ctx context.Context, cfg OAuth2Config) (Token, error) {
	r := &reader{kind: KindOAuth2}
	if cfg.TokenURL == "" {
		r.missing("accessTokenUrl")
	}
	grant := url.Values{"grant_type": {cfg.wireGrant()}}
	switch cfg.GrantType {
	case GrantClientCredentials:
		if cfg.ClientID == "" {
			r.missing("clientId")
		}
	case GrantPassword:
		if cfg.Username == "" {
			r.missing("username")
		}
		grant.Set("username", cfg.Username)
		grant.Set("password", cfg.Password.Reveal())
	}
	if err := r.err(); err != nil {
		return Token{}, err
	}
	if cfg.Scope != "" {
		grant.Set("scope", cfg.Scope)
	}
	req, err := cfg.tokenRequest(ctx, cfg.TokenURL, grant, cfg.TokenParams)
	if err != nil {
		return Token{}, err
	}
	return requestToken(m.doer(cfg), req, m.now())
}

// refresh troca o refresh token por um token novo (RFC 6749 §6).
func (m *TokenManager) refresh(ctx context.Context, cfg OAuth2Config, current Token) (Token, error) {
	target := cfg.RefreshURL
	if target == "" {
		target = cfg.TokenURL
	}
	if target == "" {
		return Token{}, &ConfigError{Kind: KindOAuth2, Fields: []FieldError{missingField("accessTokenUrl")}}
	}
	grant := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {current.RefreshToken.Reveal()}}
	req, err := cfg.tokenRequest(ctx, target, grant, cfg.RefreshParams)
	if err != nil {
		return Token{}, err
	}
	next, err := requestToken(m.doer(cfg), req, m.now())
	if err != nil {
		return Token{}, err
	}
	// Com rotação, o servidor manda um refresh token novo e o antigo morre;
	// sem rotação ele não manda nenhum, e o antigo continua valendo. O mesmo
	// raciocínio serve ao escopo e ao id_token, que só vêm quando mudam.
	if next.RefreshToken.IsZero() {
		next.RefreshToken = current.RefreshToken
	}
	if next.IDToken.IsZero() {
		next.IDToken = current.IDToken
	}
	if next.Scope == "" {
		next.Scope = current.Scope
	}
	return next, nil
}

// Exchange troca o código de autorização por um token (RFC 6749 §4.1.3) e o
// guarda. verifier é o que OAuth2Config.AuthCodeURL devolveu, e redirectURI o
// mesmo que foi para lá: o servidor confere os dois contra o pedido de
// autorização.
//
// A troca acontece aqui, no servidor do Resqui, e não na página: o segredo do
// cliente nunca vai ao navegador.
func (m *TokenManager) Exchange(ctx context.Context, cfg OAuth2Config, code string, verifier Secret, redirectURI string) (Token, error) {
	r := &reader{kind: KindOAuth2}
	if cfg.TokenURL == "" {
		r.missing("accessTokenUrl")
	}
	if err := r.err(); err != nil {
		return Token{}, err
	}
	if code == "" {
		return Token{}, i18n.New("trocar código de autorização: código vazio")
	}
	if redirectURI == "" {
		redirectURI = cfg.RedirectURI
	}
	grant := url.Values{"grant_type": {GrantAuthorizationCode}, "code": {code}}
	if redirectURI != "" {
		grant.Set("redirect_uri", redirectURI)
	}
	if !verifier.IsZero() {
		grant.Set("code_verifier", verifier.Reveal())
	}
	req, err := cfg.tokenRequest(ctx, cfg.TokenURL, grant, cfg.TokenParams)
	if err != nil {
		return Token{}, err
	}
	key := cfg.CacheKey()
	unlock, err := m.acquire(ctx, key)
	if err != nil {
		return Token{}, err
	}
	defer unlock()
	t, err := requestToken(m.doer(cfg), req, m.now())
	if err != nil {
		return Token{}, i18n.Errorf("trocar código de autorização: %w", err)
	}
	return t, m.save(ctx, key, t)
}

// Save guarda um token obtido por fora — o do fluxo implícito, lido por
// ParseRedirect de uma URL colada — como o token da configuração.
func (m *TokenManager) Save(ctx context.Context, cfg OAuth2Config, t Token) error {
	if t.AccessToken.IsZero() {
		return i18n.New("guardar token: token vazio")
	}
	key := cfg.CacheKey()
	unlock, err := m.acquire(ctx, key)
	if err != nil {
		return err
	}
	defer unlock()
	return m.save(ctx, key, t)
}

// Stored devolve o token guardado para a configuração, sem tocar a rede e sem
// olhar a validade. É o que a interface mostra: há token, e até quando.
func (m *TokenManager) Stored(ctx context.Context, cfg OAuth2Config) (Token, bool, error) {
	return m.load(ctx, cfg.CacheKey())
}

// Cached devolve o token guardado para a configuração se ele ainda vale, sem
// tocar a rede, sem renovar e sem esperar a vez de ninguém. É o que serve a
// quem só monta a requisição sem enviá-la (código gerado, prévia, abertura de
// WebSocket): usar o token que já existe pode, mas sair buscando ou renovando
// um só para mostrar a requisição seria um efeito que ninguém pediu. ok é
// falso sem token ou com o token vencido pelo relógio do gerente.
func (m *TokenManager) Cached(ctx context.Context, cfg OAuth2Config) (Token, bool, error) {
	t, ok, err := m.load(ctx, cfg.CacheKey())
	if err != nil || !ok || t.Expired(m.now(), 0) {
		return Token{}, false, err
	}
	return t, true, nil
}

// Forget apaga o token guardado para a configuração.
func (m *TokenManager) Forget(ctx context.Context, cfg OAuth2Config) error {
	key := cfg.CacheKey()
	unlock, err := m.acquire(ctx, key)
	if err != nil {
		return err
	}
	defer unlock()
	if err := m.store.Delete(ctx, key); err != nil {
		return i18n.Errorf("apagar token guardado: %w", err)
	}
	return nil
}
