// Package benchmark expõe o endpoint SSE de mini benchmark / teste de carga.
package benchmark

import (
	"context"
	"log/slog"
	"net/http"
	"sync"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	svcbenchmark "github.com/lasfh/resqui/internal/application/benchmark"
	"github.com/lasfh/resqui/internal/application/dto"
	dombench "github.com/lasfh/resqui/internal/domain/benchmark"
)

// BenchmarkService é o contrato do caso de uso consumido pelo handler HTTP.
type BenchmarkService interface {
	Run(ctx context.Context, payload dto.BenchmarkPayload, obs svcbenchmark.Observer) error
}

// Handler atende POST /api/benchmark transmitindo os eventos em SSE.
type Handler struct {
	svc  BenchmarkService
	log  *slog.Logger
	life *handler.Lifecycle
}

// NewHandler devolve o handler HTTP do benchmark.
func NewHandler(svc BenchmarkService, log *slog.Logger, life *handler.Lifecycle) *Handler {
	return &Handler{svc: svc, log: log, life: life}
}

// Run decodifica a configuração e transmite start, progress e done em SSE.
// Erros anteriores ao primeiro evento retornam JSON com o status HTTP adequado.
func (h *Handler) Run(w http.ResponseWriter, r *http.Request) {
	var payload dto.BenchmarkPayload
	if err := handler.Decode(w, r, &payload); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}

	ctx, stop := h.life.Done(r)
	defer stop()

	obs := &sseObserver{stream: handler.NewSSEStream(w)}
	if err := h.svc.Run(ctx, payload, obs); err != nil && !obs.started() {
		handler.Fail(w, r, h.log, err)
	}
}

type sseObserver struct {
	mu     sync.Mutex
	stream *handler.SSEStream
	broken bool
}

func (o *sseObserver) Observe(e dombench.Event) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.broken {
		return
	}
	o.stream.Open()
	if err := o.stream.Emit(e.Type, e); err != nil {
		o.broken = true
	}
}

func (o *sseObserver) started() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.stream.IsOpen()
}
