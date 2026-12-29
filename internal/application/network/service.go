// Package network concentra o caso de uso de configuração do acesso na rede
// (leitura e troca dinâmica da escuta e da preferência).
package network

import (
	"context"
	"log/slog"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/i18n"
	domnet "github.com/lasfh/resqui/internal/domain/network"
)

// Preference persiste a escolha do computador para exposição na rede.
type Preference interface {
	AllowLAN() bool
	SetAllowLAN(allow bool) error
}

// Applier aplica a escolha em tempo de execução nas escutas HTTP da API e dos
// mocks, informando também se a instância é gerenciada (ex.: VS Code).
type Applier interface {
	AllowLAN() bool
	Managed() bool
	LANAddresses() []string
	ApplyLAN(ctx context.Context, allow bool) error
}

// Service coordena a leitura e alteração da exposição na rede e do transporte.
type Service struct {
	pref              Preference
	applier           Applier
	validateTransport TransportValidator
	log               *slog.Logger
}

// WithTransportValidator injeta a validação dos arquivos PEM de CA/mTLS.
func (s *Service) WithTransportValidator(fn TransportValidator) *Service {
	s.validateTransport = fn
	return s
}

// NewService devolve o serviço de acesso na rede. pref e applier podem ser nil
// (ex.: testes ou processos sem configuração persistente).
func NewService(pref Preference, applier Applier, log *slog.Logger) *Service {
	return &Service{pref: pref, applier: applier, log: log}
}

// Get devolve o estado efetivo da exposição de rede desta instância.
func (s *Service) Get(_ context.Context) domnet.Status {
	managed := s.applier != nil && s.applier.Managed()
	available := !managed && s.pref != nil && s.applier != nil
	allowLAN := s.applier != nil && s.applier.AllowLAN()
	addrs := []string{}
	if s.applier != nil {
		if list := s.applier.LANAddresses(); len(list) > 0 {
			addrs = append([]string(nil), list...)
		}
	}
	return domnet.Status{
		AllowLAN:  allowLAN,
		Available: available,
		Managed:   managed,
		Addresses: addrs,
	}
}

// Set atualiza dinamicamente a exposição na rede e persiste a preferência. A
// alteração é recusada para o cliente MCP e para instâncias gerenciadas.
func (s *Service) Set(ctx context.Context, allowLAN, fromMCP bool) (domnet.Status, error) {
	if fromMCP {
		return domnet.Status{}, apperr.Fail(apperr.Forbidden,
			i18n.New("o cliente MCP não pode alterar o acesso na rede local"))
	}
	if s.applier != nil && s.applier.Managed() {
		return domnet.Status{}, apperr.Fail(apperr.Forbidden,
			i18n.New("o acesso na rede local não está disponível no modo gerenciado"))
	}
	if s.pref == nil || s.applier == nil {
		return domnet.Status{}, apperr.Fail(apperr.NotImplemented,
			i18n.New("a configuração de acesso na rede local não está disponível neste processo"))
	}

	prev := s.applier.AllowLAN()
	if err := s.applier.ApplyLAN(ctx, allowLAN); err != nil {
		return domnet.Status{}, apperr.Fail(apperr.Internal,
			i18n.Errorf("aplicar acesso na rede local: %w", err))
	}
	if err := s.pref.SetAllowLAN(allowLAN); err != nil {
		if rbErr := s.applier.ApplyLAN(ctx, prev); rbErr != nil && s.log != nil {
			s.log.ErrorContext(ctx, "não foi possível reverter o acesso na rede local após erro ao salvar", "error", rbErr)
		}
		return domnet.Status{}, apperr.Fail(apperr.Internal,
			i18n.Errorf("salvar acesso na rede local: %w", err))
	}

	status := s.Get(ctx)
	if s.log != nil {
		s.log.InfoContext(ctx, "acesso na rede local atualizado", "allow_lan", allowLAN, "addresses", status.Addresses)
	}
	return status, nil
}
