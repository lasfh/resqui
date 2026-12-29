// Package flow define modelos de domínio, orquestração de execução e extração de capturas para fluxos de requisições.
package flow

import (
	"strings"

	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Origens possíveis para uma captura de resposta.
const (
	CaptureBody   = "body"
	CaptureHeader = "header"
	CaptureCookie = "cookie"
	CaptureStatus = "status"
)

// Flow é uma sequência de requisições da coleção, executadas em ordem, onde o
// que uma responde alimenta as seguintes. Vive fora da árvore de requisições:
// os passos apontam para as requisições salvas em vez de copiá-las, para que
// corrigir uma URL num lugar só valha para todos os fluxos que passam por ela.
type Flow struct {
	ID           string           `json:"id"`
	CollectionID string           `json:"collectionId"`
	Name         string           `json:"name"`
	Description  string           `json:"description,omitempty"`
	Steps        []FlowStep       `json:"steps"`
	Position     int              `json:"position"`
	CreatedAt    shared.Timestamp `json:"createdAt"`
	UpdatedAt    shared.Timestamp `json:"updatedAt"`
}

// FlowStep é um passo do fluxo: a requisição a executar e o que guardar da
// resposta dela.
type FlowStep struct {
	// ID é do passo, não da requisição: a mesma requisição pode aparecer duas
	// vezes no fluxo — pedir um recurso antes e depois de alterá-lo é o caso
	// mais comum —, e o relato precisa distinguir uma passagem da outra.
	ID        string `json:"id"`
	RequestID string `json:"requestId"`
	// Name renomeia o passo no relato. Vazio, vale o nome da requisição: o
	// apelido existe para quando ela aparece mais de uma vez.
	Name string `json:"name,omitempty"`
	// Disabled tira o passo do fluxo sem apagá-lo (omite-se o campo quando ativo
	// para que passos novos entrem por padrão).
	Disabled bool          `json:"disabled,omitempty"`
	Captures []FlowCapture `json:"captures,omitempty"`
	// ContinueOnError segue para o próximo passo mesmo se este falhar.
	ContinueOnError bool `json:"continueOnError,omitempty"`
	// DelayMS aguarda antes de disparar o passo.
	DelayMS int `json:"delayMs,omitempty"`
}

// Title é como o passo aparece no relato: o apelido, se houver, ou o nome da
// requisição executada. Sem nenhum dos dois, o rótulo sai em pt-BR; quem sabe
// o idioma de quem lê usa TitleIn.
func (s FlowStep) Title(requestName string) string {
	return s.TitleIn(requestName, i18n.PtBR)
}

// TitleIn é Title com o rótulo do passo sem nome no idioma l. Apelido e
// nome de requisição são da pessoa e saem como foram escritos.
func (s FlowStep) TitleIn(requestName string, l i18n.Locale) string {
	if name := strings.TrimSpace(s.Name); name != "" {
		return name
	}
	if requestName != "" {
		return requestName
	}
	return i18n.T(l, "passo sem nome")
}

// FlowCapture guarda um pedaço da resposta numa variável, para os passos
// seguintes usarem como {{Var}}.
type FlowCapture struct {
	Var string `json:"var"`
	// From é a parte da resposta: body | header | cookie | status.
	From string `json:"from"`
	// Path é o caminho dentro do corpo JSON (`dados.itens[0].id`) quando From
	// é body, e o nome do header ou do cookie nos outros casos. Um caminho
	// vazio em body captura o corpo inteiro, como texto.
	Path string `json:"path,omitempty"`
	// QueryParam trata o valor capturado como URL e extrai apenas esse
	// parâmetro (ou fragmento, ex.: código/token de redirecionamento OAuth).
	QueryParam string `json:"queryParam,omitempty"`
}

// Sanitized põe o fluxo em forma antes de guardá-lo: nome aparado, listas
// nunca nulas e capturas sem origem tratadas como corpo, que é a de longe mais
// comum e a única que alguém esqueceria de informar.
func (f Flow) Sanitized() Flow {
	f.Name = strings.TrimSpace(f.Name)
	if f.Name == "" {
		f.Name = "Fluxo"
	}
	if f.Steps == nil {
		f.Steps = []FlowStep{}
	}
	steps := make([]FlowStep, 0, len(f.Steps))
	for _, s := range f.Steps {
		s.RequestID = strings.TrimSpace(s.RequestID)
		s.Name = strings.TrimSpace(s.Name)
		if s.DelayMS < 0 || s.DelayMS > 60_000 {
			s.DelayMS = 0
		}
		captures := make([]FlowCapture, 0, len(s.Captures))
		for _, c := range s.Captures {
			c.Var = strings.TrimSpace(c.Var)
			c.Path = strings.TrimSpace(c.Path)
			c.QueryParam = strings.TrimSpace(c.QueryParam)
			switch c.From {
			case CaptureHeader, CaptureCookie, CaptureStatus:
			default:
				c.From = CaptureBody
			}
			// Captura sem variável não guarda nada em lugar nenhum; é linha em
			// branco do formulário, e não configuração a preservar.
			if c.Var == "" {
				continue
			}
			captures = append(captures, c)
		}
		s.Captures = captures
		steps = append(steps, s)
	}
	f.Steps = steps
	return f
}

// FlowRun é o relato de uma execução de fluxo, passo a passo.
type FlowRun struct {
	FlowID string        `json:"flowId"`
	Name   string        `json:"name"`
	Steps  []FlowStepRun `json:"steps"`
	// Variables são as variáveis capturadas, com o valor que ficou valendo ao
	// fim. Repetem o que está em cada passo de propósito: é o que se cola na
	// próxima requisição, e procurá-lo passo a passo seria trabalho à toa.
	Variables map[string]string `json:"variables"`
	// DurationMS é o fluxo inteiro, esperas incluídas.
	DurationMS float64 `json:"durationMs"`
	// Error é por que o fluxo parou antes do fim; vazio quando ele chegou ao
	// último passo, ainda que algum tenha falhado com ContinueOnError.
	Error string `json:"error,omitempty"`
}

// FlowStepRun é o que aconteceu num passo.
type FlowStepRun struct {
	StepID    string `json:"stepId"`
	RequestID string `json:"requestId"`
	Name      string `json:"name"`
	// Skipped marca o passo que não chegou a ser executado: desligado, depois
	// de um passo que interrompeu o fluxo, ou pulado pelo próprio script de
	// pré-requisição (pm.execution.skipRequest) — neste caso Response traz o
	// relato do script que decidiu pular.
	Skipped  bool                `json:"skipped,omitempty"`
	Response *execution.Response `json:"response,omitempty"`
	Captured []Capture           `json:"captured,omitempty"`
	// Error é a falha do passo: a rede, ou uma captura que não achou o valor.
	// Um 500 não entra aqui — é status, e quem decide se ele invalida o
	// caminho é quem escreveu as capturas.
	Error string `json:"error,omitempty"`
}

// Capture é uma variável que um passo tirou da resposta.
type Capture struct {
	Var        string `json:"var"`
	Value      string `json:"value"`
	From       string `json:"from"`
	Path       string `json:"path,omitempty"`
	QueryParam string `json:"queryParam,omitempty"`
}
