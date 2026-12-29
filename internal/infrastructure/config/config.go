// Package config concentra a resolução de configuração em tempo de execução
// do servidor Resqui: endereços padrão, preparação do diretório de dados,
// ciclo de vida do token de acesso à API e montagem da URL da interface.
package config

import (
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// DefaultAddr é o endereço de loopback em que o servidor Resqui escuta por padrão.
const DefaultAddr = "127.0.0.1:7378"

// TokenEnvVar é a variável de ambiente que fornece um token efêmero de acesso à API.
const TokenEnvVar = "RESQUI_TOKEN"

// DefaultDataDir devolve o diretório de configuração do Resqui dentro do
// diretório de configuração do usuário no sistema operacional, ou vazio se indisponível.
func DefaultDataDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "resqui")
}

// DefaultDBPath devolve o caminho padrão do banco SQLite.
func DefaultDBPath() string {
	if dir := DefaultDataDir(); dir != "" {
		return filepath.Join(dir, "resqui.db")
	}
	return "resqui.db"
}

// PrepareDataDir garante que o diretório pai de dbPath exista. Quando ele
// coincide com defaultDir, as permissões são fechadas para 0700 porque a pasta
// guarda o banco, o token da API e os arquivos enviados.
func PrepareDataDir(dbPath, defaultDir string) error {
	dir := filepath.Dir(dbPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return i18n.Errorf("criar diretório de dados: %w", err)
	}
	if defaultDir != "" && dir == defaultDir {
		if err := os.Chmod(dir, 0o700); err != nil {
			return i18n.Errorf("fechar o diretório de dados: %w", err)
		}
	}
	return nil
}

// ResolveToken define o token de acesso à API pela ordem de precedência:
// flag de desativação > flag explícita > variável de ambiente > arquivo persistido.
// Ao gerar um novo token, chama generate e grava o resultado ao lado de dbPath com modo 0600.
func ResolveToken(flagVal, envVal string, disabled bool, dbPath string, generate func() string) (string, error) {
	if disabled {
		return "", nil
	}
	if flagVal != "" {
		return flagVal, nil
	}
	if envVal != "" {
		return envVal, nil
	}

	tokenPath := filepath.Join(filepath.Dir(dbPath), "token")
	if b, err := os.ReadFile(tokenPath); err == nil {
		if t := strings.TrimSpace(string(b)); t != "" {
			return t, nil
		}
	}

	token := generate()
	// 0600 porque o token concede acesso total à API.
	if err := os.WriteFile(tokenPath, []byte(token+"\n"), 0o600); err != nil {
		return "", i18n.Errorf("guardar o token de acesso: %w", err)
	}
	return token, nil
}

// TokenSource descreve de onde veio o token de acesso ativo sem expor seu valor.
func TokenSource(flagVal, envVal, dbPath string) string {
	if flagVal != "" {
		return "flag -token"
	}
	if envVal != "" {
		return "variável " + TokenEnvVar
	}
	return filepath.Join(filepath.Dir(dbPath), "token")
}

// FriendlyAddr normaliza hosts curinga de escuta ("", "::", "0.0.0.0") para
// "localhost", permitindo abrir o endereço no navegador ou discá-lo localmente.
func FriendlyAddr(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	if host == "" || host == "::" || host == "0.0.0.0" {
		host = "localhost"
	}
	return net.JoinHostPort(host, port)
}

// BrowserAddr normaliza hosts curinga e de loopback ("", "::", "0.0.0.0",
// "127.0.0.1", "::1") para "localhost" nas URLs exibidas e abertas no navegador.
// FriendlyAddr continua preservando IPs literais para o protocolo -managed
// e para discagens internas.
func BrowserAddr(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	if host == "" || host == "::" || host == "0.0.0.0" || host == "127.0.0.1" || host == "::1" {
		host = "localhost"
	}
	return net.JoinHostPort(host, port)
}

// InterfaceURL monta a URL limpa de acesso à interface no navegador, sem
// incluir nenhum token na query string.
func InterfaceURL(addr string) string {
	return "http://" + BrowserAddr(addr)
}

// LoginURL monta a URL de callback com o código descartável de uso único que
// autentica o navegador em um cookie HttpOnly e redireciona para "/".
func LoginURL(addr, code string) string {
	base := InterfaceURL(addr)
	if code == "" {
		return base
	}
	return base + "/auth/callback?code=" + url.QueryEscape(code)
}
