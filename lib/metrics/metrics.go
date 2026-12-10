// Package metrics is the service's own instrumentation: Prometheus metrics
// (exposed at /metrics) plus a compact snapshot for the page's health panel.
package metrics

import (
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"

	"github.com/ptapayan9/dataset/model"
)

const (
	namespace   = "mes"
	ingestRoute = "POST /v1/plc/events"
	// rateWindow is how far back requests/s and events/s look.
	rateWindow = 60 * time.Second
	maxSamples = 64
)

// latencyBuckets span 1 ms to ~8 s.
var latencyBuckets = prometheus.ExponentialBuckets(0.001, 2, 14)

// Metrics records request and ingest metrics. Safe for concurrent use.
type Metrics struct {
	Registry *prometheus.Registry

	requests *prometheus.CounterVec
	duration *prometheus.HistogramVec
	inFlight prometheus.Gauge
	events   *prometheus.CounterVec
	start    time.Time

	mu      sync.Mutex
	samples []sample
}

type sample struct {
	at               time.Time
	requests, events float64
}

// New registers the service's metrics on a fresh registry.
func New(start time.Time) *Metrics {
	m := &Metrics{
		Registry: prometheus.NewRegistry(),
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace, Subsystem: "http", Name: "requests_total", Help: "HTTP requests by route and status.",
		}, []string{"route", "status"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Namespace: namespace, Subsystem: "http", Name: "request_duration_seconds", Help: "HTTP request latency by route.",
			Buckets: latencyBuckets,
		}, []string{"route"}),
		inFlight: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace, Subsystem: "http", Name: "requests_in_flight", Help: "HTTP requests being served.",
		}),
		events: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace, Subsystem: "plc", Name: "events_total", Help: "PLC lines by result.",
		}, []string{"result"}),
		start: start,
	}
	m.Registry.MustRegister(m.requests, m.duration, m.inFlight, m.events,
		prometheus.NewGoCollector(), prometheus.NewProcessCollector(prometheus.ProcessCollectorOpts{}))
	return m
}

// ObserveRequest records one finished request. route is "METHOD /pattern",
// a bounded set, never a raw URL.
func (m *Metrics) ObserveRequest(route string, status int, d time.Duration) {
	m.requests.WithLabelValues(route, statusClass(status)).Inc()
	m.duration.WithLabelValues(route).Observe(d.Seconds())
}

// InFlight adjusts the in-flight gauge.
func (m *Metrics) InFlight(delta float64) { m.inFlight.Add(delta) }

// ObserveIngest records the outcome of one ingest request's lines.
func (m *Metrics) ObserveIngest(r model.IngestResponse) {
	m.events.WithLabelValues("accepted").Add(float64(r.Accepted))
	m.events.WithLabelValues("duplicate").Add(float64(r.Duplicates))
	m.events.WithLabelValues("rejected").Add(float64(len(r.Rejected)))
	m.events.WithLabelValues("soft_fault").Add(float64(r.SoftFaults))
}

// Sample records current totals for rate calculation; call it periodically.
func (m *Metrics) Sample(now time.Time) {
	reqs, events := m.totals()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.samples = append(m.samples, sample{at: now, requests: reqs, events: events})
	if len(m.samples) > maxSamples {
		m.samples = m.samples[len(m.samples)-maxSamples:]
	}
}

// Snapshot summarises the metrics for the health panel.
func (m *Metrics) Snapshot(now time.Time) model.ServiceMetrics {
	fams, _ := m.Registry.Gather() // in-process collectors; an error only means a partial snapshot
	s := model.ServiceMetrics{UptimeSeconds: math.Round(now.Sub(m.start).Seconds())}
	var serverErrors float64
	ingest, reads := map[float64]uint64{}, map[float64]uint64{}
	for _, f := range fams {
		switch f.GetName() {
		case "mes_http_requests_total":
			for _, mt := range f.GetMetric() {
				v := mt.GetCounter().GetValue()
				s.RequestsTotal += int64(v)
				if label(mt, "status") == "5xx" {
					serverErrors += v
				}
			}
		case "mes_http_request_duration_seconds":
			for _, mt := range f.GetMetric() {
				route := label(mt, "route")
				into := reads
				if route == ingestRoute {
					into = ingest
				} else if !strings.HasPrefix(route, "GET /v1/") {
					continue
				}
				for _, b := range mt.GetHistogram().GetBucket() {
					into[b.GetUpperBound()] += b.GetCumulativeCount()
				}
			}
		case "mes_plc_events_total":
			for _, mt := range f.GetMetric() {
				v := int64(mt.GetCounter().GetValue())
				switch label(mt, "result") {
				case "accepted":
					s.Events.Accepted = v
				case "duplicate":
					s.Events.Duplicates = v
				case "rejected":
					s.Events.Rejected = v
				case "soft_fault":
					s.Events.SoftFaults = v
				}
			}
		}
	}
	if s.RequestsTotal > 0 {
		s.ErrorRate = serverErrors / float64(s.RequestsTotal)
	}
	s.IngestLatencyMs = latency(ingest)
	s.ReadLatencyMs = latency(reads)
	s.RequestsPerSecond, s.EventsPerSecond = m.rates(now)
	return s
}

func (m *Metrics) totals() (requests, events float64) {
	fams, _ := m.Registry.Gather() // see Snapshot
	for _, f := range fams {
		for _, mt := range f.GetMetric() {
			switch f.GetName() {
			case "mes_http_requests_total":
				requests += mt.GetCounter().GetValue()
			case "mes_plc_events_total":
				if label(mt, "result") != "soft_fault" { // a soft fault is an attribute of an accepted line
					events += mt.GetCounter().GetValue()
				}
			}
		}
	}
	return requests, events
}

// rates compares the newest sample with the oldest one inside rateWindow.
func (m *Metrics) rates(now time.Time) (reqPerSec, eventsPerSec float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.samples) < 2 {
		return 0, 0
	}
	last := m.samples[len(m.samples)-1]
	first := last
	for _, s := range m.samples {
		if now.Sub(s.at) <= rateWindow {
			first = s
			break
		}
	}
	secs := last.at.Sub(first.at).Seconds()
	if secs <= 0 {
		return 0, 0
	}
	return round2((last.requests - first.requests) / secs), round2((last.events - first.events) / secs)
}

// latency estimates p50/p95/p99 (ms) from cumulative histogram buckets by
// linear interpolation inside the bucket that holds each quantile.
func latency(cum map[float64]uint64) model.Latency {
	bounds := make([]float64, 0, len(cum))
	for b := range cum {
		bounds = append(bounds, b)
	}
	sort.Float64s(bounds)
	if len(bounds) == 0 || cum[bounds[len(bounds)-1]] == 0 {
		return model.Latency{}
	}
	q := func(p float64) float64 {
		total := float64(cum[bounds[len(bounds)-1]])
		rank := p * total
		prevBound, prevCount := 0.0, 0.0
		for _, b := range bounds {
			c := float64(cum[b])
			if c >= rank {
				if math.IsInf(b, 1) {
					return prevBound * 1000
				}
				frac := 0.0
				if c > prevCount {
					frac = (rank - prevCount) / (c - prevCount)
				}
				return round2((prevBound + frac*(b-prevBound)) * 1000)
			}
			prevBound, prevCount = b, c
		}
		return round2(prevBound * 1000)
	}
	return model.Latency{P50: q(0.50), P95: q(0.95), P99: q(0.99)}
}

func label(m *dto.Metric, name string) string {
	for _, l := range m.GetLabel() {
		if l.GetName() == name {
			return l.GetValue()
		}
	}
	return ""
}

func statusClass(status int) string {
	switch {
	case status >= 500:
		return "5xx"
	case status >= 400:
		return "4xx"
	case status >= 300:
		return "3xx"
	}
	return "2xx"
}

func round2(f float64) float64 { return math.Round(f*100) / 100 }
