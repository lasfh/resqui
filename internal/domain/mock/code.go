package mock

import (
	"encoding/base64"

	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// MaxMockRequestBodyBytes limita o corpo recebido pelo mock (1 MiB). Um JSON
// de 8 MiB vira mais de 100 MiB no interpretador; o teto vem antes da leitura.
const MaxMockRequestBodyBytes = 1 << 20

// MockSource traz apenas os dados necessários para carregar um mock com código
// no programa da coleção.
type MockSource struct {
	ID     string
	Method string
	Path   string
	Code   string
}

// MockHTTPRequest é o pedido entregue ao manipulador de mock com código.
// Headers usa pares em vez de mapa para preservar ordem e duplicatas.
type MockHTTPRequest struct {
	Method  string      `json:"method"`
	Path    string      `json:"path"`
	Query   string      `json:"query"`
	Headers [][2]string `json:"headers"`
	Body    string      `json:"body"`
}

// MockHTTPResponse é a resposta retornada pelo manipulador, já validada pelo
// servidor (status, headers proibidos e limite de corpo).
type MockHTTPResponse struct {
	Status        int         `json:"status"`
	Headers       [][2]string `json:"headers"`
	Body          string      `json:"body"`
	BodyTruncated bool        `json:"bodyTruncated"`
	DelayMS       int         `json:"delayMs"`
}

// Tipos de erro de um mock com código (MockCodeError.Kind).
const (
	MockErrorSyntax          = "syntax"
	MockErrorRuntime         = "runtime"
	MockErrorTimeout         = "timeout"
	MockErrorInvalidResponse = "invalid-response"
	MockErrorMemory          = "memory"
	MockErrorUnavailable     = "unavailable"
)

// MockCodeError descreve a falha ao rodar um manipulador. Line e Column são
// 1-indexados no código do usuário (0 quando desconhecidos).
type MockCodeError struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
}

// MockTryRequest executa um manipulador uma vez num trabalhador avulso, sem
// ligar o mock nem alterar o estado em execução. Stream define o roteiro do
// cliente simulado para handlers SSE ou WebSocket.
type MockTryRequest struct {
	Code    string          `json:"code"`
	Path    string          `json:"path"`
	Seed    string          `json:"seed,omitempty"`
	Request MockHTTPRequest `json:"request"`
	Stream  *MockTryStream  `json:"stream,omitempty"`
}

// Validate confere os tetos do teste: os mesmos do mock gravado.
// O pedido de teste não tem nome (não é salvo na coleção).
func (r MockTryRequest) Validate() error {
	if err := validateKindAndCode(MockKindCode, r.Code); err != nil {
		return err
	}
	if err := ValidateMockSeed(r.Seed); err != nil {
		return err
	}
	if len(r.Request.Body) > MaxMockRequestBodyBytes {
		return i18n.Errorf("o corpo do pedido passa do limite de %d MiB", MaxMockRequestBodyBytes>>20)
	}
	if r.Stream != nil {
		if err := r.Stream.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// Limites do roteiro simulado de SSE/WebSocket (o relógio é simulado, então
// o teto segura o tamanho da transcrição, não o tempo real).
const (
	MaxMockTryStreamInputs = 100
	// MaxMockStreamMessageBytes limita cada mensagem WebSocket (decodificada) e
	// cada campo data de evento SSE (1 MiB).
	MaxMockStreamMessageBytes     = 1 << 20
	MockTryStreamDefaultHorizonMS = 10_000
	MinMockTryStreamHorizonMS     = 1_000
	MaxMockTryStreamHorizonMS     = 60_000
)

// MockTryStream define as entradas do cliente simulado e o horizonte (0 usa o
// padrão de 10 s). As entradas são ordenadas por AtMS de forma estável.
type MockTryStream struct {
	Inputs    []MockTryInput `json:"inputs"`
	HorizonMS int            `json:"horizonMs"`
}

// MockTryInput representa uma ação do cliente simulado: exatamente um entre
// Text, Base64 e Close. Ponteiros distinguem mensagem vazia de campo ausente.
type MockTryInput struct {
	AtMS   int     `json:"atMs"`
	Text   *string `json:"text,omitempty"`
	Base64 *string `json:"base64,omitempty"`
	Close  *int    `json:"close,omitempty"`
}

// Horizon é o horizonte efetivo do roteiro, em milissegundos simulados.
func (s MockTryStream) Horizon() int {
	if s.HorizonMS == 0 {
		return MockTryStreamDefaultHorizonMS
	}
	return s.HorizonMS
}

// Validate confere o roteiro antes de qualquer código rodar: o tamanho, o
// instante de cada entrada dentro do horizonte, uma forma só por entrada, o
// base64 e o código de fechamento que o protocolo deixa ir no fio.
func (s MockTryStream) Validate() error {
	if s.HorizonMS != 0 && (s.HorizonMS < MinMockTryStreamHorizonMS || s.HorizonMS > MaxMockTryStreamHorizonMS) {
		return i18n.Errorf("o tempo simulado tem de ficar entre %d e %d s", MinMockTryStreamHorizonMS/1000, MaxMockTryStreamHorizonMS/1000)
	}
	if len(s.Inputs) > MaxMockTryStreamInputs {
		return i18n.Errorf("o teste pode ter até %d entradas do cliente", MaxMockTryStreamInputs)
	}
	horizon := s.Horizon()
	for i, e := range s.Inputs {
		n := i + 1 // como a pessoa conta
		forms := 0
		for _, present := range []bool{e.Text != nil, e.Base64 != nil, e.Close != nil} {
			if present {
				forms++
			}
		}
		if forms != 1 {
			return i18n.Errorf("a entrada %d do cliente tem de ter exatamente um de text, base64 ou close", n)
		}
		if e.AtMS < 0 || e.AtMS > horizon {
			return i18n.Errorf("o instante da entrada %d tem de ficar entre 0 e %d ms", n, horizon)
		}
		switch {
		case e.Text != nil:
			if len(*e.Text) > MaxMockStreamMessageBytes {
				return i18n.Errorf("a mensagem da entrada %d passa do limite de %d MiB", n, MaxMockStreamMessageBytes>>20)
			}
		case e.Base64 != nil:
			// O tamanho codificado vem primeiro: decodificar um texto de
			// 100 MiB só para recusá-lo seria o trabalho que o teto evita.
			if base64.StdEncoding.DecodedLen(len(*e.Base64)) > MaxMockStreamMessageBytes+2 {
				return i18n.Errorf("a mensagem da entrada %d passa do limite de %d MiB", n, MaxMockStreamMessageBytes>>20)
			}
			b, err := base64.StdEncoding.DecodeString(*e.Base64)
			if err != nil {
				return i18n.Errorf("a entrada %d não está em base64 válido", n)
			}
			if len(b) > MaxMockStreamMessageBytes {
				return i18n.Errorf("a mensagem da entrada %d passa do limite de %d MiB", n, MaxMockStreamMessageBytes>>20)
			}
		case e.Close != nil:
			if !MockCloseCodeAllowed(*e.Close) {
				return i18n.Errorf("código de fechamento inválido na entrada %d: %d (use 1000–1003, 1007–1014 ou 3000–4999)", n, *e.Close)
			}
		}
	}
	return nil
}

// MockCloseCodeAllowed indica se um código de fechamento WebSocket pode ir no
// fio (exclui 1004–1006, 1015 e 2000–2999 reservados pelo RFC 6455).
func MockCloseCodeAllowed(code int) bool {
	return (code >= 1000 && code <= 1003) || (code >= 1007 && code <= 1014) || (code >= 3000 && code <= 4999)
}

// MockTryResult é a resposta do teste (erros do manipulador vêm em Error).
// StateError separa falhas ao ler ctx.state sem descartar uma Response válida.
// Em SSE, WebSocket ou uso de temporizadores, Simulated indica relógio simulado.
type MockTryResult struct {
	Response   *MockHTTPResponse `json:"response"`
	Error      *MockCodeError    `json:"error"`
	Logs       []string          `json:"logs"`
	State      string            `json:"state,omitempty"`
	StateError *MockCodeError    `json:"stateError,omitempty"`
	DurationMS int64             `json:"durationMs"`

	Type      string                `json:"type,omitempty"`
	Events    []execution.SSEEvent  `json:"events,omitempty"`
	Messages  []execution.WSMessage `json:"messages,omitempty"`
	Close     *execution.WSClose    `json:"close,omitempty"`
	End       string                `json:"end,omitempty"`
	Simulated bool                  `json:"simulated,omitempty"`
	Sandbox   string                `json:"sandbox,omitempty"`
	// ClosedBy distingue fechamento pelo mock ou pelo cliente simulado quando End é "closed".
	ClosedBy string `json:"closedBy,omitempty"`
}

// Valores de MockTryResult.Type.
const (
	MockTryTypeHTTP      = "http"
	MockTryTypeSSE       = "sse"
	MockTryTypeWebSocket = "websocket"
)

// Valores de MockTryResult.End.
const (
	MockTryEndClosed  = "closed"
	MockTryEndIdle    = "idle"
	MockTryEndHorizon = "horizon"
	MockTryEndLimit   = "limit"
)

// Valores de MockTryResult.ClosedBy.
const (
	MockTryClosedByMock   = "mock"
	MockTryClosedByClient = "client"
)

// MockState resume o estado atual do mock com código (Running=false devolve o
// estado inicial). Sandbox vem vazio antes do primeiro trabalhador subir.
type MockState struct {
	Running bool   `json:"running"`
	State   string `json:"state"`
	Bytes   int    `json:"bytes"`
	Sandbox string `json:"sandbox,omitempty"`
}
