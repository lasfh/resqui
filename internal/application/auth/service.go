// Package auth gerencia as sessões efêmeras da interface, os códigos de
// entrada descartáveis (abertura pelo aplicativo/indicador) e os tickets de
// uso único do WebSocket. Todo o estado vive apenas em memória e é descartado
// quando o processo encerra.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"sync"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// SessionKind distingue o canal de entrega de uma sessão de UI. Uma sessão
// emitida para cookie nunca é aceita no header X-Resqui-Token e vice-versa,
// impedindo que um canal seja convertido indevidamente no outro.
type SessionKind string

const (
	// KindCookie é usada pelo navegador em cookie HttpOnly; SameSite=Strict.
	KindCookie SessionKind = "cookie"
	// KindHeader é usada pela extensão do VS Code, onde o iframe cross-site
	// não envia cookies SameSite=Strict.
	KindHeader SessionKind = "header"
)

const (
	sessionTTL    = 24 * time.Hour
	loginCodeTTL  = 60 * time.Second
	wsTicketTTL   = 15 * time.Second
	failureWindow = time.Minute

	maxSessions = 256
	maxCodes    = 64
	maxTickets  = 128
	maxFailures = 30
)

var (
	// ErrRateLimited indica excesso recente de tentativas de autenticação falhas.
	ErrRateLimited = i18n.New("muitas tentativas de autenticação")
	// ErrInvalidCredentials indica token mestre ausente ou incorreto.
	ErrInvalidCredentials = i18n.New("credenciais inválidas")
	// ErrInvalidMode indica modo de sessão não suportado.
	ErrInvalidMode = i18n.New("modo de sessão inválido")
)

type sessionEntry struct {
	kind      SessionKind
	createdAt time.Time
	expiresAt time.Time
}

// Service guarda em memória as sessões, os códigos descartáveis e os tickets
// do WebSocket associados a um único token mestre.
type Service struct {
	masterToken string
	now         func() time.Time

	mu         sync.Mutex
	sessions   map[string]sessionEntry
	loginCodes map[string]time.Time
	wsTickets  map[string]time.Time
	failures   map[string][]time.Time
}

// NewService devolve um serviço de sessões em memória para masterToken.
// Com masterToken vazio, a autenticação fica desligada.
func NewService(masterToken string) *Service {
	return &Service{
		masterToken: masterToken,
		now:         time.Now,
		sessions:    make(map[string]sessionEntry),
		loginCodes:  make(map[string]time.Time),
		wsTickets:   make(map[string]time.Time),
		failures:    make(map[string][]time.Time),
	}
}

// AuthRequired informa se a instância exige credencial para acessar a API.
func (s *Service) AuthRequired() bool {
	return s.masterToken != ""
}

// AuthenticateMaster compara provided contra o token mestre em tempo constante.
// Sem token mestre configurado devolve false (fechado por padrão).
func (s *Service) AuthenticateMaster(provided string) bool {
	if s.masterToken == "" || provided == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(provided), []byte(s.masterToken)) == 1
}

// CreateSession cria uma nova sessão efêmera do tipo solicitado.
func (s *Service) CreateSession(kind SessionKind) (string, error) {
	if kind != KindCookie && kind != KindHeader {
		return "", ErrInvalidMode
	}
	id := randomToken()
	now := s.now()

	s.mu.Lock()
	defer s.mu.Unlock()

	s.pruneSessionsLocked(now)
	if len(s.sessions) >= maxSessions {
		s.evictOldestSessionLocked()
	}
	s.sessions[id] = sessionEntry{
		kind:      kind,
		createdAt: now,
		expiresAt: now.Add(sessionTTL),
	}
	return id, nil
}

// ValidateCookieSession verifica se id corresponde a uma sessão ativa de
// cookie e renova sua validade quando já passou da metade do TTL.
func (s *Service) ValidateCookieSession(id string) bool {
	return s.validateSession(id, KindCookie)
}

// ValidateHeaderSession verifica se id corresponde a uma sessão ativa de
// header e renova sua validade quando já passou da metade do TTL.
func (s *Service) ValidateHeaderSession(id string) bool {
	return s.validateSession(id, KindHeader)
}

func (s *Service) validateSession(id string, wantKind SessionKind) bool {
	if id == "" {
		return false
	}
	now := s.now()

	s.mu.Lock()
	defer s.mu.Unlock()

	entry, ok := s.sessions[id]
	if !ok {
		return false
	}
	if !now.Before(entry.expiresAt) {
		delete(s.sessions, id)
		return false
	}
	if entry.kind != wantKind {
		return false
	}
	// Janela deslizante: renova só após metade do prazo para reduzir escritas.
	if entry.expiresAt.Sub(now) <= sessionTTL/2 {
		entry.expiresAt = now.Add(sessionTTL)
		s.sessions[id] = entry
	}
	return true
}

// RevokeSession remove a sessão informada, se existir.
func (s *Service) RevokeSession(id string) {
	if id == "" {
		return
	}
	s.mu.Lock()
	delete(s.sessions, id)
	s.mu.Unlock()
}

// IssueLoginCode gera um código descartável de uso único para abrir a
// interface autenticada no navegador sem expor o token mestre na URL.
func (s *Service) IssueLoginCode() (string, error) {
	code := randomToken()
	now := s.now()

	s.mu.Lock()
	defer s.mu.Unlock()

	pruneExpiringLocked(s.loginCodes, now)
	if len(s.loginCodes) >= maxCodes {
		evictSoonestLocked(s.loginCodes)
	}
	s.loginCodes[code] = now.Add(loginCodeTTL)
	return code, nil
}

// ExchangeLoginCode consome atomicamente um código válido e devolve o id de
// uma nova sessão de cookie. Códigos ausentes, expirados ou reutilizados
// retornam ("", false).
func (s *Service) ExchangeLoginCode(code string) (string, bool) {
	if code == "" {
		return "", false
	}
	now := s.now()

	s.mu.Lock()
	defer s.mu.Unlock()

	exp, ok := s.loginCodes[code]
	if !ok {
		return "", false
	}
	// Apaga antes de verificar expiração para garantir uso único atômico.
	delete(s.loginCodes, code)
	if !now.Before(exp) {
		return "", false
	}

	s.pruneSessionsLocked(now)
	if len(s.sessions) >= maxSessions {
		s.evictOldestSessionLocked()
	}
	sid := randomToken()
	s.sessions[sid] = sessionEntry{
		kind:      KindCookie,
		createdAt: now,
		expiresAt: now.Add(sessionTTL),
	}
	return sid, true
}

// IssueWSTicket gera um ticket descartável de uso único para o handshake do
// WebSocket em clientes que não usam cookie (iframe do VS Code).
func (s *Service) IssueWSTicket() (string, error) {
	ticket := randomToken()
	now := s.now()

	s.mu.Lock()
	defer s.mu.Unlock()

	pruneExpiringLocked(s.wsTickets, now)
	if len(s.wsTickets) >= maxTickets {
		evictSoonestLocked(s.wsTickets)
	}
	s.wsTickets[ticket] = now.Add(wsTicketTTL)
	return ticket, nil
}

// ConsumeWSTicket consome atomicamente um ticket de WebSocket válido.
func (s *Service) ConsumeWSTicket(ticket string) bool {
	if ticket == "" {
		return false
	}
	now := s.now()

	s.mu.Lock()
	defer s.mu.Unlock()

	exp, ok := s.wsTickets[ticket]
	if !ok {
		return false
	}
	delete(s.wsTickets, ticket)
	return now.Before(exp)
}

// AllowAttempt informa se clientKey ainda não atingiu o limite de falhas na
// janela recente. Acertos não consomem cota.
func (s *Service) AllowAttempt(clientKey string) bool {
	now := s.now()

	s.mu.Lock()
	defer s.mu.Unlock()

	recent := s.pruneFailuresLocked(clientKey, now)
	return len(recent) < maxFailures
}

// RecordFailure contabiliza uma tentativa falha de autenticação para clientKey.
func (s *Service) RecordFailure(clientKey string) {
	now := s.now()

	s.mu.Lock()
	defer s.mu.Unlock()

	recent := s.pruneFailuresLocked(clientKey, now)
	s.failures[clientKey] = append(recent, now)
}

func (s *Service) pruneSessionsLocked(now time.Time) {
	for id, entry := range s.sessions {
		if !now.Before(entry.expiresAt) {
			delete(s.sessions, id)
		}
	}
}

func (s *Service) evictOldestSessionLocked() {
	var oldestID string
	var oldestAt time.Time
	first := true
	for id, entry := range s.sessions {
		if first || entry.expiresAt.Before(oldestAt) {
			oldestID, oldestAt, first = id, entry.expiresAt, false
		}
	}
	if !first {
		delete(s.sessions, oldestID)
	}
}

func (s *Service) pruneFailuresLocked(clientKey string, now time.Time) []time.Time {
	cutoff := now.Add(-failureWindow)
	orig := s.failures[clientKey]
	if len(orig) == 0 {
		return nil
	}
	kept := orig[:0]
	for _, ts := range orig {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) == 0 {
		delete(s.failures, clientKey)
		return nil
	}
	s.failures[clientKey] = kept
	return kept
}

func pruneExpiringLocked(m map[string]time.Time, now time.Time) {
	for k, exp := range m {
		if !now.Before(exp) {
			delete(m, k)
		}
	}
}

func evictSoonestLocked(m map[string]time.Time) {
	var oldestKey string
	var oldestExp time.Time
	first := true
	for k, exp := range m {
		if first || exp.Before(oldestExp) {
			oldestKey, oldestExp, first = k, exp, false
		}
	}
	if !first {
		delete(m, oldestKey)
	}
}

// randomToken gera 256 bits de entropia em base64 de URL sem preenchimento.
func randomToken() string {
	b := make([]byte, 32)
	// Read do crypto/rand não devolve erro: falha de entropia aborta o processo.
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
