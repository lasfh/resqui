// Package execution define modelos de domínio para respostas de execução
// HTTP/SSE/WebSocket, tempos, detalhes de rede, cookies, histórico e fluxos capturados.
package execution

import (
	"github.com/lasfh/resqui/internal/domain/script"
	"github.com/lasfh/resqui/internal/domain/shared"
	"time"
)

// ExecutedRequest é o retrato do que foi de fato enviado pela rede,
// já com variáveis resolvidas — útil para depuração no frontend.
type ExecutedRequest struct {
	Method  string              `json:"method"`
	URL     string              `json:"url"`
	Headers map[string][]string `json:"headers"`
	Body    string              `json:"body,omitempty"`
}

// Valores de SameSite em um cookie da resposta; vazio quando ausente.
const (
	SameSiteLax    = "lax"
	SameSiteStrict = "strict"
	SameSiteNone   = "none"
)

// ResponseCookie é um Set-Cookie da resposta já separado em nome, valor e
// atributos. Raw guarda a linha original: um Set-Cookie que o parser não
// entende continua visível, em vez de sumir da tela.
type ResponseCookie struct {
	Name    string           `json:"name"`
	Value   string           `json:"value"`
	Domain  string           `json:"domain,omitempty"`
	Path    string           `json:"path,omitempty"`
	Expires shared.Timestamp `json:"expires"`
	// MaxAge segue a convenção do net/http: zero é atributo ausente e negativo
	// é `Max-Age=0`, o pedido para apagar o cookie agora.
	MaxAge   int    `json:"maxAge,omitempty"`
	Secure   bool   `json:"secure,omitempty"`
	HTTPOnly bool   `json:"httpOnly,omitempty"`
	SameSite string `json:"sameSite,omitempty"`
	Raw      string `json:"raw"`
}

// JarCookie é um cookie guardado pelo jar de uma coleção. A identidade é o
// trio domínio/caminho/nome, como manda o RFC 6265: dois cookies de mesmo nome
// em caminhos diferentes são dois cookies, e não um sobrescrevendo o outro.
type JarCookie struct {
	Domain string `json:"domain"`
	Path   string `json:"path"`
	Name   string `json:"name"`
	Value  string `json:"value"`
	// HostOnly marca o cookie que veio sem atributo Domain: vale só para o
	// host exato que o mandou, e não para os subdomínios dele.
	HostOnly bool   `json:"hostOnly"`
	Secure   bool   `json:"secure,omitempty"`
	HTTPOnly bool   `json:"httpOnly,omitempty"`
	SameSite string `json:"sameSite,omitempty"`
	// Expires zerado é cookie de sessão. O navegador o apagaria ao fechar; aqui
	// ele fica até a coleção ser limpa, porque um cliente de API é aberto e
	// fechado o tempo todo e perder a sessão a cada vez seria só estorvo.
	Expires   shared.Timestamp `json:"expires"`
	UpdatedAt shared.Timestamp `json:"updatedAt"`
}

// Expired diz se o cookie já passou da validade em t. Cookie de sessão
// (Expires zerado) nunca expira sozinho.
func (c JarCookie) Expired(t time.Time) bool {
	return !c.Expires.IsZero() && !c.Expires.After(t)
}

// SSEEvent é um evento de uma resposta em text/event-stream, já separado nos
// campos do protocolo. Um comentário (`: ping`) chega como evento só com
// Comment preenchido: é o batimento que mantém a conexão viva, e escondê-lo
// faria um fluxo silencioso parecer um fluxo travado.
type SSEEvent struct {
	// Index é a ordem de chegada, começando em 1.
	Index int `json:"index"`
	// Event é o nome do evento; vazio é o `message` padrão do protocolo.
	Event string `json:"event,omitempty"`
	Data  string `json:"data,omitempty"`
	ID    string `json:"id,omitempty"`
	// Retry é o intervalo de reconexão sugerido pelo servidor, em milissegundos.
	Retry int `json:"retry,omitempty"`
	// Comment é o texto de uma linha de comentário. É ponteiro porque um `:`
	// sozinho — batimento sem texto, dos mais comuns — tem comentário vazio, e
	// não nenhum: nulo é o que separa um comentário de um evento de verdade.
	Comment *string `json:"comment,omitempty"`
	// ElapsedMS é o tempo desde o início da execução até este evento — a
	// pergunta que se faz o tempo todo ao olhar um fluxo.
	ElapsedMS float64 `json:"elapsedMs"`
}

// Direção de uma mensagem numa sessão de WebSocket.
const (
	WSSent     = "out"
	WSReceived = "in"
)

// WSMessage é uma mensagem trocada numa sessão de WebSocket.
type WSMessage struct {
	// Index é a ordem na conversa, contando os dois lados, começando em 1.
	Index     int    `json:"index"`
	Direction string `json:"direction"`
	Data      string `json:"data"`
	// Binary marca a mensagem que veio em quadro binário; aí Data está em
	// base64, porque nem toda sequência de bytes é texto válido.
	Binary bool `json:"binary,omitempty"`
	// Size é o tamanho em bytes do quadro, antes de qualquer codificação.
	Size      int     `json:"size"`
	ElapsedMS float64 `json:"elapsedMs"`
}

// WSClose é como uma sessão de WebSocket terminou. O código vem do RFC 6455:
// 1000 é o encerramento combinado, 1006 é a conexão que caiu sem despedida.
type WSClose struct {
	Code   int    `json:"code"`
	Reason string `json:"reason,omitempty"`
}

// Network é o retrato da conexão por onde a resposta veio: por onde saiu, para
// onde foi e o que o TLS negociou. É informativo — nada aqui muda o que foi
// enviado —, mas é o que responde às perguntas que só aparecem quando algo dá
// errado: em qual IP este domínio resolveu, o certificado está para vencer, a
// conexão foi reaproveitada.
type Network struct {
	// HTTPVersion é a versão que de fato foi usada, e não a pedida nas opções.
	HTTPVersion   string `json:"httpVersion,omitempty"`
	LocalAddress  string `json:"localAddress,omitempty"`
	RemoteAddress string `json:"remoteAddress,omitempty"`
	// Reused marca a conexão que já estava aberta de uma execução anterior;
	// nela não há handshake, e por isso os tempos não são comparáveis.
	Reused     bool   `json:"reused,omitempty"`
	TLSVersion string `json:"tlsVersion,omitempty"`
	TLSCipher  string `json:"tlsCipher,omitempty"`
	// CertificateCN é o dono do certificado apresentado pelo servidor; sem
	// common name, o primeiro nome alternativo dele.
	CertificateCN string           `json:"certificateCn,omitempty"`
	IssuerCN      string           `json:"issuerCn,omitempty"`
	CertExpiresAt shared.Timestamp `json:"certExpiresAt"`
}

// Timings reparte a duração de uma execução nas fases da conexão, em
// milissegundos. Fase que não aconteceu — conexão reaproveitada não resolve DNS
// nem refaz o TLS — fica em zero.
type Timings struct {
	DNS float64 `json:"dns,omitempty"`
	// Connect, no HTTP/3, já inclui o TLS, que é negociado dentro da conexão
	// QUIC; TLS fica em zero.
	Connect float64 `json:"connect,omitempty"`
	TLS     float64 `json:"tls,omitempty"`
	// FirstByte vai do fim do envio até o primeiro byte da resposta.
	FirstByte float64 `json:"firstByte,omitempty"`
	Download  float64 `json:"download,omitempty"`
}

// Response é o resultado de uma execução.
type Response struct {
	Status     int                 `json:"status"`
	StatusText string              `json:"statusText"`
	Headers    map[string][]string `json:"headers"`
	Body       string              `json:"body"`
	// BodyBase64 indica que Body está codificado por não ser texto válido.
	BodyBase64 bool `json:"bodyBase64"`
	// BodyCharset nomeia a codificação de origem quando o corpo precisou ser
	// convertido para UTF-8; fica vazio quando a resposta já era UTF-8.
	BodyCharset string `json:"bodyCharset,omitempty"`
	// BodyTruncated avisa que Body não é a resposta inteira: ela passou do que
	// cabe na memória ao ser lida, ou do que o histórico guarda. Sem a marca,
	// um JSON cortado no meio parece um JSON que o servidor mandou quebrado.
	BodyTruncated bool    `json:"bodyTruncated,omitempty"`
	Size          int64   `json:"size"`
	DurationMS    float64 `json:"durationMs"`
	ContentType   string  `json:"contentType"`
	// Cookies são os Set-Cookie da resposta, já interpretados.
	Cookies []ResponseCookie `json:"cookies,omitempty"`
	// Stream marca a resposta que veio como fluxo (text/event-stream): o corpo
	// não é um documento que acaba, e sim os eventos de Events.
	Stream bool       `json:"stream,omitempty"`
	Events []SSEEvent `json:"events,omitempty"`
	// EventCount conta tudo que chegou, inclusive o que não coube em Events —
	// um fluxo pode durar horas, e guardá-lo inteiro encheria a memória.
	EventCount int `json:"eventCount,omitempty"`
	// WebSocket marca o retrato de uma sessão de socket: o status é o 101 do
	// aperto de mão, e o conteúdo são as mensagens dos dois lados.
	WebSocket bool        `json:"webSocket,omitempty"`
	Messages  []WSMessage `json:"messages,omitempty"`
	// MessageCount conta a conversa inteira, inclusive o que não coube em
	// Messages — uma sessão pode ficar aberta o dia todo.
	MessageCount int      `json:"messageCount,omitempty"`
	Close        *WSClose `json:"close,omitempty"`
	// GRPC reúne o código, mensagem, método e trailers de uma chamada gRPC.
	GRPC *GRPCResponse `json:"grpc,omitempty"`
	// Network é nulo quando não houve conexão — uma URL inválida, um DNS que
	// não resolveu — e nesses casos não há nada a contar sobre ela.
	Network *Network `json:"network,omitempty"`
	// Timings é nulo quando o transporte não mediu as fases, e não zerado: uma
	// tela que mostrasse 0 ms de espera estaria afirmando o que ninguém mediu.
	Timings *Timings        `json:"timings,omitempty"`
	Request ExecutedRequest `json:"request"`
	Error   string          `json:"error,omitempty"`
	// Warnings são avisos do transporte que não são erro — a execução deu
	// certo, mas a tela precisa contar algo sobre ela: uma codificação de
	// conteúdo que não se decodifica (o corpo vem como chegou), um gzip
	// quebrado. Moram aqui, e não no relato dos scripts, porque existem mesmo
	// quando nenhum script roda.
	Warnings []string `json:"warnings,omitempty"`
	// Tests, Console e Script são o que os scripts da requisição deixaram: os
	// resultados dos pm.test na ordem em que rodaram, o que foi escrito no
	// console, e o relato do resto. Ficam vazios quando nenhum script rodou.
	// Um script que quebra aparece em Script, e não em Error, que é da rede:
	// depois de um 200, script quebrado não vira erro de conexão.
	Tests   []script.TestResult   `json:"tests,omitempty"`
	Console []script.ConsoleEntry `json:"console,omitempty"`
	Script  *script.ScriptReport  `json:"script,omitempty"`
}

// HistoryEntry guarda uma execução para consulta posterior.
type HistoryEntry struct {
	ID         string           `json:"id"`
	RequestID  *string          `json:"requestId"`
	Name       string           `json:"name"`
	Method     string           `json:"method"`
	URL        string           `json:"url"`
	Status     int              `json:"status"`
	DurationMS float64          `json:"durationMs"`
	Size       int64            `json:"size"`
	Response   *Response        `json:"response,omitempty"`
	CreatedAt  shared.Timestamp `json:"createdAt"`
}

// ReceivedResponse é a versão mínima de uma resposta do histórico para geração
// de mocks. Da URL, headers enviados e cookies saem apenas os valores em
// Secrets, usados exclusivamente para ocultação. Não viaja na API.
type ReceivedResponse struct {
	// Method é o método com que a requisição foi executada: ela pode ter sido
	// editada depois, e a resposta de outro método não é a desta rota.
	Method     string
	Status     int
	StatusText string
	// ContentType é o da resposta, como o transporte o guardou.
	ContentType string
	// Body é o começo do corpo, em texto; vazio quando ele é binário
	// (BodyBase64) ou um fluxo de eventos (Stream), que não vão ao contexto.
	Body string
	// BodyTruncated diz que Body não é o corpo inteiro: o histórico ou a
	// leitura o cortaram, ou a leitura da resposta parou no meio (o erro da
	// execução), e o fim pode ser o começo de um segredo.
	BodyTruncated bool
	BodyBase64    bool
	Stream        bool
	WebSocket     bool
	CreatedAt     shared.Timestamp
	// Secrets são os segredos que a execução revelou (redact.ResponseSecrets:
	// o valor dos headers de credencial enviados, os parâmetros sensíveis da
	// URL executada, os cookies que a resposta mandou guardar) — o token de um
	// rascunho, de um script ou do OAuth 2.0, que a coleção salva não conhece
	// e que o servidor pode ecoar no corpo. Servem SÓ à ocultação, como no MCP
	// ao mostrar uma execução: o construtor nunca os escreve.
	Secrets []string
}

// ReceivedStream é a sessão em fluxo mais recente de uma requisição no
// histórico, no formato mínimo usado pela geração de mocks (primeiros eventos
// SSE ou mensagens WebSocket). Secrets carrega apenas valores para ocultação.
type ReceivedStream struct {
	// Method é o método gravado; sessões WebSocket usam WS (internal/application/run).
	Method    string
	WebSocket bool
	// Events são os primeiros eventos de verdade, na ordem de chegada; os
	// comentários (o batimento) não vêm.
	Events []SSEEvent
	// Messages são as primeiras mensagens da sessão, dos dois lados.
	Messages []WSMessage
	Secrets  []string
}
