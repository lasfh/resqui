//go:build darwin || linux

package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// Garante que ao fechar a entrada em -managed o servidor para de aceitar novas
// conexões, conclui o pedido em andamento e sai com código 0.
func TestShutdownWaitsForInFlightRequest(t *testing.T) {
	runIfChildProcess()
	env, _ := isolatedConfig(t)
	s := startTestServer(t, "TestShutdownWaitsForInFlightRequest", env)

	const targetBody = "resposta do destino lento"
	arrived := make(chan struct{}, 1)
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		select {
		case arrived <- struct{}{}:
		default:
		}
		<-release
		_, _ = io.WriteString(w, targetBody)
	}))
	defer target.Close()
	// Registrado após target.Close (executa antes) para destravar o handler em falhas.
	defer unblock()

	type response struct {
		status int
		body   []byte
		err    error
	}
	resultCh := make(chan response, 1)
	go func() {
		payload, _ := json.Marshal(map[string]any{
			"request":     map[string]any{"name": "Lenta", "method": "GET", "url": target.URL},
			"saveHistory": false,
		})
		resp, err := http.Post(s.url+"/api/run", "application/json", bytes.NewReader(payload))
		if err != nil {
			resultCh <- response{err: err}
			return
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		resultCh <- response{status: resp.StatusCode, body: body, err: err}
	}()
	select {
	case <-arrived:
	case r := <-resultCh:
		t.Fatalf("a execução terminou sem chegar ao destino: %d %s (%v)", r.status, r.body, r.err)
	case <-time.After(15 * time.Second):
		t.Fatal("a execução não chegou ao destino")
	}

	// Fecha a entrada e confirma que o servidor parou de aceitar novas conexões.
	s.stdin.Close()
	addr := strings.TrimPrefix(s.url, "http://")
	deadline := time.Now().Add(15 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", addr, time.Second)
		if err != nil {
			break
		}
		_ = conn.Close()
		if time.Now().After(deadline) {
			t.Fatal("15 s depois de a entrada fechar, o servidor ainda aceita conexões")
		}
		time.Sleep(10 * time.Millisecond)
	}
	select {
	case r := <-resultCh:
		t.Fatalf("o pedido em andamento foi cortado pelo encerramento: %d %s (%v)", r.status, r.body, r.err)
	case <-time.After(300 * time.Millisecond):
	}

	unblock()
	select {
	case r := <-resultCh:
		var executed struct {
			Status int    `json:"status"`
			Body   string `json:"body"`
		}
		if r.err != nil || r.status != http.StatusOK || json.Unmarshal(r.body, &executed) != nil ||
			executed.Status != http.StatusOK || executed.Body != targetBody {
			t.Errorf("o pedido em andamento = %d %s (%v); quer 200, com a resposta inteira do destino", r.status, r.body, r.err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("o pedido em andamento não terminou depois de o destino responder")
	}
	if exitCode := waitExitCode(t, s.cmd, 15*time.Second); exitCode != 0 || strings.Contains(s.stderr.String(), "deadline exceeded") {
		t.Fatalf("saiu com %d\n%s", exitCode, s.stderr.String())
	}
}
