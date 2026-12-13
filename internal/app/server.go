package kelm

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/sirupsen/logrus"
)

const (
	httpReadHeaderTimeout = 5 * time.Second
	httpShutdownTimeout   = 5 * time.Second
)

// HealthServer serves Kubernetes liveness (/healthz) and readiness (/readyz) probes.
type HealthServer struct {
	ready atomic.Bool
}

func newHealthServer() *HealthServer {
	return &HealthServer{}
}

func (h *HealthServer) SetReady(ready bool) {
	if h == nil {
		return
	}
	h.ready.Store(ready)
}

func (h *HealthServer) IsReady() bool {
	if h == nil {
		return false
	}
	return h.ready.Load()
}

func (h *HealthServer) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		if h.IsReady() {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ok\n"))
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("not ready\n"))
	})
	return mux
}

func newMetricsMux(metricsHandler http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", metricsHandler)
	return mux
}

type managedHTTPServer struct {
	name        string
	addr        string
	done        chan struct{}
	shutdownErr error
}

// startHTTPServer binds addr synchronously (failing fast on bind error), serves
// handler in the background, and shuts down gracefully when ctx is cancelled.
func startHTTPServer(ctx context.Context, name, addr string, handler http.Handler) (*managedHTTPServer, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("failed to listen for %s HTTP server on %q: %w", name, addr, err)
	}

	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: httpReadHeaderTimeout,
	}

	managed := &managedHTTPServer{
		name: name,
		addr: ln.Addr().String(),
		done: make(chan struct{}),
	}

	serveDone := make(chan error, 1)
	go func() {
		err := server.Serve(ln)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		serveDone <- err
	}()

	go func() {
		defer close(managed.done)
		select {
		case err := <-serveDone:
			if err != nil {
				logrus.Errorf("%s HTTP server stopped unexpectedly: %v", name, err)
				managed.shutdownErr = err
			}
		case <-ctx.Done():
			shutdownCtx, cancel := context.WithTimeout(context.Background(), httpShutdownTimeout)
			defer cancel()
			if err := server.Shutdown(shutdownCtx); err != nil {
				logrus.Errorf("Failed to shut down %s HTTP server: %v", name, err)
				managed.shutdownErr = err
			}
			if err := <-serveDone; err != nil && managed.shutdownErr == nil {
				managed.shutdownErr = err
			}
		}
	}()

	return managed, nil
}

func (s *managedHTTPServer) Addr() string {
	if s == nil {
		return ""
	}
	return s.addr
}

func (s *managedHTTPServer) Wait() error {
	if s == nil {
		return nil
	}
	<-s.done
	return s.shutdownErr
}
