package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"time"

	"github.com/ptapayan9/dataset/internal/plc"
	"github.com/ptapayan9/dataset/internal/store"
)

const (
	contentTypeJSON   = "application/json"
	contentTypeNDJSON = "application/x-ndjson"
)

// IngestResponse summarises one ingest request. Partial success is a 200.
type IngestResponse struct {
	RequestID  string         `json:"request_id"`
	Accepted   int            `json:"accepted"`
	Duplicates int            `json:"duplicates"`
	SoftFaults int            `json:"soft_faults"`
	Rejected   []RejectedLine `json:"rejected"`
}

// RejectedLine identifies a hard-faulted line by its 1-based line number in the body.
type RejectedLine struct {
	Line int      `json:"line"`
	XID  string   `json:"xid,omitempty"`
	Code plc.Code `json:"code"`
}

func (s *server) handleIngest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	log := s.logger(ctx)
	start := time.Now()

	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || (mediaType != contentTypeJSON && mediaType != contentTypeNDJSON) {
		writeError(w, r, plc.CodeUnsupportedContentType, "use application/json or application/x-ndjson")
		return
	}

	// Read the whole (bounded) body before touching the database, so an
	// oversized request writes nothing.
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, s.maxBody))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, r, plc.CodeBodyTooLarge, "request body too large")
			return
		}
		writeError(w, r, plc.CodeMalformedJSON, "could not read body")
		return
	}

	lines := [][]byte{body}
	if mediaType == contentTypeNDJSON {
		lines = bytes.Split(body, []byte("\n"))
	}

	resp := IngestResponse{RequestID: requestID(ctx), Rejected: []RejectedLine{}}
	for i, line := range lines {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		lineNo := i + 1
		e, faults, err := plc.Parse(line, s.reg)
		if err != nil {
			if !s.reject(w, r, &resp, lineNo, line, err) {
				return
			}
			continue
		}
		res, err := s.st.IngestLine(ctx, resp.RequestID, e, faults)
		var pe *plc.Error
		switch {
		case errors.As(err, &pe):
			resp.Rejected = append(resp.Rejected, RejectedLine{Line: lineNo, XID: e.XID, Code: pe.Code})
			log.WarnContext(ctx, "plc_line_rejected", slog.Int("line", lineNo), slog.String("source_event_id", e.XID),
				slog.String("code", string(pe.Code)), slog.String("machine_id", e.MachineID))
		case err != nil:
			s.dbUnavailable(w, r, err, resp)
			return
		case res.Outcome == store.OutcomeDuplicate:
			resp.Duplicates++
		default:
			resp.Accepted++
			resp.SoftFaults += len(res.Faults)
		}
	}

	log.InfoContext(ctx, "plc_batch_processed",
		slog.Int("count", len(lines)),
		slog.Int("accepted", resp.Accepted),
		slog.Int("duplicates", resp.Duplicates),
		slog.Int("soft_faults", resp.SoftFaults),
		slog.Int("rejected", len(resp.Rejected)),
		slog.Int("size_bytes", len(body)),
		slog.Int64("duration_ms", time.Since(start).Milliseconds()),
	)
	writeJSON(w, http.StatusOK, resp)
}

// reject records a hard-faulted line. It returns false if the response has
// already been written because the database is unavailable.
func (s *server) reject(w http.ResponseWriter, r *http.Request, resp *IngestResponse, lineNo int, line []byte, parseErr error) bool {
	ctx := r.Context()
	code := plc.CodeMalformedJSON
	var pe *plc.Error
	if errors.As(parseErr, &pe) {
		code = pe.Code
	}
	xid := bestEffortXID(line)
	if err := s.st.RecordRejected(ctx, resp.RequestID, xid, code, parseErr.Error(), line); err != nil {
		s.dbUnavailable(w, r, err, *resp)
		return false
	}
	resp.Rejected = append(resp.Rejected, RejectedLine{Line: lineNo, XID: xid, Code: code})
	s.logger(ctx).WarnContext(ctx, "plc_line_rejected", slog.Int("line", lineNo), slog.String("source_event_id", xid),
		slog.String("code", string(code)), slog.Any("error", parseErr))
	return true
}

func (s *server) dbUnavailable(w http.ResponseWriter, r *http.Request, err error, resp IngestResponse) {
	s.logger(r.Context()).ErrorContext(r.Context(), "plc_ingest_db_failed",
		slog.Any("error", err), slog.Int("accepted_before_failure", resp.Accepted))
	writeError(w, r, plc.CodeDBUnavailable, "database unavailable; lines already accepted are kept, retrying the batch is safe")
}

// bestEffortXID pulls the xid out of a line that failed validation, so the
// rejection can still be traced to the PLC's event.
func bestEffortXID(line []byte) string {
	var v struct {
		XID string `json:"xid"`
	}
	if json.Unmarshal(line, &v) != nil {
		return ""
	}
	return v.XID
}
