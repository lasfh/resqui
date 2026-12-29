// Package keyring guarda as chaves dos provedores de IA no chaveiro nativo
// do sistema operacional (Keychain no macOS, Secret Service via D-Bus no Linux
// e Credential Manager no Windows), com escopo por banco e fallback automático
// para SQLite quando o chaveiro estiver indisponível, bloqueado ou desativado.
package keyring

import (
	"context"
	"errors"
	"fmt"

	gokeyring "github.com/zalando/go-keyring"
)

var (
	// ErrNotFound indica que não há segredo salvo para o serviço e conta dados.
	ErrNotFound = errors.New("segredo não encontrado no chaveiro")
	// ErrUnavailable indica que o chaveiro do sistema não pode ser acessado
	// (ausente, bloqueado, exigindo interação gráfica ou sem suporte no build).
	ErrUnavailable = errors.New("chaveiro do sistema indisponível")
)

// Backend abstrai as operações mínimas do chaveiro nativo do sistema.
type Backend interface {
	Get(ctx context.Context, service, account string) (string, error)
	Set(ctx context.Context, service, account, secret string) error
	Delete(ctx context.Context, service, account string) error
}

// System devolve o backend nativo do sistema operacional atual apoiado em
// github.com/zalando/go-keyring.
func System() Backend {
	return zalandoBackend{}
}

type zalandoBackend struct{}

func (zalandoBackend) Get(ctx context.Context, service, account string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	secret, err := gokeyring.Get(service, account)
	if err != nil {
		if errors.Is(err, gokeyring.ErrNotFound) {
			return "", ErrNotFound
		}
		return "", fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	return secret, nil
}

func (zalandoBackend) Set(ctx context.Context, service, account, secret string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := gokeyring.Set(service, account, secret); err != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	return nil
}

func (zalandoBackend) Delete(ctx context.Context, service, account string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := gokeyring.Delete(service, account); err != nil {
		if errors.Is(err, gokeyring.ErrNotFound) {
			return ErrNotFound
		}
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	return nil
}
