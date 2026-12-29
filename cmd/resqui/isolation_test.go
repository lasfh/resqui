package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// testConfigEnvVar impede que processos filhos refaçam o isolamento já aplicado.
const testConfigEnvVar = "RESQUI_TESTE_CONFIG"

// realHome preserva o HOME original para que testes com Docker encontrem DOCKER_CONFIG.
var realHome = os.Getenv("HOME")

// isolateConfig redireciona a configuração do usuário para um diretório temporário.
func isolateConfig() (func(), error) {
	if os.Getenv(testConfigEnvVar) != "" {
		return func() {}, nil
	}
	dir, err := os.MkdirTemp("", "resqui-teste-config-")
	if err != nil {
		return nil, err
	}
	for _, kv := range configEnv(dir) {
		name, value, _ := strings.Cut(kv, "=")
		os.Setenv(name, value)
	}
	return func() { os.RemoveAll(dir) }, nil
}

func configEnv(dir string) []string {
	return []string{
		"HOME=" + dir,
		"XDG_CONFIG_HOME=" + filepath.Join(dir, ".config"),
		"APPDATA=" + filepath.Join(dir, "AppData", "Roaming"),
		"RESQUI_DISABLE_KEYRING=1",
		"RESQUI_DISABLE_UPDATE_CHECK=1",
		testConfigEnvVar + "=" + dir,
	}
}

func isolatedConfig(t *testing.T) (env []string, resquiDir string) {
	t.Helper()
	dir := t.TempDir()
	env = configEnv(dir)
	for _, kv := range env {
		name, value, _ := strings.Cut(kv, "=")
		t.Setenv(name, value)
	}
	resquiDir = defaultDataDir()
	return env, resquiDir
}

func TestTestConfigIsIsolated(t *testing.T) {
	dir := os.Getenv(testConfigEnvVar)
	if dir == "" {
		t.Fatal("o TestMain não isolou a configuração")
	}
	defaultDir := defaultDataDir()
	if defaultDir == "" || !strings.HasPrefix(defaultDir, dir) {
		t.Fatalf("defaultDataDir = %q, fora de %q", defaultDir, dir)
	}
	if realHome != "" && strings.HasPrefix(defaultDir, realHome+string(filepath.Separator)) && !strings.HasPrefix(dir, realHome) {
		t.Fatalf("defaultDataDir no HOME de verdade: %q", defaultDir)
	}
}

func TestWorkerOptions(t *testing.T) {
	for _, args := range [][]string{nil, {"-addr", ":0"}} {
		if o := workerOptions(args); o.Version != version {
			t.Errorf("workerOptions(%q) = %+v, quer Version=%q", args, o, version)
		}
	}
}

// skipOrFail retorna t.Fatalf com RESQUI_TESTE_EXIGIR_CONTEINER=1, ou t.Skipf.
func skipOrFail(t *testing.T) func(format string, args ...any) {
	if os.Getenv("RESQUI_TESTE_EXIGIR_CONTEINER") == "1" {
		return t.Fatalf
	}
	return t.Skipf
}
