// Command resqui sobe a API e a interface do cliente HTTP.
//
// Sem subcomando executa o servidor (run): configura flags, token, escuta,
// banco, mocks, serviços em contêiner, executor JS e AI, e entrega tudo a
// internal/adapter/inbound/http/server. Também atende `resqui mcp` (mcp.go) e
// os subcomandos internos `mock-worker` (ai.go) e `service-reaper`.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/middleware"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/server"
	"github.com/lasfh/resqui/internal/adapter/inbound/tray"
	"github.com/lasfh/resqui/internal/adapter/outbound/containerservice"
	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/adapter/outbound/keyring"
	outmcpsetup "github.com/lasfh/resqui/internal/adapter/outbound/mcpsetup"
	"github.com/lasfh/resqui/internal/adapter/outbound/mockjs"
	"github.com/lasfh/resqui/internal/adapter/outbound/mockserver"
	"github.com/lasfh/resqui/internal/adapter/outbound/preferences"
	"github.com/lasfh/resqui/internal/adapter/outbound/sqlite"
	"github.com/lasfh/resqui/internal/adapter/outbound/updatecheck"
	svcmock "github.com/lasfh/resqui/internal/application/mock"
	svcupdate "github.com/lasfh/resqui/internal/application/update"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
	"github.com/lasfh/resqui/internal/infrastructure/assets"
	"github.com/lasfh/resqui/internal/infrastructure/config"
	// Registra as traduções do catálogo no init; sem este import tudo sairia em português.
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
	"github.com/lasfh/resqui/internal/infrastructure/instances"
	"github.com/lasfh/resqui/internal/infrastructure/logging"
	"github.com/lasfh/resqui/internal/infrastructure/loopback"
)

// version é a versão do binário; deve ser var para aceitar injeção via -ldflags -X.
var version = "1.0"

// defaultAddr é o endereço padrão da interface, também usado pelo `resqui mcp`.
const defaultAddr = config.DefaultAddr

func setUserAgentVersion() {
	httpclient.SetUserAgent("resqui/" + version)
}

func main() {
	// Subcomandos internos executam antes do parse de flags e da bandeja.
	if len(os.Args) > 1 && os.Args[1] == mockjs.WorkerCommand {
		os.Exit(runMockWorker())
	}
	if len(os.Args) > 1 && os.Args[1] == containerservice.ReaperCommand {
		os.Exit(containerservice.RunReaper(os.Stdin))
	}
	setUserAgentVersion()
	// Lê o idioma antes do parse para que ajuda e erros iniciais já saiam traduzidos.
	l := localeFromArgs(os.Args[1:], "lang")
	execFn := func() error { return run(l) }
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		execFn = func() error { return runMCP(os.Args[2:], l) }
	}
	flag.Usage = func() { printUsage(l) }
	if err := execFn(); err != nil {
		fmt.Fprintln(os.Stderr, i18n.T(l, "erro: %v", err))
		os.Exit(1)
	}
}

// run sobe o servidor usando l para mensagens de CLI e bandeja; logs permanecem em português.
func run(l i18n.Locale) error {
	addr := flag.String("addr", defaultAddr,
		i18n.T(l, "endereço de escuta (o padrão atende só a própria máquina)"))
	dbPath := flag.String("db", defaultDBPath(), i18n.T(l, "caminho do banco SQLite"))
	verbose := flag.Bool("v", false, i18n.T(l, "log detalhado"))
	devCORS := flag.Bool("dev", false,
		i18n.T(l, "libera o CORS para o servidor de desenvolvimento do Vite (localhost:5173)"))
	tokenFlag := flag.String("token", "",
		i18n.T(l, "token de acesso à API (o padrão é a variável RESQUI_TOKEN ou, sem ela, gerar e reaproveitar um automaticamente)"))
	noToken := flag.Bool("no-token", false,
		i18n.T(l, "desliga a exigência de token; só faça isso em rede isolada"))
	allowedHosts := flag.String("hosts", "",
		i18n.T(l, "nomes de host aceitos além de localhost e endereços IP, separados por vírgula"))
	noTray := flag.Bool("no-tray", false,
		i18n.T(l, "não mostra o indicador na barra de menu; útil ao rodar em servidor ou CI"))
	openBrowser := flag.Bool("open", true, i18n.T(l, "abre a interface no navegador ao iniciar"))
	managed := flag.Bool("managed", false,
		i18n.T(l, "para quem sobe o Resqui a partir de outro programa (a extensão do editor): sem indicador, avisa na saída padrão quando está pronto e encerra quando a entrada padrão fecha"))
	embed := flag.String("embed", "",
		i18n.T(l, "deixa a interface ser aberta dentro de outro programa; único valor aceito: vscode"))
	var workspacesFlag stringSliceFlag
	flag.Var(&workspacesFlag, "workspace",
		i18n.T(l, "pasta de workspace associada a esta instância (pode ser repetida)"))
	// Registrada para o parse aceitar -lang e exibi-la na ajuda; o valor já foi lido em main.
	flag.String("lang", "", i18n.T(l, langFlagDescription))
	flag.Parse()
	openExplicit := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "open" {
			openExplicit = true
		}
	})

	log := logging.NewJSON(os.Stderr, logging.Level(*verbose))

	if err := prepareDataDir(*dbPath, defaultDataDir()); err != nil {
		return err
	}
	frameAncestors, err := frameAncestorsFor(*embed)
	if err != nil {
		return err
	}
	if *managed {
		// Quem gerencia o processo controla janela e ciclo de vida; além disso a bandeja ocuparia a thread principal.
		*noTray, *openBrowser = true, false
	}
	if err := validateListenAddr(*addr); err != nil {
		return err
	}
	token, err := resolveToken(*tokenFlag, envToken(), *noToken, *dbPath)
	if err != nil {
		return err
	}
	sec := server.Config{
		Token:           token,
		AllowDevOrigins: *devCORS,
		FrameAncestors:  frameAncestors,
		Managed:         *managed,
	}

	// Lê config.json antes do Listen para iniciar já em loopback ou na rede local.
	prefs := preferences.New(defaultDataDir())
	var networkPrefs server.NetworkPreferences
	if !*managed {
		networkPrefs = prefs
	}
	initialAllowLAN := networkPrefs != nil && networkPrefs.AllowLAN()
	loopbackHost, reqPort, splitErr := net.SplitHostPort(*addr)
	if splitErr != nil {
		loopbackHost, reqPort = "127.0.0.1", "7378"
	}
	if loopbackHost == "" {
		loopbackHost = "127.0.0.1"
	}
	listenAddr := *addr
	if initialAllowLAN {
		listenAddr = net.JoinHostPort("", reqPort)
	}

	// Reserva a porta antes de abrir o banco para não tocá-lo se já houver outra instância ativa.
	var ln net.Listener
	if initialAllowLAN {
		ln, err = net.Listen("tcp", listenAddr)
	} else {
		// Abre 127.0.0.1 e [::1] juntos para localhost funcionar em IPv4 e IPv6 sem expor na LAN.
		ln, err = loopback.Listen(listenAddr)
	}
	if err != nil {
		// Fora de -managed, reutiliza a instância existente abrindo a interface dela.
		// Em -managed, porta ocupada precisa retornar erro ao processo pai.
		if !*managed && isInstanceRunning(*addr) {
			hideExclusiveConsole()
			log.Info("já havia uma instância em execução; abrindo a interface dela",
				"address", friendlyAddr(*addr))
			tray.OpenBrowser(runningInstanceURL(*addr, token), log)
			return nil
		}
		return i18n.Errorf("escutar em %s: %w", listenAddr, err)
	}
	defer ln.Close()
	_, realPortStr, _ := net.SplitHostPort(ln.Addr().String())
	realPort, _ := strconv.Atoi(realPortStr)
	loopbackAddrStr := net.JoinHostPort(loopbackHost, realPortStr)
	var loopbackAddr net.Addr = ln.Addr()
	if initialAllowLAN {
		if resolved, resolveErr := net.ResolveTCPAddr("tcp", loopbackAddrStr); resolveErr == nil {
			loopbackAddr = resolved
		}
	}

	instanceKind := instances.KindDesktop
	if *managed || *embed == "vscode" {
		instanceKind = instances.KindVSCode
	}
	instancesDir := instances.Dir(defaultDataDir())
	unregisterInstance, regErr := instances.Register(instancesDir, instances.Record{
		PID:        os.Getpid(),
		Addr:       loopbackAddrStr,
		Token:      token,
		Kind:       instanceKind,
		Workspaces: collectWorkspaces(workspacesFlag, os.Getenv("RESQUI_WORKSPACES")),
	})
	if regErr != nil {
		log.Warn("não foi possível registrar a instância para descoberta do MCP", "error", regErr)
	}
	defer unregisterInstance()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := sqlite.OpenContext(ctx, *dbPath)
	if err != nil {
		return err
	}
	defer st.Close()
	log.Info("banco de dados aberto", "path", *dbPath)
	if *allowedHosts != "" {
		sec.ExtraHosts = strings.Split(*allowedHosts, ",")
	}

	uiFS, hasUI := assets.Dist()

	// Mocks seguem a política de exposição da API; as rotas são lidas do banco via Program.
	programLoader := svcmock.NewProgramLoader(st)
	mocks := mockserver.NewManager(loopbackHost, programLoader.CollectionRoutes, log)
	if initialAllowLAN {
		mocks.SetAllowLAN(true)
	}
	// defer de services.Close vem antes de mocks.Close para rodar depois: primeiro
	// os mocks param de encaminhar pedidos, depois os contêineres são parados.
	dbID := databaseID(ctx, st, *dbPath, log)
	services := containerservice.New(containerservice.Config{
		Store:      st,
		Ports:      mocks,
		Log:        log,
		Locale:     l,
		DatabaseID: dbID,
	})
	defer services.Close()
	defer mocks.Close()
	mocks.UseServices(services)
	// Mocks com código rodam apenas no subprocesso local `resqui mock-worker`.
	// defer vem depois de mocks.Close para encerrar workers antes dos servidores
	// (pedidos em trânsito recebem 503 em vez de travar).
	executor := mockjs.New(mockjs.Config{
		Version: version,
		Log:     log,
	})
	defer executor.Close()
	mocks.UseExecutor(executor, programLoader.CollectionProgram)
	// Chaves de AI ficam no chaveiro do sistema (por banco), com fallback para SQLite.
	var keyringBackend keyring.Backend
	if strings.TrimSpace(os.Getenv("RESQUI_DISABLE_KEYRING")) == "" {
		keyringBackend = keyring.System()
	}
	aiKeys := keyring.NewProviderKeyStore(keyringBackend, st, dbID, log)
	aiRouter := buildAI(aiKeys, os.Getenv, log)

	mcpSetup := outmcpsetup.New(outmcpsetup.Options{
		Addr:          *addr,
		DBPath:        *dbPath,
		DefaultAddr:   defaultAddr,
		DefaultDBPath: defaultDBPath(),
		Managed:       *managed,
		InstancesDir:  instancesDir,
		CurrentPID:    os.Getpid(),
	})
	var updatePref svcupdate.Preference
	var updateFetcher svcupdate.Fetcher
	if !*managed && strings.TrimSpace(os.Getenv("RESQUI_DISABLE_UPDATE_CHECK")) == "" {
		updatePref = prefs
		updateFetcher = updatecheck.NewGitHubClient(version)
	}
	updateSvc := svcupdate.NewService(version, *managed, updatePref, updateFetcher, log)
	updateSvc.Start(ctx)

	srv := server.New(sec, server.Deps{
		Repository:       st,
		Assets:           uiFS,
		Mocks:            mocks,
		Executor:         executor,
		NetworkPrefs:     networkPrefs,
		OnAllowLANChange: mocks.SetAllowLAN,
		Services:         services,
		AI:               aiRouter,
		AIKeys:           aiKeys,
		MCPSetup:         mcpSetup,
		Update:           updateSvc,
	}, log)
	srv.SetListener(ln, loopbackAddr, initialAllowLAN)
	defer srv.CloseListener()
	// Usa o mesmo transporte protegido da API para impedir SSRF contra a própria escuta.
	mocks.UseProxyTransport(srv.OutboundTransport())
	// Bloqueia autoconexão na porta real (inclusive com -addr :0) para impedir acesso à própria API/token.
	protectAddr := loopbackAddr
	if initialAllowLAN {
		protectAddr = &net.TCPAddr{IP: net.IPv4zero, Port: realPort}
	}
	if err := srv.ProtectListener(protectAddr); err != nil {
		return err
	}
	// Religa mocks ativos; falha em um não impede os demais nem a subida do servidor.
	if cfgs, err := st.ListMockConfigs(ctx); err != nil {
		log.Warn("não foi possível ler a configuração dos mocks", "error", err)
	} else {
		for _, cfg := range cfgs {
			if !cfg.Enabled {
				continue
			}
			if err := mocks.Apply(cfg); err != nil {
				log.Warn("mock não pôde subir", "error", err, "collection", cfg.CollectionID)
			}
		}
	}

	base := interfaceURL(loopbackAddrStr)
	openURL := func() string {
		if token == "" {
			return base
		}
		code, err := srv.IssueLoginCode()
		if err != nil {
			log.Warn("não foi possível gerar código de abertura da interface", "error", err)
			return base
		}
		return config.LoginURL(loopbackAddrStr, code)
	}
	if hasUI {
		// Nunca registra o token no log.
		log.Info("interface disponível", "url", base)
	} else {
		log.Info("apenas API (frontend não embutido)", "url", base+"/api/health")
	}
	if token == "" {
		log.Warn("token desligado: qualquer processo que alcance esta porta tem acesso total")
	} else {
		log.Info("API protegida por token", "header", "X-Resqui-Token",
			"source", tokenSource(*tokenFlag, envToken(), *dbPath))
	}
	if srv.AllowLAN() {
		log.Warn("acesso na rede local liberado", "addresses", srv.LANAddresses())
	}

	errCh := make(chan error, 1)
	go func() {
		if err := srv.Serve(ln); err != nil {
			errCh <- err
		}
	}()

	if *managed {
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		defer cancel()
		ignoreBrokenPipe()
		go watchStdin(os.Stdin, cancel)
		// Emitido após iniciar Serve; conexões antecipadas ficam na fila do Listen.
		if err := writeReady(os.Stdout, ln.Addr()); err != nil {
			_ = shutdownServer(srv)
			return err
		}
	}

	if shouldOpenBrowser(*openBrowser, openExplicit, *managed, *noTray, *devCORS, hasUI) {
		// Goroutine evita bloquear a bandeja (no Linux, xdg-open pode esperar o navegador).
		url := openURL()
		go tray.OpenBrowser(url, log)
	}

	// No macOS a bandeja exige a thread principal, então ela comanda o encerramento.
	if !*noTray && hasUI {
		go func() {
			select {
			case <-ctx.Done():
			case err := <-errCh:
				log.Error("servidor parou", "error", err)
			}
			tray.Quit()
		}()

		hideExclusiveConsole()
		tray.Run(tray.Options{
			Info: tray.Info{
				Version:  version,
				URL:      base,
				Address:  config.BrowserAddr(loopbackAddrStr),
				Token:    token,
				DBPath:   *dbPath,
				Loopback: !initialAllowLAN,
			},
			ExposedOnLAN:    srv.AllowLAN,
			UpdateAvailable: updateSvc.AvailableUpdate,
			OpenURL:         openURL,
			Locale:          trayLocale(os.Args[1:], i18n.LookupEnv, tray.SystemLocales),
			Stats:           trayStats(st, srv.ActiveRuns, log),
			Log:             log,
		})
		log.Info("encerrando")
		return shutdownServer(srv)
	}

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		log.Info("encerrando")
	}
	return shutdownServer(srv)
}

const langFlagDescription = "idioma do que o Resqui escreve para a pessoa: pt-BR, en ou es (o padrão vem de RESQUI_LANG, LC_ALL, LC_MESSAGES ou LANG)"

func printUsage(l i18n.Locale) {
	w := flag.CommandLine.Output()
	fmt.Fprint(w, i18n.T(l, `uso: resqui [opções]     sobe a API e a interface
     resqui mcp [opções] liga um agente de IA à instância no ar
                         (veja resqui mcp -h)

opções do servidor:
`))
	flag.PrintDefaults()
	fmt.Fprint(w, i18n.T(l, `
variáveis de ambiente:
  RESQUI_TOKEN
    	token de acesso à API quando -token não é dado; não é gravado em disco
  RESQUI_LANG
    	idioma, quando -lang não é dado
`))
}

func interfaceURL(addr string) string {
	return config.InterfaceURL(addr)
}

// runningInstanceURL obtém código descartável de login na instância ativa;
// se falhar, retorna a URL limpa.
func runningInstanceURL(addr, token string) string {
	base := interfaceURL(addr)
	if token == "" {
		return base
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+friendlyAddr(addr)+"/api/auth/code", nil)
	if err != nil {
		return base
	}
	req.Header.Set(middleware.TokenHeader, token)
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return base
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return base
	}
	var out struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<10)).Decode(&out); err != nil || out.Code == "" {
		return base
	}
	return config.LoginURL(addr, out.Code)
}

// isInstanceRunning confirma via /api/health que a porta pertence a outro Resqui.
func isInstanceRunning(addr string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+friendlyAddr(addr)+"/api/health", nil)
	if err != nil {
		return false
	}
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()

	var health struct {
		Service string `json:"service"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<10)).Decode(&health); err != nil {
		return false
	}
	return health.Service == "resqui"
}

// statsReader isola a leitura de estatísticas do repositório.
type statsReader interface {
	Stats(ctx context.Context) (shared.Stats, error)
}

// trayStats fornece coleções, requisições e execuções para a bandeja.
// Em falha de leitura do banco, zera apenas os contadores persistidos.
func trayStats(st statsReader, activeRuns func() int64, log *slog.Logger) func(context.Context) (int, int, int64) {
	return func(ctx context.Context) (int, int, int64) {
		stats, err := st.Stats(ctx)
		if err != nil {
			log.DebugContext(ctx, "não foi possível ler as estatísticas", "error", err)
			return 0, 0, activeRuns()
		}
		return stats.Collections, stats.Requests, activeRuns()
	}
}

func shutdownServer(srv *server.Server) error {
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

func resolveToken(flagToken, envTok string, disabled bool, dbPath string) (string, error) {
	return config.ResolveToken(flagToken, envTok, disabled, dbPath, middleware.NewToken)
}

func tokenSource(flagToken, envTok, dbPath string) string {
	return config.TokenSource(flagToken, envTok, dbPath)
}

func prepareDataDir(dbPath, defaultDir string) error {
	return config.PrepareDataDir(dbPath, defaultDir)
}

func defaultDataDir() string {
	return config.DefaultDataDir()
}

func defaultDBPath() string {
	return config.DefaultDBPath()
}

func validateListenAddr(addr string) error {
	if !server.IsLoopback(addr) {
		return i18n.Errorf("endereço de escuta fora de localhost recusado (%s); use a opção \"Liberar na rede local\" na interface", addr)
	}
	return nil
}

func shouldOpenBrowser(open, openExplicit, managed, noTray, devCORS, hasUI bool) bool {
	if !hasUI || managed || !open {
		return false
	}
	if !openExplicit && (noTray || devCORS) {
		return false
	}
	return true
}

func friendlyAddr(addr string) string {
	return config.FriendlyAddr(addr)
}
