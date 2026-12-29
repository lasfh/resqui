// Package run expõe os handlers HTTP para executar requisições salvas ou
// avulsas. Quando stream=true e o destino responde em text/event-stream, a
// resposta vira SSE via handler.SSEStream, com o resumo final no evento end.
package run

import (
	"context"
	"log/slog"
	"net/http"

	httpdto "github.com/lasfh/resqui/internal/adapter/inbound/http/dto"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
)

// RunService é o contrato do serviço consumido pelo handler.
type RunService interface {
	GetRequest(ctx context.Context, id string) (*collection.Request, error)
	Saved(ctx context.Context, saved *collection.Request, payload dto.RunPayload, stream httpclient.Stream) (*execution.Response, error)
	AdHoc(ctx context.Context, payload dto.RunPayload, stream httpclient.Stream) (*execution.Response, error)
}

// Handler atende as rotas que executam uma requisição.
type Handler struct {
	svc       RunService
	log       *slog.Logger
	lifecycle *handler.Lifecycle
}

// NewHandler devolve o handler sobre o serviço. lifecycle permite encerrar fluxos
// SSE no shutdown do servidor; se nil, nunca encerra.
func NewHandler(svc RunService, log *slog.Logger, lifecycle *handler.Lifecycle) *Handler {
	return &Handler{svc: svc, log: log, lifecycle: lifecycle}
}

// Saved atende POST /api/requests/{id}/run e executa a requisição salva ou o
// rascunho informado no corpo.
func (h *Handler) Saved(w http.ResponseWriter, r *http.Request) {
	// Busca antes de ler o corpo para devolver 404 imediato e evitar reler no serviço.
	saved, err := h.svc.GetRequest(r.Context(), r.PathValue("id"))
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	// Corpo opcional; apenas payloads com Content-Length declarado são lidos.
	var payload dto.RunPayload
	if r.ContentLength > 0 {
		if err := handler.Decode(w, r, &payload); err != nil {
			handler.WriteInvalidBody(w, r, err)
			return
		}
	}
	h.execute(w, r, payload.Stream, func(ctx context.Context, stream httpclient.Stream) (*execution.Response, error) {
		return h.svc.Saved(ctx, saved, payload, stream)
	})
}

// AdHoc atende POST /api/run: executa a requisição que veio inteira no corpo.
func (h *Handler) AdHoc(w http.ResponseWriter, r *http.Request) {
	var payload dto.RunPayload
	if err := handler.Decode(w, r, &payload); err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	h.execute(w, r, payload.Stream, func(ctx context.Context, stream httpclient.Stream) (*execution.Response, error) {
		return h.svc.AdHoc(ctx, payload, stream)
	})
}

func (h *Handler) execute(w http.ResponseWriter, r *http.Request, stream bool,
	fn func(ctx context.Context, stream httpclient.Stream) (*execution.Response, error),
) {
	ctx := r.Context()
	// Mantém target como nil sem tipo quando stream=false; um *SSEStream nulo
	// dentro da interface faria o httpclient tentar transmitir.
	var (
		sse    *handler.SSEStream
		target httpclient.Stream
	)
	if stream {
		// Encerra fluxos SSE abertos no shutdown para não bloquear até o timeout.
		var stop context.CancelFunc
		ctx, stop = h.lifecycle.Done(r)
		defer stop()
		sse = handler.NewSSEStream(w)
		target = sse
	}

	resp, err := fn(ctx, target)
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}

	// Com o fluxo aberto os headers já foram enviados; o desfecho vai no evento end.
	if sse != nil && sse.IsOpen() {
		sse.End(resp)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.ResponseFromDomain(resp))
}
