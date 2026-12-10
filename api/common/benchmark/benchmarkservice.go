// Package benchmark measures the software itself: live throughput, I/O and
// latency from the running service, and on-demand capacity tests that push
// synthetic PLC batches through the full HTTP stack into a scratch schema.
package benchmark

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/xid"

	"github.com/ptapayan9/dataset/lib/datastore"
	"github.com/ptapayan9/dataset/lib/errorhandler"
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/model"
)

// Capacity-test limits: big enough to saturate, small enough to finish well
// inside the server's write timeout.
const (
	minLines, maxLines   = 100, 50_000
	maxConcurrency       = 64
	maxBatchSize         = 1_000
	historyLimit         = 20
	requestTimeout       = 30 * time.Second
	ndjsonContentType    = "application/x-ndjson"
	ingestPath           = "/v1/plc/events"
	bytesPerMB           = 1e6
	linesPerJob          = 41 // one job_created + 20 cycles (start + completion)
	failureEvery         = 3  // every third cycle carries a failure breakdown
	benchMachines        = 8
	benchParts           = 50 // synthetic part numbers bpart_000..049 (master data seeded per run)
	componentsPerPart    = 4
	benchCycleBaseSecond = 420
)

var errBusy = errorhandler.New(errorhandler.CodeConflict, "a benchmark is already running; try again when it finishes")

// Target is where capacity tests send load: an ingest stack bound to a
// scratch schema, how to empty it, and the parser for the per-line microbenchmark.
type Target struct {
	Handler http.Handler
	Reset   func(ctx context.Context) error
	Parse   func(line []byte) error
}

// LiveSource supplies live metrics (lib/metrics implements it).
type LiveSource interface {
	Live(now time.Time) model.LiveMetrics
}

// Service is the Software Benchmark page's backend.
type Service interface {
	Live(rc *reqctx.Context) model.LiveMetrics
	Run(rc *reqctx.Context, p model.BenchmarkParams) (model.BenchmarkRun, error)
	Runs(rc *reqctx.Context) ([]model.BenchmarkRun, error)
}

type service struct {
	db      *datastore.DB
	live    LiveSource
	target  Target
	running atomic.Bool
}

// NewService returns the benchmark service. live may be nil.
func NewService(db *datastore.DB, live LiveSource, target Target) Service {
	return &service{db: db, live: live, target: target}
}

func (s *service) Live(*reqctx.Context) model.LiveMetrics {
	var out model.LiveMetrics
	if s.live != nil {
		out = s.live.Live(time.Now())
	}
	out.DB = dbPoolStats(s.db)
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	out.Runtime = model.RuntimeStats{
		Goroutines:  runtime.NumGoroutine(),
		HeapMB:      math.Round(float64(mem.HeapAlloc)/bytesPerMB*10) / 10,
		NumGC:       mem.NumGC,
		LastPauseMs: float64(mem.PauseNs[(mem.NumGC+255)%256]) / 1e6,
	}
	return out
}

func (s *service) Runs(rc *reqctx.Context) ([]model.BenchmarkRun, error) {
	runs, err := dbRuns(rc, historyLimit)
	if err != nil {
		return nil, fmt.Errorf("benchmark runs: %w", err)
	}
	return runs, nil
}

func validate(p model.BenchmarkParams) error {
	switch {
	case p.Lines < minLines || p.Lines > maxLines:
		return errorhandler.New(errorhandler.CodeInvalidQuery, fmt.Sprintf("lines must be %d–%d", minLines, maxLines))
	case p.Concurrency < 1 || p.Concurrency > maxConcurrency:
		return errorhandler.New(errorhandler.CodeInvalidQuery, fmt.Sprintf("concurrency must be 1–%d", maxConcurrency))
	case p.BatchSize < 1 || p.BatchSize > maxBatchSize:
		return errorhandler.New(errorhandler.CodeInvalidQuery, fmt.Sprintf("batch_size must be 1–%d", maxBatchSize))
	}
	return nil
}

func (s *service) Run(rc *reqctx.Context, p model.BenchmarkParams) (model.BenchmarkRun, error) {
	if err := validate(p); err != nil {
		return model.BenchmarkRun{}, err
	}
	if !s.running.CompareAndSwap(false, true) {
		return model.BenchmarkRun{}, errBusy
	}
	defer s.running.Store(false)

	if err := s.target.Reset(rc); err != nil {
		return model.BenchmarkRun{}, fmt.Errorf("benchmark: reset scratch schema: %w", err)
	}
	run := model.BenchmarkRun{ID: xid.New().String(), StartedAt: time.Now().UTC(),
		Lines: p.Lines, Concurrency: p.Concurrency, BatchSize: p.BatchSize}
	lines := syntheticLines(p.Lines, run.ID, run.StartedAt)
	run.ParseUsPerLine = parseMicrobench(s.target.Parse, lines)

	batches := toBatches(lines, p.BatchSize)
	run.Requests = len(batches)
	res := s.load(batches, p.Concurrency)
	run.DurationSeconds = round(res.elapsed.Seconds(), 3)
	run.BytesSent, run.Accepted, run.Rejected, run.Errors = res.bytes, res.accepted, res.rejected, res.errors
	if secs := res.elapsed.Seconds(); secs > 0 {
		run.LinesPerSecond = round(float64(run.Accepted+run.Rejected)/secs, 1)
		run.MBPerSecond = round(float64(run.BytesSent)/bytesPerMB/secs, 3)
	}
	run.LatencyMs = quantiles(res.latencies)

	if err := dbInsertRun(rc, s.db, run); err != nil {
		return model.BenchmarkRun{}, fmt.Errorf("benchmark: save run: %w", err)
	}
	if rc.Log != nil {
		rc.Log.InfoContext(rc, "benchmark_completed", "run_id", run.ID, "lines", run.Lines, "concurrency", run.Concurrency,
			"lines_per_second", run.LinesPerSecond, "duration_ms", res.elapsed.Milliseconds())
	}
	return run, nil
}

type loadResult struct {
	elapsed                    time.Duration
	bytes                      int64
	accepted, rejected, errors int
	latencies                  []float64 // ms
}

// load posts every batch over real HTTP to the scratch ingest stack using
// `workers` concurrent clients.
func (s *service) load(batches [][]byte, workers int) loadResult {
	srv := httptest.NewServer(s.target.Handler)
	defer srv.Close()
	client := &http.Client{Timeout: requestTimeout, Transport: &http.Transport{MaxIdleConnsPerHost: workers}}

	jobs := make(chan []byte)
	var mu sync.Mutex
	var res loadResult
	var wg sync.WaitGroup
	start := time.Now()
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for body := range jobs {
				t0 := time.Now()
				accepted, rejected, err := post(client, srv.URL+ingestPath, body)
				ms := float64(time.Since(t0).Microseconds()) / 1000
				mu.Lock()
				res.latencies = append(res.latencies, ms)
				res.bytes += int64(len(body))
				if err != nil {
					res.errors++
				} else {
					res.accepted += accepted
					res.rejected += rejected
				}
				mu.Unlock()
			}
		}()
	}
	for _, b := range batches {
		jobs <- b
	}
	close(jobs)
	wg.Wait()
	res.elapsed = time.Since(start)
	return res
}

func post(client *http.Client, url string, body []byte) (accepted, rejected int, err error) {
	resp, err := client.Post(url, ndjsonContentType, bytes.NewReader(body))
	if err != nil {
		return 0, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, resp.Body) // drain so the connection is reused
		return 0, 0, fmt.Errorf("status %d", resp.StatusCode)
	}
	var out model.IngestResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return 0, 0, err
	}
	return out.Accepted + out.Duplicates, len(out.Rejected), nil
}

// parseMicrobench is the average single-threaded parse time per line, in µs.
func parseMicrobench(parse func([]byte) error, lines [][]byte) float64 {
	if parse == nil || len(lines) == 0 {
		return 0
	}
	start := time.Now()
	for _, l := range lines {
		_ = parse(l) // only the timing matters here; validity is checked by the load itself
	}
	return round(float64(time.Since(start).Nanoseconds())/float64(len(lines))/1000, 2)
}

func toBatches(lines [][]byte, size int) [][]byte {
	var out [][]byte
	for i := 0; i < len(lines); i += size {
		end := min(i+size, len(lines))
		out = append(out, bytes.Join(lines[i:end], []byte("\n")))
	}
	return out
}

func quantiles(ms []float64) model.Latency {
	if len(ms) == 0 {
		return model.Latency{}
	}
	sorted := append([]float64(nil), ms...)
	sort.Float64s(sorted)
	at := func(q float64) float64 { return round(sorted[min(len(sorted)-1, int(q*float64(len(sorted))))], 2) }
	return model.Latency{P50: at(0.50), P95: at(0.95), P99: at(0.99)}
}

func round(f float64, places int) float64 {
	p := math.Pow(10, float64(places))
	return math.Round(f*p) / p
}

// syntheticLines builds n valid PLC lines shaped like real traffic: per job a
// job_created, then cycle_start/cycle_completed pairs across presses; every
// third cycle carries a failure breakdown with phases (the heaviest payload).
func syntheticLines(n int, runID string, base time.Time) [][]byte {
	lines := make([][]byte, 0, n)
	ts := base.Add(-time.Duration(n) * time.Minute)
	seq := 0
	emit := func(v map[string]any) {
		seq++
		v["xid"] = fmt.Sprintf("b%s_%06d", runID, seq)
		ts = ts.Add(time.Minute)
		v["timestamp"] = ts.UTC().Format(time.RFC3339)
		b, _ := json.Marshal(v) // maps of strings and numbers always marshal
		lines = append(lines, b)
	}
	for job := 0; len(lines) < n; job++ {
		jobID, partID := fmt.Sprintf("bjob_%05d", job), fmt.Sprintf("bpart_%03d", job%benchParts)
		common := func(t string) map[string]any {
			return map[string]any{"event_type": t, "job_id": jobID, "part_id": partID, "customer_id": "bench_cust",
				"material": "carbon_fiber_epoxy", "customer": map[string]any{"facility": "la_01"}}
		}
		jc := common("job_created")
		jc["quantity"], jc["target_quantity"] = 20, 20
		emit(jc)
		for c := 0; c < (linesPerJob-1)/2 && len(lines) < n; c++ {
			cycleID := fmt.Sprintf("bcyc_%s_%d_%d", runID, job, c)
			comp := fmt.Sprintf("%s-c%02d", partID, c%componentsPerPart+1)
			machine := fmt.Sprintf("bpress_%02d", (job+c)%benchMachines+1)
			secs := benchCycleBaseSecond + (seq*37)%900
			st := common("cycle_start")
			st["machine_id"], st["metadata"] = machine, map[string]any{"cycle_id": cycleID, "component_id": comp}
			emit(st)
			if len(lines) >= n {
				break
			}
			meta := map[string]any{"cycle_id": cycleID, "component_id": comp, "cycle_time_seconds": 60}
			if c%failureEvery == 0 {
				meta["failure"] = syntheticFailure(secs)
			}
			done := common("cycle_completed")
			done["machine_id"], done["quantity"], done["metadata"] = machine, 7, meta
			emit(done)
		}
	}
	return lines[:n]
}

func syntheticFailure(secs int) map[string]any {
	split := map[string]int{"setup": secs / 6, "tool_change": secs / 3, "material_wait": secs / 6, "cure": secs / 4}
	split["operator_wait"] = secs - split["setup"] - split["tool_change"] - split["material_wait"] - split["cure"]
	phases := make([]any, 0, len(split))
	for _, ph := range []string{"setup", "tool_change", "material_wait", "cure", "operator_wait"} {
		phases = append(phases, map[string]any{"phase": ph, "seconds": split[ph],
			"details": map[string]any{"operator_id": "op_01", "tool_wait_seconds": split[ph] / 2},
			"alarms":  []any{map[string]any{"code": "TC-204", "message": "tool clamp retry"}}})
	}
	b := map[string]any{}
	for k, v := range split {
		b[k] = v
	}
	return map[string]any{"reason_code": "tool_change_overrun", "breakdown_seconds": b, "phases": phases}
}
