// Package grpc reúne tipos e regras puras do protocolo gRPC no domínio.
package grpc

import "strings"

const (
	// StreamUnary representa chamada simples (um pedido, uma resposta).
	StreamUnary = "unary"
	// StreamServer representa streaming do servidor (um pedido, várias respostas).
	StreamServer = "server_streaming"
	// StreamClient representa streaming do cliente (vários pedidos, uma resposta).
	StreamClient = "client_streaming"
	// StreamBidi representa streaming bidirecional.
	StreamBidi = "bidi_streaming"
)

const (
	// SourceReflection indica schemas obtidos via Server Reflection (v1/v1alpha).
	SourceReflection = "reflection"
	// SourceProto indica schemas compilados localmente a partir de arquivos .proto.
	SourceProto = "proto"
)

// MethodInfo descreve um método RPC descoberto por reflection ou arquivo .proto.
type MethodInfo struct {
	Name            string `json:"name"`
	FullName        string `json:"fullName"`
	ClientStreaming bool   `json:"clientStreaming,omitempty"`
	ServerStreaming bool   `json:"serverStreaming,omitempty"`
	InputType       string `json:"inputType,omitempty"`
	OutputType      string `json:"outputType,omitempty"`
	SamplePayload   string `json:"samplePayload,omitempty"`
}

// ServiceInfo descreve um serviço gRPC e seus métodos.
type ServiceInfo struct {
	Name    string       `json:"name"`
	Methods []MethodInfo `json:"methods"`
}

// ReflectResult agrupa os serviços descobertos e a origem dos descritores.
type ReflectResult struct {
	Source   string        `json:"source"`
	Services []ServiceInfo `json:"services"`
}

// IsGRPCURL identifica URLs com esquema grpc:// ou grpcs://.
func IsGRPCURL(raw string) bool {
	clean := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(clean, "grpc://") || strings.HasPrefix(clean, "grpcs://")
}

// StreamTypeFor devolve o rótulo canônico do tipo de streaming do método RPC.
func StreamTypeFor(clientStreaming, serverStreaming bool) string {
	switch {
	case clientStreaming && serverStreaming:
		return StreamBidi
	case clientStreaming:
		return StreamClient
	case serverStreaming:
		return StreamServer
	default:
		return StreamUnary
	}
}

// HTTPStatusForCode mapeia códigos de status gRPC (0..16) para equivalentes
// HTTP semânticos usados na exibição unificada da resposta.
func HTTPStatusForCode(code int) int {
	switch code {
	case 0: // OK
		return 200
	case 1: // Canceled
		return 499
	case 3: // InvalidArgument
		return 400
	case 4: // DeadlineExceeded
		return 504
	case 5: // NotFound
		return 404
	case 6: // AlreadyExists
		return 409
	case 7: // PermissionDenied
		return 403
	case 8: // ResourceExhausted
		return 429
	case 9: // FailedPrecondition
		return 412
	case 10: // Aborted
		return 409
	case 11: // OutOfRange
		return 400
	case 12: // Unimplemented
		return 501
	case 14: // Unavailable
		return 503
	case 16: // Unauthenticated
		return 401
	default: // Unknown, Internal, DataLoss e fora da faixa
		return 500
	}
}
