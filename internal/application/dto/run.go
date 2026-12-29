package dto

import (
	"encoding/json"

	"github.com/lasfh/resqui/internal/domain/collection"
)

// RunPayload é o corpo de POST /api/run e de POST /api/requests/{id}/run.
// Na rota da requisição salva, Request funciona como um rascunho: se vier
// preenchido, roda o que está na tela sem exigir que o usuário salve antes.
type RunPayload struct {
	Request       *collection.Request `json:"request"`
	CollectionID  string              `json:"collectionId"`
	EnvironmentID string              `json:"environmentId"`
	// Options sobrepõe as configurações salvas, campo a campo e só nesta
	// execução. Fica cru para distinguir o que veio no corpo do que é zero.
	Options json.RawMessage `json:"options"`
	// SaveHistory permite desligar o registro no histórico.
	SaveHistory *bool `json:"saveHistory"`
	// Stream avisa que quem chamou sabe consumir um fluxo. Só com ele uma
	// resposta text/event-stream é repassada ao vivo, em SSE; sem ele a rota
	// continua devolvendo um JSON só no fim, como sempre devolveu.
	Stream bool `json:"stream"`
	// SkipScripts envia sem rodar script nenhum — o "enviar sem scripts" de
	// quem quer ver a requisição crua, ou desconfia de um script.
	SkipScripts bool `json:"skipScripts"`
}
