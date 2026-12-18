package run

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/nyimbi/afford/internal/config"
)

// WaitResult reports how long the readiness gate waited.
type WaitResult struct {
	ElapsedMS int64
	Status    int
	Err       error
}

// WaitForReady polls the app before the browser starts. A response below 500
// means the server is answering, even if that answer is a 401 or 404 (auth and
// routing are checked later by the crawler).
func WaitForReady(ctx context.Context, cfg config.Config) (WaitResult, error) {
	started := time.Now()
	if cfg.Run.WaitTimeoutSecs <= 0 {
		return WaitResult{}, nil
	}
	target := cfg.Run.WaitForURL
	if target == "" {
		target = cfg.Run.BaseURL
	}
	interval := time.Duration(cfg.Run.WaitIntervalMS) * time.Millisecond
	if interval <= 0 {
		interval = time.Second
	}
	client := &http.Client{Timeout: 5 * time.Second}
	deadline := time.Now().Add(time.Duration(cfg.Run.WaitTimeoutSecs) * time.Second)
	var lastStatus int
	var lastErr error
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return WaitResult{ElapsedMS: time.Since(started).Milliseconds(), Err: err}, err
		}
		resp, err := client.Do(req)
		if err == nil {
			lastStatus = resp.StatusCode
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
			_ = resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 500 {
				return WaitResult{ElapsedMS: time.Since(started).Milliseconds(), Status: resp.StatusCode}, nil
			}
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
		} else {
			lastStatus = 0
			lastErr = err
		}
		if time.Now().Add(interval).After(deadline) {
			result := WaitResult{ElapsedMS: time.Since(started).Milliseconds(), Status: lastStatus, Err: lastErr}
			return result, fmt.Errorf("app not ready after %ds: %v (url=%s)",
				cfg.Run.WaitTimeoutSecs, lastErr, target)
		}
		select {
		case <-ctx.Done():
			return WaitResult{ElapsedMS: time.Since(started).Milliseconds(), Status: lastStatus, Err: ctx.Err()},
				fmt.Errorf("app readiness wait cancelled: %w", ctx.Err())
		case <-time.After(interval):
		}
	}
}
