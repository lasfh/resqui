//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

var (
	kernel32               = syscall.NewLazyDLL("kernel32.dll")
	procGetConsoleProcList = kernel32.NewProc("GetConsoleProcessList")
	procFreeConsole        = kernel32.NewProc("FreeConsole")
)

// hideExclusiveConsole desanexa o console apenas quando este processo é o
// único dono dele (iniciado pelo Explorer ou atalho do Menu Iniciar). Quando
// rodado a partir de um terminal existente (PowerShell/cmd.exe), preserva a
// saída para não esconder --help nem logs.
func hideExclusiveConsole() {
	var pids [2]uint32
	n, _, _ := procGetConsoleProcList.Call(uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids)))
	if n == 1 {
		_, _, _ = procFreeConsole.Call()
	}
}
