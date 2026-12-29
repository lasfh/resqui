package claude

import "github.com/lasfh/resqui/internal/application/llm"

// Apelidos para os tipos de geração em internal/application/llm (mantêm
// compatibilidade com *Error/KindOf sem expor o SDK da Anthropic).
type (
	GenerateRequest = llm.GenerateRequest
	Turn            = llm.Turn
	Progress        = llm.Progress
	GenerateResult  = llm.GenerateResult
	Error           = llm.Error
)

func KindOf(err error) string { return llm.KindOf(err) }
