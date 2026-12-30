package backend

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SandeshOjha06/k8s-reliability-lab-app/internal/obs"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

func TestAdminSlowSetAndClear(t *testing.T) {
	fs := newFakeStore()
	fs.data["x"] = "1"
	srv := NewServer(fs, 500*time.Millisecond, obs.New())
	mainH := srv.Routes()
	adminH := srv.AdminRoutes()

	rec := httptest.NewRecorder()
	adminH.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin/slow?delay=60ms", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /admin/slow status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}

	start := time.Now()
	rec = httptest.NewRecorder()
	mainH.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/items/x", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /items/x status = %d, want 200", rec.Code)
	}
	if elapsed := time.Since(start); elapsed < 55*time.Millisecond {
		t.Fatalf("GET elapsed = %v, want >= 55ms with 60ms delay", elapsed)
	}

	rec = httptest.NewRecorder()
	adminH.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/admin/slow", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE /admin/slow status = %d, want 200", rec.Code)
	}

	start = time.Now()
	rec = httptest.NewRecorder()
	mainH.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/items/x", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /items/x after clear status = %d, want 200", rec.Code)
	}
	if elapsed := time.Since(start); elapsed >= 30*time.Millisecond {
		t.Fatalf("GET after clear elapsed = %v, want < 30ms", elapsed)
	}
}

func TestAdminSlowVisibleInHistogram(t *testing.T) {
	fs := newFakeStore()
	fs.data["x"] = "1"
	srv := NewServer(fs, 500*time.Millisecond, obs.New())
	mainH := srv.Routes()
	adminH := srv.AdminRoutes()

	rec := httptest.NewRecorder()
	adminH.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin/slow?delay=350ms", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /admin/slow status = %d, want 200", rec.Code)
	}

	rec = httptest.NewRecorder()
	mainH.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/items/x", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /items/x status = %d, want 200", rec.Code)
	}

	rec = httptest.NewRecorder()
	mainH.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body, err := io.ReadAll(rec.Result().Body)
	if err != nil {
		t.Fatal(err)
	}
	out := string(body)

	for _, want := range []string{
		`http_request_duration_seconds_bucket{route="/items/{id}",service="backend",le="0.3"} 0`,
		`http_request_duration_seconds_count{route="/items/{id}",service="backend"} 1`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("/metrics missing %q", want)
		}
	}
}

func TestAdminSlowBadDelaysReturn400(t *testing.T) {
	adminH := NewServer(newFakeStore(), 500*time.Millisecond, obs.New()).AdminRoutes()

	for _, target := range []string{
		"/admin/slow?delay=abc",
		"/admin/slow?delay=-1s",
		"/admin/slow?delay=11s",
		"/admin/slow",
	} {
		t.Run(target, func(t *testing.T) {
			rec := httptest.NewRecorder()
			adminH.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, target, nil))
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("POST %s status = %d, want 400", target, rec.Code)
			}
		})
	}
}

func TestAdminSlowClientCancelReturns503(t *testing.T) {
	fs := newFakeStore()
	fs.data["x"] = "1"
	m := obs.New()
	srv := NewServer(fs, 500*time.Millisecond, m)
	mainH := srv.Routes()
	adminH := srv.AdminRoutes()

	rec := httptest.NewRecorder()
	adminH.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin/slow?delay=5s", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /admin/slow status = %d, want 200", rec.Code)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	req := httptest.NewRequest(http.MethodGet, "/items/x", nil).WithContext(ctx)

	start := time.Now()
	rec = httptest.NewRecorder()
	mainH.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("canceled GET status = %d, want 503", rec.Code)
	}
	if elapsed := time.Since(start); elapsed >= time.Second {
		t.Fatalf("canceled GET took %v, want well under 1s", elapsed)
	}
	if got := testutil.ToFloat64(m.Reqs.WithLabelValues("backend", "/items/{id}", "GET", "503")); got != 1 {
		t.Fatalf("GET 503 counter = %v, want 1", got)
	}
}

func TestAdminAllocCapAndFree(t *testing.T) {
	srv := NewServer(newFakeStore(), 500*time.Millisecond, obs.New())
	adminH := srv.AdminRoutes()

	rec := httptest.NewRecorder()
	adminH.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin/alloc?mb=1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("alloc 1 MiB status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if got := testutil.ToFloat64(srv.admin.allocGauge); got != 1048576 {
		t.Fatalf("alloc gauge = %v, want 1048576", got)
	}

	// Passing the 256 MiB cap (1 MiB held + 256 MiB requested) must fail without changing the gauge.
	rec = httptest.NewRecorder()
	adminH.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin/alloc?mb=256", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("over-cap alloc status = %d, want 400", rec.Code)
	}
	if got := testutil.ToFloat64(srv.admin.allocGauge); got != 1048576 {
		t.Fatalf("alloc gauge changed after failed alloc: got %v, want 1048576", got)
	}

	rec = httptest.NewRecorder()
	adminH.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin/free", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("free status = %d, want 200", rec.Code)
	}
	if got := testutil.ToFloat64(srv.admin.allocGauge); got != 0 {
		t.Fatalf("alloc gauge after free = %v, want 0", got)
	}
}

func TestAdminAllocFreeConcurrentGaugeMatchesHeldBytes(t *testing.T) {
	srv := NewServer(newFakeStore(), 500*time.Millisecond, obs.New())
	srv.admin.maxAlloc = 4 << 20 // 4 MiB cap so concurrent allocs contend quickly
	adminH := srv.AdminRoutes()

	const (
		allocWorkers = 12
		freeWorkers  = 6
		iters        = 20
	)

	var wg sync.WaitGroup
	for i := 0; i < allocWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < iters; j++ {
				rec := httptest.NewRecorder()
				adminH.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin/alloc?mb=1", nil))
			}
		}()
	}
	for i := 0; i < freeWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < iters; j++ {
				rec := httptest.NewRecorder()
				adminH.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/admin/free", nil))
			}
		}()
	}
	wg.Wait()

	srv.admin.mu.Lock()
	want := float64(srv.admin.heldBytes)
	got := testutil.ToFloat64(srv.admin.allocGauge)
	srv.admin.mu.Unlock()

	if got != want {
		t.Fatalf("alloc gauge = %v, want %v (heldBytes)", got, want)
	}
}

func TestMainRoutesDoNotExposeAdmin(t *testing.T) {
	mainH := NewServer(newFakeStore(), 500*time.Millisecond, obs.New()).Routes()

	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/admin/slow?delay=100ms"},
		{http.MethodDelete, "/admin/slow"},
		{http.MethodPost, "/admin/alloc?mb=1"},
		{http.MethodPost, "/admin/free"},
	} {
		rec := httptest.NewRecorder()
		mainH.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s %s on main Routes() status = %d, want 404 or 405", tc.method, tc.path, rec.Code)
		}
	}
}
