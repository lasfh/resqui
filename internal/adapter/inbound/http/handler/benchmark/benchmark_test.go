package benchmark

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	"github.com/lasfh/resqui/internal/application/apperr"
	svcbenchmark "github.com/lasfh/resqui/internal/application/benchmark"
	"github.com/lasfh/resqui/internal/application/dto"
	dombench "github.com/lasfh/resqui/internal/domain/benchmark"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

type fakeBenchmarkService struct {
	err    error
	events []dombench.Event
}

func (f *fakeBenchmarkService) Run(_ context.Context, _ dto.BenchmarkPayload, obs svcbenchmark.Observer) error {
	if f.err != nil {
		return f.err
	}
	for _, ev := range f.events {
		obs.Observe(ev)
	}
	return nil
}

func TestHandlerRun(t *testing.T) {
	t.Parallel()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	t.Run("corpo inválido retorna 400", func(t *testing.T) {
		t.Parallel()
		h := NewHandler(&fakeBenchmarkService{}, logger, handler.NewLifecycle())
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/benchmark", strings.NewReader("{invalid"))
		h.Run(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, quer 400", rec.Code)
		}
	})

	t.Run("erro antes do fluxo retorna JSON 429", func(t *testing.T) {
		t.Parallel()
		svc := &fakeBenchmarkService{
			err: apperr.Fail(apperr.TooManyRequests, i18n.New("limite atingido")),
		}
		h := NewHandler(svc, logger, handler.NewLifecycle())
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/benchmark", bytes.NewBufferString(`{}`))
		h.Run(rec, req)
		if rec.Code != http.StatusTooManyRequests {
			t.Fatalf("status = %d, quer 429", rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
			t.Fatalf("Content-Type = %q, quer JSON", ct)
		}
	})

	t.Run("sucesso transmite start progress done em SSE", func(t *testing.T) {
		t.Parallel()
		cfg := dombench.Config{Mode: dombench.ModeRequests, Requests: 5, Concurrency: 2}
		target := dombench.Target{Method: "GET", URL: "https://example.com"}
		snap := dombench.Snapshot{Completed: 5, Target: 5, Succeeded: 5}
		svc := &fakeBenchmarkService{
			events: []dombench.Event{
				{Type: dombench.EventStart, Config: &cfg, Target: &target},
				{Type: dombench.EventProgress, Snapshot: &snap},
				{Type: dombench.EventDone, Config: &cfg, Target: &target, Snapshot: &snap},
			},
		}
		h := NewHandler(svc, logger, handler.NewLifecycle())
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/benchmark", bytes.NewBufferString(`{"requests":5,"concurrency":2}`))
		h.Run(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, quer 200", rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
			t.Fatalf("Content-Type = %q, quer text/event-stream", ct)
		}
		body := rec.Body.String()
		for _, want := range []string{"event: start", "event: progress", "event: done"} {
			if !strings.Contains(body, want) {
				t.Fatalf("esperava %q no fluxo SSE: %s", want, body)
			}
		}
	})
}
