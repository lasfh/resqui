package mockjs

import (
	"bytes"
	"context"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/lasfh/resqui/internal/domain/mock"
)

// withoutSandboxExec faz de conta que o sandbox-exec não existe neste macOS, até
// o fim do teste.
func withoutSandboxExec(t *testing.T) {
	t.Helper()
	before := sandboxExec
	sandboxExec = filepath.Join(t.TempDir(), "sandbox-exec")
	t.Cleanup(func() { sandboxExec = before })
}

// Sem o sandbox-exec desde o começo, o trabalhador sobe sem o perfil: o
// mock funciona, o log avisa uma vez, e o estado fica "indisponível".
func TestWithoutSandboxExecStartsWithWarning(t *testing.T) {
	processOnly(t)
	withoutSandboxExec(t)
	var log bytes.Buffer
	s := newSupervisor(t, Config{Log: slog.New(slog.NewTextHandler(&log, nil))})
	ctx := context.Background()
	for _, id := range []string{"a", "b"} {
		if res := s.Handle(ctx, program(id, source("m", "/", crud)), "m", getRequest("/")); res.Error != nil {
			t.Fatalf("%s: %+v", id, res.Error)
		}
	}
	if s.isolation.Load() != isolationUnavailable || s.Isolation() != mock.MockSandboxUnavailable {
		t.Errorf("isolamento = %d (%q), quer indisponível", s.isolation.Load(), s.Isolation())
	}
	if n := bytes.Count(log.Bytes(), []byte("sandbox do sistema indisponível")); n != 1 {
		t.Errorf("%d avisos no log, quer 1:\n%s", n, log.String())
	}
}

// Depois de o Seatbelt funcionar uma vez, uma subida que falha sob ele não
// cai para a subida sem ele: o pedido recebe 503 e nenhum trabalhador sobe
// sem o perfil — senão um soluço (ou uma máquina ocupada de propósito pelo
// código de outro mock) tiraria o isolamento de todos os seguintes.
func TestProvenSeatbeltDoesNotDegrade(t *testing.T) {
	processOnly(t)
	s := newSupervisor(t, Config{Log: discard})
	ctx := context.Background()
	if res := s.Handle(ctx, program("a", source("m", "/", crud)), "m", getRequest("/")); res.Error != nil {
		t.Fatal(res.Error)
	}
	if s.isolation.Load() != isolationActive {
		t.Fatalf("isolamento = %d, quer ativo", s.isolation.Load())
	}
	withoutSandboxExec(t)
	res := s.Handle(ctx, program("b", source("m", "/", crud)), "m", getRequest("/"))
	if res.Error == nil || res.Error.Kind != mock.MockErrorUnavailable {
		t.Errorf("Handle sem o sandbox-exec = %+v", res)
	}
	if s.isolation.Load() != isolationActive {
		t.Errorf("isolamento = %d, quer ainda ativo", s.isolation.Load())
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for p := range s.aliveProcs {
		if !p.sandbox {
			t.Errorf("trabalhador %d no ar sem o perfil", p.pid())
		}
	}
}
