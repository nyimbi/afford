package run

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"

	"github.com/nyimbi/afford/internal/auth"
	"github.com/nyimbi/afford/internal/browser"
	"github.com/nyimbi/afford/internal/config"
	"github.com/nyimbi/afford/internal/store"
)

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func waitCDP(t *testing.T, endpoint string) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := http.Get(endpoint + "/json/version")
		if err == nil {
			_ = resp.Body.Close()
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("CDP endpoint %s never answered", endpoint)
}

// TestAttachedContextAndBrowserSurviveRun starts a real Chromium with remote
// debugging, attaches afford to it read-only for one page, and proves the
// user's browser and context are still usable afterwards.
func TestAttachedContextAndBrowserSurviveRun(t *testing.T) {
	srv := probeFixture(t)
	defer srv.Close()
	port := freePort(t)
	profile := t.TempDir()

	pw, err := playwright.Run()
	if err != nil {
		t.Skipf("playwright unavailable: %v", err)
	}
	defer pw.Stop()
	ownerCtx, err := pw.Chromium.LaunchPersistentContext(profile, playwright.BrowserTypeLaunchPersistentContextOptions{
		Headless: playwright.Bool(true),
		Args:     []string{fmt.Sprintf("--remote-debugging-port=%d", port)},
	})
	if err != nil {
		t.Skipf("cannot launch a debuggable chromium: %v", err)
	}
	defer ownerCtx.Close()
	ownerPage, err := ownerCtx.NewPage()
	if err != nil {
		t.Fatal(err)
	}
	if err := ownerPage.SetContent("<h1>owner</h1>"); err != nil {
		t.Fatal(err)
	}
	endpoint := fmt.Sprintf("http://127.0.0.1:%d", port)
	waitCDP(t, endpoint)

	cfg := config.Default()
	cfg.Run.BaseURL = srv.URL
	cfg.Run.Out = t.TempDir()
	cfg.Run.AttachCDP = endpoint
	cfg.Run.ReadOnly = true
	cfg.Run.Confirm = false
	cfg.Run.ScrollSteps = 0
	cfg.Run.ScrollCapture = false
	cfg.Run.StabilityCheck = false
	cfg.Run.Screenshot = false
	cfg.Run.A11y = false
	cfg.Run.Keyboard = false
	cfg.Run.TimeoutSecs = 60
	cfg.Limits.MaxPages = 1
	cfg.Limits.MaxDepth = 1
	cfg.Limits.Concurrency = 1
	cfg.Limits.SettleMS = 300
	cfg.Limits.QuietMS = 50
	cfg.Limits.NetworkIdleMS = 0
	cfg.Baseline.Disabled = true
	cfg.Popups.Mode = "off"
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}

	host, err := browser.New(cfg)
	if err != nil {
		t.Fatalf("attach failed: %v", err)
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "run.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	runner := New(cfg, st, "attach", t.TempDir(), context.Background())
	summary, err := runner.Run(host, auth.Result{})
	if err != nil {
		t.Fatalf("attached run failed: %v", err)
	}
	if summary.PagesVisited == 0 {
		t.Fatal("attached run visited no page")
	}

	host.Close() // must not close the user's browser or context

	if ownerPage.IsClosed() {
		t.Fatal("the user's page was closed by the attached run")
	}
	if _, err := ownerPage.Evaluate("() => 1 + 1"); err != nil {
		t.Fatalf("the user's page is unusable after the run: %v", err)
	}
	extra, err := ownerCtx.NewPage()
	if err != nil {
		t.Fatalf("the user's context is unusable after the run: %v", err)
	}
	_ = extra.Close()
}
