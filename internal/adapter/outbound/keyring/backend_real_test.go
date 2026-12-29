package keyring

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"testing"
)

// TestSystemBackendReal exercita o chaveiro nativo real da máquina.
// Só roda com RESQUI_TESTE_KEYRING=1 para não tocar no chaveiro do usuário em
// execuções comuns de go test.
func TestSystemBackendReal(t *testing.T) {
	if os.Getenv("RESQUI_TESTE_KEYRING") != "1" {
		t.Skip("defina RESQUI_TESTE_KEYRING=1 para testar o chaveiro real do sistema")
	}
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	account := "resqui-test-" + hex.EncodeToString(b[:])
	ctx := t.Context()
	backend := System()
	t.Cleanup(func() {
		_ = backend.Delete(ctx, ServiceName, account)
	})

	if _, err := backend.Get(ctx, ServiceName, account); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get inicial: esperava ErrNotFound, obteve %v", err)
	}
	if err := backend.Set(ctx, ServiceName, account, "segredo-inicial-1"); err != nil {
		t.Fatalf("Set inicial: %v", err)
	}
	if got, err := backend.Get(ctx, ServiceName, account); err != nil || got != "segredo-inicial-1" {
		t.Fatalf("Get após Set = %q, %v", got, err)
	}
	if err := backend.Set(ctx, ServiceName, account, "segredo-atualizado-2"); err != nil {
		t.Fatalf("Set atualização: %v", err)
	}
	if got, err := backend.Get(ctx, ServiceName, account); err != nil || got != "segredo-atualizado-2" {
		t.Fatalf("Get após atualização = %q, %v", got, err)
	}
	if err := backend.Delete(ctx, ServiceName, account); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := backend.Get(ctx, ServiceName, account); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get após Delete: esperava ErrNotFound, obteve %v", err)
	}
}
