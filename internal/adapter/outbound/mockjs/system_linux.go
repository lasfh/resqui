package mockjs

import (
	"errors"
	"os/exec"
	"syscall"
)

// No Linux não há camada do sistema nesta versão: o isolamento é o da
// linguagem, do processo separado e do ambiente vazio.

const hasSystemSandbox = false

// configureProcess pede ao kernel que mate o trabalhador se o pai morrer.
// É só reforço: o Pdeathsig dispara quando morre a THREAD que criou o filho,
// não o processo, e uma thread do runtime do Go pode acabar antes. O
// mecanismo principal é o fim da entrada padrão.
func configureProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
}

// wrapInSandbox não tem o que fazer aqui.
func wrapInSandbox(*exec.Cmd) (*exec.Cmd, error) {
	return nil, errors.New("sem sandbox do sistema nesta plataforma") //i18n:keep vai só para o log, que é em português
}
