// Package benchmark define as regras de configuração, os tipos de resultado e o
// coletor estatístico do mini benchmark / teste de carga rápido.
package benchmark

import (
	"github.com/lasfh/resqui/internal/domain/i18n"
)

const (
	// ModeRequests executa um número exato de requisições medidas.
	ModeRequests = "requests"
	// ModeDuration dispara requisições continuamente durante a janela informada.
	ModeDuration = "duration"

	DefaultRequests        = 100
	DefaultDurationSeconds = 10
	DefaultConcurrency     = 10

	MaxRequests        = 5000
	MaxDurationSeconds = 120
	MaxConcurrency     = 100
	MaxWarmup          = 100

	// MaxSimultaneous limita quantos benchmarks rodam ao mesmo tempo no servidor,
	// evitando exaustão de CPU, memória e descritores de socket.
	MaxSimultaneous = 2

	EventStart    = "start"
	EventProgress = "progress"
	EventDone     = "done"
)

// Config parametriza a carga aplicada a uma requisição.
type Config struct {
	Mode            string `json:"mode"`
	Requests        int    `json:"requests"`
	DurationSeconds int    `json:"durationSeconds"`
	Concurrency     int    `json:"concurrency"`
	Warmup          int    `json:"warmup"`
}

// NormalizeAndValidate preenche valores padrão e recusa parâmetros fora dos
// limites aceitos antes de qualquer chamada à rede.
func (c Config) NormalizeAndValidate() (Config, error) {
	if c.Mode == "" {
		if c.DurationSeconds > 0 && c.Requests == 0 {
			c.Mode = ModeDuration
		} else {
			c.Mode = ModeRequests
		}
	}
	if c.Mode != ModeRequests && c.Mode != ModeDuration {
		return Config{}, i18n.New(`o modo do benchmark é "requests" ou "duration"`)
	}
	if c.Concurrency == 0 {
		c.Concurrency = DefaultConcurrency
	}
	if c.Concurrency < 1 || c.Concurrency > MaxConcurrency {
		return Config{}, i18n.Errorf("concurrency vai de 1 a %d", MaxConcurrency)
	}
	if c.Warmup < 0 || c.Warmup > MaxWarmup {
		return Config{}, i18n.Errorf("warmup vai de 0 a %d", MaxWarmup)
	}

	switch c.Mode {
	case ModeRequests:
		if c.Requests == 0 {
			c.Requests = DefaultRequests
		}
		if c.Requests < 1 || c.Requests > MaxRequests {
			return Config{}, i18n.Errorf("requests vai de 1 a %d", MaxRequests)
		}
		c.DurationSeconds = 0
	case ModeDuration:
		if c.DurationSeconds == 0 {
			c.DurationSeconds = DefaultDurationSeconds
		}
		if c.DurationSeconds < 1 || c.DurationSeconds > MaxDurationSeconds {
			return Config{}, i18n.Errorf("durationSeconds vai de 1 a %d", MaxDurationSeconds)
		}
		c.Requests = 0
	}
	return c, nil
}

// Target resume o método/protocolo e a URL resolvida que receberá a carga.
type Target struct {
	Method string `json:"method"`
	URL    string `json:"url"`
}

// Sample representa uma execução medida durante a fase principal do benchmark.
type Sample struct {
	DurationMS float64
	Status     int
	Bytes      int64
	Error      string
	ElapsedMS  int64
}

// LatencyStats reúne as métricas de tempo de resposta em milissegundos.
type LatencyStats struct {
	MinMS float64 `json:"minMs"`
	AvgMS float64 `json:"avgMs"`
	P50MS float64 `json:"p50Ms"`
	P75MS float64 `json:"p75Ms"`
	P90MS float64 `json:"p90Ms"`
	P95MS float64 `json:"p95Ms"`
	P99MS float64 `json:"p99Ms"`
	MaxMS float64 `json:"maxMs"`
}

// HistogramBucket representa uma faixa de latência e quantas amostras caíram nela.
type HistogramBucket struct {
	FromMS float64 `json:"fromMs"`
	ToMS   float64 `json:"toMs"`
	Count  int     `json:"count"`
}

// TimelinePoint consolida as amostras recebidas em um segundo da medição.
type TimelinePoint struct {
	Second int     `json:"second"`
	Count  int     `json:"count"`
	Errors int     `json:"errors"`
	AvgMS  float64 `json:"avgMs"`
	P95MS  float64 `json:"p95Ms"`
}

// ErrorCount contabiliza quantas vezes uma mensagem de erro ocorreu.
type ErrorCount struct {
	Message string `json:"message"`
	Count   int    `json:"count"`
}

// Snapshot é a fotografia instantânea enviada nos eventos progress e done.
type Snapshot struct {
	Completed        int               `json:"completed"`
	Target           int               `json:"target"`
	WarmupCompleted  int               `json:"warmupCompleted"`
	WarmupTarget     int               `json:"warmupTarget"`
	Succeeded        int               `json:"succeeded"`
	Failed           int               `json:"failed"`
	NetworkErrors    int               `json:"networkErrors"`
	ElapsedMS        int64             `json:"elapsedMs"`
	DurationTargetMS int64             `json:"durationTargetMs"`
	RPS              float64           `json:"rps"`
	TotalBytes       int64             `json:"totalBytes"`
	BytesPerSec      float64           `json:"bytesPerSec"`
	Latency          LatencyStats      `json:"latency"`
	StatusCodes      map[string]int    `json:"statusCodes"`
	TopErrors        []ErrorCount      `json:"topErrors"`
	Histogram        []HistogramBucket `json:"histogram"`
	Timeline         []TimelinePoint   `json:"timeline"`
}

// Event é o envelope SSE emitido durante o ciclo de vida do benchmark.
type Event struct {
	Type     string    `json:"type"`
	Config   *Config   `json:"config,omitempty"`
	Target   *Target   `json:"target,omitempty"`
	Snapshot *Snapshot `json:"snapshot,omitempty"`
	Aborted  bool      `json:"aborted,omitempty"`
	Error    string    `json:"error,omitempty"`
}
