package runtime

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

type closeCounter struct {
	count atomic.Int32
}

func (c *closeCounter) Close() error {
	c.count.Add(1)
	return nil
}

func TestRunHTTPServerStopsAndClosesResourcesOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	server := &http.Server{Addr: "127.0.0.1:0", Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})}
	resource := &closeCounter{}
	result := make(chan error, 1)

	go func() {
		result <- RunHTTPServer(ctx, server, resource)
	}()

	// Give ListenAndServe time to enter its serving state before canceling.
	time.Sleep(20 * time.Millisecond)
	cancel()

	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("RunHTTPServer() error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("RunHTTPServer() did not stop after context cancellation")
	}

	if got := resource.count.Load(); got != 1 {
		t.Errorf("resource Close() called %d times, want 1", got)
	}
}
