// Package observability exports bounded, nonidentifying operational metrics.
package observability

import (
	"context"
	"database/sql"
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type Metrics struct {
	Registry *prometheus.Registry
	skills   *prometheus.CounterVec
	duration *prometheus.HistogramVec
}

func New(pool *sql.DB) *Metrics {
	m := &Metrics{Registry: prometheus.NewRegistry(),
		skills:   prometheus.NewCounterVec(prometheus.CounterOpts{Name: "skill_invocations_total", Help: "Skill attempts by bounded name and status."}, []string{"skill", "status"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "http_request_duration_seconds", Help: "API latency by route and status.", Buckets: []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2, 5, 10, 30, 60}}, []string{"route", "status"}),
	}
	m.Registry.MustRegister(m.skills, m.duration)
	for _, skill := range []string{"solve-guide", "assignment-grading", "mistake-explain"} {
		for _, status := range []string{"ok", "error"} {
			m.skills.WithLabelValues(skill, status).Add(0)
		}
	}
	m.Registry.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "grading_queue_depth", Help: "Pending or running grading jobs; -1 means database unavailable."}, func() float64 {
		if pool == nil {
			return -1
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		var n int
		if err := pool.QueryRowContext(ctx, "SELECT COUNT(*) FROM jobs WHERE status IN ('pending','running')").Scan(&n); err != nil {
			return -1
		}
		return float64(n)
	}))
	return m
}

func (m *Metrics) Skill(name string, err error) {
	if m == nil {
		return
	}
	status := "ok"
	if err != nil {
		status = "error"
	}
	m.skills.WithLabelValues(name, status).Inc()
}

func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.Registry, promhttp.HandlerOpts{})
}

type writer struct {
	http.ResponseWriter
	status int
}

func (w *writer) WriteHeader(status int) { w.status = status; w.ResponseWriter.WriteHeader(status) }
func (w *writer) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}
func (w *writer) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (m *Metrics) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		sw := &writer{ResponseWriter: w, status: 200}
		next.ServeHTTP(sw, r)
		if r.URL.Path == "/metrics" {
			return
		}
		route := r.Pattern
		if route == "" {
			route = "unmatched"
		}
		m.duration.WithLabelValues(route, strconv.Itoa(sw.status)).Observe(time.Since(started).Seconds())
	})
}
