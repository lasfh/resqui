package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWriteReady(t *testing.T) {
	prev := version
	t.Cleanup(func() { version = prev })
	version = "9.8.7"

	cases := []struct {
		addr net.Addr
		want string
	}{
		// IP literal evita resolução para ::1 numa escuta só IPv4.
		{&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 53211}, `{"event":"ready","url":"http://127.0.0.1:53211","version":"9.8.7"}` + "\n"},
		{&net.TCPAddr{IP: net.IPv4zero, Port: 8080}, `{"event":"ready","url":"http://localhost:8080","version":"9.8.7"}` + "\n"},
	}
	for _, c := range cases {
		var b bytes.Buffer
		if err := writeReady(&b, c.addr); err != nil {
			t.Fatal(err)
		}
		if b.String() != c.want {
			t.Errorf("linha = %q, quero %q", b.String(), c.want)
		}
	}

	if err := writeReady(brokenWriter{}, cases[0].addr); err == nil || !strings.HasPrefix(err.Error(), "avisar que o servidor está pronto: ") {
		t.Errorf("erro de escrita = %v", err)
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errors.New("pipe fechado") }

func TestWatchStdin(t *testing.T) {
	reader, writer := io.Pipe()
	stopped := make(chan struct{})
	go watchStdin(reader, func() { close(stopped) })

	if _, err := writer.Write([]byte("qualquer coisa\n")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-stopped:
		t.Fatal("desligou antes do fim da entrada")
	case <-time.After(50 * time.Millisecond):
	}
	writer.Close()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("não desligou com o fim da entrada")
	}
}

func TestFrameAncestorsFor(t *testing.T) {
	if sources, err := frameAncestorsFor(""); err != nil || sources != nil {
		t.Errorf("vazio: %v %v", sources, err)
	}
	sources, err := frameAncestorsFor("vscode")
	if err != nil || strings.Join(sources, " ") != "vscode-webview: vscode-file:" {
		t.Errorf("vscode: %v %v", sources, err)
	}
	// Deve retornar cópia para impedir mutação da tabela.
	sources[0] = "*"
	if got, _ := frameAncestorsFor("vscode"); got[0] != "vscode-webview:" {
		t.Error("a tabela de incorporações foi alterada por quem recebeu a lista")
	}
	for _, value := range []string{"VSCode", "vscode ", "chrome", "*", "vscode-webview:"} {
		if _, err := frameAncestorsFor(value); err == nil || !strings.Contains(err.Error(), "(aceitos: vscode)") {
			t.Errorf("%q: erro = %v", value, err)
		}
	}
}

func TestResolveTokenFromEnv(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "resqui.db")
	tokenFile := filepath.Join(dir, "token")

	if tok, err := resolveToken("da-flag", "do-ambiente", true, db); err != nil || tok != "" {
		t.Errorf("-no-token: %q %v", tok, err)
	}
	if tok, err := resolveToken("da-flag", "do-ambiente", false, db); err != nil || tok != "da-flag" {
		t.Errorf("-token: %q %v", tok, err)
	}
	if tok, err := resolveToken("", "do-ambiente", false, db); err != nil || tok != "do-ambiente" {
		t.Errorf("ambiente: %q %v", tok, err)
	}
	if _, err := os.Stat(tokenFile); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("o token do ambiente foi gravado: %v", err)
	}
	generated, err := resolveToken("", "", false, db)
	if err != nil || generated == "" {
		t.Fatalf("gerado: %q %v", generated, err)
	}
	if b, _ := os.ReadFile(tokenFile); strings.TrimSpace(string(b)) != generated {
		t.Errorf("arquivo = %q, quero %q", b, generated)
	}

	t.Setenv(tokenEnvVar, "  com-espacos \n")
	if tok := envToken(); tok != "com-espacos" {
		t.Errorf("envToken = %q", tok)
	}
}

// readReady valida o evento ready mantendo o bufio.Reader no chamador para
// inspecionar bytes eventualmente bufferizados além da primeira linha.
func readReady(t *testing.T, stdout *bufio.Reader) readyEvent {
	t.Helper()
	lines := make(chan string, 1)
	go func() {
		l, _ := stdout.ReadString('\n')
		lines <- l
	}()
	select {
	case l := <-lines:
		var ev readyEvent
		if err := json.Unmarshal([]byte(l), &ev); err != nil || ev.Event != "ready" || !strings.HasSuffix(l, "}\n") || strings.Count(l, "\n") != 1 {
			t.Fatalf("linha ready inválida: %q (%v)", l, err)
		}
		return ev
	case <-time.After(30 * time.Second):
		t.Fatal("a linha ready não chegou")
	}
	return readyEvent{}
}
