//go:build unix && !linux

package oci

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// configureCLI é no-op em outros Unix: o EOF no stdin encerra o CLI órfão.
func configureCLI(*exec.Cmd) {}

// pidAlive diz se o processo pid existe. Na dúvida (sem permissão para
// sinalizá-lo, um erro estranho), vivo: a varredura erra para o lado de não
// remover.
func pidAlive(pid int) bool {
	return !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
}

// sameOwner diz se o arquivo é do usuário deste processo: no /tmp
// compartilhado do Unix, o diretório de outra pessoa não é desta limpeza.
func sameOwner(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}
