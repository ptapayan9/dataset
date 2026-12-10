package metrics_test

import (
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/ptapayan9/dataset/lib/metrics"
	"github.com/ptapayan9/dataset/model"
)

const ingestRoute = "POST /v1/plc/events"

func TestLatencyQuantiles(t *testing.T) {
	m := metrics.New(time.Now())
	for range 100 {
		m.ObserveRequest(ingestRoute, 200, 10*time.Millisecond)
	}
	for range 10 {
		m.ObserveRequest(ingestRoute, 200, 900*time.Millisecond)
	}
	m.ObserveRequest("GET /v1/cycles", 200, 5*time.Millisecond)
	s := m.Snapshot(time.Now())
	if s.IngestLatencyMs.P50 <= 0 || s.IngestLatencyMs.P50 > 20 {
		t.Fatalf("p50 = %v ms", s.IngestLatencyMs.P50)
	}
	if s.IngestLatencyMs.P95 < 400 {
		t.Fatalf("p95 = %v ms", s.IngestLatencyMs.P95)
	}
	if s.RequestsTotal != 111 {
		t.Fatalf("requests = %d", s.RequestsTotal)
	}
}

func TestErrorRate(t *testing.T) {
	m := metrics.New(time.Now())
	for i := range 10 {
		status := 200
		if i < 2 {
			status = 503
		}
		m.ObserveRequest(ingestRoute, status, time.Millisecond)
	}
	m.ObserveRequest("GET /v1/cycles", 400, time.Millisecond) // client errors are not server errors
	if got := m.Snapshot(time.Now()).ErrorRate; got < 0.18 || got > 0.19 {
		t.Fatalf("error rate = %v, want 2/11", got)
	}
}

func TestIngestTotalsAndRate(t *testing.T) {
	t0 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	m := metrics.New(t0)
	m.Sample(t0)
	m.ObserveIngest(model.IngestResponse{Accepted: 95, Duplicates: 3, SoftFaults: 4, Rejected: []model.RejectedLine{{}, {}}})
	m.Sample(t0.Add(10 * time.Second))
	s := m.Snapshot(t0.Add(10 * time.Second))
	if s.Events.Accepted != 95 || s.Events.Duplicates != 3 || s.Events.Rejected != 2 || s.Events.SoftFaults != 4 {
		t.Fatalf("events = %+v", s.Events)
	}
	if s.EventsPerSecond != 10 { // 100 lines in 10 s
		t.Fatalf("events/s = %v", s.EventsPerSecond)
	}
	if s.UptimeSeconds != 10 {
		t.Fatalf("uptime = %v", s.UptimeSeconds)
	}
}

func TestPrometheusExposition(t *testing.T) {
	m := metrics.New(time.Now())
	m.ObserveRequest(ingestRoute, 200, time.Millisecond)
	m.ObserveIngest(model.IngestResponse{Accepted: 1})
	if n := testutil.CollectAndCount(m.Registry, "mes_http_requests_total", "mes_http_request_duration_seconds", "mes_plc_events_total"); n == 0 {
		t.Fatal("metrics not registered")
	}
	err := testutil.GatherAndCompare(m.Registry, strings.NewReader(`
# HELP mes_plc_events_total PLC lines by result.
# TYPE mes_plc_events_total counter
mes_plc_events_total{result="accepted"} 1
mes_plc_events_total{result="duplicate"} 0
mes_plc_events_total{result="rejected"} 0
mes_plc_events_total{result="soft_fault"} 0
`), "mes_plc_events_total")
	if err != nil {
		t.Fatal(err)
	}
}
