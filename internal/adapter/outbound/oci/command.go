package oci

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

// NewInstanceID é a marca de uma sessão do Resqui nos rótulos: 16 hex ao
// acaso.
func NewInstanceID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Remove tira o contêiner do ar pelo nome: `rm -f` (SIGKILL e remoção),
// síncrono. "Não existe" não é erro: o --rm já o levou.
func (e *Engine) Remove(name string) error {
	ctx, cancel := context.WithTimeout(context.Background(), removeTimeout)
	defer cancel()
	_, cliErr := execCLI(ctx, e.CLI, e.env, removeTimeout, nil, "rm", "-f", name)
	switch {
	case cliErr == nil:
		return nil
	case strings.Contains(strings.ToLower(cliErr.stderr), "no such container"):
		return nil
	case strings.Contains(strings.ToLower(cliErr.stderr), "already in progress"):
		return e.waitRemoval(ctx, name)
	}
	return cliErr
}

// waitRemoval espera o contêiner que o motor está removendo deixar de
// existir, até o fim de ctx.
func (e *Engine) waitRemoval(ctx context.Context, name string) error {
	for {
		_, cliErr := execCLI(ctx, e.CLI, e.env, removeTimeout, nil, "container", "inspect", "--format", "{{.Id}}", name)
		if cliErr != nil && strings.Contains(strings.ToLower(cliErr.stderr), "no such") {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// orphanWithPrefix diz se a linha do `ps` é de um contêiner órfão com o
// prefixo de nome dado, e qual. Prefixo vazio não casa com nada: sem ele a
// varredura pegaria um contêiner que não é do Resqui com rótulos copiados.
func orphanWithPrefix(line, prefix, host, instance string) (string, bool) {
	c := strings.Split(line, "|")
	if len(c) != 4 || prefix == "" {
		return "", false
	}
	name, owner, pidText, inst := c[0], c[1], c[2], c[3]
	if !strings.HasPrefix(name, prefix) || owner != host || inst == "" || inst == instance {
		return "", false
	}
	pid, err := strconv.Atoi(pidText)
	if err != nil || pid <= 0 || pidAlive(pid) {
		return "", false
	}
	return name, true
}
