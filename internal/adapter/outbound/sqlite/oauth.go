package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Tokens de OAuth 2.0.
//
// Moram numa tabela à parte, e não dentro da autenticação da coleção ou da
// requisição, porque um token obtido é estado da máquina, não configuração:
// não deve sair numa exportação, voltar num GET, nem ir para o histórico. O
// repositório não sabe o que há dentro — guarda e devolve os bytes como
// vieram, e a chave é escolhida por quem obtém o token.

// maxOAuthToken é o maior bloco que PutOAuthToken aceita. Uma resposta de
// token com access, refresh e id token somados fica em poucos kilobytes; o
// teto existe porque o bloco nasce da resposta de um servidor de fora, e um
// servidor que devolva megabytes não deve conseguir inflar o banco por aqui.
const maxOAuthToken = 1 << 20

// GetOAuthToken devolve o token guardado sob key. O bool diz se havia um: sem
// token não é erro, é o caso de ainda não ter feito o login.
func (s *Repository) GetOAuthToken(ctx context.Context, key string) ([]byte, bool, error) {
	var token []byte
	err := s.db.QueryRowContext(ctx, `SELECT token FROM oauth_tokens WHERE key = ?`, key).Scan(&token)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, i18n.Errorf("buscar token: %w", err)
	}
	if token == nil {
		token = []byte{}
	}
	return token, true, nil
}

// PutOAuthToken grava (ou troca) o token guardado sob key. Os bytes vão como
// estão, sem conversão para texto: um token cifrado por quem chama não é UTF-8
// válido e precisa voltar idêntico. Bloco maior que 1 MiB é recusado, e o que
// estava guardado sob a chave continua lá.
func (s *Repository) PutOAuthToken(ctx context.Context, key string, token []byte) error {
	if key == "" {
		return i18n.New("gravar token: chave vazia")
	}
	// A mensagem diz só o tamanho: o conteúdo é a credencial.
	if len(token) > maxOAuthToken {
		return i18n.Errorf("gravar token: %d bytes passam do limite de %d", len(token), maxOAuthToken)
	}
	if token == nil {
		token = []byte{}
	}
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO oauth_tokens (key, token, updated_at) VALUES (?, ?, ?)
		ON CONFLICT (key) DO UPDATE SET token = excluded.token, updated_at = excluded.updated_at`,
		key, token, time.Now().UTC().Format(ts)); err != nil {
		return i18n.Errorf("gravar token: %w", err)
	}
	return nil
}

// DeleteOAuthToken esquece o token guardado sob key. Apagar o que não existe
// não é erro: o resultado que quem chama quer — nenhum token sob a chave — já
// está lá.
func (s *Repository) DeleteOAuthToken(ctx context.Context, key string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM oauth_tokens WHERE key = ?`, key); err != nil {
		return i18n.Errorf("apagar token: %w", err)
	}
	return nil
}

// ClearOAuthTokens esquece todos os tokens: é o "sair de tudo", e o que
// resolve quando a pessoa não sabe qual configuração guardou qual token.
func (s *Repository) ClearOAuthTokens(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM oauth_tokens`); err != nil {
		return i18n.Errorf("apagar tokens: %w", err)
	}
	return nil
}

// DeleteOAuthTokensByPrefix apaga tokens cuja chave começa com prefix (ex.:
// ao remover uma coleção, já que oauth_tokens não tem chave estrangeira).
// Compara por substr em vez de LIKE para que '%' e '_' sejam tratados como
// caracteres literais; prefixo vazio é recusado.
func (s *Repository) DeleteOAuthTokensByPrefix(ctx context.Context, prefix string) (int64, error) {
	if prefix == "" {
		return 0, i18n.New("apagar tokens: prefixo vazio")
	}
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM oauth_tokens WHERE substr(key, 1, length(?1)) = ?1`, prefix)
	if err != nil {
		return 0, i18n.Errorf("apagar tokens: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, i18n.Errorf("apagar tokens: %w", err)
	}
	return n, nil
}
