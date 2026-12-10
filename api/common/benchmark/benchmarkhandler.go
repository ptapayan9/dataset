package benchmark

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/ptapayan9/dataset/lib/errorhandler"
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/lib/route"
	"github.com/ptapayan9/dataset/model"
)

// Defaults for a capacity test when the request leaves a field out.
const (
	defaultLines       = 10_000
	defaultConcurrency = 8
	defaultBatchSize   = 100
	maxParamsBytes     = 4 << 10
)

// Handler serves the Software Benchmark endpoints.
type Handler struct {
	svc Service
}

// NewHandler returns the benchmark handler.
func NewHandler(s Service) *Handler { return &Handler{svc: s} }

// Routes lists the benchmark endpoints. Live needs no database; a run manages
// its own connections and can take tens of seconds, so neither opens a request tx.
func (h *Handler) Routes() route.Routes {
	return route.Routes{
		{Name: "benchmark_live", Method: http.MethodGet, Pattern: "/v1/benchmark/live", Handler: route.Typed(h.live), Tx: route.TxNone},
		{Name: "benchmark_run", Method: http.MethodPost, Pattern: "/v1/benchmark/runs", Handler: route.Typed(h.run), SuccessStatus: http.StatusCreated, Tx: route.TxNone},
		{Name: "benchmark_runs", Method: http.MethodGet, Pattern: "/v1/benchmark/runs", Handler: route.Typed(h.runs), Tx: route.TxRead},
	}
}

// live godoc
//
//	@Summary	Live software metrics: throughput, I/O, per-line parse/store time, per-endpoint latency, DB pool, runtime
//	@Tags		common
//	@Produce	json
//	@Success	200	{object}	model.LiveMetrics
//	@Router		/v1/benchmark/live [get]
func (h *Handler) live(rc *reqctx.Context) (model.LiveMetrics, error) {
	return h.svc.Live(rc), nil
}

// run godoc
//
//	@Summary		Run a capacity test
//	@Description	Sends synthetic PLC batches over HTTP to an ingest stack on a scratch schema (real data is untouched) and reports throughput and latency. One run at a time.
//	@Tags			common
//	@Accept			json
//	@Produce		json
//	@Param			params	body		model.BenchmarkParams	false	"lines (100–50000, default 10000), concurrency (1–64, default 8), batch_size (1–1000, default 100)"
//	@Success		201		{object}	model.BenchmarkRun
//	@Failure		400		{object}	model.ErrorBody
//	@Failure		409		{object}	model.ErrorBody
//	@Router			/v1/benchmark/runs [post]
func (h *Handler) run(rc *reqctx.Context) (model.BenchmarkRun, error) {
	p := model.BenchmarkParams{Lines: defaultLines, Concurrency: defaultConcurrency, BatchSize: defaultBatchSize}
	body, err := io.ReadAll(http.MaxBytesReader(nil, rc.Request.Body, maxParamsBytes))
	if err != nil {
		return model.BenchmarkRun{}, errorhandler.New(errorhandler.CodeInvalidQuery, "could not read parameters")
	}
	if len(body) > 0 {
		var in model.BenchmarkParams
		if err := json.Unmarshal(body, &in); err != nil {
			var syn *json.SyntaxError
			if errors.As(err, &syn) || errors.Is(err, io.ErrUnexpectedEOF) {
				return model.BenchmarkRun{}, errorhandler.New(errorhandler.CodeInvalidQuery, "parameters must be JSON")
			}
			return model.BenchmarkRun{}, errorhandler.New(errorhandler.CodeInvalidQuery, "parameters must be numbers")
		}
		if in.Lines != 0 {
			p.Lines = in.Lines
		}
		if in.Concurrency != 0 {
			p.Concurrency = in.Concurrency
		}
		if in.BatchSize != 0 {
			p.BatchSize = in.BatchSize
		}
	}
	return h.svc.Run(rc, p)
}

// runs godoc
//
//	@Summary	Recent capacity-test results, newest first
//	@Tags		common
//	@Produce	json
//	@Success	200	{array}		model.BenchmarkRun
//	@Failure	503	{object}	model.ErrorBody
//	@Router		/v1/benchmark/runs [get]
func (h *Handler) runs(rc *reqctx.Context) ([]model.BenchmarkRun, error) {
	return h.svc.Runs(rc)
}
