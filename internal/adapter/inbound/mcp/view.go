package mcp

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/environment"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/flow"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/script"
)

// As visões que o agente recebe.
//
// Nenhuma tool devolve a entidade do domínio direto: passar `collection.Request` no
// fio entregaria a credencial junto, e passar `execution.Response` encheria o
// contexto com o corpo inteiro de qualquer download. Cada visão escolhe o que
// serve para decidir o próximo passo, no vocabulário do Resqui — e campo novo
// no domínio só chega ao agente quando alguém o acrescenta aqui.

// Tetos do que um relato de execução carrega de texto escrito por script.
const (
	// maxTests é quantos resultados de teste uma execução devolve; os que
	// passam disso são contados, não listados.
	maxTests = 100
	// maxShortText limita um nome de teste, uma mensagem de asserção ou um
	// erro de script.
	maxShortText = 500
	// maxDescription limita a descrição de uma requisição ou pasta.
	maxDescription = 2 << 10
)

// collectionView é a coleção na lista: o suficiente para escolher uma e pedir a
// árvore dela.
type collectionView struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Auth        string `json:"auth"`
	// Variables traz só os nomes. O valor de uma variável é quase sempre a
	// credencial, e o agente não precisa dele: quem substitui é o Resqui.
	Variables []string `json:"variables,omitempty"`
	// Origin é "mcp" na coleção que um agente importou: nela os scripts não
	// rodam e as globais não são resolvidas até a pessoa confiar nela pela
	// interface. Vazia na coleção da pessoa.
	Origin string `json:"origin,omitempty"`
}

func toCollectionView(c *collection.Collection) collectionView {
	v := collectionView{ID: c.ID, Name: c.Name, Description: c.Description, Auth: c.Auth.Type, Origin: c.Origin}
	if v.Auth == "" {
		v.Auth = collection.AuthNone
	}
	for _, kv := range c.Variables {
		v.Variables = append(v.Variables, kv.Key)
	}
	return v
}

// nodeView é um nó da árvore da coleção. Visão própria, e não o TreeNode do
// domínio: um campo novo no nó não pode sair para o agente sem revisão.
type nodeView struct {
	ID          string     `json:"id"`
	Type        string     `json:"type"` // folder | request
	Name        string     `json:"name"`
	Method      string     `json:"method,omitempty"`
	Description string     `json:"description,omitempty"`
	Children    []nodeView `json:"children,omitempty"`
}

func toTreeView(l i18n.Locale, nodes []*collection.TreeNode) []nodeView {
	out := make([]nodeView, 0, len(nodes))
	for _, n := range nodes {
		if n == nil {
			continue
		}
		v := nodeView{ID: n.ID, Type: "request", Name: n.Name, Method: n.Method}
		if n.Type == "folder" {
			v.Type = "folder"
		}
		v.Description, _ = truncateIn(l, n.Description, maxDescription)
		if len(n.Children) > 0 {
			v.Children = toTreeView(l, n.Children)
		}
		out = append(out, v)
	}
	return out
}

// environmentView é um ambiente da coleção, também só com os nomes das variáveis.
type environmentView struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Variables []string `json:"variables,omitempty"`
}

func toEnvironmentView(e *environment.Environment) environmentView {
	v := environmentView{ID: e.ID, Name: e.Name}
	for _, kv := range e.Variables {
		v.Variables = append(v.Variables, kv.Key)
	}
	return v
}

// bodyView é o corpo salvo de uma requisição. Ele volta como foi escrito,
// com as {{variáveis}} por resolver — que é justamente o motivo de não ser um
// vazamento: o segredo só aparece aqui se alguém o digitou literalmente em vez
// de guardá-lo numa variável. A mesma regra vale para a operação GraphQL.
type bodyView struct {
	Mode    string `json:"mode"`
	Type    string `json:"type,omitempty"`
	Content string `json:"content,omitempty"`
	Fields  []pair `json:"fields,omitempty"`
	// Query, GraphQLVariables e OperationName são o corpo no modo graphql.
	Query            string `json:"query,omitempty"`
	GraphQLVariables string `json:"graphqlVariables,omitempty"`
	OperationName    string `json:"operationName,omitempty"`
}

// scriptView diz que há um script e de que tamanho, sem o código: um script
// pode ter o segredo escrito à mão (`pm.environment.set("token", "abc")`), e o
// agente não decide nada melhor por ler o código que roda sozinho.
type scriptView struct {
	Lines int `json:"lines"`
	Bytes int `json:"bytes"`
}

// scriptsView são as duas fases de uma requisição.
type scriptsView struct {
	PreRequest *scriptView `json:"preRequest,omitempty"`
	Test       *scriptView `json:"test,omitempty"`
}

func toScriptsView(s script.Scripts) *scriptsView {
	measure := func(code string) *scriptView {
		if strings.TrimSpace(code) == "" {
			return nil
		}
		return &scriptView{Lines: strings.Count(strings.TrimRight(code, "\n"), "\n") + 1, Bytes: len(code)}
	}
	v := scriptsView{PreRequest: measure(s.PreRequest), Test: measure(s.Test)}
	if v.PreRequest == nil && v.Test == nil {
		return nil
	}
	return &v
}

// exampleView é uma resposta de exemplo guardada, só pelo nome e status: o
// corpo de um exemplo é uma resposta inteira, às vezes com o token que o
// servidor devolveu no dia em que alguém a salvou.
type exampleView struct {
	Name   string `json:"name"`
	Status int    `json:"status,omitempty"`
}

// requestView é uma requisição salva, pronta para o agente entender o que
// ela manda sem conseguir extrair com o que ela se autentica.
type requestView struct {
	ID           string `json:"id"`
	CollectionID string `json:"collectionId"`
	Name         string `json:"name"`
	Description  string `json:"description,omitempty"`
	Method       string `json:"method"`
	// URL passa por redactURL: as {{variáveis}} ficam, mas uma api key
	// escrita à mão na query ou no caminho, não.
	URL     string `json:"url"`
	Headers []pair `json:"headers,omitempty"`
	// Query são os parâmetros como estão salvos; a URL acima pode trazer os
	// seus próprios, e a execução junta os dois.
	Query []pair `json:"query,omitempty"`
	// PathVariables dão valor aos `:nome` do caminho.
	PathVariables []pair        `json:"pathVariables,omitempty"`
	Cookies       []pair        `json:"cookies,omitempty"`
	Auth          authView      `json:"auth"`
	Body          bodyView      `json:"body"`
	Scripts       *scriptsView  `json:"scripts,omitempty"`
	Examples      []exampleView `json:"examples,omitempty"`
}

// toRequestView monta a visão de uma requisição salva. Além da ocultação por
// nome, tudo o que é texto passa pela ocultação por valor de red: um token
// que a pessoa guardou numa variável secreta e também colou, literal, num
// header de nome comum ou na descrição continua sendo o token. l é o idioma
// dos textos que a visão escreve por conta própria.
func toRequestView(l i18n.Locale, r *collection.Request, limit int, red *redactor) requestView {
	written := func(text string, cap int) string {
		text, _ = truncateIn(l, red.redact(redactWrittenBody(text)), cap)
		return text
	}
	v := requestView{
		ID: r.ID, CollectionID: r.CollectionID, Name: r.Name, Method: r.Method,
		URL: cleanURL(r.URL, red), Auth: redactAuth(r.Auth),
		Body:    bodyView{Mode: r.Body.Mode, Type: r.Body.RawType, Content: written(r.Body.Raw, limit)},
		Scripts: toScriptsView(r.Scripts),
	}
	v.Description, _ = truncateIn(l, red.redact(r.Description), maxDescription)
	if g := r.Body.GraphQL; g != nil && r.Body.Mode == collection.BodyGraphQL {
		v.Body.Query = written(g.Query, limit)
		v.Body.GraphQLVariables = written(g.Variables, limit)
		v.Body.OperationName = g.OperationName
	}
	if len(r.Headers) > 0 {
		v.Headers = redactPairs(toPairs(r.Headers), red)
	}
	if len(r.Query) > 0 {
		v.Query = redactPairs(toPairs(r.Query), red)
	}
	if len(r.PathVariables) > 0 {
		v.PathVariables = redactPairs(toPairs(r.PathVariables), red)
	}
	if len(r.Cookies) > 0 {
		v.Cookies = redactPairs(toPairs(r.Cookies), red)
	}
	for _, field := range r.Body.Fields {
		val := field.Value
		if field.IsFile() {
			val = i18n.T(l, "(arquivo)")
		} else if sensitiveName(field.Key) {
			val = redactValue(val)
		}
		v.Body.Fields = append(v.Body.Fields, pair{Key: field.Key, Value: red.redact(val), Enabled: field.Enabled})
	}
	for _, e := range r.Examples {
		v.Examples = append(v.Examples, exampleView{Name: e.Name, Status: e.Status})
	}
	return v
}

// redactPairs passa pela ocultação por valor o que a ocultação por nome
// deixou à vista.
func redactPairs(ps []pair, red *redactor) []pair {
	for i := range ps {
		ps[i].Value = red.redact(ps[i].Value)
	}
	return ps
}

// sentView é o retrato do que saiu pela rede — sem o corpo, que nesse ponto
// já está com as variáveis resolvidas e, num login, é a senha.
type sentView struct {
	Method string `json:"method"`
	URL    string `json:"url"`
}

// testView é um pm.test: nome, veredito e a mensagem da asserção que falhou.
// Nome e mensagem são texto escrito por script e saem pela ocultação por
// valor, cortados.
type testView struct {
	Name string `json:"name"`
	// Result é passed, failed ou skipped (pm.test.skip).
	Result  string `json:"result"`
	Message string `json:"message,omitempty"`
	Phase   string `json:"phase,omitempty"`
}

// toTestViews devolve até maxTests resultados e quantos ficaram de fora.
func toTestViews(tests []script.TestResult, red *redactor) ([]testView, int) {
	if len(tests) == 0 {
		return nil, 0
	}
	omitted := 0
	if len(tests) > maxTests {
		omitted = len(tests) - maxTests
		tests = tests[:maxTests]
	}
	out := make([]testView, 0, len(tests))
	for _, t := range tests {
		v := testView{
			Name:    cleanSummary(t.Name, red, maxShortText),
			Result:  "failed",
			Message: cleanSummary(t.Error, red, maxShortText),
			Phase:   t.Phase,
		}
		switch {
		case t.Skipped:
			v.Result = "skipped"
		case t.Passed:
			v.Result = "passed"
		}
		out = append(out, v)
	}
	return out, omitted
}

// errorPosition é onde um script quebrou: em que nível (coleção, pasta,
// requisição), de quem, em que linha e coluna. O núcleo pode não mandar —
// versões anteriores não mandavam —, e Level fica como `any` para um número
// ou um texto servirem igual.
type errorPosition struct {
	Level  any    `json:"level,omitempty"`
	Name   string `json:"name,omitempty"`
	Line   int    `json:"line,omitempty"`
	Column int    `json:"column,omitempty"`
}

// positionView é errorPosition no vocabulário das visões.
type positionView struct {
	Level  string `json:"level,omitempty"`
	Name   string `json:"name,omitempty"`
	Line   int    `json:"line,omitempty"`
	Column int    `json:"column,omitempty"`
}

func toPositionView(p *errorPosition, red *redactor) *positionView {
	if p == nil {
		return nil
	}
	v := &positionView{Name: cleanSummary(p.Name, red, maxShortText), Line: p.Line, Column: p.Column}
	if p.Level != nil {
		v.Level = fmt.Sprint(p.Level)
	}
	return v
}

// scriptReport é o ScriptReport como chega da API, com as posições de erro
// que o núcleo acrescenta. Decodificado aqui, e não só pelo tipo do domínio,
// para o MCP ler o campo novo sem esperar o domínio, e para um campo que o
// domínio ganhar não sair sem passar por esta visão.
type scriptReport struct {
	script.ScriptReport
	PreRequestErrorAt *errorPosition `json:"preRequestErrorAt,omitempty"`
	TestErrorAt       *errorPosition `json:"testErrorAt,omitempty"`
}

// changedVariableView é uma variável que um script definiu ou apagou: escopo
// e nome, nunca o valor.
type changedVariableView struct {
	Scope string `json:"scope"`
	Name  string `json:"name"`
	Unset bool   `json:"unset,omitempty"`
}

// scriptExecutionView é o que os scripts fizeram além dos testes. O console
// não entra: `console.log(pm.environment.get("token"))` é o gesto mais comum
// de quem depura, e o agente recebe só quantas linhas foram escritas.
type scriptExecutionView struct {
	PreRequestError   string                `json:"preRequestError,omitempty"`
	PreRequestErrorAt *positionView         `json:"preRequestErrorAt,omitempty"`
	TestError         string                `json:"testError,omitempty"`
	TestErrorAt       *positionView         `json:"testErrorAt,omitempty"`
	Skipped           bool                  `json:"skipped,omitempty"`
	ChangedVariables  []changedVariableView `json:"changedVariables,omitempty"`
	Warnings          []string              `json:"warnings,omitempty"`
	DurationMS        float64               `json:"durationMs,omitempty"`
}

func toScriptExecutionView(s *scriptReport, red *redactor) *scriptExecutionView {
	if s == nil {
		return nil
	}
	v := &scriptExecutionView{
		PreRequestError:   cleanSummary(s.PreRequestError, red, maxShortText),
		PreRequestErrorAt: toPositionView(s.PreRequestErrorAt, red),
		TestError:         cleanSummary(s.TestError, red, maxShortText),
		TestErrorAt:       toPositionView(s.TestErrorAt, red),
		Skipped:           s.Skipped,
		ChangedVariables:  toChangedVariables(s.Changes, red),
		DurationMS:        s.DurationMS,
	}
	for _, w := range s.Warnings {
		v.Warnings = append(v.Warnings, cleanSummary(w, red, maxShortText))
	}
	return v
}

// toChangedVariables reduz as mudanças a escopo e nome, sem repetir a mesma.
// O nome também passa pela ocultação por valor: quem escolhe o nome é o
// script, e `pm.environment.set(pm.environment.get("token"), 1)` faria do
// nome o próprio segredo.
func toChangedVariables(changes []script.VariableRef, red *redactor) []changedVariableView {
	var out []changedVariableView
	seen := map[changedVariableView]bool{}
	for _, m := range changes {
		v := changedVariableView{
			Scope: m.Scope, Name: cleanSummary(m.Key, red, maxShortText), Unset: m.Unset,
		}
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

// timingsView são as fases da conexão, em milissegundos.
type timingsView struct {
	DNS       float64 `json:"dns,omitempty"`
	Connect   float64 `json:"connect,omitempty"`
	TLS       float64 `json:"tls,omitempty"`
	FirstByte float64 `json:"firstByte,omitempty"`
	Download  float64 `json:"download,omitempty"`
}

func toTimingsView(t *execution.Timings) *timingsView {
	if t == nil {
		return nil
	}
	return &timingsView{DNS: t.DNS, Connect: t.Connect, TLS: t.TLS, FirstByte: t.FirstByte, Download: t.Download}
}

// executionResponse é a Response como chega da API. Os campos que o núcleo
// acrescenta (avisos, posição do erro de script) são lidos daqui; os avisos
// chegam como json.RawMessage porque podem ser frases ou objetos com
// mensagem, e um formato inesperado não pode derrubar o relato inteiro.
type executionResponse struct {
	execution.Response
	Warnings json.RawMessage `json:"warnings,omitempty"`
	Script   *scriptReport   `json:"script,omitempty"`
}

// parseWarnings lê os avisos da resposta em qualquer das duas formas.
func parseWarnings(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var messages []string
	if json.Unmarshal(raw, &messages) == nil {
		return messages
	}
	var objects []struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &objects) == nil {
		for _, o := range objects {
			messages = append(messages, o.Message)
		}
	}
	return messages
}

// executionView é o resultado de uma execução.
type executionView struct {
	Status      int                 `json:"status"`
	StatusText  string              `json:"statusText,omitempty"`
	DurationMS  float64             `json:"durationMs"`
	Size        int64               `json:"size"`
	ContentType string              `json:"contentType,omitempty"`
	Headers     map[string][]string `json:"headers,omitempty"`
	Body        string              `json:"body,omitempty"`
	Truncated   bool                `json:"truncated,omitempty"`
	// Error é a falha de transporte: DNS que não resolveu, conexão recusada,
	// certificado recusado. Um 500 não é erro aqui, é o status.
	Error string   `json:"error,omitempty"`
	Sent  sentView `json:"sent"`
	// Events conta o que chegou num fluxo SSE, e Messages numa sessão de
	// WebSocket: o corpo de um fluxo não é um documento que acaba.
	Events   int `json:"events,omitempty"`
	Messages int `json:"messages,omitempty"`
	// Tests são os pm.test da execução, e OmittedTests os que passaram do
	// teto de maxTests.
	Tests        []testView `json:"tests,omitempty"`
	OmittedTests int        `json:"omittedTests,omitempty"`
	// ConsoleLines conta o console dos scripts; o texto não volta.
	ConsoleLines int                  `json:"consoleLines,omitempty"`
	Script       *scriptExecutionView `json:"script,omitempty"`
	Timings      *timingsView         `json:"timings,omitempty"`
	Warnings     []string             `json:"warnings,omitempty"`
}

// toExecutionView monta o relato. Tudo o que é texto livre passa pela ocultação
// por valor de red; o corpo da resposta também, só pelos valores conhecidos —
// é o que impede que um servidor que ecoa o que recebe (apontado por um
// {{baseUrl}} trocado) devolva ao agente o header de autenticação. l é o
// idioma dos textos que a visão escreve por conta própria.
func toExecutionView(l i18n.Locale, r *executionResponse, limit int, red *redactor) executionView {
	v := executionView{
		Status: r.Status, StatusText: r.StatusText, DurationMS: r.DurationMS,
		Size: r.Size, ContentType: r.ContentType, Error: cleanText(r.Error, red),
		Headers:  redactHeaderValues(redactHeaders(r.Headers), red),
		Sent:     sentView{Method: r.Request.Method, URL: cleanURL(r.Request.URL, red)},
		Events:   r.EventCount,
		Messages: r.MessageCount,
		Script:   toScriptExecutionView(r.Script, red),
		Timings:  toTimingsView(r.Timings),
		// Contar o console inteiro, sem nenhuma linha dele, é o que deixa o
		// agente saber que há o que olhar na interface.
		ConsoleLines: len(r.Console),
	}
	v.Tests, v.OmittedTests = toTestViews(r.Tests, red)
	for _, w := range parseWarnings(r.Warnings) {
		v.Warnings = append(v.Warnings, cleanSummary(w, red, maxShortText))
	}
	if r.BodyBase64 {
		// Base64 de um binário é ruído puro na janela de contexto, e nenhum
		// agente decide nada melhor por tê-lo lido.
		v.Body = i18n.T(l, "(corpo binário, %d bytes)", r.Size)
		return v
	}
	body := red.redact(r.Body)
	if r.BodyTruncated {
		// A execução leu o corpo só até o teto, e o corte pode ter partido
		// um segredo ao meio.
		body = red.redactCut(r.Body)
	}
	v.Body, v.Truncated = truncateIn(l, body, limit)
	// O corte pode ter vindo de antes: a execução lê até um limite, e o
	// histórico guarda menos ainda. Para o agente dá no mesmo — falta um pedaço.
	v.Truncated = v.Truncated || r.BodyTruncated
	return v
}

// redactHeaderValues passa os valores que sobraram da ocultação por nome pela
// ocultação por valor.
func redactHeaderValues(h map[string][]string, red *redactor) map[string][]string {
	for name, vals := range h {
		cleaned := make([]string, len(vals))
		for i, v := range vals {
			// cleanText, e não só os valores conhecidos: um Location com
			// `?code=` ou um header de depuração com `Bearer ...` se
			// reconhecem pela forma.
			cleaned[i] = cleanText(v, red)
		}
		h[name] = cleaned
	}
	return h
}

// historyView é uma execução passada. A resposta inteira fica de fora: ela
// está guardada e visível na interface, para quem está na frente da máquina.
type historyView struct {
	ID         string  `json:"id"`
	Name       string  `json:"name,omitempty"`
	Method     string  `json:"method"`
	URL        string  `json:"url"`
	Status     int     `json:"status"`
	DurationMS float64 `json:"durationMs"`
	CreatedAt  string  `json:"createdAt"`
}

// mockView é um mock da coleção. Nada aqui é segredo: é tudo o que alguém
// escreveu à mão para o mock devolver.
//
// O mock com código (mock.MockKindCode) vem com Type "code" e sem status,
// Content-Type e corpo: quem responde é o manipulador, com estado, e esses
// campos gravados — o padrão de um mock novo, ou o corpo de quando ele era
// fixo — descreveriam outra resposta. O código também não vem: a visão diz o
// que o mock é, não como ele foi escrito, e o MCP não tem ferramenta para
// ler nem para mudar código. O mock fixo vem sem Type.
type mockView struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Type        string `json:"type,omitempty"`
	Method      string `json:"method"`
	Path        string `json:"path"`
	Status      *int   `json:"status,omitempty"`
	ContentType string `json:"contentType,omitempty"`
	Body        string `json:"body,omitempty"`
	DelayMS     int    `json:"delayMs,omitempty"`
	Enabled     bool   `json:"enabled"`
}

// codeMockType é o Type do mock com código na visão do MCP.
const codeMockType = "code"

func toMockView(l i18n.Locale, m *mock.Mock, limit int) mockView {
	v := mockView{
		ID: m.ID, Name: m.Name, Method: m.Method, Path: m.Path, DelayMS: m.DelayMS, Enabled: m.Enabled,
	}
	if m.IsCode() {
		v.Type = codeMockType
		return v
	}
	status := m.Status
	v.Status, v.ContentType = &status, m.ContentType
	v.Body, _ = truncateIn(l, m.Body, limit)
	return v
}

// flowView é um fluxo da coleção: a ordem dos passos e o que cada um guarda
// da resposta. Só os nomes das variáveis capturadas, pelo mesmo motivo das
// variáveis da coleção: o que se captura de um login é a credencial.
type flowView struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Description string     `json:"description,omitempty"`
	Steps       []stepView `json:"steps"`
}

type stepView struct {
	Name      string `json:"name,omitempty"`
	RequestID string `json:"requestId"`
	Disabled  bool   `json:"disabled,omitempty"`
	// Captures são os nomes das variáveis que o passo guarda da resposta.
	Captures []string `json:"captures,omitempty"`
}

func toFlowView(f *flow.Flow) flowView {
	v := flowView{ID: f.ID, Name: f.Name, Description: f.Description, Steps: []stepView{}}
	for _, p := range f.Steps {
		step := stepView{Name: p.Name, RequestID: p.RequestID, Disabled: p.Disabled}
		for _, c := range p.Captures {
			step.Captures = append(step.Captures, c.Var)
		}
		v.Steps = append(v.Steps, step)
	}
	return v
}

// flowRunResponse é o relato de um fluxo como chega da API, com a resposta de
// cada passo lida como executionResponse.
type flowRunResponse struct {
	flow.FlowRun
	Steps []executedStepResponse `json:"steps"`
}

type executedStepResponse struct {
	flow.FlowStepRun
	Response *executionResponse `json:"response,omitempty"`
}

// asFlowRun devolve o relato no tipo do domínio, para quem só precisa dos
// campos de sempre (a coleta de segredos).
func (e *flowRunResponse) asFlowRun() *flow.FlowRun {
	r := e.FlowRun
	r.Steps = make([]flow.FlowStepRun, 0, len(e.Steps))
	for _, p := range e.Steps {
		step := p.FlowStepRun
		if p.Response != nil {
			step.Response = &p.Response.Response
		}
		r.Steps = append(r.Steps, step)
	}
	return &r
}

// flowRunView é o relato de um fluxo executado. Cada passo vem resumido —
// a resposta inteira de dez passos encheria a janela de contexto —, e o corpo
// só aparece no passo que falhou, que é onde se precisa dele para entender o
// que houve.
type flowRunView struct {
	Name       string             `json:"name"`
	Steps      []executedStepView `json:"steps"`
	DurationMS float64            `json:"durationMs"`
	// CapturedVariables são os nomes das variáveis que o fluxo produziu, sem valores.
	CapturedVariables []string `json:"capturedVariables,omitempty"`
	// Error é por que o fluxo parou antes do fim.
	Error string `json:"error,omitempty"`
}

type executedStepView struct {
	Name       string  `json:"name"`
	Status     int     `json:"status,omitempty"`
	DurationMS float64 `json:"durationMs,omitempty"`
	Skipped    bool    `json:"skipped,omitempty"`
	Error      string  `json:"error,omitempty"`
	// Body só do passo que falhou, truncado como em toExecutionView.
	Body string `json:"body,omitempty"`
	// Tests são os pm.test do passo, como em executionView.
	Tests        []testView           `json:"tests,omitempty"`
	OmittedTests int                  `json:"omittedTests,omitempty"`
	ConsoleLines int                  `json:"consoleLines,omitempty"`
	Script       *scriptExecutionView `json:"script,omitempty"`
}

func toFlowRunView(r *flowRunResponse, limit int, red *redactor) flowRunView {
	v := flowRunView{
		Name: r.Name, DurationMS: r.DurationMS, Error: cleanText(redactQuotes(r.Error), red),
		Steps: []executedStepView{},
	}
	for name := range r.Variables {
		v.CapturedVariables = append(v.CapturedVariables, name)
	}
	sort.Strings(v.CapturedVariables)
	for _, p := range r.Steps {
		row := executedStepView{Name: p.Name, Skipped: p.Skipped, Error: cleanText(redactQuotes(p.Error), red)}
		if p.Response != nil {
			row.Status, row.DurationMS = p.Response.Status, p.Response.DurationMS
			if p.Error != "" && !p.Response.BodyBase64 {
				body := red.redact(p.Response.Body)
				if p.Response.BodyTruncated {
					body = red.redactCut(p.Response.Body)
				}
				row.Body, _ = truncateIn(red.locale, body, limit)
			}
			row.Tests, row.OmittedTests = toTestViews(p.Response.Tests, red)
			row.ConsoleLines = len(p.Response.Console)
			row.Script = toScriptExecutionView(p.Response.Script, red)
		}
		v.Steps = append(v.Steps, row)
	}
	return v
}

// redactQuotes esconde os valores que uma mensagem de captura cita entre
// aspas. O erro de uma captura que falha mostra o que encontrou — `captura
// "code": "https://app/retorno?token=..." não traz o parâmetro code` —, e o
// que ela encontrou pode ser justamente a credencial que se queria capturar.
// O nome da variável, a primeira citação, fica: é o que o agente precisa para
// saber qual captura falhou.
//
// A mensagem chega no idioma que o MCP pediu à API, e a ocultação não pode
// depender dele: a captura é reconhecida pela palavra de qualquer um dos
// idiomas (capturePrefixes).
func redactQuotes(msg string) string {
	idx, word := -1, ""
	for _, p := range capturePrefixes {
		if j := strings.Index(msg, p+` "`); j >= 0 && (idx < 0 || j < idx) {
			idx, word = j, p
		}
	}
	if idx < 0 {
		return msg
	}
	start := idx + len(word) + 1
	name, err := strconv.QuotedPrefix(msg[start:])
	if err != nil {
		return msg
	}
	end := start + len(name)
	return msg[:end] + quotePattern.ReplaceAllString(msg[end:], `"`+redactedMark+`"`)
}

// capturePrefixes é a palavra que abre a mensagem de uma captura de fluxo
// (`captura %q: ...` em internal/domain/flow), em cada idioma da aplicação: pt-BR e
// es dizem "captura", en diz "capture". Um idioma novo que use outra palavra
// entra aqui — o teste TestRedactQuotesInEveryLocale confere com o
// catálogo.
var capturePrefixes = []string{"captura", "capture"}

// quotePattern é um texto entre aspas duplas como strconv.Quote o escreve.
var quotePattern = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)

// variablesView relata o que mudou numa coleção, num ambiente ou nas globais
// sem repetir os valores. As listas não se sobrepõem, e a que mais interessa é
// a das sobrescritas: um agente que troca uma credencial existente por um
// palpite precisa aparecer no diálogo, mesmo que ninguém tenha pedido o valor
// de volta.
type variablesView struct {
	Scope string `json:"scope"`
	// Created não existiam antes.
	Created []string `json:"created,omitempty"`
	// Filled existiam vazias e ganharam valor — o caso de {{baseUrl}}
	// logo depois de uma importação.
	Filled []string `json:"filled,omitempty"`
	// Overwritten tinham valor e passaram a ter outro.
	Overwritten []string `json:"overwritten,omitempty"`
	// Unchanged foram informadas com o valor que já tinham.
	Unchanged []string `json:"unchanged,omitempty"`
	// Removed foram apagadas a pedido.
	Removed []string `json:"removed,omitempty"`
	// Variables é como a lista ficou, só com os nomes.
	Variables []string `json:"variables"`
}
