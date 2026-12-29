package dto

import "github.com/lasfh/resqui/internal/domain/collection"

// CodegenTarget é um alvo como a interface o lista.
type CodegenTarget struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// Language é a linguagem para o realce: shell, http, javascript, python,
	// go, java, csharp ou php.
	Language string `json:"language"`
}

// CodegenPayload é o corpo de POST /api/codegen.
type CodegenPayload struct {
	Target string `json:"target"`
	// RequestID é a requisição salva; Draft, o que está na tela. Com os dois,
	// o rascunho vale por cima da salva, com a identidade e o lugar na árvore
	// dela — como na execução.
	RequestID     string              `json:"requestId"`
	Draft         *collection.Request `json:"draft"`
	EnvironmentID string              `json:"environmentId"`
	Options       struct {
		// Shell vale para curl e httpie: bash (padrão), cmd ou powershell.
		Shell string `json:"shell"`
	} `json:"options"`
}

// CodegenResult é a resposta de POST /api/codegen.
type CodegenResult struct {
	Code     string `json:"code"`
	Language string `json:"language"`
	// Warnings dizem o que o código não carrega sozinho — o conteúdo de um
	// arquivo guardado no Resqui, uma credencial que depende do desafio do
	// servidor. Nunca citam valores.
	Warnings []string `json:"warnings,omitempty"`
}

// CurlExport é o que a rota de exportação devolve. Notes traz o que o comando
// não consegue carregar sozinho — os arquivos do corpo, que vivem no resqui e
// precisam de um caminho na máquina de quem for rodar, e a credencial que só
// o desafio do servidor completa.
type CurlExport struct {
	Command string   `json:"command"`
	Notes   []string `json:"notes,omitempty"`
}
