package api

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/ptapayan9/dataset/internal/plc"
	"github.com/ptapayan9/dataset/internal/store"
)

var validStatuses = map[string]bool{
	"": true, string(plc.CycleOpen): true, string(plc.CycleMissingStart): true,
	string(plc.CyclePassed): true, string(plc.CycleFailed): true,
}

func (s *server) handleCycleSummary(w http.ResponseWriter, r *http.Request) {
	sum, err := s.st.CycleSummary(r.Context())
	if err != nil {
		s.readFailed(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, sum)
}

func (s *server) handleListCycles(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.CycleFilter{
		Status: q.Get("status"), MachineID: q.Get("machine_id"), JobID: q.Get("job_id"),
		ComponentID: q.Get("component_id"), Cursor: q.Get("cursor"),
	}
	if !validStatuses[f.Status] {
		writeError(w, r, plc.CodeInvalidQuery, "status must be open, missing_start, passed or failed")
		return
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > store.MaxCycleLimit {
			writeError(w, r, plc.CodeInvalidQuery, "limit must be 1-500")
			return
		}
		f.Limit = n
	}
	page, err := s.st.ListCycles(r.Context(), f)
	if err != nil {
		s.readFailed(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *server) handleGetOrder(w http.ResponseWriter, r *http.Request) {
	o, err := s.st.GetOrder(r.Context(), r.PathValue("job_id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, r, plc.CodeNotFound, "order not found")
		return
	}
	if err != nil {
		s.readFailed(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, o)
}

func (s *server) handleFaultSummary(w http.ResponseWriter, r *http.Request) {
	counts, err := s.st.FaultSummary(r.Context())
	if err != nil {
		s.readFailed(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, counts)
}

func (s *server) readFailed(w http.ResponseWriter, r *http.Request, err error) {
	s.logger(r.Context()).ErrorContext(r.Context(), "read_failed", slog.Any("error", err))
	writeError(w, r, plc.CodeDBUnavailable, "database unavailable")
}
