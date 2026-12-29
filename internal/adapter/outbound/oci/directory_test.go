package oci

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestCleanDeadDirs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("o teste usa TMPDIR e symlinks do Unix")
	}
	t.Parallel()
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	if err := cmd.Run(); err != nil {
		t.Fatalf("executar processo auxiliar: %v", err)
	}
	dead := cmd.Process.Pid
	alive := os.Getpid()
	const prefix = "resqui-oci-teste-"

	mkdir := func(name string) string {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
		return p
	}

	deadDir := mkdir(prefix + strconv.Itoa(dead) + "-abc")
	aliveDir := mkdir(prefix + strconv.Itoa(alive) + "-def")
	legacy := mkdir(prefix + "123456")
	otherPrefix := mkdir("outro-" + strconv.Itoa(dead) + "-xyz")
	target := mkdir("alvo-real")
	link := filepath.Join(dir, prefix+strconv.Itoa(dead)+"-link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	if n := CleanDeadDirs(dir, "", alive); n != 0 {
		t.Fatalf("prefixo vazio removeu %d", n)
	}
	if n := CleanDeadDirs(dir, prefix, alive); n != 1 {
		t.Fatalf("removeu %d, esperava 1", n)
	}
	if _, err := os.Stat(deadDir); !os.IsNotExist(err) {
		t.Errorf("diretório do processo morto deveria ter sido removido: %v", err)
	}
	for _, kept := range []string{aliveDir, legacy, otherPrefix, target, link} {
		if _, err := os.Lstat(kept); err != nil {
			t.Errorf("%s não deveria ter sido removido: %v", filepath.Base(kept), err)
		}
	}
}

func TestCreatePrivateDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("o teste depende de TMPDIR do Unix")
	}
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	const prefix = "resqui-privado-"

	dir, err := CreatePrivateDir(prefix)
	if err != nil {
		t.Fatalf("CreatePrivateDir: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	if filepath.Dir(dir) != tmp {
		t.Errorf("dir = %q, esperava em %q", dir, tmp)
	}
	wantPrefix := prefix + strconv.Itoa(os.Getpid()) + "-"
	if !strings.HasPrefix(filepath.Base(dir), wantPrefix) {
		t.Errorf("base = %q, esperava prefixo %q", filepath.Base(dir), wantPrefix)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Errorf("permissão = %o, esperava 0700", info.Mode().Perm())
	}
}
