//go:build !darwin

package tray

// onReopen não faz nada fora do macOS: em Windows e Linux uma segunda chamada
// cria mesmo um novo processo, e quem trata o caso é a checagem de instância
// única feita antes de abrir a porta.
func onReopen(func()) {}
