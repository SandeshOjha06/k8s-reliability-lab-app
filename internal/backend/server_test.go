package backend

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/SandeshOjha06/k8s-reliability-lab-app/internal/obs"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

func TestPutAndGetItem(t *testing.T) {
	fs := newFakeStore()
	m := obs.New()
	h := NewServer(fs, 500*time.Millisecond, m).Routes()

	putRec := httptest.NewRecorder()
	h.ServeHTTP(putRec, httptest.NewRequest(http.MethodPut, "/items/item-1", strings.NewReader(`{"value":"hello"}`)))
	if putRec.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, want 200; body=%s", putRec.Code, putRec.Body.String())
	}
	if ct := putRec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("PUT Content-Type = %q, want application/json", ct)
	}
	var putResp itemResp
	if err := json.Unmarshal(putRec.Body.Bytes(), &putResp); err != nil {
		t.Fatalf("PUT decode: %v", err)
	}
	if putResp.ID != "item-1" || putResp.Value != "hello" {
		t.Fatalf("PUT resp = %+v, want {ID:item-1 Value:hello}", putResp)
	}

	getRec := httptest.NewRecorder()
	h.ServeHTTP(getRec, httptest.NewRequest(http.MethodGet, "/items/item-1", nil))
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET status = %d, want 200; body=%s", getRec.Code, getRec.Body.String())
	}
	if ct := getRec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("GET Content-Type = %q, want application/json", ct)
	}
	var getResp itemResp
	if err := json.Unmarshal(getRec.Body.Bytes(), &getResp); err != nil {
		t.Fatalf("GET decode: %v", err)
	}
	if getResp.ID != "item-1" || getResp.Value != "hello" {
		t.Fatalf("GET resp = %+v, want {ID:item-1 Value:hello}", getResp)
	}
}

func TestGetMissingReturns404(t *testing.T) {
	h := NewServer(newFakeStore(), 500*time.Millisecond, obs.New()).Routes()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/items/missing", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET missing status = %d, want 404", rec.Code)
	}
}

func TestInvalidIDReturns400(t *testing.T) {
	h := NewServer(newFakeStore(), 500*time.Millisecond, obs.New()).Routes()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/items/bad.id", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("GET invalid id status = %d, want 400", rec.Code)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/items/bad.id", strings.NewReader(`{"value":"x"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("PUT invalid id status = %d, want 400", rec.Code)
	}
}

func TestPutInvalidBodiesReturn400(t *testing.T) {
	h := NewServer(newFakeStore(), 500*time.Millisecond, obs.New()).Routes()

	tests := []struct {
		name string
		body string
	}{
		{name: "empty body", body: ``},
		{name: "missing value", body: `{}`},
		{name: "null value", body: `{"value":null}`},
		{name: "malformed json", body: `{`},
		{name: "unknown field", body: `{"value":"ok","extra":1}`},
		{name: "trailing data", body: `{"value":"ok"}{"value":"x"}`},
		{name: "over 1024 bytes", body: `{"value":"` + strings.Repeat("a", 1025) + `"}`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/items/ok-1", strings.NewReader(tc.body)))
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestPutBodySizeBoundary(t *testing.T) {
	h := NewServer(newFakeStore(), 500*time.Millisecond, obs.New()).Routes()

	const overhead = len(`{"value":""}`) // 12 bytes
	exact := `{"value":"` + strings.Repeat("a", 1024-overhead) + `"}`
	if len(exact) != 1024 {
		t.Fatalf("test bug: exact body len = %d, want 1024", len(exact))
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/items/ok-1", strings.NewReader(exact)))
	if rec.Code != http.StatusOK {
		t.Fatalf("1024-byte body status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}

	oneOver := `{"value":"` + strings.Repeat("a", 1025-overhead) + `"}`
	if len(oneOver) != 1025 {
		t.Fatalf("test bug: oneOver body len = %d, want 1025", len(oneOver))
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/items/ok-1", strings.NewReader(oneOver)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("1025-byte body status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
}

func TestMethodNotAllowedReturns405(t *testing.T) {
	h := NewServer(newFakeStore(), 500*time.Millisecond, obs.New()).Routes()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/items/a", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("DELETE /items/a status = %d, want 405", rec.Code)
	}
}

func TestStoreErrorReturns503(t *testing.T) {
	fs := newFakeStore()
	fs.err = errors.New("redis down")
	m := obs.New()
	h := NewServer(fs, 500*time.Millisecond, m).Routes()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/items/a", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET store error status = %d, want 503", rec.Code)
	}
	if got := testutil.ToFloat64(m.Reqs.WithLabelValues("backend", "/items/{id}", "GET", "503")); got != 1 {
		t.Fatalf("GET 503 counter = %v, want 1", got)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/items/a", strings.NewReader(`{"value":"x"}`)))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("PUT store error status = %d, want 503", rec.Code)
	}
	if got := testutil.ToFloat64(m.Reqs.WithLabelValues("backend", "/items/{id}", "PUT", "503")); got != 1 {
		t.Fatalf("PUT 503 counter = %v, want 1", got)
	}
}

func TestStoreTimeoutReturns503(t *testing.T) {
	fs := newFakeStore()
	fs.delay = 2 * time.Second
	h := NewServer(fs, 20*time.Millisecond, obs.New()).Routes()

	start := time.Now()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/items/a", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET store timeout status = %d, want 503", rec.Code)
	}
	if elapsed := time.Since(start); elapsed >= time.Second {
		t.Fatalf("GET timeout took %v, want well under 1s", elapsed)
	}

	start = time.Now()
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/items/a", strings.NewReader(`{"value":"x"}`)))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("PUT store timeout status = %d, want 503", rec.Code)
	}
	if elapsed := time.Since(start); elapsed >= time.Second {
		t.Fatalf("PUT timeout took %v, want well under 1s", elapsed)
	}
}

func TestProbesAndMetricsNotInstrumented(t *testing.T) {
	m := obs.New()
	h := NewServer(newFakeStore(), 500*time.Millisecond, m).Routes()

	for _, path := range []string{"/healthz", "/readyz", "/metrics"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d, want 200", path, rec.Code)
		}
	}

	if got := testutil.CollectAndCount(m.Reqs); got != 0 {
		t.Fatalf("expected 0 instrumented series for probes/metrics, got %d", got)
	}
}

func TestItemRoutesInstrumentedWithPattern(t *testing.T) {
	fs := newFakeStore()
	fs.data["id1"] = "v1"
	fs.data["id2"] = "v2"
	fs.data["id3"] = "v3"
	m := obs.New()
	h := NewServer(fs, 500*time.Millisecond, m).Routes()

	for _, path := range []string{"/items/id1", "/items/id2", "/items/id3"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", path, rec.Code)
		}
	}

	if series := testutil.CollectAndCount(m.Reqs); series != 1 {
		t.Fatalf("got %d counter series, want 1", series)
	}
	if got := testutil.ToFloat64(m.Reqs.WithLabelValues("backend", "/items/{id}", "GET", "200")); got != 3 {
		t.Fatalf("got pattern counter %v, want 3", got)
	}
}
