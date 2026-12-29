package service

import (
	"context"
	"net/http"
	"strconv"
	"time"

	httpdto "github.com/lasfh/resqui/internal/adapter/inbound/http/dto"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/service"
)

// defaultConsoleHeartbeat mantém a conexão SSE viva através de proxies.
const defaultConsoleHeartbeat = 15 * time.Second

// ConsoleService é o contrato do serviço para o console SSE em contêiner.
type ConsoleService interface {
	CheckClientAndManager(ctx context.Context, fromMCP bool) error
	// Subscribe assina o estado e o console do serviço (service.ServiceStatus e
	// service.ServiceLogLine). Em caso de erro nada foi assinado.
	Subscribe(ctx context.Context, id string, after uint64, locale i18n.Locale, fromMCP bool) (status service.ServiceStatus, backlog []service.ServiceLogLine, dropped uint64, reset bool, events <-chan service.ServiceEvent, cancel func(), err error)
}

var errInvalidAfter = i18n.New("after inválido: use o seq da última linha recebida")

// Events atende GET /api/services/{id}/events (SSE): envia state, opcional
// reset (se after veio de sessão anterior, pois seq reinicia em memória),
// dropped, backlog filtrado e stream ao vivo com batimento periódico.
// Encerra no shutdown do servidor via h.lifecycle para não travar http.Server.Shutdown.
func (h *Handler) Events(w http.ResponseWriter, r *http.Request) {
	// Recusa MCP/sem gerente antes de validar ?after=.
	fromMCP := handler.IsMCPRequest(r)
	if err := h.console.CheckClientAndManager(r.Context(), fromMCP); err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	after, err := parseAfter(r)
	if err != nil {
		handler.WriteLocalizedError(w, r, http.StatusBadRequest, err)
		return
	}
	ctx, stop := h.lifecycle.Done(r)
	defer stop()
	status, backlog, dropped, reset, events, cancel, err := h.console.Subscribe(r.Context(), r.PathValue("id"), after, i18n.FromContext(r.Context()), fromMCP)
	if err != nil {
		handler.Fail(w, r, h.log, err)
		return
	}
	defer cancel()

	stream := handler.NewSSEStream(w)
	stream.Open()
	if stream.Emit("state", httpdto.ServiceStatusFromDomain(status)) != nil {
		return
	}
	last := after
	if reset {
		if stream.Emit("reset", struct{}{}) != nil {
			return
		}
		// after era da sessão anterior; o backlog recomeça do zero.
		last = 0
	}
	if dropped > 0 {
		if stream.Emit("dropped", dto.DroppedLines{N: dropped}) != nil {
			return
		}
		// Sem backlog, avança last para não recontar as linhas descartadas como salto.
		if len(backlog) == 0 {
			last += dropped
		}
	}
	for _, line := range backlog {
		if line.Seq <= last {
			continue
		}
		if stream.Emit("log", httpdto.ServiceLogLineFromDomain(line)) != nil {
			return
		}
		last = line.Seq
	}

	ticker := time.NewTicker(h.heartbeat)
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
			if !emitEvent(stream, ev, &last) {
				return
			}
		}
	}
}

// emitEvent ignora linhas já enviadas no backlog e emite dropped quando há salto de seq.
func emitEvent(stream *handler.SSEStream, e service.ServiceEvent, last *uint64) bool {
	if e.Status != nil {
		return stream.Emit("state", httpdto.ServiceStatusFromDomain(*e.Status)) == nil
	}
	if e.Log != nil {
		return emitLine(stream, *e.Log, last)
	}
	return true
}

// emitLine emite a linha com dropped prévio se houver salto no seq (Seq começa em 1).
func emitLine(stream *handler.SSEStream, line service.ServiceLogLine, last *uint64) bool {
	if line.Seq <= *last {
		return true
	}
	if line.Seq > *last+1 {
		if stream.Emit("dropped", dto.DroppedLines{N: line.Seq - *last - 1}) != nil {
			return false
		}
	}
	*last = line.Seq
	return stream.Emit("log", httpdto.ServiceLogLineFromDomain(line)) == nil
}

func parseAfter(r *http.Request) (uint64, error) {
	raw := r.URL.Query().Get("after")
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		return 0, errInvalidAfter
	}
	return n, nil
}
