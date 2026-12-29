// Package mcpsetup detecta aplicativos de IA instalados no computador e
// configura a entrada "resqui" nos arquivos JSON de MCP de forma atômica,
// preservando todas as demais chaves e servidores existentes.
package mcpsetup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"

	dommcp "github.com/lasfh/resqui/internal/domain/mcpsetup"
	"github.com/lasfh/resqui/internal/infrastructure/instances"
)

const serverName = "resqui"

// Options parametriza os caminhos e argumentos usados pelo Store. Em testes,
// HomeDir, ConfigDir, Executable e GOOS são preenchidos para isolar em t.TempDir().
type Options struct {
	Executable    string
	Addr          string
	DBPath        string
	DefaultAddr   string
	DefaultDBPath string
	Managed       bool
	HomeDir       string
	ConfigDir     string
	GOOS          string
	InstancesDir  string
	CurrentPID    int
}

// Store gerencia leitura e gravação atômica das configurações MCP locais.
type Store struct {
	mu            sync.Mutex
	executable    string
	addr          string
	dbPath        string
	defaultAddr   string
	defaultDBPath string
	managed       bool
	homeDir       string
	configDir     string
	goos          string
	instancesDir  string
	currentPID    int
}

type clientSpec struct {
	id         string
	name       string
	configPath string
	detectDirs []string
	// rootKey é "mcpServers" na maioria dos apps e "servers" no VS Code.
	rootKey string
	// includeTypeStdio adiciona "type": "stdio" (exigido pelo VS Code).
	includeTypeStdio bool
}

// New cria um Store resolvendo automaticamente executável e diretórios padrão
// do sistema operacional quando não informados explicitamente.
func New(opts Options) *Store {
	exe := opts.Executable
	if exe == "" {
		if resolved, err := os.Executable(); err == nil {
			if realPath, evalErr := filepath.EvalSymlinks(resolved); evalErr == nil {
				resolved = realPath
			}
			exe = resolved
		} else {
			exe = "resqui"
		}
	}
	home := opts.HomeDir
	if home == "" {
		if h, err := os.UserHomeDir(); err == nil {
			home = h
		}
	}
	cfgDir := opts.ConfigDir
	if cfgDir == "" {
		if c, err := os.UserConfigDir(); err == nil {
			cfgDir = c
		}
	}
	goos := opts.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	return &Store{
		executable:    exe,
		addr:          opts.Addr,
		dbPath:        opts.DBPath,
		defaultAddr:   opts.DefaultAddr,
		defaultDBPath: opts.DefaultDBPath,
		managed:       opts.Managed,
		homeDir:       home,
		configDir:     cfgDir,
		goos:          goos,
		instancesDir:  opts.InstancesDir,
		currentPID:    opts.CurrentPID,
	}
}

func (s *Store) specs() []clientSpec {
	var out []clientSpec
	if s.configDir != "" {
		claudeDir := filepath.Join(s.configDir, "Claude")
		out = append(out, clientSpec{
			id:         dommcp.ClientClaudeDesktop,
			name:       "Claude Desktop",
			configPath: filepath.Join(claudeDir, "claude_desktop_config.json"),
			detectDirs: []string{claudeDir},
			rootKey:    "mcpServers",
		})
	}
	if s.homeDir != "" {
		claudeCodeCfg := filepath.Join(s.homeDir, ".claude.json")
		out = append(out,
			clientSpec{
				id:         dommcp.ClientClaudeCode,
				name:       "Claude Code",
				configPath: claudeCodeCfg,
				detectDirs: []string{claudeCodeCfg, filepath.Join(s.homeDir, ".claude")},
				rootKey:    "mcpServers",
			},
			clientSpec{
				id:         dommcp.ClientCursor,
				name:       "Cursor",
				configPath: filepath.Join(s.homeDir, ".cursor", "mcp.json"),
				detectDirs: []string{filepath.Join(s.homeDir, ".cursor")},
				rootKey:    "mcpServers",
			},
			clientSpec{
				id:         dommcp.ClientWindsurf,
				name:       "Windsurf",
				configPath: filepath.Join(s.homeDir, ".codeium", "windsurf", "mcp_config.json"),
				detectDirs: []string{filepath.Join(s.homeDir, ".codeium", "windsurf")},
				rootKey:    "mcpServers",
			},
		)
	}
	if s.configDir != "" {
		vscodeUserDir := filepath.Join(s.configDir, "Code", "User")
		out = append(out, clientSpec{
			id:               dommcp.ClientVSCode,
			name:             "VS Code",
			configPath:       filepath.Join(vscodeUserDir, "mcp.json"),
			detectDirs:       []string{vscodeUserDir},
			rootKey:          "servers",
			includeTypeStdio: true,
		})
	}
	if s.homeDir != "" {
		antigravityDir := filepath.Join(s.homeDir, ".gemini", "antigravity")
		geminiDir := filepath.Join(s.homeDir, ".gemini")
		out = append(out,
			clientSpec{
				id:         dommcp.ClientAntigravity,
				name:       "Antigravity",
				configPath: filepath.Join(antigravityDir, "mcp_config.json"),
				detectDirs: []string{antigravityDir},
				rootKey:    "mcpServers",
			},
			clientSpec{
				id:         dommcp.ClientGeminiCLI,
				name:       "Gemini CLI",
				configPath: filepath.Join(geminiDir, "settings.json"),
				detectDirs: []string{geminiDir},
				rootKey:    "mcpServers",
			},
		)
	}
	return out
}

func (s *Store) findSpec(clientID string) (clientSpec, bool) {
	for _, sp := range s.specs() {
		if sp.id == clientID {
			return sp, true
		}
	}
	return clientSpec{}, false
}

// argsFor devolve os argumentos de linha de comando do servidor MCP. Em modo
// gerenciado (ex.: extensão do VS Code), nunca grava porta efêmera nem banco
// temporário nos arquivos globais do usuário.
func (s *Store) argsFor(readOnly bool) []string {
	args := []string{"mcp"}
	if readOnly {
		args = append(args, "-read-only")
	}
	if s.managed {
		return args
	}
	if s.addr != "" && s.addr != s.defaultAddr {
		args = append(args, "-addr", s.addr)
	}
	if s.dbPath != "" && s.dbPath != s.defaultDBPath {
		args = append(args, "-db", s.dbPath)
	}
	return args
}

// Inspect lê o estado atual de todos os clientes suportados sem modificar arquivos.
func (s *Store) Inspect(_ context.Context) (dommcp.Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.inspectLocked(), nil
}

func (s *Store) inspectLocked() dommcp.Status {
	specs := s.specs()
	clients := make([]dommcp.ClientStatus, 0, len(specs))
	defaultArgs := s.argsFor(false)
	readOnlyArgs := s.argsFor(true)
	for _, sp := range specs {
		clients = append(clients, s.inspectClient(sp, defaultArgs, readOnlyArgs))
	}
	var running []dommcp.RunningInstance
	if s.instancesDir != "" {
		for _, rec := range instances.List(s.instancesDir) {
			running = append(running, dommcp.RunningInstance{
				ID:         rec.ID,
				Kind:       rec.Kind,
				Workspaces: rec.Workspaces,
				Current:    s.currentPID > 0 && rec.PID == s.currentPID,
			})
		}
	}
	return dommcp.Status{
		Available:        len(clients) > 0,
		Managed:          s.managed,
		Command:          s.executable,
		Args:             defaultArgs,
		ReadOnlyArgs:     readOnlyArgs,
		Clients:          clients,
		RunningInstances: running,
	}
}

func (s *Store) inspectClient(sp clientSpec, defaultArgs, readOnlyArgs []string) dommcp.ClientStatus {
	st := dommcp.ClientStatus{
		ID:         sp.id,
		Name:       sp.name,
		ConfigPath: sp.configPath,
		Detected:   anyPathExists(sp.detectDirs) || pathExists(sp.configPath),
	}
	raw, err := os.ReadFile(sp.configPath)
	if err != nil {
		return st
	}
	doc, err := parseJSONObject(raw)
	if err != nil {
		st.ParseError = err.Error()
		return st
	}
	servers, ok := readObject(doc, sp.rootKey)
	if !ok {
		return st
	}
	entry, ok := readObject(servers, serverName)
	if !ok {
		return st
	}
	st.Configured = true
	cmd, _ := entry["command"].(string)
	args := readStrings(entry["args"])
	st.ReadOnly = slices.Contains(args, "-read-only")
	expected := defaultArgs
	if st.ReadOnly {
		expected = readOnlyArgs
	}
	st.Outdated = cmd != s.executable || !slices.Equal(args, expected)
	return st
}

// Install cria ou atualiza apenas a entrada "resqui" no arquivo do cliente,
// preservando todas as demais chaves e servidores existentes.
func (s *Store) Install(_ context.Context, clientID string, readOnly bool) (dommcp.Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	sp, ok := s.findSpec(clientID)
	if !ok {
		return dommcp.Status{}, fmt.Errorf("%w: %s", dommcp.ErrMalformedConfig, clientID)
	}
	doc, perm, err := readConfigForWrite(sp.configPath)
	if err != nil {
		return dommcp.Status{}, err
	}
	servers := map[string]any{}
	if existing, exists := doc[sp.rootKey]; exists && existing != nil {
		m, ok := existing.(map[string]any)
		if !ok {
			return dommcp.Status{}, fmt.Errorf("%w: chave %q não é um objeto", dommcp.ErrMalformedConfig, sp.rootKey) //i18n:keep erro interno embrulhado por application/mcpsetup
		}
		servers = m
	}
	entry := map[string]any{
		"command": s.executable,
		"args":    s.argsFor(readOnly),
	}
	if sp.includeTypeStdio {
		entry["type"] = "stdio"
	}
	servers[serverName] = entry
	doc[sp.rootKey] = servers

	if err := writeJSONAtomic(sp.configPath, doc, perm); err != nil {
		return dommcp.Status{}, err
	}
	return s.inspectLocked(), nil
}

// Uninstall remove apenas a entrada "resqui" do arquivo do cliente. Se o
// arquivo ou a entrada não existir, é idempotente.
func (s *Store) Uninstall(_ context.Context, clientID string) (dommcp.Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	sp, ok := s.findSpec(clientID)
	if !ok {
		return dommcp.Status{}, fmt.Errorf("%w: %s", dommcp.ErrMalformedConfig, clientID)
	}
	raw, err := os.ReadFile(sp.configPath)
	if errors.Is(err, os.ErrNotExist) {
		return s.inspectLocked(), nil
	}
	if err != nil {
		return dommcp.Status{}, err
	}
	doc, err := parseJSONObject(raw)
	if err != nil {
		return dommcp.Status{}, fmt.Errorf("%w: %v", dommcp.ErrMalformedConfig, err)
	}
	existing, exists := doc[sp.rootKey]
	if !exists || existing == nil {
		return s.inspectLocked(), nil
	}
	servers, ok := existing.(map[string]any)
	if !ok {
		return dommcp.Status{}, fmt.Errorf("%w: chave %q não é um objeto", dommcp.ErrMalformedConfig, sp.rootKey) //i18n:keep erro interno embrulhado por application/mcpsetup
	}
	if _, exists := servers[serverName]; !exists {
		return s.inspectLocked(), nil
	}
	delete(servers, serverName)
	doc[sp.rootKey] = servers

	perm := os.FileMode(0o600)
	if info, statErr := os.Stat(sp.configPath); statErr == nil {
		perm = info.Mode().Perm()
	}
	if err := writeJSONAtomic(sp.configPath, doc, perm); err != nil {
		return dommcp.Status{}, err
	}
	return s.inspectLocked(), nil
}

func readConfigForWrite(path string) (map[string]any, os.FileMode, error) {
	perm := os.FileMode(0o600)
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]any{}, perm, nil
	}
	if err != nil {
		return nil, perm, err
	}
	if info, statErr := os.Stat(path); statErr == nil {
		perm = info.Mode().Perm()
	}
	doc, err := parseJSONObject(raw)
	if err != nil {
		return nil, perm, fmt.Errorf("%w: %v", dommcp.ErrMalformedConfig, err)
	}
	return doc, perm, nil
}

func parseJSONObject(raw []byte) (map[string]any, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return map[string]any{}, nil
	}
	var doc map[string]any
	if err := json.Unmarshal(trimmed, &doc); err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, errors.New("o conteúdo raiz deve ser um objeto JSON") //i18n:keep erro interno embrulhado por application/mcpsetup
	}
	return doc, nil
}

func writeJSONAtomic(path string, doc map[string]any, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, ".resqui-mcp-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	ok = true
	return nil
}

func readObject(m map[string]any, key string) (map[string]any, bool) {
	v, ok := m[key]
	if !ok || v == nil {
		return nil, false
	}
	out, ok := v.(map[string]any)
	return out, ok
}

func readStrings(v any) []string {
	slice, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(slice))
	for _, item := range slice {
		s, ok := item.(string)
		if !ok {
			return nil
		}
		out = append(out, s)
	}
	return out
}

func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func anyPathExists(paths []string) bool {
	for _, p := range paths {
		if pathExists(p) {
			return true
		}
	}
	return false
}
