package benchmark

import (
	"cmp"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"sync"
	"time"
)

const (
	// Limites internos para manter o consumo de memória estável em cargas longas.
	maxLatencySamples        = 100_000
	maxTimelineSamplesPerSec = 2000
	maxDistinctErrors        = 64
	topErrorsLimit           = 5
	histogramBuckets         = 10
)

type timelineBucket struct {
	count   int
	errors  int
	sumMS   float64
	samples []float64
	rng     *rand.Rand
}

// Collector agrega amostras de latência, status e erros com segurança entre
// goroutines e teto fixo de memória via reservoir sampling (Algorithm R).
type Collector struct {
	mu              sync.Mutex
	warmupCompleted int
	count           int
	succeeded       int
	failed          int
	networkErrors   int
	totalBytes      int64
	minMS           float64
	maxMS           float64
	sumMS           float64
	samples         []float64
	statusCodes     map[string]int
	errors          map[string]int
	timeline        map[int]*timelineBucket
	rng             *rand.Rand
}

// NewCollector cria um coletor pronto para uso com semente local ao objeto.
func NewCollector() *Collector {
	return &Collector{
		statusCodes: map[string]int{},
		errors:      map[string]int{},
		timeline:    map[int]*timelineBucket{},
		rng:         rand.New(rand.NewPCG(uint64(time.Now().UnixNano()), 0x9e3779b97f4a7c15)),
	}
}

// RecordWarmup contabiliza uma chamada da fase de aquecimento, fora das métricas.
func (c *Collector) RecordWarmup() {
	c.mu.Lock()
	c.warmupCompleted++
	c.mu.Unlock()
}

// Record registra uma amostra medida durante a fase principal do benchmark.
func (c *Collector) Record(s Sample) {
	dur := max(0, s.DurationMS)
	c.mu.Lock()
	defer c.mu.Unlock()

	c.count++
	c.totalBytes += max(0, s.Bytes)
	c.sumMS += dur
	if c.count == 1 || dur < c.minMS {
		c.minMS = dur
	}
	if c.count == 1 || dur > c.maxMS {
		c.maxMS = dur
	}

	if len(c.samples) < maxLatencySamples {
		c.samples = append(c.samples, dur)
	} else {
		// Algorithm R mantém amostra uniforme de todo o histórico sem alocar mais.
		if j := c.rng.IntN(c.count); j < maxLatencySamples {
			c.samples[j] = dur
		}
	}

	isSuccess := s.Error == "" && s.Status >= 200 && s.Status < 400
	if isSuccess {
		c.succeeded++
	} else {
		c.failed++
	}
	if s.Error != "" {
		c.networkErrors++
		if _, exists := c.errors[s.Error]; exists || len(c.errors) < maxDistinctErrors {
			c.errors[s.Error]++
		}
	}
	if s.Status > 0 {
		c.statusCodes[strconv.Itoa(s.Status)]++
	}

	sec := int(max(0, s.ElapsedMS)/1000) + 1
	tb, ok := c.timeline[sec]
	if !ok {
		tb = &timelineBucket{rng: c.rng}
		c.timeline[sec] = tb
	}
	tb.count++
	tb.sumMS += dur
	if !isSuccess {
		tb.errors++
	}
	if len(tb.samples) < maxTimelineSamplesPerSec {
		tb.samples = append(tb.samples, dur)
	} else if j := tb.rng.IntN(tb.count); j < maxTimelineSamplesPerSec {
		tb.samples[j] = dur
	}
}

// Snapshot gera uma cópia consistente das métricas acumuladas até o momento.
func (c *Collector) Snapshot(elapsed time.Duration, cfg Config) Snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()

	elapsedMS := max(int64(0), elapsed.Milliseconds())
	elapsedSec := elapsed.Seconds()

	statusCopy := make(map[string]int, len(c.statusCodes))
	for k, v := range c.statusCodes {
		statusCopy[k] = v
	}

	snap := Snapshot{
		Completed:        c.count,
		Target:           cfg.Requests,
		WarmupCompleted:  c.warmupCompleted,
		WarmupTarget:     cfg.Warmup,
		Succeeded:        c.succeeded,
		Failed:           c.failed,
		NetworkErrors:    c.networkErrors,
		ElapsedMS:        elapsedMS,
		DurationTargetMS: int64(cfg.DurationSeconds) * 1000,
		TotalBytes:       c.totalBytes,
		StatusCodes:      statusCopy,
		TopErrors:        buildTopErrors(c.errors),
		Histogram:        []HistogramBucket{},
		Timeline:         buildTimeline(c.timeline),
	}

	if elapsedSec > 0 && c.count > 0 {
		snap.RPS = round2(float64(c.count) / elapsedSec)
		snap.BytesPerSec = round2(float64(c.totalBytes) / elapsedSec)
	}
	if c.count == 0 {
		return snap
	}

	sorted := slices.Clone(c.samples)
	slices.Sort(sorted)

	snap.Latency = LatencyStats{
		MinMS: round2(c.minMS),
		AvgMS: round2(c.sumMS / float64(c.count)),
		P50MS: round2(percentile(sorted, 0.50)),
		P75MS: round2(percentile(sorted, 0.75)),
		P90MS: round2(percentile(sorted, 0.90)),
		P95MS: round2(percentile(sorted, 0.95)),
		P99MS: round2(percentile(sorted, 0.99)),
		MaxMS: round2(c.maxMS),
	}
	snap.Histogram = buildHistogram(sorted, c.minMS, c.maxMS)
	return snap
}

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	if len(sorted) == 1 {
		return sorted[0]
	}
	pos := p * float64(len(sorted)-1)
	low := int(math.Floor(pos))
	high := int(math.Ceil(pos))
	if low == high {
		return sorted[low]
	}
	frac := pos - float64(low)
	return sorted[low] + (sorted[high]-sorted[low])*frac
}

func buildHistogram(sorted []float64, minMS, maxMS float64) []HistogramBucket {
	if len(sorted) == 0 {
		return []HistogramBucket{}
	}
	if maxMS <= minMS {
		return []HistogramBucket{{
			FromMS: round2(minMS),
			ToMS:   round2(maxMS),
			Count:  len(sorted),
		}}
	}
	span := maxMS - minMS
	width := span / float64(histogramBuckets)
	buckets := make([]HistogramBucket, histogramBuckets)
	for i := range histogramBuckets {
		from := minMS + float64(i)*width
		to := minMS + float64(i+1)*width
		if i == histogramBuckets-1 {
			to = maxMS
		}
		buckets[i] = HistogramBucket{
			FromMS: round2(from),
			ToMS:   round2(to),
		}
	}
	for _, v := range sorted {
		idx := int((v - minMS) / width)
		if idx < 0 {
			idx = 0
		} else if idx >= histogramBuckets {
			idx = histogramBuckets - 1
		}
		buckets[idx].Count++
	}
	return buckets
}

func buildTimeline(raw map[int]*timelineBucket) []TimelinePoint {
	if len(raw) == 0 {
		return []TimelinePoint{}
	}
	seconds := make([]int, 0, len(raw))
	for sec := range raw {
		seconds = append(seconds, sec)
	}
	slices.Sort(seconds)
	points := make([]TimelinePoint, 0, len(seconds))
	for _, sec := range seconds {
		tb := raw[sec]
		sorted := slices.Clone(tb.samples)
		slices.Sort(sorted)
		points = append(points, TimelinePoint{
			Second: sec,
			Count:  tb.count,
			Errors: tb.errors,
			AvgMS:  round2(tb.sumMS / float64(tb.count)),
			P95MS:  round2(percentile(sorted, 0.95)),
		})
	}
	return points
}

func buildTopErrors(errs map[string]int) []ErrorCount {
	if len(errs) == 0 {
		return []ErrorCount{}
	}
	list := make([]ErrorCount, 0, len(errs))
	for msg, count := range errs {
		list = append(list, ErrorCount{Message: msg, Count: count})
	}
	slices.SortFunc(list, func(a, b ErrorCount) int {
		if c := cmp.Compare(b.Count, a.Count); c != 0 {
			return c
		}
		return cmp.Compare(a.Message, b.Message)
	})
	if len(list) > topErrorsLimit {
		list = list[:topErrorsLimit]
	}
	return list
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
