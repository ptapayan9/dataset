package model

import "time"

// LiveMetrics is what the running service is doing: throughput, I/O, per-line
// stage latency, per-endpoint latency, database pool and Go runtime.
type LiveMetrics struct {
	UptimeSeconds float64        `json:"uptime_seconds"`
	Throughput    Throughput     `json:"throughput"`
	Totals        IOTotals       `json:"totals"`
	Stages        []StageLatency `json:"stages"`
	Routes        []RouteLatency `json:"routes"`
	DB            PoolStats      `json:"db"`
	Runtime       RuntimeStats   `json:"runtime"`
}

// Throughput is per-second rates over the last minute.
type Throughput struct {
	LinesPerSecond    float64 `json:"lines_per_second"`
	RequestsPerSecond float64 `json:"requests_per_second"`
	BytesInPerSecond  float64 `json:"bytes_in_per_second"`
	BytesOutPerSecond float64 `json:"bytes_out_per_second"`
}

// IOTotals are counts since the service started.
type IOTotals struct {
	Requests int64 `json:"requests"`
	Lines    int64 `json:"lines"`
	BytesIn  int64 `json:"bytes_in"`
	BytesOut int64 `json:"bytes_out"`
}

// StageLatency is per-line time in one ingest stage (parse or store), in microseconds.
type StageLatency struct {
	Stage string  `json:"stage"`
	Count int64   `json:"count"`
	P50Us float64 `json:"p50_us"`
	P95Us float64 `json:"p95_us"`
	P99Us float64 `json:"p99_us"`
	AvgUs float64 `json:"avg_us"`
}

// RouteLatency is one endpoint's request count, errors, latency and I/O.
type RouteLatency struct {
	Route    string  `json:"route"`
	Requests int64   `json:"requests"`
	Errors   int64   `json:"errors"` // 5xx
	AvgMs    float64 `json:"avg_ms"`
	P50Ms    float64 `json:"p50_ms"`
	P95Ms    float64 `json:"p95_ms"`
	P99Ms    float64 `json:"p99_ms"`
	BytesIn  int64   `json:"bytes_in"`
	BytesOut int64   `json:"bytes_out"`
}

// PoolStats is the Postgres connection pool.
type PoolStats struct {
	MaxConns          int32   `json:"max_conns"`
	TotalConns        int32   `json:"total_conns"`
	AcquiredConns     int32   `json:"acquired_conns"`
	IdleConns         int32   `json:"idle_conns"`
	AcquireCount      int64   `json:"acquire_count"`
	EmptyAcquireCount int64   `json:"empty_acquire_count"` // acquires that had to wait for a connection
	AcquireWaitMs     float64 `json:"acquire_wait_ms"`     // total time spent waiting
}

// RuntimeStats is the Go process.
type RuntimeStats struct {
	Goroutines  int     `json:"goroutines"`
	HeapMB      float64 `json:"heap_mb"`
	NumGC       uint32  `json:"num_gc"`
	LastPauseMs float64 `json:"last_gc_pause_ms"`
}

// BenchmarkParams configures a capacity test.
type BenchmarkParams struct {
	Lines       int `json:"lines"`
	Concurrency int `json:"concurrency"`
	BatchSize   int `json:"batch_size"`
}

// BenchmarkRun is one capacity test's result.
type BenchmarkRun struct {
	ID              string    `json:"id"`
	StartedAt       time.Time `json:"started_at"`
	Lines           int       `json:"lines"`
	Concurrency     int       `json:"concurrency"`
	BatchSize       int       `json:"batch_size"`
	Requests        int       `json:"requests"`
	DurationSeconds float64   `json:"duration_seconds"`
	LinesPerSecond  float64   `json:"lines_per_second"`
	MBPerSecond     float64   `json:"mb_per_second"`
	BytesSent       int64     `json:"bytes_sent"`
	Accepted        int       `json:"accepted"`
	Rejected        int       `json:"rejected"`
	Errors          int       `json:"errors"`     // failed HTTP requests
	LatencyMs       Latency   `json:"latency_ms"` // per batch request
	ParseUsPerLine  float64   `json:"parse_us_per_line"`
}
