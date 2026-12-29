//go:build darwin || linux

package main

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/domain/service"
)

// Garante que o serviço em contêiner é removido ao encerrar (-managed ou kill -9 via service-reaper).
// Exige RESQUI_TESTE_SERVICOS=1; sem motor, pula (ou falha com RESQUI_TESTE_EXIGIR_CONTEINER=1).
func TestServicesStopWithResqui(t *testing.T) {
	runIfChildProcess()
	if os.Getenv("RESQUI_TESTE_SERVICOS") != "1" {
		t.Skip("teste com contêiner dos serviços: ligue com RESQUI_TESTE_SERVICOS=1")
	}
	cli := testDockerCLI(t)
	image := importTestServerImage(t, cli)

	for _, mode := range []string{"entrada fechada", "kill -9"} {
		t.Run(mode, func(t *testing.T) {
			env, _ := isolatedConfig(t)
			if os.Getenv("DOCKER_CONFIG") == "" && realHome != "" {
				env = append(env, "DOCKER_CONFIG="+filepath.Join(realHome, ".docker"))
			}
			env = append(env, "TMPDIR="+t.TempDir())
			s := startTestServer(t, "TestServicesStopWithResqui", env)
			pid := s.cmd.Process.Pid
			t.Cleanup(func() {
				if ids := serviceContainersForPID(t, cli, pid); len(ids) > 0 {
					_ = exec.Command(cli, append([]string{"rm", "-f", "-v"}, ids...)...).Run()
				}
			})

			_, port := s.startService(t, image)
			if n := len(serviceContainersForPID(t, cli, pid)); n != 1 {
				t.Errorf("contêineres do serviço no ar = %d, quer 1", n)
			}

			start := time.Now()
			if mode == "kill -9" {
				s.stop()
			} else {
				s.stdin.Close()
				if exitCode := waitExitCode(t, s.cmd, 20*time.Second); exitCode != 0 {
					t.Fatalf("saída %d\n%s", exitCode, s.stderr.String())
				}
			}
			exited := time.Since(start)
			deadline := time.Now().Add(5 * time.Second)
			for {
				left := serviceContainersForPID(t, cli, pid)
				if len(left) == 0 {
					t.Logf("%s: o Resqui saiu em %v; nada no motor %v depois",
						mode, exited.Round(time.Millisecond), (time.Since(start) - exited).Round(time.Millisecond))
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("%d contêiner(es) do serviço continuaram no ar 5 s depois de o Resqui sair (%s)", len(left), mode)
				}
				time.Sleep(50 * time.Millisecond)
			}
			if resp, err := http.Get("http://127.0.0.1:" + strconv.Itoa(port) + "/ok"); err == nil {
				resp.Body.Close()
				t.Errorf("a porta do mock continuou respondendo depois de o Resqui sair: %d", resp.StatusCode)
			}
		})
	}
}

// Garante que ao reabrir com mock ligado o serviço inicia dormindo e acorda no primeiro pedido.
func TestServicesSleepOnReopen(t *testing.T) {
	runIfChildProcess()
	if os.Getenv("RESQUI_TESTE_SERVICOS") != "1" {
		t.Skip("teste com contêiner dos serviços: ligue com RESQUI_TESTE_SERVICOS=1")
	}
	cli := testDockerCLI(t)
	image := importTestServerImage(t, cli)
	env, _ := isolatedConfig(t)
	if os.Getenv("DOCKER_CONFIG") == "" && realHome != "" {
		env = append(env, "DOCKER_CONFIG="+filepath.Join(realHome, ".docker"))
	}
	env = append(env, "TMPDIR="+t.TempDir())
	dbPath := filepath.Join(t.TempDir(), "resqui.db")

	first := startTestServerWithDB(t, "TestServicesSleepOnReopen", env, dbPath)
	id, port := first.startService(t, image)
	first.stdin.Close()
	if exitCode := waitExitCode(t, first.cmd, 20*time.Second); exitCode != 0 {
		t.Fatalf("saída %d\n%s", exitCode, first.stderr.String())
	}

	s := startTestServerWithDB(t, "TestServicesSleepOnReopen", env, dbPath)
	pid := s.cmd.Process.Pid
	t.Cleanup(func() {
		if ids := serviceContainersForPID(t, cli, pid); len(ids) > 0 {
			_ = exec.Command(cli, append([]string{"rm", "-f", "-v"}, ids...)...).Run()
		}
	})
	if state := s.serviceState(t, id); state != service.ServiceStateSleeping {
		t.Errorf("estado ao reabrir = %q, quer %q", state, service.ServiceStateSleeping)
	}
	if n := len(serviceContainersForPID(t, cli, pid)); n != 0 {
		t.Errorf("contêineres do serviço ao reabrir = %d, quer 0", n)
	}
	start := time.Now()
	s.waitOK(t, port)
	t.Logf("dormindo → primeiro 200 pela porta em %v", time.Since(start).Round(time.Millisecond))
	if state := s.serviceState(t, id); state != service.ServiceStateReady {
		t.Errorf("estado depois do pedido = %q, quer %q", state, service.ServiceStateReady)
	}
	if n := len(serviceContainersForPID(t, cli, pid)); n != 1 {
		t.Errorf("contêineres do serviço depois do pedido = %d, quer 1", n)
	}
	s.stdin.Close()
	if exitCode := waitExitCode(t, s.cmd, 20*time.Second); exitCode != 0 {
		t.Fatalf("saída %d\n%s", exitCode, s.stderr.String())
	}
}

func (s *testServer) startService(t *testing.T, image string) (string, int) {
	t.Helper()
	status, raw := s.call(t, http.MethodPost, "/api/collections", map[string]any{"name": "Serviços"}, nil)
	var col struct{ ID string }
	if json.Unmarshal(raw, &col); status >= 300 || col.ID == "" {
		t.Fatalf("criar coleção = %d %s", status, raw)
	}
	status, raw = s.call(t, http.MethodPost, "/api/collections/"+col.ID+"/services", map[string]any{
		"name": "api", "enabled": true, "mode": service.MockServiceModeImage, "image": image,
		"port": 8080, "pathPrefix": "/", "cors": service.MockServiceCORSResqui,
		"memoryMiB": 256, "cpus": 1, "readyTimeoutSec": 30,
	}, nil)
	var created struct{ Service struct{ ID string } }
	if json.Unmarshal(raw, &created); status != http.StatusCreated || created.Service.ID == "" {
		t.Fatalf("criar serviço = %d %s", status, raw)
	}
	port := freeTestPort(t)
	if status, raw := s.call(t, http.MethodPut, "/api/collections/"+col.ID+"/mock", map[string]any{"enabled": true, "port": port}, nil); status >= 300 {
		t.Fatalf("ligar o mock = %d %s", status, raw)
	}
	s.waitOK(t, port)
	return created.Service.ID, port
}

// waitOK aguarda /ok pela porta do mock (enquanto o serviço sobe, responde 503).
func (s *testServer) waitOK(t *testing.T, port int) {
	t.Helper()
	url := "http://127.0.0.1:" + strconv.Itoa(port) + "/ok"
	deadline := time.Now().Add(90 * time.Second)
	var last string
	for time.Now().Before(deadline) {
		resp, err := http.Get(url)
		if err == nil {
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
			last = strconv.Itoa(resp.StatusCode) + " " + string(body)
		} else {
			last = err.Error()
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("o serviço não respondeu pela porta do mock: %s\n%s", last, s.stop())
}

func (s *testServer) serviceState(t *testing.T, id string) string {
	t.Helper()
	status, raw := s.call(t, http.MethodGet, "/api/services/"+id, nil, nil)
	var v struct{ Status service.ServiceStatus }
	if json.Unmarshal(raw, &v); status != http.StatusOK {
		t.Fatalf("GET /api/services/%s = %d %s", id, status, raw)
	}
	return v.Status.State
}

func serviceContainersForPID(t *testing.T, cli string, pid int) []string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, cli, "ps", "-a", "-q",
		"--filter", "label=dev.resqui.kind=service",
		"--filter", "label=dev.resqui.pid="+strconv.Itoa(pid)).Output()
	if err != nil {
		t.Fatalf("docker ps: %v", err)
	}
	return strings.Fields(string(out))
}

// importTestServerImage compila internal/adapter/outbound/containerservice/testdata/servidor
// para o Linux do motor e importa como imagem descartável.
func importTestServerImage(t *testing.T, cli string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	arch, err := exec.CommandContext(ctx, cli, "version", "--format", "{{.Server.Arch}}").Output()
	if err != nil {
		t.Fatalf("docker version: %v", err)
	}
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(file), "..", "..")
	bin := filepath.Join(t.TempDir(), "servidor")
	build := exec.CommandContext(ctx, "go", "build", "-trimpath", "-ldflags", "-s -w", "-o", bin,
		filepath.Join(root, "internal", "adapter", "outbound", "containerservice", "testdata", "servidor"))
	build.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+strings.TrimSpace(string(arch)))
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("compilar o servidor de teste: %v\n%s", err, out)
	}
	content, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	_ = tw.WriteHeader(&tar.Header{Name: "servidor", Typeflag: tar.TypeReg, Mode: 0o555, Size: int64(len(content))})
	_, _ = tw.Write(content)
	_ = tw.Close()

	var suffix [4]byte
	_, _ = rand.Read(suffix[:])
	ref := "resqui-teste-cmd-servico:" + strconv.Itoa(os.Getpid()) + "-" + hex.EncodeToString(suffix[:])
	imp := exec.CommandContext(ctx, cli, "import", "--platform", "linux/"+strings.TrimSpace(string(arch)),
		"--change", `ENTRYPOINT ["/servidor"]`,
		"--change", "LABEL dev.resqui.teste=1",
		"-", ref)
	imp.Stdin = &b
	if out, err := imp.CombinedOutput(); err != nil {
		t.Fatalf("docker import: %v\n%s", err, out)
	}
	t.Cleanup(func() { _ = exec.Command(cli, "image", "rm", ref).Run() })
	return ref
}
