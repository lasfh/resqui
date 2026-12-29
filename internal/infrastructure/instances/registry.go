// Package instances mantém um registro local das instâncias vivas do Resqui
// (app desktop e janelas do VS Code) para que o servidor MCP descubra
// automaticamente em qual workspace conectar sem gravar portas ou tokens nos
// arquivos de configuração dos aplicativos de IA.
package instances

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// KindDesktop identifica a instância principal (desktop/CLI).
	KindDesktop = "desktop"
	// KindVSCode identifica uma instância gerenciada pela extensão do VS Code.
	KindVSCode = "vscode"
	// DirEnvVar permite sobrescrever o diretório de instâncias (ex.: testes).
	DirEnvVar = "RESQUI_INSTANCES_DIR"
)

// Record descreve uma instância ativa do Resqui. O arquivo em disco é gravado
// com permissão 0600 dentro de um diretório 0700 porque contém o token da API.
type Record struct {
	ID         string   `json:"id"`
	PID        int      `json:"pid"`
	Addr       string   `json:"addr"`
	Token      string   `json:"token,omitempty"`
	Kind       string   `json:"kind"`
	Workspaces []string `json:"workspaces,omitempty"`
	StartedAt  string   `json:"startedAt"`
}

// Dir devolve o diretório onde os registros de instâncias vivas são mantidos.
func Dir(dataDir string) string {
	if env := strings.TrimSpace(os.Getenv(DirEnvVar)); env != "" {
		return env
	}
	if dataDir == "" {
		return ""
	}
	return filepath.Join(dataDir, "instancias")
}

// Register grava o registro desta instância de forma atômica (temp + 0600 +
// rename) e devolve uma função idempotente para removê-lo no encerramento.
func Register(dir string, rec Record) (func(), error) {
	if dir == "" {
		return func() {}, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return func() {}, err
	}
	_ = os.Chmod(dir, 0o700)

	if rec.PID <= 0 {
		rec.PID = os.Getpid()
	}
	rec.ID = fmt.Sprintf("pid-%d", rec.PID)
	if rec.Kind == "" {
		rec.Kind = KindDesktop
	}
	if rec.StartedAt == "" {
		rec.StartedAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	rec.Workspaces = normalizePaths(rec.Workspaces)

	data, err := json.Marshal(rec)
	if err != nil {
		return func() {}, err
	}
	data = append(data, '\n')

	target := filepath.Join(dir, rec.ID+".json")
	tmp, err := os.CreateTemp(dir, ".resqui-inst-*.tmp")
	if err != nil {
		return func() {}, err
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
		return func() {}, err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return func() {}, err
	}
	if err := tmp.Close(); err != nil {
		return func() {}, err
	}
	if err := os.Rename(tmpName, target); err != nil {
		return func() {}, err
	}
	ok = true

	var once sync.Once
	return func() {
		once.Do(func() {
			_ = os.Remove(target)
		})
	}, nil
}

// List lê as instâncias vivas do diretório, remove registros de PIDs mortos e
// ordena da mais recente para a mais antiga (desempate por PID decrescente).
func List(dir string) []Record {
	if dir == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []Record
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, "pid-") || !strings.HasSuffix(name, ".json") {
			continue
		}
		full := filepath.Join(dir, name)
		raw, err := os.ReadFile(full)
		if err != nil {
			continue
		}
		var rec Record
		if err := json.Unmarshal(raw, &rec); err != nil || rec.PID <= 0 || rec.Addr == "" {
			_ = os.Remove(full)
			continue
		}
		if !pidAlive(rec.PID) {
			_ = os.Remove(full)
			continue
		}
		if rec.ID == "" {
			rec.ID = fmt.Sprintf("pid-%d", rec.PID)
		}
		rec.Workspaces = normalizePaths(rec.Workspaces)
		out = append(out, rec)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].StartedAt != out[j].StartedAt {
			return out[i].StartedAt > out[j].StartedAt
		}
		return out[i].PID > out[j].PID
	})
	return out
}

// MatchWorkspace devolve a instância cujo workspace é igual ou ancestral de
// targetDir, preferindo o caminho mais específico (mais longo). Não casa
// prefixos parciais de nome de pasta (ex.: /app não casa com /app2).
func MatchWorkspace(records []Record, targetDir string) (Record, bool) {
	target := normalizePath(targetDir)
	if target == "" {
		return Record{}, false
	}
	var best Record
	bestLen := -1
	for _, rec := range records {
		for _, ws := range rec.Workspaces {
			wsNorm := normalizePath(ws)
			if wsNorm == "" {
				continue
			}
			rel, err := filepath.Rel(wsNorm, target)
			if err != nil {
				continue
			}
			if rel == "." || (!strings.HasPrefix(rel, ".."+string(filepath.Separator)) && rel != "..") {
				if len(wsNorm) > bestLen {
					best = rec
					bestLen = len(wsNorm)
				}
			}
		}
	}
	return best, bestLen >= 0
}

// FindByID busca uma instância viva pelo identificador.
func FindByID(records []Record, id string) (Record, bool) {
	for _, rec := range records {
		if rec.ID == id {
			return rec, true
		}
	}
	return Record{}, false
}

// DefaultDesktop devolve a instância desktop mais recente, se houver.
func DefaultDesktop(records []Record) (Record, bool) {
	for _, rec := range records {
		if rec.Kind == KindDesktop {
			return rec, true
		}
	}
	return Record{}, false
}

func normalizePaths(paths []string) []string {
	if len(paths) == 0 {
		return nil
	}
	var out []string
	for _, p := range paths {
		n := normalizePath(p)
		if n == "" || slices.Contains(out, n) {
			continue
		}
		out = append(out, n)
	}
	return out
}

func normalizePath(p string) string {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return ""
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		abs = filepath.Clean(trimmed)
	}
	if realPath, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(realPath)
	}
	// Quando o caminho alvo ainda não existe (ex.: subdiretório passado por um
	// cliente), resolve o ancestral existente para que symlinks como /var ->
	// /private/var no macOS continuem casando com o workspace registrado.
	var rest []string
	current := filepath.Clean(abs)
	for {
		parent := filepath.Dir(current)
		if parent == current {
			return filepath.Clean(abs)
		}
		rest = append([]string{filepath.Base(current)}, rest...)
		current = parent
		if realPath, err := filepath.EvalSymlinks(current); err == nil {
			parts := append([]string{realPath}, rest...)
			return filepath.Clean(filepath.Join(parts...))
		}
	}
}
