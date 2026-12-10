package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
)

// client posts bodies to the ingest endpoint, or prints them in dry-run mode.
// One client (and one http.Client) is shared by every request in a run.
type client struct {
	http     *http.Client
	endpoint string
	token    string
	dryRun   bool

	mu    sync.Mutex // serialises dry-run output from concurrent lanes
	out   io.Writer
	runID string // sent as X-Run-ID so the service can trace a whole replay
}

func newClient(g globalFlags, out io.Writer) *client {
	return &client{
		http:     &http.Client{Timeout: g.timeout},
		endpoint: strings.TrimRight(g.url, "/") + eventsPath,
		token:    g.token,
		dryRun:   g.dryRun,
		out:      out,
	}
}

// post sends body and returns the response body. A non-2xx response is a
// *statusError. In dry-run mode the body is written to out and nil is returned.
func (c *client) post(ctx context.Context, contentType string, body []byte) ([]byte, error) {
	if c.dryRun {
		c.mu.Lock()
		defer c.mu.Unlock()
		if _, err := c.out.Write(withNewline(body)); err != nil {
			return nil, fmt.Errorf("write dry-run body: %w", err)
		}
		return nil, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", contentType)
	if c.runID != "" {
		req.Header.Set(runIDHeader, c.runID)
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("send request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, &statusError{Status: resp.StatusCode, Body: strings.TrimSpace(string(respBody))}
	}
	return respBody, nil
}

func withNewline(b []byte) []byte {
	if len(b) > 0 && b[len(b)-1] == '\n' {
		return b
	}
	return append(b, '\n')
}
