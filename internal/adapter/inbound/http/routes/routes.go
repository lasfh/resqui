// Package routes compõe as rotas da API: um arquivo por recurso, e este para
// o que é de todos.
//
// Cada arquivo registra as rotas de um recurso, na ordem e com os padrões de
// sempre, e sempre na forma mux.HandleFunc("MÉTODO /caminho", ...): há testes
// que leem as rotas do código-fonte por essa expressão, para conferir que
// nenhuma escapa das defesas.
//
// Quem monta o servidor (internal/adapter/inbound/http/server) chama Register, com o
// serviço de cada recurso já pronto (Deps), atrás da interface que o handler
// dele declara. Register monta o handler de cada recurso sobre o serviço dele
// e é a única porta de entrada: a função de cada recurso (registerCollection,
// registerFolder...) não é exportada, e é Register quem as chama, uma a uma,
// na ordem de sempre.
package routes

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler/ai"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler/auth"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler/benchmark"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler/codegen"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler/collection"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler/cookie"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler/environment"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler/example"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler/file"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler/flow"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler/folder"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler/globals"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler/grpc"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler/history"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler/mcpsetup"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler/mock"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler/network"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler/oauth2"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler/request"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler/run"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler/script"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler/service"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler/suite"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler/sync"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler/transfer"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler/update"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler/websocket"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler/workspace"
)

// RouteRegistrar é o que este pacote usa do roteador. Declarada aqui, por quem
// consome: *http.ServeMux a satisfaz, e um teste registra as rotas num
// roteador de mentira sem subir nada.
type RouteRegistrar interface {
	Handle(pattern string, h http.Handler)
	HandleFunc(pattern string, f func(http.ResponseWriter, *http.Request))
}

// SyncGuards são os envoltórios de somente leitura das rotas que escrevem na
// árvore de uma coleção, um para cada entidade que o {id} da rota pode ser.
// Quem monta o servidor os cria com middleware.ReadOnly, cada um sobre
// a conferência dele no serviço da sincronização, e os entrega aos registros
// de pastas, requisições e exemplos, que embrulham com eles cada rota que
// escreve: no mux.HandleFunc dela, o segundo argumento é guards.Folder(h.Update)
// no lugar de h.Update.
//
// A forma é sempre essa — guards.Collection(, guards.Folder( ou
// guards.Request( logo depois do padrão —, porque o teste da trava lê as
// rotas embrulhadas do código-fonte e as confere contra a lista do que a
// coleção sincronizada tem de recusar: rota de escrita na árvore que fique
// sem envoltório reprova. (É também por isso que este comentário não traz a
// linha inteira de exemplo: os testes que leem as rotas leem o arquivo todo,
// e um padrão escrito num comentário contaria como rota.)
type SyncGuards struct {
	// Collection embrulha a rota cujo {id} é o da coleção: criar pasta ou
	// requisição nela.
	Collection func(http.HandlerFunc) http.HandlerFunc
	// Folder embrulha a rota cujo {id} é o de uma pasta.
	Folder func(http.HandlerFunc) http.HandlerFunc
	// Request embrulha a rota cujo {id} é o de uma requisição: as dela e
	// as dos exemplos dela.
	Request func(http.HandlerFunc) http.HandlerFunc
}

// Deps são as dependências das rotas: o serviço de cada recurso, atrás da
// interface que o handler dele declara, e o que os handlers recebem além do
// serviço. Quem monta os serviços é o servidor, uma vez; aqui cada handler
// nasce sobre o serviço dele (Register) e tem os métodos ligados aos padrões.
//
// Um recurso cujo handler vê o serviço por mais de uma interface tem um campo
// para cada uma (Mock e MockCode, por exemplo): o servidor entrega o mesmo
// serviço em todos.
type Deps struct {
	// Auth gerencia sessões da interface, códigos de abertura e tickets WS.
	Auth auth.AuthService
	// Network consulta e altera a liberação de acesso na rede local.
	Network network.NetworkService
	// Update consulta, alterna e dispara a verificação de novas versões.
	Update update.UpdateService
	// MCPSetup inspeciona e configura o servidor MCP em aplicativos de AI locais.
	MCPSetup mcpsetup.Service
	// Collection são as coleções: o CRUD, a árvore, as variáveis e a
	// confiança.
	Collection collection.CollectionService
	// Folder são as pastas.
	Folder folder.FolderService
	// Request são as requisições: o CRUD, mover e duplicar.
	Request request.RequestService
	// Example são os exemplos de uma requisição.
	Example example.ExampleService
	// Environment são os ambientes e as variáveis deles.
	Environment environment.EnvironmentService
	// History é o histórico.
	History history.HistoryService
	// Globals são as variáveis globais.
	Globals globals.GlobalsService
	// Script é a conferência de script e as variáveis dinâmicas.
	Script script.ScriptService
	// Cookie são os cookies guardados pelo jar.
	Cookie cookie.CookieService
	// Workspace é a bancada: as abas abertas na interface.
	Workspace workspace.WorkspaceService
	// File são os arquivos enviados no corpo das requisições.
	File file.FileService
	// Run é a execução de uma requisição, salva ou avulsa.
	Run run.RunService
	// Benchmark executa testes de carga rápidos de uma requisição.
	Benchmark benchmark.BenchmarkService
	// Websocket é a sessão de WebSocket.
	Websocket websocket.WebsocketService
	// GRPC é a descoberta de schemas gRPC via reflection ou arquivos .proto.
	GRPC grpc.GRPCService
	// Suite é a rodada de coleção.
	Suite suite.SuiteService
	// Flow são os fluxos: requisições encadeadas.
	Flow flow.FlowService
	// Mock é o servidor mock de cada coleção e os mocks dela.
	Mock mock.MockService
	// MockCode é o teste e o estado dos mocks com código.
	MockCode mock.CodeService
	// Service é o cadastro dos serviços em contêiner atrás da porta do mock.
	Service service.ContainerService
	// ServiceConsole é o console de um serviço em contêiner.
	ServiceConsole service.ConsoleService
	// AI é a configuração da AI.
	AI ai.AIService
	// AIGeneration é a geração de mocks e de serviços com AI.
	AIGeneration ai.GenerationService
	// AIChat é o histórico do chat de AI.
	AIChat ai.ChatService
	// OAuth2 são os tokens de OAuth 2.0 e o retorno do provedor.
	OAuth2 oauth2.OAuth2Service
	// Sincronizacao é a coleção sincronizada com um arquivo.
	Sincronizacao sync.SyncService
	// Codegen é a geração de código e o cURL.
	Codegen codegen.CodegenService
	// Transfer é a importação e a exportação.
	Transfer transfer.TransferService

	// Logger é o log do servidor: todo handler o recebe, e é nele que o 500
	// de qualquer rota fica registrado.
	Logger *slog.Logger
	// Lifecycle cai quando o servidor começa a encerrar: os handlers de vida longa
	// — a execução em fluxo e o console de um serviço — a escutam.
	Lifecycle *handler.Lifecycle
	// WebsocketOrigins são as origens liberadas para o socket de controle
	// além da própria; vazio fora do modo de desenvolvimento.
	WebsocketOrigins []string
	// ConsoleHeartbeat é o intervalo do comentário do SSE do console de um
	// serviço; zero vale o padrão do handler.
	ConsoleHeartbeat time.Duration
	// GenerationWriteTimeout é quanto cada escrita do fluxo da geração com
	// AI pode esperar por quem pediu; zero vale o padrão do handler.
	GenerationWriteTimeout time.Duration
	// SyncGuards são os envoltórios de somente leitura das rotas de pastas,
	// requisições e exemplos que escrevem na árvore de uma coleção.
	SyncGuards SyncGuards
}

// Register registra em mux todas as rotas da API: a de saúde e as de cada
// recurso, na ordem de sempre, com o handler de cada um montado aqui, sobre o
// serviço dele. A página não é daqui: quem a registra, depois destas, é o
// servidor.
func Register(mux RouteRegistrar, deps Deps) {
	registerHealth(mux)
	registerAuth(mux, auth.NewHandler(deps.Auth, deps.Logger))
	registerNetwork(mux, network.NewHandler(deps.Network, deps.Logger))
	registerUpdate(mux, update.NewHandler(deps.Update, deps.Logger))
	registerMCPSetup(mux, mcpsetup.NewHandler(deps.MCPSetup, deps.Logger))

	registerCollection(mux, collection.NewHandler(deps.Collection, deps.Logger))
	registerFolder(mux, folder.NewHandler(deps.Folder, deps.Logger), deps.SyncGuards)
	registerRequest(mux, request.NewHandler(deps.Request, deps.Logger), deps.SyncGuards)
	registerExample(mux, example.NewHandler(deps.Example, deps.Logger), deps.SyncGuards)
	registerEnvironment(mux, environment.NewHandler(deps.Environment, deps.Logger))
	registerHistory(mux, history.NewHandler(deps.History, deps.Logger))
	registerGlobals(mux, globals.NewHandler(deps.Globals, deps.Logger))
	registerScript(mux, script.NewHandler(deps.Script, deps.Logger))
	registerCookie(mux, cookie.NewHandler(deps.Cookie, deps.Logger))
	registerWorkspace(mux, workspace.NewHandler(deps.Workspace, deps.Logger))
	registerFile(mux, file.NewHandler(deps.File, deps.Logger))
	registerRun(mux, run.NewHandler(deps.Run, deps.Logger, deps.Lifecycle))
	registerBenchmark(mux, benchmark.NewHandler(deps.Benchmark, deps.Logger, deps.Lifecycle))
	registerWebsocket(mux, websocket.NewHandler(deps.Websocket, deps.Logger, deps.WebsocketOrigins))
	registerGRPC(mux, grpc.NewHandler(deps.GRPC, deps.Logger))
	registerSuite(mux, suite.NewHandler(deps.Suite, deps.Logger))
	registerFlow(mux, flow.NewHandler(deps.Flow, deps.Logger))
	registerMock(mux, mock.NewHandler(deps.Mock, deps.MockCode, deps.Logger).WithLifecycle(deps.Lifecycle, deps.ConsoleHeartbeat))
	registerService(mux, service.NewHandler(deps.Service, deps.ServiceConsole, deps.Logger, deps.Lifecycle, deps.ConsoleHeartbeat))
	registerAI(mux, ai.NewHandler(deps.AI, deps.AIGeneration, deps.AIChat, deps.Logger, deps.GenerationWriteTimeout))
	registerOAuth2(mux, oauth2.NewHandler(deps.OAuth2, deps.Logger))
	registerSync(mux, sync.NewHandler(deps.Sincronizacao, deps.Logger))
	registerCodegen(mux, codegen.NewHandler(deps.Codegen, deps.Logger))
	registerTransfer(mux, transfer.NewHandler(deps.Transfer, deps.Logger))
}

// registerHealth registra a verificação de saúde, a rota que não é de
// recurso nenhum.
func registerHealth(mux RouteRegistrar) {
	mux.HandleFunc("GET /api/health", health)
}

// health responde que o processo está de pé e quem ele é. É a rota de /api/
// que não pede token (ver middleware.Auth), para o monitoramento e os scripts
// de espera; e o campo service é como a linha de comando e o cliente do MCP
// conferem que quem ocupa a porta é mesmo um Resqui, e não outro programa.
func health(w http.ResponseWriter, _ *http.Request) {
	handler.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok", "service": "resqui"})
}
