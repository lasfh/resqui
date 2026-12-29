package ai

const (
	// AICredentialSaved é a chave salva no Resqui (ou token opcional do LM Studio).
	AICredentialSaved = "saved"
	// AICredentialEnvAPIKey é ANTHROPIC_API_KEY, OPENAI_API_KEY, GOOGLE_API_KEY ou GEMINI_API_KEY (Variable indica qual).
	AICredentialEnvAPIKey = "env-api-key"
	// AICredentialEnvAuthToken é ANTHROPIC_AUTH_TOKEN.
	AICredentialEnvAuthToken = "env-auth-token"
	// AICredentialProfile é o perfil do `ant auth login` em disco.
	AICredentialProfile = "profile"
	AICredentialNone    = "none"
	// AICredentialNotNeeded indica provedor local sem exigência de credencial.
	AICredentialNotNeeded = "not-needed"
)

// AICredential diz de onde viria a credencial, sem o valor dela.
type AICredential struct {
	// Source é uma das constantes AICredential*.
	Source string `json:"source"`
	// Hint é o final da chave (AIKeyHint), só com Source saved.
	Hint string `json:"hint,omitempty"`
	// Profile é o nome do perfil do ant, só com Source profile.
	Profile string `json:"profile,omitempty"`
	// Detail é o motivo de não haver credencial, com Source none, no idioma
	// do pedido.
	Detail string `json:"detail,omitempty"`
	// Variable é o nome da variável de ambiente de onde a credencial veio
	// (ANTHROPIC_API_KEY, ANTHROPIC_AUTH_TOKEN, OPENAI_API_KEY, GOOGLE_API_KEY,
	// GEMINI_API_KEY), só com as fontes env-*: a tela diz qual, em vez de supor
	// a da Anthropic.
	Variable string `json:"variable,omitempty"`
}

// AIStatus é a resposta de GET /api/ai e das rotas que mudam a configuração.
// Os campos de antes dos outros provedores descrevem o provedor ATIVO;
// Providers descreve todos os provedores, sempre na ordem de AIProviders.
type AIStatus struct {
	// Provider é o provedor ativo (AIProvider*).
	Provider   string       `json:"provider"`
	Credential AICredential `json:"credential"`
	Model      string       `json:"model"`
	Effort     string       `json:"effort"`
	// TestEndpoint é verdadeiro quando o destino não é a API de produção, e
	// sim o servidor de teste de RESQUI_ANTHROPIC_BASE_URL,
	// RESQUI_OPENAI_BASE_URL ou RESQUI_GEMINI_BASE_URL: a tela avisa.
	TestEndpoint bool `json:"testEndpoint"`
	// BaseURL é o endereço do servidor do provedor local ativo; vazio nos de
	// destino fixo.
	BaseURL string `json:"baseURL"`
	// Endpoint é o destino que a tela mostra ("api.anthropic.com",
	// "http://127.0.0.1:11434"), decidido pelo cliente do provedor.
	Endpoint string `json:"endpoint"`
	// Destination é AIDestinationThisMachine ou AIDestinationInternet,
	// decidido no servidor: a tela não adivinha pela URL.
	Destination string `json:"destination"`
	// EffortSupported diz se o esforço vale no provedor ativo (não vale nos
	// locais: o modelo usa o padrão dele).
	EffortSupported bool `json:"effortSupported"`
	// Local diz se o provedor ativo roda nesta máquina.
	Local bool `json:"local"`
	// TokenRemoved é verdadeiro só na resposta do PUT que trocou o endereço
	// do LM Studio e, com isso, apagou o token salvo dele.
	TokenRemoved bool `json:"tokenRemoved,omitempty"`
	// Providers são todos os provedores, na ordem de AIProviders.
	Providers []AIProviderStatus `json:"providers"`
}

// AIProviderStatus é um provedor na lista de AIStatus: a configuração dele,
// o destino e de onde viria a credencial — nunca a chave.
type AIProviderStatus struct {
	ID              string `json:"id"`
	Model           string `json:"model"`
	Effort          string `json:"effort"`
	BaseURL         string `json:"baseURL"`
	Endpoint        string `json:"endpoint"`
	Destination     string `json:"destination"`
	EffortSupported bool   `json:"effortSupported"`
	Local           bool   `json:"local"`
	TestEndpoint    bool   `json:"testEndpoint"`
	// KeyAllowed diz se o provedor aceita uma chave salva (todos, menos o
	// Ollama); KeyRequired, se gerar exige uma (Anthropic, OpenAI e Gemini; o
	// token do LM Studio é opcional).
	KeyAllowed  bool         `json:"keyAllowed"`
	KeyRequired bool         `json:"keyRequired"`
	Credential  AICredential `json:"credential"`
}

// AIModel é um modelo que a pessoa pode escolher. Os campos opcionais vêm dos
// provedores locais, que sabem mais do modelo do que os de nuvem dizem.
type AIModel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// ContextLength é a janela de contexto, em tokens, quando se sabe (no LM
	// Studio, a da instância carregada).
	ContextLength int `json:"contextLength,omitempty"`
	// Loaded diz que o modelo está carregado agora (LM Studio).
	Loaded bool `json:"loaded,omitempty"`
	// Detail é um texto curto e já limpo: tamanho e quantização.
	Detail string `json:"detail,omitempty"`
	// Unavailable é por que o modelo não pode ser escolhido (um modelo da
	// nuvem do Ollama), já no idioma do pedido. Vazio é escolhível.
	Unavailable string `json:"unavailable,omitempty"`
}

// AIModelList é a resposta de GET /api/ai/models. Live diz se a lista veio do
// provedor agora ou é a fixa (AIFallbackModelsFor); Detail, por que não veio;
// Provider, de qual provedor ela é.
type AIModelList struct {
	Provider string    `json:"provider"`
	Models   []AIModel `json:"models"`
	Live     bool      `json:"live"`
	Detail   string    `json:"detail,omitempty"`
}

// AIFallbackModels é a lista que a tela mostra quando a da Anthropic não
// pode ser lida (sem credencial, sem rede). Função, e não variável, para
// ninguém alterar a lista de todos por engano.
func AIFallbackModels() []AIModel {
	return []AIModel{
		{ID: "claude-opus-5-5", Name: "Claude Opus 5.5"},
		{ID: "claude-sonnet-5-5", Name: "Claude Sonnet 5.5"},
		{ID: "claude-haiku-5-5", Name: "Claude Haiku 5.5"},
		{ID: "claude-fable-5-2", Name: "Claude Fable 5.2"},
	}
}

// AIFallbackModelsFor devolve a lista fixa de um provedor (vazia e não nula
// para provedores locais, que dependem dos modelos instalados na máquina).
func AIFallbackModelsFor(provider string) []AIModel {
	switch provider {
	case AIProviderAnthropic:
		return AIFallbackModels()
	case AIProviderOpenAI:
		return []AIModel{
			{ID: "gpt-6.3-astra", Name: "GPT-6.3 Astra"},
			{ID: "gpt-6.2-sol", Name: "GPT-6.2 Sol"},
			{ID: "gpt-6.1-terra", Name: "GPT-6.1 Terra"},
			{ID: "gpt-6-luna", Name: "GPT-6 Luna"},
		}
	case AIProviderGemini:
		return []AIModel{
			{ID: "gemini-4-carbon", Name: "Gemini 4 Carbon"},
			{ID: "gemini-4-neon", Name: "Gemini 4 Neon"},
			{ID: "gemini-4-hydrogen", Name: "Gemini 4 Hydrogen"},
			{ID: "gemini-3.8-flash", Name: "Gemini 3.8 Flash"},
		}
	default:
		return []AIModel{}
	}
}

// AITestResult é a resposta de POST /api/ai/test que deu certo.
type AITestResult struct {
	OK bool `json:"ok"`
}

// Tipos de erro da IA (campo kind de AIError).
const (
	AIErrorNoCredential = "no-credential"
	AIErrorAuth         = "auth"
	AIErrorPermission   = "permission"
	AIErrorBilling      = "billing"
	// AIErrorModel inclui modelo inexistente/sem acesso ou não escolhido em provedor local.
	AIErrorModel      = "model"
	AIErrorRate       = "rate"
	AIErrorOverloaded = "overloaded"
	AIErrorNetwork    = "network"
	AIErrorRefusal    = "refusal"
	AIErrorTruncated  = "truncated"
	AIErrorUpstream   = "upstream"
	AIErrorBusy       = "busy"
	AIErrorContext    = "context"
	// AIErrorChanged indica que o provedor ou modelo ativo mudou entre a tela e o envio.
	AIErrorChanged = "changed"
)

// AIError é o corpo de erro das rotas de IA e do evento error da geração.
// A mensagem nunca inclui a chave nem o corpo enviado ao provedor.
type AIError struct {
	Error string `json:"error"`
	Kind  string `json:"kind"`
}
