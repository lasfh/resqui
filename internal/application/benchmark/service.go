// Package benchmark executa o mini benchmark / teste de carga rápido de uma
// requisição HTTP, GraphQL ou gRPC unária, transmitindo o progresso ao vivo.
package benchmark

import (
	"context"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	svcrun "github.com/lasfh/resqui/internal/application/run"
	dombench "github.com/lasfh/resqui/internal/domain/benchmark"
	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/execution"
	domgrpc "github.com/lasfh/resqui/internal/domain/grpc"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

const defaultProgressInterval = 250 * time.Millisecond

// Observer recebe os eventos emitidos durante o ciclo de vida do benchmark.
type Observer interface {
	Observe(e dombench.Event)
}

type preparer interface {
	GetRequest(ctx context.Context, id string) (*collection.Request, error)
	Prepare(ctx context.Context, req *collection.Request, payload dto.RunPayload) (*svcrun.PreparedRun, error)
}

type fileResolver interface {
	Resolve(ctx context.Context, body collection.Body) (map[string]httpclient.File, error)
}

type runner interface {
	Run(ctx context.Context, spec httpclient.Spec) *execution.Response
	Preview(ctx context.Context, spec httpclient.Spec) (execution.ExecutedRequest, error)
}

type counter interface {
	Add(delta int64) int64
}

// Service coordena validação, aquecimento, disparo concorrente e consolidação
// estatística do benchmark sem poluir histórico, cookies ou variáveis salvas.
type Service struct {
	prep             preparer
	files            fileResolver
	exec             runner
	runs             counter
	slots            chan struct{}
	progressInterval time.Duration
}

// NewService devolve o serviço pronto sobre os colaboradores de execução do
// servidor. O semáforo slots deve ter capacidade dombench.MaxSimultaneous.
func NewService(prep preparer, files fileResolver, exec runner, runs counter, slots chan struct{}) *Service {
	return &Service{
		prep:             prep,
		files:            files,
		exec:             exec,
		runs:             runs,
		slots:            slots,
		progressInterval: defaultProgressInterval,
	}
}

// WithProgressInterval ajusta o intervalo de emissão de eventos progress.
// Valores menores ou iguais a zero mantêm o padrão de 250 ms.
func (s *Service) WithProgressInterval(d time.Duration) *Service {
	if d > 0 {
		s.progressInterval = d
	}
	return s
}

// Run valida a configuração, prepara a requisição uma única vez e executa o
// benchmark entregando os eventos ao observador. Qualquer erro devolvido aqui
// ocorre antes de EventStart ser emitido.
func (s *Service) Run(ctx context.Context, payload dto.BenchmarkPayload, obs Observer) error {
	cfg, err := (dombench.Config{
		Mode:            payload.Mode,
		Requests:        payload.Requests,
		DurationSeconds: payload.DurationSeconds,
		Concurrency:     payload.Concurrency,
		Warmup:          payload.Warmup,
	}).NormalizeAndValidate()
	if err != nil {
		return apperr.Fail(apperr.InvalidInput, err)
	}

	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		return apperr.Fail(apperr.TooManyRequests,
			i18n.Errorf("já há %d benchmarks em andamento; espere um terminar", dombench.MaxSimultaneous))
	}

	target, err := s.resolveRequest(ctx, payload)
	if err != nil {
		return err
	}

	prepared, err := s.prep.Prepare(ctx, target, dto.RunPayload{
		CollectionID:  target.CollectionID,
		EnvironmentID: payload.EnvironmentID,
		Options:       payload.Options,
		SkipScripts:   true,
	})
	if err != nil {
		return err
	}

	files, err := s.files.Resolve(ctx, target.Body)
	if err != nil {
		return apperr.FromRepository(err, i18n.New("carregar os arquivos do corpo"))
	}
	spec := prepared.Spec
	spec.Files = files
	spec.Stream = nil

	sent, err := s.exec.Preview(ctx, spec)
	if err != nil {
		return apperr.Fail(apperr.InvalidInput, err)
	}
	targetSummary, err := validateTarget(target, sent)
	if err != nil {
		return err
	}

	collector := dombench.NewCollector()
	obs.Observe(dombench.Event{
		Type:   dombench.EventStart,
		Config: &cfg,
		Target: &targetSummary,
	})

	measureStart := time.Now()
	if cfg.Warmup > 0 && ctx.Err() == nil {
		s.runWarmup(ctx, spec, cfg, collector, obs, measureStart)
	}

	measureStart = time.Now()
	if ctx.Err() == nil {
		s.runMeasured(ctx, spec, cfg, collector, obs, measureStart)
	}

	finalSnap := collector.Snapshot(time.Since(measureStart), cfg)
	obs.Observe(dombench.Event{
		Type:     dombench.EventDone,
		Config:   &cfg,
		Target:   &targetSummary,
		Snapshot: &finalSnap,
		Aborted:  ctx.Err() != nil,
	})
	return nil
}

func (s *Service) resolveRequest(ctx context.Context, payload dto.BenchmarkPayload) (*collection.Request, error) {
	if payload.RequestID != "" {
		saved, err := s.prep.GetRequest(ctx, payload.RequestID)
		if err != nil {
			return nil, err
		}
		if payload.Request == nil {
			return saved, nil
		}
		draft := *payload.Request
		// Mantém a identidade, hierarquia e contrato OpenAPI do registro salvo.
		draft.ID, draft.CollectionID, draft.FolderID = saved.ID, saved.CollectionID, saved.FolderID
		draft.Contract = saved.Contract
		if draft.SourceKey == "" {
			draft.SourceKey = saved.SourceKey
		}
		return &draft, nil
	}
	if payload.Request == nil {
		return nil, apperr.Fail(apperr.InvalidInput, i18n.New("informe a requisição para o benchmark"))
	}
	draft := *payload.Request
	if draft.CollectionID == "" {
		draft.CollectionID = payload.CollectionID
	}
	return &draft, nil
}

func validateTarget(target *collection.Request, sent execution.ExecutedRequest) (dombench.Target, error) {
	rawURL := strings.TrimSpace(sent.URL)
	if rawURL == "" {
		return dombench.Target{}, apperr.Fail(apperr.InvalidInput, i18n.New("informe uma URL válida para o benchmark"))
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return dombench.Target{}, apperr.Fail(apperr.InvalidInput, i18n.New("informe uma URL válida para o benchmark"))
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme == "ws" || scheme == "wss" {
		return dombench.Target{}, apperr.Fail(apperr.InvalidInput, i18n.New("benchmark não suporta WebSocket"))
	}
	method := sent.Method
	if target.Body.Mode == collection.BodyGRPC || domgrpc.IsGRPCURL(rawURL) {
		method = "gRPC"
	} else if method == "" {
		method = target.Method
	}
	return dombench.Target{Method: method, URL: rawURL}, nil
}

func (s *Service) runWarmup(
	ctx context.Context,
	spec httpclient.Spec,
	cfg dombench.Config,
	collector *dombench.Collector,
	obs Observer,
	started time.Time,
) {
	workers := min(cfg.Concurrency, cfg.Warmup)
	var remaining atomic.Int64
	remaining.Store(int64(cfg.Warmup))

	stopTicker := s.startProgressTicker(obs, collector, cfg, started, true)
	defer stopTicker()

	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for {
				if ctx.Err() != nil {
					return
				}
				if remaining.Add(-1) < 0 {
					return
				}
				resp := s.exec.Run(ctx, spec)
				if ctx.Err() != nil && resp != nil && resp.Error != "" {
					return
				}
				if s.runs != nil {
					s.runs.Add(1)
				}
				collector.RecordWarmup()
			}
		}()
	}
	wg.Wait()
}

func (s *Service) runMeasured(
	ctx context.Context,
	spec httpclient.Spec,
	cfg dombench.Config,
	collector *dombench.Collector,
	obs Observer,
	started time.Time,
) {
	runCtx := ctx
	cancelRun := func() {}
	workers := cfg.Concurrency
	var remaining atomic.Int64

	if cfg.Mode == dombench.ModeDuration {
		runCtx, cancelRun = context.WithTimeout(ctx, time.Duration(cfg.DurationSeconds)*time.Second)
	} else {
		workers = min(cfg.Concurrency, cfg.Requests)
		remaining.Store(int64(cfg.Requests))
	}
	defer cancelRun()

	stopTicker := s.startProgressTicker(obs, collector, cfg, started, false)
	defer stopTicker()

	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for {
				if runCtx.Err() != nil {
					return
				}
				if cfg.Mode == dombench.ModeRequests && remaining.Add(-1) < 0 {
					return
				}
				reqStart := time.Now()
				resp := s.exec.Run(runCtx, spec)
				durMS := float64(time.Since(reqStart).Microseconds()) / 1000.0
				// Descarta chamadas cortadas pelo fim da janela de duração ou pelo
				// cancelamento manual, evitando falsos erros no encerramento.
				if runCtx.Err() != nil && resp != nil && resp.Error != "" {
					return
				}
				if s.runs != nil {
					s.runs.Add(1)
				}
				sample := sampleFromResponse(resp, durMS, reqStart.Sub(started).Milliseconds())
				collector.Record(sample)
			}
		}()
	}
	wg.Wait()
}

func (s *Service) startProgressTicker(
	obs Observer,
	collector *dombench.Collector,
	cfg dombench.Config,
	started time.Time,
	warmup bool,
) func() {
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(s.progressInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				elapsed := time.Since(started)
				if warmup {
					elapsed = 0
				}
				snap := collector.Snapshot(elapsed, cfg)
				obs.Observe(dombench.Event{
					Type:     dombench.EventProgress,
					Snapshot: &snap,
				})
			}
		}
	}()
	return func() {
		close(stop)
		wg.Wait()
	}
}

func sampleFromResponse(resp *execution.Response, fallbackDurMS float64, elapsedMS int64) dombench.Sample {
	if resp == nil {
		return dombench.Sample{
			DurationMS: fallbackDurMS,
			Error:      "resposta vazia",
			ElapsedMS:  elapsedMS,
		}
	}
	dur := resp.DurationMS
	if dur <= 0 {
		dur = fallbackDurMS
	}
	bytes := resp.Size
	if bytes <= 0 && len(resp.Body) > 0 {
		bytes = int64(len(resp.Body))
	}
	return dombench.Sample{
		DurationMS: dur,
		Status:     resp.Status,
		Bytes:      bytes,
		Error:      resp.Error,
		ElapsedMS:  elapsedMS,
	}
}
