package lmstudio

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/lasfh/resqui/internal/adapter/outbound/llm/aihttp"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// modelsPath é a lista nativa do LM Studio 0.4.0 ou mais novo. É a única
// que diz o tipo do modelo (llm, embedding, decision) e a janela da instância
// carregada; a /v1/models mistura os de embeddings sem como distingui-los
// (medido).
const modelsPath = "/api/v1/models"

// Tetos da lista, que vem de fora: um servidor na porta pode mandar o que
// quiser.
const (
	// maxListBytes é quanto se lê do corpo da lista. A medida nesta
	// máquina, com quatro modelos, tem 3 KiB; cada modelo tem perto de 1 KiB.
	maxListBytes = 8 << 20
	// maxModels é quantos modelos de conversa a lista guarda. Ninguém tem
	// mais que algumas dezenas baixados; com isso a tela não trava num
	// servidor que mande milhares.
	maxModels = 500
	// maxWindow é o teto de uma janela informada: nenhum modelo passa de
	// alguns milhões de tokens, e um número absurdo não pode virar
	// max_tokens.
	maxWindow = 1 << 26
	// maxDetail é o tamanho do texto de tamanho e quantização.
	maxDetail = 40
)

// localModel é um modelo de conversa da lista, já conferido e limpo.
type localModel struct {
	id, name, detail string
	// maxWindow é o máximo do modelo (max_context_length).
	maxWindow int
	// window é a da instância carregada (loaded_instances[].config
	// .context_length), a menor quando há mais de uma; zero sem instância.
	window int
}

// modelList é o que GET /api/v1/models trouxe.
type modelList struct {
	models []localModel
	// types guarda o tipo dos modelos que não são de conversa (embedding,
	// decision), para a geração explicar por que um id da lista não serve.
	types map[string]string
}

// find devolve o modelo de conversa id.
func (l modelList) find(id string) (localModel, bool) {
	for _, m := range l.models {
		if m.id == id {
			return m, true
		}
	}
	return localModel{}, false
}

// fetchModels consulta GET /api/v1/models com prazo curto e devolve lista, base e token.
func (c *Client) fetchModels(ctx context.Context, cfg ai.AIProviderSettings) (modelList, string, string, error) {
	base, err := c.base(cfg)
	if err != nil {
		return modelList{}, "", "", err
	}
	token, err := c.token(ctx)
	if err != nil {
		return modelList{}, base, "", &llm.Error{Kind: ai.AIErrorNoCredential, Err: err}
	}
	ctx, watchdog := aihttp.Watch(ctx, aihttp.Timeouts{Total: c.quick})
	defer watchdog.Stop()
	req, err := c.newRequest(ctx, http.MethodGet, base, modelsPath, token, nil)
	if err != nil {
		return modelList{}, base, token, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		if watchdog.Cause() != nil {
			return modelList{}, base, token, c.timeoutError(watchdog.Cause(), base, true)
		}
		return modelList{}, base, token, c.connectionError(ctx, nil, err, base, token)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return modelList{}, base, token, c.statusError(aihttp.ReadError(resp, token), base, "", token != "")
	}
	l, found, err := readList(watchdog.Body(resp.Body))
	switch {
	case watchdog.Cause() != nil:
		return modelList{}, base, token, c.timeoutError(watchdog.Cause(), base, true)
	case err != nil && ctx.Err() != nil:
		return modelList{}, base, token, &llm.Error{Kind: ai.AIErrorUpstream, Err: errCanceled}
	case err != nil || !found:
		// Sem o array models: o LM Studio antigo (200 com {"error":
		// "Unexpected endpoint…"}, medido) ou outro programa na porta.
		c.cfg.Log.Warn("a lista do LM Studio não veio no formato da API 0.4.0", "address", base)
		return modelList{}, base, token, &llm.Error{Kind: ai.AIErrorUpstream, Err: errVersion(base)}
	}
	return l, base, token, nil
}

// listItem é um modelo de GET /api/v1/models, nos campos que o Resqui
// usa (medidos no LM Studio 0.4.31).
type listItem struct {
	Type             string          `json:"type"`
	Key              string          `json:"key"`
	DisplayName      string          `json:"display_name"`
	ParamsString     string          `json:"params_string"`
	Quantization     json.RawMessage `json:"quantization"`
	MaxContextLength int             `json:"max_context_length"`
	LoadedInstances  []struct {
		Config struct {
			ContextLength int `json:"context_length"`
		} `json:"config"`
	} `json:"loaded_instances"`
}

// readList lê o corpo da lista em fluxo, um modelo por vez, até
// maxListBytes e maxModels de conversa: um servidor que mande cem mil
// modelos não faz o Resqui decodificar todos. found diz se havia o array
// models, que é o que prova que o servidor é um LM Studio 0.4.0 ou mais novo.
func readList(r io.Reader) (l modelList, found bool, err error) {
	dec := json.NewDecoder(io.LimitReader(r, maxListBytes))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return modelList{}, false, errBadFormat
	}
	l = modelList{models: []localModel{}, types: map[string]string{}}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return modelList{}, false, errBadFormat
		}
		if key, _ := tok.(string); key != "models" {
			var ignore json.RawMessage
			if err := dec.Decode(&ignore); err != nil {
				return modelList{}, false, errBadFormat
			}
			continue
		}
		if tok, err := dec.Token(); err != nil || tok != json.Delim('[') {
			return modelList{}, false, errBadFormat
		}
		found = true
		seen := map[string]bool{}
		for dec.More() {
			var raw json.RawMessage
			if err := dec.Decode(&raw); err != nil {
				return modelList{}, false, errBadFormat
			}
			var it listItem
			if json.Unmarshal(raw, &it) != nil {
				// Um item fora da forma é pulado; os outros ainda servem.
				continue
			}
			if !ai.ValidAIModelIDFor(ai.AIProviderLMStudio, it.Key) || it.Key == "" || seen[it.Key] {
				// O id não é consertado: com caractere de controle ou de
				// caminho, ele não é de modelo nenhum que a pessoa baixou.
				continue
			}
			seen[it.Key] = true
			if it.Type != "llm" {
				if len(l.types) < maxModels {
					l.types[it.Key] = aihttp.CleanID(it.Type)
				}
				continue
			}
			l.models = append(l.models, modelFromItem(it))
			if len(l.models) >= maxModels {
				// Já chega: o resto do corpo nem é lido.
				return l, true, nil
			}
		}
		return l, true, nil
	}
	return l, found, nil
}

// modelFromItem limpa um item de conversa da lista.
func modelFromItem(it listItem) localModel {
	m := localModel{id: it.Key, maxWindow: validWindow(it.MaxContextLength)}
	m.name = aihttp.CleanDisplayText(it.DisplayName, 0)
	if m.name == "" {
		m.name = it.Key
	}
	var parts []string
	if p := aihttp.CleanDisplayText(it.ParamsString, maxDetail); p != "" {
		parts = append(parts, p)
	}
	if q := aihttp.CleanDisplayText(quantizationName(it.Quantization), maxDetail); q != "" {
		parts = append(parts, q)
	}
	m.detail = aihttp.CleanDisplayText(strings.Join(parts, " · "), maxDetail)
	for _, inst := range it.LoadedInstances {
		if j := validWindow(inst.Config.ContextLength); j > 0 && (m.window == 0 || j < m.window) {
			// A menor: com duas instâncias, não se sabe qual atende, e a
			// conta da janela tem de valer para as duas.
			m.window = j
		}
	}
	if m.window == 0 && len(it.LoadedInstances) > 0 {
		// Carregado sem dizer a janela: carregado, com janela desconhecida.
		m.window = -1
	}
	return m
}

// quantizationName lê a quantização, que no 0.4.31 é {"name": "4bit", …} e
// pode ser texto noutra versão.
func quantizationName(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var obj struct {
		Name string `json:"name"`
	}
	if json.Unmarshal(raw, &obj) == nil {
		return obj.Name
	}
	return ""
}

// validWindow devolve a janela informada se ela for plausível; zero se não.
func validWindow(n int) int {
	if n <= 0 || n > maxWindow {
		return 0
	}
	return n
}

// toUI converte a lista no formato da rota: a janela é a da instância
// carregada quando há uma — é ela que a geração vai usar —, e o máximo do
// modelo quando não há.
func (l modelList) toUI() []ai.AIModel {
	out := make([]ai.AIModel, 0, len(l.models))
	for _, m := range l.models {
		am := ai.AIModel{ID: m.id, Name: m.name, Detail: m.detail, Loaded: m.window != 0, ContextLength: m.maxWindow}
		if m.window > 0 {
			am.ContextLength = m.window
		}
		out = append(out, am)
	}
	return out
}

// Models pede a lista ao servidor: só os modelos de conversa (type llm), com
// o tamanho e a quantização, a janela e se estão carregados. Nunca falha: sem
// resposta, Live é falso e Detail diz o que fazer no LM Studio. Com resposta,
// Live é verdadeiro mesmo sem modelo nenhum — a tela ensina a baixar um.
func (c *Client) Models(ctx context.Context, cfg ai.AIProviderSettings) ai.AIModelList {
	l, _, _, err := c.fetchModels(ctx, cfg)
	if err != nil {
		return ai.AIModelList{Provider: ai.AIProviderLMStudio, Models: ai.AIFallbackModelsFor(ai.AIProviderLMStudio),
			Detail: i18n.Localize(err, i18n.FromContext(ctx))}
	}
	return ai.AIModelList{Provider: ai.AIProviderLMStudio, Models: l.toUI(), Live: true}
}

// KnownModels reutiliza Models porque a consulta em loopback é barata e não envia
// dados da coleção.
func (c *Client) KnownModels(ctx context.Context, cfg ai.AIProviderSettings) ai.AIModelList {
	return c.Models(ctx, cfg)
}

// Test confere que há um LM Studio 0.4.0 ou mais novo no endereço, que o
// token (quando a autenticação está ligada) vale, e que o modelo escolhido
// está lá e é de conversa. Não gera nada: uma geração de teste dispararia a
// carga do modelo, que leva segundos ou minutos e ocupa a memória.
func (c *Client) Test(ctx context.Context, cfg ai.AIProviderSettings) error {
	l, base, _, err := c.fetchModels(ctx, cfg)
	if err != nil {
		return err
	}
	if cfg.Model == "" {
		return nil
	}
	_, err = l.verify(cfg.Model, base)
	return err
}

// verify garante que id é um modelo llm da lista; sem isso, o LM Studio
// responderia 200 usando outro modelo já carregado.
func (l modelList) verify(id, base string) (localModel, error) {
	if m, ok := l.find(id); ok {
		return m, nil
	}
	if modelType, ok := l.types[id]; ok {
		return localModel{}, &llm.Error{Kind: ai.AIErrorModel,
			Err: i18n.Errorf("o modelo %q do LM Studio não é de conversa (tipo %s): escolha um modelo de tipo llm na aba da IA", id, modelType)}
	}
	return localModel{}, &llm.Error{Kind: ai.AIErrorModel,
		Err: i18n.Errorf("o modelo %q não está no LM Studio em %s: baixe-o no aplicativo ou escolha outro na aba da IA", id, base)}
}

// Window é a janela da instância carregada do modelo de cfg e o max_tokens
// que a geração pediria: com instância, min(16384, janela); sem instância, a
// janela é desconhecida (zero) — a carga automática usa o padrão do
// aplicativo, que a API não diz — e a saída é a de outputWithoutWindow. Sem modelo ou
// sem resposta, zero.
func (c *Client) Window(ctx context.Context, cfg ai.AIProviderSettings) llm.Window {
	if cfg.Model == "" {
		return llm.Window{}
	}
	l, _, _, err := c.fetchModels(ctx, cfg)
	if err != nil {
		return llm.Window{}
	}
	m, ok := l.find(cfg.Model)
	if !ok {
		return llm.Window{}
	}
	if m.window <= 0 {
		return llm.Window{MaxOutputTokens: outputWithoutWindow}
	}
	return llm.Window{ContextTokens: m.window, MaxOutputTokens: min(llm.ReservedOutputTokens, m.window)}
}
