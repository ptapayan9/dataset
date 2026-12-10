package tracing_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/ptapayan9/dataset/lib/tracing"
	"github.com/ptapayan9/dataset/model"
)

func TestBuilderRecordsSpans(t *testing.T) {
	b := tracing.Start(time.Now())
	if err := b.Span("parse", func() error { time.Sleep(2 * time.Millisecond); return nil }); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("part 9999 not found")
	if err := b.Span("lookup.part", func() error { return boom }); !errors.Is(err, boom) {
		t.Fatalf("Span must return fn's error, got %v", err)
	}
	tr := b.Finish("rejected", "MES-PLC-010", "unknown part")
	if len(tr.Spans) != 2 || tr.Spans[0].Name != "parse" || tr.Spans[0].Status != "ok" || tr.Spans[0].DurationUs < 2000 {
		t.Fatalf("spans = %+v", tr.Spans)
	}
	if s := tr.Spans[1]; s.Status != "error" || s.Error != boom.Error() || s.StartUs < tr.Spans[0].DurationUs {
		t.Fatalf("error span = %+v", s)
	}
	if tr.Status != "rejected" || tr.Code != "MES-PLC-010" || tr.DurationUs < 2000 || tr.ID == "" {
		t.Fatalf("trace = %+v", tr)
	}
}

func TestNilBuilderIsSafe(t *testing.T) {
	var b *tracing.Builder
	if err := b.Span("x", func() error { return nil }); err != nil {
		t.Fatal(err)
	}
}

type sink struct {
	mu      sync.Mutex
	batches [][]model.Trace
}

func (s *sink) Write(_ context.Context, ts []model.Trace) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.batches = append(s.batches, append([]model.Trace(nil), ts...))
	return nil
}

func (s *sink) total() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, b := range s.batches {
		n += len(b)
	}
	return n
}

func TestRecorderBatchesAndFlushesOnStop(t *testing.T) {
	sk := &sink{}
	r := tracing.NewRecorder(sk, tracing.Options{Buffer: 100, BatchSize: 10, FlushEvery: time.Hour}, nil)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.Run(ctx); close(done) }()
	for range 25 {
		r.Record(model.Trace{ID: "t"})
	}
	cancel()
	<-done
	if sk.total() != 25 {
		t.Fatalf("written %d, want 25 (flushed on stop)", sk.total())
	}
	for _, b := range sk.batches {
		if len(b) > 10 {
			t.Fatalf("batch of %d exceeds BatchSize", len(b))
		}
	}
}

func TestRecorderDropsWhenFull(t *testing.T) {
	r := tracing.NewRecorder(&sink{}, tracing.Options{Buffer: 2, BatchSize: 10, FlushEvery: time.Hour}, nil)
	for range 5 { // nobody is draining: Run was not started
		r.Record(model.Trace{})
	}
	if r.Dropped() != 3 {
		t.Fatalf("dropped = %d, want 3 (ingest must never block on tracing)", r.Dropped())
	}
}
