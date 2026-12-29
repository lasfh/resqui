package mock

import "github.com/lasfh/resqui/internal/domain/shared"

// Resultados possíveis de uma requisição recebida pelo servidor mock, usados
// pelo inspetor ao vivo para classificar quem respondeu.
const (
	MockOutcomeMock     = "mock"
	MockOutcomeCode     = "code"
	MockOutcomeService  = "service"
	MockOutcomeProxied  = "proxied"
	MockOutcomeNotFound = "not_found"
	MockOutcomeError    = "error"
)

// MockTrafficEntry registra uma chamada atendida pelo servidor mock de uma
// coleção para exibição em tempo real e criação rápida de mocks/requisições.
type MockTrafficEntry struct {
	Seq             uint64              `json:"seq"`
	Timestamp       shared.Timestamp    `json:"timestamp"`
	Method          string              `json:"method"`
	Path            string              `json:"path"`
	Query           string              `json:"query,omitempty"`
	Status          int                 `json:"status"`
	DurationMS      float64             `json:"durationMs"`
	Outcome         string              `json:"outcome"`
	MatchedName     string              `json:"matchedName,omitempty"`
	RequestHeaders  map[string][]string `json:"requestHeaders,omitempty"`
	RequestBody     string              `json:"requestBody,omitempty"`
	ResponseHeaders map[string][]string `json:"responseHeaders,omitempty"`
	ResponseBody    string              `json:"responseBody,omitempty"`
	BodyTruncated   bool                `json:"bodyTruncated,omitempty"`
}

// MockTrafficEvent é entregue aos assinantes ao vivo: uma nova entrada ou a
// limpeza do histórico do inspetor da coleção.
type MockTrafficEvent struct {
	Entry   *MockTrafficEntry
	Cleared bool
}
