package dto

import (
	"github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/service"
)

// MockPayload é o corpo de GET e PUT /api/collections/{id}/mock. Além da
// configuração, informa o estado real do servidor (ligar e a porta estar ocupada
// são coisas diferentes).
type MockPayload struct {
	mock.MockConfig
	Running bool        `json:"running"`
	URL     string      `json:"url"`
	Routes  []MockRoute `json:"routes"`
	// Services lista os serviços em contêiner (internal/application/service)
	// que atendem atrás da mesma porta.
	Services []ServiceSummary `json:"services"`
}

// MockSummary é uma linha da visão geral, sem as rotas.
type MockSummary struct {
	mock.MockConfig
	CollectionName string `json:"collectionName"`
	Running        bool   `json:"running"`
	URL            string `json:"url"`
}

// MockRoute descreve uma rota atendida e os mocks que respondem por ela, em ordem.
type MockRoute struct {
	Method string   `json:"method"`
	Path   string   `json:"path"`
	Names  []string `json:"names"`
}

// ServiceSummary resume um serviço exibido no MockPayload.
type ServiceSummary struct {
	ID         string                `json:"id"`
	Name       string                `json:"name"`
	PathPrefix string                `json:"pathPrefix"`
	Status     service.ServiceStatus `json:"status"`
}

// UnreadableMockState é o corpo do 409 de estado/reset quando o estado existe mas
// não pôde ser lido (grande demais ou trabalhador ocupado).
type UnreadableMockState struct {
	Error   string `json:"error"`
	Sandbox string `json:"sandbox,omitempty"`
}
