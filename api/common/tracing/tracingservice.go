// Package tracing stores and serves per-line ingest traces: what each PLC line
// was, what happened to it, and how long each step took.
package tracing

import (
	"context"
	"fmt"

	"github.com/ptapayan9/dataset/lib/datastore"
	"github.com/ptapayan9/dataset/lib/errorhandler"
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/model"
)

// Paging and summary bounds.
const (
	DefaultLimit      = 100
	MaxLimit          = 500
	DefaultWindowMins = 60
	MaxWindowMins     = 24 * 60
	facetLimit        = 20
)

var errTraceNotFound = &errorhandler.Error{Code: errorhandler.CodeNotFound, Message: "trace not found", Err: errorhandler.ErrNotFound}

// Service writes and reads traces.
type Service interface {
	// Write stores a batch of traces (lib/tracing.Recorder calls it in the background).
	Write(ctx context.Context, traces []model.Trace) error
	List(rc *reqctx.Context, f model.TraceFilter) (model.TracePage, error)
	Get(rc *reqctx.Context, id string) (model.Trace, error)
	Summary(rc *reqctx.Context, windowMins int) (model.TraceSummary, error)
	// Prune deletes all but the newest keep traces; returns how many it deleted.
	Prune(ctx context.Context, keep int) (int64, error)
}

type service struct {
	db *datastore.DB
}

// NewService returns the tracing service.
func NewService(db *datastore.DB) Service { return &service{db: db} }

func (s *service) Write(ctx context.Context, traces []model.Trace) error {
	if err := dbInsert(ctx, s.db, traces); err != nil {
		return fmt.Errorf("tracing: write %d: %w", len(traces), err)
	}
	return nil
}

func (s *service) List(rc *reqctx.Context, f model.TraceFilter) (model.TracePage, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}
	limit = min(limit, MaxLimit)
	rows, err := dbList(rc, f, limit+1)
	if err != nil {
		return model.TracePage{}, fmt.Errorf("tracing: list: %w", err)
	}
	page := model.TracePage{Traces: rows}
	if len(rows) > limit {
		page.Traces = rows[:limit]
		page.NextCursor = rows[limit-1].ID
	}
	return page, nil
}

func (s *service) Get(rc *reqctx.Context, id string) (model.Trace, error) {
	t, found, err := dbGet(rc, id)
	if err != nil {
		return model.Trace{}, fmt.Errorf("tracing: get %s: %w", id, err)
	}
	if !found {
		return model.Trace{}, fmt.Errorf("tracing: get %s: %w", id, errTraceNotFound)
	}
	return t, nil
}

func (s *service) Summary(rc *reqctx.Context, windowMins int) (model.TraceSummary, error) {
	if windowMins <= 0 {
		windowMins = DefaultWindowMins
	}
	windowMins = min(windowMins, MaxWindowMins)
	sum, err := dbSummary(rc, windowMins, facetLimit)
	if err != nil {
		return model.TraceSummary{}, fmt.Errorf("tracing: summary: %w", err)
	}
	return sum, nil
}

func (s *service) Prune(ctx context.Context, keep int) (int64, error) {
	n, err := dbPrune(ctx, s.db, keep)
	if err != nil {
		return 0, fmt.Errorf("tracing: prune: %w", err)
	}
	return n, nil
}
