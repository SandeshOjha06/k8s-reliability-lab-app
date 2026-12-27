package backend

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestFakeSetThenGet(t *testing.T) {
	fs := newFakeStore()
	if err := fs.Set(context.Background(), "a", "hello"); err != nil {
		t.Fatalf("Set returned unexpected error: %v", err)
	}
	got, err := fs.Get(context.Background(), "a")
	if err != nil {
		t.Fatalf("Get returned unexpected error: %v", err)
	}
	if got != "hello" {
		t.Fatalf("Get got %q, want %q", got, "hello")
	}
}

func TestFakeGetMissing(t *testing.T) {
	fs := newFakeStore()
	_, err := fs.Get(context.Background(), "a")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get got err %v, want ErrNotFound", err)
	}
}

func TestFakeGetHonoursContext(t *testing.T) {
	fs := newFakeStore()
	fs.delay = 5 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := fs.Get(ctx, "a")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Get got err %v, want context.DeadlineExceeded", err)
	}
	if elapsed := time.Since(start); elapsed >= time.Second {
		t.Fatalf("Get took %v, want well under 1s", elapsed)
	}
}

func TestFakeInjectedError(t *testing.T) {
	fs := newFakeStore()
	want := errors.New("boom")
	fs.err = want

	if _, err := fs.Get(context.Background(), "a"); !errors.Is(err, want) {
		t.Fatalf("Get got err %v, want %v", err, want)
	}
	if err := fs.Set(context.Background(), "a", "hello"); !errors.Is(err, want) {
		t.Fatalf("Set got err %v, want %v", err, want)
	}
}
