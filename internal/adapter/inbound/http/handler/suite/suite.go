// Package suite expõe o handler HTTP de execução de coleções
// (POST /api/collections/{id}/run). Eventos de internal/application/suiteengine
// são repassados via SSE; erros anteriores ao primeiro evento retornam JSON 4xx.
// Fechar a conexão cancela a execução.
package suite

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/application/suiteengine"
	"github.com/lasfh/resqui/internal/domain/execution"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// MaxFullBodyBytes limita cada corpo em "full" a 300 KB para não sobrecarregar
// o stream SSE em rodadas longas; o restante continua no histórico.
const MaxFullBodyBytes = 300 << 10

// SuiteService é o contrato do serviço consumido pelo handler.
type SuiteService interface {
	Run(ctx context.Context, collectionID string, body dto.SuiteRunPayload, obs suiteengine.Observer) error
}

// Handler atende a rota da rodada de coleção.
type Handler struct {
	svc SuiteService
	log *slog.Logger
}

// NewHandler devolve o handler sobre o serviço.
func NewHandler(svc SuiteService, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// Run atende POST /api/collections/{id}/run: roda a coleção e transmite os
// eventos.
func (h *Handler) Run(w http.ResponseWriter, r *http.Request) {
	body, err := readRunBody(w, r)
	if err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}

	obs := &sseObserver{
		stream: handler.NewSSEStream(w), stopOnFailure: body.StopOnFailure, locale: i18n.FromContext(r.Context()),
	}
	if err := h.svc.Run(r.Context(), r.PathValue("id"), body, obs); err != nil {
		// Erros após abrir o SSE não podem mais ser escritos como JSON.
		if !obs.started() {
			handler.Fail(w, r, h.log, err)
		}
	}
}

// readRunBody usa io.ReadAll com MaxImportBody porque consumir o corpo até EOF
// permite ao net/http detectar o fechamento da conexão e cancelar a rodada.
func readRunBody(w http.ResponseWriter, r *http.Request) (dto.SuiteRunPayload, error) {
	var body dto.SuiteRunPayload
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, handler.MaxImportBody))
	if err != nil {
		return body, err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return body, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return body, dec.Decode(&body)
}

// sseObserver transmite eventos no envelope SSE; abre o stream no primeiro evento.
type sseObserver struct {
	mu            sync.Mutex
	stream        *handler.SSEStream
	stopOnFailure bool
	locale        i18n.Locale
	broken        bool
}

// Observe escreve um evento. O mutex protege contra chamadas concorrentes.
func (o *sseObserver) Observe(e suiteengine.Event) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.broken {
		return
	}
	o.stream.Open()
	switch e.Type {
	case suiteengine.EventRequest:
		e.Full = truncateFullBody(e.Full)
	case suiteengine.EventDone:
		if e.Aborted && e.Error == "" && o.stopOnFailure {
			e.Error = i18n.T(o.locale, "a rodada parou na primeira falha, como pedido (stopOnFailure)")
		}
	}
	if err := o.stream.Emit(e.Type, e); err != nil {
		o.broken = true
	}
}

func (o *sseObserver) started() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.stream.IsOpen()
}

// truncateFullBody copia a resposta antes de truncar para não mutar o
// ponteiro compartilhado com outros observadores.
func truncateFullBody(resp *execution.Response) *execution.Response {
	if resp == nil || len(resp.Body) <= MaxFullBodyBytes {
		return resp
	}
	copied := *resp
	cut := MaxFullBodyBytes
	if copied.BodyBase64 {
		// Mantém múltiplo de 4 para não quebrar o padding base64.
		cut -= cut % 4
	} else {
		// Recua até o início do rune UTF-8 para não gerar caractere inválido no JSON.
		for back := 0; back < utf8.UTFMax-1 && cut > 0 && !utf8.RuneStart(copied.Body[cut]); back++ {
			cut--
		}
	}
	copied.Body = copied.Body[:cut]
	copied.BodyTruncated = true
	return &copied
}
