// Package mcpsetup define os contratos e identificadores dos aplicativos de IA
// suportados para configuração automática do servidor MCP do Resqui.
package mcpsetup

import "errors"

// IDs fechados dos clientes de IA suportados. O cliente HTTP envia apenas um
// destes identificadores — nunca um caminho de arquivo arbitrário.
const (
	ClientClaudeDesktop = "claude-desktop"
	ClientClaudeCode    = "claude-code"
	ClientCursor        = "cursor"
	ClientWindsurf      = "windsurf"
	ClientVSCode        = "vscode"
	ClientAntigravity   = "antigravity"
	ClientGeminiCLI     = "gemini-cli"
)

// ErrMalformedConfig indica que o arquivo JSON de configuração já existe, mas
// não pôde ser interpretado com segurança (ex.: sintaxe inválida ou JSONC).
var ErrMalformedConfig = errors.New("arquivo de configuração MCP inválido") //i18n:keep erro sentinela; a camada de aplicação traduz ao devolver ao cliente

// IsValidClientID informa se id pertence à lista fechada de aplicativos suportados.
func IsValidClientID(id string) bool {
	switch id {
	case ClientClaudeDesktop,
		ClientClaudeCode,
		ClientCursor,
		ClientWindsurf,
		ClientVSCode,
		ClientAntigravity,
		ClientGeminiCLI:
		return true
	default:
		return false
	}
}

// InstallRequest define as opções aceitas ao gravar o servidor MCP em um cliente.
type InstallRequest struct {
	ReadOnly bool `json:"readOnly"`
}

// ClientStatus descreve a detecção e o estado atual da entrada "resqui" em um
// aplicativo de IA do computador.
type ClientStatus struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	ConfigPath string `json:"configPath"`
	Detected   bool   `json:"detected"`
	Configured bool   `json:"configured"`
	ReadOnly   bool   `json:"readOnly"`
	Outdated   bool   `json:"outdated"`
	ParseError string `json:"parseError,omitempty"`
}

// RunningInstance resume uma instância ativa do Resqui descoberta localmente,
// sem expor token nem endereço interno.
type RunningInstance struct {
	ID         string   `json:"id"`
	Kind       string   `json:"kind"`
	Workspaces []string `json:"workspaces,omitempty"`
	Current    bool     `json:"current,omitempty"`
}

// Status resume o comando MCP do Resqui e o estado de todos os clientes suportados.
type Status struct {
	Available        bool              `json:"available"`
	Managed          bool              `json:"managed"`
	Command          string            `json:"command"`
	Args             []string          `json:"args"`
	ReadOnlyArgs     []string          `json:"readOnlyArgs"`
	Clients          []ClientStatus    `json:"clients"`
	RunningInstances []RunningInstance `json:"runningInstances,omitempty"`
}
