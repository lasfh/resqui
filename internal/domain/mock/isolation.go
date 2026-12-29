package mock

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Onde o código dos mocks roda (MockState.Sandbox, MockTryResult.Sandbox).
const (
	// MockSandboxSeatbelt: o trabalhador roda num processo à parte, sob o
	// sandbox do macOS, que já funcionou nesta execução do Resqui.
	MockSandboxSeatbelt = "seatbelt"
	// MockSandboxUnavailable: macOS em que o sandbox do sistema falhou; os
	// trabalhadores rodam só com o isolamento do processo.
	MockSandboxUnavailable = "unavailable"
	// MockSandboxProcess: processo à parte sem camada própria do sistema
	// (Linux, Windows, outros): só o isolamento do processo.
	MockSandboxProcess = "process"
)

// Motores de contêiner (MockIsolationStatus.Engine).
const (
	MockEngineDocker = "docker"
	MockEnginePodman = "podman"
)

// Motivos estruturados de indisponibilidade/falha do motor de contêiner
// (MockIsolationStatus.Reason); a interface monta o texto localizado.
const (
	MockIsolationReasonNoEngine    = "no-engine"
	MockIsolationReasonEngineDown  = "engine-down"
	MockIsolationReasonPermission  = "permission"
	MockIsolationReasonRemote      = "remote"
	MockIsolationReasonOS          = "os"
	MockIsolationReasonEngineSlow  = "engine-slow"
	MockIsolationReasonEngineError = "engine-error"
)

// MaxMockIsolationDetailRunes limita MockIsolationStatus.Detail.
const MaxMockIsolationDetailRunes = 200

// MockIsolationStatus descreve o estado do motor de contêiner dos serviços.
type MockIsolationStatus struct {
	Sandbox  string   `json:"sandbox"`
	Engine   string   `json:"engine,omitempty"`
	Reason   string   `json:"reason,omitempty"`
	Detail   string   `json:"detail,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
	CLI      string   `json:"cli,omitempty"`
	Decided  bool     `json:"decided"`
}

// MockIsolationDetail sanitiza o dado cru de motivo (stderr do CLI pode conter
// sequências ANSI/controle): mantém só a primeira linha, UTF-8 válido e o teto.
func MockIsolationDetail(s string) string {
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = s[:i]
	}
	s = strings.ToValidUTF8(s, "")
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > MaxMockIsolationDetailRunes {
		s = string([]rune(s)[:MaxMockIsolationDetailRunes])
	}
	return s
}
