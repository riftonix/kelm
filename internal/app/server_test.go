package kelm

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"kelm/internal/metrics"
)

func TestHealthServerHandlers(t *testing.T) {
	hs := newHealthServer()
	handler := hs.Handler()

	t.Run("healthz returns 200", func(t *testing.T) {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /healthz status = %d, want %d", rec.Code, http.StatusOK)
		}
	})

	t.Run("readyz transitions 503 -> 200 -> 503", func(t *testing.T) {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("initial GET /readyz status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
		}

		hs.SetReady(true)
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("ready GET /readyz status = %d, want %d", rec.Code, http.StatusOK)
		}

		hs.SetReady(false)
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("shutdown GET /readyz status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
		}
	})
}

func TestManagedHTTPServerHealthMetricsAndShutdown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	hs := newHealthServer()
	healthSrv, err := startHTTPServer(ctx, "health", "127.0.0.1:0", hs.Handler())
	if err != nil {
		t.Fatalf("startHTTPServer(health) error: %v", err)
	}

	m := metrics.New(metrics.Options{Version: "0.2.2", HooksEnabled: false, PerEnvEnabled: true})
	metricsSrv, err := startHTTPServer(ctx, "metrics", "127.0.0.1:0", newMetricsMux(m.Handler()))
	if err != nil {
		t.Fatalf("startHTTPServer(metrics) error: %v", err)
	}

	httpClient := &http.Client{Timeout: 2 * time.Second}

	// /healthz returns 200 while /readyz initially returns 503.
	resp, err := httpClient.Get("http://" + healthSrv.Addr() + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /healthz status = %d, want 200", resp.StatusCode)
	}

	resp, err = httpClient.Get("http://" + healthSrv.Addr() + "/readyz")
	if err != nil {
		t.Fatalf("GET /readyz failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("initial GET /readyz status = %d, want 503", resp.StatusCode)
	}

	// Mark ready -> 200.
	hs.SetReady(true)
	resp, err = httpClient.Get("http://" + healthSrv.Addr() + "/readyz")
	if err != nil {
		t.Fatalf("GET /readyz (ready) failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ready GET /readyz status = %d, want 200", resp.StatusCode)
	}

	// /metrics serves Prometheus text format.
	resp, err = httpClient.Get("http://" + metricsSrv.Addr() + "/metrics")
	if err != nil {
		t.Fatalf("GET /metrics failed: %v", err)
	}
	bodyBytes, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		t.Fatalf("reading /metrics body failed: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /metrics status = %d, want 200", resp.StatusCode)
	}
	if !strings.Contains(string(bodyBytes), `kelm_build_info{hooks_enabled="false",version="0.2.2"} 1`) {
		t.Fatalf("GET /metrics missing kelm_build_info: %s", string(bodyBytes))
	}

	// Starting another server on an already-bound address fails fast.
	if _, err := startHTTPServer(ctx, "duplicate", healthSrv.Addr(), hs.Handler()); err == nil {
		t.Fatal("expected bind error on already-bound address")
	}

	// Context cancellation triggers clean graceful shutdown.
	hs.SetReady(false)
	cancel()

	if err := healthSrv.Wait(); err != nil {
		t.Fatalf("health server shutdown error: %v", err)
	}
	if err := metricsSrv.Wait(); err != nil {
		t.Fatalf("metrics server shutdown error: %v", err)
	}
}
