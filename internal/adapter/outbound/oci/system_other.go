//go:build !unix && !windows

package oci

import (
	"os"
	"os/exec"
)

// Nas outras plataformas não há o que configurar no CLI, e não há como
// perguntar por um pid: todo pid conta como vivo, e a varredura não remove
// nada — o lado seguro.

func configureCLI(*exec.Cmd) {}

func pidAlive(int) bool { return true }

func sameOwner(os.FileInfo) bool { return false }
