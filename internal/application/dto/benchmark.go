package dto

import (
	"encoding/json"

	"github.com/lasfh/resqui/internal/domain/collection"
)

// BenchmarkPayload é o corpo de POST /api/benchmark.
// Quando RequestID é informado, Request funciona como rascunho opcional por
// cima da requisição salva (mesma semântica de RunPayload).
type BenchmarkPayload struct {
	RequestID       string              `json:"requestId"`
	Request         *collection.Request `json:"request"`
	CollectionID    string              `json:"collectionId"`
	EnvironmentID   string              `json:"environmentId"`
	Options         json.RawMessage     `json:"options"`
	Mode            string              `json:"mode"`
	Requests        int                 `json:"requests"`
	DurationSeconds int                 `json:"durationSeconds"`
	Concurrency     int                 `json:"concurrency"`
	Warmup          int                 `json:"warmup"`
}
