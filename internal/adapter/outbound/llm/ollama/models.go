package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/lasfh/resqui/internal/adapter/outbound/llm/aihttp"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Tetos do que se lê das consultas ao servidor. Ele é desta máquina, mas a
// porta pode ser de qualquer programa: nada que vem dali é confiável.
const (
	// maxListBody é o maior corpo de /api/tags e /api/ps. Um modelo da lista
	// tem uns 450 bytes (medido); 8 MiB cobrem milhares.
	maxListBody = 8 << 20
	// maxShowBody é o maior corpo de /api/show: ele traz a licença, o
	// modelfile e o template, de dezenas de KiB.
	maxShowBody = 4 << 20
	// maxVersionBody é o maior corpo de /api/version ({"version":"0.40.22"}).
	maxVersionBody = 4 << 10
	// maxListItems é quantos modelos da lista se leem; o resto é ignorado.
	// Ninguém escolhe numa lista de mil.
	maxListItems = 1000
	// maxShowRequests é quantos /api/show uma lista faz quando o /api/tags
	// não traz as capacidades ou a janela (versões antigas do Ollama): cada
	// um é uma chamada, e o prazo curto é um só para todas.
	maxShowRequests = 20
	// maxWindow é a maior janela aceita como verdadeira: bem acima de
	// qualquer modelo real, e longe do estouro nas contas.
	maxWindow = 1 << 24
)

// Capacidades do /api/tags e do /api/show que decidem se um modelo serve à
// geração (types/model/capability.go do Ollama).
const (
	capabilityCompletion = "completion"
	capabilityEmbedding  = "embedding"
)

// listModel é um item de /api/tags (ou o que /api/show diz dele). Só os
// campos usados; o resto do JSON é ignorado.
type listModel struct {
	Name        string `json:"name"`
	Model       string `json:"model"`
	Size        int64  `json:"size"`
	RemoteModel string `json:"remote_model"`
	RemoteHost  string `json:"remote_host"`
	Details     struct {
		ParameterSize     string `json:"parameter_size"`
		QuantizationLevel string `json:"quantization_level"`
		ContextLength     int64  `json:"context_length"`
	} `json:"details"`
	// Capabilities nil é "não veio" (Ollama antigo, que não as põe no
	// /api/tags); vazia é "veio, sem nenhuma".
	Capabilities []string `json:"capabilities"`
}

// modelInfo é o que o cliente sabe de um modelo instalado.
type modelInfo struct {
	id                string
	parameters        string
	quantization      string
	size              int64
	window            int
	capabilities      []string
	capabilitiesKnown bool // as capacidades vieram do servidor
	cloud             bool
}

// isTextModel diz se o modelo gera texto: tem completion e não é de
// embeddings. Sem as capacidades, não se sabe, e não se recusa por um palpite.
func (m modelInfo) isTextModel() bool {
	if !m.capabilitiesKnown {
		return true
	}
	return slices.Contains(m.capabilities, capabilityCompletion) && !slices.Contains(m.capabilities, capabilityEmbedding)
}

// isCloudModel diz se um modelo da lista é da nuvem do Ollama: tem o servidor
// remoto preenchido, ou o nome termina em "cloud" (gpt-oss:20b-cloud,
// gemma4:cloud). Um modelo desses passa pelo endereço local e manda o
// contexto para fora da máquina; na dúvida, é da nuvem.
func isCloudModel(m listModel) bool {
	name := strings.ToLower(m.Name)
	if name == "" {
		name = strings.ToLower(m.Model)
	}
	return m.RemoteHost != "" || m.RemoteModel != "" || strings.HasSuffix(name, "cloud")
}

// toModelInfo transforma um item da lista no que o cliente usa. ok é falso
// quando o nome não tem a forma de um id de modelo do Ollama: ele não é
// consertado, é descartado (o id vai no corpo dos pedidos e nas mensagens).
func toModelInfo(m listModel) (modelInfo, bool) {
	id := m.Name
	if id == "" {
		id = m.Model
	}
	if id == "" || !ai.ValidAIModelIDFor(ai.AIProviderOllama, id) {
		return modelInfo{}, false
	}
	return modelInfo{
		id:                id,
		parameters:        m.Details.ParameterSize,
		quantization:      m.Details.QuantizationLevel,
		size:              m.Size,
		window:            validWindow(m.Details.ContextLength),
		capabilities:      m.Capabilities,
		capabilitiesKnown: m.Capabilities != nil,
		cloud:             isCloudModel(m),
	}, true
}

// validWindow aceita uma janela vinda do servidor só dentro do razoável; fora
// disso é desconhecida.
func validWindow(n int64) int {
	if n <= 0 || n > maxWindow {
		return 0
	}
	return int(n)
}

// query faz uma chamada curta ao servidor (GET sem corpo, ou POST com o corpo
// JSON dado) e devolve a resposta 200 aberta. Toda falha já sai classificada.
// A rota é sempre uma constante: o id do modelo vai no corpo.
func (c *Client) query(ctx context.Context, addr, method, path string, body any, model string) (*http.Response, error) {
	u, err := aihttp.LocalURL(addr, path)
	if err != nil {
		return nil, &llm.Error{Kind: ai.AIErrorUpstream, Err: errInvalidAddress}
	}
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, &llm.Error{Kind: ai.AIErrorUpstream, Err: i18n.Errorf("montar o pedido ao Ollama: %w", err)}
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, reader)
	if err != nil {
		return nil, &llm.Error{Kind: ai.AIErrorUpstream, Err: errInvalidAddress}
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, c.noConnection(ctx, err, addr, false)
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		return nil, c.byStatus(aihttp.ReadError(resp), addr, model, 0)
	}
	return resp, nil
}

// errNotOllama é a resposta 200 que não tem a forma do Ollama: outro programa
// na porta (o LM Studio responde 200 com um erro a rota que não conhece).
func errNotOllama(addr string) error {
	return i18n.Errorf("o servidor em %s não respondeu como um Ollama: confira o endereço na aba IA", addr)
}

// Os dois formatos de lista que não servem; só vão ao log.
var (
	errBodyNotObject = i18n.New("a lista do Ollama não é um objeto JSON")
	errModelsNotList = i18n.New("o campo models da lista do Ollama não é uma lista")
)

// readList lê o corpo de /api/tags (ou /api/ps) em fluxo: só o campo models,
// até maxListItems itens, sem guardar o resto. Uma lista de cem mil modelos
// não vira cem mil itens na memória; o corpo inteiro tem teto. found é falso
// quando o JSON não tem o campo models.
func readList(body io.Reader) (items []listModel, found bool, err error) {
	dec := json.NewDecoder(io.LimitReader(body, maxListBody))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, false, errBodyNotObject
	}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, false, err
		}
		if key, _ := t.(string); key != "models" {
			var ignored json.RawMessage
			if err := dec.Decode(&ignored); err != nil {
				return nil, false, err
			}
			continue
		}
		if t, err := dec.Token(); err != nil || t != json.Delim('[') {
			return nil, false, errModelsNotList
		}
		items = []listModel{}
		for count := 0; dec.More(); count++ {
			if count == maxListItems {
				// O resto nem é lido: fechar o corpo o descarta.
				return items, true, nil
			}
			var raw json.RawMessage
			if err := dec.Decode(&raw); err != nil {
				return nil, false, err
			}
			// Um item fora da forma (uma janela maior que int64, um número
			// em texto) é pulado, como no LM Studio: ele não derruba a lista
			// inteira — e com ela a geração de qualquer outro modelo.
			var m listModel
			if json.Unmarshal(raw, &m) != nil {
				items = append(items, listModel{})
				continue
			}
			items = append(items, m)
		}
		return items, true, nil
	}
	return nil, false, nil
}

// installed lê /api/tags: os modelos que o Ollama tem, na ordem dele.
func (c *Client) installed(ctx context.Context, addr string) ([]modelInfo, error) {
	resp, err := c.query(ctx, addr, http.MethodGet, "/api/tags", nil, "")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	items, found, err := readList(resp.Body)
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, aihttp.ErrTooLarge) {
			return nil, c.noConnection(ctx, err, addr, false)
		}
		c.cfg.Log.Warn("a lista de modelos do Ollama não pôde ser lida", "error", err)
		return nil, &llm.Error{Kind: ai.AIErrorUpstream, Err: errNotOllama(addr)}
	}
	if !found {
		return nil, &llm.Error{Kind: ai.AIErrorUpstream, Err: errNotOllama(addr)}
	}
	var out []modelInfo
	dropped := 0
	for _, m := range items {
		info, ok := toModelInfo(m)
		if !ok {
			dropped++
			continue
		}
		out = append(out, info)
	}
	if dropped > 0 {
		c.cfg.Log.Warn("modelos do Ollama com nome fora da forma de um id foram ignorados", "count", dropped)
	}
	return out, nil
}

// showResponse é o que se usa de /api/show.
type showResponse struct {
	Capabilities []string                   `json:"capabilities"`
	ModelInfo    map[string]json.RawMessage `json:"model_info"`
	RemoteModel  string                     `json:"remote_model"`
	RemoteHost   string                     `json:"remote_host"`
}

// enrich pergunta a /api/show o que /api/tags não trouxe: as capacidades e a
// janela (model_info["<arquitetura>.context_length"]). Um erro deixa o modelo
// como estava: sem saber, não se recusa.
func (c *Client) enrich(ctx context.Context, addr string, m *modelInfo) error {
	resp, err := c.query(ctx, addr, http.MethodPost, "/api/show", map[string]string{"model": m.id}, m.id)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var s showResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxShowBody)).Decode(&s); err != nil {
		return &llm.Error{Kind: ai.AIErrorUpstream, Err: errNotOllama(addr)}
	}
	if !m.capabilitiesKnown && s.Capabilities != nil {
		m.capabilities, m.capabilitiesKnown = s.Capabilities, true
	}
	if s.RemoteHost != "" || s.RemoteModel != "" {
		m.cloud = true
	}
	if m.window == 0 {
		m.window = windowFromShow(s.ModelInfo)
	}
	return nil
}

// windowFromShow acha a janela em model_info: a chave tem o nome da
// arquitetura ("qwen3.context_length"), dito em general.architecture.
func windowFromShow(info map[string]json.RawMessage) int {
	var arch string
	if json.Unmarshal(info["general.architecture"], &arch) == nil && arch != "" {
		var n int64
		if json.Unmarshal(info[arch+".context_length"], &n) == nil {
			return validWindow(n)
		}
	}
	return 0
}

// loadedModels lê /api/ps: os ids dos modelos na memória agora. É só para a
// marca "carregado" da lista; uma falha é lista vazia.
func (c *Client) loadedModels(ctx context.Context, addr string) map[string]bool {
	resp, err := c.query(ctx, addr, http.MethodGet, "/api/ps", nil, "")
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	items, _, err := readList(resp.Body)
	if err != nil {
		return nil
	}
	out := make(map[string]bool, len(items))
	for _, m := range items {
		out[m.Name] = true
		out[m.Model] = true
	}
	return out
}

// withShortTimeout cria um contexto com prazo curto para consultas locais
// (listar/testar).
func (c *Client) withShortTimeout(ctx context.Context) (context.Context, *aihttp.Watchdog) {
	return aihttp.Watch(ctx, aihttp.Timeouts{Total: c.shortTimeout})
}

// unavailableList é a lista de quando o servidor não respondeu ou recusou:
// vazia, Live falso, com a mensagem do provedor no idioma do pedido.
func unavailableList(ctx context.Context, err error) ai.AIModelList {
	return ai.AIModelList{Provider: ai.AIProviderOllama, Models: []ai.AIModel{},
		Detail: i18n.Localize(err, i18n.FromContext(ctx))}
}

// Models pede a lista ao Ollama (GET /api/tags, com /api/show onde faltar a
// capacidade ou a janela, e /api/ps para a marca de carregado), com o prazo
// curto. Ficam os modelos que geram texto; os de embeddings saem; os da
// nuvem ficam, desligados, com o motivo. Live é verdadeiro sempre que o
// servidor respondeu, mesmo sem nenhum modelo: a tela ensina a baixar um.
func (c *Client) Models(ctx context.Context, cfg ai.AIProviderSettings) ai.AIModelList {
	addr, err := base(cfg)
	if err != nil {
		return unavailableList(ctx, err)
	}
	cctx, watchdog := c.withShortTimeout(ctx)
	defer watchdog.Stop()
	infos, err := c.installed(cctx, addr)
	if err != nil {
		return unavailableList(ctx, err)
	}
	showCalls := 0
	for i := range infos {
		if infos[i].cloud || (infos[i].capabilitiesKnown && infos[i].window > 0) {
			continue
		}
		if showCalls == maxShowRequests || cctx.Err() != nil {
			break
		}
		showCalls++
		_ = c.enrich(cctx, addr, &infos[i])
	}
	var loaded map[string]bool
	if cctx.Err() == nil {
		loaded = c.loadedModels(cctx, addr)
	}
	l := i18n.FromContext(ctx)
	list := ai.AIModelList{Provider: ai.AIProviderOllama, Models: []ai.AIModel{}, Live: true}
	for _, m := range infos {
		if !m.isTextModel() {
			continue
		}
		item := ai.AIModel{
			ID:            m.id,
			Name:          aihttp.CleanDisplayText(m.id, 0),
			ContextLength: m.window,
			Loaded:        loaded[m.id],
			Detail:        formatDetail(m, l),
		}
		if m.cloud {
			item.Unavailable = i18n.Localize(errCloudModel, l)
			item.Loaded = false
		}
		list.Models = append(list.Models, item)
	}
	return list
}

// KnownModels é Models: o servidor é desta máquina, a consulta é curta e não
// leva nada da coleção, e uma lista guardada envelheceria a cada ollama
// pull.
func (c *Client) KnownModels(ctx context.Context, cfg ai.AIProviderSettings) ai.AIModelList {
	return c.Models(ctx, cfg)
}

// errCloudModel é o modelo da nuvem do Ollama, recusado na geração e desligado
// na lista.
var errCloudModel = i18n.New("modelos de nuvem do Ollama não são usados: o contexto sairia desta máquina")

// formatDetail é a linha curta de um modelo: parâmetros, quantização e tamanho
// em disco, limpos (vêm de fora e vão à tela).
func formatDetail(m modelInfo, l i18n.Locale) string {
	var parts []string
	if p := aihttp.CleanDisplayText(m.parameters, 20); p != "" {
		parts = append(parts, p)
	}
	if q := aihttp.CleanDisplayText(m.quantization, 20); q != "" {
		parts = append(parts, q)
	}
	if s := formatSize(m.size, l); s != "" {
		parts = append(parts, s)
	}
	return strings.Join(parts, " · ")
}

// formatSize escreve bytes em MB ou GB (base 10, como o ollama list), com a
// vírgula decimal em português e espanhol.
func formatSize(n int64, l i18n.Locale) string {
	const mb, gb = 1_000_000, 1_000_000_000
	var s string
	switch {
	case n <= 0 || n > 1<<50:
		return ""
	case n < gb:
		s = fmt.Sprintf("%d MB", (n+mb/2)/mb)
	case n < 10*gb:
		s = fmt.Sprintf("%.1f GB", float64(n)/gb)
	default:
		s = fmt.Sprintf("%d GB", (n+gb/2)/gb)
	}
	if l != i18n.En {
		s = strings.Replace(s, ".", ",", 1)
	}
	return s
}

// findModel acha o modelo id entre os instalados, completando por /api/show o
// que faltar. "qwen3" casa com "qwen3:latest", como no próprio Ollama. O
// erro já sai classificado; modelo ausente é o tipo model.
func (c *Client) findModel(ctx context.Context, addr, id string) (modelInfo, error) {
	infos, err := c.installed(ctx, addr)
	if err != nil {
		return modelInfo{}, err
	}
	for _, m := range infos {
		if m.id != id && m.id != id+":latest" && strings.TrimSuffix(id, ":latest") != m.id {
			continue
		}
		if !m.cloud && (!m.capabilitiesKnown || m.window == 0) {
			if err := c.enrich(ctx, addr, &m); err != nil {
				c.cfg.Log.Warn("os detalhes do modelo do Ollama não puderam ser lidos", "error", err)
			}
		}
		return m, nil
	}
	return modelInfo{}, &llm.Error{Kind: ai.AIErrorModel, Err: missingModel(id)}
}

// Window é a janela do modelo configurado (o context_length dele) e o teto
// de saída que a geração pede (num_predict). Consulta o servidor com o prazo
// curto; sem modelo, sem servidor ou com um modelo que não serve, é zero —
// desconhecida.
func (c *Client) Window(ctx context.Context, cfg ai.AIProviderSettings) llm.Window {
	if cfg.Model == "" || !ai.ValidAIModelIDFor(ai.AIProviderOllama, cfg.Model) {
		return llm.Window{}
	}
	addr, err := base(cfg)
	if err != nil {
		return llm.Window{}
	}
	cctx, watchdog := c.withShortTimeout(ctx)
	defer watchdog.Stop()
	m, err := c.findModel(cctx, addr, cfg.Model)
	if err != nil || m.cloud || !m.isTextModel() {
		return llm.Window{}
	}
	return llm.Window{ContextTokens: m.window, MaxOutputTokens: defaultNumPredict}
}

// Test confere que há um Ollama no endereço por GET /api/version (responde
// em milissegundos) e, com um modelo escolhido, que ele está instalado, é
// local e gera texto (GET /api/tags). Não toca em modelo nenhum: nada é
// carregado na memória.
func (c *Client) Test(ctx context.Context, cfg ai.AIProviderSettings) error {
	addr, err := base(cfg)
	if err != nil {
		return err
	}
	cctx, watchdog := c.withShortTimeout(ctx)
	defer watchdog.Stop()
	resp, err := c.query(cctx, addr, http.MethodGet, "/api/version", nil, "")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var v struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxVersionBody)).Decode(&v); err != nil || v.Version == "" {
		if cctx.Err() != nil {
			return c.noConnection(cctx, err, addr, false)
		}
		return &llm.Error{Kind: ai.AIErrorUpstream, Err: errNotOllama(addr)}
	}
	c.cfg.Log.Info("conexão com o Ollama conferida", "version", aihttp.CleanID(v.Version))
	if cfg.Model == "" {
		return nil
	}
	// Com um modelo escolhido, o teste também confere que ele serve (instalado,
	// local, de texto), pela mesma conferência da geração e sem carregá-lo:
	// o mesmo que o teste do LM Studio faz, para o botão dizer a mesma coisa
	// nos dois.
	_, err = c.checkModel(cctx, addr, cfg.Model)
	return err
}
