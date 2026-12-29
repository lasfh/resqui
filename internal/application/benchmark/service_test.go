package benchmark

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	svcrun "github.com/lasfh/resqui/internal/application/run"
	dombench "github.com/lasfh/resqui/internal/domain/benchmark"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
)

type fakePreparer struct {
	saved *collection.Request
	err   error
}

func (f *fakePreparer) GetRequest(_ context.Context, _ string) (*collection.Request, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.saved, nil
}

func (f *fakePreparer) Prepare(_ context.Context, req *collection.Request, _ dto.RunPayload) (*svcrun.PreparedRun, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &svcrun.PreparedRun{
		Spec: httpclient.Spec{Method: req.Method, URL: req.URL},
	}, nil
}

type fakeFiles struct{}

func (fakeFiles) Resolve(_ context.Context, _ collection.Body) (map[string]httpclient.File, error) {
	return map[string]httpclient.File{}, nil
}

type fakeExecutor struct {
	previewErr error
	fn         func(ctx context.Context, spec httpclient.Spec) *execution.Response
	calls      atomic.Int64
	active     atomic.Int64
	maxActive  atomic.Int64
}

func (f *fakeExecutor) Preview(_ context.Context, spec httpclient.Spec) (execution.ExecutedRequest, error) {
	if f.previewErr != nil {
		return execution.ExecutedRequest{}, f.previewErr
	}
	return execution.ExecutedRequest{Method: spec.Method, URL: spec.URL}, nil
}

func (f *fakeExecutor) Run(ctx context.Context, spec httpclient.Spec) *execution.Response {
	f.calls.Add(1)
	cur := f.active.Add(1)
	for {
		prev := f.maxActive.Load()
		if cur <= prev || f.maxActive.CompareAndSwap(prev, cur) {
			break
		}
	}
	defer f.active.Add(-1)
	if f.fn != nil {
		return f.fn(ctx, spec)
	}
	return &execution.Response{Status: 200, DurationMS: 5, Size: 64}
}

type fakeCounter struct {
	total atomic.Int64
}

func (c *fakeCounter) Add(delta int64) int64 {
	return c.total.Add(delta)
}

type fakeObserver struct {
	mu     sync.Mutex
	events []dombench.Event
}

func (o *fakeObserver) Observe(e dombench.Event) {
	o.mu.Lock()
	o.events = append(o.events, e)
	o.mu.Unlock()
}

func (o *fakeObserver) snapshot() []dombench.Event {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := make([]dombench.Event, len(o.events))
	copy(out, o.events)
	return out
}

func TestServiceRunRequestsWithWarmup(t *testing.T) {
	t.Parallel()

	exec := &fakeExecutor{
		fn: func(_ context.Context, _ httpclient.Spec) *execution.Response {
			time.Sleep(2 * time.Millisecond)
			return &execution.Response{Status: 200, DurationMS: 2, Size: 128}
		},
	}
	counter := &fakeCounter{}
	svc := NewService(&fakePreparer{}, fakeFiles{}, exec, counter, make(chan struct{}, dombench.MaxSimultaneous)).
		WithProgressInterval(5 * time.Millisecond)

	obs := &fakeObserver{}
	err := svc.Run(t.Context(), dto.BenchmarkPayload{
		Request:     &collection.Request{Name: "ping", Method: "GET", URL: "https://example.com/ping"},
		Mode:        dombench.ModeRequests,
		Requests:    20,
		Concurrency: 4,
		Warmup:      5,
	}, obs)
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}

	if got := exec.calls.Load(); got != 25 {
		t.Fatalf("calls = %d, quer 25 (5 warmup + 20 medidas)", got)
	}
	if got := counter.total.Load(); got != 25 {
		t.Fatalf("contador = %d, quer 25", got)
	}
	if got := exec.maxActive.Load(); got > 4 {
		t.Fatalf("concorrência máxima = %d, acima de 4", got)
	}

	events := obs.snapshot()
	if len(events) < 2 {
		t.Fatalf("esperava ao menos start e done, obteve %d eventos", len(events))
	}
	if events[0].Type != dombench.EventStart {
		t.Fatalf("primeiro evento = %q, quer start", events[0].Type)
	}
	done := events[len(events)-1]
	if done.Type != dombench.EventDone || done.Aborted {
		t.Fatalf("último evento inesperado: %+v", done)
	}
	if done.Snapshot == nil || done.Snapshot.Completed != 20 || done.Snapshot.WarmupCompleted != 5 {
		t.Fatalf("snapshot final inesperado: %+v", done.Snapshot)
	}
}

func TestServiceRunDurationDiscardsCutOffError(t *testing.T) {
	t.Parallel()

	exec := &fakeExecutor{
		fn: func(ctx context.Context, _ httpclient.Spec) *execution.Response {
			select {
			case <-time.After(40 * time.Millisecond):
				return &execution.Response{Status: 200, DurationMS: 40, Size: 32}
			case <-ctx.Done():
				return &execution.Response{Error: ctx.Err().Error()}
			}
		},
	}
	svc := NewService(&fakePreparer{}, fakeFiles{}, exec, &fakeCounter{}, make(chan struct{}, dombench.MaxSimultaneous)).
		WithProgressInterval(50 * time.Millisecond)

	obs := &fakeObserver{}
	err := svc.Run(t.Context(), dto.BenchmarkPayload{
		Request:         &collection.Request{Name: "slow", Method: "GET", URL: "https://example.com/slow"},
		Mode:            dombench.ModeDuration,
		DurationSeconds: 1,
		Concurrency:     2,
	}, obs)
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	events := obs.snapshot()
	done := events[len(events)-1]
	if done.Type != dombench.EventDone || done.Aborted {
		t.Fatalf("esperava done sem abort, obteve %+v", done)
	}
	if done.Snapshot.NetworkErrors != 0 {
		t.Fatalf("erros de corte da janela não deveriam entrar: %+v", done.Snapshot)
	}
	if done.Snapshot.Completed == 0 {
		t.Fatalf("esperava amostras concluídas na janela")
	}
}

func TestServiceRunCancelAborts(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	exec := &fakeExecutor{
		fn: func(rctx context.Context, _ httpclient.Spec) *execution.Response {
			cancel()
			<-rctx.Done()
			return &execution.Response{Error: "canceled"}
		},
	}
	svc := NewService(&fakePreparer{}, fakeFiles{}, exec, &fakeCounter{}, make(chan struct{}, dombench.MaxSimultaneous))

	obs := &fakeObserver{}
	err := svc.Run(ctx, dto.BenchmarkPayload{
		Request:     &collection.Request{Name: "cancel", Method: "GET", URL: "https://example.com/cancel"},
		Mode:        dombench.ModeRequests,
		Requests:    50,
		Concurrency: 2,
	}, obs)
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	events := obs.snapshot()
	done := events[len(events)-1]
	if done.Type != dombench.EventDone || !done.Aborted {
		t.Fatalf("esperava done com aborted=true, obteve %+v", done)
	}
}

func TestServiceRunRejections(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		payload  dto.BenchmarkPayload
		fullSlot bool
		wantKind apperr.Kind
	}{
		{
			name:     "sem requisição",
			payload:  dto.BenchmarkPayload{Mode: dombench.ModeRequests, Requests: 10, Concurrency: 1},
			wantKind: apperr.InvalidInput,
		},
		{
			name: "recusa ws://",
			payload: dto.BenchmarkPayload{
				Request: &collection.Request{Method: "GET", URL: "ws://localhost:8080/ws"},
			},
			wantKind: apperr.InvalidInput,
		},
		{
			name: "recusa wss://",
			payload: dto.BenchmarkPayload{
				Request: &collection.Request{Method: "GET", URL: "wss://example.com/ws"},
			},
			wantKind: apperr.InvalidInput,
		},
		{
			name: "vagas cheias",
			payload: dto.BenchmarkPayload{
				Request: &collection.Request{Method: "GET", URL: "https://example.com"},
			},
			fullSlot: true,
			wantKind: apperr.TooManyRequests,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			slots := make(chan struct{}, dombench.MaxSimultaneous)
			if tc.fullSlot {
				for range dombench.MaxSimultaneous {
					slots <- struct{}{}
				}
			}
			svc := NewService(&fakePreparer{}, fakeFiles{}, &fakeExecutor{}, &fakeCounter{}, slots)
			obs := &fakeObserver{}
			err := svc.Run(t.Context(), tc.payload, obs)
			var appErr *apperr.Error
			if !errors.As(err, &appErr) || appErr.Kind != tc.wantKind {
				t.Fatalf("erro = %v, quer kind %v", err, tc.wantKind)
			}
			if len(obs.snapshot()) != 0 {
				t.Fatalf("nenhum evento deveria ser emitido em recusa")
			}
		})
	}
}
