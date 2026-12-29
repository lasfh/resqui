package gemini

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/llm/aihttp"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

const (
	modelsCacheTTL   = 5 * time.Minute
	maxModelPages    = 10
	maxModelsRead    = 2000
	maxModelsListed  = 200
	maxListBodyBytes = 4 << 20
)

type modelCache struct {
	mu          sync.Mutex
	fingerprint [sha256.Size]byte
	fetchedAt   time.Time
	list        []ai.AIModel
	limits      map[string]llm.Window
}

type knownModel struct {
	id        string
	name      string
	window    int
	maxOutput int
}

var knownModels = []knownModel{
	{id: "gemini-4-carbon", name: "Gemini 4 Carbon", window: 1_048_576, maxOutput: 65_536},
	{id: "gemini-4-neon", name: "Gemini 4 Neon", window: 1_048_576, maxOutput: 65_536},
	{id: "gemini-4-hydrogen", name: "Gemini 4 Hydrogen", window: 1_048_576, maxOutput: 65_536},
	{id: "gemini-helium", name: "Gemini Helium", window: 1_048_576, maxOutput: 65_536},
	{id: "gemini-3.8-flash", name: "Gemini 3.8 Flash", window: 1_048_576, maxOutput: 65_536},
	{id: "gemini-3.7-flash", name: "Gemini 3.7 Flash", window: 1_048_576, maxOutput: 65_536},
	{id: "gemini-3.6-flash", name: "Gemini 3.6 Flash", window: 1_048_576, maxOutput: 65_536},
	{id: "gemini-3.5-flash-lite", name: "Gemini 3.5 Flash-Lite", window: 1_048_576, maxOutput: 65_536},
	{id: "gemini-2.5-flash-lite", name: "Gemini 2.5 Flash-Lite", window: 1_048_576, maxOutput: 65_536},
}

var versionSuffixPattern = regexp.MustCompile(`(-\d{4}-\d{2}-\d{2}|-\d{3}|-preview)$`)

func lookupKnownModel(id string) (knownModel, bool) {
	base := versionSuffixPattern.ReplaceAllString(id, "")
	for _, k := range knownModels {
		if k.id == id || k.id == base {
			return k, true
		}
	}
	return knownModel{}, false
}

// Window devolve os limites do modelo a partir do cache vivo (quando válido) ou
// da tabela estática, sem chamar a rede.
func (c *Client) Window(ctx context.Context, cfg ai.AIProviderSettings) llm.Window {
	if cred := c.resolveCredential(ctx); cred.source != ai.AICredentialNone {
		if w, ok := c.windowFromCache(cred.value, cfg.Model); ok && w.ContextTokens > 0 {
			return w
		}
	}
	k, ok := lookupKnownModel(cfg.Model)
	if !ok {
		return llm.Window{}
	}
	return llm.Window{ContextTokens: k.window, MaxOutputTokens: k.maxOutput}
}

func (c *Client) windowFromCache(key, id string) (llm.Window, bool) {
	c.models.mu.Lock()
	defer c.models.mu.Unlock()
	if c.models.fetchedAt.IsZero() || c.models.fingerprint != sha256.Sum256([]byte(key)) ||
		c.now().Sub(c.models.fetchedAt) > modelsCacheTTL {
		return llm.Window{}, false
	}
	w, ok := c.models.limits[id]
	return w, ok
}

// Models consulta GET /models (paginado), filtra modelos de conversa e atualiza
// o cache. Sem chave ou em erro, devolve a lista fixa com o motivo.
func (c *Client) Models(ctx context.Context, _ ai.AIProviderSettings) ai.AIModelList {
	l := i18n.FromContext(ctx)
	fallback := func(reason error) ai.AIModelList {
		return ai.AIModelList{
			Provider: ai.AIProviderGemini,
			Models:   ai.AIFallbackModelsFor(ai.AIProviderGemini),
			Detail:   i18n.Localize(reason, l),
		}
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
		return fallback(i18n.New("o Gemini não listou nenhum modelo de conversa para esta chave"))
	}
	return ai.AIModelList{Provider: ai.AIProviderGemini, Models: list, Live: true}
}

// KnownModels devolve a lista viva em cache para a chave atual ou a lista fixa,
// sem chamar a API do Gemini.
func (c *Client) KnownModels(ctx context.Context, _ ai.AIProviderSettings) ai.AIModelList {
	if cred := c.resolveCredential(ctx); cred.source != ai.AICredentialNone {
		if list, ok := c.fromCache(cred.value); ok {
			return ai.AIModelList{Provider: ai.AIProviderGemini, Models: list, Live: true}
		}
	}
	return ai.AIModelList{Provider: ai.AIProviderGemini, Models: ai.AIFallbackModelsFor(ai.AIProviderGemini)}
}

// Test valida a chave chamando a listagem de modelos (zero tokens gastos).
func (c *Client) Test(ctx context.Context, _ ai.AIProviderSettings) error {
	cred := c.resolveCredential(ctx)
	if cred.source == ai.AICredentialNone {
		return &llm.Error{Kind: ai.AIErrorNoCredential, Err: cred.reason}
	}
	_, err := c.fetchModels(ctx, cred.value)
	return err
}

type modelItem struct {
	Name                       string   `json:"name"`
	DisplayName                string   `json:"displayName"`
	InputTokenLimit            int64    `json:"inputTokenLimit"`
	OutputTokenLimit           int64    `json:"outputTokenLimit"`
	SupportedGenerationMethods []string `json:"supportedGenerationMethods"`
}

type modelPage struct {
	Models        []modelItem `json:"models"`
	NextPageToken string      `json:"nextPageToken"`
}

func (c *Client) fetchModels(ctx context.Context, key string) ([]ai.AIModel, error) {
	ctx, watchdog := aihttp.Watch(ctx, c.listTimeouts)
	defer watchdog.Stop()

	baseURL, err := aihttp.RouteURL(c.base(), "/models")
	if err != nil {
		return nil, &llm.Error{Kind: ai.AIErrorUpstream, Err: err}
	}

	var all []modelItem
	pageToken := ""
	for page := 0; page < maxModelPages && len(all) < maxModelsRead; page++ {
		q := url.Values{}
		q.Set("pageSize", "200")
		if pageToken != "" {
			q.Set("pageToken", pageToken)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"?"+q.Encode(), nil)
		if err != nil {
			return nil, c.classify(ctx, err, watchdog, key, "")
		}
		req.Header.Set(apiKeyHeader, key)

		resp, err := c.http.Do(req)
		if err != nil {
			return nil, c.classify(ctx, err, watchdog, key, "")
		}
		if resp.StatusCode != http.StatusOK {
			apiErr := readAPIError(resp, key)
			resp.Body.Close()
			return nil, c.fromFailure(apiErr, "")
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxListBodyBytes+1))
		resp.Body.Close()
		if readErr != nil {
			return nil, c.classify(ctx, readErr, watchdog, key, "")
		}
		if len(body) > maxListBodyBytes {
			c.cfg.Log.Warn("resposta do Gemini grande demais; descartada", "bytes", len(body))
			return nil, &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.New("a resposta do Gemini passou do tamanho esperado e foi descartada")}
		}
		var parsed modelPage
		if json.Unmarshal(body, &parsed) != nil {
			c.cfg.Log.Warn("resposta do Gemini num formato inesperado")
			return nil, &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.New("a resposta do Gemini veio num formato inesperado")}
		}
		all = append(all, parsed.Models...)
		if parsed.NextPageToken == "" {
			break
		}
		pageToken = parsed.NextPageToken
	}

	list, limits := filterModels(all)
	c.models.mu.Lock()
	c.models.fingerprint = sha256.Sum256([]byte(key))
	c.models.fetchedAt = c.now()
	c.models.list = list
	c.models.limits = limits
	c.models.mu.Unlock()
	return slices.Clone(list), nil
}

func (c *Client) fromCache(key string) ([]ai.AIModel, bool) {
	c.models.mu.Lock()
	defer c.models.mu.Unlock()
	if c.models.fetchedAt.IsZero() || c.models.fingerprint != sha256.Sum256([]byte(key)) ||
		c.now().Sub(c.models.fetchedAt) > modelsCacheTTL {
		return nil, false
	}
	return slices.Clone(c.models.list), true
}

var excludedKeywords = []string{
	"embedding", "imagen", "image", "veo", "tts", "audio",
	"live", "aqa", "robotics", "computer-use", "translate",
}

func isChatModel(id string, methods []string) bool {
	if !strings.HasPrefix(id, "gemini-") {
		return false
	}
	for _, kw := range excludedKeywords {
		if strings.Contains(id, kw) {
			return false
		}
	}
	if len(methods) > 0 && !slices.Contains(methods, "generateContent") {
		return false
	}
	return true
}

func filterModels(data []modelItem) ([]ai.AIModel, map[string]llm.Window) {
	seen := map[string]bool{}
	limits := map[string]llm.Window{}
	var knownSeen, others []ai.AIModel
	for i, m := range data {
		if i >= maxModelsRead {
			break
		}
		id, _ := strings.CutPrefix(m.Name, "models/")
		id = strings.TrimSpace(id)
		if id == "" || seen[id] || !ai.ValidAIModelIDFor(ai.AIProviderGemini, id) || !isChatModel(id, m.SupportedGenerationMethods) {
			continue
		}
		seen[id] = true

		k, isKnown := lookupKnownModel(id)
		window := int(aihttp.ClampTokens(m.InputTokenLimit))
		if window == 0 && isKnown {
			window = k.window
		}
		maxOut := int(aihttp.ClampTokens(m.OutputTokenLimit))
		if maxOut == 0 && isKnown {
			maxOut = k.maxOutput
		}
		if window > 0 || maxOut > 0 {
			limits[id] = llm.Window{ContextTokens: window, MaxOutputTokens: maxOut}
		}

		if isKnown && k.id == id {
			knownSeen = append(knownSeen, ai.AIModel{ID: id, Name: k.name, ContextLength: window})
			continue
		}
		name := aihttp.CleanDisplayText(m.DisplayName, 0)
		if name == "" {
			name = id
		}
		others = append(others, ai.AIModel{ID: id, Name: name, ContextLength: window})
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
	return list, limits
}
