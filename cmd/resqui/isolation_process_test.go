//go:build darwin || linux

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// testServer executa o binário de teste como servidor -managed -no-token -v.
type testServer struct {
	cmd    *exec.Cmd
	stderr *bytes.Buffer
	stdin  io.WriteCloser
	url    string

	stopOnce sync.Once
}

func (s *testServer) stop() string {
	s.stopOnce.Do(func() {
		_ = s.cmd.Process.Kill()
		_ = s.cmd.Wait()
	})
	return s.stderr.String()
}

func startTestServer(t *testing.T, name string, env []string) *testServer {
	t.Helper()
	return startTestServerWithDB(t, name, env, filepath.Join(t.TempDir(), "resqui.db"))
}

func startTestServerWithDB(t *testing.T, name string, env []string, dbPath string) *testServer {
	t.Helper()
	cmd, stderr := newChildCmd(t, name,
		"-addr", "127.0.0.1:0", "-db", dbPath, "-managed", "-no-token", "-v")
	cmd.Env = append(cmd.Env, env...)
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
	s := &testServer{cmd: cmd, stderr: stderr, stdin: stdin}
	t.Cleanup(func() { s.stop() })
	s.url = readReady(t, bufio.NewReader(stdout)).URL
	go func() { _, _ = io.Copy(io.Discard, stdout) }()
	return s
}

func (s *testServer) call(t *testing.T, method, path string, body any, headers map[string]string) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		reader = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, s.url+path, reader)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

// startCodeMock ativa um mock com código contador e valida duas respostas.
func (s *testServer) startCodeMock(t *testing.T) (string, int) {
	t.Helper()
	status, raw := s.call(t, http.MethodPost, "/api/collections", map[string]any{"name": "Loja"}, nil)
	var col struct{ ID string }
	if json.Unmarshal(raw, &col); status >= 300 || col.ID == "" {
		t.Fatalf("criar coleção = %d %s", status, raw)
	}
	if status, raw := s.call(t, http.MethodPost, "/api/collections/"+col.ID+"/mocks", map[string]any{"name": "c", "method": "GET", "path": "/p/{{id}}",
		"kind": "code", "code": "function handle(req, ctx) { ctx.state.n = (ctx.state.n || 0) + 1; return {body: {id: req.params.id, n: ctx.state.n}} }"}, nil); status >= 300 {
		t.Fatalf("criar mock = %d %s", status, raw)
	}
	port := freeTestPort(t)
	if status, raw := s.call(t, http.MethodPut, "/api/collections/"+col.ID+"/mock", map[string]any{"enabled": true, "port": port}, nil); status >= 300 {
		t.Fatalf("ligar o mock = %d %s", status, raw)
	}
	for i, want := range []string{`{"id":"7","n":1}`, `{"id":"7","n":2}`} {
		resp, err := http.Get("http://127.0.0.1:" + strconv.Itoa(port) + "/p/7")
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || string(body) != want {
			t.Fatalf("pedido %d ao mock com código = %d %s\n%s", i, resp.StatusCode, body, s.stop())
		}
	}
	return col.ID, port
}

// testDockerCLI verifica Docker com contêineres Linux; sem ele, pula ou falha
// quando RESQUI_TESTE_EXIGIR_CONTEINER=1.
func testDockerCLI(t *testing.T) string {
	t.Helper()
	skip := skipOrFail(t)
	cli, err := exec.LookPath("docker")
	if err != nil {
		skip("sem Docker: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, cli, "version", "--format", "{{.Server.Os}}").Output()
	if err != nil || strings.TrimSpace(string(out)) != "linux" {
		skip("Docker sem contêineres linux no ar: %q %v", out, err)
	}
	return cli
}
