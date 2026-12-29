package mockjs

import (
	"context"
	"testing"

	dommock "github.com/lasfh/resqui/internal/domain/mock"
)

// Reconfigure encerra os trabalhadores sem fechar o supervisor: o pedido
// seguinte sobe um novo, com o estado inicial.
func TestReconfigureStopsWithoutClosing(t *testing.T) {
	s := newSupervisor(t, Config{WithoutSystemSandbox: true})
	prog := program("c1", source("m1", "/", `let n = 0; function handle() { n++; return { body: String(n) }; }`))
	if r := s.Handle(context.Background(), prog, "m1", getRequest("/")); r.Response == nil || r.Response.Body != "1" {
		t.Fatalf("primeiro = %+v", r)
	}
	s.Reconfigure()
	if r := s.Handle(context.Background(), prog, "m1", getRequest("/")); r.Response == nil || r.Response.Body != "1" {
		t.Fatalf("depois do Reconfigure = %+v %+v", r.Response, r.Error)
	}
}

func TestTryReportsLocalSandbox(t *testing.T) {
	s := newSupervisor(t, Config{WithoutSystemSandbox: true})
	res := s.Try(context.Background(), dommock.MockTryRequest{Code: crud, Request: getRequest("/")})
	if res.Error != nil {
		t.Fatalf("Try = %+v", res.Error)
	}
	if res.Sandbox != dommock.MockSandboxProcess {
		t.Errorf("Sandbox = %q, quer %q", res.Sandbox, dommock.MockSandboxProcess)
	}
	if s.Isolation() != dommock.MockSandboxProcess {
		t.Errorf("Isolation = %q, quer %q", s.Isolation(), dommock.MockSandboxProcess)
	}
}
