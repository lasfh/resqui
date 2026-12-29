package mockserver

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"

	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
)

// Servir os fluxos que um mock com código abre: SSE e WebSocket. A conexão é
// deste pacote; o que mandar e quando é do executor, atrás de Stream
// (flow_types.go). O servidor de mock não tem WriteTimeout, então cada escrita
// ganha prazo aqui e o fim de cada conexão é controlado por este arquivo (o
// Shutdown do net/http não espera conexões sequestradas e seguraria SSE para
// sempre).

// Tempos dos fluxos.
const (
	// keepAliveSSE: um comentário vazio quando o fluxo fica calado, para um
	// proxy no meio não fechar a conexão por ociosidade e para o servidor
	// perceber, ao escrever, o cliente que sumiu sem avisar.
	keepAliveSSE = 15 * time.Second
	// pingWS: um ping quando o WebSocket fica calado; sem pong em
	// writeTimeout, a conexão cai. É o mesmo motivo do keep-alive: um
	// cliente que sumiu só é notado quando se tenta falar com ele.
	pingWS = 30 * time.Second
	// writeTimeout: quanto uma escrita espera o cliente ler. Sem ele, um
	// cliente que não lê prenderia a goroutine para sempre no Write.
	writeTimeout = 10 * time.Second
	// closeTimeout: quanto o quadro de fechamento do WebSocket espera a
	// resposta do cliente antes do CloseNow. O Close do coder/websocket
	// sozinho espera até 5 s por um cliente que não lê, e o desligar de muitas
	// conexões somaria isso.
	closeTimeout = time.Second
	// stopStreamsWait: quanto parar um servidor espera os fluxos dele
	// terminarem depois do Shutdown. Sem a espera, o 1001 da saída do Resqui
	// correria com o fim do processo; o WebSocket termina em
	// closeTimeout, então isto só segura o caso de uma escrita em curso.
	stopStreamsWait = 2 * time.Second
	// halfCloseTimeout: quanto a conexão de um WebSocket encaminhado a um
	// serviço fica meio-fechada depois de o lado do serviço acabar, antes de a
	// porta a fechar inteira. O ReverseProxy passa o fim ao cliente com
	// CloseWrite e espera o cliente fechar o lado dele; um navegador fecha na
	// hora (1006), mas um cliente que não fecha seguraria uma das vagas do
	// serviço e uma goroutine até a porta desligar (forward.go).
	halfCloseTimeout = time.Second
	// maxWSInputBytes: a maior mensagem que o cliente pode mandar
	// (SetReadLimit); acima dela a biblioteca fecha com 1009. É o mesmo teto
	// de uma mensagem de saída: o padrão da biblioteca (32 KiB) recusaria
	// um JSON comum, e o corpo de um pedido HTTP ao mock já tem 1 MiB.
	maxWSInputBytes = dommock.MaxMockStreamMessageBytes
	// maxCloseReasonBytes: o maior motivo que cabe num quadro de
	// fechamento (125 bytes de carga menos os 2 do código). Com mais, o
	// Close falha e a conexão cai sem o quadro.
	maxCloseReasonBytes = 123
)

// streamTimeouts são os tempos acima, como campos do Manager, para os testes
// não esperarem 15 s por um keep-alive nem 10 s por um cliente que não lê.
type streamTimeouts struct {
	keepAlive time.Duration
	ping      time.Duration
	write     time.Duration
	close     time.Duration
	stopWait  time.Duration
	// halfClose é o halfCloseTimeout dos WebSockets encaminhados.
	halfClose time.Duration
}

func defaultStreamTimeouts() streamTimeouts {
	return streamTimeouts{
		keepAlive: keepAliveSSE,
		ping:      pingWS,
		write:     writeTimeout,
		close:     closeTimeout,
		stopWait:  stopStreamsWait,
		halfClose: halfCloseTimeout,
	}
}

// activeStreams conta os fluxos que um servidor está servindo, para parar
// poder esperá-los. Não é um sync.WaitGroup porque um pedido que já estava
// no executor quando o Shutdown começou pode abrir o fluxo depois de a
// espera começar — o Add com o contador em zero concorrendo com o Wait é uso
// errado do WaitGroup.
type activeStreams struct {
	mu   sync.Mutex
	n    int
	zero chan struct{}
}

func (f *activeStreams) enter() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.n == 0 {
		f.zero = make(chan struct{})
	}
	f.n++
}

func (f *activeStreams) leave() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.n--
	if f.n == 0 {
		close(f.zero)
	}
}

// wait espera o contador zerar, por até timeout; diz se zerou.
func (f *activeStreams) wait(timeout time.Duration) bool {
	f.mu.Lock()
	if f.n == 0 {
		f.mu.Unlock()
		return true
	}
	zero := f.zero
	f.mu.Unlock()
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case <-zero:
		return true
	case <-t.C:
		return false
	}
}

// streamsDoneCh devolve o canal que fecha quando o servidor desta porta
// começa a desligar (RegisterOnShutdown), ou nil fora de um servidor — num
// teste com gravador, em que nada desliga. Um canal nil nunca fica pronto
// num select, que é o que se quer aí.
func (s *server) streamsDoneCh() <-chan struct{} {
	if s == nil {
		return nil
	}
	return s.streamsDone
}

// serveStream serve o fluxo f que o manipulador do mock mk abriu. s é o
// servidor da porta que recebeu o pedido (nil num teste com gravador): é ele
// que conta o fluxo e avisa quando a porta desliga. Todo caminho termina
// chamando f.Shutdown, que o executor trata como idempotente: é assim que
// ele solta a vaga da conexão e os temporizadores dela.
func (m *Manager) serveStream(w http.ResponseWriter, r *http.Request, mk dommock.Mock, f Stream, locale i18n.Locale, s *server) {
	if s != nil {
		s.streams.enter()
		defer s.streams.leave()
	}
	switch f.Kind() {
	case StreamSSE:
		m.serveSSE(w, r, mk, f, locale, s)
	case StreamWebSocket:
		if !isUpgradeRequest(r) {
			// O fn do manipulador não chega a rodar: o executor só o chama
			// depois de saber que a conexão abriu, e o 1002 diz que não abriu.
			f.Shutdown(int(websocket.StatusProtocolError), i18n.T(locale, "o pedido não é um aperto de mão de WebSocket"))
			w.Header().Set("Upgrade", "websocket")
			m.writeError(w, http.StatusUpgradeRequired,
				i18n.T(locale, "este mock é um WebSocket: conecte com ws://"), nil)
			return
		}
		m.serveWebSocket(w, r, mk, f, locale, s)
	default:
		f.Shutdown(int(websocket.StatusInternalError), "")
		m.writeError(w, http.StatusInternalServerError,
			i18n.T(locale, "o código do mock devolveu uma resposta inválida: %s",
				i18n.T(locale, "tipo de conexão desconhecido: %q", f.Kind())), nil)
	}
}

// isUpgradeRequest diz se o pedido é um aperto de mão de WebSocket: GET com
// Upgrade: websocket e o token upgrade em Connection (RFC 6455, 4.1). O
// resto (versão, chave) o websocket.Accept confere e recusa sozinho.
func isUpgradeRequest(r *http.Request) bool {
	if r.Method != http.MethodGet || !strings.EqualFold(strings.TrimSpace(r.Header.Get("Upgrade")), "websocket") {
		return false
	}
	for _, line := range r.Header.Values("Connection") {
		for v := range strings.SplitSeq(line, ",") {
			if strings.EqualFold(strings.TrimSpace(v), "upgrade") {
				return true
			}
		}
	}
	return false
}

// isSSEBodyHeader diz se o header do manipulador descreveria o corpo de
// um SSE: o Content-Type é o do servidor (text/event-stream), e um
// Content-Encoding faria o cliente tentar descompactar eventos que saem
// crus.
func isSSEBodyHeader(name string) bool {
	c := http.CanonicalHeaderKey(strings.TrimSpace(name))
	return c == "Content-Type" || c == "Content-Encoding"
}

// serveSSE escreve os eventos do fluxo assim que chegam, com Flush depois de
// cada lote, até o manipulador fechar, o cliente sair ou a porta desligar.
// Vale para qualquer método: um POST que responde em fluxo, como as APIs de
// IA, também. Num HEAD, só os headers.
func (m *Manager) serveSSE(w http.ResponseWriter, r *http.Request, mk dommock.Mock, f Stream, locale i18n.Locale, s *server) {
	timeouts := m.timeouts
	rc := http.NewResponseController(w)
	for _, h := range f.Headers() {
		if AllowedHeader(h[0]) && !isSSEBodyHeader(h[0]) {
			w.Header().Add(h[0], h[1])
		}
	}
	// Os três que a API já usa no seu próprio fluxo
	// (internal/adapter/inbound/http/handler/sse.go): o tipo, nada de cache no meio e
	// nada de buffer num nginx na frente.
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.Header().Set(MockHeader, mk.Name)
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		f.Shutdown(int(websocket.StatusNormalClosure), "")
		return
	}
	// Os headers saem já, sem esperar o primeiro evento: o cliente vê o 200
	// e sabe que a conexão está aberta.
	if err := writeWithTimeout(rc, w, "", timeouts.write); err != nil {
		f.Shutdown(int(websocket.StatusGoingAway), "")
		return
	}

	// ctx acaba quando o cliente sai (o net/http cancela o contexto do
	// pedido ao ver a conexão fechar), quando o mock é desligado (o contexto
	// de base, ver stopLocked) ou quando a porta desliga — o último também
	// na troca de porta, em que o contexto de base continua.
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	done := s.streamsDoneCh()
	go func() {
		select {
		case <-done:
			cancel()
		case <-ctx.Done():
		}
	}()

	var b strings.Builder
	for {
		waitCtx, cancelWait := context.WithTimeout(ctx, timeouts.keepAlive)
		frames, err := f.Wait(waitCtx)
		cancelWait()
		if ctx.Err() != nil {
			// O SSE não tem código de fechamento: o corpo termina. O motivo
			// só vai ao manipulador (onClose), e diz se foi o servidor.
			reason := ""
			if s.shuttingDown() {
				reason = i18n.T(locale, "o mock foi desligado")
			}
			f.Shutdown(int(websocket.StatusGoingAway), reason)
			return
		}
		b.Reset()
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			b.WriteString(":\n\n")
		case err != nil:
			f.Shutdown(int(websocket.StatusInternalError), "")
			return
		}
		last := false
		for _, frame := range frames {
			if frame.Close {
				last = true
				break
			}
			writeSSE(&b, frame)
		}
		if b.Len() > 0 {
			if err := writeWithTimeout(rc, w, b.String(), timeouts.write); err != nil {
				f.Shutdown(int(websocket.StatusPolicyViolation), i18n.T(locale, "o cliente não lê"))
				return
			}
		}
		if last {
			f.Shutdown(int(websocket.StatusNormalClosure), "")
			return
		}
	}
}

// shuttingDown diz se a porta deste servidor desligou ou se o mock foi
// desligado: é o servidor que encerra, e não o cliente que saiu.
func (s *server) shuttingDown() bool {
	if s == nil {
		return false
	}
	select {
	case <-s.streamsDone:
		return true
	default:
	}
	return s.base != nil && s.base.Err() != nil
}

// writeWithTimeout escreve texto (se houver) e faz o Flush, com prazo. O
// prazo é zerado de novo depois da escrita que deu certo: o
// ResponseController não estende um prazo que já venceu ("Setting the write
// deadline after it has been exceeded will not extend it", go doc), e o
// keep-alive de 15 s é maior que o prazo de 10 s — sem zerar, a primeira
// escrita depois de um silêncio falharia com o cliente lendo normalmente.
// ErrNotSupported (o gravador dos testes) segue sem prazo.
func writeWithTimeout(rc *http.ResponseController, w io.Writer, text string, timeout time.Duration) error {
	if err := rc.SetWriteDeadline(time.Now().Add(timeout)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	if text != "" {
		if _, err := io.WriteString(w, text); err != nil {
			return err
		}
	}
	if err := rc.Flush(); err != nil {
		return err
	}
	if err := rc.SetWriteDeadline(time.Time{}); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	return nil
}

// writeSSE escreve um envio no formato text/event-stream. Os campos event e
// id já vêm conferidos pelo executor (sem quebra de linha); de novo aqui, por
// garantia, porque é o último ponto antes do fio: uma quebra neles injetaria
// um campo ou um evento inteiro.
func writeSSE(b *strings.Builder, frame Frame) {
	if frame.Comment != nil {
		b.WriteString(": ")
		b.WriteString(stripLineBreaks(*frame.Comment))
		b.WriteString("\n\n")
		return
	}
	ev := frame.Event
	if ev == nil {
		return
	}
	if ev.Event != "" {
		b.WriteString("event: ")
		b.WriteString(stripLineBreaks(ev.Event))
		b.WriteByte('\n')
	}
	if ev.HasID {
		b.WriteString("id: ")
		b.WriteString(stripLineBreaks(ev.ID))
		b.WriteByte('\n')
	}
	if ev.HasRetry {
		b.WriteString("retry: ")
		b.WriteString(strconv.Itoa(ev.Retry))
		b.WriteByte('\n')
	}
	if ev.HasData {
		// Cada linha do texto vira uma linha data:, com as três quebras que o
		// formato aceita; o cliente as junta de novo com \n.
		data := strings.ReplaceAll(strings.ReplaceAll(ev.Data, "\r\n", "\n"), "\r", "\n")
		for line := range strings.SplitSeq(data, "\n") {
			b.WriteString("data: ")
			b.WriteString(line)
			b.WriteByte('\n')
		}
	}
	b.WriteByte('\n')
}

// stripLineBreaks tira CR, LF e NUL: as duas quebras terminam o campo, e um id com
// NUL é ignorado pelo cliente (EventSource e internal/adapter/outbound/httpclient/sse.go).
func stripLineBreaks(s string) string {
	return strings.NewReplacer("\r", "", "\n", "", "\x00", "").Replace(s)
}

// closeCode devolve um código que pode ir no quadro de fechamento.
// O executor já confere a lista (mock.MockCloseCodeAllowed); de novo aqui
// porque um código fora dela faz o Close falhar e a conexão cair sem
// quadro. 0 é o "sem código" do executor e vira 1000, como no ws.close().
func closeCode(code int) websocket.StatusCode {
	switch {
	case code == 0:
		return websocket.StatusNormalClosure
	case dommock.MockCloseCodeAllowed(code):
		return websocket.StatusCode(code)
	default:
		return websocket.StatusInternalError
	}
}

// truncateReason corta o motivo em maxCloseReasonBytes bytes, sem partir um
// caractere: um quadro com motivo maior não sai, e um UTF-8 partido faz o
// cliente recusar o quadro.
func truncateReason(reason string) string {
	if len(reason) <= maxCloseReasonBytes {
		return reason
	}
	cut := maxCloseReasonBytes
	for cut > 0 && !utf8.RuneStart(reason[cut]) {
		cut--
	}
	return reason[:cut]
}

// serveWebSocket aceita o WebSocket e o serve até alguém fechar.
//
// A origem: o coder/websocket recusa outra origem por padrão, e um front em
// desenvolvimento (http://localhost:5173) é sempre outra origem do mock. O
// mock HTTP já responde a qualquer origem com CORS *, e o WebSocket não dá a
// uma página nada que o fetch com CORS * não dê: o manipulador não recebe
// Cookie e não há credencial do Resqui no caminho. O Origin vai em
// req.headers.origin, e o manipulador pode recusar.
//
// Os contextos: a leitura usa um contexto que só este manipulador cancela.
// No coder/websocket, um contexto cancelado no meio de um Read derruba a
// conexão sem quadro de fechamento, e o desligar do mock cancela o contexto
// do pedido (a base) antes do Shutdown: lida com ele, o cliente veria EOF em
// vez do 1001 (medido no protótipo). O cancelamento do pedido e o fim da
// porta viram, em vez disso, o aviso de desligar do laço de escrita.
func (m *Manager) serveWebSocket(w http.ResponseWriter, r *http.Request, mk dommock.Mock, f Stream, locale i18n.Locale, s *server) {
	timeouts := m.timeouts
	for _, h := range f.Headers() {
		// Os Sec-WebSocket-* são do aperto de mão, e quem os escreve é o
		// Accept; um copiado do manipulador sairia duplicado ou mentiria o
		// subprotocolo.
		if AllowedHeader(h[0]) && !strings.HasPrefix(strings.ToLower(strings.TrimSpace(h[0])), "sec-websocket-") {
			w.Header().Add(h[0], h[1])
		}
	}
	w.Header().Set(MockHeader, mk.Name)
	// Compressão desligada (o zero de CompressionMode): uma mensagem
	// compactada pequena viraria uma grande depois do SetReadLimit, e
	// descompactar é trabalho a mais por um cliente qualquer. O subprotocolo
	// só sai se o cliente o ofereceu — o Accept escolhe entre os oferecidos.
	opts := &websocket.AcceptOptions{InsecureSkipVerify: true}
	if p := f.Protocol(); p != "" {
		opts.Subprotocols = []string{p}
	}
	c, err := websocket.Accept(w, r, opts)
	if err != nil {
		// O Accept já respondeu (400 com a versão ou a chave erradas).
		f.Shutdown(int(websocket.StatusProtocolError), i18n.T(locale, "o aperto de mão do WebSocket falhou"))
		return
	}
	c.SetReadLimit(maxWSInputBytes)

	shutDownMsg := i18n.T(locale, "o mock foi desligado")
	// shuttingDownCh fecha quando a porta desliga ou o mock é desligado;
	// clientLeft, quando a leitura acaba (o cliente fechou ou caiu). stop
	// acorda o Wait nos dois casos. killCtx é o contexto das escritas e do
	// ping: cai closeTimeout depois do desligar, para uma escrita presa
	// num cliente que não lê não segurar o desligar além do prazo.
	//
	// Só o laço de escrita chama f.Shutdown. A leitura apenas guarda como
	// acabou: quando a escrita ou o ping falham, a biblioteca derruba a
	// conexão, e a leitura acabaria com um 1006 que esconderia o motivo de
	// verdade (o cliente que não lê, o desligar).
	shuttingDownCh := make(chan struct{})
	clientLeft := make(chan struct{})
	var readEnd struct {
		code   int
		reason string
	}
	finished := make(chan struct{})
	stop, cancelStop := context.WithCancel(context.Background())
	killCtx, kill := context.WithCancel(context.Background())
	readCtx, cancelRead := context.WithCancel(context.WithoutCancel(r.Context()))
	readDone := make(chan struct{})
	defer func() {
		// CloseNow depois de um Close é inofensivo (a biblioteca só fecha
		// uma vez); ele é o que destrava a leitura, que é esperada para
		// nada chamar o Stream depois de este manipulador voltar.
		_ = c.CloseNow()
		cancelRead()
		<-readDone
		close(finished)
		cancelStop()
		kill()
	}()

	done := s.streamsDoneCh()
	go func() {
		select {
		case <-done:
		case <-r.Context().Done():
		case <-clientLeft:
			cancelStop()
			return
		case <-finished:
			return
		}
		close(shuttingDownCh)
		cancelStop()
		t := time.AfterFunc(timeouts.close, kill)
		<-finished
		t.Stop()
	}()

	go func() {
		defer close(readDone)
		deliver := true
		for {
			msgType, data, err := c.Read(readCtx)
			if err != nil {
				readEnd.code, readEnd.reason = readCloseCode(err, locale)
				close(clientLeft)
				return
			}
			if deliver && f.Receive(readCtx, data, msgType == websocket.MessageBinary) != nil {
				// O executor já encerrou a conexão do lado dele, e o fim,
				// com o código, chega pelo Wait. A leitura continua,
				// descartando, para o quadro de fechamento do cliente ter
				// quem o leia.
				deliver = false
			}
		}
	}()

	isClosed := func(ch <-chan struct{}) bool {
		select {
		case <-ch:
			return true
		default:
			return false
		}
	}
	// leave encerra o fluxo com o que a leitura viu: o código do cliente, o
	// 1009, ou o 1006 da conexão que caiu.
	leave := func() {
		f.Shutdown(readEnd.code, readEnd.reason)
	}
	// fail encerra o fluxo depois de uma escrita ou de um ping que não
	// deram certo, pelo contexto da operação: killCtx cancelado é o desligar;
	// o prazo vencido é o cliente que não lê (ou não responde ao ping), e o
	// resto é a conexão que caiu — a leitura, que a biblioteca destrava ao
	// derrubar a conexão, diz como.
	fail := func(op context.Context, noResponse string) {
		switch {
		case killCtx.Err() != nil:
			f.Shutdown(int(websocket.StatusGoingAway), shutDownMsg)
		case errors.Is(op.Err(), context.DeadlineExceeded):
			code := websocket.StatusPolicyViolation
			if noResponse != "" {
				code = websocket.StatusAbnormalClosure
			} else {
				noResponse = i18n.T(locale, "o cliente não lê")
			}
			f.Shutdown(int(code), noResponse)
		default:
			_ = c.CloseNow()
			<-clientLeft
			leave()
		}
	}

	for {
		waitCtx, cancelWait := context.WithTimeout(stop, timeouts.ping)
		frames, err := f.Wait(waitCtx)
		cancelWait()
		if isClosed(clientLeft) {
			// O que o manipulador ainda mandou não tem para onde ir.
			leave()
			return
		}
		if isClosed(shuttingDownCh) {
			// Se o executor também encerrou (o Resqui fechando põe 1001 "o
			// Resqui foi encerrado" na fila antes de os servidores
			// pararem), vale o código dele, que é mais preciso.
			code, reason := websocket.StatusGoingAway, shutDownMsg
			for _, frame := range frames {
				if frame.Close {
					code, reason = closeCode(frame.Code), frame.Reason
					break
				}
			}
			f.Shutdown(int(code), reason)
			m.closeWebSocket(c, code, truncateReason(reason))
			return
		}
		if errors.Is(err, context.DeadlineExceeded) {
			pingCtx, cancelPing := context.WithTimeout(killCtx, timeouts.write)
			err := c.Ping(pingCtx)
			if err != nil {
				fail(pingCtx, i18n.T(locale, "o cliente não respondeu ao ping"))
				cancelPing()
				return
			}
			cancelPing()
			continue
		}
		if err != nil {
			f.Shutdown(int(websocket.StatusInternalError), "")
			return
		}
		for _, frame := range frames {
			if frame.Close {
				code := closeCode(frame.Code)
				f.Shutdown(int(code), frame.Reason)
				m.closeWebSocket(c, code, truncateReason(frame.Reason))
				return
			}
			msgType := websocket.MessageText
			if frame.Binary {
				msgType = websocket.MessageBinary
			}
			// Um contexto vencido no Write derruba a conexão sem quadro (a
			// biblioteca fecha em qualquer erro); um cliente que não lê não
			// receberia quadro nenhum mesmo.
			writeCtx, cancelWrite := context.WithTimeout(killCtx, timeouts.write)
			if err := c.Write(writeCtx, msgType, frame.Data); err != nil {
				fail(writeCtx, "")
				cancelWrite()
				return
			}
			cancelWrite()
		}
	}
}

// closeWebSocket manda o quadro de fechamento e espera a resposta do
// cliente por até closeTimeout; depois, CloseNow. O Close roda numa
// goroutine porque, com um cliente que não lê, ele espera até 5 s para
// escrever e mais 5 s pela resposta; o CloseNow fecha o socket, o que
// destrava o Close, que então é esperado.
func (m *Manager) closeWebSocket(c *websocket.Conn, code websocket.StatusCode, reason string) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = c.Close(code, reason)
	}()
	t := time.NewTimer(m.timeouts.close)
	defer t.Stop()
	select {
	case <-done:
	case <-t.C:
		_ = c.CloseNow()
		<-done
	}
}

// readCloseCode traduz o erro que terminou a leitura no código e no motivo
// que o manipulador recebe em ws.onClose: o do cliente quando ele fechou com
// quadro, 1009 quando ele mandou uma mensagem acima do teto (a biblioteca já
// mandou o quadro) e 1006 quando a conexão caiu sem despedida.
func readCloseCode(err error, locale i18n.Locale) (int, string) {
	if errors.Is(err, websocket.ErrMessageTooBig) {
		return int(websocket.StatusMessageTooBig), i18n.T(locale, "a mensagem passou de 1 MiB")
	}
	var ce websocket.CloseError
	if errors.As(err, &ce) {
		return int(ce.Code), ce.Reason
	}
	return int(websocket.StatusAbnormalClosure), ""
}
