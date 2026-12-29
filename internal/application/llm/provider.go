package llm

import (
	"context"

	"github.com/lasfh/resqui/internal/domain/ai"
)

// Window descreve a janela do modelo em tokens (zero indica desconhecida).
type Window struct {
	ContextTokens   int
	MaxOutputTokens int
}

// Endpoint descreve o destino exibido na tela; é definido no servidor para que
// "esta máquina" só apareça quando Destination é ai.AIDestinationThisMachine.
type Endpoint struct {
	URL         string
	Destination string // ai.AIDestinationInternet ou ai.AIDestinationThisMachine
	// Test indica uso de servidor de teste via RESQUI_*_BASE_URL.
	Test bool
}

// Provider representa um provedor de IA consumido pelo Router.
// cfg é lida uma única vez por pedido; provedores de nuvem ignoram cfg.BaseURL
// e os locais revalidam que ela aponta para loopback antes de usá-la.
type Provider interface {
	// Credential diz de onde viria a credencial, sem o valor e sem rede.
	Credential(ctx context.Context, cfg ai.AIProviderSettings) ai.AICredential
	// Endpoint diz para onde as chamadas vão, sem rede.
	Endpoint(cfg ai.AIProviderSettings) Endpoint
	// Models pede a lista viva ao provedor (num clique da pessoa) e a guarda;
	// sem ela, a fixa, com o motivo. Nunca falha.
	Models(ctx context.Context, cfg ai.AIProviderSettings) ai.AIModelList
	// KnownModels é a lista guardada, ou a fixa. Nos provedores de nuvem não
	// chama ninguém; nos locais pode consultar o servidor desta máquina, com
	// prazo curto e sem falhar.
	KnownModels(ctx context.Context, cfg ai.AIProviderSettings) ai.AIModelList
	// Test confere a credencial e o destino sem gastar geração; o erro tem
	// tipo (KindOf).
	Test(ctx context.Context, cfg ai.AIProviderSettings) error
	// Window é a janela do modelo de cfg. Nos provedores de nuvem não chama
	// ninguém; nos locais pode consultar o servidor desta máquina, com prazo
	// curto. Zero é desconhecida.
	Window(ctx context.Context, cfg ai.AIProviderSettings) Window
	// Generate roda uma geração em fluxo, com progresso e cancelamento pelo
	// contexto. req já vem com o modelo e o esforço de cfg. O erro tem tipo
	// (KindOf).
	Generate(ctx context.Context, cfg ai.AIProviderSettings, req GenerateRequest, progress func(Progress)) (GenerateResult, error)
	// Secrets são os valores de credencial deste provedor que o processo
	// conhece (a chave salva, as variáveis do ambiente que ele lê), só para a
	// ocultação do contexto da geração. Nunca saem do processo.
	Secrets(ctx context.Context) []string
}

// LocalEndpoint revalida cfg.BaseURL (pode vir de banco editado à mão) via
// ai.NormalizeAILocalBaseURL; fora da regra devolve URL vazia para não exibir
// um destino que o cliente recusará.
func LocalEndpoint(cfg ai.AIProviderSettings) Endpoint {
	base, err := ai.NormalizeAILocalBaseURL(cfg.BaseURL)
	if err != nil {
		return Endpoint{Destination: ai.AIDestinationThisMachine}
	}
	if base == "" {
		base = ai.DefaultAIBaseURL(cfg.Provider)
	}
	return Endpoint{URL: base, Destination: ai.AIDestinationThisMachine}
}
