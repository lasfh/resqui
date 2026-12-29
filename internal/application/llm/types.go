package llm

import (
	"encoding/json"
	"errors"

	"github.com/lasfh/resqui/internal/domain/ai"
)

// GenerateRequest representa uma geração montada por internal/application/mockgen.
type GenerateRequest struct {
	// Model e Effort são preenchidos pelo Router a partir da configuração lida na rota.
	Model  string
	Effort string
	// System precisa ser estável (prefixo do cache de prompt dos provedores).
	System  string
	Context string
	Turns   []Turn
	Prompt  string
	// Schema permanece como texto bruto para preservar a ordem das chaves
	// (provedores com gramática emitem os campos na ordem do esquema).
	Schema    json.RawMessage
	MaxTokens int64
}

// Turn é um turno anterior da conversa.
type Turn struct {
	Prompt string
	Output string
}

// Progress informa a etapa atual (ai.MockGenerationSending/Waiting/Thinking/Writing)
// e a contagem de caracteres. Do raciocínio nunca sai o texto, apenas Chars.
type Progress struct {
	Stage string
	Chars int
}

// GenerateResult é o resultado de uma geração concluída.
type GenerateResult struct {
	Text string
	// Model nos provedores locais é sempre o id pedido e validado.
	Model string
	Usage ai.MockGenerationUsage
}

// Error encapsula uma falha da IA classificada por Kind (constantes ai.AIError*).
// Err nunca deve ser o erro bruto do SDK/transporte, para não vazar headers
// Authorization ou corpo via errors.As.
type Error struct {
	Kind string
	Err  error
}

func (e *Error) Error() string { return e.Err.Error() }

func (e *Error) Unwrap() error { return e.Err }

// KindOf devolve o tipo da falha da IA; erros sem *Error viram ai.AIErrorUpstream.
func KindOf(err error) string {
	var e *Error
	if errors.As(err, &e) && e.Kind != "" {
		return e.Kind
	}
	return ai.AIErrorUpstream
}
