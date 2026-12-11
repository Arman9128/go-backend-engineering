package main

import (
	"slices"
	"sync"
	"time"
)

// metrics collects what one step measures. Conflicts (409) are expected
// when teammates move the same column at once and are not failures.
type metrics struct {
	mu        sync.Mutex
	latencies map[string][]time.Duration
	delivery  []time.Duration
	requests  int
	failures  int
	conflicts int
	shed      int
	dropped   int
	lastError string
}

func newMetrics() *metrics {
	return &metrics{latencies: make(map[string][]time.Duration)}
}

func (m *metrics) request(op string, took time.Duration, failed, conflict bool, reason string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.requests++
	m.latencies[op] = append(m.latencies[op], took)
	if failed {
		m.failures++
		m.lastError = reason
	}
	if conflict {
		m.conflicts++
	}
}

func (m *metrics) delivered(took time.Duration) {
	m.mu.Lock()
	m.delivery = append(m.delivery, took)
	m.mu.Unlock()
}

// shedOne counts a request the server turned away with 503 to protect
// itself; it is neither a success nor a crash.
func (m *metrics) shedOne(op string, took time.Duration) {
	m.mu.Lock()
	m.requests++
	m.shed++
	m.latencies[op] = append(m.latencies[op], took)
	m.mu.Unlock()
}

// disconnected counts a WebSocket that closed during the step.
func (m *metrics) disconnected(reason string) {
	m.mu.Lock()
	m.dropped++
	m.lastError = reason
	m.mu.Unlock()
}

// percentile returns the p-th percentile, 0 < p <= 100, of sorted values.
func percentile(sorted []time.Duration, p float64) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	index := int(float64(len(sorted))*p/100+0.5) - 1
	return sorted[max(0, min(index, len(sorted)-1))]
}

type latencySummary struct {
	Count int           `json:"count"`
	P50   time.Duration `json:"p50_ns"`
	P95   time.Duration `json:"p95_ns"`
	P99   time.Duration `json:"p99_ns"`
}

func summarize(values []time.Duration) latencySummary {
	sorted := slices.Clone(values)
	slices.Sort(sorted)
	return latencySummary{
		Count: len(sorted),
		P50:   percentile(sorted, 50),
		P95:   percentile(sorted, 95),
		P99:   percentile(sorted, 99),
	}
}

type snapshot struct {
	HTTP       latencySummary            `json:"http"`
	ByOp       map[string]latencySummary `json:"by_op"`
	Delivery   latencySummary            `json:"ws_delivery"`
	Requests   int                       `json:"requests"`
	Failures   int                       `json:"failures"`
	Conflicts  int                       `json:"conflicts"`
	Shed       int                       `json:"shed"`
	Dropped    int                       `json:"ws_dropped"`
	ErrorShare float64                   `json:"error_share"`
	LastError  string                    `json:"last_error,omitempty"`
}

func (m *metrics) snapshot() snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()

	var all []time.Duration
	byOp := make(map[string]latencySummary, len(m.latencies))
	for op, values := range m.latencies {
		all = append(all, values...)
		byOp[op] = summarize(values)
	}
	s := snapshot{
		HTTP:      summarize(all),
		ByOp:      byOp,
		Delivery:  summarize(m.delivery),
		Requests:  m.requests,
		Failures:  m.failures,
		Conflicts: m.conflicts,
		Shed:      m.shed,
		Dropped:   m.dropped,
		LastError: m.lastError,
	}
	if m.requests > 0 {
		s.ErrorShare = float64(m.failures+m.dropped) / float64(m.requests)
	}
	return s
}
