package dto

import domgrpc "github.com/lasfh/resqui/internal/domain/grpc"

// GRPCReflectRequest é o corpo JSON HTTP de POST /api/grpc/reflect.
type GRPCReflectRequest struct {
	Request       *Request `json:"request"`
	CollectionID  string   `json:"collectionId,omitempty"`
	EnvironmentID string   `json:"environmentId,omitempty"`
}

// GRPCMethodInfo representa um método RPC retornado pela reflexão/compilação .proto.
type GRPCMethodInfo struct {
	Name            string `json:"name"`
	FullName        string `json:"fullName"`
	ClientStreaming bool   `json:"clientStreaming,omitempty"`
	ServerStreaming bool   `json:"serverStreaming,omitempty"`
	InputType       string `json:"inputType,omitempty"`
	OutputType      string `json:"outputType,omitempty"`
	SamplePayload   string `json:"samplePayload,omitempty"`
}

// GRPCServiceInfo representa um serviço gRPC e seus métodos.
type GRPCServiceInfo struct {
	Name    string           `json:"name"`
	Methods []GRPCMethodInfo `json:"methods"`
}

// GRPCReflectResponse é a resposta JSON HTTP de POST /api/grpc/reflect.
type GRPCReflectResponse struct {
	Source   string            `json:"source"`
	Services []GRPCServiceInfo `json:"services"`
}

func GRPCReflectResponseFromDomain(r domgrpc.ReflectResult) GRPCReflectResponse {
	services := make([]GRPCServiceInfo, 0, len(r.Services))
	for _, s := range r.Services {
		methods := make([]GRPCMethodInfo, 0, len(s.Methods))
		for _, m := range s.Methods {
			methods = append(methods, GRPCMethodInfo{
				Name: m.Name, FullName: m.FullName,
				ClientStreaming: m.ClientStreaming, ServerStreaming: m.ServerStreaming,
				InputType: m.InputType, OutputType: m.OutputType,
				SamplePayload: m.SamplePayload,
			})
		}
		services = append(services, GRPCServiceInfo{Name: s.Name, Methods: methods})
	}
	return GRPCReflectResponse{Source: r.Source, Services: services}
}
