package execution

// GRPCResponse reúne o resultado específico de uma chamada gRPC (código de
// status, nome simbólico, mensagem de erro, operação e trailers).
type GRPCResponse struct {
	Code       int                 `json:"code"`
	CodeName   string              `json:"codeName"`
	Message    string              `json:"message,omitempty"`
	Service    string              `json:"service,omitempty"`
	Method     string              `json:"method,omitempty"`
	StreamType string              `json:"streamType,omitempty"`
	Trailers   map[string][]string `json:"trailers,omitempty"`
}
