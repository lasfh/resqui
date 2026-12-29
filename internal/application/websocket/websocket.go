// Package websocket conduz sessões interativas de WebSocket e streaming gRPC
// entre o socket de controle da interface e o servidor de destino.
//
// Reaproveita internal/application/run para preparar a requisição e gravar
// cookies e histórico da sessão.
package websocket

import (
	"context"
	"encoding/base64"
	"sync"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/application/run"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
	domgrpc "github.com/lasfh/resqui/internal/domain/grpc"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// maxStoredMessages é quanto de uma conversa vai para o histórico. A
// sessão pode ficar aberta o dia todo; o começo dela é o que se relê depois.
const maxStoredMessages = 500

// startTimeout é quanto se espera pela primeira mensagem da interface. Sem
// ela não há o que conectar, e uma conexão parada aí é lixo ocupando memória.
const startTimeout = 15 * time.Second

// normalCloseCode é o código da despedida combinada de um WebSocket (1000,
// no RFC 6455): o de quem encerra por aqui, e o que vale quando o `close` da
// interface não diz código nenhum.
const normalCloseCode = 1000

// ConnControl é a ponta da interface numa sessão: o socket de controle, por onde
// ela manda o que quer (start, send, close) e recebe o que aconteceu (open,
// message, closed, error). Declarada aqui, por quem consome; quem a implementa
// é o handler, sobre a conexão com o navegador — e é por este tipo que ele
// cita, na Proxy que espera do serviço, a ponta que entrega.
type ConnControl interface {
	// Read espera a próxima mensagem da interface. O erro quer dizer que não
	// há mais o que ler — a interface sumiu, o contexto caiu, a mensagem não
	// se lê —, e não é contado a ninguém: a sessão termina ali.
	Read(ctx context.Context) (dto.WSClientFrame, error)
	// Write manda uma mensagem para a interface. É chamado de mais de uma
	// goroutine: quem lê do destino e quem lê da interface escrevem quando
	// querem.
	Write(ctx context.Context, frame dto.WSServerFrame) error
	// Close despede-se da interface, e espera o outro lado devolver a
	// despedida. É a última coisa de uma sessão que chegou ao destino; a
	// recusa de antes disso volta como erro, e quem a conta é que fecha.
	Close()
}

type runner interface {
	Prepare(ctx context.Context, req *collection.Request, payload dto.RunPayload) (*run.PreparedRun, error)
	SaveCookies(ctx context.Context, p *run.PreparedRun)
	RecordHistory(ctx context.Context, req *collection.Request, resp *execution.Response, method string)
}

type dialer interface {
	OpenSocket(ctx context.Context, spec httpclient.Spec) (*httpclient.Socket, *execution.Response, error)
}

// socket abstrai *httpclient.Socket para testes sem servidor remoto.
type socket interface {
	Receive(ctx context.Context) (execution.WSMessage, error)
	Send(ctx context.Context, text string) (execution.WSMessage, error)
	SendBinary(ctx context.Context, data []byte) (execution.WSMessage, error)
	Close(code int, reason string) error
	Shutdown()
	Duration() float64
}

// runCounter conta as requisições disparadas nesta sessão do Resqui. Quem o
// guarda é o servidor, que o mostra a quem pergunta (a bandeja); os recursos
// que executam só somam nele, e por isso ele chega aqui pronto.
type runCounter interface {
	Add(delta int64) int64
}

// GRPCStream é a interface de uma sessão gRPC interativa (server, client ou
// bidirecional) conduzida pelo mesmo loop de mensagens do WebSocket.
type GRPCStream interface {
	socket
	InitialMessage() *execution.WSMessage
	CloseSend() error
	Finish(base *execution.Response) *execution.Response
}

type fileResolver interface {
	Resolve(ctx context.Context, body collection.Body) (map[string]httpclient.File, error)
}

// Service tem as regras da sessão de WebSocket (e de streaming gRPC). O que
// uma sessão acumula é dela (conversation), e não do serviço: um só atende várias
// ao mesmo tempo.
type Service struct {
	runner runner
	// open abre a sessão no destino: o OpenSocket do runner, com a sessão
	// vista pelo que o serviço usa dela (ver openVia).
	open     func(ctx context.Context, spec httpclient.Spec) (socket, *execution.Response, error)
	openGRPC func(ctx context.Context, spec httpclient.Spec) (GRPCStream, *execution.Response, error)
	files    fileResolver
	runs     runCounter
}

// WithGRPC habilita sessões de streaming gRPC (server, client e bidirecional)
// sobre o mesmo endpoint de controle /api/ws.
func (s *Service) WithGRPC(open func(ctx context.Context, spec httpclient.Spec) (GRPCStream, *execution.Response, error), files fileResolver) *Service {
	s.openGRPC = open
	s.files = files
	return s
}

// NewService devolve o serviço sobre a execução (exec), o runner (d), que
// abre a sessão no destino, e o contador de execuções do servidor.
func NewService(exec runner, d dialer, runs runCounter) *Service {
	return &Service{runner: exec, open: openVia(d), runs: runs}
}

// openVia retorna interface nil literal em erro (evita *httpclient.Socket tipado nil).
func openVia(d dialer) func(ctx context.Context, spec httpclient.Spec) (socket, *execution.Response, error) {
	return func(ctx context.Context, spec httpclient.Spec) (socket, *execution.Response, error) {
		session, opened, err := d.OpenSocket(ctx, spec)
		if err != nil {
			return nil, opened, err
		}
		return session, opened, nil
	}
}

// Proxy intermedia uma sessão WebSocket (ou streaming gRPC) entre control e o
// servidor de destino. Erros retornados ocorrem antes de discar; após abrir,
// toda comunicação e encerramento saem por control e o retorno é nil.
func (s *Service) Proxy(ctx context.Context, control ConnControl) error {
	start, err := firstFrame(ctx, control)
	if err != nil {
		return err
	}

	req := start.Request
	if req == nil {
		return i18n.New("informe a requisição a conectar")
	}
	if req.CollectionID == "" {
		req.CollectionID = start.CollectionID
	}

	prep, err := s.runner.Prepare(ctx, req, dto.RunPayload{
		CollectionID:  start.CollectionID,
		EnvironmentID: start.EnvironmentID,
	})
	if err != nil {
		return err
	}

	isGRPC := domgrpc.IsGRPCURL(req.URL) || req.Body.Mode == collection.BodyGRPC
	if isGRPC {
		if s.openGRPC == nil {
			return i18n.New("suporte a gRPC não está disponível neste servidor")
		}
		if s.files != nil {
			files, err := s.files.Resolve(ctx, req.Body)
			if err != nil {
				return err
			}
			prep.Spec.Files = files
		}
	}

	s.runs.Add(1)
	var (
		session socket
		grpcSes GRPCStream
		opened  *execution.Response
		method  = "WS"
	)
	if isGRPC {
		method = "gRPC"
		grpcSes, opened, err = s.openGRPC(ctx, prep.Spec)
		if err == nil {
			session = grpcSes
		}
	} else {
		session, opened, err = s.open(ctx, prep.Spec)
	}
	if err != nil {
		_ = control.Write(ctx, dto.WSServerFrame{Type: "error", Error: opened.Error, Response: opened})
		if !isGRPC {
			s.runner.SaveCookies(ctx, prep)
		}
		if start.SaveHistory == nil || *start.SaveHistory {
			s.runner.RecordHistory(ctx, req, opened, method)
		}
		control.Close()
		return nil
	}
	defer session.Shutdown()
	if !isGRPC {
		s.runner.SaveCookies(ctx, prep)
	}

	conv := &conversation{response: opened}
	if err := control.Write(ctx, dto.WSServerFrame{Type: "open", Response: opened}); err != nil {
		return nil
	}
	if grpcSes != nil {
		if initMsg := grpcSes.InitialMessage(); initMsg != nil {
			conv.record(*initMsg)
			if err := control.Write(ctx, dto.WSServerFrame{Type: "message", Message: initMsg}); err != nil {
				return nil
			}
		}
	}

	var cancelRead context.CancelFunc
	var readerDone chan struct{}
	if grpcSes != nil {
		// Mantém a leitura do socket de controle num contexto próprio: cancelar
		// a leitura no coder/websocket aborta a conexão antes de entregar o
		// frame final "closed" com status gRPC e trailers.
		var readCtx context.Context
		readCtx, cancelRead = context.WithCancel(ctx)
		frames := make(chan dto.WSClientFrame)
		readerDone = make(chan struct{})
		go func() {
			defer close(readerDone)
			defer close(frames)
			for {
				frame, err := control.Read(readCtx)
				if err != nil {
					return
				}
				select {
				case frames <- frame:
				case <-readCtx.Done():
					return
				}
			}
		}()
		relayGRPC(ctx, control, grpcSes, conv, frames)
	} else {
		relay(ctx, control, session, conv)
	}

	summary := conv.summary(session.Duration())
	if grpcSes != nil {
		summary = grpcSes.Finish(summary)
	}
	_ = control.Write(context.WithoutCancel(ctx), dto.WSServerFrame{Type: "closed", Response: summary})
	// O histórico é gravado antes da despedida: fechar espera o outro lado
	// devolver o quadro de fechamento, e uma interface que já foi embora
	// deixaria a gravação esperando junto.
	if start.SaveHistory == nil || *start.SaveHistory {
		s.runner.RecordHistory(ctx, req, summary, method)
	}
	control.Close()
	if cancelRead != nil {
		cancelRead()
		<-readerDone
	}
	return nil
}

// conversation acumula o que passou pela sessão, para o resumo e o histórico. Os
// dois lados escrevem nela: quem lê do destino e quem lê da interface.
type conversation struct {
	mu       sync.Mutex
	response *execution.Response
	messages []execution.WSMessage
	total    int
	bytes    int64
	close    *execution.WSClose
}

// record conta a mensagem que passou, de qualquer um dos lados, e a guarda
// enquanto couber (maxStoredMessages): o total e o tamanho seguem
// contando depois disso.
func (c *conversation) record(m execution.WSMessage) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.total++
	c.bytes += int64(m.Size)
	if len(c.messages) < maxStoredMessages {
		c.messages = append(c.messages, m)
	}
}

// end anota como a sessão terminou.
func (c *conversation) end(closeInfo execution.WSClose) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// Vale a primeira despedida: as pontas seguintes só ecoam o que já acabou.
	if c.close == nil {
		c.close = &closeInfo
	}
}

// summary devolve o relato da sessão: a resposta do aperto de mão com o que
// passou por ela — as mensagens guardadas, o total, o tamanho, a duração e a
// despedida.
func (c *conversation) summary(duration float64) *execution.Response {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := *c.response
	out.Messages, out.MessageCount = c.messages, c.total
	out.Size, out.DurationMS, out.Close = c.bytes, duration, c.close
	return &out
}

// relay conecta as duas pontas em goroutines independentes. O contexto
// derivado é cancelado quando o destino encerra, interrompendo a leitura de
// controle (o resumo ainda é gravado no histórico).
func relay(ctx context.Context, control ConnControl, session socket, c *conversation) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()

	fromRemote := make(chan struct{})
	go func() {
		defer close(fromRemote)
		defer stop()
		for {
			m, err := session.Receive(ctx)
			if err != nil {
				c.end(httpclient.EndOfSessionIn(err, i18n.FromContext(ctx)))
				return
			}
			c.record(m)
			if err := control.Write(ctx, dto.WSServerFrame{Type: "message", Message: &m}); err != nil {
				return
			}
		}
	}()

	for {
		frame, err := control.Read(ctx)
		if err != nil {
			// A interface sumiu (aba fechada, página recarregada): a sessão vai
			// junto, senão a conexão com o destino ficaria órfã.
			c.end(execution.WSClose{Code: normalCloseCode, Reason: i18n.Tc(ctx, "encerrado por aqui")})
			_ = session.Close(normalCloseCode, "")
			break
		}

		switch frame.Type {
		case "send":
			m, err := sendOverSocket(ctx, session, frame)
			if err != nil {
				c.end(httpclient.EndOfSessionIn(err, i18n.FromContext(ctx)))
				_ = control.Write(ctx, dto.WSServerFrame{Type: "error", Error: i18n.Localize(err, i18n.FromContext(ctx))})
				stop()
			} else {
				c.record(m)
				if err := control.Write(ctx, dto.WSServerFrame{Type: "message", Message: &m}); err != nil {
					return
				}
			}
		case "end":
			if halfCloser, ok := session.(interface{ CloseSend() error }); ok {
				if err := halfCloser.CloseSend(); err != nil {
					_ = control.Write(ctx, dto.WSServerFrame{Type: "error", Error: i18n.Localize(err, i18n.FromContext(ctx))})
				}
			}
		case "close":
			code := frame.Code
			if code == 0 {
				code = normalCloseCode
			}
			c.end(execution.WSClose{Code: code, Reason: frame.Reason})
			_ = session.Close(code, frame.Reason)
		}

		select {
		case <-ctx.Done():
			<-fromRemote
			return
		default:
		}
	}
	// Cancelar antes de esperar: sem isso a goroutine ficaria parada num
	// Receive que nunca volta, e esta função nunca sairia.
	stop()
	<-fromRemote
}

// relayGRPC conduz uma sessão de streaming gRPC sem cancelar a leitura do
// socket de controle quando o servidor encerra o stream, permitindo enviar o
// frame final "closed" com status gRPC e trailers antes do fechamento.
func relayGRPC(ctx context.Context, control ConnControl, session GRPCStream, c *conversation, frames <-chan dto.WSClientFrame) {
	destCtx, stopDest := context.WithCancel(ctx)
	defer stopDest()

	fromRemote := make(chan struct{})
	go func() {
		defer close(fromRemote)
		for {
			m, err := session.Receive(destCtx)
			if err != nil {
				c.end(httpclient.EndOfSessionIn(err, i18n.FromContext(ctx)))
				return
			}
			c.record(m)
			if err := control.Write(ctx, dto.WSServerFrame{Type: "message", Message: &m}); err != nil {
				return
			}
		}
	}()

	for {
		select {
		case <-fromRemote:
			return
		default:
		}

		select {
		case <-fromRemote:
			return
		case frame, ok := <-frames:
			if !ok {
				c.end(execution.WSClose{Code: normalCloseCode, Reason: i18n.Tc(ctx, "encerrado por aqui")})
				_ = session.Close(normalCloseCode, "")
				stopDest()
				<-fromRemote
				return
			}
			switch frame.Type {
			case "send":
				m, err := sendOverSocket(destCtx, session, frame)
				if err != nil {
					c.end(httpclient.EndOfSessionIn(err, i18n.FromContext(ctx)))
					_ = control.Write(ctx, dto.WSServerFrame{Type: "error", Error: i18n.Localize(err, i18n.FromContext(ctx))})
					stopDest()
					<-fromRemote
					return
				}
				c.record(m)
				if err := control.Write(ctx, dto.WSServerFrame{Type: "message", Message: &m}); err != nil {
					stopDest()
					<-fromRemote
					return
				}
			case "end":
				if err := session.CloseSend(); err != nil {
					_ = control.Write(ctx, dto.WSServerFrame{Type: "error", Error: i18n.Localize(err, i18n.FromContext(ctx))})
				}
			case "close":
				code := frame.Code
				if code == 0 {
					code = normalCloseCode
				}
				c.end(execution.WSClose{Code: code, Reason: frame.Reason})
				_ = session.Close(code, frame.Reason)
				stopDest()
				<-fromRemote
				return
			}
		}
	}
}

// sendOverSocket manda ao destino o conteúdo de um `send`: o texto como
// veio, ou os bytes que ele diz em base64 quando a mensagem é binária.
func sendOverSocket(ctx context.Context, session socket, frame dto.WSClientFrame) (execution.WSMessage, error) {
	if !frame.Binary {
		return session.Send(ctx, frame.Data)
	}
	data, err := base64.StdEncoding.DecodeString(frame.Data)
	if err != nil {
		return execution.WSMessage{}, i18n.Errorf("conteúdo binário inválido: %v", err)
	}
	return session.SendBinary(ctx, data)
}

// firstFrame espera o `start` da interface.
//
// Quando a leitura falha — o prazo acabou, a mensagem não se lê, a interface
// sumiu —, a conexão já não serve: o transporte a derruba junto com a leitura.
// A recusa devolvida nesse caso diz o motivo a quem chama, mas não tem mais
// por onde ser contada à interface.
func firstFrame(ctx context.Context, control ConnControl) (dto.WSClientFrame, error) {
	deadlineCtx, cancel := context.WithTimeout(ctx, startTimeout)
	defer cancel()

	frame, err := control.Read(deadlineCtx)
	if err != nil {
		return frame, i18n.New("nada foi pedido nesta conexão")
	}
	if frame.Type != "start" {
		return frame, i18n.New("a primeira mensagem precisa ser um start")
	}
	return frame, nil
}
