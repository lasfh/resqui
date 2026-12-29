package dto

// ScriptError é a posição e a mensagem de um erro de sintaxe, como o editor
// marca a linha.
type ScriptError struct {
	Name    string `json:"name"`
	Message string `json:"message"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
}

// CheckResult é a resposta de POST /api/scripts/check. Um script
// com erro não é falha da chamada: volta 200 com ok falso.
type CheckResult struct {
	OK    bool         `json:"ok"`
	Error *ScriptError `json:"error,omitempty"`
}
