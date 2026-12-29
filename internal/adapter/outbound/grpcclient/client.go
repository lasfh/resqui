// Package grpcclient executa chamadas gRPC (unary e streaming), descoberta de
// schemas via Server Reflection (v1/v1alpha) e compilação de arquivos .proto
// em Go puro, respeitando TLS/mTLS e a trava anti-SSRF do httpclient.Runner.
package grpcclient

import (
	"context"
	"crypto/tls"
	"net"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
)

// maxGRPCMsgBytes limita mensagens gRPC recebidas e enviadas (10 MiB).
const maxGRPCMsgBytes = 10 << 20

// Transport abstrai os hooks de rede, TLS/mTLS e expansão de variáveis do
// httpclient.Runner para manter os testes unitários independentes.
type Transport interface {
	DialContext(ctx context.Context, addr string) (net.Conn, error)
	ResolveTLSConfig(o httpclient.Options, targetHost string) (*tls.Config, error)
	PrepareGRPC(ctx context.Context, spec httpclient.Spec) (httpclient.GRPCPrepared, error)
}

// Client realiza reflexão, compilação .proto e chamadas gRPC unary/streaming.
type Client struct {
	tr Transport
}

// New cria um Client apoiado no transporte fornecido (em produção, *httpclient.Runner).
func New(tr Transport) *Client {
	return &Client{tr: tr}
}

func (c *Client) dial(target string, useTLS bool, opts httpclient.Options) (*grpc.ClientConn, error) {
	dialOpts := []grpc.DialOption{
		grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) {
			return c.tr.DialContext(ctx, addr)
		}),
		grpc.WithDefaultCallOptions(
			grpc.MaxCallRecvMsgSize(maxGRPCMsgBytes),
			grpc.MaxCallSendMsgSize(maxGRPCMsgBytes),
		),
	}
	if useTLS {
		tlsCfg, err := c.tr.ResolveTLSConfig(opts, target)
		if err != nil {
			return nil, err
		}
		dialOpts = append(dialOpts, grpc.WithTransportCredentials(credentials.NewTLS(tlsCfg)))
	} else {
		dialOpts = append(dialOpts, grpc.WithTransportCredentials(insecure.NewCredentials()))
	}
	return grpc.NewClient("passthrough:///"+target, dialOpts...)
}
