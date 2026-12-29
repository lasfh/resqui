package ai

import (
	"context"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Histórico do chat de IA: a tela grava a lista inteira e a lê ao abrir a aba.
// O cliente MCP é recusado nas seis operações; as de serviço não exigem o
// gerente de contêineres porque só acessam o banco.

// chatStore agrupa as operações do repositório e a tradução de erro para um
// tipo de dono. O contexto fica num fecho porque o catálogo só traduz literais.
type chatStore struct {
	get    func(ctx context.Context, id string) (ai.AIChat, error)
	save   func(ctx context.Context, id string, chat ai.AIChat) (ai.AIChat, error)
	delete func(ctx context.Context, id string) error
	failed func(err error) error
}

func (s *Service) serviceChatStore() chatStore {
	return chatStore{s.repo.GetServiceAIChat, s.repo.SaveServiceAIChat, s.repo.DeleteServiceAIChat,
		func(err error) error {
			return apperr.FromRepository(err, i18n.New("buscar serviço"))
		}}
}

func (s *Service) mockChatStore() chatStore {
	return chatStore{s.repo.GetMockAIChat, s.repo.SaveMockAIChat, s.repo.DeleteMockAIChat,
		func(err error) error { return apperr.FromRepository(err, i18n.New("buscar mock")) }}
}

// GetServiceChat devolve a conversa de um serviço.
func (s *Service) GetServiceChat(ctx context.Context, id string, fromMCP bool) (ai.AIChat, error) {
	return s.getAIChat(ctx, id, fromMCP, s.serviceChatStore())
}

// SaveServiceChat substitui a conversa de um serviço e devolve o que ficou gravado.
func (s *Service) SaveServiceChat(ctx context.Context, id string, chat ai.AIChat, fromMCP bool) (ai.AIChat, error) {
	return s.saveAIChat(ctx, id, chat, fromMCP, s.serviceChatStore())
}

// DeleteServiceChat apaga a conversa de um serviço.
func (s *Service) DeleteServiceChat(ctx context.Context, id string, fromMCP bool) error {
	return s.deleteAIChat(ctx, id, fromMCP, s.serviceChatStore())
}

// GetMockChat devolve a conversa de um mock.
func (s *Service) GetMockChat(ctx context.Context, id string, fromMCP bool) (ai.AIChat, error) {
	return s.getAIChat(ctx, id, fromMCP, s.mockChatStore())
}

// SaveMockChat substitui a conversa de um mock e devolve o que ficou gravado.
func (s *Service) SaveMockChat(ctx context.Context, id string, chat ai.AIChat, fromMCP bool) (ai.AIChat, error) {
	return s.saveAIChat(ctx, id, chat, fromMCP, s.mockChatStore())
}

// DeleteMockChat apaga a conversa de um mock.
func (s *Service) DeleteMockChat(ctx context.Context, id string, fromMCP bool) error {
	return s.deleteAIChat(ctx, id, fromMCP, s.mockChatStore())
}

func (s *Service) getAIChat(ctx context.Context, id string, fromMCP bool, store chatStore) (ai.AIChat, error) {
	if err := s.CheckClient(ctx, fromMCP); err != nil {
		return ai.AIChat{}, err
	}
	chat, err := store.get(ctx, id)
	if err != nil {
		return ai.AIChat{}, store.failed(err)
	}
	return chat, nil
}

// saveAIChat valida antes de tocar no banco para que uma conversa inválida
// retorne InvalidInput mesmo se o dono não existir.
func (s *Service) saveAIChat(ctx context.Context, id string, chat ai.AIChat, fromMCP bool, store chatStore) (ai.AIChat, error) {
	if err := s.CheckClient(ctx, fromMCP); err != nil {
		return ai.AIChat{}, err
	}
	chat = chat.Sanitized()
	if err := chat.Validate(); err != nil {
		return ai.AIChat{}, apperr.Fail(apperr.InvalidInput, err)
	}
	saved, err := store.save(ctx, id, chat)
	if err != nil {
		return ai.AIChat{}, store.failed(err)
	}
	return saved, nil
}

func (s *Service) deleteAIChat(ctx context.Context, id string, fromMCP bool, store chatStore) error {
	if err := s.CheckClient(ctx, fromMCP); err != nil {
		return err
	}
	if err := store.delete(ctx, id); err != nil {
		return store.failed(err)
	}
	return nil
}
