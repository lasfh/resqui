package mockjs

import (
	"os"
	"os/exec"
	"path/filepath"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// A trava do binário trocado evita que um executável novo posto no mesmo
// caminho com o Resqui no ar passe no aperto de mão (builds sem VERSION
// explícito compartilham a mesma versão) e rode prelúdio/limites diferentes
// dos do pai.

// errExecutableReplaced indica que o binário mudou desde a criação do supervisor.
var errExecutableReplaced = i18n.New("o executável do Resqui foi trocado depois que ele abriu")

// processExecutable é os.Executable; variável para os testes simularem link simbólico.
var processExecutable = os.Executable

// executavel guarda o caminho real (sem symlinks) e a identidade do binário
// quando o supervisor nasceu. Resolver symlinks de novo a cada subida poderia
// iniciar um binário atualizado sob o pai antigo sem detectar a troca.
type executable struct {
	path string
	info os.FileInfo
	err  error
}

// identifyExecutable lê a identidade do binário que comando sobe: o de
// Config.Command (o binário de teste, nos testes), ou o próprio executável
// do Resqui, sem links simbólicos — o caminho real, que é o que o perfil do
// Seatbelt libera para exec e leitura.
func identifyExecutable(cmdFn func() *exec.Cmd) executable {
	var path string
	if cmdFn != nil {
		path = cmdFn().Path
	} else {
		exe, err := processExecutable()
		if err == nil {
			exe, err = filepath.EvalSymlinks(exe)
		}
		if err != nil {
			return executable{err: i18n.Errorf("achar o executável do Resqui: %w", err)}
		}
		path = exe
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	info, err := os.Stat(path)
	if err != nil {
		return executable{path: path, err: i18n.Errorf("achar o executável do Resqui: %w", err)}
	}
	return executable{path: path, info: info}
}

// conferir diz se o executável ainda é o mesmo de quando o supervisor
// nasceu: o mesmo arquivo (os.SameFile: um rename põe outro no lugar), com
// o mesmo tamanho e a mesma data (uma cópia por cima mantém o arquivo e
// muda o conteúdo).
func (e executable) verify() error {
	if e.err != nil {
		return e.err
	}
	now, err := os.Stat(e.path)
	if err != nil || !os.SameFile(e.info, now) || now.Size() != e.info.Size() || !now.ModTime().Equal(e.info.ModTime()) {
		return errExecutableReplaced
	}
	return nil
}
