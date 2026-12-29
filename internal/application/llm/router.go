package llm

import (
	"context"

	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Router despacha chamadas ao provedor de cfg.Provider sem nunca fazer fallback
// para outro provedor (evita enviar contexto a um destino não escolhido).
// Seguro para uso concorrente após NewRouter.
type Router struct {
	providers map[string]Provider
}

// NewRouter cria o despachante copiando o mapa de provedores (chaves ai.AIProvider*).
func NewRouter(providers map[string]Provider) *Router {
	r := &Router{providers: make(map[string]Provider, len(providers))}
	for id, p := range providers {
		if p != nil {
			r.providers[id] = p
		}
	}
	return r
}

func (r *Router) provider(cfg ai.AIProviderSettings) (Provider, error) {
	if p, ok := r.providers[cfg.Provider]; ok && ai.ValidAIProvider(cfg.Provider) {
		return p, nil
	}
	return nil, i18n.Errorf("o provedor de IA %q não está disponível neste servidor", cfg.Provider)
}

func (r *Router) Credential(ctx context.Context, cfg ai.AIProviderSettings) ai.AICredential {
	p, err := r.provider(cfg)
	if err != nil {
		return ai.AICredential{Source: ai.AICredentialNone, Detail: i18n.Localize(err, i18n.FromContext(ctx))}
	}
	return p.Credential(ctx, cfg)
}

func (r *Router) Endpoint(cfg ai.AIProviderSettings) Endpoint {
	p, err := r.provider(cfg)
	if err != nil {
		return Endpoint{}
	}
	return p.Endpoint(cfg)
}

func (r *Router) Models(ctx context.Context, cfg ai.AIProviderSettings) ai.AIModelList {
	p, err := r.provider(cfg)
	if err != nil {
		return emptyModelList(ctx, cfg, err)
	}
	return withProvider(p.Models(ctx, cfg), cfg)
}

func (r *Router) KnownModels(ctx context.Context, cfg ai.AIProviderSettings) ai.AIModelList {
	p, err := r.provider(cfg)
	if err != nil {
		return emptyModelList(ctx, cfg, err)
	}
	return withProvider(p.KnownModels(ctx, cfg), cfg)
}

func emptyModelList(ctx context.Context, cfg ai.AIProviderSettings, err error) ai.AIModelList {
	return ai.AIModelList{Provider: cfg.Provider, Models: []ai.AIModel{}, Detail: i18n.Localize(err, i18n.FromContext(ctx))}
}

func withProvider(l ai.AIModelList, cfg ai.AIProviderSettings) ai.AIModelList {
	l.Provider = cfg.Provider
	if l.Models == nil {
		l.Models = []ai.AIModel{}
	}
	return l
}

func (r *Router) Test(ctx context.Context, cfg ai.AIProviderSettings) error {
	p, err := r.provider(cfg)
	if err != nil {
		return &Error{Kind: ai.AIErrorUpstream, Err: err}
	}
	return p.Test(ctx, cfg)
}

func (r *Router) Window(ctx context.Context, cfg ai.AIProviderSettings) Window {
	p, err := r.provider(cfg)
	if err != nil {
		return Window{}
	}
	return p.Window(ctx, cfg)
}

var errNoModel = i18n.New("nenhum modelo escolhido: escolha um na aba IA antes de gerar")

// Generate valida o modelo de cfg e o copia (junto com Effort) para req antes
// de despachar ao provedor.
func (r *Router) Generate(ctx context.Context, cfg ai.AIProviderSettings, req GenerateRequest, progress func(Progress)) (GenerateResult, error) {
	p, err := r.provider(cfg)
	if err != nil {
		return GenerateResult{}, &Error{Kind: ai.AIErrorUpstream, Err: err}
	}
	if cfg.Model == "" {
		return GenerateResult{}, &Error{Kind: ai.AIErrorModel, Err: errNoModel}
	}
	if !ai.ValidAIModelIDFor(cfg.Provider, cfg.Model) {
		// Revalida o id vindo do banco sem expor o valor na mensagem de erro.
		return GenerateResult{}, &Error{Kind: ai.AIErrorModel, Err: i18n.New("o modelo configurado não tem a forma de um id de modelo deste provedor: escolha outro na aba IA")}
	}
	req.Model, req.Effort = cfg.Model, cfg.Effort
	return p.Generate(ctx, cfg, req, progress)
}

func (r *Router) Secrets(ctx context.Context) []string { return r.CredentialSecrets(ctx) }

// CredentialSecrets agrega os segredos de todos os provedores (sem duplicatas),
// na ordem de ai.AIProviders, para impedir vazamento cruzado entre provedores.
func (r *Router) CredentialSecrets(ctx context.Context) []string {
	var out []string
	seen := map[string]bool{}
	for _, id := range ai.AIProviders() {
		p, ok := r.providers[id]
		if !ok {
			continue
		}
		for _, s := range p.Secrets(ctx) {
			if s != "" && !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	return out
}
