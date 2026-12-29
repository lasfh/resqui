//go:build !darwin && !linux && !windows

package mockjs

import (
	"errors"
	"os/exec"
)

// Nas outras plataformas o trabalhador sobe sem camada do sistema e sem
// atributo de processo: o fim da entrada padrão é o que o encerra.

const hasSystemSandbox = false

func configureProcess(*exec.Cmd) {}

func wrapInSandbox(*exec.Cmd) (*exec.Cmd, error) {
	return nil, errors.New("sem sandbox do sistema nesta plataforma") //i18n:keep vai só para o log, que é em português
}
