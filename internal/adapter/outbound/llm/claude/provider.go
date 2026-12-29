package claude

import (
	"context"

	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
)

// ProviderAdapter expõe *Client como llm.Provider. A BaseURL de cfg é
// ignorada: o destino é sempre a API de produção (ou Config.TestBaseURL).
type ProviderAdapter struct {
	c *Client
}

// AsProvider devolve o cliente como llm.Provider.
func (c *Client) AsProvider() *ProviderAdapter { return &ProviderAdapter{c: c} }

const prodHost = "api.anthropic.com"

func (p *ProviderAdapter) Credential(ctx context.Context, _ ai.AIProviderSettings) ai.AICredential {
	return p.c.Credential(ctx)
}

func (p *ProviderAdapter) Endpoint(ai.AIProviderSettings) llm.Endpoint {
	if p.c.TestEndpoint() {
		return llm.Endpoint{URL: p.c.cfg.TestBaseURL, Destination: ai.AIDestinationInternet, Test: true}
	}
	return llm.Endpoint{URL: prodHost, Destination: ai.AIDestinationInternet}
}

func (p *ProviderAdapter) Models(ctx context.Context, _ ai.AIProviderSettings) ai.AIModelList {
	return p.c.Models(ctx)
}

func (p *ProviderAdapter) KnownModels(ctx context.Context, _ ai.AIProviderSettings) ai.AIModelList {
	return p.c.KnownModels(ctx)
}

func (p *ProviderAdapter) Test(ctx context.Context, _ ai.AIProviderSettings) error {
	return p.c.Test(ctx)
}

// Window consulta apenas o cache local de modelos, sem chamar a Anthropic.
func (p *ProviderAdapter) Window(ctx context.Context, cfg ai.AIProviderSettings) llm.Window {
	cred := p.c.resolve(ctx)
	if cred.source == sourceNone {
		return llm.Window{}
	}
	_, caps, ok := p.c.fromCache(cred)
	if !ok {
		return llm.Window{}
	}
	cp, ok := caps[cfg.Model]
	if !ok {
		return llm.Window{}
	}
	return llm.Window{ContextTokens: cp.window, MaxOutputTokens: cp.maxOutput}
}

func (p *ProviderAdapter) Generate(ctx context.Context, _ ai.AIProviderSettings, req llm.GenerateRequest, progress func(llm.Progress)) (llm.GenerateResult, error) {
	return p.c.Generate(ctx, req, progress)
}

func (p *ProviderAdapter) Secrets(ctx context.Context) []string {
	return p.c.CredentialSecrets(ctx)
}

var _ llm.Provider = (*ProviderAdapter)(nil)
