// Package mcpsetup coordena a inspeção, instalação e remoção do servidor MCP
// do Resqui nos arquivos de configuração dos aplicativos de IA do usuário.
package mcpsetup

import (
	"context"
	"errors"
	"log/slog"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/i18n"
	dommcp "github.com/lasfh/resqui/internal/domain/mcpsetup"
)

// Store lê e atualiza os arquivos de configuração dos clientes de IA suportados.
type Store interface {
	Inspect(ctx context.Context) (dommcp.Status, error)
	Install(ctx context.Context, clientID string, readOnly bool) (dommcp.Status, error)
	Uninstall(ctx context.Context, clientID string) (dommcp.Status, error)
}

// Service expõe os casos de uso de configuração MCP com as travas de segurança
// (bloqueio de chamadas vindas de agentes MCP e validação de lista fechada).
type Service struct {
	store   Store
	managed bool
	log     *slog.Logger
}

// NewService cria o serviço de configuração MCP. store pode ser nil em testes
// ou execuções que não devem acessar arquivos do usuário.
func NewService(store Store, managed bool, log *slog.Logger) *Service {
	return &Service{store: store, managed: managed, log: log}
}

// Get devolve o comando MCP do Resqui e o estado de cada cliente suportado.
func (s *Service) Get(ctx context.Context, fromMCP bool) (dommcp.Status, error) {
	if fromMCP {
		return dommcp.Status{}, apperr.Fail(apperr.Forbidden,
			i18n.New("o cliente MCP não pode consultar as configurações dos aplicativos de IA"))
	}
	if s.store == nil {
		return dommcp.Status{
			Available: false,
			Managed:   s.managed,
			Clients:   []dommcp.ClientStatus{},
		}, nil
	}
	st, err := s.store.Inspect(ctx)
	if err != nil {
		return dommcp.Status{}, apperr.Fail(apperr.Internal,
			i18n.Errorf("inspecionar clientes MCP: %w", err))
	}
	st.Managed = s.managed
	if st.Clients == nil {
		st.Clients = []dommcp.ClientStatus{}
	}
	return st, nil
}

// Install grava ou atualiza a entrada "resqui" no arquivo do cliente informado.
func (s *Service) Install(ctx context.Context, clientID string, readOnly, fromMCP bool) (dommcp.Status, error) {
	if fromMCP {
		return dommcp.Status{}, apperr.Fail(apperr.Forbidden,
			i18n.New("o cliente MCP não pode alterar as configurações dos aplicativos de IA"))
	}
	if !dommcp.IsValidClientID(clientID) {
		return dommcp.Status{}, apperr.Fail(apperr.InvalidInput,
			i18n.Errorf("cliente MCP não suportado: %q", clientID))
	}
	if s.store == nil {
		return dommcp.Status{}, apperr.Fail(apperr.NotImplemented,
			i18n.New("a configuração automática de MCP não está disponível neste processo"))
	}
	st, err := s.store.Install(ctx, clientID, readOnly)
	if err != nil {
		return dommcp.Status{}, mapStoreErr(err, "configurar cliente MCP: %w")
	}
	st.Managed = s.managed
	if st.Clients == nil {
		st.Clients = []dommcp.ClientStatus{}
	}
	return st, nil
}

// Uninstall remove apenas a entrada "resqui" do arquivo do cliente informado.
func (s *Service) Uninstall(ctx context.Context, clientID string, fromMCP bool) (dommcp.Status, error) {
	if fromMCP {
		return dommcp.Status{}, apperr.Fail(apperr.Forbidden,
			i18n.New("o cliente MCP não pode alterar as configurações dos aplicativos de IA"))
	}
	if !dommcp.IsValidClientID(clientID) {
		return dommcp.Status{}, apperr.Fail(apperr.InvalidInput,
			i18n.Errorf("cliente MCP não suportado: %q", clientID))
	}
	if s.store == nil {
		return dommcp.Status{}, apperr.Fail(apperr.NotImplemented,
			i18n.New("a configuração automática de MCP não está disponível neste processo"))
	}
	st, err := s.store.Uninstall(ctx, clientID)
	if err != nil {
		return dommcp.Status{}, mapStoreErr(err, "remover cliente MCP: %w")
	}
	st.Managed = s.managed
	if st.Clients == nil {
		st.Clients = []dommcp.ClientStatus{}
	}
	return st, nil
}

func mapStoreErr(err error, msg string) error {
	if errors.Is(err, dommcp.ErrMalformedConfig) {
		return apperr.Fail(apperr.Conflict,
			i18n.Errorf("o arquivo de configuração do aplicativo não é um JSON válido e não foi alterado: %w", err))
	}
	return apperr.Fail(apperr.Internal, i18n.Errorf(msg, err))
}
