package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/bufbuild/protocompile"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/reflection"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/dynamicpb"

	httpdto "github.com/lasfh/resqui/internal/adapter/inbound/http/dto"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
	domgrpc "github.com/lasfh/resqui/internal/domain/grpc"
)

const testGRPCServerProto = `syntax = "proto3";
package integracao.echo;

message EchoRequest {
  string message = 1;
  bool fail_not_found = 2;
}

message EchoResponse {
  string message = 1;
  string auth = 2;
}

service EchoService {
  rpc UnaryEcho(EchoRequest) returns (EchoResponse);
  rpc ServerStream(EchoRequest) returns (stream EchoResponse);
  rpc ClientStream(stream EchoRequest) returns (EchoResponse);
  rpc BidiStream(stream EchoRequest) returns (stream EchoResponse);
}
`

func startTestGRPCServer(t *testing.T) string {
	t.Helper()
	compiler := protocompile.Compiler{
		Resolver: protocompile.WithStandardImports(&protocompile.SourceResolver{
			Accessor: protocompile.SourceAccessorFromMap(map[string]string{
				"integracao_echo.proto": testGRPCServerProto,
			}),
		}),
	}
	files, err := compiler.Compile(t.Context(), "integracao_echo.proto")
	if err != nil {
		t.Fatalf("compilar proto de teste: %v", err)
	}
	fd := files[0]
	if _, findErr := protoregistry.GlobalFiles.FindFileByPath(fd.Path()); findErr != nil {
		_ = protoregistry.GlobalFiles.RegisterFile(fd)
	}
	reqDesc := fd.Messages().ByName("EchoRequest")
	respDesc := fd.Messages().ByName("EchoResponse")

	makeResp := func(msg, auth string) *dynamicpb.Message {
		m := dynamicpb.NewMessage(respDesc)
		m.Set(respDesc.Fields().ByName("message"), protoreflect.ValueOfString(msg))
		m.Set(respDesc.Fields().ByName("auth"), protoreflect.ValueOfString(auth))
		return m
	}
	readAuth := func(ctx context.Context) string {
		if md, ok := metadata.FromIncomingContext(ctx); ok {
			if vals := md.Get("authorization"); len(vals) > 0 {
				return vals[0]
			}
		}
		return ""
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen grpc: %v", err)
	}
	srv := grpc.NewServer()
	srv.RegisterService(&grpc.ServiceDesc{
		ServiceName: "integracao.echo.EchoService",
		HandlerType: (*any)(nil),
		Methods: []grpc.MethodDesc{
			{
				MethodName: "UnaryEcho",
				Handler: func(_ any, ctx context.Context, dec func(any) error, _ grpc.UnaryServerInterceptor) (any, error) {
					req := dynamicpb.NewMessage(reqDesc)
					if err := dec(req); err != nil {
						return nil, err
					}
					if req.Get(reqDesc.Fields().ByName("fail_not_found")).Bool() {
						_ = grpc.SetTrailer(ctx, metadata.Pairs("x-err", "missing"))
						return nil, status.Error(codes.NotFound, "nao achou")
					}
					_ = grpc.SetTrailer(ctx, metadata.Pairs("x-trailer", "ok"))
					return makeResp(req.Get(reqDesc.Fields().ByName("message")).String(), readAuth(ctx)), nil
				},
			},
		},
		Streams: []grpc.StreamDesc{
			{
				StreamName:    "ServerStream",
				ServerStreams: true,
				Handler: func(_ any, stream grpc.ServerStream) error {
					req := dynamicpb.NewMessage(reqDesc)
					if err := stream.RecvMsg(req); err != nil {
						return err
					}
					base := req.Get(reqDesc.Fields().ByName("message")).String()
					for _, sfx := range []string{"-a", "-b"} {
						if err := stream.SendMsg(makeResp(base+sfx, readAuth(stream.Context()))); err != nil {
							return err
						}
					}
					stream.SetTrailer(metadata.Pairs("x-srv", "done"))
					return nil
				},
			},
			{
				StreamName:    "ClientStream",
				ClientStreams: true,
				Handler: func(_ any, stream grpc.ServerStream) error {
					var parts []string
					for {
						req := dynamicpb.NewMessage(reqDesc)
						err := stream.RecvMsg(req)
						if errors.Is(err, io.EOF) {
							break
						}
						if err != nil {
							return err
						}
						parts = append(parts, req.Get(reqDesc.Fields().ByName("message")).String())
					}
					stream.SetTrailer(metadata.Pairs("x-cli", "done"))
					return stream.SendMsg(makeResp(strings.Join(parts, "+"), readAuth(stream.Context())))
				},
			},
			{
				StreamName:    "BidiStream",
				ClientStreams: true,
				ServerStreams: true,
				Handler: func(_ any, stream grpc.ServerStream) error {
					for {
						req := dynamicpb.NewMessage(reqDesc)
						err := stream.RecvMsg(req)
						if errors.Is(err, io.EOF) {
							stream.SetTrailer(metadata.Pairs("x-bidi", "done"))
							return nil
						}
						if err != nil {
							return err
						}
						if err := stream.SendMsg(makeResp("eco:"+req.Get(reqDesc.Fields().ByName("message")).String(), readAuth(stream.Context()))); err != nil {
							return err
						}
					}
				},
			},
		},
	}, struct{}{})
	reflection.Register(srv)
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(srv.Stop)
	return "grpc://" + ln.Addr().String()
}

func TestGRPCIntegrationReflectionProtoUnaryAndStreaming(t *testing.T) {
	t.Parallel()
	target := startTestGRPCServer(t)
	h := newHarness(t)

	// 1. Server Reflection via POST /api/grpc/reflect.
	var refl httpdto.GRPCReflectResponse
	code := h.do(http.MethodPost, "/api/grpc/reflect", map[string]any{
		"request": map[string]any{"url": target},
	}, &refl)
	if code != http.StatusOK || refl.Source != domgrpc.SourceReflection {
		t.Fatalf("reflection = %d %+v", code, refl)
	}
	if len(refl.Services) == 0 || refl.Services[0].Name != "integracao.echo.EchoService" {
		t.Fatalf("serviços inesperados na reflexão: %+v", refl.Services)
	}

	// 2. Upload de .proto + compilação sem rede.
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile("file", "integracao_echo.proto")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(part, testGRPCServerProto)
	_ = mw.Close()
	reqUp, _ := http.NewRequest(http.MethodPost, h.srv.URL+"/api/files", &buf)
	reqUp.Header.Set("Content-Type", mw.FormDataContentType())
	if h.token != "" {
		reqUp.Header.Set("X-Resqui-Token", h.token)
	}
	respUp, err := http.DefaultClient.Do(reqUp)
	if err != nil {
		t.Fatalf("upload proto: %v", err)
	}
	defer respUp.Body.Close()
	if respUp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(respUp.Body)
		t.Fatalf("upload status = %d (%s)", respUp.StatusCode, string(body))
	}
	var uploaded struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(respUp.Body).Decode(&uploaded); err != nil {
		t.Fatal(err)
	}
	var reflProto httpdto.GRPCReflectResponse
	code = h.do(http.MethodPost, "/api/grpc/reflect", map[string]any{
		"request": map[string]any{
			"body": map[string]any{
				"mode": "grpc",
				"grpc": map[string]any{"protoFileIds": []string{uploaded.ID}},
			},
		},
	}, &reflProto)
	if code != http.StatusOK || reflProto.Source != domgrpc.SourceProto || len(reflProto.Services) != 1 {
		t.Fatalf("reflect .proto = %d %+v", code, reflProto)
	}

	// 3. Chamada Unary via POST /api/run com Bearer metadata e trailers.
	var respUnary httpdto.Response
	code = h.do(http.MethodPost, "/api/run", map[string]any{
		"request": map[string]any{
			"name":   "Unary",
			"method": "POST",
			"url":    target,
			"auth":   map[string]any{"type": "bearer", "token": "segredo-grpc"},
			"body": map[string]any{
				"mode": "grpc",
				"grpc": map[string]any{
					"service": "integracao.echo.EchoService",
					"method":  "UnaryEcho",
					"payload": `{"message":"ola"}`,
				},
			},
		},
	}, &respUnary)
	if code != http.StatusOK || respUnary.Error != "" {
		t.Fatalf("unary = %d err=%q %+v", code, respUnary.Error, respUnary)
	}
	if respUnary.GRPC == nil || respUnary.GRPC.Code != 0 || respUnary.GRPC.CodeName != "OK" {
		t.Fatalf("grpc summary inesperado: %+v", respUnary.GRPC)
	}
	if !strings.Contains(respUnary.Body, `"ola"`) || !strings.Contains(respUnary.Body, `"Bearer segredo-grpc"`) {
		t.Errorf("corpo unary inesperado: %s", respUnary.Body)
	}
	if got := respUnary.GRPC.Trailers["x-trailer"]; len(got) != 1 || got[0] != "ok" {
		t.Errorf("trailers unary = %+v", respUnary.GRPC.Trailers)
	}

	// 4. Streaming (server, client e bidi) sobre /api/ws com "end" (half-close).
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	// 4a. Server Streaming
	cSrv := h.controle(t, ctx)
	_ = wsjson.Write(ctx, cSrv, dto.WSClientFrame{
		Type: "start",
		Request: &collection.Request{
			Name: "SrvStream",
			URL:  target,
			Body: collection.Body{
				Mode: collection.BodyGRPC,
				GRPC: &collection.GRPCBody{
					Service: "integracao.echo.EchoService",
					Method:  "ServerStream",
					Payload: `{"message":"ping"}`,
				},
			},
		},
	})
	if open := readFrame(t, ctx, cSrv); open.Type != "open" {
		t.Fatalf("server stream open = %+v", open)
	}
	var srvReceived []string
	var closedSrv dto.WSServerFrame
	for {
		m := readFrame(t, ctx, cSrv)
		if m.Type == "message" && m.Message != nil && m.Message.Direction == execution.WSReceived {
			srvReceived = append(srvReceived, m.Message.Data)
		}
		if m.Type == "closed" {
			closedSrv = m
			break
		}
	}
	_ = cSrv.Close(websocket.StatusNormalClosure, "")
	if len(srvReceived) != 2 || !strings.Contains(srvReceived[0], "ping-a") || !strings.Contains(srvReceived[1], "ping-b") {
		t.Errorf("server stream recebidas = %q", srvReceived)
	}
	if closedSrv.Response == nil || closedSrv.Response.GRPC == nil || closedSrv.Response.GRPC.Trailers["x-srv"][0] != "done" {
		t.Errorf("server stream closed = %+v", closedSrv.Response)
	}

	// 4b. Client Streaming
	cCli := h.controle(t, ctx)
	_ = wsjson.Write(ctx, cCli, dto.WSClientFrame{
		Type: "start",
		Request: &collection.Request{
			Name: "CliStream",
			URL:  target,
			Body: collection.Body{
				Mode: collection.BodyGRPC,
				GRPC: &collection.GRPCBody{
					Service: "integracao.echo.EchoService",
					Method:  "ClientStream",
				},
			},
		},
	})
	if open := readFrame(t, ctx, cCli); open.Type != "open" {
		t.Fatalf("client stream open = %+v", open)
	}
	_ = wsjson.Write(ctx, cCli, dto.WSClientFrame{Type: "send", Data: `{"message":"um"}`})
	_ = wsjson.Write(ctx, cCli, dto.WSClientFrame{Type: "send", Data: `{"message":"dois"}`})
	_ = wsjson.Write(ctx, cCli, dto.WSClientFrame{Type: "end"})
	var gotCli string
	var closedCli dto.WSServerFrame
	for {
		m := readFrame(t, ctx, cCli)
		if m.Type == "message" && m.Message != nil && m.Message.Direction == execution.WSReceived {
			gotCli = m.Message.Data
		}
		if m.Type == "closed" {
			closedCli = m
			break
		}
	}
	_ = cCli.Close(websocket.StatusNormalClosure, "")
	if !strings.Contains(gotCli, "um+dois") {
		t.Errorf("client stream resposta = %q", gotCli)
	}
	if closedCli.Response == nil || closedCli.Response.GRPC == nil || closedCli.Response.GRPC.Trailers["x-cli"][0] != "done" {
		t.Errorf("client stream closed = %+v", closedCli.Response)
	}

	// 4c. Bidi Streaming
	cBidi := h.controle(t, ctx)
	_ = wsjson.Write(ctx, cBidi, dto.WSClientFrame{
		Type: "start",
		Request: &collection.Request{
			Name: "BidiStream",
			URL:  target,
			Body: collection.Body{
				Mode: collection.BodyGRPC,
				GRPC: &collection.GRPCBody{
					Service: "integracao.echo.EchoService",
					Method:  "BidiStream",
				},
			},
		},
	})
	if open := readFrame(t, ctx, cBidi); open.Type != "open" {
		t.Fatalf("bidi open = %+v", open)
	}
	_ = wsjson.Write(ctx, cBidi, dto.WSClientFrame{Type: "send", Data: `{"message":"x"}`})
	_ = wsjson.Write(ctx, cBidi, dto.WSClientFrame{Type: "end"})
	var gotBidi string
	for {
		m := readFrame(t, ctx, cBidi)
		if m.Type == "message" && m.Message != nil && m.Message.Direction == execution.WSReceived {
			gotBidi = m.Message.Data
		}
		if m.Type == "closed" {
			break
		}
	}
	_ = cBidi.Close(websocket.StatusNormalClosure, "")
	if !strings.Contains(gotBidi, "eco:x") {
		t.Errorf("bidi resposta = %q", gotBidi)
	}

	// 5. Trava anti-SSRF impede gRPC de conectar na própria API do Resqui.
	guarded := newProtectedAPI(t)
	apiTarget := "grpc://" + strings.TrimPrefix(guarded.srv.URL, "http://")
	var respSSRF httpdto.Response
	code = guarded.do(http.MethodPost, "/api/run", map[string]any{
		"request": map[string]any{
			"name": "SSRF",
			"url":  apiTarget,
			"body": map[string]any{
				"mode": "grpc",
				"grpc": map[string]any{
					"service": "integracao.echo.EchoService",
					"method":  "UnaryEcho",
					"payload": `{"message":"nope"}`,
				},
			},
		},
	}, &respSSRF)
	if code != http.StatusOK || respSSRF.Error == "" || !strings.Contains(respSSRF.Error, "própria API") {
		t.Errorf("anti-SSRF falhou: status=%d err=%q resp=%+v", code, respSSRF.Error, respSSRF)
	}
	guarded.assertNoIntruders()
}
