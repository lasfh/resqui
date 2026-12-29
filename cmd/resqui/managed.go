package main

import (
	"encoding/json"
	"io"
	"maps"
	"net"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/infrastructure/config"
)

// tokenEnvVar entrega o token via ambiente porque argumentos de CLI ficam
// visíveis para outros usuários da máquina (ps).
const tokenEnvVar = config.TokenEnvVar

// readyEvent define o protocolo de prontidão com a extensão; renomear campos quebra clientes.
type readyEvent struct {
	Event   string `json:"event"`
	URL     string `json:"url"`
	Version string `json:"version"`
}

// writeReady emite uma linha JSON com a URL real de escuta (inclusive com :0).
// IPs literais são mantidos para evitar resolução para ::1 em escutas só IPv4;
// endereços curinga (vazio, 0.0.0.0, ::) saem como localhost.
func writeReady(w io.Writer, addr net.Addr) error {
	line, err := json.Marshal(readyEvent{Event: "ready", URL: "http://" + friendlyAddr(addr.String()), Version: version})
	if err != nil {
		return i18n.Errorf("avisar que o servidor está pronto: %w", err)
	}
	if _, err := w.Write(append(line, '\n')); err != nil {
		return i18n.Errorf("avisar que o servidor está pronto: %w", err)
	}
	return nil
}

// watchStdin descarta r até EOF e chama shutdown. Quando o processo pai morre
// (mesmo via kill -9), o sistema fecha o pipe e o Resqui encerra sem ficar órfão.
func watchStdin(r io.Reader, shutdown func()) {
	_, _ = io.Copy(io.Discard, r)
	shutdown()
}

// ignoreBrokenPipe evita SIGPIPE ao escrever logs em stdout/stderr já sem leitor
// após a morte do pai, permitindo que o desligamento gracioso termine.
func ignoreBrokenPipe() {
	signal.Ignore(syscall.SIGPIPE)
}

// allowedEmbeds lista os valores aceitos em -embed e os esquemas autorizados em
// frame-ancestors. Lista fechada porque a página carrega o token da API.
// Medido no VS Code 1.150: os dois esquemas são necessários para o webview.
var allowedEmbeds = map[string][]string{
	"vscode": {"vscode-webview:", "vscode-file:"},
}

// frameAncestorsFor valida -embed; vazio impede qualquer incorporação em iframe.
func frameAncestorsFor(value string) ([]string, error) {
	if value == "" {
		return nil, nil
	}
	if sources, ok := allowedEmbeds[value]; ok {
		return slices.Clone(sources), nil
	}
	accepted := slices.Sorted(maps.Keys(allowedEmbeds))
	return nil, i18n.Errorf("valor inválido para -embed: %q (aceitos: %s)", value, strings.Join(accepted, ", "))
}

// envToken lê RESQUI_TOKEN removendo espaços acidentais.
func envToken() string {
	return strings.TrimSpace(os.Getenv(tokenEnvVar))
}
