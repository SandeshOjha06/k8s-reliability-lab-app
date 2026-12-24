package obs

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
)

func TestInstrumentDefault200(t *testing.T) {
	m := New()
	h := m.Instrument("api", "/api/items/{id}", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/items/42", nil)
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("got status %d, want 200", rec.Code)
	}
	if got := testutil.ToFloat64(m.Reqs.WithLabelValues("api", "/api/items/{id}", "GET", "200")); got != 1 {
		t.Fatalf("got counter %v, want 1", got)
	}
}

func TestInstrumentExplicitStatusAndDuplicateWriteHeader(t *testing.T) {
	m := New()
	h := m.Instrument("api", "/api/items/{id}", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		w.WriteHeader(http.StatusBadGateway) // ignored once header is written
	}))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/items/7", nil)
	h.ServeHTTP(rec, req)

	if got := testutil.ToFloat64(m.Reqs.WithLabelValues("api", "/api/items/{id}", "PUT", "201")); got != 1 {
		t.Fatalf("got 201 counter %v, want 1", got)
	}
	if got := testutil.ToFloat64(m.Reqs.WithLabelValues("api", "/api/items/{id}", "PUT", "502")); got != 0 {
		t.Fatalf("got 502 counter %v, want 0", got)
	}
}

func TestInstrumentUsesRoutePatternNotRawPath(t *testing.T) {
	m := New()
	h := m.Instrument("api", "/api/items/{id}", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	for _, path := range []string{"/api/items/1", "/api/items/2", "/api/items/abc"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	}

	if series := testutil.CollectAndCount(m.Reqs); series != 1 {
		t.Fatalf("got %d counter series, want 1", series)
	}
	if got := testutil.ToFloat64(m.Reqs.WithLabelValues("api", "/api/items/{id}", "GET", "200")); got != 3 {
		t.Fatalf("got pattern counter %v, want 3", got)
	}
}

func TestInstrumentPanicRecords500AndRepanics(t *testing.T) {
	m := New()
	h := m.Instrument("backend", "/items/{id}", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("boom")
	}))

	var recovered any
	func() {
		defer func() { recovered = recover() }()
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/items/9", nil))
	}()

	if recovered != "boom" {
		t.Fatalf("expected panic to propagate, got %v", recovered)
	}
	if got := testutil.ToFloat64(m.Reqs.WithLabelValues("backend", "/items/{id}", "GET", "500")); got != 1 {
		t.Fatalf("got 500 counter %v, want 1", got)
	}
}

func TestInstrumentPanicAfterWriteHeaderKeepsOriginalCode(t *testing.T) {
	m := New()
	h := m.Instrument("backend", "/items/{id}", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		panic("late boom")
	}))

	var recovered any
	func() {
		defer func() { recovered = recover() }()
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/items/9", nil))
	}()

	if recovered != "late boom" {
		t.Fatalf("expected panic to propagate, got %v", recovered)
	}
	if got := testutil.ToFloat64(m.Reqs.WithLabelValues("backend", "/items/{id}", "POST", "202")); got != 1 {
		t.Fatalf("got 202 counter %v, want 1", got)
	}
	if got := testutil.ToFloat64(m.Reqs.WithLabelValues("backend", "/items/{id}", "POST", "500")); got != 0 {
		t.Fatalf("got 500 counter %v, want 0", got)
	}
}

func TestMetricsHandlerExposesBucketsAndCollectors(t *testing.T) {
	m := New()
	h := m.Instrument("api", "/api/items/{id}", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/items/1", nil))

	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body, err := io.ReadAll(rec.Result().Body)
	if err != nil {
		t.Fatal(err)
	}
	out := string(body)

	for _, want := range []string{
		`http_requests_total{code="200",method="GET",route="/api/items/{id}",service="api"} 1`,
		`http_request_duration_seconds_bucket{route="/api/items/{id}",service="api",le="0.3"}`,
		`http_request_duration_seconds_count{route="/api/items/{id}",service="api"} 1`,
		`go_goroutines`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("metrics output missing %q", want)
		}
	}
}
