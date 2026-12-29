package keyring

import (
	"context"
	"errors"
	"log/slog"

	"github.com/lasfh/resqui/internal/domain/ai"
)

// ServiceName é o nome do serviço gravado no chaveiro do sistema operacional.
const ServiceName = "resqui"

// FallbackStore é o armazenamento de reserva usado quando o chaveiro está
// indisponível, sem escopo ou quando ainda existem chaves legadas no SQLite.
type FallbackStore interface {
	ReadAIProviderKey(ctx context.Context, provider string) (string, error)
	SaveAIProviderKey(ctx context.Context, provider, key string) error
	DeleteAIProviderKey(ctx context.Context, provider string) error
}

// ProviderKeyStore persiste chaves de provedores de IA no chaveiro do sistema
// com escopo por banco (`<scope>:<provider>`), fazendo fallback automático no
// SQLite quando o chaveiro não estiver disponível.
type ProviderKeyStore struct {
	backend  Backend
	fallback FallbackStore
	scope    string
	log      *slog.Logger
}

// NewProviderKeyStore devolve um ProviderKeyStore concreto. backend nil ou
// scope vazio desativam o uso do chaveiro e delegam tudo diretamente ao
// fallback.
func NewProviderKeyStore(backend Backend, fallback FallbackStore, scope string, log *slog.Logger) *ProviderKeyStore {
	return &ProviderKeyStore{
		backend:  backend,
		fallback: fallback,
		scope:    scope,
		log:      log,
	}
}

func (s *ProviderKeyStore) usesKeyring() bool {
	return s.backend != nil && s.scope != ""
}

func (s *ProviderKeyStore) account(provider string) string {
	return s.scope + ":" + provider
}

// ReadAIKey devolve a chave salva da Anthropic.
func (s *ProviderKeyStore) ReadAIKey(ctx context.Context) (string, error) {
	return s.ReadAIProviderKey(ctx, ai.AIProviderAnthropic)
}

// ReadAIProviderKey lê primeiro do chaveiro do sistema (escopado pelo banco) e,
// caso não exista ou o chaveiro esteja indisponível, tenta o SQLite.
func (s *ProviderKeyStore) ReadAIProviderKey(ctx context.Context, provider string) (string, error) {
	if !ai.AIProviderKeyAllowed(provider) {
		return "", nil
	}
	if s.usesKeyring() {
		secret, err := s.backend.Get(ctx, ServiceName, s.account(provider))
		if err == nil && secret != "" {
			return secret, nil
		}
		if err != nil && !errors.Is(err, ErrNotFound) && s.log != nil {
			s.log.WarnContext(ctx, "chaveiro indisponível ao ler chave de IA; usando fallback no SQLite",
				"provider", provider, "error", err)
		}
	}
	if s.fallback == nil {
		return "", nil
	}
	return s.fallback.ReadAIProviderKey(ctx, provider)
}

// SaveAIProviderKey valida o provedor e a chave, tenta gravar no chaveiro do
// sistema e limpa qualquer cópia legada no SQLite. Quando o chaveiro falha ou
// está indisponível, grava no SQLite como fallback sem registrar o segredo.
func (s *ProviderKeyStore) SaveAIProviderKey(ctx context.Context, provider, key string) error {
	if err := ai.ValidateAIKeyProvider(provider); err != nil {
		return err
	}
	if err := ai.ValidateAIKey(key); err != nil {
		return err
	}
	if s.usesKeyring() {
		if err := s.backend.Set(ctx, ServiceName, s.account(provider), key); err == nil {
			// Remove eventual cópia antiga em texto claro no SQLite.
			if s.fallback != nil {
				if delErr := s.fallback.DeleteAIProviderKey(ctx, provider); delErr != nil && s.log != nil {
					s.log.WarnContext(ctx, "não foi possível remover cópia legada da chave no SQLite",
						"provider", provider, "error", delErr)
				}
			}
			return nil
		} else if s.log != nil {
			s.log.WarnContext(ctx, "chaveiro indisponível ao gravar chave de IA; usando fallback no SQLite",
				"provider", provider, "error", err)
		}
	}
	if s.fallback == nil {
		return ErrUnavailable
	}
	return s.fallback.SaveAIProviderKey(ctx, provider, key)
}

// DeleteAIProviderKey remove a chave tanto do chaveiro quanto do SQLite.
func (s *ProviderKeyStore) DeleteAIProviderKey(ctx context.Context, provider string) error {
	if err := ai.ValidateAIKeyProvider(provider); err != nil {
		return err
	}
	if s.usesKeyring() {
		if err := s.backend.Delete(ctx, ServiceName, s.account(provider)); err != nil && !errors.Is(err, ErrNotFound) && s.log != nil {
			s.log.WarnContext(ctx, "não foi possível remover chave de IA do chaveiro",
				"provider", provider, "error", err)
		}
	}
	if s.fallback == nil {
		return nil
	}
	return s.fallback.DeleteAIProviderKey(ctx, provider)
}
