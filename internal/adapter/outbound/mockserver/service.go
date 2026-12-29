package mockserver

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Serviços em contêiner atrás da porta do mock.
//
// A porta do mock funciona como proxy reverso na frente dos serviços da
// coleção: mocks fixos e com código têm prioridade, e o restante cai no serviço
// de prefixo mais longo. Este pacote conhece apenas Services, implementado por
// internal/adapter/outbound/containerservice e injetado via UseServices.

// PortService é o que a porta precisa saber de um serviço para rotear,
// sem I/O.
type PortService struct {
	ID, Name, Prefix string
	// StripPrefix tira o prefixo do caminho antes de encaminhar.
	StripPrefix bool
	// CORS é service.MockServiceCORS*: quem responde o preflight e escreve os
	// Access-Control-*.
	CORS string
	// Port é a de dentro do contêiner, só para as mensagens.
	Port int
}

// Services é o lado do gerente de serviços (internal/adapter/outbound/containerservice)
// que o servidor de mock usa. Declarado aqui, por quem consome.
type Services interface {
	// List devolve os serviços LIGADOS da coleção (enabled), na ordem;
	// lê o banco como o load dos mocks, a cada pedido.
	List(ctx context.Context, collectionID string) ([]PortService, error)
	// Connect sobe o serviço se estiver dormindo, espera ficar pronto até
	// 10 s e reserva uma vaga de conexão. O erro é sempre *ServiceError.
	Connect(ctx context.Context, serviceID string) (*Connection, error)
}

// Connection é a vaga de um pedido encaminhado a um serviço pronto.
type Connection struct {
	// Transport é o RoundTripper até a porta publicada do contêiner em
	// 127.0.0.1; a discagem que falha devolve *ServiceError.
	Transport http.RoundTripper
	// Release devolve a vaga; idempotente.
	Release func()
	// Record escreve a linha "request" no console do serviço.
	Record func(method, path string, status int, d time.Duration, bytes int64)
}

// ServiceError é a resposta que a porta dá em nome do serviço: status,
// Retry-After e o texto no idioma do pedido. O texto mora no catálogo de
// quem cria o erro (o gerente, para os estados; este pacote, para o
// encaminhamento), por isso vem como função.
type ServiceError struct {
	Status     int
	RetryAfter time.Duration
	// State é service.ServiceState*, e vai no JSON do erro.
	State   string
	Message func(locale i18n.Locale) string
}

// Error devolve o texto em português, o idioma do log; sem texto, o nome do
// status.
func (e *ServiceError) Error() string {
	if e.Message != nil {
		return e.Message(i18n.PtBR)
	}
	return http.StatusText(e.Status)
}

// ServiceErrorDetail expõe o estado do serviço e o provedor de texto localizado
// para que a camada de aplicação inspecione o erro por uma interface pequena,
// sem importar mockserver.
func (e *ServiceError) ServiceErrorDetail() (string, func(i18n.Locale) string) {
	return e.State, e.Message
}

// SelectService decide qual serviço atende o pedido (função pura): forced é
// o X-Resqui-Mock do pedido; names, os nomes dos mocks da rota que o Match
// achou (vazio quando nenhuma casou).
//
// A ordem:
//   - o X-Resqui-Mock com o nome de um serviço o força dentro do prefixo dele,
//     mesmo com rota casada ou subprefixo mais específico — a não ser que um
//     mock da rota tenha o mesmo nome: aí o par pedir/conferir continua
//     escolhendo o mock. Fora do prefixo, o header é ignorado para não
//     desviar chamadas de outros mocks ou serviços;
//   - com rota casada, os mocks fixos e em JavaScript respondem por cima: é
//     assim que se força um erro numa rota do servidor de verdade;
//   - sem rota, o serviço de prefixo mais longo, casado por segmento: /auth
//     atende /auth e /auth/x, e não /authx.
func SelectService(services []PortService, path, forced string, names []string) (PortService, bool) {
	if forced != "" && !slices.Contains(names, forced) {
		for _, s := range services {
			if s.Name == forced && matchesPrefix(path, cleanPrefix(s.Prefix)) {
				return s, true
			}
		}
	}
	if len(names) > 0 {
		return PortService{}, false
	}
	best, found := PortService{}, false
	length := -1
	for _, s := range services {
		p := cleanPrefix(s.Prefix)
		if !matchesPrefix(path, p) {
			continue
		}
		// Estritamente maior: num empate, que o banco não deixa acontecer,
		// fica o primeiro, como no Match.
		if len(p) > length {
			best, found, length = s, true, len(p)
		}
	}
	return best, found
}

// cleanPrefix devolve o prefixo sem a barra final, e "/" para o vazio. O
// modelo já guarda assim; repetir aqui deixa a regra pura não depender disso.
func cleanPrefix(p string) string {
	p = strings.TrimRight(p, "/")
	if p == "" {
		return "/"
	}
	return p
}

// matchesPrefix diz se o caminho está dentro do prefixo p (já limpo), por
// segmento.
func matchesPrefix(path, p string) bool {
	if p == "/" {
		return true
	}
	return path == p || strings.HasPrefix(path, p+"/")
}

// stripPrefix tira o prefixo p (já limpo) do caminho, se o caminho estiver
// dentro dele; o que sobra começa sempre com "/".
func stripPrefix(path, p string) (string, bool) {
	if p == "/" || !matchesPrefix(path, p) {
		return path, false
	}
	rest := path[len(p):]
	if rest == "" {
		rest = "/"
	}
	return rest, true
}

// Os erros do encaminhamento. Ficam neste pacote porque o texto mora no
// catálogo dele; quem os cria é o gerente dos serviços ao traduzir falhas de
// conexão em Connection.Transport.

// NewConnectionRefusedError é o 502 de um serviço no ar que não aceitou a conexão
// na porta dele: quase sempre um servidor que escuta só em 127.0.0.1 ou ::1
// dentro do contêiner, ou noutra porta.
func NewConnectionRefusedError(name string, port int) *ServiceError {
	return &ServiceError{Status: http.StatusBadGateway, Message: func(locale i18n.Locale) string {
		return i18n.T(locale, "o serviço %s não aceitou a conexão na porta %d (ele escuta em 0.0.0.0?)", name, port)
	}}
}

// NewConnectTimeoutError é o 504 da discagem que passou do prazo.
func NewConnectTimeoutError(name string, timeout time.Duration) *ServiceError {
	seconds := int((timeout + time.Second - 1) / time.Second)
	return &ServiceError{Status: http.StatusGatewayTimeout, Message: func(locale i18n.Locale) string {
		return i18n.T(locale, "o serviço %s não aceitou a conexão em %d s", name, seconds)
	}}
}

// NewConnectionsExhaustedError é o 503 do serviço que já tem todas as conexões
// abertas que cabem: responder na hora, com Retry-After, em vez de deixar o
// pedido pendente indefinidamente.
func NewConnectionsExhaustedError(name string, max int) *ServiceError {
	return &ServiceError{Status: http.StatusServiceUnavailable, RetryAfter: time.Second, Message: func(locale i18n.Locale) string {
		return i18n.T(locale, "o serviço %s já tem %d conexões abertas", name, max)
	}}
}

// NewConnectionDroppedError é o 502 quando a ligação com o contêiner cai.
func NewConnectionDroppedError(name string) *ServiceError {
	return &ServiceError{Status: http.StatusBadGateway, Message: func(locale i18n.Locale) string {
		return i18n.T(locale, "a ligação com o contêiner do serviço %s caiu", name)
	}}
}

// UseServices liga o gerente dos serviços em contêiner. Chame antes de ligar
// o primeiro mock: os pedidos o leem sem trava. Sem chamada (nil, o padrão),
// a porta responde como antes dos serviços, byte a byte.
func (m *Manager) UseServices(s Services) { m.services = s }
