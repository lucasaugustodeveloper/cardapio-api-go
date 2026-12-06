package runtime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

const shutdownTimeout = 10 * time.Second

// RunHTTPServer serves until the context is canceled, then shuts down the
// server and closes owned resources in reverse order.
func RunHTTPServer(ctx context.Context, server *http.Server, resources ...io.Closer) error {
	if server == nil {
		return fmt.Errorf("HTTP server is required")
	}

	serveResult := make(chan error, 1)
	go func() {
		serveResult <- server.ListenAndServe()
	}()

	var runErr error
	select {
	case err := <-serveResult:
		if !errors.Is(err, http.ErrServerClosed) {
			runErr = err
		}
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		if err := server.Shutdown(shutdownCtx); err != nil {
			runErr = fmt.Errorf("shut down HTTP server: %w", err)
			_ = server.Close()
		}
		cancel()
		if err := <-serveResult; err != nil && !errors.Is(err, http.ErrServerClosed) {
			runErr = errors.Join(runErr, err)
		}
	}

	for i := len(resources) - 1; i >= 0; i-- {
		if resources[i] == nil {
			continue
		}
		if err := resources[i].Close(); err != nil {
			runErr = errors.Join(runErr, fmt.Errorf("close server resource: %w", err))
		}
	}
	return runErr
}
