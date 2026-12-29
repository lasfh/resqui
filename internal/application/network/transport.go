package network

import (
	"context"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/i18n"
	domnet "github.com/lasfh/resqui/internal/domain/network"
)

// TransportPreference persiste proxy, CA extra e certificados de cliente no config.json.
type TransportPreference interface {
	Transport() domnet.TransportSettings
	SetTransport(cfg domnet.TransportSettings) error
}

// TransportValidator confere se os arquivos PEM informados existem e são válidos.
type TransportValidator func(cfg domnet.TransportSettings) error

// GetTransport devolve as configurações globais de proxy, CA extra e mTLS.
// Recusa chamadas do cliente MCP para evitar vazamento de senhas de chave ou
// credenciais contidas na URL de proxy.
func (s *Service) GetTransport(_ context.Context, fromMCP bool) (domnet.TransportSettings, error) {
	if fromMCP {
		return domnet.TransportSettings{}, apperr.Fail(apperr.Forbidden,
			i18n.New("o cliente MCP não pode consultar as configurações de proxy ou certificados TLS"))
	}
	tp, ok := s.pref.(TransportPreference)
	if !ok {
		return domnet.TransportSettings{}, nil
	}
	return tp.Transport().Sanitized(), nil
}

// SetTransport valida e salva proxy, CA extra e certificados de cliente.
// Recusa chamadas vindas do cliente MCP para impedir leitura de arquivos locais
// arbitrários ou redirecionamento de tráfego por agentes.
func (s *Service) SetTransport(ctx context.Context, cfg domnet.TransportSettings, fromMCP bool) (domnet.TransportSettings, error) {
	if fromMCP {
		return domnet.TransportSettings{}, apperr.Fail(apperr.Forbidden,
			i18n.New("o cliente MCP não pode alterar as configurações de proxy ou certificados TLS"))
	}
	cfg = cfg.Sanitized()
	if err := cfg.Validate(); err != nil {
		return domnet.TransportSettings{}, apperr.Fail(apperr.InvalidInput, err)
	}
	tp, ok := s.pref.(TransportPreference)
	if !ok {
		return domnet.TransportSettings{}, apperr.Fail(apperr.NotImplemented,
			i18n.New("a configuração de proxy e certificados não está disponível neste processo"))
	}
	if s.validateTransport != nil {
		if err := s.validateTransport(cfg); err != nil {
			return domnet.TransportSettings{}, apperr.Fail(apperr.InvalidInput, err)
		}
	}
	if err := tp.SetTransport(cfg); err != nil {
		return domnet.TransportSettings{}, apperr.Fail(apperr.Internal,
			i18n.Errorf("salvar configuração de transporte: %w", err))
	}
	if s.log != nil {
		// Nunca registra senha de chave nem credenciais de URL de proxy.
		s.log.InfoContext(ctx, "configuração de transporte atualizada",
			"has_proxy", cfg.ProxyURL != "",
			"has_extra_ca", cfg.ExtraCAFile != "",
			"client_certs", len(cfg.ClientCerts))
	}
	return cfg, nil
}
