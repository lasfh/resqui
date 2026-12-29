// Package script define modelos de domínio para scripts de pré-requisição e de teste e seus relatórios de execução.
package script

import "strings"

// Scripts são trechos JavaScript no formato Postman (PreRequest antes do envio,
// Test após a resposta), executados do nível mais externo para o mais interno
// (coleção -> pastas -> requisição).
type Scripts struct {
	PreRequest string `json:"preRequest,omitempty"`
	Test       string `json:"test,omitempty"`
}

// Empty diz se não há nada a executar em nenhuma das fases. Um campo só com
// espaços e quebras de linha conta como vazio: é o que sobra de um editor que
// alguém limpou, e não um script que valha a pena preparar um ambiente para
// rodar.
func (s Scripts) Empty() bool {
	return strings.TrimSpace(s.PreRequest) == "" && strings.TrimSpace(s.Test) == ""
}

// Fases em que um script roda.
const (
	// PhasePreRequest é antes do envio.
	PhasePreRequest = "prerequest"
	// PhaseTest é depois da resposta.
	PhaseTest = "test"
	// PhaseContract identifica asserções geradas automaticamente pela
	// validação de contrato OpenAPI.
	PhaseContract = "contract"
)

// TestResult é um pm.test (ou um tests["..."] do estilo antigo).
type TestResult struct {
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
	// Skipped marca o pm.test.skip: consta no relato, mas não rodou, e por
	// isso não conta como aprovado nem como reprovado.
	Skipped bool `json:"skipped,omitempty"`
	// Error é a mensagem da asserção que falhou.
	Error string `json:"error,omitempty"`
	Phase string `json:"phase,omitempty"`
}

// ConsoleEntry é uma linha que um script escreveu com console.log e afins.
type ConsoleEntry struct {
	Level   string `json:"level"` // log | info | warn | error | debug
	Message string `json:"message"`
	Phase   string `json:"phase,omitempty"`
	// ElapsedMS é o tempo desde o início da execução até a linha ser escrita.
	ElapsedMS float64 `json:"elapsedMs"`
}

// VariableRef aponta uma variável que um script mudou, sem o valor: o relato
// fica no histórico, e o valor de um token recém-obtido não tem o que fazer lá.
type VariableRef struct {
	Scope string `json:"scope"` // globals | collection | environment | local
	Key   string `json:"key"`
	// Unset marca a variável que o script apagou, em vez de definir.
	Unset bool `json:"unset,omitempty"`
}

// ScriptReport conta o que os scripts fizeram além dos testes.
type ScriptReport struct {
	// PreRequestError e TestError são o erro que interrompeu o script da fase
	// — exceção não capturada, tempo esgotado —, e não uma asserção que falhou.
	PreRequestError string `json:"preRequestError,omitempty"`
	TestError       string `json:"testError,omitempty"`
	// PreRequestErrorAt e TestErrorAt dizem de qual script veio cada erro e
	// onde ele parou. A mensagem sozinha não basta: a mesma fase junta os
	// scripts da coleção, das pastas e da requisição, e marcar a linha 3 no
	// editor errado engana mais do que não marcar. Nulos quando a fase não
	// teve erro ou quando o erro não é de um script (a requisição alterada que
	// não cabe no modelo).
	PreRequestErrorAt *ScriptErrorAt `json:"preRequestErrorAt,omitempty"`
	TestErrorAt       *ScriptErrorAt `json:"testErrorAt,omitempty"`
	// Skipped marca a requisição que o pré-script mandou não enviar.
	Skipped bool          `json:"skipped,omitempty"`
	Changes []VariableRef `json:"changes,omitempty"`
	// DurationMS soma o tempo gasto nos scripts das duas fases.
	DurationMS float64 `json:"durationMs,omitempty"`
	// Warnings são avisos que não são erro: variável de ambiente definida sem
	// ambiente selecionado (não há onde gravar), corpo da resposta cortado antes
	// de chegar ao script, e parecidos.
	Warnings []string `json:"warnings,omitempty"`
}

// Níveis em que um script mora, na ordem de execução. Os valores espelham
// script.Owner* em internal/adapter/outbound/script.
const (
	ScriptLevelCollection = "collection"
	ScriptLevelFolder     = "folder"
	ScriptLevelRequest    = "request"
)

// ScriptErrorAt aponta o script que quebrou e a posição do erro no código que
// a pessoa escreveu.
type ScriptErrorAt struct {
	// Level é collection, folder ou request (ScriptLevel*).
	Level string `json:"level"`
	// Name é o nome do dono do script: a coleção, a pasta ou a requisição.
	// Duas pastas aninhadas podem ter o mesmo nome; quem precisa desfazer a
	// dúvida tem a cadeia de pastas da requisição, na ordem.
	Name string `json:"name"`
	// Line começa em 1; Line e Column ficam em zero quando o erro não tem
	// posição (tempo esgotado, execução cancelada).
	Line   int `json:"line"`
	Column int `json:"column"`
}
