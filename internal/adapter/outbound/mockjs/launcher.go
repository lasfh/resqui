package mockjs

import (
	"os/exec"
	"time"
)

// lancador define a interface interna de subida de um trabalhador local.
type launcher interface {
	workerCommand() (cmd *exec.Cmd, err error)
	handshakeTimeout() time.Duration
	checkHello(o *workerMessage) error
	forceKill(target string)
	reason(code int, timedOut bool, stderr []byte) deathReason
}

// deathReason é por que um trabalhador morreu, do ponto de vista do pai.
type deathReason = string
