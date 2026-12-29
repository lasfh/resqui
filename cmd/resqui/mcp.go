package main

import (
	"context"
	"encoding/json"
	"flag"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/lasfh/resqui/internal/adapter/inbound/mcp"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/infrastructure/instances"
	"github.com/lasfh/resqui/internal/infrastructure/logging"
)

// stringSliceFlag permite repetir uma flag (ex.: -workspace).
type stringSliceFlag []string

func (l *stringSliceFlag) String() string { return strings.Join(*l, ",") }
func (l *stringSliceFlag) Set(v string) error {
	*l = append(*l, v)
	return nil
}

// collectWorkspaces une os caminhos de -workspace e do JSON em RESQUI_WORKSPACES.
func collectWorkspaces(flags []string, envJSON string) []string {
	out := make([]string, 0, len(flags))
	out = append(out, flags...)
	raw := strings.TrimSpace(envJSON)
	if raw == "" {
		return out
	}
	var fromEnv []string
	if err := json.Unmarshal([]byte(raw), &fromEnv); err == nil {
		out = append(out, fromEnv...)
	}
	return out
}

type diskInstanceSource struct {
	dir string
}

func (f diskInstanceSource) List() []mcp.InstanceInfo {
	live := instances.List(f.dir)
	out := make([]mcp.InstanceInfo, 0, len(live))
	for _, r := range live {
		out = append(out, mcp.InstanceInfo{
			ID:         r.ID,
			Kind:       r.Kind,
			Addr:       r.Addr,
			Token:      r.Token,
			Workspaces: r.Workspaces,
		})
	}
	return out
}

type mcpResolveOptions struct {
	addrExplicit bool
	addr         string
	workspace    string
	cwd          string
	tokenFlag    string
	dbPath       string
	instancesDir string
}

// resolveMCPTarget escolhe a instância do Resqui (endereço e token) para conexão inicial do MCP.
func resolveMCPTarget(o mcpResolveOptions) (addr, token string, err error) {
	if o.addrExplicit {
		return o.addr, readDiskToken(o.tokenFlag, o.dbPath), nil
	}
	live := instances.List(o.instancesDir)
	if ws := strings.TrimSpace(o.workspace); ws != "" {
		rec, ok := instances.MatchWorkspace(live, ws)
		if !ok {
			return "", "", i18n.Errorf("nenhuma instância ativa do Resqui encontrada para o workspace %q", ws)
		}
		tok := rec.Token
		if o.tokenFlag != "" {
			tok = o.tokenFlag
		}
		return rec.Addr, tok, nil
	}
	if o.cwd != "" {
		if rec, ok := instances.MatchWorkspace(live, o.cwd); ok {
			tok := rec.Token
			if o.tokenFlag != "" {
				tok = o.tokenFlag
			}
			return rec.Addr, tok, nil
		}
	}
	if _, ok := instances.DefaultDesktop(live); ok {
		return o.addr, readDiskToken(o.tokenFlag, o.dbPath), nil
	}
	// Compatibilidade quando não há desktop registrado, mas a porta padrão responde.
	if isInstanceRunning(o.addr) {
		return o.addr, readDiskToken(o.tokenFlag, o.dbPath), nil
	}
	if len(live) > 0 {
		tok := live[0].Token
		if o.tokenFlag != "" {
			tok = o.tokenFlag
		}
		return live[0].Addr, tok, nil
	}
	return o.addr, readDiskToken(o.tokenFlag, o.dbPath), nil
}

// runMCP conecta um agente de AI via MCP à instância do Resqui em execução.
// Sem -addr explícito, descobre a janela do VS Code pelo diretório atual ou a instância desktop.
func runMCP(args []string, l i18n.Locale) error {
	fs := flag.NewFlagSet("resqui mcp", flag.ExitOnError)
	addr := fs.String("addr", defaultAddr, i18n.T(l, "endereço da instância do Resqui a controlar"))
	workspace := fs.String("workspace", "", i18n.T(l, "caminho da pasta de workspace para escolher a instância do VS Code"))
	dbPath := fs.String("db", defaultDBPath(),
		i18n.T(l, "caminho do banco, usado para encontrar o arquivo de token ao lado dele"))
	tokenFlag := fs.String("token", "",
		i18n.T(l, "token de acesso à API (o padrão é ler o arquivo guardado ao lado do banco)"))
	readOnly := fs.Bool("read-only", false,
		i18n.T(l, "registra apenas as ferramentas que não mudam nada, nem no Resqui nem na API sob teste"))
	maxBody := fs.Int("max-body", 8192,
		i18n.T(l, "quantos bytes de um corpo de resposta cabem no resultado de uma ferramenta"))
	verbose := fs.Bool("v", false, i18n.T(l, "log detalhado no stderr"))
	// Registrada para o parse aceitar -lang e exibi-la na ajuda; o valor já foi lido em main.
	fs.String("lang", "", i18n.T(l, langFlagDescription))
	if err := fs.Parse(args); err != nil {
		return err
	}

	addrExplicit := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "addr" {
			addrExplicit = true
		}
	})

	// No transporte stdio o stdout é o protocolo; todo log vai para stderr.
	log := logging.NewJSON(os.Stderr, logging.Level(*verbose))

	instancesDir := instances.Dir(defaultDataDir())
	cwd, _ := os.Getwd()
	targetAddr, targetToken, err := resolveMCPTarget(mcpResolveOptions{
		addrExplicit: addrExplicit,
		addr:         *addr,
		workspace:    *workspace,
		cwd:          cwd,
		tokenFlag:    *tokenFlag,
		dbPath:       *dbPath,
		instancesDir: instancesDir,
	})
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	return mcp.Serve(ctx, mcp.Options{
		Address:   targetAddr,
		Token:     targetToken,
		Version:   version,
		ReadOnly:  *readOnly,
		BodyLimit: *maxBody,
		Log:       log,
		Locale:    l,
		Instances: diskInstanceSource{dir: instancesDir},
	})
}

// readDiskToken lê o token salvo ao lado do banco; vazio é válido se a instância usar -no-token.
func readDiskToken(flagToken, dbPath string) string {
	if flagToken != "" {
		return flagToken
	}
	b, err := os.ReadFile(filepath.Join(filepath.Dir(dbPath), "token"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
