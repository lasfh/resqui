package mockgen

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/service"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// Input contém os dados da coleção lidos pelo chamador. Manter apenas o que
// pode ir ao modelo (ou alimentar o redator) garante que nada além disso vaze.
type Input struct {
	Collection *collection.Collection
	Folders    []*collection.Folder
	Requests   []*collection.Request
	Mocks      []*dommock.Mock
	// Seed fornece apenas as chaves de topo de mock.MockConfig.Seed, nunca valores.
	Seed    string
	Request ai.MockGenerationRequest
	// LastResponses é revalidado pelo construtor (método, status, WebSocket,
	// um por status até MaxLastResponses) e usado só sem exemplo salvo.
	LastResponses map[string][]execution.ReceivedResponse
	// LastStreams contém a sessão SSE/WebSocket mais recente por requisição;
	// nil significa não lido.
	LastStreams map[string]ReceivedStream

	// Environments e Globals alimentam exclusivamente o redator (nunca são escritos).
	Environments []*environment.Environment
	Globals      []shared.KeyValue
	Secrets      []string

	// Services, Presets e ServiceStatus são usados apenas no destino serviço.
	Services      []service.MockService
	Presets       []service.ServicePreset
	ServiceStatus *service.ServiceStatus
}

// ReceivedStream é a visão mínima de uma sessão SSE/WebSocket do histórico.
type ReceivedStream struct {
	Method    string
	WebSocket bool
	Events    []execution.SSEEvent
	Messages  []execution.WSMessage
	Secrets   []string // usado apenas para redação
}

// Context é o bloco de contexto montado: o texto exato que vai ao modelo (e
// à prévia), os alvos com os seus ids curtos e os avisos no idioma do pedido.
type Context struct {
	Text     string
	Targets  []ai.MockGenerationTarget
	Warnings []string
	// transports é o transporte de cada alvo de fluxo (id do alvo →
	// transportWebSocket ou transportSSE), o mesmo da linha transport: do
	// texto. Fica aqui, e não em MockGenerationTarget, porque só serve à
	// validação da saída (Context.Validate) e não é parte do formato da
	// prévia.
	transports map[string]string
	// service é o destino serviço (nil: mocks com código). Decide o prompt de
	// sistema, o esquema e a validação da saída.
	service *serviceTarget
}

// IsService diz se o contexto é do destino serviço (o pedido com service).
func (c Context) IsService() bool { return c.service != nil }

// SystemPrompt é o prompt de sistema do destino deste contexto: o dos mocks
// com código ou o do serviço. Os dois são estáveis; só mudam entre si.
func (c Context) SystemPrompt() string {
	if c.service != nil {
		return ServiceSystemPrompt()
	}
	return SystemPrompt()
}

// OutputSchema é o esquema da saída do destino deste contexto: o dos mocks,
// com os ids dos alvos, ou o do serviço, com as linguagens permitidas.
func (c Context) OutputSchema() json.RawMessage {
	if c.service != nil {
		return serviceOutputSchema(c.service.runtimes)
	}
	return OutputSchema(c.Targets)
}

// Preview devolve a prévia garantindo listas não nulas no JSON.
func (c Context) Preview() ai.MockGenerationPreview {
	targets, warns := c.Targets, c.Warnings
	if targets == nil {
		targets = []ai.MockGenerationTarget{}
	}
	if warns == nil {
		warns = []string{}
	}
	return ai.MockGenerationPreview{Context: c.Text, Bytes: len(c.Text), Targets: targets, Warnings: warns}
}

// maxTurnOutput é o maior texto de um turno anterior que a conversa leva
// de volta. A saída de uma geração cabe em DefaultMaxTokens (64 mil tokens,
// na casa de 250 KiB de texto); o teto dá folga e impede que o campo vire
// depósito.
const maxTurnOutput = 512 << 10

// Build monta o bloco de contexto de uma geração. Alvo que não é desta
// coleção, mock a rever que não é com código, rota repetida entre os alvos e
// turno anterior sem saída são erro de entrada (quem chama responde 400); os
// avisos (requisição sem exemplo, contexto cortado no teto, coleção não
// confiável…) saem no idioma de ctx.
func Build(ctx context.Context, in Input) (Context, error) {
	if in.Collection == nil {
		return Context{}, i18n.New("coleção ausente na geração de mocks")
	}
	if err := in.Request.Validate(); err != nil {
		return Context{}, err
	}
	for i, t := range in.Request.Turns {
		if strings.TrimSpace(t.Output) == "" {
			return Context{}, i18n.Errorf("o turno %d da conversa está sem a resposta do modelo", i+1)
		}
		if len(t.Output) > maxTurnOutput {
			return Context{}, i18n.Errorf("a resposta do turno %d da conversa passa do limite de %d KiB", i+1, maxTurnOutput>>10)
		}
	}
	var svcTarget *serviceTarget
	if in.Request.Service != nil {
		d, err := resolveServiceTarget(in)
		if err != nil {
			return Context{}, err
		}
		svcTarget = d
	}
	targets, err := buildTargets(in)
	if err != nil {
		return Context{}, err
	}
	b := newBuilder(ctx, in, targets)
	b.service = svcTarget
	return b.build(), nil
}

// MaxLastResponses é quantas respostas recebidas, de status diferentes, uma
// requisição alvo leva ao contexto: o sucesso e um ou dois erros ensinam a
// forma ao modelo; mais que isso é o mesmo documento de novo, pago em tokens.
const MaxLastResponses = 3

// LastResponseTargets diz de quais requisições quem chama tem de ler as
// últimas respostas do histórico: os alvos desta coleção sem exemplo salvo —
// com exemplo, o exemplo é a fonte que a pessoa escolheu —, com o método que
// cada um tem hoje (id → método, como no contexto). Vazio quando o pedido não
// as quer, ou quando ele tem alvos demais e vai ser recusado de qualquer
// jeito: a leitura do banco não pode crescer com o corpo do pedido. São também
// os alvos de LastStreams; ali, a requisição de WebSocket tem a sessão gravada
// com o método WS, e não com o método daqui.
func LastResponseTargets(in Input) map[string]string {
	req := in.Request
	if !req.IncludeLastResponses || in.Collection == nil || len(req.RequestIDs)+len(req.MockIDs) > ai.MaxMockGenerationTargets {
		return nil
	}
	reqs := map[string]*collection.Request{}
	for _, r := range in.Requests {
		reqs[r.ID] = r
	}
	out := map[string]string{}
	for _, id := range req.RequestIDs {
		if r := reqs[id]; r != nil && r.CollectionID == in.Collection.ID && len(r.Examples) == 0 {
			out[id] = cleanMethod(r.Method)
		}
	}
	return out
}

// target é um alvo da geração com o que o contexto precisa dele.
type target struct {
	ai.MockGenerationTarget
	req  *collection.Request
	mock *dommock.Mock
}

// buildTargets confere os alvos do pedido contra a coleção e lhes dá os ids
// curtos, na ordem: requisições, depois mocks. No destino serviço (o pedido
// com service)
// os alvos são só requisições (resolveServiceTarget já recusou mockIds), e duas
// requisições na mesma rota não são erro: o servidor implementa a rota uma
// vez, e as duas são exemplos dela — a tela marca todas as requisições da
// coleção, e uma coleção comum tem a mesma rota com consultas diferentes.
func buildTargets(in Input) ([]target, error) {
	isService := in.Request.Service != nil
	reqs := map[string]*collection.Request{}
	for _, r := range in.Requests {
		reqs[r.ID] = r
	}
	mocks := map[string]*dommock.Mock{}
	for _, m := range in.Mocks {
		mocks[m.ID] = m
	}
	var out []target
	routes := map[string]bool{}
	addTarget := func(t target) error {
		key := t.Method + " " + normalizedRoute(t.Path)
		if routes[key] && !isService {
			return i18n.Errorf("a rota %s %s aparece mais de uma vez entre os alvos; deixe um só alvo por rota: a requisição, para um mock novo, ou o mock, para revê-lo", t.Method, t.Path)
		}
		routes[key] = true
		t.ID = fmt.Sprintf("T%d", len(out)+1)
		out = append(out, t)
		return nil
	}
	for _, id := range in.Request.RequestIDs {
		r := reqs[id]
		if r == nil || r.CollectionID != in.Collection.ID {
			return nil, i18n.Errorf("a requisição %q não é desta coleção", id)
		}
		t := target{req: r, MockGenerationTarget: ai.MockGenerationTarget{
			Method: cleanMethod(r.Method), Path: requestPath(r.URL), RequestID: r.ID,
		}}
		if err := addTarget(t); err != nil {
			return nil, err
		}
	}
	for _, id := range in.Request.MockIDs {
		m := mocks[id]
		if m == nil || m.CollectionID != in.Collection.ID {
			return nil, i18n.Errorf("o mock %q não é desta coleção", id)
		}
		if !m.IsCode() {
			return nil, i18n.Errorf("o mock %q é de resposta fixa: só um mock com código pode ser revisto pela IA", m.Name)
		}
		t := target{mock: m, MockGenerationTarget: ai.MockGenerationTarget{
			Method: cleanMethod(m.Method), Path: m.Path, MockID: m.ID,
		}}
		if err := addTarget(t); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// cleanMethod é o método de uma requisição ou de um mock como vai ao contexto e
// aos alvos: em maiúsculas, GET quando vazio, e "?" quando não é um token de
// HTTP (RFC 9110, tchar). O método vem da coleção, que pode ter sido
// importada ou criada por um agente; sem isto, uma quebra de linha nele
// abriria títulos e alvos falsos no bloco de contexto.
func cleanMethod(m string) string {
	m = strings.ToUpper(strings.TrimSpace(m))
	switch {
	case m == "":
		return "GET"
	case len(m) > maxMethod || strings.ContainsFunc(m, func(r rune) bool { return !tchar(r) }):
		return "?"
	}
	return m
}

// maxMethod é o maior método aceito: os de verdade (PROPFIND, MKCALENDAR)
// não chegam perto.
const maxMethod = 32

// tchar diz se r é um caractere de token de HTTP.
func tchar(r rune) bool {
	return r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || strings.ContainsRune("!#$%&'*+-.^_`|~", r)
}

// requestPath usa dommock.PathFromURL para manter a mesma normalização
// de rota usada ao criar mocks a partir de exemplos e na migração.
func requestPath(url string) string { return dommock.PathFromURL(url) }

// normalizedRoute é o caminho com cada parâmetro ({{nome}} ou :nome) trocado
// por {}: é assim que o servidor de mock casa, e /pedidos/{{id}} e
// /pedidos/:codigo são a mesma rota.
func normalizedRoute(p string) string {
	segs := strings.Split(strings.TrimSuffix(p, "/"), "/")
	for i, s := range segs {
		if strings.HasPrefix(s, ":") || (strings.HasPrefix(s, "{{") && strings.HasSuffix(s, "}}")) {
			segs[i] = "{}"
		}
	}
	return strings.Join(segs, "/")
}
