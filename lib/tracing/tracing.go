// Package tracing records what happened to each PLC line: a Builder times the
// steps (spans) of one line, and a Recorder writes finished traces to a Sink
// in the background, in batches, so ingest never waits on tracing.
package tracing

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/rs/xid"

	"github.com/ptapayan9/dataset/model"
)

// Span outcomes.
const (
	statusOK    = "ok"
	statusError = "error"
)

// Builder collects the spans of one trace. A nil *Builder records nothing, so
// callers can trace unconditionally.
type Builder struct {
	start time.Time
	trace model.Trace
}

// Start begins a trace at now.
func Start(now time.Time) *Builder {
	return &Builder{start: now, trace: model.Trace{ID: xid.New().String(), StartedAt: now.UTC(), Spans: []model.Span{}}}
}

// Trace exposes the trace being built so callers can fill in identity fields.
func (b *Builder) Trace() *model.Trace {
	if b == nil {
		return &model.Trace{}
	}
	return &b.trace
}

// Span runs fn as a named, timed step and returns fn's error.
func (b *Builder) Span(name string, fn func() error) error {
	if b == nil {
		return fn()
	}
	t0 := time.Now()
	err := fn()
	s := model.Span{Name: name, StartUs: t0.Sub(b.start).Microseconds(), DurationUs: time.Since(t0).Microseconds(), Status: statusOK}
	if err != nil {
		s.Status, s.Error = statusError, err.Error()
	}
	b.trace.Spans = append(b.trace.Spans, s)
	return err
}

// Finish sets the outcome and total duration and returns the trace.
func (b *Builder) Finish(status, code, message string) model.Trace {
	if b == nil {
		return model.Trace{}
	}
	b.trace.Status, b.trace.Code, b.trace.Message = status, code, message
	b.trace.DurationUs = time.Since(b.start).Microseconds()
	return b.trace
}

// Sink persists finished traces (api/common/tracing implements it).
type Sink interface {
	Write(ctx context.Context, traces []model.Trace) error
}

// Options tune the Recorder.
type Options struct {
	Buffer     int           // traces queued before new ones are dropped
	BatchSize  int           // traces per Sink.Write
	FlushEvery time.Duration // write a partial batch at least this often
}

// Recorder queues traces and writes them in batches. Record never blocks.
type Recorder struct {
	sink    Sink
	opts    Options
	log     *slog.Logger
	queue   chan model.Trace
	dropped atomic.Int64
}

// NewRecorder returns a Recorder; call Run to start writing.
func NewRecorder(sink Sink, opts Options, log *slog.Logger) *Recorder {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Recorder{sink: sink, opts: opts, log: log, queue: make(chan model.Trace, opts.Buffer)}
}

// Record queues a trace, or drops it (and counts the drop) if the queue is full.
func (r *Recorder) Record(t model.Trace) {
	select {
	case r.queue <- t:
	default:
		r.dropped.Add(1)
	}
}

// Dropped is how many traces were discarded because the queue was full.
func (r *Recorder) Dropped() int64 { return r.dropped.Load() }

// Run writes queued traces until ctx is done, then flushes what is left.
func (r *Recorder) Run(ctx context.Context) {
	ticker := time.NewTicker(r.opts.FlushEvery)
	defer ticker.Stop()
	batch := make([]model.Trace, 0, r.opts.BatchSize)
	flush := func(ctx context.Context) {
		if len(batch) == 0 {
			return
		}
		if err := r.sink.Write(ctx, batch); err != nil {
			r.log.WarnContext(ctx, "trace_write_failed", slog.Int("count", len(batch)), slog.Any("error", err))
		}
		batch = batch[:0]
	}
	for {
		select {
		case t := <-r.queue:
			batch = append(batch, t)
			if len(batch) >= r.opts.BatchSize {
				flush(ctx)
			}
		case <-ticker.C:
			flush(ctx)
		case <-ctx.Done():
			// drain without the cancelled context so the last traces are kept
			final := context.WithoutCancel(ctx)
			for {
				select {
				case t := <-r.queue:
					batch = append(batch, t)
					if len(batch) >= r.opts.BatchSize {
						flush(final)
					}
				default:
					flush(final)
					return
				}
			}
		}
	}
}
