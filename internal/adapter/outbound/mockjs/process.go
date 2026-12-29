package mockjs

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Ciclo de vida do subprocesso trabalhador visto do pai: subir, aperto de mão,
// envio com prazo e encerramento. Quem decide quando subir, recarregar e
// desistir é o Supervisor (mockjs.go).

// Por que um trabalhador morreu, do ponto de vista do pai.
const (
	// deathTimeout: o pai o matou porque não respondeu a tempo.
	deathTimeout = "prazo"
	// deathMemory: ele saiu pelo vigia de memória.
	deathMemory = "memoria"
	// deathCrash: qualquer outra saída — um erro fatal do runtime do Go
	// (a pilha de uma recursão nativa), uma linha fora do protocolo, um
	// kill de fora.
	deathCrash = "falha"
)

// errDied é o trabalhador que saiu no meio de um pedido. É um sinal
// interno: quem o recebe escreve a mensagem pelo motivo (deathError).
type errDied struct{ reason string }

func (e *errDied) Error() string { return "o trabalhador saiu: " + e.reason }

// processo é um trabalhador no ar, visto do pai. Uma conversa por vez: quem
// chama pedir garante isso (a vez da coleção, ou o trabalhador avulso que
// é de um pedido só).
type process struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser
	// linhas recebe cada linha da saída padrão; fecha quando ela acaba.
	lines chan []byte
	// morto fecha quando o pai manda matar: a leitura para de entregar
	// linhas e só esvazia o pipe até o fim.
	killed chan struct{}
	// fim fecha depois do Wait; exitCode vale a partir daí.
	done     chan struct{}
	exitCode int
	stderr   *ringBuffer

	nextID   uint64
	timedOut atomic.Bool
	killOnce sync.Once
	sandbox  bool

	// lanc e alvo apoiam a interface de lançador; removido fecha quando a
	// limpeza assíncrona termina (imediatamente quando alvo está vazio).
	launcher launcher
	target   string
	removed  chan struct{}
}

// removalWait é o limite de espera pela limpeza final do lançador.
const removalWait = 16 * time.Second

// errWrongVersion indica trabalhador de outro binário ou protocolo (falha fechada).
var errWrongVersion = i18n.New("o trabalhador do mock é de outra versão do Resqui")

// errHandshake indica falha ou timeout no aperto de mão inicial.
type errHandshake struct {
	cause    error
	exitCode int
	timedOut bool
	stderr   string
}

func (e *errHandshake) Error() string { return e.cause.Error() }

func (e *errHandshake) Unwrap() error { return e.cause }

// iniciar sobe o processo de cmd como um trabalhador em processo à parte e
// faz o aperto de mão, no prazo de sempre. cmd já vem com o ambiente, o
// diretório e o que é do sistema; aqui entram os pipes.
func startProcess(cmd *exec.Cmd, ver string) (*process, error) {
	return startWithLauncher(&processLauncher{}, cmd, "", ver, handshakeTimeout)
}

// startWithLauncher é iniciar por um lançador: o aperto de mão espera até prazo, e o
// ola, além da versão e do protocolo, passa pela conferência do lançador
// antes de qualquer carregar.
func startWithLauncher(l launcher, cmd *exec.Cmd, target, ver string, timeout time.Duration) (*process, error) {
	p := &process{cmd: cmd, lines: make(chan []byte, 1), killed: make(chan struct{}),
		done: make(chan struct{}), stderr: &ringBuffer{max: maxStderr}, launcher: l, target: target,
		removed: make(chan struct{})}
	input, err := cmd.StdinPipe()
	if err != nil {
		return nil, i18n.Errorf("subir o trabalhador: %w", err)
	}
	p.stdin = input
	outBuf, err := cmd.StdoutPipe()
	if err != nil {
		return nil, i18n.Errorf("subir o trabalhador: %w", err)
	}
	cmd.Stderr = p.stderr
	if err := cmd.Start(); err != nil {
		return nil, i18n.Errorf("subir o trabalhador: %w", err)
	}
	go p.read(outBuf)

	hello, err := p.wait(timeout, 0, true)
	if err != nil {
		p.giveUp()
		e := &errHandshake{cause: i18n.New("o trabalhador do mock não respondeu ao aperto de mão"),
			exitCode: -1, timedOut: p.timedOut.Load(), stderr: p.stderr.String()}
		select {
		case <-p.done:
			e.exitCode = p.exitCode
		default:
		}
		return nil, e
	}
	if hello.T != msgHello || hello.Proto != ProtocolVersion || hello.Versao != ver {
		p.giveUp()
		return nil, i18n.Errorf("%w (protocolo %d, versão %q)", errWrongVersion, hello.Proto, truncateUTF8(hello.Versao, 64))
	}
	if err := l.checkHello(hello); err != nil {
		p.giveUp()
		return nil, err
	}
	return p, nil
}

// ler copia a saída do trabalhador para o canal, uma linha por vez, com o
// teto de linha. Uma linha grande demais é violação do protocolo: o
// trabalhador é morto. Depois do fim da saída, espera o processo.
func (p *process) read(r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), maxWorkerLine)
	for sc.Scan() {
		select {
		case p.lines <- bytes.Clone(sc.Bytes()):
		case <-p.killed:
		}
	}
	if errors.Is(sc.Err(), bufio.ErrTooLong) {
		// Uma linha acima do teto é violação do protocolo.
		p.kill()
		_, _ = io.Copy(io.Discard, r)
	}
	close(p.lines)
	_ = p.cmd.Wait()
	p.exitCode = p.cmd.ProcessState.ExitCode()
	close(p.done)
}

// pedir manda uma mensagem e espera a resposta dela, até prazo; passado o
// prazo, mata o trabalhador. A resposta de outro id (de um pedido que o pai
// abandonou) é descartada.
func (p *process) request(msg parentMessage, timeout time.Duration) (*workerMessage, error) {
	p.nextID++
	msg.ID = p.nextID
	line, err := jsonLine(msg)
	if err != nil {
		return nil, err
	}
	// O prazo começa antes da escrita: um trabalhador preso que não lê a
	// entrada trava a escrita quando o pipe enche, e o kill a destrava.
	watchdog := time.AfterFunc(timeout, func() {
		p.timedOut.Store(true)
		p.kill()
	})
	defer watchdog.Stop()
	if _, err := p.stdin.Write(line); err != nil {
		return nil, p.death()
	}
	return p.wait(0, msg.ID, false)
}

// esperar lê a próxima linha com o id pedido. Com prazo zero, quem limita o
// tempo é o vigia de pedir; no aperto de mão, é o próprio prazo.
func (p *process) wait(timeout time.Duration, id uint64, hello bool) (*workerMessage, error) {
	var timerCh <-chan time.Time
	if timeout > 0 {
		t := time.NewTimer(timeout)
		defer t.Stop()
		timerCh = t.C
	}
	for {
		select {
		case line, ok := <-p.lines:
			if !ok {
				return nil, p.death()
			}
			var m workerMessage
			if err := json.Unmarshal(line, &m); err != nil {
				p.kill()
				return nil, &errDied{reason: deathCrash}
			}
			if hello || m.ID == id {
				return &m, nil
			}
		case <-timerCh:
			p.timedOut.Store(true)
			p.kill()
			return nil, p.death()
		}
	}
}

// morte espera o processo sair e diz por quê.
func (p *process) death() error {
	p.kill()
	select {
	case <-p.done:
	case <-time.After(5 * time.Second):
		return &errDied{reason: deathCrash}
	}
	return &errDied{reason: p.launcher.reason(p.exitCode, p.timedOut.Load(), []byte(p.stderr.String()))}
}

// matar fecha a entrada e mata o subprocesso (para destravar código nativo).
// Seguro para chamadas concorrentes e repetidas.
func (p *process) kill() {
	p.killOnce.Do(func() {
		close(p.killed)
		_ = p.stdin.Close()
		if p.cmd.Process != nil {
			_ = p.cmd.Process.Kill()
		}
		if p.target == "" {
			close(p.removed)
			return
		}
		go func() {
			defer close(p.removed)
			p.launcher.forceKill(p.target)
		}()
	})
}

// desistir mata o trabalhador que falhou no aperto de mão e aguarda a limpeza.
func (p *process) giveUp() {
	p.kill()
	p.waitRemoval()
}

// encerrar mata o processo e espera a saída com prazo curto.
func (p *process) shutdown() {
	p.kill()
	select {
	case <-p.done:
	case <-time.After(3 * time.Second):
	}
	p.waitRemoval()
}

// waitRemoval espera o lançador matar de verdade, até removalWait.
func (p *process) waitRemoval() {
	t := time.NewTimer(removalWait)
	defer t.Stop()
	select {
	case <-p.removed:
	case <-t.C:
	}
}

// vivo diz se o processo ainda não saiu.
func (p *process) alive() bool {
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}

// pid é o do processo, para o log.
func (p *process) pid() int {
	if p.cmd.Process == nil {
		return 0
	}
	return p.cmd.Process.Pid
}

// anel guarda os últimos max bytes da saída de erro do trabalhador, só para
// o log em nível de depuração: um erro fatal do Go escreve megabytes de
// pilha, e nada disso vai para a pessoa.
type ringBuffer struct {
	mu  sync.Mutex
	max int
	buf []byte
}

func (a *ringBuffer) Write(b []byte) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.buf = append(a.buf, b...)
	if len(a.buf) > a.max {
		a.buf = append(a.buf[:0], a.buf[len(a.buf)-a.max:]...)
	}
	return len(b), nil
}

func (a *ringBuffer) String() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return string(a.buf)
}

// prepareCommand põe no comando o que vale para todo trabalhador: ambiente
// mínimo, diretório temporário e o que é do sistema (system_*.go).
//
// O ambiente é vazio de propósito. O do Resqui traz o RESQUI_TOKEN, a chave
// da Anthropic se a pessoa a pôs ali e, na extensão do editor, o ambiente
// inteiro do VS Code — nada disso é da conta do código de um mock. O GOMAXPROCS
// e o teto de memória o trabalhador põe em si mesmo.
func prepareCommand(cmd *exec.Cmd) {
	cmd.Env = []string{}
	cmd.Dir = os.TempDir()
	configureProcess(cmd)
}
