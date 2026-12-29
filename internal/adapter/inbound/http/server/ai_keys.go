package server

import (
	"context"

	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	domai "github.com/lasfh/resqui/internal/domain/ai"
)

// keyedAIRepo envolve *sqlite.AIStore para gravar e apagar chaves dos
// provedores via AIKeyStore (chaveiro do sistema com fallback no SQLite),
// preservando a regra de remover o token do LM Studio quando a URL base muda.
type keyedAIRepo struct {
	*sqlite.AIStore
	keys AIKeyStore
}

func (r *keyedAIRepo) SaveAIProviderKey(ctx context.Context, provider, key string) error {
	return r.keys.SaveAIProviderKey(ctx, provider, key)
}

func (r *keyedAIRepo) DeleteAIProviderKey(ctx context.Context, provider string) error {
	return r.keys.DeleteAIProviderKey(ctx, provider)
}

func (r *keyedAIRepo) SaveAIProviderSettings(ctx context.Context, cfg domai.AIProviderSettings) (saved domai.AIProviderSettings, tokenRemoved bool, err error) {
	if cfg.Provider != domai.AIProviderLMStudio {
		return r.AIStore.SaveAIProviderSettings(ctx, cfg)
	}
	before, beforeErr := r.AIStore.GetAIProviderSettings(ctx, cfg.Provider)
	saved, tokenRemoved, err = r.AIStore.SaveAIProviderSettings(ctx, cfg)
	if err != nil || beforeErr != nil || before.BaseURL == saved.BaseURL {
		return saved, tokenRemoved, err
	}
	if key, readErr := r.keys.ReadAIProviderKey(ctx, cfg.Provider); readErr == nil && key != "" {
		tokenRemoved = true
	}
	if delErr := r.keys.DeleteAIProviderKey(ctx, cfg.Provider); delErr != nil {
		return saved, tokenRemoved, delErr
	}
	return saved, tokenRemoved, nil
}
