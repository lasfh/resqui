package mockjs

import (
	"os/exec"
	"time"

	"github.com/lasfh/resqui/internal/domain/mock"
)

// processLauncher sobe o trabalhador como subprocesso local do próprio
// executável do Resqui (ou Config.Command nos testes), com ambiente vazio,
// identidade do executável conferida antes de cada subida e Seatbelt no macOS.
type processLauncher struct {
	s *Supervisor
}

var _ launcher = (*processLauncher)(nil)

// sandbox é o MockSandbox* do processo: "process" sem a camada do sistema
// (Linux, Windows, outros, ou desligada nos testes); no macOS, pelo estado
// do Seatbelt.
func (l *processLauncher) sandbox() string {
	if !hasSystemSandbox || l.s.cfg.WithoutSystemSandbox {
		return mock.MockSandboxProcess
	}
	switch l.s.isolation.Load() {
	case isolationActive:
		return mock.MockSandboxSeatbelt
	case isolationUnavailable:
		return mock.MockSandboxUnavailable
	}
	return ""
}

// withSystemLayer diz se a próxima subida vai sob a camada do sistema.
func (l *processLauncher) withSystemLayer() bool {
	return hasSystemSandbox && !l.s.cfg.WithoutSystemSandbox && l.s.isolation.Load() != isolationUnavailable
}

// comando monta o trabalhador sob o Seatbelt quando disponível, com ambiente vazio.
func (l *processLauncher) workerCommand() (*exec.Cmd, error) {
	base, err := l.s.workerCommand()
	if err != nil {
		return nil, err
	}
	if !l.withSystemLayer() {
		prepareCommand(base)
		return base, nil
	}
	wrapped, err := wrapInSandbox(base)
	if err != nil {
		return nil, err
	}
	prepareCommand(wrapped)
	return wrapped, nil
}

func (l *processLauncher) handshakeTimeout() time.Duration {
	return handshakeTimeout
}

func (l *processLauncher) checkHello(_ *workerMessage) error { return nil }

func (l *processLauncher) forceKill(_ string) {}

func (l *processLauncher) reason(code int, timedOut bool, _ []byte) deathReason {
	switch {
	case timedOut:
		return deathTimeout
	case code == exitCodeMemory:
		return deathMemory
	}
	return deathCrash
}
