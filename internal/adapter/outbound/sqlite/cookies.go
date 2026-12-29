package sqlite

import (
	"context"
	"time"

	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// cookieCols serve ao SELECT e ao INSERT de cookie_jar, onde vem depois de
// collection_id: a ordem é a do Scan de ListJarCookies.
const cookieCols = `domain, path, name, value, host_only, secure, http_only, same_site, expires, updated_at`

// ListJarCookies devolve os cookies guardados de uma coleção, do domínio mais
// específico para o menos. Os vencidos não voltam e são apagados de passagem:
// eles não seriam enviados de qualquer jeito, e mostrá-los na tela faria
// parecer que ainda valem.
func (s *Repository) ListJarCookies(ctx context.Context, collectionID string) ([]execution.JarCookie, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+cookieCols+` FROM cookie_jar WHERE collection_id = ? ORDER BY domain, path, name`, collectionID)
	if err != nil {
		return nil, i18n.Errorf("listar cookies: %w", err)
	}
	defer rows.Close()

	now := time.Now().UTC()
	out := []execution.JarCookie{}
	var expired []execution.JarCookie
	for rows.Next() {
		var c execution.JarCookie
		var expires, updated string
		if err := rows.Scan(&c.Domain, &c.Path, &c.Name, &c.Value, &c.HostOnly,
			&c.Secure, &c.HTTPOnly, &c.SameSite, &expires, &updated); err != nil {
			return nil, i18n.Errorf("ler cookie: %w", err)
		}
		c.Expires, c.UpdatedAt = parseTime(expires), parseTime(updated)
		if c.Expired(now) {
			expired = append(expired, c)
			continue
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(expired) > 0 {
		if err := s.SaveJarCookies(ctx, collectionID, nil, expired); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// SaveJarCookies aplica o que uma execução mudou no jar: grava os cookies de
// upsert e remove os de remove. É o delta, e não o jar inteiro, para que duas
// execuções ao mesmo tempo não desfaçam uma o trabalho da outra.
func (s *Repository) SaveJarCookies(ctx context.Context, collectionID string, upsert, remove []execution.JarCookie) error {
	if len(upsert) == 0 && len(remove) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return i18n.Errorf("gravar cookies: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, c := range upsert {
		expires := ""
		if !c.Expires.IsZero() {
			expires = c.Expires.UTC().Format(ts)
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO cookie_jar (collection_id, `+cookieCols+`)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (collection_id, domain, path, name) DO UPDATE SET
				value = excluded.value, host_only = excluded.host_only,
				secure = excluded.secure, http_only = excluded.http_only,
				same_site = excluded.same_site, expires = excluded.expires,
				updated_at = excluded.updated_at`,
			collectionID, c.Domain, c.Path, c.Name, c.Value, c.HostOnly, c.Secure,
			c.HTTPOnly, c.SameSite, expires, time.Now().UTC().Format(ts)); err != nil {
			return i18n.Errorf("gravar cookie %q: %w", c.Name, err)
		}
	}
	for _, c := range remove {
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM cookie_jar WHERE collection_id = ? AND domain = ? AND path = ? AND name = ?`,
			collectionID, c.Domain, c.Path, c.Name); err != nil {
			return i18n.Errorf("apagar cookie %q: %w", c.Name, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return i18n.Errorf("gravar cookies: %w", err)
	}
	return nil
}

// ClearJarCookies esvazia o jar de uma coleção.
func (s *Repository) ClearJarCookies(ctx context.Context, collectionID string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM cookie_jar WHERE collection_id = ?`, collectionID); err != nil {
		return i18n.Errorf("limpar cookies: %w", err)
	}
	return nil
}
