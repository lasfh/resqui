package dto

import (
	"github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/service"
)

// ServiceWithStatus é a resposta de GET, POST e PUT de um serviço, e cada item da listagem.
type ServiceWithStatus struct {
	Service service.MockService   `json:"service"`
	Status  service.ServiceStatus `json:"status"`
}

// ServiceStateResponse é a resposta das ações.
type ServiceStateResponse struct {
	Status service.ServiceStatus `json:"status"`
}

// ServiceConflict é o corpo do 409 das ações: o motivo, no idioma do
// pedido, e o estado que impediu, para a tela desenhar o quadro certo.
type ServiceConflict struct {
	Error string `json:"error"`
	State string `json:"state"`
}

// NoEngineResponse é a resposta de image e images sem motor de contêiner.
type NoEngineResponse struct {
	Engine mock.MockIsolationStatus `json:"engine"`
}

// PullRequest é o corpo de POST /api/services/{id}/pull; sem Image, vale a
// imagem que o estado needs-image pede.
type PullRequest struct {
	Image string `json:"image,omitempty"`
}

// DroppedLines é o dado do evento dropped.
type DroppedLines struct {
	N uint64 `json:"n"`
}
