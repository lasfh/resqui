package oci

import (
	"os"
	"os/exec"
	"syscall"
)

// createNoWindow é o CREATE_NO_WINDOW do CreateProcess (ausente em syscall):
// evita piscar uma janela de console a cada chamada ao docker.exe sem terminal.
const createNoWindow = 0x08000000

// processQueryLimitedInformation é o PROCESS_QUERY_LIMITED_INFORMATION, o
// menor direito que basta para GetExitCodeProcess (o pacote syscall só traz
// o PROCESS_QUERY_INFORMATION, que pede mais).
const processQueryLimitedInformation = 0x1000

// stillActive é o STILL_ACTIVE de GetExitCodeProcess: o processo não saiu.
const stillActive = 259

// errorInvalidParameter é o que OpenProcess devolve para um pid que não
// existe.
const errorInvalidParameter = syscall.Errno(87)

func configureCLI(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}

// sameOwner: o diretório temporário do Windows já é do usuário
// (%LOCALAPPDATA%\Temp), e não há uid a comparar.
func sameOwner(os.FileInfo) bool { return true }

// pidAlive diz se o processo pid existe: OpenProcess e GetExitCodeProcess. Um
// processo que saiu mas ainda tem quem segure o handle abre, e o código de
// saída diz que não está ativo. Na dúvida (acesso negado), vivo: a varredura
// erra para o lado de não remover.
func pidAlive(pid int) bool {
	h, err := syscall.OpenProcess(processQueryLimitedInformation, false, uint32(pid))
	if err != nil {
		return err != errorInvalidParameter
	}
	defer syscall.CloseHandle(h)
	var code uint32
	if err := syscall.GetExitCodeProcess(h, &code); err != nil {
		return true
	}
	return code == stillActive
}
