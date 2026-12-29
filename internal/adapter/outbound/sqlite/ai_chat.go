package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Histórico do chat de IA: uma linha de ai_chats por serviço ou mock. Ler,
// gravar e apagar exigem que o dono exista (ErrNotFound) para que a UI detecte
// abas órfãs; o histórico não entra na exportação nem é lido na geração.

// chatOwner é a tabela do dono e a coluna de ai_chats que aponta para ele.
// Os dois só vêm das constantes abaixo, nunca de quem chama: é por isso que
// podem entrar no texto do SQL.
type chatOwner struct {
	table, column string
}

var (
	// serviceChatOwner é o dono do histórico de um serviço em contêiner.
	serviceChatOwner = chatOwner{table: "mock_services", column: "service_id"}
	// mockChatOwner é o dono do histórico de um mock.
	mockChatOwner = chatOwner{table: "mocks", column: "mock_id"}
)

// GetServiceAIChat devolve o histórico do serviço; sem conversa, a lista vazia.
func (s *Repository) GetServiceAIChat(ctx context.Context, serviceID string) (ai.AIChat, error) {
	return s.readChat(ctx, serviceChatOwner, serviceID)
}

// GetMockAIChat devolve o histórico do mock; sem conversa, a lista vazia.
func (s *Repository) GetMockAIChat(ctx context.Context, mockID string) (ai.AIChat, error) {
	return s.readChat(ctx, mockChatOwner, mockID)
}

// SaveServiceAIChat grava a lista inteira do serviço (saneada e validada) e
// devolve o que ficou gravado.
func (s *Repository) SaveServiceAIChat(ctx context.Context, serviceID string, chat ai.AIChat) (ai.AIChat, error) {
	return s.saveChat(ctx, serviceChatOwner, serviceID, chat)
}

// SaveMockAIChat grava a lista inteira do mock (saneada e validada) e devolve
// o que ficou gravado.
func (s *Repository) SaveMockAIChat(ctx context.Context, mockID string, chat ai.AIChat) (ai.AIChat, error) {
	return s.saveChat(ctx, mockChatOwner, mockID, chat)
}

// DeleteServiceAIChat apaga o histórico do serviço. Sem conversa gravada não
// é erro: limpar o que já está limpo dá no mesmo.
func (s *Repository) DeleteServiceAIChat(ctx context.Context, serviceID string) error {
	return s.deleteChat(ctx, serviceChatOwner, serviceID)
}

// DeleteMockAIChat apaga o histórico do mock, com a regra de
// DeleteServiceAIChat.
func (s *Repository) DeleteMockAIChat(ctx context.Context, mockID string) error {
	return s.deleteChat(ctx, mockChatOwner, mockID)
}

// readChat lê o dono e a conversa numa consulta só: o LEFT JOIN separa o dono
// que não existe (nenhuma linha) do que existe sem conversa (entries nulo).
func (s *Repository) readChat(ctx context.Context, owner chatOwner, id string) (ai.AIChat, error) {
	var entries sql.NullString
	err := s.db.QueryRowContext(ctx, `
		SELECT c.entries FROM `+owner.table+` d LEFT JOIN ai_chats c ON c.`+owner.column+` = d.id
		WHERE d.id = ?`, id).Scan(&entries)
	if errors.Is(err, sql.ErrNoRows) {
		return ai.AIChat{}, shared.ErrNotFound
	}
	if err != nil {
		return ai.AIChat{}, i18n.Errorf("ler a conversa com a IA: %w", err)
	}
	chat := ai.AIChat{Entries: []ai.AIChatEntry{}}
	decodeJSON(entries.String, &chat.Entries)
	if chat.Entries == nil {
		// Um "null" gravado à mão não pode virar null na resposta.
		chat.Entries = []ai.AIChatEntry{}
	}
	return chat, nil
}

// saveChat confere o dono e faz o upsert na mesma transação: entre a
// conferência e a escrita o dono não pode sumir, e a chave estrangeira
// sozinha responderia com o texto do SQLite em vez de "não encontrado".
func (s *Repository) saveChat(ctx context.Context, owner chatOwner, id string, chat ai.AIChat) (ai.AIChat, error) {
	chat = chat.Sanitized()
	if err := chat.Validate(); err != nil {
		return ai.AIChat{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ai.AIChat{}, i18n.Errorf("gravar a conversa com a IA: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := checkOwner(ctx, tx, owner, id); err != nil {
		return ai.AIChat{}, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO ai_chats (`+owner.column+`, entries, updated_at) VALUES (?, ?, ?)
		ON CONFLICT (`+owner.column+`) DO UPDATE SET entries = excluded.entries, updated_at = excluded.updated_at`,
		id, encodeJSON(chat.Entries), time.Now().UTC().Format(ts)); err != nil {
		return ai.AIChat{}, i18n.Errorf("gravar a conversa com a IA: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return ai.AIChat{}, i18n.Errorf("gravar a conversa com a IA: %w", err)
	}
	return chat, nil
}

// deleteChat apaga a conversa do dono, conferindo na mesma transação que ele
// existe (ErrNotFound). Sem conversa gravada, não apaga nada e não é erro.
func (s *Repository) deleteChat(ctx context.Context, owner chatOwner, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return i18n.Errorf("apagar a conversa com a IA: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := checkOwner(ctx, tx, owner, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM ai_chats WHERE `+owner.column+` = ?`, id); err != nil {
		return i18n.Errorf("apagar a conversa com a IA: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return i18n.Errorf("apagar a conversa com a IA: %w", err)
	}
	return nil
}

// checkOwner devolve ErrNotFound quando o serviço ou o mock não existe.
func checkOwner(ctx context.Context, q reader, owner chatOwner, id string) error {
	var exists int
	err := q.QueryRowContext(ctx, `SELECT 1 FROM `+owner.table+` WHERE id = ?`, id).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return shared.ErrNotFound
	}
	if err != nil {
		return i18n.Errorf("conferir o dono da conversa com a IA: %w", err)
	}
	return nil
}
