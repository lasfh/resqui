package grpcclient

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/domain/execution"
	domgrpc "github.com/lasfh/resqui/internal/domain/grpc"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// StreamSession adapta um stream gRPC (server, client ou bidirecional) à
// mesma conversa em tempo real usada pelo WebSocket no Resqui.
type StreamSession struct {
	conn       *grpc.ClientConn
	stream     grpc.ClientStream
	cancel     context.CancelFunc
	methodDesc protoreflect.MethodDescriptor
	service    string
	method     string
	streamType string
	started    time.Time

	mu        sync.Mutex
	seq       int
	finalCode codes.Code
	finalMsg  string
	initial   *execution.WSMessage
	closed    bool
}

// OpenStream abre uma sessão gRPC interativa (server/client/bidi streaming).
// Em server streaming, envia automaticamente o payload inicial e faz CloseSend.
func (c *Client) OpenStream(ctx context.Context, spec httpclient.Spec) (*StreamSession, *execution.Response, error) {
	started := time.Now()
	prep, err := c.tr.PrepareGRPC(ctx, spec)
	if err != nil {
		resp := &execution.Response{Error: i18n.Localize(err, i18n.FromContext(ctx)), Request: prep.Sent, DurationMS: millis(time.Since(started))}
		return nil, resp, err
	}

	conn, err := c.dial(prep.Target, prep.UseTLS, prep.Options)
	if err != nil {
		resp := &execution.Response{Error: i18n.Localize(err, i18n.FromContext(ctx)), Request: prep.Sent, DurationMS: millis(time.Since(started))}
		return nil, resp, err
	}

	streamCtx, cancel := context.WithCancel(ctx)
	outMD := metadataFromHeaders(prep.Metadata)
	outCtx := metadata.NewOutgoingContext(streamCtx, outMD)
	methodDesc, err := resolveMethod(streamCtx, conn, outCtx, prep)
	if err != nil {
		cancel()
		_ = conn.Close()
		resp := &execution.Response{Error: i18n.Localize(err, i18n.FromContext(ctx)), Request: prep.Sent, DurationMS: millis(time.Since(started))}
		return nil, resp, err
	}

	streamType := domgrpc.StreamTypeFor(methodDesc.IsStreamingClient(), methodDesc.IsStreamingServer())
	fullMethod := "/" + prep.Service + "/" + prep.Method
	cs, err := conn.NewStream(outCtx, &grpc.StreamDesc{
		StreamName:    prep.Method,
		ServerStreams: methodDesc.IsStreamingServer(),
		ClientStreams: methodDesc.IsStreamingClient(),
	}, fullMethod)
	if err != nil {
		cancel()
		_ = conn.Close()
		resp := transportErrorResponse(prep, streamType, err, started, &execution.Network{
			HTTPVersion:   "gRPC / HTTP/2",
			RemoteAddress: prep.Target,
		})
		return nil, resp, err
	}

	sess := &StreamSession{
		conn:       conn,
		stream:     cs,
		cancel:     cancel,
		methodDesc: methodDesc,
		service:    prep.Service,
		method:     prep.Method,
		streamType: streamType,
		started:    started,
		finalCode:  codes.OK,
	}

	// Em server streaming, envia o payload inicial e encerra o lado do cliente.
	if !methodDesc.IsStreamingClient() && methodDesc.IsStreamingServer() {
		msg, sendErr := sess.Send(streamCtx, prep.Payload)
		if sendErr != nil {
			sess.Shutdown()
			resp := transportErrorResponse(prep, streamType, sendErr, started, &execution.Network{
				HTTPVersion:   "gRPC / HTTP/2",
				RemoteAddress: prep.Target,
			})
			return nil, resp, sendErr
		}
		sess.initial = &msg
		_ = cs.CloseSend()
	}

	opened := &execution.Response{
		Status:      200,
		StatusText:  "OK",
		Headers:     map[string][]string{},
		ContentType: "application/json",
		WebSocket:   true,
		Request:     prep.Sent,
		Network: &execution.Network{
			HTTPVersion:   "gRPC / HTTP/2",
			RemoteAddress: prep.Target,
		},
		GRPC: &execution.GRPCResponse{
			Code:       int(codes.OK),
			CodeName:   codes.OK.String(),
			Service:    prep.Service,
			Method:     prep.Method,
			StreamType: streamType,
		},
	}
	return sess, opened, nil
}

// InitialMessage devolve a mensagem enviada automaticamente em server streaming.
func (s *StreamSession) InitialMessage() *execution.WSMessage {
	return s.initial
}

func (s *StreamSession) nextIndex() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	return s.seq
}

// Receive lê a próxima mensagem do servidor ou encerra ao atingir EOF/erro.
func (s *StreamSession) Receive(_ context.Context) (execution.WSMessage, error) {
	msg := dynamicpb.NewMessage(s.methodDesc.Output())
	err := s.stream.RecvMsg(msg)
	if err != nil {
		s.mu.Lock()
		if errors.Is(err, io.EOF) {
			s.finalCode = codes.OK
			s.finalMsg = ""
		} else if st, ok := status.FromError(err); ok {
			s.finalCode = st.Code()
			s.finalMsg = st.Message()
		} else {
			s.finalCode = codes.Unknown
			s.finalMsg = err.Error()
		}
		s.mu.Unlock()
		return execution.WSMessage{}, err
	}
	txt, err := marshalProtoJSON(msg)
	if err != nil {
		return execution.WSMessage{}, err
	}
	return execution.WSMessage{
		Index:     s.nextIndex(),
		Direction: execution.WSReceived,
		Data:      txt,
		Size:      len(txt),
		ElapsedMS: millis(time.Since(s.started)),
	}, nil
}

// Send converte texto JSON em mensagem protobuf dinâmica e envia no stream.
func (s *StreamSession) Send(_ context.Context, text string) (execution.WSMessage, error) {
	msg := dynamicpb.NewMessage(s.methodDesc.Input())
	if err := unmarshalPayload(text, msg); err != nil {
		return execution.WSMessage{}, err
	}
	if err := s.stream.SendMsg(msg); err != nil {
		return execution.WSMessage{}, err
	}
	body := strings.TrimSpace(text)
	if body == "" {
		body = "{}"
	}
	return execution.WSMessage{
		Index:     s.nextIndex(),
		Direction: execution.WSSent,
		Data:      body,
		Size:      len(body),
		ElapsedMS: millis(time.Since(s.started)),
	}, nil
}

// SendBinary trata payloads binários como texto JSON UTF-8.
func (s *StreamSession) SendBinary(ctx context.Context, data []byte) (execution.WSMessage, error) {
	return s.Send(ctx, string(data))
}

// CloseSend realiza half-close do lado do cliente (CloseSend).
func (s *StreamSession) CloseSend() error {
	return s.stream.CloseSend()
}

// Close encerra o lado de envio e cancela o contexto da chamada gRPC.
func (s *StreamSession) Close(_ int, _ string) error {
	_ = s.stream.CloseSend()
	s.cancel()
	return nil
}

// Shutdown fecha o contexto e a conexão subjacente com segurança contra dupla chamada.
func (s *StreamSession) Shutdown() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.mu.Unlock()
	s.cancel()
	_ = s.conn.Close()
}

// Duration retorna o tempo decorrido desde a abertura da sessão em milissegundos.
func (s *StreamSession) Duration() float64 {
	return millis(time.Since(s.started))
}

// Finish preenche headers, trailers e código gRPC finais no resumo da sessão.
func (s *StreamSession) Finish(base *execution.Response) *execution.Response {
	if base == nil {
		return nil
	}
	out := *base
	hdr, _ := s.stream.Header()
	if len(hdr) > 0 {
		out.Headers = headersFromMetadata(hdr)
	}
	s.mu.Lock()
	code, msg := s.finalCode, s.finalMsg
	s.mu.Unlock()
	out.Status = domgrpc.HTTPStatusForCode(int(code))
	out.StatusText = code.String()
	out.GRPC = &execution.GRPCResponse{
		Code:       int(code),
		CodeName:   code.String(),
		Message:    msg,
		Service:    s.service,
		Method:     s.method,
		StreamType: s.streamType,
		Trailers:   headersFromMetadata(s.stream.Trailer()),
	}
	return &out
}
