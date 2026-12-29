package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/containerservice"
	"github.com/lasfh/resqui/internal/adapter/outbound/mockjs"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// testMainEnvVar faz o binário de teste executar main() (ver TestMain).
const testMainEnvVar = "RESQUI_TESTE_MAIN"

// Garante que mock-worker é despachado antes do parse de flags, banco ou rede.
func TestMockWorkerDispatchedFirst(t *testing.T) {
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], mockjs.WorkerCommand, "-addr", "127.0.0.1:0", "-db", dir+"/nao-deve-existir.db", "-managed")
	cmd.Env = append(os.Environ(), testMainEnvVar+"=1")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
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
	lineCh := make(chan string, 1)
	reader := bufio.NewReader(stdout)
	go func() {
		l, _ := reader.ReadString('\n')
		lineCh <- l
	}()
	select {
	case l := <-lineCh:
		var hello struct {
			T       string `json:"t"`
			Proto   int    `json:"proto"`
			Version string `json:"versao"`
		}
		if err := json.Unmarshal([]byte(l), &hello); err != nil || hello.T != "ola" || hello.Proto != mockjs.ProtocolVersion || hello.Version != version {
			t.Fatalf("primeira linha = %q (%v)", l, err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("o trabalhador não fez o aperto de mão")
	}
	stdin.Close()
	if exitCode := waitExitCode(t, cmd, 10*time.Second); exitCode != 0 {
		t.Fatalf("saída %d\nstderr: %s", exitCode, stderr.String())
	}
	if rest, _ := io.ReadAll(reader); len(rest) != 0 || stderr.Len() != 0 {
		t.Errorf("saída além do aperto de mão: %q, stderr %q", rest, stderr.String())
	}
	if _, err := os.Stat(dir + "/nao-deve-existir.db"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("o trabalhador abriu o banco: %v", err)
	}
}

func TestUsageHidesInternalSubcommands(t *testing.T) {
	var b bytes.Buffer
	flag.CommandLine.SetOutput(&b)
	defer flag.CommandLine.SetOutput(nil)
	for _, l := range i18n.Supported() {
		b.Reset()
		printUsage(l)
		if strings.Contains(b.String(), mockjs.WorkerCommand) {
			t.Errorf("%s: a ajuda cita o trabalhador:\n%s", l, b.String())
		}
		if strings.Contains(b.String(), containerservice.ReaperCommand) {
			t.Errorf("%s: a ajuda cita o vigia:\n%s", l, b.String())
		}
	}
}

func TestReaperDispatchedFirst(t *testing.T) {
	cmd := exec.Command(os.Args[0], containerservice.ReaperCommand)
	cmd.Env = append(os.Environ(), testMainEnvVar+"=1")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	_, _ = io.WriteString(stdin, `{"cli":"docker","instancia":"teste1234567890"}`+"\nclose\n")
	_ = stdin.Close()
	if exitCode := waitExitCode(t, cmd, 10*time.Second); exitCode != 0 {
		t.Fatalf("saída do vigia = %d, quer 0", exitCode)
	}
}

// waitExitCode fica sem build tag porque TestMockWorkerDispatchedFirst roda também no Windows.
func waitExitCode(t *testing.T, cmd *exec.Cmd, limit time.Duration) int {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
			return exitErr.ExitCode()
		}
		if err != nil {
			t.Fatal(err)
		}
		return 0
	case <-time.After(limit):
		_ = cmd.Process.Kill()
		t.Fatalf("o processo não saiu em %v", limit)
	}
	return -1
}
