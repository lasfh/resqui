package containerservice

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/oci"
)

// ReaperCommand é o subcomando interno usado pelo processo vigia leve
// (`resqui service-reaper`) para remover contêineres de serviço e o diretório
// temporário da sessão caso o processo pai morra abruptamente (ex.: kill -9).
const ReaperCommand = "service-reaper"

// reaperConfig é a configuração enviada pelo pai na primeira linha do stdin.
type reaperConfig struct {
	CLI      string   `json:"cli"`
	Env      []string `json:"env"`
	Instance string   `json:"instancia"`
	Raiz     string   `json:"raiz"`
}

// RunReaper executa o processo vigia: lê a configuração inicial em JSON na
// primeira linha de in e permanece bloqueado aguardando "close\n" (saída limpa)
// ou EOF (morte abrupta do pai). Em EOF, remove os contêineres da instância e
// o diretório temporário da sessão antes de sair.
func RunReaper(in io.Reader) int {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 16<<10), 64<<10)
	if !scanner.Scan() {
		return 1
	}
	var cfg reaperConfig
	if err := json.Unmarshal(scanner.Bytes(), &cfg); err != nil || cfg.Instance == "" || cfg.CLI == "" {
		return 1
	}
	for scanner.Scan() {
		if strings.TrimSpace(scanner.Text()) == "close" {
			return 0
		}
	}
	// Pai encerrou sem sinalizar "close" (ex.: SIGKILL): limpa duas vezes
	// com pequeno intervalo para alcançar contêineres ainda em criação.
	cleanInstanceContainers(cfg)
	time.Sleep(250 * time.Millisecond)
	cleanInstanceContainers(cfg)
	if cfg.Raiz != "" {
		_ = os.RemoveAll(cfg.Raiz)
	}
	return 0
}

func cleanInstanceContainers(cfg reaperConfig) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, cfg.CLI,
		"ps", "-a",
		"--filter", "label="+oci.LabelKind+"="+oci.KindValueService,
		"--filter", "label="+oci.LabelInstance+"="+cfg.Instance,
		"--format", "{{.Names}}",
	)
	if len(cfg.Env) > 0 {
		cmd.Env = cfg.Env
	}
	out, err := cmd.Output()
	if err != nil {
		return
	}
	var names []string
	for line := range strings.Lines(string(out)) {
		name := strings.TrimPrefix(strings.TrimSpace(line), "/")
		if name != "" && strings.HasPrefix(name, oci.ServiceContainerPrefix) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return
	}
	rmArgs := append([]string{"rm", "-f", "-v"}, names...)
	rmCmd := exec.CommandContext(ctx, cfg.CLI, rmArgs...)
	if len(cfg.Env) > 0 {
		rmCmd.Env = cfg.Env
	}
	_ = rmCmd.Run()
}

// reaper mantém o pipe aberto para o subprocesso service-reaper durante a sessão.
type reaper struct {
	mu     sync.Mutex
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	closed bool
}

func startReaper(cli string, env []string, instance, root string, log *slog.Logger) *reaper {
	exe, err := os.Executable()
	if err != nil {
		log.Debug("não foi possível localizar o executável para o vigia de serviços", "error", err)
		return nil
	}
	cmd := exec.Command(exe, ReaperCommand)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		log.Debug("não foi possível abrir pipe para o vigia de serviços", "error", err)
		return nil
	}
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		log.Debug("não foi possível iniciar o vigia de serviços", "error", err)
		return nil
	}
	b, err := json.Marshal(reaperConfig{CLI: cli, Env: env, Instance: instance, Raiz: root})
	if err != nil {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil
	}
	if _, err := stdin.Write(append(b, '\n')); err != nil {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil
	}
	return &reaper{cmd: cmd, stdin: stdin}
}

// close sinaliza saída limpa ("close\n") e aguarda o encerramento do vigia.
func (v *reaper) close() {
	if v == nil {
		return
	}
	v.mu.Lock()
	if v.closed {
		v.mu.Unlock()
		return
	}
	v.closed = true
	stdin, cmd := v.stdin, v.cmd
	v.mu.Unlock()

	_, _ = io.WriteString(stdin, "close\n")
	_ = stdin.Close()

	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		_ = cmd.Process.Kill()
		<-done
	}
}
