package script

import (
	"encoding/json"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Este arquivo é o CONTRATO da fronteira Go/JavaScript: tudo que entra no
// script e tudo que sai dele é um destes tipos, serializado em JSON. Nenhum
// deles tem método que o script alcance — o script nunca vê um objeto Go.
//
// O formato é o de coleção do Postman (v2.1), e não os tipos de domínio: é o
// que os scripts enxergam em pm.request.toJSON(), o que pm.sendRequest aceita
// e o que a importação/exportação já falam. Converter do domínio para cá e de
// volta é trabalho de quem chama.

// Eventos em que um script roda. Os nomes são os do Postman, porque aparecem
// em pm.info.eventName e nos arquivos de coleção (`"listen": "prerequest"`).
const (
	EventPrerequest = "prerequest"
	EventTest       = "test"
)

// DefaultTimeout é o prazo de quem não escolheu um. O Postman não tem limite
// por padrão; aqui tem, porque um setInterval esquecido prenderia a execução
// para sempre.
const DefaultTimeout = 30 * time.Second

// MaxCodeSize é o maior script aceito, em bytes. Um script de verdade tem
// alguns KiB; um arquivo importado com megabytes de "script" é engano ou
// ataque, e o parser gastaria memória proporcional a ele.
const MaxCodeSize = 1 << 20

// Input é uma execução de script: o código e o mundo que ele enxerga.
type Input struct {
	// Event é EventPrerequest ou EventTest.
	Event string
	// Name identifica o script nas mensagens de erro e no rastro de pilha, por
	// exemplo "prerequest · coleção". Dois-pontos, parênteses e quebras de
	// linha são trocados antes de o nome chegar ao rastro, porque é por eles
	// que a posição do erro é lida de volta.
	Name string
	Code string
	Info Info
	// Request é a requisição ANTES de as variáveis serem resolvidas quando
	// Event é prerequest, e a que de fato foi enviada quando é test.
	Request  Request
	Response *Response
	// Cookies são os que valem para a URL da requisição (pm.cookies).
	Cookies []Cookie
	Scopes  Scopes
	// Timeout limita a execução inteira, laço de eventos incluído. Zero usa o
	// prazo do Engine; negativo tira o limite, e só o contexto interrompe.
	Timeout time.Duration
	// Locale é o idioma das mensagens que o sandbox escreve (erros, avisos do
	// console, limites). Vazio usa o do contexto de Run (i18n.FromContext),
	// que sem nada é o pt-BR: quem já passa o contexto do pedido adiante não
	// precisa preencher. As asserções do chai continuam em inglês, como no
	// Postman.
	Locale i18n.Locale
}

// Info alimenta pm.info e pm.execution.location.
type Info struct {
	RequestName    string `json:"requestName"`
	RequestID      string `json:"requestId"`
	Iteration      int    `json:"iteration"`
	IterationCount int    `json:"iterationCount"`
	// Path é o caminho até a requisição: coleção, pastas, requisição.
	Path []string `json:"caminho"`
	// Current é o nome do elemento dono do script que está rodando — a
	// coleção, uma pasta ou a requisição.
	Current string `json:"atual"`
}

// Variable é uma variável de qualquer escopo. Value é `any` porque dentro de
// uma execução o Postman mantém o tipo: pm.environment.set('n', 5) seguido de
// get devolve o número 5, e não "5".
type Variable struct {
	Key      string `json:"key"`
	Value    any    `json:"value"`
	Disabled bool   `json:"disabled,omitempty"`
}

// Scopes são os cinco escopos de variável, do mais largo ao mais estreito.
// A precedência na leitura é a inversa: local, dados da iteração, ambiente,
// coleção, globais.
type Scopes struct {
	Globals         []Variable `json:"globals"`
	Collection      []Variable `json:"collection"`
	Environment     []Variable `json:"environment"`
	EnvironmentName string     `json:"environmentName,omitempty"`
	Data            []Variable `json:"data"`
	Local           []Variable `json:"local"`
}

// Header é um header de requisição ou de resposta. Disabled existe porque o
// Postman guarda na requisição os headers desligados, e o script os enxerga
// (e pode religá-los) em pm.request.headers.
type Header struct {
	Key      string `json:"key"`
	Value    string `json:"value"`
	Disabled bool   `json:"disabled,omitempty"`
}

// Param é um par de query ou de corpo de formulário. Key e Value são ponteiros
// porque `?a` (sem valor) e `?a=` (valor vazio) são coisas diferentes numa URL.
type Param struct {
	Key      *string `json:"key"`
	Value    *string `json:"value"`
	Disabled bool    `json:"disabled,omitempty"`
	// Type separa, num corpo multipart, o campo de texto ("text") do de
	// arquivo ("file"); nos outros lugares fica vazio.
	Type string `json:"type,omitempty"`
	// Src aponta o arquivo de um campo do tipo "file": um caminho ou uma lista
	// deles, como o Postman grava.
	Src any `json:"src,omitempty"`
	// ContentType é o tipo de uma parte de multipart; vazio deixa o padrão.
	ContentType string `json:"contentType,omitempty"`
}

// URL é o endereço da requisição. Do Go para o script basta Raw; Query e
// Variable, quando presentes, são a lista completa de parâmetros de consulta e
// os valores das variáveis de caminho (`:id`), e substituem o que o script
// deduziria de Raw. Na volta, Raw é o resultado de url.toString() — com as
// variáveis de caminho que têm valor já aplicadas —, Query traz a consulta
// decomposta (inclusive os parâmetros desligados, que Raw não mostra) e
// Variable, as variáveis de caminho como ficaram.
type URL struct {
	Raw      string     `json:"raw"`
	Query    []Param    `json:"query,omitempty"`
	Variable []Variable `json:"variable,omitempty"`
}

// MarshalJSON escreve só o texto quando não há mais nada a dizer: é a forma
// curta que o próprio Postman aceita, e deixa o JSON do contexto menor.
func (u URL) MarshalJSON() ([]byte, error) {
	if len(u.Query) == 0 && len(u.Variable) == 0 {
		return json.Marshal(u.Raw)
	}
	type urlAlias URL // sem os métodos, para não recair aqui
	return json.Marshal(urlAlias(u))
}

// UnmarshalJSON aceita as duas formas que uma URL tem num arquivo de coleção:
// o texto puro e o objeto decomposto.
func (u *URL) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		*u = URL{}
		return json.Unmarshal(b, &u.Raw)
	}
	type urlAlias URL
	return json.Unmarshal(b, (*urlAlias)(u))
}

// Body é o corpo no formato da coleção do Postman.
type Body struct {
	// Mode é raw, urlencoded, formdata, file ou graphql.
	Mode       string  `json:"mode"`
	Raw        string  `json:"raw,omitempty"`
	URLEncoded []Param `json:"urlencoded,omitempty"`
	FormData   []Param `json:"formdata,omitempty"`
	// File, GraphQL e Options ficam crus: o sandbox só os carrega de um lado
	// para o outro, e quem entende o conteúdo é quem monta o envio.
	File     json.RawMessage `json:"file,omitempty"`
	GraphQL  json.RawMessage `json:"graphql,omitempty"`
	Options  json.RawMessage `json:"options,omitempty"`
	Disabled bool            `json:"disabled,omitempty"`
}

// Request é a requisição no formato da coleção do Postman (v2.1), que é o que
// pm.request.toJSON() produz e o que pm.sendRequest aceita.
type Request struct {
	Method string   `json:"method"`
	URL    URL      `json:"url"`
	Header []Header `json:"header,omitempty"`
	Body   *Body    `json:"body,omitempty"`
	// Auth fica cru: cada tipo tem os seus parâmetros, e quem os entende é a
	// camada de autenticação, não o sandbox.
	Auth json.RawMessage `json:"auth,omitempty"`
}

// Cookie é um cookie visível ao script, e também o que pm.cookies.jar() manda
// guardar.
type Cookie struct {
	Name     string `json:"name"`
	Value    string `json:"value"`
	Domain   string `json:"domain,omitempty"`
	Path     string `json:"path,omitempty"`
	Secure   bool   `json:"secure,omitempty"`
	HTTPOnly bool   `json:"httpOnly,omitempty"`
	// HostOnly marca o cookie que vale só para o host exato, e não para os
	// subdomínios dele.
	HostOnly bool `json:"hostOnly,omitempty"`
	// Expires zerado é cookie de sessão. Um Max-Age dado pelo script chega
	// aqui já convertido em data.
	Expires time.Time `json:"expires,omitzero"`
}

// Response é a resposta entregue ao script.
type Response struct {
	Code   int      `json:"code"`
	Status string   `json:"status"`
	Header []Header `json:"header"`
	Cookie []Cookie `json:"cookie,omitempty"`
	// Body é o corpo já como texto, decodificado por quem leu a resposta. É
	// dele que saem pm.response.text() e json(); pm.response.stream entrega
	// estes mesmos caracteres em UTF-8, o que só equivale aos bytes originais
	// quando a resposta era texto.
	Body         string  `json:"body"`
	ResponseTime float64 `json:"responseTime"`
	ResponseSize int64   `json:"responseSize"`
}

// Output é tudo que uma execução produziu.
type Output struct {
	Tests   []TestResult
	Console []ConsoleEntry
	// Request é a requisição como o script a deixou; só vem em prerequest.
	Request *Request
	// RequestChanged diz se o script de fato alterou pm.request. Request vem
	// preenchida de qualquer jeito, e passar pela serialização já muda a forma
	// dela (a URL volta decomposta); este campo é o que separa "mudou" de "só
	// foi e voltou".
	RequestChanged bool
	// Mutations lista, por escopo e na ordem em que aconteceram, as escritas
	// em variáveis. É uma lista de operações, e não o escopo final, para que
	// quem aplica mexa só no que o script mexeu.
	Mutations Mutations
	Next      NextRequest
	// Skip diz que o script chamou pm.execution.skipRequest().
	Skip       bool
	Visualizer *Visualizer
	// Err é o erro que interrompeu o script; nulo quando ele chegou ao fim. Um
	// teste que falha NÃO é erro: está em Tests com Passed falso.
	Err      *ScriptError
	Duration time.Duration
	// Abandoned marca a execução que não respondeu à interrupção: o resultado
	// é só o erro de prazo, e a goroutine do script ainda está viva.
	Abandoned bool
}

// TestResult é o resultado de um pm.test (ou de uma chave de `tests[...]`).
type TestResult struct {
	Name    string     `json:"name"`
	Index   int        `json:"index"`
	Passed  bool       `json:"passed"`
	Skipped bool       `json:"skipped"`
	Async   bool       `json:"async"`
	Error   *TestError `json:"error"`
}

// TestError é por que um teste falhou.
type TestError struct {
	// Name é o nome do erro JavaScript: AssertionError, TypeError...
	Name    string `json:"name"`
	Message string `json:"message"`
	// Actual e Expected vêm das asserções do chai, já em texto.
	Actual   string `json:"actual,omitempty"`
	Expected string `json:"expected,omitempty"`
}

// ConsoleEntry é uma chamada de console.* feita pelo script.
type ConsoleEntry struct {
	// Level é log, info, warn, error ou debug.
	Level   string
	Message string
	At      time.Time
}

// Mutations são as escritas em variáveis, por escopo.
type Mutations struct {
	Environment []Mutation `json:"environment"`
	Globals     []Mutation `json:"globals"`
	Collection  []Mutation `json:"collection"`
	Local       []Mutation `json:"local"`
}

// Empty diz se nenhum escopo foi alterado.
func (m Mutations) Empty() bool {
	return len(m.Environment) == 0 && len(m.Globals) == 0 && len(m.Collection) == 0 && len(m.Local) == 0
}

// Operações de uma Mutation.
const (
	MutationSet   = "set"
	MutationUnset = "unset"
)

// Mutation é uma escrita numa variável. No JSON é a tupla ["set", chave,
// valor, texto] ou ["unset", chave] — o formato do rastreador de mutações da
// SDK do Postman, com um elemento a mais.
type Mutation struct {
	Op  string
	Key string
	// Value é o valor com o tipo que o script deu (número, objeto...). Serve a
	// quem mantém o escopo vivo entre requisições de uma mesma rodada.
	Value any
	// Text é o mesmo valor convertido para texto pelo próprio JavaScript, pela
	// regra da substituição de {{var}}: é o que se grava no banco.
	Text string
}

// UnmarshalJSON lê a tupla e recusa o que não é uma operação conhecida: a
// saída do script é dado não confiável, e uma operação inventada não pode
// chegar a quem grava variáveis.
func (m *Mutation) UnmarshalJSON(b []byte) error {
	var parts []json.RawMessage
	if err := json.Unmarshal(b, &parts); err != nil {
		return i18n.Errorf("ler mutação: %w", err)
	}
	if len(parts) < 2 {
		return i18n.Errorf("ler mutação: tupla com %d elementos", len(parts))
	}
	*m = Mutation{}
	if err := json.Unmarshal(parts[0], &m.Op); err != nil {
		return i18n.Errorf("ler operação da mutação: %w", err)
	}
	if m.Op != MutationSet && m.Op != MutationUnset {
		return i18n.Errorf("ler mutação: operação desconhecida %q", m.Op)
	}
	if err := json.Unmarshal(parts[1], &m.Key); err != nil {
		return i18n.Errorf("ler chave da mutação: %w", err)
	}
	if m.Op == MutationUnset {
		return nil
	}
	if len(parts) > 2 {
		if err := json.Unmarshal(parts[2], &m.Value); err != nil {
			return i18n.Errorf("ler valor da mutação: %w", err)
		}
	}
	if len(parts) > 3 {
		if err := json.Unmarshal(parts[3], &m.Text); err != nil {
			return i18n.Errorf("ler texto da mutação: %w", err)
		}
	}
	return nil
}

// MarshalJSON escreve a tupla que UnmarshalJSON lê, para que um relato com
// mutações possa ser guardado e relido.
func (m Mutation) MarshalJSON() ([]byte, error) {
	if m.Op == MutationUnset {
		return json.Marshal([]any{m.Op, m.Key})
	}
	return json.Marshal([]any{m.Op, m.Key, m.Value, m.Text})
}

// NextRequest é a diretiva de pm.execution.setNextRequest. Defined separa "o
// script não disse nada" de "o script disse null", que manda encerrar a
// iteração corrente depois desta requisição.
type NextRequest struct {
	Defined bool    `json:"definida"`
	Value   *string `json:"valor"`
}

// Visualizer é o que pm.visualizer.set guardou. Renderizar o template é
// trabalho da interface; aqui ele só é transportado.
type Visualizer struct {
	Template string          `json:"template"`
	Data     json.RawMessage `json:"data,omitempty"`
	Options  json.RawMessage `json:"options,omitempty"`
}

// Tipos de ScriptError.
const (
	ErrSyntax   = "syntax"   // o script não compila
	ErrRuntime  = "runtime"  // exceção não capturada
	ErrTimeout  = "timeout"  // estourou o prazo ou foi cancelado
	ErrInternal = "internal" // falha do próprio sandbox
)

// ScriptError é o erro que parou um script, com a posição no código do
// usuário — e não no código embrulhado que o goja de fato executou.
type ScriptError struct {
	Kind    string
	Name    string // nome do erro JavaScript: TypeError, SyntaxError...
	Message string
	Line    int // 1 é a primeira linha do script; 0 quando não se sabe
	Column  int
	Stack   string
}

// Error faz de ScriptError um erro comum de Go, para quem quer só registrar
// ou embrulhar o que aconteceu. É o texto de Localize em pt-BR.
func (e *ScriptError) Error() string {
	return e.Localize(i18n.PtBR)
}

// Localize é o Error() no idioma l. Message já sai do sandbox no idioma da
// execução (Input.Locale); o que muda aqui é só a moldura da posição — e é
// ela que quem mostra o erro numa tela em inglês não pode deixar em
// português.
func (e *ScriptError) Localize(l i18n.Locale) string {
	if e.Line > 0 {
		return i18n.T(l, "%s: %s (linha %d, coluna %d)", e.Name, e.Message, e.Line, e.Column)
	}
	return e.Name + ": " + e.Message
}

// Script é um trecho de código com a identidade de quem o guarda. É a unidade
// de uma cadeia: o script da coleção, o de cada pasta, o da requisição.
type Script struct {
	// Name aparece no rastro de pilha e na interface: "prerequest · coleção".
	Name string
	// Owner é "collection", "folder" ou "request".
	Owner string
	// OwnerName alimenta pm.execution.location.current.
	OwnerName string
	Code      string
}

// Donos possíveis de um Script.
const (
	OwnerCollection = "collection"
	OwnerFolder     = "folder"
	OwnerRequest    = "request"
)

// Chain é a cadeia de scripts de um evento: os da coleção, das pastas e da
// requisição, na ordem em que devem rodar, e o mundo que todos enxergam.
type Chain struct {
	// Event é EventPrerequest ou EventTest.
	Event   string
	Scripts []Script
	Info    Info
	// Request e Response têm o mesmo sentido que em Input.
	Request  Request
	Response *Response
	Cookies  []Cookie
	Scopes   Scopes
	// StopOnError interrompe a cadeia no primeiro script que falhar. Sem ela
	// os scripts seguintes rodam mesmo assim, como no Postman.
	StopOnError bool
	// StopOnFailure interrompe a cadeia depois do primeiro script com uma
	// asserção reprovada (pm.test pulado não conta). O script da asserção roda
	// até o fim; quem para é a cadeia.
	StopOnFailure bool
	// Timeout limita cada script da cadeia. Zero usa o prazo do Engine;
	// negativo tira o limite.
	Timeout time.Duration
	// Locale tem o mesmo sentido que em Input, e vale para todos os scripts
	// da cadeia.
	Locale i18n.Locale
}

// ScriptResult é o que um script da cadeia produziu.
type ScriptResult struct {
	// Script identifica quem rodou; o código não é repetido aqui.
	Script   Script
	Tests    []TestResult
	Console  []ConsoleEntry
	Err      *ScriptError
	Duration time.Duration
	// Abandoned tem o mesmo sentido que em Output.
	Abandoned bool
}

// ChainOutput é o resultado de uma cadeia inteira.
type ChainOutput struct {
	// Results traz um item por script que rodou. Script vazio não roda e não
	// aparece.
	Results []ScriptResult
	// Request é a requisição como ficou depois da cadeia inteira; só vem em
	// prerequest.
	Request *Request
	// RequestChanged é verdadeiro só quando algum script de fato alterou
	// pm.request. Quem chama só precisa converter Request de volta para o seu
	// modelo quando isto é verdadeiro.
	RequestChanged bool
	// Scopes são os escopos com as mutações aplicadas e os valores ainda
	// tipados: é o que segue para a próxima requisição de uma rodada.
	Scopes Scopes
	// Mutations é tudo que mudou, na ordem: é o que se persiste.
	Mutations Mutations
	// Next vale pela última chamada a setNextRequest na cadeia.
	Next NextRequest
	// Skip diz que um script de pré-requisição mandou não enviar.
	Skip       bool
	Visualizer *Visualizer
}

// Err devolve o primeiro erro da cadeia, ou nil quando todos os scripts
// chegaram ao fim. É a pergunta que decide se a requisição sai: um script de
// pré-requisição que quebrou não pode resultar num envio pela metade.
func (c *ChainOutput) Err() *ScriptError {
	for i := range c.Results {
		if c.Results[i].Err != nil {
			return c.Results[i].Err
		}
	}
	return nil
}
