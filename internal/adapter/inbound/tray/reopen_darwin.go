//go:build darwin

package tray

/*
// O tratador é C puro sobre CoreServices, e não Objective-C: assim o pacote não
// arrasta a runtime do objc, que o systray já linka por conta própria.
#cgo LDFLAGS: -framework CoreServices
#include "reopen_darwin.h"
*/
import "C"

import "sync"

var (
	reopenMu     sync.Mutex
	onReopenFunc func()
)

//export resquiOnReopen
func resquiOnReopen() {
	reopenMu.Lock()
	f := onReopenFunc
	reopenMu.Unlock()
	if f != nil {
		// Em goroutine para não segurar a thread que processa o Apple Event.
		go f()
	}
}

// onReopen registra o que fazer quando o app já em execução é acionado de novo.
//
// Empacotado como .app, o resqui nunca recebe uma segunda chamada de processo:
// o macOS reativa a instância existente em vez de lançar outra. Sem tratar esse
// evento, clicar no ícone de um app que só vive na barra de menu não faria
// nada — nem abriria a interface, nem daria sinal de vida.
func onReopen(f func()) {
	reopenMu.Lock()
	onReopenFunc = f
	reopenMu.Unlock()
	C.registerReopen()
}
