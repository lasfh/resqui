package llm

import "github.com/lasfh/resqui/internal/domain/ai"

const (
	// MinOutputTokens é o mínimo viável de saída para não truncar um mock curto.
	MinOutputTokens = 2048
	// ReservedOutputTokens é a reserva de saída para considerar o pedido folgado;
	// o Ollama usa teto menor via Window.MaxOutputTokens (numPredictPadrao em
	// internal/adapter/outbound/llm/ollama).
	ReservedOutputTokens = 16384
)

// EstimateTokens estima tokens por bytes (sem tokenizador): conservadora (3 B/token)
// e otimista (4,5 B/token), ambas arredondadas para cima. A conta usa quociente e
// resto para evitar overflow perto de math.MaxInt.
func EstimateTokens(bytes int) (conservative, optimistic int) {
	if bytes <= 0 {
		return 0, 0
	}
	conservative = bytes / 3
	if bytes%3 != 0 {
		conservative++
	}
	// ⌈2·bytes/9⌉ = 2·⌊bytes/9⌋ + ⌈2·(bytes mod 9)/9⌉.
	optimistic = bytes/9*2 + (bytes%9*2+8)/9
	return conservative, optimistic
}

// RequestBytes soma o tamanho da entrada enviada ao modelo (o esquema fica de fora).
func RequestBytes(req GenerateRequest) int {
	n := len(req.System) + len(req.Context) + len(req.Prompt)
	for _, t := range req.Turns {
		n += len(t.Prompt) + len(t.Output)
	}
	return n
}

// Fit classifica o encaixe na janela w usando as constantes ai.MockGenerationFit*.
func Fit(conservative, optimistic int, w Window) string {
	if w.ContextTokens <= 0 {
		return ai.MockGenerationFitUnknown
	}
	if optimistic+MinOutputTokens > w.ContextTokens {
		return ai.MockGenerationFitTooBig
	}
	reserved := ReservedOutputTokens
	if w.MaxOutputTokens > 0 && w.MaxOutputTokens < reserved {
		reserved = w.MaxOutputTokens
	}
	if conservative+reserved > w.ContextTokens {
		return ai.MockGenerationFitTight
	}
	return ai.MockGenerationFitOK
}
