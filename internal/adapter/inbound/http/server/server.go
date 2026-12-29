// Package server é a raiz de composição da API do Resqui: monta uma vez só as
// dependências, as rotas, a página, os middlewares e o http.Server, e cuida do
// desligamento.
//
// Recursos com vida própria (flags, log, token, escuta, banco, gerentes de
// mocks e serviços, executor de mocks JS, configuração de rede e AI) ficam com
// quem chama (cmd/resqui), que deve fechá-los após Shutdown nesta ordem:
// executor, gerente de mocks, gerente de serviços e banco.
//
// Este pacote não importa internal/adapter/outbound/mockjs nem
// internal/adapter/inbound/mcp para evitar ciclo com os testes internos deles;
// os colaboradores chegam pelas interfaces de deps.go.
package server

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/middleware"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/routes"
	"github.com/lasfh/resqui/internal/adapter/outbound/auth"
	"github.com/lasfh/resqui/internal/adapter/outbound/grpcclient"
	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/adapter/outbound/script"
	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	svcai "github.com/lasfh/resqui/internal/application/ai"
	svcauth "github.com/lasfh/resqui/internal/application/auth"
	svcbenchmark "github.com/lasfh/resqui/internal/application/benchmark"
	svccodegen "github.com/lasfh/resqui/internal/application/codegen"
	svccollection "github.com/lasfh/resqui/internal/application/collection"
	svccookie "github.com/lasfh/resqui/internal/application/cookie"
	"github.com/lasfh/resqui/internal/application/engine"
	svcenvironment "github.com/lasfh/resqui/internal/application/environment"
	svcexample "github.com/lasfh/resqui/internal/application/example"
	svcfile "github.com/lasfh/resqui/internal/application/file"
	svcflow "github.com/lasfh/resqui/internal/application/flow"
	svcfolder "github.com/lasfh/resqui/internal/application/folder"
	svcglobals "github.com/lasfh/resqui/internal/application/globals"
	svcgrpc "github.com/lasfh/resqui/internal/application/grpc"
	svchistory "github.com/lasfh/resqui/internal/application/history"
	svcmcpsetup "github.com/lasfh/resqui/internal/application/mcpsetup"
	svcmock "github.com/lasfh/resqui/internal/application/mock"
	svcnetwork "github.com/lasfh/resqui/internal/application/network"
	svcoauth2 "github.com/lasfh/resqui/internal/application/oauth2"
	svcrequest "github.com/lasfh/resqui/internal/application/request"
	svcrun "github.com/lasfh/resqui/internal/application/run"
	svcscript "github.com/lasfh/resqui/internal/application/script"
	svcservice "github.com/lasfh/resqui/internal/application/service"
	svcsuite "github.com/lasfh/resqui/internal/application/suite"
	"github.com/lasfh/resqui/internal/application/suiteengine"
	svcsync "github.com/lasfh/resqui/internal/application/sync"
	svctransfer "github.com/lasfh/resqui/internal/application/transfer"
	svcupdate "github.com/lasfh/resqui/internal/application/update"
	svcwebsocket "github.com/lasfh/resqui/internal/application/websocket"
	svcworkspace "github.com/lasfh/resqui/internal/application/workspace"
	dombench "github.com/lasfh/resqui/internal/domain/benchmark"
	"github.com/lasfh/resqui/internal/domain/execution"
	domnet "github.com/lasfh/resqui/internal/domain/network"
	"github.com/lasfh/resqui/internal/domain/variable"
)

// Server é a API montada, pronta para servir.
type Server struct {
	cfg        Config
	log        *slog.Logger
	auth       *svcauth.Service
	assets     fs.FS // nil serve apenas a API
	runner     *httpclient.Runner
	runs       atomic.Int64
	rodadas    chan struct{} // semáforo das rodadas de coleção simultâneas
	benchmarks chan struct{} // semáforo dos benchmarks simultâneos
	iaVagas    *svcai.Slots
	vida       *handler.Lifecycle // encerrado em Shutdown para liberar fluxos SSE
	routes     routes.Deps
	http       *http.Server

	// Controle dinâmico da escuta (loopback ↔ todas as interfaces).
	allowLAN           atomic.Bool
	lanMu              sync.Mutex
	primaryAddr        net.Addr
	activeLn           *connTrackingListener
	serving            bool
	closed             bool
	onLANChange        func(allow bool)
	discoverNetworkIPs func() []string
}

// tempos reúne prazos que apenas os testes sobrescrevem (zero usa o padrão).
type tempos struct {
	scripts            time.Duration
	batimentoDoConsole time.Duration
	escritaDaGeracao   time.Duration
}

// New monta a API uma única vez sobre deps, sem abrir porta. Colaboradores
// opcionais nil permanecem ausentes; Repository e log são obrigatórios.
func New(cfg Config, deps Deps, log *slog.Logger) *Server {
	return montar(cfg, deps, log, tempos{})
}

func montar(cfg Config, deps Deps, log *slog.Logger, t tempos) *Server {
	repo := deps.Repository

	r := httpclient.New()
	grpcClient := grpcclient.New(r)
	r.SetGRPCInvoker(grpcClient)
	// Sem Rand próprio, o gerador pode ser compartilhado entre execuções simultâneas.
	dynamic := &variable.Generator{}
	// ScriptHost acessa o jar e as opções pelo contexto, permitindo criar o
	// sandbox antes do engine. Instrument permite cancelar scripts em laço
	// dentro de uma rodada de coleção e contabilizar falhas.
	scripts := suiteengine.Instrument(script.New(script.Options{
		Logger: log, Timeout: t.scripts, Sender: engine.ScriptHost{}, Cookies: engine.ScriptHost{}, Dynamic: dynamic,
	}))
	// Tokens OAuth 2.0 ficam em tabela separada para não vazar em GETs ou exportações.
	tokens := auth.NewTokenManager(svcoauth2.NewDBTokenStore(repo), auth.Options{})
	// Pedidos de token usam a mesma trava anti-SSRF/autoconexão do runner.
	tokens.UseTransport(r.OutboundTransport())
	eng := engine.New(r, engine.Options{
		Scripts: scripts, Tokens: svcoauth2.NewTokenSource(tokens), Logger: log, Dynamic: dynamic,
	})

	authSvc := svcauth.NewService(cfg.Token)
	s := &Server{
		cfg: cfg, log: log, auth: authSvc, assets: deps.Assets, runner: r,
		rodadas:     make(chan struct{}, svcsuite.MaxConcurrentRuns),
		benchmarks:  make(chan struct{}, dombench.MaxSimultaneous),
		iaVagas:     svcai.NewSlots(),
		vida:        handler.NewLifecycle(),
		onLANChange: deps.OnAllowLANChange,
	}

	// Serviços são instanciados uma única vez por servidor para compartilhar
	// estado em memória (autorizações OAuth pendentes, semáforos, vagas de AI)
	// e o contador s.runs passado por ponteiro.
	collectionStore := sqlite.NewCollectionStore(repo)
	folderStore := sqlite.NewFolderStore(repo)
	requestStore := sqlite.NewRequestStore(repo)
	envStore := sqlite.NewEnvironmentStore(repo)
	historyStore := sqlite.NewHistoryStore(repo)
	cookieStore := sqlite.NewCookieStore(repo)
	workspaceStore := sqlite.NewWorkspaceStore(repo)
	fileStore := sqlite.NewFileStore(repo)
	flowStore := sqlite.NewFlowStore(repo)
	mockStore := sqlite.NewMockStore(repo)
	serviceStore := sqlite.NewServiceStore(repo)
	aiStore := sqlite.NewAIStore(repo)
	oauthStore := sqlite.NewOAuthStore(repo)
	syncStore := sqlite.NewSyncStore(repo)
	transferStore := sqlite.NewTransferStore(repo)

	fileSvc := svcfile.NewService(fileStore)
	runSvc := svcrun.NewService(repo, eng, fileSvc, &s.runs, log)
	grpcSvc := svcgrpc.NewService(runSvc, fileSvc, grpcClient)
	websocketSvc := svcwebsocket.NewService(runSvc, r, &s.runs).WithGRPC(
		func(ctx context.Context, spec httpclient.Spec) (svcwebsocket.GRPCStream, *execution.Response, error) {
			sess, opened, err := grpcClient.OpenStream(ctx, spec)
			if err != nil {
				return nil, opened, err
			}
			return sess, opened, nil
		},
		fileSvc,
	)
	mockSvc := svcmock.NewService(mockStore, deps.Mocks, deps.Executor, deps.Services, log)
	serviceSvc := svcservice.NewService(serviceStore, deps.Services, log)
	var aiSvc *svcai.Service
	if deps.AIKeys != nil {
		aiSvc = svcai.NewService(&keyedAIRepo{AIStore: aiStore, keys: deps.AIKeys}, deps.AI, deps.Executor, deps.Services, s.iaVagas, cfg.Token, log)
	} else {
		aiSvc = svcai.NewService(aiStore, deps.AI, deps.Executor, deps.Services, s.iaVagas, cfg.Token, log)
	}
	oauth2Svc := svcoauth2.NewService(oauthStore, tokens, dynamic, log)
	syncSvc := svcsync.NewService(syncStore)

	// Em desenvolvimento a interface vem do Vite (outra porta), então o
	// WebSocket de controle precisa liberar as mesmas origens do CORS.
	var origins []string
	if cfg.AllowDevOrigins {
		origins = middleware.DevHosts()
	}

	if tp, ok := deps.NetworkPrefs.(svcnetwork.TransportPreference); ok {
		r.SetTransportProvider(func() httpclient.TransportConfig {
			cfg := tp.Transport()
			return httpclient.TransportConfig{
				ProxyURL:    cfg.ProxyURL,
				NoProxy:     cfg.NoProxy,
				ExtraCAFile: cfg.ExtraCAFile,
				ClientCerts: cfg.ClientCerts,
			}
		})
	}
	networkSvc := svcnetwork.NewService(deps.NetworkPrefs, s, log).WithTransportValidator(func(cfg domnet.TransportSettings) error {
		return httpclient.ValidateTransportConfig(httpclient.TransportConfig{
			ProxyURL:    cfg.ProxyURL,
			NoProxy:     cfg.NoProxy,
			ExtraCAFile: cfg.ExtraCAFile,
			ClientCerts: cfg.ClientCerts,
		})
	})

	updateSvc := deps.Update
	if updateSvc == nil {
		updateSvc = svcupdate.NewService("", cfg.Managed, nil, nil, log)
	}

	s.routes = routes.Deps{
		Auth:     authSvc,
		Network:  networkSvc,
		Update:   updateSvc,
		MCPSetup: svcmcpsetup.NewService(deps.MCPSetup, cfg.Managed, log),
		// Apagar uma coleção encerra o mock dela, pelo serviço dos mocks.
		Collection:  svccollection.NewService(collectionStore, mockSvc, log),
		Folder:      svcfolder.NewService(folderStore),
		Request:     svcrequest.NewService(requestStore),
		Example:     svcexample.NewService(requestStore),
		Environment: svcenvironment.NewService(envStore),
		History:     svchistory.NewService(historyStore),
		Globals:     svcglobals.NewService(envStore),
		Script:      svcscript.NewService(),
		Cookie:      svccookie.NewService(cookieStore),
		Workspace:   svcworkspace.NewService(workspaceStore),
		File:        fileSvc,
		Run:         runSvc,
		Benchmark:   svcbenchmark.NewService(runSvc, fileSvc, r, &s.runs, s.benchmarks),
		// Mesmo runner do envio: aplica a trava de autoconexão a WebSocket e gRPC.
		Websocket:      websocketSvc,
		GRPC:           grpcSvc,
		Suite:          svcsuite.NewService(collectionStore, runSvc, fileSvc, &s.runs, s.rodadas),
		Flow:           svcflow.NewService(flowStore, runSvc, fileSvc, &s.runs),
		Mock:           mockSvc,
		MockCode:       mockSvc,
		Service:        serviceSvc,
		ServiceConsole: serviceSvc,
		AI:             aiSvc,
		AIGeneration:   aiSvc,
		AIChat:         aiSvc,
		OAuth2:         oauth2Svc,
		Sincronizacao:  syncSvc,
		// Mesmo runner do envio para gerar código fiel à execução real.
		Codegen:  svccodegen.NewService(requestStore, runSvc, fileSvc, r),
		Transfer: svctransfer.NewService(transferStore),

		Logger:                 log,
		Lifecycle:              s.vida,
		WebsocketOrigins:       origins,
		ConsoleHeartbeat:       t.batimentoDoConsole,
		GenerationWriteTimeout: t.escritaDaGeracao,
		SyncGuards: routes.SyncGuards{
			Collection: middleware.ReadOnly(syncSvc.CheckCollection, log),
			Folder:     middleware.ReadOnly(syncSvc.CheckFolder, log),
			Request:    middleware.ReadOnly(syncSvc.CheckRequest, log),
		},
	}

	mux := http.NewServeMux()
	s.registrarRotas(mux)

	s.http = &http.Server{
		// Ordem de fora para dentro: idioma (para recusas já saírem traduzidas),
		// Host, cabeçalhos de segurança, CORS, sessão/token e log.
		Handler: middleware.Locale(middleware.HostCheck(cfg.ExtraHosts)(middleware.SecurityHeaders(
			middleware.CORS(cfg.AllowDevOrigins)(middleware.AuthWithSessions(cfg.Token, authSvc)(middleware.Logging(log)(mux)))))),
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			return context.WithValue(ctx, requestConnKey{}, c)
		},
		ReadHeaderTimeout: 10 * time.Second,
		// Sem WriteTimeout/ReadTimeout: requisições testadas podem levar até o
		// timeout do usuário e importações grandes variam conforme a conexão.
		// IdleTimeout limita conexões keep-alive ociosas.
		IdleTimeout: 120 * time.Second,
		ErrorLog:    slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	// Shutdown não cancela o contexto dos pedidos ativos; sem este aviso,
	// fluxos SSE abertos (console de serviço, /run) prenderiam o encerramento
	// até o timeout.
	s.http.RegisterOnShutdown(s.vida.Shutdown)
	return s
}

// registrarRotas aceita routes.RouteRegistrar (em vez de *http.ServeMux) para que
// testes possam inspecionar o conjunto de rotas sem subir o roteador real.
func (s *Server) registrarRotas(mux routes.RouteRegistrar) {
	routes.Register(mux, s.routes)
	if s.assets != nil {
		mux.Handle("/", s.spaHandler())
	}
}

// Handler devolve o roteador completo (API + frontend), montado uma vez em New.
func (s *Server) Handler() http.Handler { return s.http.Handler }

// ProtectListener impede que requisições disparadas por conteúdo de terceiros
// (coleções importadas, fluxos, scripts pm.sendRequest, WebSocket e pedidos de
// token OAuth 2.0) alcancem a própria API no endereço addr. Sem chamada, a
// trava fica desligada (ver internal/adapter/outbound/httpclient).
func (s *Server) ProtectListener(addr net.Addr) error {
	return s.runner.ProtectListener(addr)
}

// OutboundTransport devolve o transporte HTTP protegido pela trava anti-SSRF
// do servidor, usado pelo proxy fallback do servidor mock.
func (s *Server) OutboundTransport() http.RoundTripper {
	return s.runner.OutboundTransport()
}

// Serve atende pedidos em ln até Shutdown (retornando nil); outros fins
// retornam o erro da escuta.
func (s *Server) Serve(ln net.Listener) error {
	s.lanMu.Lock()
	if s.closed {
		s.lanMu.Unlock()
		return nil
	}
	if s.activeLn == nil {
		s.activeLn = wrapTrackedListener(ln)
	}
	if s.primaryAddr == nil && ln != nil {
		s.primaryAddr = ln.Addr()
	}
	s.serving = true
	cur := s.activeLn
	s.lanMu.Unlock()

	for {
		err := s.http.Serve(cur)
		if errors.Is(err, http.ErrServerClosed) {
			s.lanMu.Lock()
			s.serving = false
			s.lanMu.Unlock()
			return nil
		}
		s.lanMu.Lock()
		next := s.activeLn
		closed := s.closed
		if !closed && next != nil && next != cur {
			cur = next
			s.lanMu.Unlock()
			continue
		}
		s.serving = false
		s.lanMu.Unlock()
		return err
	}
}

// Shutdown encerra a escuta e aguarda pedidos em curso até ctx expirar.
// Antes de esperar, sinaliza s.vida para encerrar fluxos SSE abertos.
func (s *Server) Shutdown(ctx context.Context) error {
	err := s.http.Shutdown(ctx)
	s.lanMu.Lock()
	s.closed = true
	if !s.serving && s.activeLn != nil {
		_ = s.activeLn.Close()
	}
	s.activeLn = nil
	s.lanMu.Unlock()
	return err
}

// IssueLoginCode gera um código descartável de uso único para abrir a
// interface autenticada no navegador sem colocar o token mestre na URL.
func (s *Server) IssueLoginCode() (string, error) {
	return s.auth.IssueLoginCode()
}

// ActiveRuns devolve quantas requisições foram executadas desde que o resqui subiu.
func (s *Server) ActiveRuns() int64 { return s.runs.Load() }
