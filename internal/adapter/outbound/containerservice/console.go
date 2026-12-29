package containerservice

import (
	"bytes"
	"strings"
	"sync"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/service"
)

// Console em memória por serviço (saída do servidor, passos do Resqui e uma
// linha por requisição). Nunca vai para disco, exportação nem MCP porque a
// saída pode conter segredos. Sobrevive aos reinícios do serviço.
const (
	maxConsoleLines = 5000
	maxConsoleBytes = 2 << 20
	// Limite por linha para evitar eventos de megabytes na tela.
	maxLineBytes = 8 << 10
	// Linhas que não cabem na fila são puladas (o salto no Seq vira "dropped");
	// um estado que não cabe fecha a assinatura para forçar reconexão com after.
	subscriberBuffer = 512
)

const truncationMark = " …"

// recoveryInterval agenda a entrega da última linha ao assinante atrasado
// para que o salto no Seq apareça mesmo sem novas linhas após uma rajada.
const recoveryInterval = 100 * time.Millisecond

// storedLine é uma linha do anel. Linhas do próprio Resqui guardam a função de
// tradução para sair no idioma de cada assinante; as demais saem como vieram.
type storedLine struct {
	service.ServiceLogLine
	local func(i18n.Locale) string
}

func (g storedLine) in(l i18n.Locale) service.ServiceLogLine {
	line := g.ServiceLogLine
	if g.local != nil {
		line.Text = sanitizeLine(g.local(l))
	}
	return line
}

type console struct {
	mu          sync.Mutex
	lines       []storedLine // lines[head:] da mais velha à mais nova
	head        int
	bytes       int
	seq         uint64 // última linha escrita (a primeira é 1)
	subscribers map[*subscriber]struct{}
	recovering  bool
	now         func() time.Time
}

// subscriber é quem está olhando o console (o SSE da API), no idioma dele.
type subscriber struct {
	ch     chan service.ServiceEvent
	locale i18n.Locale
	closed bool
	// lastSeq é o Seq da última linha que ele recebeu (ou que veio no
	// backlog); lagging, que alguma linha não coube na fila dele.
	lastSeq uint64
	lagging bool
}

func newConsole() *console {
	return &console{subscribers: map[*subscriber]struct{}{}, now: time.Now}
}

// write guarda uma linha de src e a entrega aos assinantes. O texto já
// vem sem a quebra de linha; aqui ele é cortado e limpo para o JSON.
func (c *console) write(src, text string) {
	c.append(src, sanitizeLine(text), nil)
}

// writeLocal guarda uma linha do Resqui que sai no idioma de quem lê.
func (c *console) writeLocal(src string, local func(i18n.Locale) string) {
	c.append(src, sanitizeLine(local(i18n.PtBR)), local)
}

func (c *console) append(src, text string, local func(i18n.Locale) string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seq++
	g := storedLine{ServiceLogLine: service.ServiceLogLine{Seq: c.seq, T: c.now(), Src: src, Text: text}, local: local}
	c.lines = append(c.lines, g)
	c.bytes += len(text)
	for len(c.lines)-c.head > maxConsoleLines || (c.bytes > maxConsoleBytes && len(c.lines)-c.head > 1) {
		c.bytes -= len(c.lines[c.head].Text)
		c.lines[c.head] = storedLine{}
		c.head++
	}
	// Compacta quando metade do slice ficou obsoleta para limitar memória.
	if c.head > len(c.lines)/2 {
		n := copy(c.lines, c.lines[c.head:])
		clear(c.lines[n:])
		c.lines, c.head = c.lines[:n], 0
	}
	for s := range c.subscribers {
		line := g.in(s.locale)
		select {
		case s.ch <- service.ServiceEvent{Log: &line}:
			s.lastSeq = g.Seq
		default:
			// Pula a linha só para este assinante; o salto no Seq conta as descartadas.
			s.lagging = true
			c.scheduleRecovery()
		}
	}
}

// scheduleRecovery agenda uma tentativa de recuperação, se ainda não há.
// Chamado com c.mu na mão.
func (c *console) scheduleRecovery() {
	if c.recovering {
		return
	}
	c.recovering = true
	time.AfterFunc(recoveryInterval, c.recover)
}

// recover entrega a cada assinante atrasado a linha mais nova, se ele não
// a recebeu e agora há lugar na fila dele: o salto até ela é o que conta as
// linhas puladas no fim de uma rajada. Quem continua sem lugar fica para a
// próxima tentativa.
func (c *console) recover() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.recovering = false
	if len(c.lines) == c.head {
		return
	}
	latest := c.lines[len(c.lines)-1]
	for s := range c.subscribers {
		if !s.lagging {
			continue
		}
		if s.lastSeq >= latest.Seq {
			s.lagging = false
			continue
		}
		line := latest.in(s.locale)
		select {
		case s.ch <- service.ServiceEvent{Log: &line}:
			s.lastSeq, s.lagging = latest.Seq, false
		default:
			c.scheduleRecovery()
		}
	}
}

// publishStatus entrega o estado novo aos assinantes. Um assinante cuja
// fila está cheia é fechado: perder um estado deixaria a tela mentindo.
func (c *console) publishStatus(st service.ServiceStatus) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for s := range c.subscribers {
		stCopy := st
		select {
		case s.ch <- service.ServiceEvent{Status: &stCopy}:
		default:
			c.closeLocked(s)
		}
	}
}

// subscribe devolve, sob a trava do anel, o backlog com seq > after, quantas
// linhas foram descartadas e a assinatura para eventos futuros. Um after maior
// que c.seq indica sessão anterior (reset=true) e reinicia do começo do anel.
func (c *console) subscribe(after uint64, locale i18n.Locale) (backlog []service.ServiceLogLine, dropped uint64, reset bool, sub *subscriber) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if after > c.seq {
		after, reset = 0, true
	}
	first := c.seq + 1
	if len(c.lines) > c.head {
		first = c.lines[c.head].Seq
	}
	if after+1 < first {
		dropped = first - after - 1
	}
	for _, l := range c.lines[c.head:] {
		if l.Seq > after {
			backlog = append(backlog, l.in(locale))
		}
	}
	sub = &subscriber{ch: make(chan service.ServiceEvent, subscriberBuffer), locale: locale, lastSeq: max(after, c.seq)}
	c.subscribers[sub] = struct{}{}
	return backlog, dropped, reset, sub
}

// unsubscribe tira o assinante e fecha o canal dele; idempotente.
func (c *console) unsubscribe(sub *subscriber) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closeLocked(sub)
}

// closeAll fecha todas as assinaturas: o serviço sumiu.
func (c *console) closeAll() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for s := range c.subscribers {
		c.closeLocked(s)
	}
}

func (c *console) closeLocked(sub *subscriber) {
	if sub.closed {
		return
	}
	sub.closed = true
	delete(c.subscribers, sub)
	close(sub.ch)
}

// sanitizeLine corta a linha em maxLineBytes sem partir um caractere e a
// deixa em UTF-8 válido: a saída de um servidor pode ter qualquer byte, e o
// evento vai em JSON.
func sanitizeLine(s string) string {
	s = strings.TrimSuffix(s, "\r")
	if len(s) > maxLineBytes {
		cut := maxLineBytes
		for cut > 0 && !isRuneStart(s[cut]) {
			cut--
		}
		s = s[:cut] + truncationMark
	}
	return strings.ToValidUTF8(s, "\uFFFD")
}

// isRuneStart diz se o byte começa um caractere em UTF-8.
func isRuneStart(b byte) bool { return b&0xC0 != 0x80 }

// lineWriter parte a saída do contêiner/CLI em linhas e envia ao console.
// Nunca bloqueia nem devolve erro, pois um leitor parado congela o contêiner.
type lineWriter struct {
	c      *console
	src    string
	onLine func(string) // opcional; vê cada linha antes do console
	// skipEmpty descarta linhas em branco (usado no --progress=plain do build).
	skipEmpty bool
	// skipBuildKitEmpty descarta linhas só com prefixo "#N <tempo>" do BuildKit.
	skipBuildKitEmpty bool

	mu         sync.Mutex
	pending    []byte
	truncating bool
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := len(p)
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		if i < 0 {
			if !w.truncating {
				w.pending = append(w.pending, p...)
				if len(w.pending) > maxLineBytes {
					w.emit(string(w.pending))
					w.pending, w.truncating = w.pending[:0], true
				}
			}
			break
		}
		if !w.truncating {
			w.pending = append(w.pending, p[:i]...)
			w.emit(string(w.pending))
		}
		w.pending, w.truncating = w.pending[:0], false
		p = p[i+1:]
	}
	return n, nil
}

// close manda ao console o que sobrou sem quebra de linha.
func (w *lineWriter) close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.pending) > 0 && !w.truncating {
		w.emit(string(w.pending))
	}
	w.pending, w.truncating = nil, false
}

func (w *lineWriter) emit(s string) {
	if w.skipEmpty && strings.TrimSpace(s) == "" {
		return
	}
	if w.skipBuildKitEmpty && isEmptyBuildKitLine(s) {
		return
	}
	if w.onLine != nil {
		w.onLine(s)
	}
	w.c.write(w.src, s)
}

// isEmptyBuildKitLine diz se a linha do --progress=plain é só o prefixo de uma
// linha em branco de dentro de um passo: "#N", um espaço, o tempo (dígitos
// com ponto) e nada além de espaços. "#8 0.679 added 1 package", "#8 DONE
// 0.4s" e "#8 CACHED" têm conteúdo e ficam.
func isEmptyBuildKitLine(s string) bool {
	rest, ok := strings.CutPrefix(strings.TrimRight(s, " \t\r"), "#")
	if !ok {
		return false
	}
	id, elapsed, _ := strings.Cut(rest, " ")
	if !isDigitsOnly(id) {
		return false
	}
	if elapsed == "" {
		return true
	}
	whole, frac, hasDot := strings.Cut(elapsed, ".")
	return isDigitsOnly(whole) && (!hasDot || isDigitsOnly(frac))
}

// isDigitsOnly diz se s não é vazio e só tem dígitos de 0 a 9.
func isDigitsOnly(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
