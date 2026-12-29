package mockjs

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
)

// No macOS o trabalhador sobe sob o Seatbelt (sandbox-exec), em melhor
// esforço: se a ferramenta não existir ou o trabalhador não fizer o aperto
// de mão sob o perfil, o supervisor sobe sem ele e avisa no log. O código do
// mock só entra depois do aperto de mão, então não tem como provocar essa
// degradação.

// sandboxExec é a ferramenta da Apple. Obsoleta, mas presente em todo macOS;
// se um dia sumir, o trabalhador sobe sem o perfil, como no Linux. Variável
// só para os testes simularem a falta dela.
var sandboxExec = "/usr/bin/sandbox-exec"

// seatbeltProfile nega tudo por padrão e libera apenas o próprio binário
// (via parâmetro BIN, evitando injeção por caracteres do caminho) e os
// arquivos/symlinks do fuso horário (sem eles time.Local vira UTC no macOS e
// TZ não resolve). Arquivo, rede e outros processos ficam negados.
const seatbeltProfile = `(version 1)
(deny default)
(allow process-exec (literal (param "BIN")))
(allow file-read*
  (literal "/") (literal (param "BIN"))
  (literal "/etc") (literal "/var") (literal "/private")
  (literal "/private/etc") (literal "/private/var") (literal "/private/var/db")
  (literal "/private/etc/localtime") (subpath "/private/var/db/timezone"))
(allow sysctl-read)
`

// hasSystemSandbox diz se esta plataforma tem a camada do sistema.
const hasSystemSandbox = true

// configureProcess não tem nada a acrescentar no macOS: o fim do
// trabalhador órfão é o fim da entrada padrão.
func configureProcess(*exec.Cmd) {}

// wrapInSandbox devolve o comando que roda cmd sob o perfil do
// Seatbelt. O binário é o caminho real (sem links simbólicos), passado por
// -D, e é ele mesmo que o sandbox-exec executa.
func wrapInSandbox(cmd *exec.Cmd) (*exec.Cmd, error) {
	if _, err := os.Stat(sandboxExec); err != nil {
		return nil, err
	}
	exe, err := filepath.Abs(cmd.Path)
	if err != nil {
		return nil, err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return nil, err
	}
	if len(cmd.Args) == 0 {
		return nil, errors.New("comando sem argumentos") //i18n:keep vai só para o log, que é em português
	}
	args := append([]string{"-p", seatbeltProfile, "-D", "BIN=" + exe, exe}, cmd.Args[1:]...)
	return exec.Command(sandboxExec, args...), nil
}
