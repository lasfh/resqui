package claude

import (
	"context"
	"crypto/sha256"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/anthropics/anthropic-sdk-go/v2"

	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

const (
	// modelsCacheTTL é quanto a lista viva guardada vale: é o que
	// KnownModels mostra ao abrir a aba da IA, e o que a geração consulta
	// para saber o que o modelo aceita. Depois disso, a lista é pedida de
	// novo só num clique (Models) ou por uma geração.
	modelsCacheTTL = 5 * time.Minute
	// maxModels é até onde a paginação vai. A Anthropic tem dezenas; o teto
	// só impede que uma resposta estranha faça o Resqui paginar sem fim.
	maxModels = 1000
	// maxModelName é o tamanho do nome de exibição que vai para a tela.
	maxModelName = 100
)

// capability é o que a geração precisa saber de um modelo para não mandar a
// ele um parâmetro que ele recusa com 400.
type capability struct {
	structuredOutputs bool
	adaptive          bool
	effort            map[string]bool
	// window e maxOutput são a janela de entrada e o teto de max_tokens
	// que a lista diz do modelo (max_input_tokens, max_tokens): é o que
	// Window devolve, sem chamar ninguém.
	window, maxOutput int
}

// supported diz se o modelo tem tudo o que a geração usa: saída estruturada,
// pensamento adaptativo e os três esforços que a tela oferece.
func (c capability) supported() bool {
	return c.structuredOutputs && c.adaptive &&
		c.effort[ai.AIEffortLow] && c.effort[ai.AIEffortMedium] && c.effort[ai.AIEffortHigh]
}

// modelCache guarda a última lista viva, por credencial.
type modelCache struct {
	mu           sync.Mutex
	fingerprint  [sha256.Size]byte
	fetchedAt    time.Time
	list         []ai.AIModel
	capabilities map[string]capability
}

// Models busca a lista viva (/v1/models), filtrada pelas capacidades exigidas,
// e atualiza o cache. Sem credencial ou em falha, devolve ai.AIFallbackModels.
func (c *Client) Models(ctx context.Context) ai.AIModelList {
	l := i18n.FromContext(ctx)
	cred := c.resolve(ctx)
	if cred.source == sourceNone {
		return ai.AIModelList{Models: ai.AIFallbackModels(), Detail: i18n.Localize(cred.reason, l)}
	}
	list, _, err := c.fetchModels(ctx, cred)
	if err != nil {
		return ai.AIModelList{Models: ai.AIFallbackModels(), Detail: i18n.Localize(err, l)}
	}
	return liveList(list, l)
}

// KnownModels devolve a lista viva em cache para a credencial atual ou
// ai.AIFallbackModels, sem chamar a Anthropic.
func (c *Client) KnownModels(ctx context.Context) ai.AIModelList {
	cred := c.resolve(ctx)
	if cred.source != sourceNone {
		if list, _, ok := c.fromCache(cred); ok {
			return liveList(list, i18n.FromContext(ctx))
		}
	}
	return ai.AIModelList{Models: ai.AIFallbackModels()}
}

// liveList é a resposta de uma lista viva, pedida agora ou guardada. Vazia
// — a organização não tem modelo que sirva à geração —, vira a fixa, com o
// motivo.
func liveList(list []ai.AIModel, l i18n.Locale) ai.AIModelList {
	if len(list) == 0 {
		return ai.AIModelList{Models: ai.AIFallbackModels(),
			Detail: i18n.T(l, "a Anthropic não listou nenhum modelo com saída estruturada, pensamento adaptativo e esforço")}
	}
	return ai.AIModelList{Models: list, Live: true}
}

// fromCache devolve a lista guardada, se ainda vale para esta credencial.
func (c *Client) fromCache(cred credential) ([]ai.AIModel, map[string]capability, bool) {
	c.models.mu.Lock()
	defer c.models.mu.Unlock()
	if c.models.fetchedAt.IsZero() || c.models.fingerprint != cred.fingerprint() ||
		c.now().Sub(c.models.fetchedAt) > modelsCacheTTL {
		return nil, nil, false
	}
	return append([]ai.AIModel(nil), c.models.list...), c.models.capabilities, true
}

// fetchModels pede a lista viva (GET /v1/models, paginada pelo SDK) e a guarda no
// cache. Devolve os modelos que servem à geração e as capacidades de todos —
// a geração confere por elas o que pode mandar mesmo a um modelo que a pessoa
// escreveu à mão.
func (c *Client) fetchModels(ctx context.Context, cred credential) ([]ai.AIModel, map[string]capability, error) {
	cli := c.sdk(cred)
	pager := cli.Beta.Models.ListAutoPaging(ctx, anthropic.BetaModelListParams{Limit: anthropic.Int(100)})
	list := []ai.AIModel{}
	caps := map[string]capability{}
	for n := 0; n < maxModels && pager.Next(); n++ {
		m := pager.Current()
		if !ai.ValidAIModelID(m.ID) {
			continue
		}
		e := m.Capabilities.Effort
		cp := capability{
			structuredOutputs: m.Capabilities.StructuredOutputs.Supported,
			adaptive:          m.Capabilities.Thinking.Types.Adaptive.Supported,
			effort: map[string]bool{
				ai.AIEffortLow:    e.Supported && e.Low.Supported,
				ai.AIEffortMedium: e.Supported && e.Medium.Supported,
				ai.AIEffortHigh:   e.Supported && e.High.Supported,
			},
			window:    clampTokens(m.MaxInputTokens),
			maxOutput: clampTokens(m.MaxTokens),
		}
		caps[m.ID] = cp
		if !cp.supported() || string(m.Lifecycle) == "retired" {
			continue
		}
		list = append(list, ai.AIModel{ID: m.ID, Name: displayName(m.DisplayName, m.ID)})
	}
	if err := pager.Err(); err != nil {
		return nil, nil, c.classify(ctx, err, cred, "")
	}
	c.models.mu.Lock()
	c.models.fingerprint, c.models.fetchedAt = cred.fingerprint(), c.now()
	c.models.list, c.models.capabilities = list, caps
	c.models.mu.Unlock()
	return append([]ai.AIModel(nil), list...), caps, nil
}

// capabilityOf devolve o que se sabe do modelo, pelo cache ou por uma lista
// nova. ok falso é não saber — a lista falhou ou não traz o modelo —, e então
// a geração manda tudo e deixa a Anthropic dizer o que recusa.
func (c *Client) capabilityOf(ctx context.Context, cred credential, id string) (capability, bool) {
	_, caps, ok := c.fromCache(cred)
	if !ok {
		var err error
		if _, caps, err = c.fetchModels(ctx, cred); err != nil {
			return capability{}, false
		}
	}
	cp, ok := caps[id]
	return cp, ok
}

// displayName é o nome que a tela mostra, sem caractere de controle e com
// teto: vem de fora.
func displayName(name, id string) string {
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name))
	if r := []rune(name); len(r) > maxModelName {
		name = string(r[:maxModelName])
	}
	if name == "" {
		return id
	}
	return name
}

// Test confere a credencial com uma chamada barata (listar modelos com limite
// 1), sem gastar tokens de geração. Prova que a credencial é aceita, não que
// há crédito: isso só uma geração mostra. O erro é um *Error.
func (c *Client) Test(ctx context.Context) error {
	cred := c.resolve(ctx)
	if cred.source == sourceNone {
		return &Error{Kind: ai.AIErrorNoCredential, Err: cred.reason}
	}
	cli := c.sdk(cred)
	if _, err := cli.Models.List(ctx, anthropic.ModelListParams{Limit: anthropic.Int(1)}); err != nil {
		return c.classify(ctx, err, cred, "")
	}
	return nil
}

// maxWindowTokens é o maior número de tokens que se aceita como janela ou
// teto de saída vindos da lista: o valor é de fora, e um absurdo não pode
// virar conta errada na prévia.
const maxWindowTokens = 100_000_000

// clampTokens leva um número de tokens da lista para a faixa de 0 a
// maxWindowTokens.
func clampTokens(n int64) int {
	return int(min(max(n, 0), maxWindowTokens))
}
