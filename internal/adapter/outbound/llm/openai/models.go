package openai

import (
	"context"
	"crypto/sha256"
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	sdk "github.com/openai/openai-go/v4"

	"github.com/lasfh/resqui/internal/adapter/outbound/llm/aihttp"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

const (
	// modelsCacheTTL é quanto a lista viva guardada vale para KnownModels:
	// depois disso, a aba mostra a fixa até o próximo clique.
	modelsCacheTTL = 5 * time.Minute
	// maxModelsRead é quantos itens da resposta se olham. A OpenAI lista
	// algumas centenas; o teto só impede que uma resposta estranha faça o
	// Resqui percorrer uma lista sem fim.
	maxModelsRead = 2000
	// maxModelsListed é quantos modelos vão para a tela.
	maxModelsListed = 200
	// maxListBodyBytes é o tamanho máximo do corpo de GET /v1/models. A lista
	// real tem dezenas de KiB; o SDK lê o corpo inteiro antes de decodificar,
	// e o teto é o que impede um servidor hostil de esgotar a memória.
	maxListBodyBytes = 4 << 20
)

// modelCache guarda a última lista viva, pela impressão da chave que a pediu:
// trocar a chave na aba da IA faz a lista guardada deixar de valer.
type modelCache struct {
	mu          sync.Mutex
	fingerprint [sha256.Size]byte
	fetchedAt   time.Time
	list        []ai.AIModel
}

// knownModel guarda metadados estáticos de modelos OpenAI que a API não expõe
// em /v1/models (nome de exibição, janela e suporte a raciocínio).
type knownModel struct {
	id          string
	name        string
	window      int
	maxOutput   int
	noReasoning bool
}

// knownModels são os modelos de conversa e raciocínio da documentação de
// hoje, na ordem em que a tela os mostra (os recomendados primeiro).
var knownModels = []knownModel{
	{id: "gpt-6.3-astra", name: "GPT-6.3 Astra", window: 1_050_000, maxOutput: 128_000},
	{id: "gpt-6.2-sol", name: "GPT-6.2 Sol", window: 1_050_000, maxOutput: 128_000},
	{id: "gpt-6.1-terra", name: "GPT-6.1 Terra", window: 1_050_000, maxOutput: 128_000},
	{id: "gpt-6-luna", name: "GPT-6 Luna", window: 1_050_000, maxOutput: 128_000},
	{id: "gpt-5.5", name: "GPT-5.5", window: 1_050_000, maxOutput: 128_000},
	{id: "gpt-5.4-mini", name: "GPT-5.4 mini", window: 400_000, maxOutput: 128_000},
	// chat-latest não lista suporte a raciocínio ("Reasoning token
	// support" falta na página dele): mandar reasoning a ele pode ser 400. A
	// janela é menor que a dos GPT-6 (400 mil, com entrada de até 272 mil).
	{id: "chat-latest", name: "ChatGPT (chat-latest)", window: 400_000, maxOutput: 128_000, noReasoning: true},
}

// dateSuffixPattern é o "-AAAA-MM-DD" das versões fixas de um modelo
// (gpt-6.2-sol-2026-11-04): valem o que vale o modelo.
var dateSuffixPattern = regexp.MustCompile(`-\d{4}-\d{2}-\d{2}$`)

// lookupKnownModel devolve o que se sabe do modelo, pelo id ou pelo id sem a
// data.
func lookupKnownModel(id string) (knownModel, bool) {
	base := dateSuffixPattern.ReplaceAllString(id, "")
	for _, k := range knownModels {
		if k.id == id || k.id == base {
			return k, true
		}
	}
	return knownModel{}, false
}

// Window é a janela do modelo de cfg pela tabela dos modelos conhecidos, sem
// chamar a OpenAI (a prévia não fala com um provedor de nuvem). Zero para
// os outros: a OpenAI não informa a janela pela API.
func (c *Client) Window(_ context.Context, cfg ai.AIProviderSettings) llm.Window {
	k, ok := lookupKnownModel(cfg.Model)
	if !ok {
		return llm.Window{}
	}
	return llm.Window{ContextTokens: k.window, MaxOutputTokens: k.maxOutput}
}

// Models busca a lista viva (GET /v1/models), filtra modelos de conversa e
// raciocínio e atualiza o cache. Sem chave ou em erro, devolve ai.AIFallbackModelsFor.
func (c *Client) Models(ctx context.Context, _ ai.AIProviderSettings) ai.AIModelList {
	l := i18n.FromContext(ctx)
	fallback := func(reason error) ai.AIModelList {
		return ai.AIModelList{Provider: ai.AIProviderOpenAI, Models: ai.AIFallbackModelsFor(ai.AIProviderOpenAI),
			Detail: i18n.Localize(reason, l)}
	}
	cred := c.resolveCredential(ctx)
	if cred.source == ai.AICredentialNone {
		return fallback(cred.reason)
	}
	list, err := c.fetchModels(ctx, cred.value)
	if err != nil {
		return fallback(err)
	}
	if len(list) == 0 {
		return fallback(i18n.New("a OpenAI não listou nenhum modelo de conversa para esta chave"))
	}
	return ai.AIModelList{Provider: ai.AIProviderOpenAI, Models: list, Live: true}
}

// KnownModels devolve a lista viva em cache para a chave atual ou a lista
// fixa, sem chamar a OpenAI.
func (c *Client) KnownModels(ctx context.Context, _ ai.AIProviderSettings) ai.AIModelList {
	if cred := c.resolveCredential(ctx); cred.source != ai.AICredentialNone {
		if list, ok := c.fromCache(cred.value); ok {
			return ai.AIModelList{Provider: ai.AIProviderOpenAI, Models: list, Live: true}
		}
	}
	return ai.AIModelList{Provider: ai.AIProviderOpenAI, Models: ai.AIFallbackModelsFor(ai.AIProviderOpenAI)}
}

// Test confere a chave com a chamada mais barata que há, a mesma lista de
// modelos (zero token). Prova que a chave é aceita, não que há crédito: isso
// só uma geração mostra. Um 403 por falta de api.model.read também prova que
// a chave vale — ela só não lista. O erro é um *llm.Error.
func (c *Client) Test(ctx context.Context, _ ai.AIProviderSettings) error {
	cred := c.resolveCredential(ctx)
	if cred.source == ai.AICredentialNone {
		return &llm.Error{Kind: ai.AIErrorNoCredential, Err: cred.reason}
	}
	_, err := c.fetchModels(ctx, cred.value)
	if errors.Is(err, errListForbidden) {
		return nil
	}
	return err
}

// fetchModels pede GET /v1/models com a chave dada, filtra, ordena e guarda no
// cache. O erro é um *llm.Error.
func (c *Client) fetchModels(ctx context.Context, key string) ([]ai.AIModel, error) {
	ctx, watchdog := aihttp.Watch(ctx, c.listTimeouts)
	defer watchdog.Stop()
	call := &sdkCall{watchdog: watchdog, limit: maxListBodyBytes, key: key}
	svc := c.modelService(call)
	page, err := svc.List(ctx)
	if err != nil {
		return nil, c.classify(ctx, err, watchdog, key, "")
	}
	list := c.filterModels(page.Data)
	c.models.mu.Lock()
	c.models.fingerprint, c.models.fetchedAt, c.models.list = sha256.Sum256([]byte(key)), c.now(), list
	c.models.mu.Unlock()
	return slices.Clone(list), nil
}

// fromCache devolve a lista guardada, se ainda vale para esta chave.
func (c *Client) fromCache(key string) ([]ai.AIModel, bool) {
	c.models.mu.Lock()
	defer c.models.mu.Unlock()
	if c.models.fetchedAt.IsZero() || c.models.fingerprint != sha256.Sum256([]byte(key)) ||
		c.now().Sub(c.models.fetchedAt) > modelsCacheTTL {
		return nil, false
	}
	return slices.Clone(c.models.list), true
}

// chatPrefixes e excludedKeywords filtram /v1/models por nome, pois a API não
// informa as capacidades de cada modelo.
var (
	chatPrefixes     = []string{"gpt-", "chat-latest", "ft:gpt-"}
	excludedKeywords = []string{"embedding", "moderation", "image", "dall-e", "realtime", "live", "audio",
		"transcribe", "tts", "whisper", "translate", "search", "cyber", "rosalind", "sora", "instruct"}
)

// isChatModel diz se o id é de um modelo de conversa ou raciocínio.
func isChatModel(id string) bool {
	lower := strings.ToLower(id)
	ok := len(lower) > 1 && lower[0] == 'o' && lower[1] >= '0' && lower[1] <= '9'
	for _, p := range chatPrefixes {
		ok = ok || strings.HasPrefix(lower, p)
	}
	if !ok {
		return false
	}
	for _, p := range excludedKeywords {
		if strings.Contains(lower, p) {
			return false
		}
	}
	// Os "pro" (gpt-5.5-pro, gpt-5.4-pro, gpt-5.2-pro…) não servem à
	// geração: pelas páginas deles, o 5.5-pro não tem streaming e os outros
	// não têm structured_outputs, e a OpenAI manda usá-los em background
	// (que guarda os dados mesmo com store false). Só a palavra inteira:
	// "preview" e "prod" não são "pro". Num fine-tune (ft:base:org:sufixo:id)
	// o sufixo é escolhido pela pessoa, e não diz nada do modelo.
	return strings.HasPrefix(lower, "ft:") || !slices.Contains(strings.Split(lower, "-"), "pro")
}

// filterModels escolhe os modelos que servem à geração: id válido pela regra
// da OpenAI (o que não passa é descartado, nunca consertado: ele iria no corpo
// do pedido), de conversa, sem data de desligamento vencida, sem repetição.
// Os conhecidos vêm primeiro, na ordem da tabela; os outros, pelo id.
func (c *Client) filterModels(data []sdk.Model) []ai.AIModel {
	now := c.now()
	seen := map[string]bool{}
	var knownSeen, others []ai.AIModel
	for i, m := range data {
		if i >= maxModelsRead {
			break
		}
		if m.ID == "" || seen[m.ID] || !ai.ValidAIModelIDFor(ai.AIProviderOpenAI, m.ID) || !isChatModel(m.ID) {
			continue
		}
		if !m.ShutdownDate.IsZero() && m.ShutdownDate.Before(now) {
			continue
		}
		seen[m.ID] = true
		k, ok := lookupKnownModel(m.ID)
		if ok && k.id == m.ID {
			knownSeen = append(knownSeen, ai.AIModel{ID: m.ID, Name: k.name, ContextLength: k.window})
			continue
		}
		// Sem nome de exibição na API: o id é o nome. Uma versão com data
		// herda a janela do modelo.
		others = append(others, ai.AIModel{ID: m.ID, Name: m.ID, ContextLength: k.window})
	}
	order := func(id string) int {
		return slices.IndexFunc(knownModels, func(k knownModel) bool { return k.id == id })
	}
	slices.SortFunc(knownSeen, func(a, b ai.AIModel) int { return order(a.ID) - order(b.ID) })
	slices.SortFunc(others, func(a, b ai.AIModel) int { return strings.Compare(a.ID, b.ID) })
	list := append(knownSeen, others...)
	if len(list) > maxModelsListed {
		list = list[:maxModelsListed]
	}
	if list == nil {
		list = []ai.AIModel{}
	}
	return list
}
