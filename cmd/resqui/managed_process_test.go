//go:build unix

package main

import (
	"bufio"
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

const childArgsEnvVar = "RESQUI_TESTE_SERVIDOR_ARGS"

// Desvia o processo filho no início dos testes (TestMain já existe em language_test.go).
func runIfChildProcess() {
	args := os.Getenv(childArgsEnvVar)
	if args == "" {
		return
	}
	os.Args = append([]string{"resqui"}, strings.Split(args, "\n")...)
	flag.CommandLine = flag.NewFlagSet("resqui", flag.ExitOnError)
	if err := run(i18n.PtBR); err != nil {
		fmt.Fprintln(os.Stderr, i18n.T(i18n.PtBR, "erro: %v", err))
		os.Exit(1)
	}
	os.Exit(0)
}

func newChildCmd(t *testing.T, name string, args ...string) (*exec.Cmd, *bytes.Buffer) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^"+name+"$")
	cmd.Env = append(os.Environ(), childArgsEnvVar+"="+strings.Join(args, "\n"))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	return cmd, &stderr
}

// Verifica o modo gerenciado ponta a ponta: linha ready, CSP frame-ancestors,
// não gravação do token em disco e ocultação de segredos mesmo com -v.
func TestManagedModeEndToEnd(t *testing.T) {
	runIfChildProcess()
	dir := t.TempDir()
	const token = "token-de-teste-gerenciado"
	cmd, stderr := newChildCmd(t, "TestManagedModeEndToEnd",
		"-addr", "127.0.0.1:0", "-db", filepath.Join(dir, "resqui.db"), "-managed", "-embed", "vscode", "-v")
	cmd.Env = append(cmd.Env, tokenEnvVar+"="+token)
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

	reader := bufio.NewReader(stdout)
	ready := readReady(t, reader)
	if !strings.HasPrefix(ready.URL, "http://127.0.0.1:") || strings.HasSuffix(ready.URL, ":0") || ready.Version != version {
		t.Fatalf("ready = %+v", ready)
	}
	// Usa o mesmo bufio.Reader para capturar bytes já bufferizados além da linha ready.
	rest := make(chan []byte, 1)
	go func() {
		b, _ := io.ReadAll(reader)
		rest <- b
	}()

	doReq := func(method, path, body string, withToken bool) *http.Response {
		t.Helper()
		req, _ := http.NewRequest(method, ready.URL+path, strings.NewReader(body))
		if withToken {
			req.Header.Set("X-Resqui-Token", token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { resp.Body.Close() })
		return resp
	}
	if r := doReq("GET", "/api/collections", "", false); r.StatusCode != http.StatusUnauthorized {
		t.Errorf("sem token: %d", r.StatusCode)
	}
	if r := doReq("GET", "/api/collections", "", true); r.StatusCode != http.StatusOK {
		t.Errorf("com token: %d", r.StatusCode)
	}
	page := doReq("GET", "/", "", false)
	if csp := page.Header.Get("Content-Security-Policy"); page.StatusCode != 200 || !strings.Contains(csp, "frame-ancestors vscode-webview: vscode-file:") {
		t.Errorf("página: %d CSP=%q", page.StatusCode, csp)
	}
	if _, has := page.Header["X-Frame-Options"]; has {
		t.Error("interface com X-Frame-Options no modo incorporado")
	}
	const pathSecret = "segredo-de-teste"
	_ = doReq("GET", "/api/oauth2/pending/"+pathSecret, "", true)
	if _, err := os.Stat(filepath.Join(dir, "token")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("o token do ambiente foi gravado ao lado do banco: %v", err)
	}

	stdin.Close()
	if exitCode := waitExitCode(t, cmd, 15*time.Second); exitCode != 0 {
		t.Fatalf("saída %d ao fechar a entrada\nstderr:\n%s", exitCode, stderr.String())
	}
	if b := <-rest; len(b) != 0 {
		t.Errorf("a saída padrão levou mais que a linha ready: %q", b)
	}
	log := stderr.String()
	if strings.Contains(log, token) {
		t.Error("o token apareceu no log")
	}
	if !strings.Contains(log, "variável RESQUI_TOKEN") || !strings.Contains(log, "encerrando") || !strings.Contains(log, `"path":"/api/oauth2/pending/•••"`) {
		t.Errorf("log:\n%s", log)
	}
	if strings.Contains(log, pathSecret) {
		t.Error("o segredo do caminho apareceu no log")
	}
}

// Verifica que fechar stdin, stdout e stderr juntos não mata o processo via SIGPIPE
// antes do desligamento gracioso retornar código 0.
func TestManagedModeParentDead(t *testing.T) {
	runIfChildProcess()
	cmd, _ := newChildCmd(t, "TestManagedModeParentDead",
		"-addr", "127.0.0.1:0", "-db", filepath.Join(t.TempDir(), "resqui.db"), "-managed", "-v")
	cmd.Env = append(cmd.Env, tokenEnvVar+"=token-do-pai-morto")
	cmd.Stderr = nil
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	readReady(t, bufio.NewReader(stdout))

	stdout.Close()
	stderr.Close()
	stdin.Close()
	if exitCode := waitExitCode(t, cmd, 15*time.Second); exitCode != 0 {
		t.Fatalf("saída %d (estado: %v) com as três pontas fechadas; o esperado era o desligamento gracioso", exitCode, cmd.ProcessState)
	}
}

// No modo gerenciado, porta ocupada é sempre erro, mesmo se responder como outro Resqui.
func TestManagedModeListenError(t *testing.T) {
	runIfChildProcess()
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"service":"resqui","status":"ok"}`))
	}))
	defer other.Close()
	cmd, stderr := newChildCmd(t, "TestManagedModeListenError",
		"-addr", strings.TrimPrefix(other.URL, "http://"), "-db", filepath.Join(t.TempDir(), "resqui.db"), "-managed")
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if exitCode := waitExitCode(t, cmd, 15*time.Second); exitCode == 0 {
		t.Fatalf("a porta ocupada não foi erro\nstderr:\n%s", stderr.String())
	}
	if !strings.Contains(stderr.String(), "erro: escutar em") || strings.Contains(stderr.String(), "já havia uma instância") {
		t.Errorf("stderr:\n%s", stderr.String())
	}
	if stdout.Len() != 0 {
		t.Errorf("saída padrão sem servidor: %q", stdout.String())
	}
}

func TestEmbedRejectsInvalidValue(t *testing.T) {
	runIfChildProcess()
	cmd, stderr := newChildCmd(t, "TestEmbedRejectsInvalidValue",
		"-addr", "127.0.0.1:0", "-db", filepath.Join(t.TempDir(), "resqui.db"), "-managed", "-embed", "chrome")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if exitCode := waitExitCode(t, cmd, 15*time.Second); exitCode != 1 {
		t.Fatalf("código %d\nstderr:\n%s", exitCode, stderr.String())
	}
	if !strings.Contains(stderr.String(), `valor inválido para -embed: "chrome" (aceitos: vscode)`) {
		t.Errorf("stderr:\n%s", stderr.String())
	}
}
