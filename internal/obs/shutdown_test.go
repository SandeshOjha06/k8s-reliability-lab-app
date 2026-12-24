package obs

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestServeGracefulShutdown(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})

	mux := http.NewServeMux()
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("done"))
	})

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	srv := &http.Server{Handler: mux}

	ctx, cancel := context.WithCancel(context.Background())
	serveErr := make(chan error, 1)
	go func() {
		serveErr <- Serve(ctx, ln, srv, 2*time.Second)
	}()

	respCh := make(chan int, 1)
	go func() {
		resp, err := http.Get("http://" + addr + "/slow")
		if err != nil {
			respCh <- 0
			return
		}
		_ = resp.Body.Close()
		respCh <- resp.StatusCode
	}()

	<-started
	cancel()

	// Wait until Shutdown has actually closed the listener before releasing
	// the in-flight handler.
	deadline := time.Now().Add(2 * time.Second)
	listenerClosed := false
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", addr, 50*time.Millisecond)
		if err != nil {
			listenerClosed = true
			break
		}
		_ = conn.Close()
		time.Sleep(10 * time.Millisecond)
	}
	if !listenerClosed {
		close(release)
		t.Fatal("listener remained open after cancel")
	}

	close(release)

	if err := <-serveErr; err != nil {
		t.Fatalf("Serve returned error: %v", err)
	}
	if code := <-respCh; code != http.StatusOK {
		t.Fatalf("in-flight request got status %d, want 200", code)
	}
}
