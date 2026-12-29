package server

import (
	"context"
	"io/fs"

	"github.com/lasfh/resqui/internal/adapter/outbound/mockserver"
	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	"github.com/lasfh/resqui/internal/application/llm"
	svcmcpsetup "github.com/lasfh/resqui/internal/application/mcpsetup"
	svcupdate "github.com/lasfh/resqui/internal/application/update"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/service"
)

// Deps reúne o banco, o frontend e os colaboradores opcionais de vida própria.
// Um campo nil desativa o recurso (503, 501 ou estado vazio). Deixe interfaces
// vazias como nil puro — não passe um ponteiro nulo de tipo concreto (ex.:
// (*mockserver.Manager)(nil)), que passaria no teste de != nil.
type Deps struct {
	// Repository é o banco, aberto e fechado por quem chama.
	Repository *sqlite.Repository
	// Assets é o frontend compilado; nil serve apenas a API, sem a página.
	Assets fs.FS
	// Mocks é o gerente dos servidores de mock, um por coleção. nil é o
	// processo que não sobe nenhum: nada está no ar, e ligar um responde 503.
	Mocks MockManager
	// Executor é o executor dos mocks com código. nil é nenhum código de
	// mock rodando por estas rotas — é o caso dos testes.
	Executor MockExecutor
	// NetworkPrefs é o arquivo da preferência de acesso na rede local. nil (testes ou
	// modo gerenciado) deixa a opção indisponível e restrita a localhost.
	NetworkPrefs NetworkPreferences
	// OnAllowLANChange é chamado sempre que a exposição na rede é ligada ou
	// desligada dinamicamente (usado pelos servidores de mock).
	OnAllowLANChange func(allow bool)
	// Services é o gerente dos serviços em contêiner. nil — os testes —,
	// toda rota de serviço responde 503.
	Services ServiceManager
	// AI é o despachante dos provedores de AI. nil é a AI indisponível, e é
	// como ela fica nos testes por padrão: os testes que percorrem todas as
	// rotas as executam com {} e com corpos de 5 MiB, e nada pode sair para
	// a rede — nem com uma chave no ambiente de quem roda go test.
	AI AI
	// AIKeys guarda e lê as chaves dos provedores de AI (ex.: chaveiro do
	// sistema com fallback no SQLite). nil nos testes usa apenas o SQLite.
	AIKeys AIKeyStore
	// MCPSetup gerencia a configuração automática do servidor MCP nos apps de
	// AI locais. nil nos testes evita tocar arquivos reais em $HOME.
	MCPSetup svcmcpsetup.Store
	// Update gerencia a verificação de novas versões. nil nos testes desativa
	// chamadas externas para api.github.com.
	Update *svcupdate.Service
}

// MockManager é o contrato do gerente dos servidores de mock consumido
// pelos serviços. Implementado por *mockserver.Manager, criado em cmd/resqui.
type MockManager interface {
	// Status diz se a coleção tem mock no ar, e onde ele atende.
	Status(collectionID string) (bool, string)
	// Apply liga, desliga ou muda de porta o mock de uma coleção; devolve
	// erro se a porta não puder ser aberta.
	Apply(cfg dommock.MockConfig) error
}

// MockExecutor é o contrato do executor de mocks com código consumido pelas
// rotas. Implementado por *mockjs.Supervisor (também mockserver.Executor).
type MockExecutor interface {
	// Try roda um manipulador uma vez, num trabalhador avulso, sem tocar no
	// mock no ar. Sempre devolve o resultado; o que falhou vem em Error.
	Try(ctx context.Context, req dommock.MockTryRequest) dommock.MockTryResult
	// State devolve o estado (texto JSON) do trabalhador da coleção; live é
	// falso sem trabalhador no ar, e quem chama mostra o estado inicial.
	State(ctx context.Context, collectionID string) (state string, live bool, err error)
	// Reset volta o estado da coleção ao inicial de prog, recarregando o
	// código de prog no trabalhador no ar, se houver.
	Reset(ctx context.Context, prog mockserver.Program) error
	// Stop encerra o trabalhador da coleção e esquece o estado dela.
	Stop(collectionID string)
	// CheckSyntax confere a sintaxe de cada código sem rodá-lo, fora deste
	// processo; nil onde não há erro. Usado pela geração por AI
	// (internal/application/ai) via mockgen.SyntaxChecker.
	CheckSyntax(ctx context.Context, codes []string) ([]*ai.MockSyntaxError, error)
}

// NetworkPreferences é onde a escolha de liberar acesso na rede local mora.
type NetworkPreferences interface {
	AllowLAN() bool
	SetAllowLAN(allow bool) error
}

// AIKeyStore guarda e remove as chaves dos provedores de AI fora do SQLite
// (com fallback automático no banco quando o chaveiro está indisponível).
type AIKeyStore interface {
	ReadAIProviderKey(ctx context.Context, provider string) (string, error)
	SaveAIProviderKey(ctx context.Context, provider, key string) error
	DeleteAIProviderKey(ctx context.Context, provider string) error
}

// ServiceManager é o contrato do gerente dos serviços em contêiner usado
// pelas rotas de serviço, mock e AI. Implementado por
// *containerservice.Manager, criado em cmd/resqui.
//
// Erros das ações (Approve, Start, Stop, Restart, Pull) viram 409 com o estado
// (*mockserver.ServiceError define o texto no idioma do pedido; demais erros
// usam o estado de Status). shared.ErrNotFound vira 404.
type ServiceManager interface {
	// Status diz o estado do serviço agora.
	Status(serviceID string) service.ServiceStatus
	// Saved avisa que o serviço foi criado ou salvo: reinicia se algo que
	// roda mudou e ele está no ar. Recebe um contexto que não cai com o
	// pedido: o reinício é em segundo plano.
	Saved(ctx context.Context, svc service.MockService)
	// Approve sobe o serviço recém-aprovado, se a porta está ligada.
	Approve(ctx context.Context, serviceID string) error
	// Start sobe o serviço agora; o erro é *mockserver.ServiceError ou de
	// estado (409).
	Start(ctx context.Context, serviceID string) error
	// Stop para o serviço.
	Stop(ctx context.Context, serviceID string) error
	// Restart para e sobe o serviço.
	Restart(ctx context.Context, serviceID string) error
	// Delete para o serviço e limpa as imagens dele; o repositório apaga a
	// linha.
	Delete(ctx context.Context, serviceID string) error
	// Pull baixa a imagem, anônimo e um por vez; o progresso vai ao console.
	// Recebe um contexto que não cai com o pedido: o download segue depois
	// do 202, até terminar ou ser cancelado por CancelPull.
	Pull(ctx context.Context, serviceID, image string) error
	// CancelPull cancela o download em curso do serviço.
	CancelPull(serviceID string)
	// OnPortStarted e OnPortStopped acompanham a porta do mock da coleção;
	// fromUI é falso quando quem ligou foi o MCP.
	OnPortStarted(collectionID string, fromUI bool)
	OnPortStopped(collectionID string)
	// RemoveCollection para os serviços da coleção apagada. É chamado
	// depois de o banco apagar a coleção: as linhas dos serviços já foram
	// junto, pela cascata.
	RemoveCollection(collectionID string)
	// Image e LocalImages devolvem um erro que diz o estado do motor (o
	// erroDoMotor de internal/application/service) quando não há motor de contêiner.
	Image(ctx context.Context, ref string) (service.ServiceImageInfo, error)
	LocalImages(ctx context.Context) ([]string, error)
	// Presets devolve as predefinições.
	Presets() []service.ServicePreset
	// Subscribe assina o console e os estados do serviço (SSE de events).
	// O canal entrega service.ServiceStatus e service.ServiceLogLine; Seq cresce
	// de um em um (saltos indicam linhas descartadas por assinante lento).
	// locale define as mensagens escritas pelo próprio Resqui. reset indica que
	// after veio de outra sessão (maior que o último Seq atual) e o cliente
	// deve descartar o buffer local.
	Subscribe(serviceID string, after uint64, locale i18n.Locale) (status service.ServiceStatus, backlog []service.ServiceLogLine, dropped uint64, reset bool, ch <-chan service.ServiceEvent, cancel func())
}

// AI é o que as rotas da AI usam do despachante dos provedores. Declarada
// aqui, por quem consome, com só o que as rotas chamam; quem implementa é
// *llm.Router, criado em cmd/resqui com os quatro provedores. cfg é sempre a
// configuração de um provedor, lida do banco pela rota.
type AI interface {
	// Credential diz de onde viria a credencial, sem o valor e sem rede.
	Credential(ctx context.Context, cfg ai.AIProviderSettings) ai.AICredential
	// Endpoint diz para onde as chamadas vão (o servidor decide o destino
	// que a tela mostra), sem rede.
	Endpoint(cfg ai.AIProviderSettings) llm.Endpoint
	// Models pede a lista viva ao provedor (só num clique da pessoa) e a
	// guarda; sem ela, a fixa, com o motivo. Nunca falha.
	Models(ctx context.Context, cfg ai.AIProviderSettings) ai.AIModelList
	// KnownModels é a lista guardada, ou a fixa: os de nuvem não chamam
	// ninguém; os locais podem consultar o servidor desta máquina, com prazo
	// curto.
	KnownModels(ctx context.Context, cfg ai.AIProviderSettings) ai.AIModelList
	// Test confere a credencial e o destino sem gastar geração; o erro tem
	// tipo (llm.KindOf).
	Test(ctx context.Context, cfg ai.AIProviderSettings) error
	// Window é a janela do modelo; os de nuvem não chamam ninguém.
	Window(ctx context.Context, cfg ai.AIProviderSettings) llm.Window
	// Generate roda uma geração em fluxo, com progresso e cancelamento pelo
	// contexto; o erro tem tipo (llm.KindOf).
	Generate(ctx context.Context, cfg ai.AIProviderSettings, req llm.GenerateRequest, progress func(llm.Progress)) (llm.GenerateResult, error)
	// CredentialSecrets são os valores de credencial de TODOS os provedores
	// que o processo conhece, só para a ocultação do contexto da geração.
	// Nunca saem do processo.
	CredentialSecrets(ctx context.Context) []string
}
