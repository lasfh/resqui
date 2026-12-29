package mock

import (
	"context"
	"net/http"
	"strconv"
	"time"

	httpdto "github.com/lasfh/resqui/internal/adapter/inbound/http/dto"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/i18n"
	dommock "github.com/lasfh/resqui/internal/domain/mock"
)

const defaultInspectionHeartbeat = 15 * time.Second

// InspectionService é o contrato opcional usado pelas rotas de inspetor ao vivo
// do servidor mock.
type InspectionService interface {
	CheckInspectionClient(ctx context.Context, fromMCP bool) error
	SubscribeTraffic(ctx context.Context, collectionID string, after uint64, fromMCP bool) (backlog []dommock.MockTrafficEntry, dropped uint64, reset bool, ch <-chan dommock.MockTrafficEvent, cancel func(), err error)
	ClearTraffic(ctx context.Context, collectionID string, fromMCP bool) error
}

var errInvalidInspectionAfter = i18n.New("after inválido: use o seq da última entrada recebida")

// Events atende GET /api/collections/{id}/mock/events (SSE ao vivo).
func (h *Handler) Events(w http.ResponseWriter, r *http.Request) {
	if h.inspection == nil {
		handler.WriteLocalizedError(w, r, http.StatusServiceUnavailable, i18n.New("este processo não tem servidor mock"))
		return
	}
	fromMCP := handler.IsMCPRequest(r)
	if err := h.inspection.CheckInspectionClient(r.Context(), fromMCP); err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	after, err := parseInspectionAfter(r)
	if err != nil {
		handler.WriteLocalizedError(w, r, http.StatusBadRequest, err)
		return
	}
	ctx := r.Context()
	stop := func() {}
	if h.lifecycle != nil {
		ctx, stop = h.lifecycle.Done(r)
	}
	defer stop()

	backlog, dropped, reset, events, cancel, err := h.inspection.SubscribeTraffic(r.Context(), r.PathValue("id"), after, fromMCP)
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	defer cancel()

	stream := handler.NewSSEStream(w)
	stream.Open()
	if stream.Comment() != nil {
		return
	}
	last := after
	if reset {
		if stream.Emit("reset", struct{}{}) != nil {
			return
		}
		last = 0
	}
	if dropped > 0 {
		if stream.Emit("dropped", dto.DroppedLines{N: dropped}) != nil {
			return
		}
		if len(backlog) == 0 {
			last += dropped
		}
	}
	for _, entry := range backlog {
		if entry.Seq <= last {
			continue
		}
		if stream.Emit("entry", httpdto.MockTrafficEntryFromDomain(entry)) != nil {
			return
		}
		last = entry.Seq
	}

	interval := h.heartbeat
	if interval <= 0 {
		interval = defaultInspectionHeartbeat
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if stream.Comment() != nil {
				return
			}
		case ev, open := <-events:
			if !open {
				return
			}
			if ev.Cleared {
				if stream.Emit("cleared", struct{}{}) != nil {
					return
				}
				continue
			}
			if ev.Entry == nil || ev.Entry.Seq <= last {
				continue
			}
			if stream.Emit("entry", httpdto.MockTrafficEntryFromDomain(*ev.Entry)) != nil {
				return
			}
			last = ev.Entry.Seq
		}
	}
}

// ClearEvents atende DELETE /api/collections/{id}/mock/events.
func (h *Handler) ClearEvents(w http.ResponseWriter, r *http.Request) {
	if h.inspection == nil {
		handler.WriteLocalizedError(w, r, http.StatusServiceUnavailable, i18n.New("este processo não tem servidor mock"))
		return
	}
	if err := h.inspection.ClearTraffic(r.Context(), r.PathValue("id"), handler.IsMCPRequest(r)); err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func parseInspectionAfter(r *http.Request) (uint64, error) {
	raw := r.URL.Query().Get("after")
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		return 0, errInvalidInspectionAfter
	}
	return n, nil
}
