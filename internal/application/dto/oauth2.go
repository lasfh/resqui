package dto

import (
	"time"

	"github.com/lasfh/resqui/internal/domain/collection"
)

// Valores de Status em AuthorizationStatus.
const (
	AuthStatusPending   = "pending"
	AuthStatusCompleted = "done"
	AuthStatusFailed    = "error"
)

// OAuth2Payload é o corpo das rotas de token. Force só tem efeito em
// POST /api/oauth2/token; nas outras é aceito e ignorado.
type OAuth2Payload struct {
	Auth          collection.Auth `json:"auth"`
	CollectionID  string          `json:"collectionId"`
	EnvironmentID string          `json:"environmentId"`
	Force         bool            `json:"force"`
}

// TokenInfo expõe metadados do token guardado sem nunca retornar seu valor.
type TokenInfo struct {
	TokenType       string     `json:"tokenType"`
	Scope           string     `json:"scope,omitempty"`
	ExpiresAt       *time.Time `json:"expiresAt,omitempty"`
	ObtainedAt      time.Time  `json:"obtainedAt"`
	HasRefreshToken bool       `json:"hasRefreshToken"`
}

// TokenState é a resposta de POST /api/oauth2/token/status.
type TokenState struct {
	Grant       string     `json:"grant"`
	Interactive bool       `json:"interactive"`
	RedirectURI string     `json:"redirectUri"`
	Cached      bool       `json:"cached"`
	Token       *TokenInfo `json:"token,omitempty"`
}

// AcquiredToken é a resposta de POST /api/oauth2/token.
type AcquiredToken struct {
	Token   *TokenInfo `json:"token,omitempty"`
	AuthURL string     `json:"authUrl,omitempty"`
	State   string     `json:"state,omitempty"`
}

// AuthorizationStatus é a resposta das rotas de pendência.
type AuthorizationStatus struct {
	Status string `json:"status"`
	// Error é traduzido na resposta a partir do erro guardado em internal/application/oauth2.
	Error string     `json:"error,omitempty"`
	Token *TokenInfo `json:"token,omitempty"`
}
