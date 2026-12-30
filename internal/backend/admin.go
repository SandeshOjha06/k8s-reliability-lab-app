package backend

import (
	"net/http"
	"runtime/debug"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

const (
	maxAllocBytes = 256 << 20
	maxSlowDelay  = 10 * time.Second
)

type admin struct {
	delayNs atomic.Int64 // read on every /items request

	mu        sync.Mutex
	held      [][]byte
	heldBytes int64
	maxAlloc  int64

	delayGauge prometheus.Gauge
	allocGauge prometheus.Gauge
}

func newAdmin(reg prometheus.Registerer) *admin {
	delayGauge := prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "backend_injected_delay_seconds",
		Help: "Artificial delay injected into /items requests, in seconds.",
	})
	allocGauge := prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "backend_allocated_bytes",
		Help: "Total bytes currently held by /admin/alloc.",
	})
	reg.MustRegister(delayGauge, allocGauge)

	return &admin{
		maxAlloc:   maxAllocBytes,
		delayGauge: delayGauge,
		allocGauge: allocGauge,
	}
}

// Routes returns only the admin routes. main serves them on a loopback listener.
func (a *admin) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /admin/slow", a.setSlow)
	mux.HandleFunc("DELETE /admin/slow", a.clearSlow)
	mux.HandleFunc("POST /admin/alloc", a.alloc)
	mux.HandleFunc("POST /admin/free", a.free)
	return mux
}

func (a *admin) setSlow(w http.ResponseWriter, r *http.Request) {
	raw := r.URL.Query().Get("delay")
	if raw == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing delay"})
		return
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d < 0 || d > maxSlowDelay {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid delay"})
		return
	}
	a.delayNs.Store(int64(d))
	a.delayGauge.Set(d.Seconds())
	writeJSON(w, http.StatusOK, map[string]string{"delay": d.String()})
}

func (a *admin) clearSlow(w http.ResponseWriter, _ *http.Request) {
	a.delayNs.Store(0)
	a.delayGauge.Set(0)
	writeJSON(w, http.StatusOK, map[string]string{"delay": "0s"})
}

func (a *admin) alloc(w http.ResponseWriter, r *http.Request) {
	mb, err := strconv.Atoi(r.URL.Query().Get("mb"))
	if err != nil || mb <= 0 || int64(mb) > a.maxAlloc>>20 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid mb"})
		return
	}
	n := int64(mb) << 20

	a.mu.Lock()
	if a.heldBytes+n > a.maxAlloc {
		a.mu.Unlock()
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "allocation exceeds cap"})
		return
	}
	buf := make([]byte, n)
	for i := 0; i < len(buf); i += 4096 {
		buf[i] = 1
	}
	a.held = append(a.held, buf)
	a.heldBytes += n
	total := a.heldBytes
	a.allocGauge.Set(float64(total))
	a.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]int64{"allocated_bytes": total})
}

func (a *admin) free(w http.ResponseWriter, _ *http.Request) {
	a.mu.Lock()
	a.held = nil
	a.heldBytes = 0
	a.allocGauge.Set(0)
	a.mu.Unlock()

	debug.FreeOSMemory()
	writeJSON(w, http.StatusOK, map[string]int64{"allocated_bytes": 0})
}

// slow wraps next; in Server.Routes it sits INSIDE Instrument.
func (a *admin) slow(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if d := time.Duration(a.delayNs.Load()); d > 0 {
			t := time.NewTimer(d)
			select {
			case <-t.C:
			case <-r.Context().Done():
				t.Stop()
				writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "request canceled"})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
