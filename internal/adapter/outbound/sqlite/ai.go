package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Persistência da configuração dos provedores de IA. As chaves ficam no
// keyring do sistema operacional com fallback nas tabelas ai_credentials e
// ai_provider_keys; nenhuma rota devolve chaves nem inclui valores em erros.

// GetAISettings devolve o modelo e o esforço escolhidos. Sem nada gravado,
// devolve os padrões — não é erro: toda instalação começa assim.
func (s *Repository) GetAISettings(ctx context.Context) (ai.AISettings, error) {
	cfg := ai.DefaultAISettings()
	err := s.db.QueryRowContext(ctx, `SELECT model, effort FROM ai_settings WHERE id = 1`).
		Scan(&cfg.Model, &cfg.Effort)
	if errors.Is(err, sql.ErrNoRows) {
		return ai.DefaultAISettings(), nil
	}
	if err != nil {
		return ai.AISettings{}, i18n.Errorf("buscar configuração da IA: %w", err)
	}
	return cfg, nil
}

// SaveAISettings grava o modelo e o esforço validados (ai.AISettings.Validate).
func (s *Repository) SaveAISettings(ctx context.Context, cfg ai.AISettings) (ai.AISettings, error) {
	if err := cfg.Validate(); err != nil {
		return ai.AISettings{}, err
	}
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO ai_settings (id, model, effort, updated_at) VALUES (1, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET
			model = excluded.model, effort = excluded.effort, updated_at = excluded.updated_at`,
		cfg.Model, cfg.Effort, time.Now().UTC().Format(ts)); err != nil {
		return ai.AISettings{}, i18n.Errorf("gravar configuração da IA: %w", err)
	}
	return cfg, nil
}

// SaveAIKey grava (ou troca) a chave de API validada (ai.ValidateAIKey),
// sem repetir o valor em erros.
func (s *Repository) SaveAIKey(ctx context.Context, key string) error {
	if err := ai.ValidateAIKey(key); err != nil {
		return err
	}
	if err := s.writeKey(ctx, `
		INSERT INTO ai_credentials (id, api_key, updated_at) VALUES (1, ?, ?)
		ON CONFLICT (id) DO UPDATE SET api_key = excluded.api_key, updated_at = excluded.updated_at`,
		key, time.Now().UTC().Format(ts)); err != nil {
		return i18n.Errorf("gravar chave de API: %w", err)
	}
	return nil
}

// DeleteAIKey esquece a chave salva, e os bytes dela saem do arquivo do
// banco (writeKey). Apagar a que não existe não é erro: o resultado que
// quem chama quer — nenhuma chave salva — já está lá.
func (s *Repository) DeleteAIKey(ctx context.Context) error {
	if err := s.writeKey(ctx, `DELETE FROM ai_credentials WHERE id = 1`); err != nil {
		return i18n.Errorf("apagar chave de API: %w", err)
	}
	return nil
}

// writeKey roda uma escrita na ai_credentials sem deixar a chave
// anterior no arquivo. Sem isso, o SQLite só marca como livre o espaço da
// chave apagada ou trocada: ela continua no -wal até o checkpoint e, depois
// dele, numa página do resqui.db — e quem remove a chave antes de copiar ou
// mandar o banco a recuperaria com um `strings`.
//
// Na mesma conexão (o banco tem uma só, e db.Conn a segura até o fim):
// secure_delete ligado, para o SQLite zerar o espaço que a escrita libera;
// a escrita; e o checkpoint TRUNCATE, que leva as páginas limpas ao arquivo
// do banco e zera o -wal, onde estavam as versões antigas. O secure_delete
// volta ao valor exato que era no fim (FAST inclusive, secureDeleteValue),
// para não mudar o custo das outras escritas.
func (s *Repository) writeKey(ctx context.Context, query string, args ...any) error {
	return s.writeWithSecureDelete(ctx, func(ctx context.Context, conn *sql.Conn) error {
		_, err := conn.ExecContext(ctx, query, args...)
		return err
	})
}

// writeWithSecureDelete é writeKey para uma escrita de mais de um
// comando — a troca do endereço do LM Studio, que grava a configuração e
// apaga o token salvo numa transação só —: write roda na conexão com
// secure_delete ligado, e o checkpoint vem depois, com as mesmas regras.
func (s *Repository) writeWithSecureDelete(ctx context.Context, write func(context.Context, *sql.Conn) error) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	var prev int
	if err := conn.QueryRowContext(ctx, `PRAGMA secure_delete`).Scan(&prev); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, `PRAGMA secure_delete = 1`); err != nil {
		return err
	}
	defer func() {
		// Mesmo com ctx cancelado: a conexão volta ao pool e serve as
		// próximas escritas.
		_, _ = conn.ExecContext(context.WithoutCancel(ctx), `PRAGMA secure_delete = `+secureDeleteValue(prev))
	}()
	writeErr := write(ctx, conn)
	// O checkpoint roda mesmo quando a escrita volta com erro, e não para no
	// meio por um ctx cancelado: com o ctx cancelado durante a escrita, o
	// driver devolve o erro do contexto mesmo quando ela já valeu, e sem o
	// checkpoint a chave antiga ficaria no resqui.db até o próximo. Depois de
	// uma escrita que não valeu, ele só não tem o que levar. Ocupado (outro
	// processo lendo o mesmo banco), o -wal fica para o próximo checkpoint, e
	// isso não desfaz a escrita.
	var busy, logFrames, checkpointed int
	checkpointErr := conn.QueryRowContext(context.WithoutCancel(ctx), `PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&busy, &logFrames, &checkpointed)
	if writeErr != nil {
		return writeErr
	}
	return checkpointErr
}

// secureDeleteValue escreve o valor que PRAGMA secure_delete devolveu (0,
// 1 ou 2) na forma que a atribuição aceita de volta. A atribuição lê um
// número como booleano: "= 2" liga ON (1), e não FAST, que só se escreve
// pelo nome.
func secureDeleteValue(v int) string {
	switch v {
	case 0:
		return "OFF"
	case 2:
		return "FAST"
	default:
		return "ON"
	}
}

// ReadAIKey devolve a chave da Anthropic guardada no fallback SQLite (ou vazio).
// Fica separada de GetAISettings para que handlers de configuração não exponham
// o segredo por engano; é lida apenas ao montar o cliente (internal/adapter/outbound/llm/claude).
func (s *Repository) ReadAIKey(ctx context.Context) (string, error) {
	var key string
	err := s.db.QueryRowContext(ctx, `SELECT api_key FROM ai_credentials WHERE id = 1`).Scan(&key)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", i18n.Errorf("ler chave de API: %w", err)
	}
	return key, nil
}

// A Anthropic permanece em ai_settings e ai_credentials por compatibilidade
// com versões anteriores; os demais provedores usam ai_providers e ai_provider_keys.

// GetActiveAIProvider devolve o provedor ativo. Sem nada gravado — ou com um
// valor que este binário não conhece, gravado por uma versão futura —, é a
// Anthropic: a tela mostra o que vale, e a geração confere o que a tela
// mostrou (409 changed) antes de mandar o contexto a qualquer lugar.
func (s *Repository) GetActiveAIProvider(ctx context.Context) (string, error) {
	var p string
	err := s.db.QueryRowContext(ctx, `SELECT provider FROM ai_settings WHERE id = 1`).Scan(&p)
	if errors.Is(err, sql.ErrNoRows) {
		return ai.DefaultAIProvider, nil
	}
	if err != nil {
		return "", i18n.Errorf("buscar configuração da IA: %w", err)
	}
	if !ai.ValidAIProvider(p) {
		return ai.DefaultAIProvider, nil
	}
	return p, nil
}

// SetActiveAIProvider torna provider o ativo. Não mexe no modelo nem no
// esforço da Anthropic; sem linha em ai_settings, cria uma com os padrões
// dela.
func (s *Repository) SetActiveAIProvider(ctx context.Context, provider string) error {
	if err := ai.ValidateAIProvider(provider); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO ai_settings (id, provider, model, effort, updated_at) VALUES (1, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET provider = excluded.provider, updated_at = excluded.updated_at`,
		provider, ai.DefaultAIModel, ai.DefaultAIEffort, time.Now().UTC().Format(ts)); err != nil {
		return i18n.Errorf("gravar configuração da IA: %w", err)
	}
	return nil
}

// GetAIProviderSettings devolve a configuração de um provedor ou os padrões
// (ai.DefaultAIProviderSettings). A da Anthropic delega a GetAISettings.
func (s *Repository) GetAIProviderSettings(ctx context.Context, provider string) (ai.AIProviderSettings, error) {
	if err := ai.ValidateAIProvider(provider); err != nil {
		return ai.AIProviderSettings{}, err
	}
	if provider == ai.AIProviderAnthropic {
		cfg, err := s.GetAISettings(ctx)
		if err != nil {
			return ai.AIProviderSettings{}, err
		}
		return ai.AIProviderSettings{Provider: provider, Model: cfg.Model, Effort: cfg.Effort}, nil
	}
	cfg := ai.DefaultAIProviderSettings(provider)
	var model, effort, base string
	err := s.db.QueryRowContext(ctx, `SELECT model, effort, base_url FROM ai_providers WHERE provider = ?`, provider).
		Scan(&model, &effort, &base)
	if errors.Is(err, sql.ErrNoRows) {
		return cfg, nil
	}
	if err != nil {
		return ai.AIProviderSettings{}, i18n.Errorf("buscar configuração da IA: %w", err)
	}
	cfg.Model = model
	if ai.AIProviderHasEffort(provider) {
		cfg.Effort = effort
	}
	if ai.AIProviderIsLocal(provider) && base != "" {
		cfg.BaseURL = base
	}
	return cfg, nil
}

// GetActiveAISettings devolve a configuração do provedor ativo: é a leitura
// que a rota faz uma vez por pedido e passa ao despachante.
func (s *Repository) GetActiveAISettings(ctx context.Context) (ai.AIProviderSettings, error) {
	p, err := s.GetActiveAIProvider(ctx)
	if err != nil {
		return ai.AIProviderSettings{}, err
	}
	return s.GetAIProviderSettings(ctx, p)
}

// SaveAIProviderSettings valida (ai.AIProviderSettings.Validate) e grava a
// configuração sem alterar o provedor ativo.
//
// No LM Studio, trocar base_url apaga o token salvo na mesma transação com
// secure_delete e checkpoint para impedir que o segredo siga para outro servidor.
func (s *Repository) SaveAIProviderSettings(ctx context.Context, cfg ai.AIProviderSettings) (saved ai.AIProviderSettings, tokenRemoved bool, err error) {
	if err := cfg.Validate(); err != nil {
		return ai.AIProviderSettings{}, false, err
	}
	if cfg.Provider == ai.AIProviderAnthropic {
		if _, err := s.SaveAISettings(ctx, ai.AISettings{Model: cfg.Model, Effort: cfg.Effort}); err != nil {
			return ai.AIProviderSettings{}, false, err
		}
		return cfg, false, nil
	}
	if ai.AIProviderIsLocal(cfg.Provider) && cfg.BaseURL == "" {
		cfg.BaseURL = ai.DefaultAIBaseURL(cfg.Provider)
	}
	const upsert = `
		INSERT INTO ai_providers (provider, model, effort, base_url, updated_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (provider) DO UPDATE SET model = excluded.model, effort = excluded.effort,
			base_url = excluded.base_url, updated_at = excluded.updated_at`
	now := time.Now().UTC().Format(ts)
	if cfg.Provider != ai.AIProviderLMStudio {
		if _, err := s.db.ExecContext(ctx, upsert, cfg.Provider, cfg.Model, cfg.Effort, cfg.BaseURL, now); err != nil {
			return ai.AIProviderSettings{}, false, i18n.Errorf("gravar configuração da IA: %w", err)
		}
		return cfg, false, nil
	}
	err = s.writeWithSecureDelete(ctx, func(ctx context.Context, conn *sql.Conn) error {
		tx, err := conn.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		var prev string
		err = tx.QueryRowContext(ctx, `SELECT base_url FROM ai_providers WHERE provider = ?`, cfg.Provider).Scan(&prev)
		if errors.Is(err, sql.ErrNoRows) {
			prev = ""
		} else if err != nil {
			return err
		}
		if prev == "" {
			prev = ai.DefaultAIBaseURL(cfg.Provider)
		}
		if _, err := tx.ExecContext(ctx, upsert, cfg.Provider, cfg.Model, cfg.Effort, cfg.BaseURL, now); err != nil {
			return err
		}
		if prev != cfg.BaseURL {
			res, err := tx.ExecContext(ctx, `DELETE FROM ai_provider_keys WHERE provider = ?`, cfg.Provider)
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err == nil && n > 0 {
				tokenRemoved = true
			}
		}
		return tx.Commit()
	})
	if err != nil {
		return ai.AIProviderSettings{}, false, i18n.Errorf("gravar configuração da IA: %w", err)
	}
	return cfg, tokenRemoved, nil
}

// ReadAIProviderKey devolve a chave (ou token) de fallback SQLite do provedor.
// É lida apenas ao montar o cliente da IA; o Ollama nunca aceita chave.
func (s *Repository) ReadAIProviderKey(ctx context.Context, provider string) (string, error) {
	switch {
	case provider == ai.AIProviderAnthropic:
		return s.ReadAIKey(ctx)
	case !ai.AIProviderKeyAllowed(provider):
		return "", nil
	}
	var key string
	err := s.db.QueryRowContext(ctx, `SELECT api_key FROM ai_provider_keys WHERE provider = ?`, provider).Scan(&key)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", i18n.Errorf("ler chave de API: %w", err)
	}
	return key, nil
}

// SaveAIProviderKey valida (ai.ValidateAIKeyProvider e ai.ValidateAIKey) e
// grava a chave do provedor no fallback SQLite usando secure_delete e checkpoint.
func (s *Repository) SaveAIProviderKey(ctx context.Context, provider, key string) error {
	if err := ai.ValidateAIKeyProvider(provider); err != nil {
		return err
	}
	if provider == ai.AIProviderAnthropic {
		return s.SaveAIKey(ctx, key)
	}
	if err := ai.ValidateAIKey(key); err != nil {
		return err
	}
	if err := s.writeKey(ctx, `
		INSERT INTO ai_provider_keys (provider, api_key, updated_at) VALUES (?, ?, ?)
		ON CONFLICT (provider) DO UPDATE SET api_key = excluded.api_key, updated_at = excluded.updated_at`,
		provider, key, time.Now().UTC().Format(ts)); err != nil {
		return i18n.Errorf("gravar chave de API: %w", err)
	}
	return nil
}

// DeleteAIProviderKey esquece a chave de um provedor, e os bytes dela saem do
// arquivo do banco (writeKey). Apagar a que não existe não é erro. Só a
// daquele provedor: a da Anthropic é DeleteAIKey, e as dos outros ficam.
func (s *Repository) DeleteAIProviderKey(ctx context.Context, provider string) error {
	if err := ai.ValidateAIKeyProvider(provider); err != nil {
		return err
	}
	if provider == ai.AIProviderAnthropic {
		return s.DeleteAIKey(ctx)
	}
	if err := s.writeKey(ctx, `DELETE FROM ai_provider_keys WHERE provider = ?`, provider); err != nil {
		return i18n.Errorf("apagar chave de API: %w", err)
	}
	return nil
}
