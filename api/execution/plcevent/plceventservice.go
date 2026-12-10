// Package plcevent ingests PLC events: parse and validate each line, then
// store it through the owning services in one transaction per line, so one
// bad line never fails the batch and order locks stay short.
package plcevent

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"
	"unicode/utf8"

	"github.com/ptapayan9/dataset/api/design/actor"
	"github.com/ptapayan9/dataset/api/design/customer"
	"github.com/ptapayan9/dataset/api/design/event"
	"github.com/ptapayan9/dataset/api/design/part"
	"github.com/ptapayan9/dataset/api/execution/order"
	"github.com/ptapayan9/dataset/api/quality/cycle"
	"github.com/ptapayan9/dataset/api/quality/fault"
	"github.com/ptapayan9/dataset/lib/datastore"
	"github.com/ptapayan9/dataset/lib/errorhandler"
	"github.com/ptapayan9/dataset/lib/reqctx"
	"github.com/ptapayan9/dataset/model"
)

// createdBySystem marks rows the service creates on its own behalf.
const createdBySystem = "system"

// dbUnavailableMessage tells a PLC what a 503 means for its batch.
const dbUnavailableMessage = "database unavailable; lines already accepted are kept, retrying the batch is safe"

// Service ingests a request body of PLC events.
type Service interface {
	// Ingest processes body (one event, or NDJSON when ndjson is true) line by
	// line. Partial success is reported in the response; a returned error
	// means the database failed and the remaining lines were not processed.
	Ingest(rc *reqctx.Context, body []byte, ndjson bool) (model.IngestResponse, error)
}

type service struct {
	db        *datastore.DB
	events    event.Service
	customers customer.Service
	parts     part.Service
	actors    actor.Service
	orders    order.Service
	cycles    cycle.Service
	faults    fault.Service
	recorder  Recorder
}

// Recorder receives line outcomes and per-line stage timing (lib/metrics implements it).
type Recorder interface {
	ObserveIngest(model.IngestResponse)
	ObserveStage(stage string, d time.Duration)
}

// Ingest stages timed per line.
const (
	stageParse = "parse"
	stageStore = "store"
)

// NewService wires ingest to the services that own each table. rec may be nil.
func NewService(db *datastore.DB, ev event.Service, cu customer.Service, pa part.Service, ac actor.Service,
	or order.Service, cy cycle.Service, fa fault.Service, rec Recorder) Service {
	return &service{db: db, events: ev, customers: cu, parts: pa, actors: ac, orders: or, cycles: cy, faults: fa, recorder: rec}
}

// errDuplicate aborts a line's transaction when its xid already exists.
type errDuplicate struct{ storedHash string }

func (errDuplicate) Error() string { return "duplicate xid" }

func (s *service) Ingest(rc *reqctx.Context, body []byte, ndjson bool) (model.IngestResponse, error) {
	start := time.Now()
	lines := [][]byte{body}
	if ndjson {
		lines = bytes.Split(body, []byte("\n"))
	}
	resp := model.IngestResponse{RequestID: rc.ID, Rejected: []model.RejectedLine{}}
	reg := s.events.Registry()
	nonBlank := 0
	for i, line := range lines {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		nonBlank++
		lineNo := i + 1
		parseStart := time.Now()
		e, faults, err := Parse(line, reg)
		s.observeStage(stageParse, parseStart)
		if err != nil {
			if err := s.reject(rc, &resp, lineNo, bestEffortXID(line), err, line); err != nil {
				return model.IngestResponse{}, dbFailed(rc, err, resp)
			}
			continue
		}
		storeStart := time.Now()
		faults, err = s.storeLine(rc, e, faults)
		var lineFault *errorhandler.Error
		s.observeStage(stageStore, storeStart)
		var dup errDuplicate
		switch {
		case errors.As(err, &dup) && dup.storedHash == e.Hash:
			resp.Duplicates++
		case errors.As(err, &lineFault) && lineFault.Code != errorhandler.CodeDBUnavailable:
			// master-data faults found inside the line's transaction (rolled back)
			if err := s.reject(rc, &resp, lineNo, e.XID, lineFault, e.Raw); err != nil {
				return model.IngestResponse{}, dbFailed(rc, err, resp)
			}
		case errors.As(err, &dup):
			conflict := &errorhandler.Error{Code: errorhandler.CodeDuplicateConflict, Field: "xid", Message: "same xid, different payload; first kept"}
			if err := s.reject(rc, &resp, lineNo, e.XID, conflict, e.Raw); err != nil {
				return model.IngestResponse{}, dbFailed(rc, err, resp)
			}
		case err != nil:
			return model.IngestResponse{}, dbFailed(rc, err, resp)
		default:
			resp.Accepted++
			resp.SoftFaults += len(faults)
		}
	}
	if s.recorder != nil {
		s.recorder.ObserveIngest(resp)
	}
	log(rc).InfoContext(rc, "plc_batch_processed",
		slog.Int("count", nonBlank),
		slog.Int("accepted", resp.Accepted),
		slog.Int("duplicates", resp.Duplicates),
		slog.Int("soft_faults", resp.SoftFaults),
		slog.Int("rejected", len(resp.Rejected)),
		slog.Int("size_bytes", len(body)),
		slog.Int64("duration_ms", time.Since(start).Milliseconds()),
	)
	return resp, nil
}

func (s *service) observeStage(stage string, start time.Time) {
	if s.recorder != nil {
		s.recorder.ObserveStage(stage, time.Since(start))
	}
}

// storeLine writes one accepted line in its own transaction. Lock order is
// always customer → part → actor → order → component part, so concurrent
// lines cannot deadlock. Returns errDuplicate (transaction rolled back) when
// the xid already exists.
func (s *service) storeLine(rc *reqctx.Context, e model.Event, faults []model.Fault) ([]model.Fault, error) {
	eventID, ok := s.events.ID(e.Type)
	if !ok {
		return nil, fmt.Errorf("ingest %s: event type %s not in registry", e.XID, e.Type)
	}
	createdBy := createdBySystem
	if e.ActorID != "" {
		createdBy = e.ActorID
	}
	err := dbInLineTx(rc, s.db, func(lrc *reqctx.Context) error {
		customerID, err := s.lookupCustomer(lrc, e)
		if err != nil {
			return err
		}
		partID, err := s.lookupPart(lrc, e)
		if err != nil {
			return err
		}
		actorID, err := s.actors.FindOrCreate(lrc, e.ActorID, createdBySystem)
		if err != nil {
			return err
		}
		o, err := s.orders.Lock(lrc, e.JobID, customerID, partID, createdBy)
		if err != nil {
			return err
		}
		inserted, storedHash, err := s.orders.RecordEvent(lrc, o, eventID, actorID, e, createdBy)
		if err != nil {
			return err
		}
		if !inserted {
			return errDuplicate{storedHash: storedHash}
		}
		applyFaults, err := s.orders.Apply(lrc, o, e, eventID, customerID, partID)
		if err != nil {
			return err
		}
		faults = append(faults, applyFaults...)
		if e.Type == model.TypeCycleStart || e.Type == model.TypeCycleCompleted {
			parent := partID
			if parent == nil {
				parent = o.PartID
			}
			cycleFaults, err := s.cycles.Record(lrc, o.ID, parent, e, createdBy)
			if err != nil {
				return err
			}
			faults = append(faults, cycleFaults...)
		}
		for _, f := range faults {
			if err := s.faults.Record(lrc, rc.ID, e.XID, f.Code, f.Detail, nil); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("ingest %s: %w", e.XID, err)
	}
	return faults, nil
}

// lookupCustomer resolves the event's customer; customers are master data, so
// an unknown one rejects the line. Empty means the PLC didn't say (allowed).
func (s *service) lookupCustomer(rc *reqctx.Context, e model.Event) (*string, error) {
	if e.CustomerID == "" {
		return nil, nil
	}
	id, found, err := s.customers.Lookup(rc, e.CustomerID)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, &errorhandler.Error{Code: errorhandler.CodeUnknownCustomer, Field: "customer_id",
			Message: fmt.Sprintf("customer %q is not in the customer master data", e.CustomerID)}
	}
	return &id, nil
}

// lookupPart resolves the event's part; parts are master data.
func (s *service) lookupPart(rc *reqctx.Context, e model.Event) (*string, error) {
	if e.PartID == "" {
		return nil, nil
	}
	id, found, err := s.parts.Lookup(rc, e.PartID)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, &errorhandler.Error{Code: errorhandler.CodeUnknownPart, Field: "part_id",
			Message: fmt.Sprintf("part %q is not in the part master data", e.PartID)}
	}
	return &id, nil
}

// reject records a hard-faulted line (outside any transaction) and adds it to
// the response. A returned error is a database failure.
func (s *service) reject(rc *reqctx.Context, resp *model.IngestResponse, lineNo int, xid string, cause error, raw []byte) error {
	code := errorhandler.CodeMalformedJSON
	var pe *errorhandler.Error
	if errors.As(cause, &pe) {
		code = pe.Code
	}
	if err := s.faults.Record(rc, rc.ID, xid, code, cause.Error(), raw); err != nil {
		return err
	}
	resp.Rejected = append(resp.Rejected, model.RejectedLine{Line: lineNo, XID: xid, Code: code})
	log(rc).WarnContext(rc, "plc_line_rejected", slog.Int("line", lineNo), slog.String("source_event_id", xid),
		slog.String("code", string(code)), slog.Any("error", cause))
	return nil
}

// dbFailed wraps a database failure as a 503 the PLC can safely retry; the
// internal cause is logged by route.Wrap, never returned to the client.
func dbFailed(rc *reqctx.Context, err error, resp model.IngestResponse) error {
	log(rc).WarnContext(rc, "plc_ingest_aborted", slog.Int("accepted_before_failure", resp.Accepted))
	return &errorhandler.Error{Code: errorhandler.CodeDBUnavailable, Message: dbUnavailableMessage, Err: err}
}

func log(rc *reqctx.Context) *slog.Logger {
	if rc.Log != nil {
		return rc.Log
	}
	return slog.Default()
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

// nulEscape is a JSON-escaped NUL, which Postgres text and jsonb reject.
var nulEscape = []byte(`\u0000`)

// machineTypes are the event types a PLC on a machine emits; null machine_id
// on them is a soft fault.
var machineTypes = map[model.EventType]bool{
	model.TypeToolReady: true, model.TypeJobStarted: true, model.TypeCycleStart: true, model.TypeCycleCompleted: true,
	model.TypeInspectionPassed: true, model.TypeInspectionFailed: true, model.TypeJobBlocked: true,
	model.TypeJobUnblocked: true, model.TypeSensorGlitch: true, model.TypeMaterialLotScan: true,
}

type rawEvent struct {
	XID            *string        `json:"xid"`
	Timestamp      *string        `json:"timestamp"`
	State          string         `json:"state"`
	ActorID        string         `json:"actor_id"`
	EventType      *string        `json:"event_type"`
	JobID          *string        `json:"job_id"`
	PartID         string         `json:"part_id"`
	CustomerID     string         `json:"customer_id"`
	Customer       model.Customer `json:"customer"`
	MachineID      *string        `json:"machine_id"`
	Material       string         `json:"material"`
	Quantity       *float64       `json:"quantity"`
	TargetDueAt    *string        `json:"target_due_at"`
	TargetQuantity *float64       `json:"target_quantity"`
	Metadata       map[string]any `json:"metadata"`
}

// Parse decodes and validates one PLC line. A hard fault is returned as *Error;
// soft faults found here are returned alongside the accepted event.
func Parse(line []byte, reg model.Registry) (model.Event, []model.Fault, error) {
	if !utf8.Valid(line) {
		return model.Event{}, nil, &errorhandler.Error{Code: errorhandler.CodeMalformedJSON, Err: errors.New("invalid UTF-8")}
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, line); err != nil {
		return model.Event{}, nil, &errorhandler.Error{Code: errorhandler.CodeMalformedJSON, Err: err}
	}
	if bytes.Contains(compact.Bytes(), nulEscape) {
		return model.Event{}, nil, &errorhandler.Error{Code: errorhandler.CodeInvalidValue, Err: errors.New("NUL character in a string")}
	}
	var r rawEvent
	if err := json.Unmarshal(compact.Bytes(), &r); err != nil {
		var te *json.UnmarshalTypeError
		if errors.As(err, &te) {
			return model.Event{}, nil, &errorhandler.Error{Code: errorhandler.CodeInvalidType, Field: te.Field, Err: err}
		}
		return model.Event{}, nil, &errorhandler.Error{Code: errorhandler.CodeMalformedJSON, Err: err}
	}

	for _, req := range []struct {
		name string
		v    *string
	}{{"xid", r.XID}, {"timestamp", r.Timestamp}, {"event_type", r.EventType}, {"job_id", r.JobID}} {
		if req.v == nil || *req.v == "" {
			return model.Event{}, nil, &errorhandler.Error{Code: errorhandler.CodeMissingField, Field: req.name}
		}
	}

	ts, err := parseTime(*r.Timestamp)
	if err != nil {
		return model.Event{}, nil, &errorhandler.Error{Code: errorhandler.CodeInvalidTimestamp, Field: "timestamp", Err: err}
	}
	typ := model.EventType(*r.EventType)
	if _, ok := reg[typ]; !ok {
		return model.Event{}, nil, &errorhandler.Error{Code: errorhandler.CodeUnknownEventType, Field: "event_type", Err: errors.New(string(typ))}
	}

	e := model.Event{
		XID: *r.XID, Timestamp: ts, State: r.State, ActorID: r.ActorID, Type: typ,
		JobID: *r.JobID, PartID: r.PartID, CustomerID: r.CustomerID, Material: r.Material,
		Customer: r.Customer, TargetQuantity: r.TargetQuantity, Metadata: r.Metadata,
		Raw: compact.Bytes(),
	}
	sum := sha256.Sum256(e.Raw)
	e.Hash = hex.EncodeToString(sum[:])

	if r.Quantity != nil {
		if *r.Quantity < 0 {
			return model.Event{}, nil, &errorhandler.Error{Code: errorhandler.CodeNegativeQuantity, Field: "quantity"}
		}
		e.Quantity = *r.Quantity
	}
	if r.TargetDueAt != nil {
		due, err := parseTime(*r.TargetDueAt)
		if err != nil {
			return model.Event{}, nil, &errorhandler.Error{Code: errorhandler.CodeInvalidTimestamp, Field: "target_due_at", Err: err}
		}
		e.TargetDueAt = &due
	}
	if e.UnitPriceEstimate, err = metaNumber(r.Metadata, "unit_price_estimate"); err != nil {
		return model.Event{}, nil, err
	}

	if typ == model.TypeCycleStart || typ == model.TypeCycleCompleted {
		if e.CycleID, err = metaString(r.Metadata, "cycle_id"); err != nil {
			return model.Event{}, nil, err
		}
		if e.ComponentID, err = metaString(r.Metadata, "component_id"); err != nil {
			return model.Event{}, nil, err
		}
		if e.CycleTimeSeconds, err = metaNumber(r.Metadata, "cycle_time_seconds"); err != nil {
			return model.Event{}, nil, err
		}
	}

	for _, id := range []struct{ field, v string }{
		{"xid", e.XID}, {"job_id", e.JobID}, {"part_id", e.PartID}, {"customer_id", e.CustomerID},
		{"actor_id", e.ActorID}, {"metadata.cycle_id", e.CycleID}, {"metadata.component_id", e.ComponentID},
	} {
		if len(id.v) > model.MaxIDLength {
			return model.Event{}, nil, &errorhandler.Error{Code: errorhandler.CodeInvalidValue, Field: id.field, Err: fmt.Errorf("longer than %d bytes", model.MaxIDLength)}
		}
	}
	if r.MachineID != nil && len(*r.MachineID) > model.MaxIDLength {
		return model.Event{}, nil, &errorhandler.Error{Code: errorhandler.CodeInvalidValue, Field: "machine_id", Err: fmt.Errorf("longer than %d bytes", model.MaxIDLength)}
	}

	var faults []model.Fault
	switch {
	case r.MachineID != nil && *r.MachineID != "":
		e.MachineID = *r.MachineID
	case machineTypes[typ]:
		e.MachineID = model.UnknownMachine
		faults = append(faults, model.Fault{Code: errorhandler.CodeMachineIDMissing, Detail: string(typ) + " sent without machine_id"})
	}
	return e, faults, nil
}

func parseTime(s string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}, err
	}
	return t.UTC(), nil
}

// metaString returns a required non-empty string from metadata.
func metaString(m map[string]any, key string) (string, error) {
	field := "metadata." + key
	v, ok := m[key]
	if !ok || v == nil {
		return "", &errorhandler.Error{Code: errorhandler.CodeMissingField, Field: field}
	}
	s, ok := v.(string)
	if !ok {
		return "", &errorhandler.Error{Code: errorhandler.CodeInvalidType, Field: field}
	}
	if s == "" {
		return "", &errorhandler.Error{Code: errorhandler.CodeMissingField, Field: field}
	}
	return s, nil
}

// metaNumber returns an optional number from metadata.
func metaNumber(m map[string]any, key string) (*float64, error) {
	v, ok := m[key]
	if !ok || v == nil {
		return nil, nil
	}
	f, ok := v.(float64)
	if !ok {
		return nil, &errorhandler.Error{Code: errorhandler.CodeInvalidType, Field: "metadata." + key}
	}
	return &f, nil
}
