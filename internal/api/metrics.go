package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

var latencyBucketBounds = [11]float64{
	0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10,
}

type opLatency struct {
	buckets [len(latencyBucketBounds)]atomic.Uint64
	count   atomic.Uint64
	sumNs   atomic.Uint64
}

type apiMetrics struct {
	opMu sync.RWMutex
	ops  map[string]*opLatency

	rateLimitAuthIP       atomic.Uint64
	rateLimitAuthAccount  atomic.Uint64
	rateLimitUploadIP     atomic.Uint64
	rateLimitUploadPerson atomic.Uint64

	uploadPresigned atomic.Uint64
	uploadCompleted atomic.Uint64
	uploadRejected  atomic.Uint64
	uploadFailed    atomic.Uint64

	importParseOK    atomic.Uint64
	importParseErr   atomic.Uint64
	importExecuteOK  atomic.Uint64
	importExecuteErr atomic.Uint64
}

func newAPIMetrics() *apiMetrics {
	return &apiMetrics{
		ops: make(map[string]*opLatency, 128),
	}
}

func (m *apiMetrics) observeOperation(operationID string, d time.Duration) {
	if m == nil || operationID == "" {
		return
	}
	secs := max(d.Seconds(), 0)
	ns := uint64(max(d.Nanoseconds(), 0))

	m.opMu.RLock()
	stat, ok := m.ops[operationID]
	m.opMu.RUnlock()
	if !ok {
		m.opMu.Lock()
		stat, ok = m.ops[operationID]
		if !ok {
			stat = &opLatency{}
			m.ops[operationID] = stat
		}
		m.opMu.Unlock()
	}

	for i, bound := range latencyBucketBounds {
		if secs <= bound {
			stat.buckets[i].Add(1)
		}
	}
	stat.count.Add(1)
	stat.sumNs.Add(ns)
}

func (m *apiMetrics) incRateLimit(scope string) {
	if m == nil {
		return
	}
	switch scope {
	case "auth":
		m.rateLimitAuthIP.Add(1)
	case "auth_account":
		m.rateLimitAuthAccount.Add(1)
	case "upload":
		m.rateLimitUploadIP.Add(1)
	case "upload_person":
		m.rateLimitUploadPerson.Add(1)
	}
}

func (m *apiMetrics) incUpload(result string) {
	if m == nil {
		return
	}
	switch result {
	case "presigned":
		m.uploadPresigned.Add(1)
	case "completed":
		m.uploadCompleted.Add(1)
	case "rejected":
		m.uploadRejected.Add(1)
	case "failed":
		m.uploadFailed.Add(1)
	}
}

func (m *apiMetrics) incImport(operation, result string) {
	if m == nil {
		return
	}
	switch {
	case operation == "parse" && result == "success":
		m.importParseOK.Add(1)
	case operation == "parse" && result == "error":
		m.importParseErr.Add(1)
	case operation == "commit" && result == "success":
		m.importExecuteOK.Add(1)
	case operation == "commit" && result == "error":
		m.importExecuteErr.Add(1)
	}
}

func (m *apiMetrics) handler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeJSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Method not allowed")
			return
		}

		var b strings.Builder
		b.Grow(4096)

		b.WriteString("# HELP elearn_http_operation_duration_seconds OpenAPI operation request duration histogram.\n")
		b.WriteString("# TYPE elearn_http_operation_duration_seconds histogram\n")
		m.opMu.RLock()
		opNames := make([]string, 0, len(m.ops))
		for name := range m.ops {
			opNames = append(opNames, name)
		}
		slices.Sort(opNames)
		for _, opID := range opNames {
			stat := m.ops[opID]
			escapedOp := escapePromLabel(opID)
			for i, bound := range latencyBucketBounds {
				fmt.Fprintf(&b, "elearn_http_operation_duration_seconds_bucket{operation_id=\"%s\",le=%q} %d\n",
					escapedOp, strconv.FormatFloat(bound, 'g', -1, 64), stat.buckets[i].Load())
			}
			totalCount := stat.count.Load()
			fmt.Fprintf(&b, "elearn_http_operation_duration_seconds_bucket{operation_id=\"%s\",le=\"+Inf\"} %d\n", escapedOp, totalCount)
			fmt.Fprintf(&b, "elearn_http_operation_duration_seconds_sum{operation_id=\"%s\"} %.6f\n", escapedOp, float64(stat.sumNs.Load())/1e9)
			fmt.Fprintf(&b, "elearn_http_operation_duration_seconds_count{operation_id=\"%s\"} %d\n", escapedOp, totalCount)
		}
		m.opMu.RUnlock()

		b.WriteString("# HELP elearn_rate_limit_hits_total Requests rejected by rate limiters.\n")
		b.WriteString("# TYPE elearn_rate_limit_hits_total counter\n")
		fmt.Fprintf(&b, "elearn_rate_limit_hits_total{scope=\"auth\"} %d\n", m.rateLimitAuthIP.Load())
		fmt.Fprintf(&b, "elearn_rate_limit_hits_total{scope=\"auth_account\"} %d\n", m.rateLimitAuthAccount.Load())
		fmt.Fprintf(&b, "elearn_rate_limit_hits_total{scope=\"upload\"} %d\n", m.rateLimitUploadIP.Load())
		fmt.Fprintf(&b, "elearn_rate_limit_hits_total{scope=\"upload_person\"} %d\n", m.rateLimitUploadPerson.Load())

		b.WriteString("# HELP elearn_upload_events_total File upload lifecycle outcomes.\n")
		b.WriteString("# TYPE elearn_upload_events_total counter\n")
		fmt.Fprintf(&b, "elearn_upload_events_total{result=\"presigned\"} %d\n", m.uploadPresigned.Load())
		fmt.Fprintf(&b, "elearn_upload_events_total{result=\"completed\"} %d\n", m.uploadCompleted.Load())
		fmt.Fprintf(&b, "elearn_upload_events_total{result=\"rejected\"} %d\n", m.uploadRejected.Load())
		fmt.Fprintf(&b, "elearn_upload_events_total{result=\"failed\"} %d\n", m.uploadFailed.Load())

		b.WriteString("# HELP elearn_import_events_total Spreadsheet/CSV import operation outcomes.\n")
		b.WriteString("# TYPE elearn_import_events_total counter\n")
		fmt.Fprintf(&b, "elearn_import_events_total{operation=\"parse\",result=\"success\"} %d\n", m.importParseOK.Load())
		fmt.Fprintf(&b, "elearn_import_events_total{operation=\"parse\",result=\"error\"} %d\n", m.importParseErr.Load())
		fmt.Fprintf(&b, "elearn_import_events_total{operation=\"commit\",result=\"success\"} %d\n", m.importExecuteOK.Load())
		fmt.Fprintf(&b, "elearn_import_events_total{operation=\"commit\",result=\"error\"} %d\n", m.importExecuteErr.Load())

		if pool != nil {
			st := pool.Stat()
			b.WriteString("# HELP elearn_pgxpool_acquired_conns Currently acquired PostgreSQL connections.\n")
			b.WriteString("# TYPE elearn_pgxpool_acquired_conns gauge\n")
			fmt.Fprintf(&b, "elearn_pgxpool_acquired_conns %d\n", st.AcquiredConns())
			b.WriteString("# HELP elearn_pgxpool_idle_conns Currently idle PostgreSQL connections.\n")
			b.WriteString("# TYPE elearn_pgxpool_idle_conns gauge\n")
			fmt.Fprintf(&b, "elearn_pgxpool_idle_conns %d\n", st.IdleConns())
			b.WriteString("# HELP elearn_pgxpool_total_conns Total open PostgreSQL connections.\n")
			b.WriteString("# TYPE elearn_pgxpool_total_conns gauge\n")
			fmt.Fprintf(&b, "elearn_pgxpool_total_conns %d\n", st.TotalConns())
			b.WriteString("# HELP elearn_pgxpool_max_conns Configured maximum PostgreSQL connections.\n")
			b.WriteString("# TYPE elearn_pgxpool_max_conns gauge\n")
			fmt.Fprintf(&b, "elearn_pgxpool_max_conns %d\n", st.MaxConns())
			b.WriteString("# HELP elearn_pgxpool_acquire_count_total Cumulative pool connection acquisitions.\n")
			b.WriteString("# TYPE elearn_pgxpool_acquire_count_total counter\n")
			fmt.Fprintf(&b, "elearn_pgxpool_acquire_count_total %d\n", st.AcquireCount())
			b.WriteString("# HELP elearn_pgxpool_empty_acquire_count_total Pool acquisitions that waited for a connection.\n")
			b.WriteString("# TYPE elearn_pgxpool_empty_acquire_count_total counter\n")
			fmt.Fprintf(&b, "elearn_pgxpool_empty_acquire_count_total %d\n", st.EmptyAcquireCount())
			b.WriteString("# HELP elearn_pgxpool_canceled_acquire_count_total Pool acquisitions canceled before completion.\n")
			b.WriteString("# TYPE elearn_pgxpool_canceled_acquire_count_total counter\n")
			fmt.Fprintf(&b, "elearn_pgxpool_canceled_acquire_count_total %d\n", st.CanceledAcquireCount())
			b.WriteString("# HELP elearn_pgxpool_new_conns_count_total Cumulative new PostgreSQL connections opened.\n")
			b.WriteString("# TYPE elearn_pgxpool_new_conns_count_total counter\n")
			fmt.Fprintf(&b, "elearn_pgxpool_new_conns_count_total %d\n", st.NewConnsCount())
		}

		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			if _, err := w.Write([]byte(b.String())); err != nil {
				slog.Warn("write metrics response", "error", err)
			}
		}
	}
}

func escapePromLabel(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	s = strings.ReplaceAll(s, "\n", `\n`)
	return s
}
