package backend

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"
)

// newTestRedisStore skips unless REDIS_TEST_ADDR is set, so a plain
// `go test ./...` never needs Redis.
// Verified against redis:8.12.2-alpine3.23
// (sha256:7c001f908c1ff6b7cb87fabf75dce17abea4de0f4a4a1e26d94a43a7c2a4ddb2).
func newTestRedisStore(t *testing.T) *RedisStore {
	t.Helper()
	addr := os.Getenv("REDIS_TEST_ADDR")
	if addr == "" {
		t.Skip("REDIS_TEST_ADDR not set; skipping Redis integration test")
	}
	s := NewRedisStore(addr)
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// uniqueID avoids collisions between runs.
func uniqueID(t *testing.T) string {
	return fmt.Sprintf("it-%d", time.Now().UnixNano())
}

func TestRedisSetThenGet(t *testing.T) {
	s := newTestRedisStore(t)
	id := uniqueID(t)
	ctx := context.Background()

	if err := s.Set(ctx, id, "hello"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	got, err := s.Get(ctx, id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got != "hello" {
		t.Fatalf("Get = %q, want %q", got, "hello")
	}
}

func TestRedisGetMissing(t *testing.T) {
	s := newTestRedisStore(t)
	_, err := s.Get(context.Background(), uniqueID(t))
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get missing err = %v, want ErrNotFound", err)
	}
}

func TestRedisEmptyValue(t *testing.T) {
	s := newTestRedisStore(t)
	id := uniqueID(t)
	ctx := context.Background()

	if err := s.Set(ctx, id, ""); err != nil {
		t.Fatalf("Set empty: %v", err)
	}
	got, err := s.Get(ctx, id)
	if err != nil {
		t.Fatalf("Get empty err = %v, want nil (not ErrNotFound)", err)
	}
	if got != "" {
		t.Fatalf("Get empty = %q, want %q", got, "")
	}
}

func TestRedisOverwrite(t *testing.T) {
	s := newTestRedisStore(t)
	id := uniqueID(t)
	ctx := context.Background()

	if err := s.Set(ctx, id, "first"); err != nil {
		t.Fatalf("Set first: %v", err)
	}
	if err := s.Set(ctx, id, "second"); err != nil {
		t.Fatalf("Set second: %v", err)
	}
	got, err := s.Get(ctx, id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got != "second" {
		t.Fatalf("Get = %q, want %q", got, "second")
	}
}

func TestRedisExpiredContext(t *testing.T) {
	s := newTestRedisStore(t)
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()

	start := time.Now()
	_, err := s.Get(ctx, uniqueID(t))
	if err == nil {
		t.Fatal("Get with expired ctx returned nil error, want non-nil")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Get with expired ctx err = %v, want context.DeadlineExceeded", err)
	}
	if elapsed := time.Since(start); elapsed >= time.Second {
		t.Fatalf("Get with expired ctx took %v, want well under 1s", elapsed)
	}
}
