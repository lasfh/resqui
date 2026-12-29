package mockserver

import "context"

// Fluxos abertos por mocks com código (SSE ou WebSocket). A conexão é deste
// pacote; o que mandar e quando fica no executor (internal/adapter/outbound/mockjs).
// A interface mora aqui para o servidor não depender do trabalhador.

// Tipos de fluxo (Stream.Kind).
const (
	StreamSSE       = "sse"
	StreamWebSocket = "websocket"
)

// Stream é uma conexão longa aberta por um manipulador. Quem a implementa é o
// executor; este pacote só a serve. Os métodos podem ser chamados de
// goroutines diferentes (a que escreve espera em Wait enquanto a que lê
// entrega em Receive).
type Stream interface {
	// Kind é StreamSSE ou StreamWebSocket.
	Kind() string
	// Protocol é o subprotocolo do WebSocket que o manipulador escolheu
	// (um dos que o cliente ofereceu), ou vazio.
	Protocol() string
	// Headers são os headers que o manipulador pôs na abertura. O
	// servidor os passa por AllowedHeader antes de escrever.
	Headers() [][2]string
	// Wait devolve o que mandar ao cliente, esperando até haver algo ou
	// ctx acabar. Um Frame com Close é o último.
	Wait(ctx context.Context) ([]Frame, error)
	// Receive entrega ao manipulador uma mensagem do cliente. Bloqueia
	// quando há mensagens demais esperando o trabalhador: é a contrapressão
	// (o servidor para de ler o socket, e o TCP segura o cliente).
	Receive(ctx context.Context, data []byte, binary bool) error
	// Shutdown avisa que o cliente saiu ou que o servidor desistiu. Pode ser
	// chamado mais de uma vez; só a primeira vale.
	Shutdown(code int, reason string)
}

// Frame é uma coisa a mandar ao cliente de um fluxo: um evento ou um
// comentário no SSE, uma mensagem no WebSocket, ou o fim.
type Frame struct {
	// SSE
	Event   *SSEEvent
	Comment *string
	// WebSocket
	Data   []byte
	Binary bool
	// Close encerra a conexão; Code e Reason valem no WebSocket.
	Close  bool
	Code   int
	Reason string
}

// SSEEvent é um evento de text/event-stream. Os campos sem o Has*
// correspondente não saem (um id vazio é diferente de nenhum id: ele zera o
// Last-Event-ID do cliente); Data sai em uma linha data: por linha do texto.
type SSEEvent struct {
	Event    string
	Data     string
	HasData  bool
	ID       string
	HasID    bool
	Retry    int
	HasRetry bool
}
