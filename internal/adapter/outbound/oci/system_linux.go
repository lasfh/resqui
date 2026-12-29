package oci

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// configureCLI pede ao kernel que mate o CLI se a thread criadora morrer
// (reforço de limpeza; Pdeathsig atua na thread, não necessariamente no processo).
func configureCLI(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
}

// pidAlive diz se o processo pid existe. Na dúvida (sem permissão para
// sinalizá-lo, um erro estranho), vivo: a varredura erra para o lado de não
// remover.
func pidAlive(pid int) bool {
	return !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
}

// sameOwner diz se o arquivo é do usuário deste processo: no /tmp
// compartilhado do Linux, o diretório de outra pessoa não é desta limpeza.
func sameOwner(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}
