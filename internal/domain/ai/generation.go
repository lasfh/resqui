package ai

import "github.com/lasfh/resqui/internal/domain/i18n"

const (
	MaxMockGenerationPromptBytes = 8 << 10
	MaxMockGenerationTargets     = 20
	MaxMockGenerationTurns       = 6
	MaxGeneratedMockNameRunes    = 120
)

// MockGenerationTurn é um turno anterior da mesma conversa: o pedido e o
// texto JSON que o modelo devolveu. O servidor não guarda conversa; quem a
// guarda é a tela, e a manda de volta a cada "ajuste isto".
type MockGenerationTurn struct {
	Prompt string `json:"prompt"`
	Output string `json:"output"`
}

// MockGenerationRequest é o corpo de POST /api/collections/{id}/mocks/generate
// e da prévia. RequestIDs (requisições desta coleção que ganham mock novo) e
// MockIDs (mocks com código desta coleção a rever) são juntos os alvos.
type MockGenerationRequest struct {
	Prompt               string   `json:"prompt"`
	RequestIDs           []string `json:"requestIds"`
	MockIDs              []string `json:"mockIds"`
	IncludeExampleBodies bool     `json:"includeExampleBodies"`
	IncludeRequestBodies bool     `json:"includeRequestBodies"`
	// IncludeLastResponses deixa o contexto usar, para a requisição alvo sem
	// exemplo salvo, as últimas respostas que ela recebeu (do histórico): o
	// status, o Content-Type e o corpo limpo, nada mais da execução. Ausente
	// vale falso — quem não conhece o campo (um cliente antigo) continua sem
	// histórico nenhum no contexto; a tela o manda ligado e deixa desligar.
	IncludeLastResponses bool                 `json:"includeLastResponses"`
	Language             string               `json:"language"`
	Turns                []MockGenerationTurn `json:"turns"`
	// Provider e Model são o que a tela mostrou antes de a pessoa clicar.
	// Opcionais; presentes e diferentes da configuração ativa, a rota
	// responde 409 changed em vez de mandar o contexto a outro destino.
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
	// Service, presente, troca o destino da geração: em vez de mocks com
	// código, os arquivos de um serviço em contêiner no modo preset (novo, ou
	// o serviço desta coleção a rever). Ausente é o destino de sempre — quem
	// não conhece o campo continua gerando mocks.
	Service *ServiceGeneration `json:"service,omitempty"`
}

func (r MockGenerationRequest) Validate() error {
	if err := validateGenerationPrompt(r.Prompt); err != nil {
		return err
	}
	targets := len(r.RequestIDs) + len(r.MockIDs)
	// A revisão de um serviço aceita zero alvos: os arquivos atuais dele são
	// o alvo ("corrija o erro do console" não precisa de requisição marcada).
	revisesService := r.Service != nil && r.Service.ServiceID != ""
	if targets == 0 && !revisesService {
		return i18n.New("escolha ao menos uma requisição ou um mock para gerar")
	}
	if targets > MaxMockGenerationTargets {
		return i18n.Errorf("uma geração pode ter até %d alvos", MaxMockGenerationTargets)
	}
	if len(r.Turns) > MaxMockGenerationTurns {
		return i18n.Errorf("a conversa pode levar até %d turnos anteriores", MaxMockGenerationTurns)
	}
	for _, t := range r.Turns {
		if err := validateGenerationPrompt(t.Prompt); err != nil {
			return err
		}
	}
	return nil
}

// validateGenerationPrompt confere o texto de um pedido à IA — o da geração e
// o de cada turno anterior da conversa: não pode vir vazio nem passar de
// MaxMockGenerationPromptBytes.
func validateGenerationPrompt(prompt string) error {
	if len(prompt) == 0 {
		return i18n.New("escreva o pedido para a IA")
	}
	if len(prompt) > MaxMockGenerationPromptBytes {
		return i18n.Errorf("o pedido passa do limite de %d KiB", MaxMockGenerationPromptBytes>>10)
	}
	return nil
}

// MockGenerationTarget é um alvo da geração, com o id curto (T1, T2…) pelo
// qual o modelo se refere a ele. Exatamente um de RequestID (mock novo para a
// requisição) e MockID (mock com código a rever) vem preenchido.
type MockGenerationTarget struct {
	ID        string `json:"id"`
	Method    string `json:"method"`
	Path      string `json:"path"`
	RequestID string `json:"requestId"`
	MockID    string `json:"mockId"`
}

// MockGenerationPreview é a resposta da prévia: o texto exato do bloco de
// contexto que iria ao provedor, o tamanho dele, os alvos e os avisos no
// idioma do pedido, e para onde ele iria e se cabe. A prévia nunca chama um
// provedor de nuvem (de um local pode consultar a janela, com prazo curto).
type MockGenerationPreview struct {
	Context  string                 `json:"context"`
	Bytes    int                    `json:"bytes"`
	Targets  []MockGenerationTarget `json:"targets"`
	Warnings []string               `json:"warnings"`
	// Provider e Model são os da configuração ativa; Endpoint e Destination,
	// para onde a geração iria (decidido no servidor).
	Provider    string `json:"provider"`
	Model       string `json:"model"`
	Endpoint    string `json:"endpoint"`
	Destination string `json:"destination"`
	// EstimatedTokens é a estimativa conservadora (llm.EstimateTokens) do
	// prompt de sistema, do contexto, da conversa e do pedido.
	EstimatedTokens int `json:"estimatedTokens"`
	// ContextWindow é a janela do modelo, em tokens; 0 é desconhecida.
	ContextWindow int `json:"contextWindow"`
	// Fit diz se o pedido cabe na janela (MockGenerationFit*).
	Fit string `json:"fit"`
}

// Se o pedido cabe na janela do modelo (MockGenerationPreview.Fit).
const (
	// MockGenerationFitOK: cabe com folga para a resposta.
	MockGenerationFitOK = "ok"
	// MockGenerationFitTight: a estimativa conservadora mais a resposta
	// passa da janela; pode voltar cortada.
	MockGenerationFitTight = "tight"
	// MockGenerationFitTooBig: nem a estimativa otimista cabe com uma resposta
	// mínima.
	MockGenerationFitTooBig = "too-big"
	// MockGenerationFitUnknown: a janela do modelo não é conhecida.
	MockGenerationFitUnknown = "unknown"
)

// Nomes dos eventos SSE (text/event-stream) da geração.
const (
	MockGenerationEventStatus = "status"
	MockGenerationEventResult = "result"
	MockGenerationEventError  = "error"
)

// Etapas do evento status da geração.
const (
	MockGenerationSending = "sending"
	// MockGenerationWaiting repete-se como batimento (Chars 0) durante carga de
	// modelo local ou leitura do contexto.
	MockGenerationWaiting  = "waiting"
	MockGenerationThinking = "thinking"
	MockGenerationWriting  = "writing"
)

// MockGenerationStatus é o evento status: em que etapa a geração está e
// quantos caracteres já chegaram.
type MockGenerationStatus struct {
	Stage string `json:"stage"`
	Chars int    `json:"chars"`
}

// MockSyntaxError é um erro de sintaxe no código de um mock, achado pelo
// trabalhador do sandbox sem rodar o código. Line e Column contam a partir
// de 1, no código como a pessoa o vê; 0 é posição desconhecida.
type MockSyntaxError struct {
	Message string `json:"message"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
}

// GeneratedMock é um mock do rascunho que a geração devolve. Nada é gravado:
// a pessoa revê, testa e só então cria (ou, com Replaces, atualiza o mock
// revisto). Error é o erro de sintaxe do código, se houver — o mock continua
// no rascunho para a pessoa ajustar.
type GeneratedMock struct {
	Target   string           `json:"target"`
	Method   string           `json:"method"`
	Path     string           `json:"path"`
	Name     string           `json:"name"`
	Code     string           `json:"code"`
	Replaces string           `json:"replaces"`
	Error    *MockSyntaxError `json:"error"`
}

// MockGenerationUsage são os tokens da geração. Só tokens, sem custo em
// dinheiro: uma tabela de preços embutida envelheceria.
type MockGenerationUsage struct {
	InputTokens         int64 `json:"inputTokens"`
	OutputTokens        int64 `json:"outputTokens"`
	CacheReadTokens     int64 `json:"cacheReadTokens"`
	CacheCreationTokens int64 `json:"cacheCreationTokens"`
}

// MockGenerationResult é o evento result da geração: o rascunho, o estado
// inicial proposto (texto JSON de objeto, ou vazio), as notas do modelo, os
// avisos do servidor e o texto JSON que o modelo devolveu, para o próximo
// turno da conversa.
type MockGenerationResult struct {
	Mocks      []GeneratedMock     `json:"mocks"`
	State      string              `json:"state"`
	Notes      string              `json:"notes"`
	Warnings   []string            `json:"warnings"`
	Output     string              `json:"output"`
	Model      string              `json:"model"`
	Usage      MockGenerationUsage `json:"usage"`
	DurationMS int64               `json:"durationMs"`
	// Service é o servidor do rascunho, só no destino serviço (o pedido com
	// service); aí Mocks vem vazio e State vazio.
	Service *GeneratedService `json:"service,omitempty"`
}
