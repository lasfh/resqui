package handler

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// SSEStream transmite respostas em text/event-stream (envelope start/event/end
// para /run, ou eventos arbitrários via Open + Emit para outros fluxos).
// Satisfaz httpclient.Stream sem importar aquele pacote.
// Não é seguro para uso concorrente; sincronize externamente se necessário.
type SSEStream struct {
	w      http.ResponseWriter
	rc     *http.ResponseController
	opened bool
}

// NewSSEStream prepara o fluxo sobre w sem escrever headers até Open ou Started.
func NewSSEStream(w http.ResponseWriter) *SSEStream {
	return &SSEStream{w: w, rc: http.NewResponseController(w)}
}

// Started abre o fluxo e emite o evento start com os metadados da resposta.
func (s *SSEStream) Started(resp *execution.Response) error {
	s.Open()
	return s.Emit("start", resp)
}

// Open escreve os headers de SSE de forma idempotente.
func (s *SSEStream) Open() {
	if s.opened {
		return
	}
	s.w.Header().Set("Content-Type", "text/event-stream")
	s.w.Header().Set("Cache-Control", "no-cache")
	// Desativa buffer em proxies reversos (nginx e afins).
	s.w.Header().Set("X-Accel-Buffering", "no")
	s.w.WriteHeader(http.StatusOK)
	s.opened = true
}

// IsOpen indica se os headers do fluxo já foram enviados.
func (s *SSEStream) IsOpen() bool { return s.opened }

// Event emite um evento SSE recebido do servidor de origem.
func (s *SSEStream) Event(e execution.SSEEvent) error { return s.Emit("event", e) }

// End emite o evento end omitindo os eventos já enviados individualmente.
func (s *SSEStream) End(resp *execution.Response) {
	summary := *resp
	summary.Events = nil
	_ = s.Emit("end", &summary)
}

// Emit envia um evento SSE com payload JSON e faz flush imediato.
// Não abre o fluxo automaticamente.
func (s *SSEStream) Emit(name string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return i18n.Errorf("serializar %s: %w", name, err)
	}
	// json.Marshal escapa quebras de linha, então o dado cabe numa linha só.
	if _, err := fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", name, data); err != nil {
		return err
	}
	return s.rc.Flush()
}

// Comment envia uma linha de heartbeat SSE e faz flush imediato sem abrir o fluxo.
func (s *SSEStream) Comment() error {
	if _, err := io.WriteString(s.w, ":\n\n"); err != nil {
		return err
	}
	return s.rc.Flush()
}

// SetWriteDeadline define prazo nas próximas escritas do fluxo porque o
// servidor HTTP não usa WriteTimeout global em rotas SSE longas.
func (s *SSEStream) SetWriteDeadline(t time.Time) error { return s.rc.SetWriteDeadline(t) }
