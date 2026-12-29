package grpcclient

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bufbuild/protocompile"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/reflection"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/domain/collection"
	domgrpc "github.com/lasfh/resqui/internal/domain/grpc"
)

const testProtoSource = `syntax = "proto3";
package test.echo;

import "google/protobuf/timestamp.proto";

message EchoRequest {
  string message = 1;
  bool fail_not_found = 2;
  google.protobuf.Timestamp at = 3;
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

func compileTestService(t *testing.T) (protoreflect.ServiceDescriptor, protoreflect.MessageDescriptor, protoreflect.MessageDescriptor) {
	t.Helper()
	compiler := protocompile.Compiler{
		Resolver: protocompile.WithStandardImports(&protocompile.SourceResolver{
			Accessor: protocompile.SourceAccessorFromMap(map[string]string{
				"echo.proto": testProtoSource,
			}),
		}),
	}
	files, err := compiler.Compile(t.Context(), "echo.proto")
	if err != nil {
		t.Fatal(err)
	}
	fd := files[0]
	// Registra no registro global apenas uma vez para que reflection.Register encontre os tipos.
	if _, findErr := protoregistry.GlobalFiles.FindFileByPath(fd.Path()); findErr != nil {
		_ = protoregistry.GlobalFiles.RegisterFile(fd)
	}
	svc := fd.Services().ByName("EchoService")
	req := fd.Messages().ByName("EchoRequest")
	resp := fd.Messages().ByName("EchoResponse")
	return svc, req, resp
}

type fakeEchoHandler struct {
	reqDesc  protoreflect.MessageDescriptor
	respDesc protoreflect.MessageDescriptor
}

func (h *fakeEchoHandler) makeResp(msg, auth string) *dynamicpb.Message {
	m := dynamicpb.NewMessage(h.respDesc)
	m.Set(h.respDesc.Fields().ByName("message"), protoreflect.ValueOfString(msg))
	m.Set(h.respDesc.Fields().ByName("auth"), protoreflect.ValueOfString(auth))
	return m
}

func (h *fakeEchoHandler) readAuth(ctx context.Context) string {
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		if vals := md.Get("authorization"); len(vals) > 0 {
			return vals[0]
		}
	}
	return ""
}

func (h *fakeEchoHandler) serviceDesc() grpc.ServiceDesc {
	return grpc.ServiceDesc{
		ServiceName: "test.echo.EchoService",
		HandlerType: (*any)(nil),
		Methods: []grpc.MethodDesc{
			{
				MethodName: "UnaryEcho",
				Handler: func(_ any, ctx context.Context, dec func(any) error, _ grpc.UnaryServerInterceptor) (any, error) {
					req := dynamicpb.NewMessage(h.reqDesc)
					if err := dec(req); err != nil {
						return nil, err
					}
					if req.Get(h.reqDesc.Fields().ByName("fail_not_found")).Bool() {
						_ = grpc.SetTrailer(ctx, metadata.Pairs("x-err-detail", "missing"))
						return nil, status.Error(codes.NotFound, "item não encontrado")
					}
					_ = grpc.SetHeader(ctx, metadata.Pairs("x-resp-hdr", "ok"))
					_ = grpc.SetTrailer(ctx, metadata.Pairs("x-trailer", "done"))
					return h.makeResp(req.Get(h.reqDesc.Fields().ByName("message")).String(), h.readAuth(ctx)), nil
				},
			},
		},
		Streams: []grpc.StreamDesc{
			{
				StreamName:    "ServerStream",
				ServerStreams: true,
				Handler: func(_ any, stream grpc.ServerStream) error {
					req := dynamicpb.NewMessage(h.reqDesc)
					if err := stream.RecvMsg(req); err != nil {
						return err
					}
					_ = stream.SetHeader(metadata.Pairs("x-stream-hdr", "srv"))
					base := req.Get(h.reqDesc.Fields().ByName("message")).String()
					for _, sfx := range []string{"-1", "-2"} {
						if err := stream.SendMsg(h.makeResp(base+sfx, h.readAuth(stream.Context()))); err != nil {
							return err
						}
					}
					stream.SetTrailer(metadata.Pairs("x-stream-trailer", "end"))
					return nil
				},
			},
			{
				StreamName:    "ClientStream",
				ClientStreams: true,
				Handler: func(_ any, stream grpc.ServerStream) error {
					var parts []string
					for {
						req := dynamicpb.NewMessage(h.reqDesc)
						err := stream.RecvMsg(req)
						if errors.Is(err, io.EOF) {
							break
						}
						if err != nil {
							return err
						}
						parts = append(parts, req.Get(h.reqDesc.Fields().ByName("message")).String())
					}
					stream.SetTrailer(metadata.Pairs("x-count", "2"))
					return stream.SendMsg(h.makeResp(strings.Join(parts, ","), h.readAuth(stream.Context())))
				},
			},
			{
				StreamName:    "BidiStream",
				ClientStreams: true,
				ServerStreams: true,
				Handler: func(_ any, stream grpc.ServerStream) error {
					for {
						req := dynamicpb.NewMessage(h.reqDesc)
						err := stream.RecvMsg(req)
						if errors.Is(err, io.EOF) {
							stream.SetTrailer(metadata.Pairs("x-bidi", "ok"))
							return nil
						}
						if err != nil {
							return err
						}
						if err := stream.SendMsg(h.makeResp("echo:"+req.Get(h.reqDesc.Fields().ByName("message")).String(), h.readAuth(stream.Context()))); err != nil {
							return err
						}
					}
				},
			},
		},
		Metadata: "echo.proto",
	}
}

func startTestGRPCServer(t *testing.T, opts ...grpc.ServerOption) (string, net.Addr) {
	t.Helper()
	_, reqDesc, respDesc := compileTestService(t)
	h := &fakeEchoHandler{reqDesc: reqDesc, respDesc: respDesc}
	srv := grpc.NewServer(opts...)
	sd := h.serviceDesc()
	srv.RegisterService(&sd, struct{}{})
	reflection.Register(srv)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() {
		srv.Stop()
		_ = ln.Close()
	})
	return ln.Addr().String(), ln.Addr()
}

func generateLocalTLSCert(t *testing.T) (cert tls.Certificate, caFile string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
		IsCA:                  true,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	tlsCert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	caFile = filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(caFile, certPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	return tlsCert, caFile
}

func decodeEchoJSON(t *testing.T, raw string) map[string]string {
	t.Helper()
	var fields map[string]string
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		t.Fatalf("JSON inválido %q: %v", raw, err)
	}
	return fields
}

func TestGRPCUnaryReflectionAndStreams(t *testing.T) {
	t.Parallel()

	addr, _ := startTestGRPCServer(t)
	runner := httpclient.New()
	client := New(runner)
	runner.SetGRPCInvoker(client)

	refRes, err := client.Reflect(t.Context(), httpclient.Spec{
		URL:  "grpc://" + addr,
		Body: collection.Body{Mode: collection.BodyGRPC, GRPC: &collection.GRPCBody{}},
	})
	if err != nil {
		t.Fatalf("Reflect erro = %v", err)
	}
	if refRes.Source != domgrpc.SourceReflection || len(refRes.Services) != 1 || len(refRes.Services[0].Methods) != 4 {
		t.Fatalf("Reflect inesperado: %+v", refRes)
	}

	protoRes, err := client.Reflect(t.Context(), httpclient.Spec{
		Body: collection.Body{Mode: collection.BodyGRPC, GRPC: &collection.GRPCBody{ProtoFileIDs: []string{"p1"}}},
		Files: map[string]httpclient.File{
			"p1": {Name: "echo.proto", Content: []byte(testProtoSource)},
		},
	})
	if err != nil {
		t.Fatalf("Reflect via .proto erro = %v", err)
	}
	if protoRes.Source != domgrpc.SourceProto || !strings.Contains(protoRes.Services[0].Methods[0].SamplePayload, "2026-01-01T00:00:00Z") {
		t.Fatalf("sample .proto inesperado: %+v", protoRes.Services[0].Methods[0])
	}

	unaryResp := runner.Run(t.Context(), httpclient.Spec{
		URL:  "grpc://" + addr,
		Auth: collection.Auth{Type: collection.AuthBearer, Token: "tk-123"},
		Body: collection.Body{
			Mode: collection.BodyGRPC,
			GRPC: &collection.GRPCBody{
				Service: "test.echo.EchoService",
				Method:  "UnaryEcho",
				Payload: `{"message":"ola"}`,
			},
		},
	})
	if unaryResp.Error != "" || unaryResp.Status != 200 || unaryResp.GRPC == nil || unaryResp.GRPC.Code != 0 {
		t.Fatalf("Unary inesperado: %+v", unaryResp)
	}
	unaryFields := decodeEchoJSON(t, unaryResp.Body)
	if unaryFields["message"] != "ola" || unaryFields["auth"] != "Bearer tk-123" {
		t.Fatalf("Unary body inesperado: %s", unaryResp.Body)
	}
	if len(unaryResp.GRPC.Trailers["x-trailer"]) == 0 || unaryResp.GRPC.Trailers["x-trailer"][0] != "done" {
		t.Fatalf("Unary trailer inesperado: %+v", unaryResp.GRPC.Trailers)
	}

	nfResp := runner.Run(t.Context(), httpclient.Spec{
		URL: "grpc://" + addr,
		Body: collection.Body{
			Mode: collection.BodyGRPC,
			GRPC: &collection.GRPCBody{
				Service: "test.echo.EchoService",
				Method:  "UnaryEcho",
				Payload: `{"failNotFound":true}`,
			},
		},
	})
	if nfResp.Status != 404 || nfResp.GRPC == nil || nfResp.GRPC.Code != int(codes.NotFound) || nfResp.GRPC.Message != "item não encontrado" {
		t.Fatalf("NotFound inesperado: %+v", nfResp)
	}

	srvSess, _, err := client.OpenStream(t.Context(), httpclient.Spec{
		URL: "grpc://" + addr,
		Body: collection.Body{
			Mode: collection.BodyGRPC,
			GRPC: &collection.GRPCBody{
				Service: "test.echo.EchoService",
				Method:  "ServerStream",
				Payload: `{"message":"oi"}`,
			},
		},
	})
	if err != nil {
		t.Fatalf("OpenStream ServerStream erro = %v", err)
	}
	defer srvSess.Shutdown()
	if srvSess.InitialMessage() == nil {
		t.Fatal("esperava mensagem inicial em server streaming")
	}
	var got []string
	for {
		m, rErr := srvSess.Receive(t.Context())
		if errors.Is(rErr, io.EOF) {
			break
		}
		if rErr != nil {
			t.Fatal(rErr)
		}
		obj := decodeEchoJSON(t, m.Data)
		got = append(got, obj["message"])
	}
	if strings.Join(got, ",") != "oi-1,oi-2" {
		t.Fatalf("ServerStream recebeu %v, queria [oi-1 oi-2]", got)
	}

	cliSess, _, err := client.OpenStream(t.Context(), httpclient.Spec{
		URL: "grpc://" + addr,
		Body: collection.Body{
			Mode: collection.BodyGRPC,
			GRPC: &collection.GRPCBody{
				Service: "test.echo.EchoService",
				Method:  "ClientStream",
			},
		},
	})
	if err != nil {
		t.Fatalf("OpenStream ClientStream erro = %v", err)
	}
	defer cliSess.Shutdown()
	_, _ = cliSess.Send(t.Context(), `{"message":"a"}`)
	_, _ = cliSess.Send(t.Context(), `{"message":"b"}`)
	_ = cliSess.CloseSend()
	cm, err := cliSess.Receive(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if decodeEchoJSON(t, cm.Data)["message"] != "a,b" {
		t.Fatalf("ClientStream resposta inesperada: %s", cm.Data)
	}

	bidiSess, _, err := client.OpenStream(t.Context(), httpclient.Spec{
		URL: "grpc://" + addr,
		Body: collection.Body{
			Mode: collection.BodyGRPC,
			GRPC: &collection.GRPCBody{
				Service: "test.echo.EchoService",
				Method:  "BidiStream",
			},
		},
	})
	if err != nil {
		t.Fatalf("OpenStream BidiStream erro = %v", err)
	}
	defer bidiSess.Shutdown()
	_, _ = bidiSess.Send(t.Context(), `{"message":"ping"}`)
	bm, err := bidiSess.Receive(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if decodeEchoJSON(t, bm.Data)["message"] != "echo:ping" {
		t.Fatalf("BidiStream resposta inesperada: %s", bm.Data)
	}
	_ = bidiSess.CloseSend()
	if _, err := bidiSess.Receive(t.Context()); !errors.Is(err, io.EOF) {
		t.Fatalf("esperava EOF após CloseSend, veio %v", err)
	}

	// Garante que proto importado é usado (sem aviso unused).
	var _ proto.Message
}

func TestGRPCTLSAndSSRFBlocking(t *testing.T) {
	t.Parallel()

	tlsCert, caFile := generateLocalTLSCert(t)
	addr, lnAddr := startTestGRPCServer(t, grpc.Creds(credentials.NewServerTLSFromCert(&tlsCert)))

	runner := httpclient.New()
	client := New(runner)
	runner.SetGRPCInvoker(client)

	resp := runner.Run(t.Context(), httpclient.Spec{
		URL:     "grpcs://" + addr,
		Options: httpclient.Options{ExtraCAFile: caFile},
		Body: collection.Body{
			Mode: collection.BodyGRPC,
			GRPC: &collection.GRPCBody{
				Service: "test.echo.EchoService",
				Method:  "UnaryEcho",
				Payload: `{"message":"seguro"}`,
			},
		},
	})
	if resp.Error != "" || resp.Status != 200 || !strings.Contains(resp.Body, `"seguro"`) {
		t.Fatalf("grpcs com CA customizada falhou: %+v", resp)
	}

	// Com ProtectListener, o dial gRPC também bloqueia SSRF contra a própria porta.
	if err := runner.ProtectListener(lnAddr); err != nil {
		t.Fatal(err)
	}
	blocked := runner.Run(t.Context(), httpclient.Spec{
		URL:     "grpcs://" + addr,
		Options: httpclient.Options{SkipTLSVerify: true},
		Body: collection.Body{
			Mode: collection.BodyGRPC,
			GRPC: &collection.GRPCBody{
				Service: "test.echo.EchoService",
				Method:  "UnaryEcho",
				Payload: `{"message":"nao-pode"}`,
			},
		},
	})
	if blocked.Status == 200 || strings.Contains(blocked.Body, "nao-pode") {
		t.Fatalf("esperava bloqueio anti-SSRF no gRPC, veio %+v", blocked)
	}
}
