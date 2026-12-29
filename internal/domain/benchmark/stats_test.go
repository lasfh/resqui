package benchmark

import (
	"fmt"
	"testing"
	"time"
)

func TestConfigNormalizeAndValidate(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		in      Config
		want    Config
		wantErr bool
	}{
		{
			name: "padrões quando vazio",
			in:   Config{},
			want: Config{
				Mode:        ModeRequests,
				Requests:    DefaultRequests,
				Concurrency: DefaultConcurrency,
			},
		},
		{
			name: "infere modo duration quando durationSeconds informado",
			in:   Config{DurationSeconds: 15, Concurrency: 5},
			want: Config{
				Mode:            ModeDuration,
				DurationSeconds: 15,
				Concurrency:     5,
			},
		},
		{
			name: "limites máximos válidos em requests",
			in:   Config{Mode: ModeRequests, Requests: MaxRequests, Concurrency: MaxConcurrency, Warmup: MaxWarmup},
			want: Config{Mode: ModeRequests, Requests: MaxRequests, Concurrency: MaxConcurrency, Warmup: MaxWarmup},
		},
		{
			name: "limites máximos válidos em duration zera requests",
			in:   Config{Mode: ModeDuration, Requests: 99, DurationSeconds: MaxDurationSeconds, Concurrency: 1},
			want: Config{Mode: ModeDuration, DurationSeconds: MaxDurationSeconds, Concurrency: 1},
		},
		{
			name:    "modo inválido",
			in:      Config{Mode: "burst"},
			wantErr: true,
		},
		{
			name:    "concurrency negativa",
			in:      Config{Mode: ModeRequests, Concurrency: -1},
			wantErr: true,
		},
		{
			name:    "concurrency acima do limite",
			in:      Config{Mode: ModeRequests, Concurrency: MaxConcurrency + 1},
			wantErr: true,
		},
		{
			name:    "warmup negativo",
			in:      Config{Mode: ModeRequests, Warmup: -1},
			wantErr: true,
		},
		{
			name:    "warmup acima do limite",
			in:      Config{Mode: ModeRequests, Warmup: MaxWarmup + 1},
			wantErr: true,
		},
		{
			name:    "requests acima do limite",
			in:      Config{Mode: ModeRequests, Requests: MaxRequests + 1},
			wantErr: true,
		},
		{
			name:    "durationSeconds acima do limite",
			in:      Config{Mode: ModeDuration, DurationSeconds: MaxDurationSeconds + 1},
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := tc.in.NormalizeAndValidate()
			if tc.wantErr {
				if err == nil {
					t.Fatalf("esperava erro, obteve config válida: %+v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("erro inesperado: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestCollectorEmptyAndSingle(t *testing.T) {
	t.Parallel()

	c := NewCollector()
	cfg := Config{Mode: ModeRequests, Requests: 10, Warmup: 2, Concurrency: 1}
	c.RecordWarmup()

	empty := c.Snapshot(2*time.Second, cfg)
	if empty.Completed != 0 || empty.WarmupCompleted != 1 || empty.WarmupTarget != 2 {
		t.Fatalf("snapshot vazio inesperado: %+v", empty)
	}
	if empty.RPS != 0 || len(empty.Histogram) != 0 || len(empty.Timeline) != 0 {
		t.Fatalf("taxas/coleções vazias inesperadas: %+v", empty)
	}

	c.Record(Sample{DurationMS: 42.5, Status: 200, Bytes: 512, ElapsedMS: 100})
	single := c.Snapshot(time.Second, cfg)
	if single.Latency.MinMS != 42.5 || single.Latency.MaxMS != 42.5 || single.Latency.P95MS != 42.5 {
		t.Fatalf("latência com 1 amostra inesperada: %+v", single.Latency)
	}
	if len(single.Histogram) != 1 || single.Histogram[0].Count != 1 {
		t.Fatalf("histograma com 1 amostra inesperado: %+v", single.Histogram)
	}
}

func TestCollectorStatsHistogramTimelineAndTopErrors(t *testing.T) {
	t.Parallel()

	c := NewCollector()
	cfg := Config{Mode: ModeRequests, Requests: 10, Concurrency: 2}

	for i := 1; i <= 10; i++ {
		s := Sample{
			DurationMS: float64(i * 10),
			Status:     200,
			Bytes:      100,
			ElapsedMS:  int64((i-1)/5) * 1000,
		}
		if i == 8 {
			s.Status = 302
		}
		if i == 9 {
			s.Status = 500
		}
		if i == 10 {
			s.Status = 0
			s.Error = "timeout"
		}
		c.Record(s)
	}
	for i := range 7 {
		c.Record(Sample{DurationMS: 100, Status: 0, Error: fmt.Sprintf("erro-%d", i), ElapsedMS: 1500})
	}
	for range 3 {
		c.Record(Sample{DurationMS: 100, Status: 0, Error: "timeout", ElapsedMS: 1500})
	}

	snap := c.Snapshot(2*time.Second, cfg)
	if snap.Completed != 20 {
		t.Fatalf("completed = %d, quer 20", snap.Completed)
	}
	if snap.Succeeded != 8 {
		t.Fatalf("succeeded = %d, quer 8 (2xx e 3xx)", snap.Succeeded)
	}
	if snap.Failed != 12 {
		t.Fatalf("failed = %d, quer 12", snap.Failed)
	}
	if snap.NetworkErrors != 11 {
		t.Fatalf("networkErrors = %d, quer 11", snap.NetworkErrors)
	}
	if snap.StatusCodes["200"] != 7 || snap.StatusCodes["302"] != 1 || snap.StatusCodes["500"] != 1 {
		t.Fatalf("statusCodes inesperados: %+v", snap.StatusCodes)
	}
	if snap.RPS != 10 {
		t.Fatalf("RPS = %v, quer 10", snap.RPS)
	}
	if snap.Latency.MinMS != 10 || snap.Latency.MaxMS != 100 {
		t.Fatalf("min/max inesperados: %+v", snap.Latency)
	}
	if len(snap.Histogram) != histogramBuckets {
		t.Fatalf("histograma tem %d faixas, quer %d", len(snap.Histogram), histogramBuckets)
	}
	sumHist := 0
	for _, b := range snap.Histogram {
		sumHist += b.Count
	}
	if sumHist != 20 {
		t.Fatalf("soma do histograma = %d, quer 20", sumHist)
	}
	if len(snap.Timeline) != 2 {
		t.Fatalf("timeline tem %d pontos, quer 2", len(snap.Timeline))
	}
	if snap.Timeline[0].Second != 1 || snap.Timeline[0].Count != 5 || snap.Timeline[1].Second != 2 || snap.Timeline[1].Count != 15 {
		t.Fatalf("timeline inesperada: %+v", snap.Timeline)
	}
	if len(snap.TopErrors) != topErrorsLimit {
		t.Fatalf("topErrors tem %d itens, quer %d", len(snap.TopErrors), topErrorsLimit)
	}
	if snap.TopErrors[0].Message != "timeout" || snap.TopErrors[0].Count != 4 {
		t.Fatalf("topErrors[0] = %+v, quer timeout com 4", snap.TopErrors[0])
	}
}

func TestCollectorReservoirSamplingBoundsMemory(t *testing.T) {
	t.Parallel()

	c := NewCollector()
	total := maxLatencySamples + 500
	for i := range total {
		c.Record(Sample{
			DurationMS: float64(i + 1),
			Status:     200,
			ElapsedMS:  int64(i % 1000),
		})
	}

	snap := c.Snapshot(time.Second, Config{Mode: ModeRequests, Requests: total, Concurrency: 1})
	if snap.Completed != total {
		t.Fatalf("completed = %d, quer %d", snap.Completed, total)
	}
	if len(c.samples) != maxLatencySamples {
		t.Fatalf("samples = %d, quer teto %d", len(c.samples), maxLatencySamples)
	}
	if snap.Latency.MinMS != 1 || snap.Latency.MaxMS != float64(total) {
		t.Fatalf("min/max exatos perdidos: min=%v max=%v", snap.Latency.MinMS, snap.Latency.MaxMS)
	}
}
