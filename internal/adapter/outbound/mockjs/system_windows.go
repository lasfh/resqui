package mockjs

import (
	"errors"
	"os/exec"
	"syscall"
)

// No Windows não há camada do sistema nesta versão.

const hasSystemSandbox = false

// createNoWindow é CREATE_NO_WINDOW do CreateProcess (ausente em syscall);
// evita piscar janela de console quando o Resqui roda sem console.
const createNoWindow = 0x08000000

// configureProcess esconde a janela de console do trabalhador.
func configureProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}

// wrapInSandbox não tem o que fazer aqui.
func wrapInSandbox(*exec.Cmd) (*exec.Cmd, error) {
	return nil, errors.New("sem sandbox do sistema nesta plataforma") //i18n:keep vai só para o log, que é em português
}
