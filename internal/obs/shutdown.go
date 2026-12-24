package obs

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

// Run starts srv on srv.Addr and blocks until it fails or the process receives
// SIGINT or SIGTERM, then gracefully shuts it down with shutdownTimeout.
//
// Note: in Kubernetes, EndpointSlice/Endpoints removal races with SIGTERM, so
// new connections can still arrive briefly after SIGTERM. Pair this with a
// preStop sleep (or a post-SIGTERM delay before Shutdown, optionally flipping
// /readyz false) and ensure terminationGracePeriodSeconds exceeds that delay
// plus shutdownTimeout.
func Run(srv *http.Server, shutdownTimeout time.Duration) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return RunWithContext(ctx, srv, shutdownTimeout)
}

// RunWithContext listens on srv.Addr, serves requests, and shuts down
// gracefully when ctx is cancelled. It returns an error immediately if srv.Addr
// is empty, and nil on a clean shutdown.
func RunWithContext(ctx context.Context, srv *http.Server, shutdownTimeout time.Duration) error {
	if srv.Addr == "" {
		return errors.New("server Addr must not be empty")
	}
	ln, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		return err
	}
	return Serve(ctx, ln, srv, shutdownTimeout)
}

// Serve serves srv on ln until it fails or ctx is cancelled, then gracefully
// shuts it down with shutdownTimeout. If Shutdown fails or times out, Close is
// called to force remaining connections closed.
func Serve(ctx context.Context, ln net.Listener, srv *http.Server, shutdownTimeout time.Duration) error {
	errCh := make(chan error, 1)
	go func() {
		err := srv.Serve(ln)
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		_ = srv.Close()
		<-errCh
		return fmt.Errorf("graceful shutdown: %w", err)
	}
	return <-errCh
}
