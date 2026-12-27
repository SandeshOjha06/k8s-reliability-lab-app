package backend

import (
	"context"
	"sync"
	"time"
)

// fakeStore is an in-memory Store for tests. Setting err makes every call fail;
// setting delay makes every call wait (or give up when ctx is done).
type fakeStore struct {
	mu    sync.Mutex
	data  map[string]string
	err   error
	delay time.Duration
}

var _ Store = (*fakeStore)(nil) // compile-time check that fakeStore satisfies Store

func newFakeStore() *fakeStore {
	return &fakeStore{data: map[string]string{}}
}

func (f *fakeStore) wait(ctx context.Context) error {
	f.mu.Lock()
	delay := f.delay
	f.mu.Unlock()

	if delay <= 0 {
		return ctx.Err()
	}

	t := time.NewTimer(delay)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (f *fakeStore) Get(ctx context.Context, id string) (string, error) {
	if err := f.wait(ctx); err != nil {
		return "", err
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return "", f.err
	}
	v, ok := f.data[id]
	if !ok {
		return "", ErrNotFound
	}
	return v, nil
}

func (f *fakeStore) Set(ctx context.Context, id, value string) error {
	if err := f.wait(ctx); err != nil {
		return err
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.data[id] = value
	return nil
}
