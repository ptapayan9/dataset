// Package reqctx is the per-request context passed from handlers to services
// to stores: request id, logger, the HTTP request and the current transaction.
package reqctx

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5"
)

// Context carries everything one request (or one ingested line) needs.
// It embeds context.Context so it can be passed straight to pgx.
type Context struct {
	context.Context
	ID      string
	RunID   string // optional X-Run-ID from the client (a replay), for tracing
	Log     *slog.Logger
	Request *http.Request
	tx      pgx.Tx
}

// New returns a request context without a transaction.
func New(ctx context.Context, id string, log *slog.Logger, r *http.Request) *Context {
	return &Context{Context: ctx, ID: id, Log: log, Request: r}
}

// Tx returns the current transaction, or nil if none is open.
func (c *Context) Tx() pgx.Tx { return c.tx }

// WithTx returns a copy bound to tx, leaving c unchanged.
func (c *Context) WithTx(tx pgx.Tx) *Context {
	cp := *c
	cp.tx = tx
	return &cp
}
