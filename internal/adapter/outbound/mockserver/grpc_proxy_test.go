package mockserver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bufbuild/protocompile"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/reflection"
	rpb "google.golang.org/grpc/reflection/grpc_reflection_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
)

const mockserverEchoProto = `syntax = "proto3";
package mockserver.echo;

message EchoRequest {
  string message = 1;
  bool fail_not_found = 2;
}

message EchoResponse {
  string message = 1;
  string meta = 2;
}

service EchoService {
  rpc UnaryEcho(EchoRequest) returns (EchoResponse);
  rpc ServerStream(EchoRequest) returns (stream EchoResponse);
  rpc ClientStream(stream EchoRequest) returns (EchoResponse);
  rpc BidiStream(stream EchoRequest) returns (stream EchoResponse);
}
`

func compileMockserverEcho(t *testing.T) (protoreflect.ServiceDescriptor, protoreflect.MessageDescriptor, protoreflect.MessageDescriptor) {
	t.Helper()
	compiler := protocompile.Compiler{
		Resolver: protocompile.WithStandardImports(&protocompile.SourceResolver{
			Accessor: protocompile.SourceAccessorFromMap(map[string]string{
				"mockserver_echo.proto": mockserverEchoProto,
			}),
		}),
	}
	files, err := compiler.Compile(t.Context(), "mockserver_echo.proto")
	if err != nil {
		t.Fatalf("compilar proto: %v", err)
	}
	fd := files[0]
	// Registra uma vez para que reflection.Register encontre o descritor.
	if _, findErr := protoregistry.GlobalFiles.FindFileByPath(fd.Path()); findErr != nil {
		if err := protoregistry.GlobalFiles.RegisterFile(fd); err != nil {
			t.Fatalf("registrar proto: %v", err)
		}
	}
	return fd.Services().ByName("EchoService"), fd.Messages().ByName("EchoRequest"), fd.Messages().ByName("EchoResponse")
}

// dualTransport replica o comportamento de transporteDoServico em containerservice.
type dualTransport struct {
	http1 *http.Transport
	h2c   *http.Transport
}

func newDualTransport(target string) *dualTransport {
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", target)
	}
	var p1 http.Protocols
	p1.SetHTTP1(true)
	var p2 http.Protocols
	p2.SetUnencryptedHTTP2(true)
	return &dualTransport{
		http1: &http.Transport{DialContext: dial, Protocols: &p1, DisableCompression: true},
		h2c:   &http.Transport{DialContext: dial, Protocols: &p2, DisableCompression: true},
	}
}

func (dt *dualTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if isGRPCContentType(req.Header.Get("Content-Type")) {
		return dt.h2c.RoundTrip(req)
	}
	return dt.http1.RoundTrip(req)
}

func (dt *dualTransport) CloseIdleConnections() {
	dt.http1.CloseIdleConnections()
	dt.h2c.CloseIdleConnections()
}

// fakeGRPCServices implementa Services para o teste integrado do proxy gRPC.
type fakeGRPCServices struct {
	list    []PortService
	targets map[string]string
	errs    map[string]error

	mu         sync.Mutex
	transports map[string]*dualTransport
	lines      []consoleLine
}

func newFakeGRPCServices(t *testing.T, list ...PortService) *fakeGRPCServices {
	f := &fakeGRPCServices{
		list:       list,
		targets:    make(map[string]string),
		errs:       make(map[string]error),
		transports: make(map[string]*dualTransport),
	}
	t.Cleanup(func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, tr := range f.transports {
			tr.CloseIdleConnections()
		}
	})
	return f
}

func (f *fakeGRPCServices) List(context.Context, string) ([]PortService, error) {
	return f.list, nil
}

func (f *fakeGRPCServices) Connect(_ context.Context, id string) (*Connection, error) {
	if err := f.errs[id]; err != nil {
		return nil, err
	}
	f.mu.Lock()
	tr := f.transports[id]
	if tr == nil {
		tr = newDualTransport(f.targets[id])
		f.transports[id] = tr
	}
	f.mu.Unlock()
	return &Connection{
		Transport: tr,
		Record: func(method, path string, status int, _ time.Duration, bytes int64) {
			f.mu.Lock()
			f.lines = append(f.lines, consoleLine{method, path, status, bytes})
			f.mu.Unlock()
		},
	}, nil
}

func (f *fakeGRPCServices) records() []consoleLine {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]consoleLine, len(f.lines))
	copy(out, f.lines)
	return out
}

type echoGRPCServer struct {
	reqDesc  protoreflect.MessageDescriptor
	respDesc protoreflect.MessageDescriptor
	// releaseSecondItem segura o envio do segundo item no ServerStream até o
	// cliente confirmar que já recebeu o primeiro (prova flush imediato).
	releaseSecondItem chan struct{}
}

func (s *echoGRPCServer) newResp(msg, meta string) *dynamicpb.Message {
	m := dynamicpb.NewMessage(s.respDesc)
	m.Set(s.respDesc.Fields().ByName("message"), protoreflect.ValueOfString(msg))
	m.Set(s.respDesc.Fields().ByName("meta"), protoreflect.ValueOfString(meta))
	return m
}

func (s *echoGRPCServer) registerOn(srv *grpc.Server) {
	desc := grpc.ServiceDesc{
		ServiceName: "mockserver.echo.EchoService",
		HandlerType: (*any)(nil),
		Methods: []grpc.MethodDesc{
			{
				MethodName: "UnaryEcho",
				Handler: func(_ any, ctx context.Context, dec func(any) error, _ grpc.UnaryServerInterceptor) (any, error) {
					req := dynamicpb.NewMessage(s.reqDesc)
					if err := dec(req); err != nil {
						return nil, err
					}
					if req.Get(s.reqDesc.Fields().ByName("fail_not_found")).Bool() {
						return nil, status.Error(codes.NotFound, "item ausente")
					}
					var meta string
					if md, ok := metadata.FromIncomingContext(ctx); ok {
						if vals := md.Get("x-cliente"); len(vals) > 0 {
							meta = vals[0]
						}
					}
					if err := grpc.SendHeader(ctx, metadata.Pairs("x-srv-header", "cabecalho-ok")); err != nil {
						return nil, err
					}
					if err := grpc.SetTrailer(ctx, metadata.Pairs("x-srv-trailer", "rodape-ok")); err != nil {
						return nil, err
					}
					msg := req.Get(s.reqDesc.Fields().ByName("message")).String()
					return s.newResp("eco:"+msg, meta), nil
				},
			},
		},
		Streams: []grpc.StreamDesc{
			{
				StreamName:    "ServerStream",
				ServerStreams: true,
				Handler: func(_ any, stream grpc.ServerStream) error {
					req := dynamicpb.NewMessage(s.reqDesc)
					if err := stream.RecvMsg(req); err != nil {
						return err
					}
					msg := req.Get(s.reqDesc.Fields().ByName("message")).String()
					for i := 1; i <= 3; i++ {
						if i == 2 {
							select {
							case <-s.releaseSecondItem:
							case <-stream.Context().Done():
								return stream.Context().Err()
							}
						}
						if err := stream.SendMsg(s.newResp(fmt.Sprintf("%s#%d", msg, i), "")); err != nil {
							return err
						}
					}
					return nil
				},
			},
			{
				StreamName:    "ClientStream",
				ClientStreams: true,
				Handler: func(_ any, stream grpc.ServerStream) error {
					var parts []string
					for {
						req := dynamicpb.NewMessage(s.reqDesc)
						err := stream.RecvMsg(req)
						if errors.Is(err, io.EOF) {
							return stream.SendMsg(s.newResp(strings.Join(parts, ","), ""))
						}
						if err != nil {
							return err
						}
						parts = append(parts, req.Get(s.reqDesc.Fields().ByName("message")).String())
					}
				},
			},
			{
				StreamName:    "BidiStream",
				ClientStreams: true,
				ServerStreams: true,
				Handler: func(_ any, stream grpc.ServerStream) error {
					for {
						req := dynamicpb.NewMessage(s.reqDesc)
						err := stream.RecvMsg(req)
						if errors.Is(err, io.EOF) {
							return nil
						}
						if err != nil {
							return err
						}
						msg := req.Get(s.reqDesc.Fields().ByName("message")).String()
						if err := stream.SendMsg(s.newResp("bidi:"+msg, "")); err != nil {
							return err
						}
					}
				},
			},
		},
	}
	srv.RegisterService(&desc, struct{}{})
}

func TestGRPCProxyOnMockPort(t *testing.T) {
	_, reqDesc, respDesc := compileMockserverEcho(t)

	echoSrv := &echoGRPCServer{
		reqDesc:           reqDesc,
		respDesc:          respDesc,
		releaseSecondItem: make(chan struct{}),
	}
	grpcLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("ouvir gRPC: %v", err)
	}
	grpcSrv := grpc.NewServer()
	echoSrv.registerOn(grpcSrv)
	reflection.Register(grpcSrv)
	go func() { _ = grpcSrv.Serve(grpcLn) }()
	t.Cleanup(grpcSrv.Stop)

	httpSrv := startDevServer(t, "api-http")

	svcs := newFakeGRPCServices(t,
		PortService{ID: "svc-grpc", Name: "echo-grpc", Prefix: "/"},
		PortService{ID: "svc-http", Name: "api-http", Prefix: "/http"},
		PortService{ID: "svc-down", Name: "fora-do-ar", Prefix: "/down"},
	)
	svcs.targets["svc-grpc"] = grpcLn.Addr().String()
	svcs.targets["svc-http"] = httpSrv.srv.Listener.Addr().String()
	svcs.errs["svc-down"] = &ServiceError{
		Status:  http.StatusServiceUnavailable,
		Message: func(i18n.Locale) string { return "serviço indisponível: compilação falhou" },
	}

	routes := []Route{
		{
			Method: http.MethodGet,
			Path:   "/saude",
			Mocks: []dommock.Mock{
				{Name: "ok", Status: http.StatusOK, ContentType: "application/json", Body: `{"ok":true}`},
			},
		},
	}

	m := NewManager("127.0.0.1", func(context.Context, string) ([]Route, error) {
		return routes, nil
	}, slog.New(slog.DiscardHandler))
	m.UseServices(svcs)
	t.Cleanup(m.Close)

	port := freePort(t)
	if err := m.Apply(dommock.MockConfig{CollectionID: "col-grpc", Enabled: true, Port: port}); err != nil {
		t.Fatalf("subir mock server: %v", err)
	}
	addr := fmt.Sprintf("127.0.0.1:%d", port)

	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("conectar gRPC via mock port: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	newReq := func(msg string, fail bool) *dynamicpb.Message {
		msgPB := dynamicpb.NewMessage(reqDesc)
		msgPB.Set(reqDesc.Fields().ByName("message"), protoreflect.ValueOfString(msg))
		msgPB.Set(reqDesc.Fields().ByName("fail_not_found"), protoreflect.ValueOfBool(fail))
		return msgPB
	}

	t.Run("reflection v1 lista servico", func(t *testing.T) {
		rc := rpb.NewServerReflectionClient(conn)
		stream, err := rc.ServerReflectionInfo(ctx)
		if err != nil {
			t.Fatalf("abrir reflection: %v", err)
		}
		if err := stream.Send(&rpb.ServerReflectionRequest{
			MessageRequest: &rpb.ServerReflectionRequest_ListServices{ListServices: ""},
		}); err != nil {
			t.Fatalf("enviar list_services: %v", err)
		}
		resp, err := stream.Recv()
		if err != nil {
			t.Fatalf("receber list_services: %v", err)
		}
		_ = stream.CloseSend()
		var found bool
		for _, item := range resp.GetListServicesResponse().GetService() {
			if item.GetName() == "mockserver.echo.EchoService" {
				found = true
			}
		}
		if !found {
			t.Fatalf("reflection não listou mockserver.echo.EchoService: %v", resp)
		}
	})

	t.Run("unary eco com metadata, header e trailer", func(t *testing.T) {
		var hdr, trl metadata.MD
		resp := dynamicpb.NewMessage(respDesc)
		callCtx := metadata.NewOutgoingContext(ctx, metadata.Pairs("x-cliente", "resqui"))
		err := conn.Invoke(callCtx, "/mockserver.echo.EchoService/UnaryEcho", newReq("ola", false), resp, grpc.Header(&hdr), grpc.Trailer(&trl))
		if err != nil {
			t.Fatalf("UnaryEcho: %v", err)
		}
		if got := resp.Get(respDesc.Fields().ByName("message")).String(); got != "eco:ola" {
			t.Errorf("message = %q, esperado eco:ola", got)
		}
		if got := resp.Get(respDesc.Fields().ByName("meta")).String(); got != "resqui" {
			t.Errorf("meta = %q, esperado resqui", got)
		}
		if got := hdr.Get("x-srv-header"); len(got) != 1 || got[0] != "cabecalho-ok" {
			t.Errorf("header x-srv-header = %v, esperado [cabecalho-ok]", got)
		}
		if got := hdr.Get("x-resqui-mock"); len(got) != 1 || got[0] != "echo-grpc" {
			t.Errorf("header x-resqui-mock = %v, esperado [echo-grpc]", got)
		}
		if got := trl.Get("x-srv-trailer"); len(got) != 1 || got[0] != "rodape-ok" {
			t.Errorf("trailer x-srv-trailer = %v, esperado [rodape-ok]", got)
		}
	})

	t.Run("unary erro trailers-only preserva status", func(t *testing.T) {
		resp := dynamicpb.NewMessage(respDesc)
		err := conn.Invoke(ctx, "/mockserver.echo.EchoService/UnaryEcho", newReq("x", true), resp)
		st := status.Convert(err)
		if st.Code() != codes.NotFound || st.Message() != "item ausente" {
			t.Fatalf("status = (%v, %q), esperado (NotFound, item ausente)", st.Code(), st.Message())
		}
	})

	t.Run("server stream descarrega antes do EOF", func(t *testing.T) {
		stream, err := conn.NewStream(ctx, &grpc.StreamDesc{ServerStreams: true}, "/mockserver.echo.EchoService/ServerStream")
		if err != nil {
			t.Fatalf("abrir ServerStream: %v", err)
		}
		if err := stream.SendMsg(newReq("evt", false)); err != nil {
			t.Fatalf("enviar: %v", err)
		}
		if err := stream.CloseSend(); err != nil {
			t.Fatalf("CloseSend: %v", err)
		}
		// Recebe o primeiro item ANTES de liberar o segundo no servidor.
		first := dynamicpb.NewMessage(respDesc)
		if err := stream.RecvMsg(first); err != nil {
			t.Fatalf("receber primeiro item: %v", err)
		}
		if got := first.Get(respDesc.Fields().ByName("message")).String(); got != "evt#1" {
			t.Fatalf("primeiro = %q, esperado evt#1", got)
		}
		close(echoSrv.releaseSecondItem)

		all := []string{"evt#1"}
		for {
			item := dynamicpb.NewMessage(respDesc)
			err := stream.RecvMsg(item)
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				t.Fatalf("receber item: %v", err)
			}
			all = append(all, item.Get(respDesc.Fields().ByName("message")).String())
		}
		if got := strings.Join(all, ","); got != "evt#1,evt#2,evt#3" {
			t.Fatalf("stream = %q, esperado evt#1,evt#2,evt#3", got)
		}
	})

	t.Run("client stream envia multiplos e recebe resumo", func(t *testing.T) {
		stream, err := conn.NewStream(ctx, &grpc.StreamDesc{ClientStreams: true}, "/mockserver.echo.EchoService/ClientStream")
		if err != nil {
			t.Fatalf("abrir ClientStream: %v", err)
		}
		for _, v := range []string{"um", "dois", "tres"} {
			if err := stream.SendMsg(newReq(v, false)); err != nil {
				t.Fatalf("enviar %q: %v", v, err)
			}
		}
		if err := stream.CloseSend(); err != nil {
			t.Fatalf("CloseSend: %v", err)
		}
		resp := dynamicpb.NewMessage(respDesc)
		if err := stream.RecvMsg(resp); err != nil {
			t.Fatalf("receber resposta: %v", err)
		}
		if got := resp.Get(respDesc.Fields().ByName("message")).String(); got != "um,dois,tres" {
			t.Fatalf("message = %q, esperado um,dois,tres", got)
		}
	})

	t.Run("bidi stream ping-pong sem deadlock", func(t *testing.T) {
		stream, err := conn.NewStream(ctx, &grpc.StreamDesc{ClientStreams: true, ServerStreams: true}, "/mockserver.echo.EchoService/BidiStream")
		if err != nil {
			t.Fatalf("abrir BidiStream: %v", err)
		}
		for _, v := range []string{"ping1", "ping2"} {
			if err := stream.SendMsg(newReq(v, false)); err != nil {
				t.Fatalf("enviar %q: %v", v, err)
			}
			resp := dynamicpb.NewMessage(respDesc)
			if err := stream.RecvMsg(resp); err != nil {
				t.Fatalf("receber eco de %q: %v", v, err)
			}
			if got := resp.Get(respDesc.Fields().ByName("message")).String(); got != "bidi:"+v {
				t.Fatalf("eco = %q, esperado bidi:%s", got, v)
			}
		}
		if err := stream.CloseSend(); err != nil {
			t.Fatalf("CloseSend: %v", err)
		}
		end := dynamicpb.NewMessage(respDesc)
		if err := stream.RecvMsg(end); !errors.Is(err, io.EOF) {
			t.Fatalf("esperado EOF, obteve: %v", err)
		}
	})

	t.Run("erro de conectar vira status grpc com acentos", func(t *testing.T) {
		resp := dynamicpb.NewMessage(respDesc)
		err := conn.Invoke(ctx, "/down/Qualquer", newReq("x", false), resp)
		st := status.Convert(err)
		if st.Code() != codes.Unavailable {
			t.Fatalf("code = %v, esperado Unavailable", st.Code())
		}
		if st.Message() != "serviço indisponível: compilação falhou" {
			t.Fatalf("message = %q, esperado acentos preservados", st.Message())
		}
	})

	t.Run("grpc sem rota nem servico retorna Unimplemented", func(t *testing.T) {
		emptySvcs := newFakeGRPCServices(t)
		mEmpty := NewManager("127.0.0.1", func(context.Context, string) ([]Route, error) {
			return nil, nil
		}, slog.New(slog.DiscardHandler))
		mEmpty.UseServices(emptySvcs)
		t.Cleanup(mEmpty.Close)
		p := freePort(t)
		if err := mEmpty.Apply(dommock.MockConfig{CollectionID: "col-vazia", Enabled: true, Port: p}); err != nil {
			t.Fatalf("subir mock vazio: %v", err)
		}
		c2, err := grpc.NewClient(fmt.Sprintf("127.0.0.1:%d", p), grpc.WithTransportCredentials(insecure.NewCredentials()))
		if err != nil {
			t.Fatalf("conectar mock vazio: %v", err)
		}
		defer c2.Close()
		resp := dynamicpb.NewMessage(respDesc)
		err = c2.Invoke(ctx, "/inexistente.Svc/Metodo", newReq("x", false), resp)
		st := status.Convert(err)
		if st.Code() != codes.Unimplemented {
			t.Fatalf("code = %v, esperado Unimplemented (msg=%q)", st.Code(), st.Message())
		}
	})

	t.Run("http1 mock e servico coexistem com grpc na mesma porta", func(t *testing.T) {
		respMock, err := http.Get("http://" + addr + "/saude")
		if err != nil {
			t.Fatalf("GET /saude: %v", err)
		}
		mockBody, _ := io.ReadAll(respMock.Body)
		_ = respMock.Body.Close()
		if respMock.StatusCode != http.StatusOK || !strings.Contains(string(mockBody), `"ok":true`) {
			t.Fatalf("/saude = (%d, %q)", respMock.StatusCode, mockBody)
		}

		respSvc, err := http.Get("http://" + addr + "/http/eco")
		if err != nil {
			t.Fatalf("GET /http/eco: %v", err)
		}
		_, _ = io.ReadAll(respSvc.Body)
		_ = respSvc.Body.Close()
		if respSvc.StatusCode != http.StatusOK {
			t.Fatalf("/http/eco status = %d", respSvc.StatusCode)
		}
	})

	t.Run("console registra chamadas grpc", func(t *testing.T) {
		var foundUnary bool
		for _, l := range svcs.records() {
			if l.method == http.MethodPost && l.path == "/mockserver.echo.EchoService/UnaryEcho" {
				foundUnary = true
			}
		}
		if !foundUnary {
			t.Fatalf("console não registrou UnaryEcho: %+v", svcs.records())
		}
	})
}

type delayedEOFBody struct {
	delay time.Duration
}

func (b delayedEOFBody) Read([]byte) (int, error) {
	time.Sleep(b.delay)
	return 0, io.EOF
}

func (delayedEOFBody) Close() error { return nil }

type staticRoundTripper func(*http.Request) (*http.Response, error)

func (f staticRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type fixedTransportServices struct {
	list []PortService
	tr   http.RoundTripper
}

func (f fixedTransportServices) List(context.Context, string) ([]PortService, error) {
	return f.list, nil
}

func (f fixedTransportServices) Connect(context.Context, string) (*Connection, error) {
	return &Connection{Transport: f.tr}, nil
}

// Regressão: quando o serviço responde gRPC Trailers-Only (erro imediato com
// grpc-status nos headers iniciais), o timer de FlushInterval=-1 do
// ReverseProxy não pode forçar o flush antes do EOF do corpo vazio.
func TestGRPCProxyTrailersOnlyDoesNotFlushEarly(t *testing.T) {
	_, reqDesc, respDesc := compileMockserverEcho(t)

	m := NewManager("127.0.0.1", func(context.Context, string) ([]Route, error) {
		return nil, nil
	}, slog.New(slog.DiscardHandler))
	m.UseServices(fixedTransportServices{
		list: []PortService{{ID: "svc-tr", Name: "echo-tr", Prefix: "/", Port: 8080}},
		tr: staticRoundTripper(func(*http.Request) (*http.Response, error) {
			h := make(http.Header)
			h.Set("Content-Type", "application/grpc")
			h.Set("Grpc-Status", "5") // NotFound
			h.Set("Grpc-Message", "item ausente")
			return &http.Response{
				StatusCode:    http.StatusOK,
				Header:        h,
				Body:          delayedEOFBody{delay: 25 * time.Millisecond},
				ContentLength: -1,
			}, nil
		}),
	})
	t.Cleanup(m.Close)

	port := freePort(t)
	if err := m.Apply(dommock.MockConfig{CollectionID: "col-tr", Enabled: true, Port: port}); err != nil {
		t.Fatalf("subir mock: %v", err)
	}

	conn, err := grpc.NewClient(fmt.Sprintf("127.0.0.1:%d", port), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("conectar mock: %v", err)
	}
	defer conn.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	req := dynamicpb.NewMessage(reqDesc)
	req.Set(reqDesc.Fields().ByName("message"), protoreflect.ValueOfString("x"))
	resp := dynamicpb.NewMessage(respDesc)

	err = conn.Invoke(ctx, "/mockserver.echo.EchoService/UnaryEcho", req, resp)
	st := status.Convert(err)
	if st.Code() != codes.NotFound || st.Message() != "item ausente" {
		t.Fatalf("status = (%v, %q), esperado (NotFound, item ausente)", st.Code(), st.Message())
	}
}
