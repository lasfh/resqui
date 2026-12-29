//go:build darwin || linux

package main

import (
	"bufio"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/domain/service"
)

// Garante que -managed com um stream SSE de serviço aberto sai rápido e com código 0
// quando a entrada fecha, sem esperar o timeout do Shutdown.
func TestShutdownWithOpenServiceStream(t *testing.T) {
	runIfChildProcess()
	env, _ := isolatedConfig(t)
	env = append(env, "DOCKER_HOST=unix://"+t.TempDir()+"/nada.sock", "TMPDIR="+t.TempDir())
	s := startTestServer(t, "TestShutdownWithOpenServiceStream", env)

	status, raw := s.call(t, http.MethodPost, "/api/collections", map[string]any{"name": "Serviços"}, nil)
	var col struct{ ID string }
	if json.Unmarshal(raw, &col); status >= 300 || col.ID == "" {
		t.Fatalf("criar coleção = %d %s", status, raw)
	}
	status, raw = s.call(t, http.MethodPost, "/api/collections/"+col.ID+"/services", map[string]any{
		"name": "api", "mode": service.MockServiceModeImage, "image": "resqui-teste-inexistente:1", "port": 8080,
	}, nil)
	var created struct{ Service struct{ ID string } }
	if json.Unmarshal(raw, &created); status != http.StatusCreated || created.Service.ID == "" {
		t.Fatalf("criar serviço = %d %s", status, raw)
	}

	resp, err := http.Get(s.url + "/api/services/" + created.Service.ID + "/events")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	line, err := bufio.NewReader(resp.Body).ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "event: state") {
		t.Fatalf("primeira linha do console = %q %v", line, err)
	}

	start := time.Now()
	s.stdin.Close()
	exitCode := waitExitCode(t, s.cmd, 15*time.Second)
	elapsed := time.Since(start)
	log := s.stderr.String()
	if exitCode != 0 || elapsed >= 2*time.Second || strings.Contains(log, "deadline exceeded") {
		t.Fatalf("saiu com %d em %v\n%s", exitCode, elapsed, log)
	}
	t.Logf("com o console aberto, saiu em %v", elapsed.Round(time.Millisecond))
}
