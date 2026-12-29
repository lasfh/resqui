// Package environment define modelos de domínio para ambientes de coleção,
// variáveis globais e arquivos binários enviados.
package environment

import (
	"github.com/lasfh/resqui/internal/domain/shared"
)

type UploadedFile struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Size        int64            `json:"size"`
	ContentType string           `json:"contentType"`
	CreatedAt   shared.Timestamp `json:"createdAt"`
}

type Environment struct {
	ID           string            `json:"id"`
	CollectionID string            `json:"collectionId"`
	Name         string            `json:"name"`
	Variables    []shared.KeyValue `json:"variables"`
	CreatedAt    shared.Timestamp  `json:"createdAt"`
	UpdatedAt    shared.Timestamp  `json:"updatedAt"`
}

// Globals são as variáveis que valem para todas as coleções — o escopo mais
// largo, e por isso o de menor precedência.
type Globals struct {
	Variables []shared.KeyValue `json:"variables"`
	UpdatedAt shared.Timestamp  `json:"updatedAt"`
}
