// Package ai define modelos de domínio, regras de validação de provedores,
// contratos de geração e histórico de chat para geração assistida por IA de
// mocks e serviços.
package ai

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// DefaultAIModel é o modelo de quem nunca escolheu outro, sem sufixo de data
// para não prender a instalação a uma versão descontinuada.
const DefaultAIModel = "claude-opus-5-5"

// Esforços aceitos; o padrão é enviado explicitamente porque o padrão da
// Anthropic varia por modelo.
const (
	AIEffortLow     = "low"
	AIEffortMedium  = "medium"
	AIEffortHigh    = "high"
	DefaultAIEffort = AIEffortMedium
)

// AISettings é a escolha de modelo e esforço da Anthropic. A chave fica no
// keyring do SO (com fallback no SQLite) e nunca volta num GET (ver AICredential).
type AISettings struct {
	Model  string `json:"model"`
	Effort string `json:"effort"`
}

// DefaultAISettings é a configuração de quem nunca mexeu na aba da IA.
func DefaultAISettings() AISettings {
	return AISettings{Model: DefaultAIModel, Effort: DefaultAIEffort}
}

// modelIDPattern é a forma de um id de modelo da Anthropic. Restringir os
// caracteres impede que o campo carregue outra coisa para dentro do corpo
// mandado à API ou da mensagem de erro que o repete.
var modelIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{0,99}$`)

// ValidAIModelID diz se id tem a forma de um id de modelo.
func ValidAIModelID(id string) bool { return modelIDPattern.MatchString(id) }

// ValidAIEffort diz se e é um esforço aceito.
func ValidAIEffort(e string) bool {
	return e == AIEffortLow || e == AIEffortMedium || e == AIEffortHigh
}

// Validate recusa modelo e esforço fora da forma aceita.
func (s AISettings) Validate() error {
	if !ValidAIModelID(s.Model) {
		return i18n.New("modelo inválido: use o id do modelo, como claude-opus-5-5")
	}
	if !ValidAIEffort(s.Effort) {
		return i18n.Errorf("esforço inválido: %q (use low, medium ou high)", s.Effort)
	}
	return nil
}

// Provedores de IA persistidos no banco e expostos na API. AISettings e
// AISettingsUpdate.Apply mantêm o formato histórico da Anthropic.
const (
	AIProviderAnthropic = "anthropic"
	AIProviderOpenAI    = "openai"
	AIProviderGemini    = "gemini"
	AIProviderLMStudio  = "lmstudio"
	AIProviderOllama    = "ollama"
	DefaultAIProvider   = AIProviderAnthropic
)

// AIProviders devolve os provedores na ordem de toda lista (a da tela, a de
// AIStatus.Providers). Função, e não variável, para ninguém mudar a lista de
// todos por engano.
func AIProviders() []string {
	return []string{AIProviderAnthropic, AIProviderOpenAI, AIProviderGemini, AIProviderLMStudio, AIProviderOllama}
}

// ValidAIProvider diz se p é um provedor conhecido.
func ValidAIProvider(p string) bool {
	switch p {
	case AIProviderAnthropic, AIProviderOpenAI, AIProviderGemini, AIProviderLMStudio, AIProviderOllama:
		return true
	}
	return false
}

// ValidateAIProvider recusa um provedor desconhecido, com a lista dos que
// valem.
func ValidateAIProvider(p string) error {
	if !ValidAIProvider(p) {
		return i18n.Errorf("provedor de IA desconhecido: %q (use anthropic, openai, gemini, lmstudio ou ollama)", p)
	}
	return nil
}

// ValidateAIKeyProvider recusa gravar ou apagar a chave de um provedor que
// não aceita chave: o desconhecido e o Ollama, cujo servidor local não confere
// chave nenhuma — guardar uma seria só mais um segredo no arquivo.
func ValidateAIKeyProvider(p string) error {
	if err := ValidateAIProvider(p); err != nil {
		return err
	}
	if !AIProviderKeyAllowed(p) {
		return i18n.New("o Ollama local não usa chave de API")
	}
	return nil
}

// AIProviderIsLocal diz se o provedor roda nesta máquina (LM Studio, Ollama):
// tem endereço configurável, não tem esforço nem modelo padrão.
func AIProviderIsLocal(p string) bool {
	return p == AIProviderLMStudio || p == AIProviderOllama
}

// AIProviderHasEffort diz se o esforço (low, medium, high) vale no provedor.
// Nos locais não: os nomes dos níveis de raciocínio mudam de um modelo para
// outro, e mandar um que o modelo não tem é erro — o modelo usa o padrão dele.
func AIProviderHasEffort(p string) bool {
	return p == AIProviderAnthropic || p == AIProviderOpenAI || p == AIProviderGemini
}

// AIProviderKeyAllowed diz se o provedor aceita uma chave salva: todos, menos
// o Ollama, cujo servidor local não confere chave nenhuma.
func AIProviderKeyAllowed(p string) bool {
	return p == AIProviderAnthropic || p == AIProviderOpenAI || p == AIProviderGemini || p == AIProviderLMStudio
}

// AIProviderKeyRequired diz se gerar exige uma credencial (Anthropic, OpenAI,
// Gemini). O token do LM Studio é opcional: só quem ligou a autenticação no
// aplicativo precisa dele.
func AIProviderKeyRequired(p string) bool {
	return p == AIProviderAnthropic || p == AIProviderOpenAI || p == AIProviderGemini
}

// Padrões dos provedores além da Anthropic.
const (
	DefaultOpenAIModel     = "gpt-6.2-sol"
	DefaultGeminiModel     = "gemini-4-neon"
	DefaultLMStudioBaseURL = "http://127.0.0.1:1234"
	DefaultOllamaBaseURL   = "http://127.0.0.1:11434"
)

// DefaultAIBaseURL é o endereço padrão de um provedor local; "" nos de
// destino fixo.
func DefaultAIBaseURL(p string) string {
	switch p {
	case AIProviderLMStudio:
		return DefaultLMStudioBaseURL
	case AIProviderOllama:
		return DefaultOllamaBaseURL
	}
	return ""
}

// Destinos de uma chamada (AIStatus.Destination), decididos no servidor.
const (
	AIDestinationThisMachine = "this-machine"
	AIDestinationInternet    = "internet"
)

// AIProviderSettings é a configuração de UM provedor, como o cliente dele a
// recebe: lida do banco uma vez por pedido, pela rota, e passada adiante.
// Só campos de texto, para continuar comparável com ==.
type AIProviderSettings struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	// Effort é "" nos locais.
	Effort string `json:"effort"`
	// BaseURL só existe nos locais, já normalizada (NormalizeAILocalBaseURL).
	BaseURL string `json:"baseURL,omitempty"`
}

// DefaultAIProviderSettings é a configuração de quem nunca mexeu no provedor:
// na Anthropic, a de hoje (DefaultAISettings); na OpenAI, DefaultOpenAIModel
// com o esforço padrão; nos locais, sem modelo — gerar sem escolher um é
// erro, antes de chamar — e com o endereço padrão.
func DefaultAIProviderSettings(provider string) AIProviderSettings {
	switch provider {
	case AIProviderAnthropic:
		return AIProviderSettings{Provider: provider, Model: DefaultAIModel, Effort: DefaultAIEffort}
	case AIProviderOpenAI:
		return AIProviderSettings{Provider: provider, Model: DefaultOpenAIModel, Effort: DefaultAIEffort}
	case AIProviderGemini:
		return AIProviderSettings{Provider: provider, Model: DefaultGeminiModel, Effort: DefaultAIEffort}
	case AIProviderLMStudio, AIProviderOllama:
		return AIProviderSettings{Provider: provider, BaseURL: DefaultAIBaseURL(provider)}
	}
	return AIProviderSettings{Provider: provider}
}

// Formas de id de modelo além da Anthropic (modelIDPattern). Permitem ":",
// "/", "@", "_" e maiúsculas usados por OpenAI/LM Studio/Ollama, bloqueando
// espaços, controles, "?", "#" e "%".
var (
	openAIModelPattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
	geminiModelPattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}$`)
	lmStudioModelPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:@/-]{0,199}$`)
	ollamaModelPattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,199}$`)
)

// ValidAIModelIDFor diz se id tem a forma de um id de modelo do provedor. A
// regra da Anthropic é a de ValidAIModelID, sem mudança. Nos locais, "" vale
// (ainda não escolhido), e um id com ".." , "//" ou "/" no fim não vale:
// parece caminho, e não é de modelo nenhum.
func ValidAIModelIDFor(provider, id string) bool {
	switch provider {
	case AIProviderAnthropic:
		return ValidAIModelID(id)
	case AIProviderOpenAI:
		return openAIModelPattern.MatchString(id)
	case AIProviderGemini:
		return !strings.Contains(id, "..") && geminiModelPattern.MatchString(id)
	case AIProviderLMStudio, AIProviderOllama:
		if id == "" {
			return true
		}
		if strings.Contains(id, "..") || strings.Contains(id, "//") || strings.HasSuffix(id, "/") {
			return false
		}
		if provider == AIProviderLMStudio {
			return lmStudioModelPattern.MatchString(id)
		}
		return ollamaModelPattern.MatchString(id)
	}
	return false
}

// Validate recusa provedor, modelo, esforço e endereço fora da forma do
// provedor. A mensagem nunca repete o endereço: ele pode ter vindo com senha.
func (s AIProviderSettings) Validate() error {
	if err := ValidateAIProvider(s.Provider); err != nil {
		return err
	}
	if !ValidAIModelIDFor(s.Provider, s.Model) {
		if s.Provider == AIProviderAnthropic {
			return i18n.New("modelo inválido: use o id do modelo, como claude-opus-5-5")
		}
		return i18n.New("modelo inválido: use o id do modelo como a lista de modelos o mostra")
	}
	if AIProviderHasEffort(s.Provider) {
		if !ValidAIEffort(s.Effort) {
			return i18n.Errorf("esforço inválido: %q (use low, medium ou high)", s.Effort)
		}
	} else if s.Effort != "" {
		return i18n.New("o esforço não vale para os provedores locais: o modelo usa o padrão dele")
	}
	if !AIProviderIsLocal(s.Provider) {
		if s.BaseURL != "" {
			return i18n.New("o endereço do servidor só vale para o LM Studio e o Ollama")
		}
		return nil
	}
	base, err := NormalizeAILocalBaseURL(s.BaseURL)
	if err != nil {
		return err
	}
	if base != s.BaseURL {
		// Só se grava e só se usa a forma normalizada: é ela que a tela
		// mostra e que os clientes comparam.
		return errLocalAddress
	}
	return nil
}

// MaxAIBaseURLBytes é o tamanho máximo do endereço de um servidor local.
const MaxAIBaseURLBytes = 200

// errLocalAddress é a recusa de um endereço que não é desta máquina, ou que
// traz o que um endereço de servidor local não precisa. Uma frase só, sem o
// valor: dizer qual parte falhou ajudaria pouco, e repetir o valor poderia
// expor uma senha colada junto.
var errLocalAddress = i18n.New("o endereço tem de ser desta máquina — http://127.0.0.1, http://[::1] ou http://localhost, com a porta — e sem usuário, senha, caminho ou parâmetros")

// NormalizeAILocalBaseURL confere e normaliza o endereço de um servidor local
// (LM Studio, Ollama) para esquema://host:porta. "" devolve "" (padrão).
//
// Aceita apenas host literal 127.0.0.1, ::1 ou localhost (sem DNS, aliases como
// 127.1/2130706433/::ffff:127.0.0.1 ou zona IPv6), porta explícita 1..65535 e
// nenhum userinfo, query, fragmento, opaque ou caminho além de "/". O cliente
// revalida e o discador local recusa IPs fora de loopback.
func NormalizeAILocalBaseURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if len(raw) > MaxAIBaseURLBytes || !utf8.ValidString(raw) {
		return "", errLocalAddress
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Opaque != "" || u.User != nil ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "" ||
		(u.Path != "" && u.Path != "/") || (u.RawPath != "" && u.RawPath != "/") {
		return "", errLocalAddress
	}
	host := strings.ToLower(u.Hostname())
	switch host {
	case "127.0.0.1", "localhost":
	case "::1":
		host = "[::1]"
	default:
		return "", errLocalAddress
	}
	if u.Host != u.Hostname()+":"+u.Port() && u.Host != "["+u.Hostname()+"]:"+u.Port() {
		// Sobra algo no Host além de host e porta (uma zona de IPv6, por
		// exemplo): não é a forma simples que a regra aceita.
		return "", errLocalAddress
	}
	port := u.Port()
	if port == "" || len(port) > 5 || strings.Trim(port, "0123456789") != "" {
		return "", errLocalAddress
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 || port[0] == '0' {
		return "", errLocalAddress
	}
	return u.Scheme + "://" + host + ":" + port, nil
}

// AISettingsUpdate é o corpo de PUT /api/ai: campo ausente não mexe no que
// está gravado, como em todo PUT de configuração do projeto. Com Provider, os
// campos presentes valem para aquele provedor, e ele passa a ser o ativo (só
// {"provider": "x"} é "trocar de provedor"); sem Provider, valem para o
// ativo. BaseURL só vale nos provedores locais.
type AISettingsUpdate struct {
	Provider *string `json:"provider,omitempty"`
	Model    *string `json:"model,omitempty"`
	Effort   *string `json:"effort,omitempty"`
	BaseURL  *string `json:"baseURL,omitempty"`
}

// ApplyTo devolve current (a configuração de um provedor) com os campos
// presentes em u, já conferidos pela regra daquele provedor. Provider não
// entra aqui: quem decide de qual provedor é current é a rota.
//
// Um esforço num provedor local e um endereço num provedor de destino fixo
// são recusados, e não ignorados: quem os mandou achou que eles valiam. O
// texto vazio passa nos dois casos, porque é o que a tela tem quando o
// campo não se aplica.
func (u AISettingsUpdate) ApplyTo(current AIProviderSettings) (AIProviderSettings, error) {
	local := AIProviderIsLocal(current.Provider)
	if u.Model != nil {
		current.Model = *u.Model
	}
	if u.Effort != nil {
		if local && *u.Effort != "" {
			return AIProviderSettings{}, i18n.New("o esforço não vale para os provedores locais: o modelo usa o padrão dele")
		}
		if !local {
			current.Effort = *u.Effort
		}
	}
	if u.BaseURL != nil {
		if !local {
			if *u.BaseURL != "" {
				return AIProviderSettings{}, i18n.New("o endereço do servidor só vale para o LM Studio e o Ollama")
			}
		} else {
			base, err := NormalizeAILocalBaseURL(*u.BaseURL)
			if err != nil {
				return AIProviderSettings{}, err
			}
			if base == "" {
				base = DefaultAIBaseURL(current.Provider)
			}
			current.BaseURL = base
		}
	}
	if err := current.Validate(); err != nil {
		return AIProviderSettings{}, err
	}
	return current, nil
}

// Apply devolve current com os campos presentes em u, já conferidos. É a
// regra da Anthropic, a de antes dos outros provedores: Provider e BaseURL
// não entram.
func (u AISettingsUpdate) Apply(current AISettings) (AISettings, error) {
	if u.Model != nil {
		current.Model = *u.Model
	}
	if u.Effort != nil {
		current.Effort = *u.Effort
	}
	if err := current.Validate(); err != nil {
		return AISettings{}, err
	}
	return current, nil
}

// MaxAIKeyBytes é o tamanho máximo de uma chave de API salva. As chaves da
// Anthropic têm pouco mais de cem caracteres; o teto só impede que o campo
// vire depósito.
const MaxAIKeyBytes = 512

// AIKeyUpdate é o corpo de PUT /api/ai/key. É a única rota por onde a chave
// entra, e nenhuma por onde ela sai. Provider diz de quem é a chave; vazio é
// a Anthropic (o único provedor que existia), e nunca "o ativo": com duas
// abas abertas, a chave cairia no provedor que a outra escolheu.
type AIKeyUpdate struct {
	APIKey   string `json:"apiKey"`
	Provider string `json:"provider,omitempty"`
}

// ValidateAIKey confere a forma de uma chave antes de gravá-la: de 1 a
// MaxAIKeyBytes bytes, sem espaço nem caractere de controle. Espaço ou quebra
// de linha numa chave é quase sempre um colar malfeito, que só falharia na
// primeira chamada; e um caractere de controle iria parar num header HTTP. A
// mensagem nunca repete a chave.
func ValidateAIKey(key string) error {
	if key == "" {
		return i18n.New("informe a chave de API")
	}
	if len(key) > MaxAIKeyBytes {
		return i18n.Errorf("a chave de API passa do limite de %d bytes", MaxAIKeyBytes)
	}
	if !utf8.ValidString(key) {
		return i18n.New("a chave de API tem caracteres inválidos")
	}
	for _, r := range key {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return i18n.New("a chave de API não pode ter espaço nem caractere de controle")
		}
	}
	return nil
}

// minKeyHintLen é o menor tamanho de chave que ainda mostra o final na
// tela. Numa chave curta — que não é da Anthropic, mas alguém pode colar —,
// quatro caracteres seriam uma fração grande demais do segredo.
const minKeyHintLen = 16

// AIKeyHint é o que a tela mostra de uma chave salva: "…" e os quatro últimos
// caracteres, o bastante para reconhecer qual chave está lá sem expô-la.
func AIKeyHint(key string) string {
	if utf8.RuneCountInString(key) < minKeyHintLen {
		return "…"
	}
	runes := []rune(key)
	return "…" + string(runes[len(runes)-4:])
}
