package run

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nyimbi/afford/internal/config"
)

func waitCfg(url string) config.Config {
	cfg := config.Default()
	cfg.Run.BaseURL = "http://app.test"
	cfg.Run.WaitForURL = url
	cfg.Run.WaitTimeoutSecs = 2
	cfg.Run.WaitIntervalMS = 10
	return cfg
}

func TestWaitForReadyImmediate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	result, err := WaitForReady(context.Background(), waitCfg(srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != 200 {
		t.Fatalf("status = %d", result.Status)
	}
}

func TestWaitForReadyRetries5xx(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&calls, 1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	cfg := waitCfg(srv.URL)
	cfg.Run.WaitTimeoutSecs = 1
	if _, err := WaitForReady(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if atomic.LoadInt32(&calls) < 3 {
		t.Fatalf("expected retries, got %d call(s)", calls)
	}
}

func TestWaitForReadyTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	cfg := waitCfg(srv.URL)
	cfg.Run.WaitTimeoutSecs = 0
	cfg.Run.WaitTimeoutSecs = 1
	started := time.Now()
	if _, err := WaitForReady(context.Background(), cfg); err == nil {
		t.Fatal("expected timeout")
	}
	if time.Since(started) > 2*time.Second {
		t.Fatalf("waited too long: %s", time.Since(started))
	}
}
