// Package update coordena a verificação periódica e manual de novas versões
// do Resqui, respeitando a preferência do usuário e o modo gerenciado.
package update

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/i18n"
	domupdate "github.com/lasfh/resqui/internal/domain/update"
)

const (
	// DefaultInterval é o intervalo entre verificações automáticas em segundo plano.
	DefaultInterval = 12 * time.Hour

	defaultInitialDelay = 5 * time.Second
	errFetchMessage     = "não foi possível verificar atualizações agora"
)

// Preference persiste a escolha do computador para verificação de atualizações.
type Preference interface {
	UpdateCheckEnabled() bool
	SetUpdateCheckEnabled(enabled bool) error
}

// Fetcher consulta a última release estável publicada.
type Fetcher interface {
	FetchLatest(ctx context.Context) (domupdate.Release, error)
}

// Service mantém o último estado conhecido da verificação de atualizações.
type Service struct {
	currentVersion string
	managed        bool
	pref           Preference
	fetcher        Fetcher
	log            *slog.Logger

	interval     time.Duration
	initialDelay time.Duration
	now          func() time.Time
	wake         chan struct{}

	// fetchMu serializa chamadas de rede sem segurar mu durante o I/O.
	fetchMu sync.Mutex

	mu          sync.Mutex
	latest      domupdate.Release
	checkedAt   *time.Time
	fetchFailed bool
}

// NewService devolve o serviço de verificação de atualizações. pref e fetcher
// podem ser nil (ex.: testes ou processos sem verificação externa).
func NewService(currentVersion string, managed bool, pref Preference, fetcher Fetcher, log *slog.Logger) *Service {
	return &Service{
		currentVersion: currentVersion,
		managed:        managed,
		pref:           pref,
		fetcher:        fetcher,
		log:            log,
		interval:       DefaultInterval,
		initialDelay:   defaultInitialDelay,
		now:            time.Now,
		wake:           make(chan struct{}, 1),
	}
}

// Status devolve o retrato atual da verificação de atualizações.
func (s *Service) Status(ctx context.Context) domupdate.Status {
	available := !s.managed && s.pref != nil && s.fetcher != nil
	enabled := available && s.pref.UpdateCheckEnabled()

	s.mu.Lock()
	defer s.mu.Unlock()

	var checkedAt *time.Time
	if s.checkedAt != nil {
		t := *s.checkedAt
		checkedAt = &t
	}
	updateAvailable := enabled && s.latest.Version != "" && domupdate.IsNewer(s.currentVersion, s.latest.Version)
	status := domupdate.Status{
		CurrentVersion:  domupdate.NormalizeVersion(s.currentVersion),
		Enabled:         enabled,
		Available:       available,
		Managed:         s.managed,
		UpdateAvailable: updateAvailable,
		CheckedAt:       checkedAt,
	}
	if enabled && s.latest.Version != "" {
		status.LatestVersion = s.latest.Version
		status.ReleaseURL = s.latest.URL
	}
	if enabled && s.fetchFailed {
		status.LastError = i18n.T(i18n.FromContext(ctx), errFetchMessage)
	}
	return status
}

// SetEnabled liga ou desliga a verificação automática e persiste a escolha.
func (s *Service) SetEnabled(ctx context.Context, enabled, fromMCP bool) (domupdate.Status, error) {
	if fromMCP {
		return domupdate.Status{}, apperr.Fail(apperr.Forbidden,
			i18n.New("o cliente MCP não pode alterar a verificação de atualizações"))
	}
	if s.managed {
		return domupdate.Status{}, apperr.Fail(apperr.Forbidden,
			i18n.New("a verificação de atualizações não está disponível no modo gerenciado"))
	}
	if s.pref == nil || s.fetcher == nil {
		return domupdate.Status{}, apperr.Fail(apperr.NotImplemented,
			i18n.New("a verificação de atualizações não está disponível neste processo"))
	}
	if err := s.pref.SetUpdateCheckEnabled(enabled); err != nil {
		return domupdate.Status{}, apperr.Fail(apperr.Internal,
			i18n.Errorf("salvar preferência de atualizações: %w", err))
	}

	s.mu.Lock()
	if !enabled {
		s.fetchFailed = false
	}
	s.mu.Unlock()

	if enabled {
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
	return s.Status(ctx), nil
}

// CheckNow dispara uma verificação imediata mesmo que o polling automático
// esteja desligado, respeitando apenas a trava de MCP e modo gerenciado.
func (s *Service) CheckNow(ctx context.Context, fromMCP bool) (domupdate.Status, error) {
	if fromMCP {
		return domupdate.Status{}, apperr.Fail(apperr.Forbidden,
			i18n.New("o cliente MCP não pode disparar a verificação de atualizações"))
	}
	if s.managed {
		return domupdate.Status{}, apperr.Fail(apperr.Forbidden,
			i18n.New("a verificação de atualizações não está disponível no modo gerenciado"))
	}
	if s.fetcher == nil {
		return domupdate.Status{}, apperr.Fail(apperr.NotImplemented,
			i18n.New("a verificação de atualizações não está disponível neste processo"))
	}
	s.check(ctx)
	return s.Status(ctx), nil
}

// Start inicia o ciclo de verificação em segundo plano vinculado a ctx.
func (s *Service) Start(ctx context.Context) {
	if s.managed || s.pref == nil || s.fetcher == nil {
		return
	}
	go s.loop(ctx)
}

func (s *Service) loop(ctx context.Context) {
	if s.initialDelay > 0 {
		timer := time.NewTimer(s.initialDelay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
	if s.pref.UpdateCheckEnabled() {
		s.check(ctx)
	}

	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if s.pref.UpdateCheckEnabled() {
				s.check(ctx)
			}
		case <-s.wake:
			s.mu.Lock()
			neverChecked := s.checkedAt == nil
			s.mu.Unlock()
			if neverChecked && s.pref.UpdateCheckEnabled() {
				s.check(ctx)
			}
		}
	}
}

func (s *Service) check(ctx context.Context) {
	s.fetchMu.Lock()
	defer s.fetchMu.Unlock()

	rel, err := s.fetcher.FetchLatest(ctx)
	now := s.now()

	s.mu.Lock()
	defer s.mu.Unlock()
	s.checkedAt = &now
	if err != nil {
		s.fetchFailed = true
		if s.log != nil {
			s.log.WarnContext(ctx, "não foi possível verificar atualizações", "error", err)
		}
		return
	}
	s.fetchFailed = false
	s.latest = rel
}

// AvailableUpdate informa rapidamente à bandeja se há uma nova versão pronta.
func (s *Service) AvailableUpdate() (version, url string, ok bool) {
	if s.managed || s.pref == nil || s.fetcher == nil || !s.pref.UpdateCheckEnabled() {
		return "", "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.latest.Version == "" || !domupdate.IsNewer(s.currentVersion, s.latest.Version) {
		return "", "", false
	}
	return s.latest.Version, s.latest.URL, true
}
