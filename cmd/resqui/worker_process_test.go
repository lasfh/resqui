//go:build darwin || linux

package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"syscall"
	"testing"
	"time"
)

// Garante que trabalhadores de mocks JS encerram com o Resqui (entrada fechada,
// kill -9 e kill -9 durante chamada nativa como JSON.stringify quadrático).
func TestWorkersExitWithResqui(t *testing.T) {
	runIfChildProcess()
	for _, mode := range []string{"entrada fechada", "kill -9", "kill -9 numa chamada nativa"} {
		t.Run(mode, func(t *testing.T) {
			cmd, stderr := newChildCmd(t, "TestWorkersExitWithResqui",
				"-addr", "127.0.0.1:0", "-db", filepath.Join(t.TempDir(), "resqui.db"), "-managed", "-no-token", "-v")
			stdin, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			stdout, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = cmd.Process.Kill() })
			ready := readReady(t, bufio.NewReader(stdout))
			go func() { _, _ = io.Copy(io.Discard, stdout) }()

			api := func(method, path string, body any) map[string]any {
				t.Helper()
				b, _ := json.Marshal(body)
				req, _ := http.NewRequest(method, ready.URL+path, bytes.NewReader(b))
				req.Header.Set("Content-Type", "application/json")
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer resp.Body.Close()
				var out map[string]any
				_ = json.NewDecoder(resp.Body).Decode(&out)
				if resp.StatusCode >= 300 {
					t.Fatalf("%s %s = %d %v", method, path, resp.StatusCode, out)
				}
				return out
			}
			col := api("POST", "/api/collections", map[string]any{"name": "Loja"})["id"].(string)
			api("POST", "/api/collections/"+col+"/mocks", map[string]any{"name": "c", "method": "GET", "path": "/p/{{id}}",
				"kind": "code", "code": "function handle(req, ctx) { ctx.state.n = (ctx.state.n || 0) + 1; return {body: {id: req.params.id, n: ctx.state.n}} }"})
			port := freeTestPort(t)
			api("PUT", "/api/collections/"+col+"/mock", map[string]any{"enabled": true, "port": port})

			for i, want := range []string{`{"id":"7","n":1}`, `{"id":"7","n":2}`} {
				resp, err := http.Get("http://127.0.0.1:" + strconv.Itoa(port) + "/p/7")
				if err != nil {
					t.Fatal(err)
				}
				body, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				if resp.StatusCode != 200 || string(body) != want {
					t.Fatalf("pedido %d ao mock com código = %d %s", i, resp.StatusCode, body)
				}
			}
			var state struct {
				Running bool
				State   string
			}
			b, _ := json.Marshal(api("GET", "/api/collections/"+col+"/mock/state", nil))
			if json.Unmarshal(b, &state); !state.Running || state.State != `{"n":2}` {
				t.Errorf("estado = %s", b)
			}

			switch mode {
			case "kill -9 numa chamada nativa":
				api("POST", "/api/collections/"+col+"/mocks", map[string]any{"name": "n", "method": "GET", "path": "/nativo",
					"kind": "code", "code": "function handle() { let a = []; for (let i = 0; i < 1e5; i++) a = [a]; JSON.stringify(a); return {} }"})
				go func() {
					if resp, err := http.Get("http://127.0.0.1:" + strconv.Itoa(port) + "/nativo"); err == nil {
						resp.Body.Close()
					}
				}()
				time.Sleep(300 * time.Millisecond)
				fallthrough
			case "kill -9":
				_ = cmd.Process.Kill()
				_ = cmd.Wait()
			default:
				stdin.Close()
				if exitCode := waitExitCode(t, cmd, 15*time.Second); exitCode != 0 {
					t.Fatalf("saída %d\n%s", exitCode, stderr.String())
				}
			}
			pids := workerPIDs(stderr.String())
			if len(pids) == 0 {
				t.Fatalf("o log não trouxe o pid do trabalhador:\n%s", stderr.String())
			}
			for _, pid := range pids {
				if !processExited(pid, 5*time.Second) {
					_ = syscall.Kill(pid, syscall.SIGKILL)
					t.Errorf("o trabalhador %d continuou vivo depois do Resqui (%s)", pid, mode)
				}
			}
		})
	}
}

func workerPIDs(log string) []int {
	var pids []int
	for _, m := range regexp.MustCompile(`trabalhador de mock no ar.*(?:"pid":|pid=)(\d+)`).FindAllStringSubmatch(log, -1) {
		if pid, err := strconv.Atoi(m[1]); err == nil {
			pids = append(pids, pid)
		}
	}
	return pids
}

func processExited(pid int, limit time.Duration) bool {
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

func freeTestPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	n, _ := strconv.Atoi(port)
	return n
}
