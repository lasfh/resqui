package oci

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// CreatePrivateDir limpa os diretórios temporários de sessões mortas
// com o mesmo prefixo e cria um diretório novo (0700) levando o PID atual no
// nome ("<prefixo><pid>-<acaso>"). Assim, após um kill -9 ou queda de energia,
// a próxima sessão remove o rastro (ex.: --env-file ou config.json) com segurança.
func CreatePrivateDir(prefix string) (string, error) {
	CleanDeadDirs(os.TempDir(), prefix, os.Getpid())
	return os.MkdirTemp("", prefix+strconv.Itoa(os.Getpid())+"-")
}

// CleanDeadDirs apaga, em dir, os diretórios privados de sessões
// cujo processo dono (o pid no nome "<prefixo><pid>-<acaso>") não existe mais.
// Na dúvida, mantém: formato antigo sem pid, o próprio currentPID, processo vivo
// ou inacessível (pidAlive erra para o lado de vivo), symlink/não-diretório ou
// dono diferente. Devolve quantos diretórios foram removidos.
func CleanDeadDirs(dir, prefix string, currentPID int) int {
	if prefix == "" {
		return 0
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, entry := range entries {
		rest, ok := strings.CutPrefix(entry.Name(), prefix)
		if !ok {
			continue
		}
		pidText, _, ok := strings.Cut(rest, "-")
		if !ok {
			continue
		}
		pid, err := strconv.Atoi(pidText)
		if err != nil || pid <= 0 || pid == currentPID || pidAlive(pid) {
			continue
		}
		fullPath := filepath.Join(dir, entry.Name())
		// Lstat impede seguir symlinks para fora do diretório temporário.
		info, err := os.Lstat(fullPath)
		if err != nil || !info.IsDir() || !sameOwner(info) {
			continue
		}
		if os.RemoveAll(fullPath) == nil {
			n++
		}
	}
	return n
}
