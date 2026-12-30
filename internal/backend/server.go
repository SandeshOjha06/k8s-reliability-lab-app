package backend

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/SandeshOjha06/k8s-reliability-lab-app/internal/obs"
	"github.com/SandeshOjha06/k8s-reliability-lab-app/internal/validate"
)

type Server struct {
	store   Store
	timeout time.Duration // per-request deadline for store calls
	metrics *obs.Metrics
	admin   *admin
}

func NewServer(store Store, timeout time.Duration, m *obs.Metrics) *Server {
	return &Server{
		store:   store,
		timeout: timeout,
		metrics: m,
		admin:   newAdmin(m.Registry),
	}
}

type itemBody struct {
	Value *string `json:"value"`
}
type itemResp struct {
	ID    string `json:"id"`
	Value string `json:"value"`
}

// Routes registers /items (instrumented, with admin.slow inside Instrument)
// and the probe and metrics routes (not instrumented).
func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /items/{id}", s.metrics.Instrument("backend", "/items/{id}", s.admin.slow(http.HandlerFunc(s.getItem))))
	mux.Handle("PUT /items/{id}", s.metrics.Instrument("backend", "/items/{id}", s.admin.slow(http.HandlerFunc(s.putItem))))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.Handle("GET /metrics", s.metrics.Handler())
	return mux
}

// AdminRoutes returns the admin routes, intended to be served on a loopback listener.
func (s *Server) AdminRoutes() http.Handler {
	return s.admin.Routes()
}

func (s *Server) getItem(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validate.ID(id) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid id"})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), s.timeout)
	defer cancel()

	val, err := s.store.Get(ctx, id)
	if errors.Is(err, ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "store unavailable"})
		return
	}

	writeJSON(w, http.StatusOK, itemResp{ID: id, Value: val})
}

func (s *Server) putItem(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validate.ID(id) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid id"})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	var body itemBody
	if err := dec.Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body"})
		return
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body"})
		return
	}
	if body.Value == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing value"})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), s.timeout)
	defer cancel()

	if err := s.store.Set(ctx, id, *body.Value); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "store unavailable"})
		return
	}

	writeJSON(w, http.StatusOK, itemResp{ID: id, Value: *body.Value})
}

// writeJSON sets Content-Type, writes the status and encodes v.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
