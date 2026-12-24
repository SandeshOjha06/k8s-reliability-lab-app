// Package obs provides HTTP Prometheus instrumentation, the /metrics handler,
// and graceful shutdown helpers shared by api and backend.
package obs

import (
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// DurationBuckets includes 0.3s to match the 300ms latency SLI in design §9.2.
var DurationBuckets = []float64{.005, .01, .025, .05, .1, .2, .3, .5, 1, 2.5}

// Metrics holds HTTP instrumentation metrics bound to a dedicated Prometheus
// registry so tests can construct isolated instances without global state.
type Metrics struct {
	Registry *prometheus.Registry
	Reqs     *prometheus.CounterVec
	Dur      *prometheus.HistogramVec
}

// New creates a Metrics instance with its own Prometheus registry, including
// default Go runtime and process collectors.
func New() *Metrics {
	reg := prometheus.NewRegistry()
	reg.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
	)

	reqs := prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "http_requests_total",
			Help: "HTTP requests.",
		},
		[]string{"service", "route", "method", "code"},
	)
	dur := prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "http_request_duration_seconds",
			Help:    "Request latency.",
			Buckets: DurationBuckets,
		},
		[]string{"service", "route"},
	)
	reg.MustRegister(reqs, dur)

	return &Metrics{
		Registry: reg,
		Reqs:     reqs,
		Dur:      dur,
	}
}

// statusRecorder wraps http.ResponseWriter to capture the response status code.
type statusRecorder struct {
	http.ResponseWriter
	code        int
	wroteHeader bool
}

func (r *statusRecorder) WriteHeader(c int) {
	if r.wroteHeader {
		return
	}
	r.code = c
	r.wroteHeader = true
	r.ResponseWriter.WriteHeader(c)
}

func (r *statusRecorder) Write(p []byte) (int, error) {
	if !r.wroteHeader {
		r.wroteHeader = true
	}
	return r.ResponseWriter.Write(p)
}

// Unwrap allows http.ResponseController to access the underlying ResponseWriter.
func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

// Instrument wraps next to record http_requests_total and
// http_request_duration_seconds.
//
// Pass the route pattern (e.g. "/api/items/{id}"), never r.URL.Path, so label
// cardinality stays bounded. Do NOT wrap /healthz, /readyz, or /metrics.
//
// If next panics before writing a response header, the request is counted as
// HTTP 500 and the panic is re-panicked so net/http can handle and log it.
func (m *Metrics) Instrument(service, route string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, code: http.StatusOK}
		record := func() {
			m.Reqs.WithLabelValues(service, route, r.Method, strconv.Itoa(rec.code)).Inc()
			m.Dur.WithLabelValues(service, route).Observe(time.Since(start).Seconds())
		}
		defer func() {
			if p := recover(); p != nil {
				if !rec.wroteHeader {
					rec.code = http.StatusInternalServerError
				}
				record()
				panic(p)
			}
		}()

		next.ServeHTTP(rec, r)
		record()
	})
}

// Handler returns an HTTP handler serving Prometheus metrics for this registry.
// Register it on /metrics without Instrument.
func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.Registry, promhttp.HandlerOpts{})
}
