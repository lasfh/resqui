package ai

import (
	"unicode"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// MaxBodyGenerationPromptBytes limita o texto adicional enviado junto da spec
// OpenAPI/Swagger ao gerar o corpo de uma requisição com IA.
const MaxBodyGenerationPromptBytes = 2 << 10

const maxBodyGenerationMediaTypeBytes = 256

// BodyGenerationRequest é o pedido para gerar o corpo de uma requisição a
// partir do schema OpenAPI/Swagger salvo em Request.Contract.RequestBody.
type BodyGenerationRequest struct {
	Prompt    string `json:"prompt,omitempty"`
	MediaType string `json:"mediaType,omitempty"`
	Language  string `json:"language,omitempty"`
	// Provider e Model refletem o destino exibido na tela; se mudarem antes
	// do envio, o serviço responde 409 changed em vez de enviar para outro lugar.
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
}

// BodyGenerationResult devolve o rascunho de corpo gerado pela IA sem gravá-lo
// na requisição.
type BodyGenerationResult struct {
	Body       collection.Body     `json:"body"`
	MediaType  string              `json:"mediaType"`
	Notes      string              `json:"notes,omitempty"`
	Warnings   []string            `json:"warnings,omitempty"`
	Model      string              `json:"model"`
	Usage      MockGenerationUsage `json:"usage"`
	DurationMS int64               `json:"durationMs"`
}

// Validate confere os limites de tamanho e formato das opções informadas.
func (r BodyGenerationRequest) Validate() error {
	if len(r.Prompt) > MaxBodyGenerationPromptBytes {
		return i18n.Errorf("o pedido passa do limite de %d KiB", MaxBodyGenerationPromptBytes>>10)
	}
	if len(r.MediaType) > maxBodyGenerationMediaTypeBytes ||
		!utf8.ValidString(r.MediaType) ||
		containsControl(r.MediaType) {
		return i18n.New("o tipo de mídia informado é inválido")
	}
	return nil
}

func containsControl(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}
