package run

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/nyimbi/afford/internal/auth"
	"github.com/nyimbi/afford/internal/browser"
	"github.com/nyimbi/afford/internal/config"
	"github.com/nyimbi/afford/internal/model"
	"github.com/nyimbi/afford/internal/store"
)

func probeFixture(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<!doctype html><html><head><title>fixture</title></head><body>
			<h1>fixture</h1>
			<button id="one">One</button>
			<button id="two">Two</button>
			<a href="/">home</a>
		</body></html>`)
	}))
}

func runProbeFixture(t *testing.T, probeConc int) (model.Summary, []string, int32) {
	t.Helper()
	srv := probeFixture(t)
	defer srv.Close()
	cfg := config.Default()
	cfg.Run.BaseURL = srv.URL
	cfg.Run.Out = t.TempDir()
	cfg.Run.Depth = "smoke"
	cfg.Run.Confirm = false
	cfg.Run.Reveal = 0
	cfg.Run.ScrollSteps = 0
	cfg.Run.ScrollCapture = false
	cfg.Run.StabilityCheck = false
	cfg.Run.Screenshot = false
	cfg.Run.A11y = false
	cfg.Run.Keyboard = false
	cfg.Run.CheckLinks = false
	cfg.Run.TimeoutSecs = 60
	cfg.Limits.MaxPages = 1
	cfg.Limits.MaxDepth = 1
	cfg.Limits.MaxControlsPerPage = 5
	cfg.Limits.Concurrency = 2
	cfg.Limits.ProbeConcurrency = probeConc
	cfg.Limits.SettleMS = 300
	cfg.Limits.QuietMS = 50
	cfg.Limits.NetworkIdleMS = 0
	cfg.Baseline.Disabled = true
	cfg.Popups.Mode = "off"

	host, err := browser.New(cfg)
	if err != nil {
		t.Skipf("playwright unavailable: %v", err)
	}
	defer host.Close()
	st, err := store.Open(filepath.Join(t.TempDir(), "run.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var created int32
	runner := New(cfg, st, "pool-test", t.TempDir(), context.Background())
	runner.onContextCreated = func() { atomic.AddInt32(&created, 1) }
	summary, err := runner.Run(host, auth.Result{})
	if err != nil {
		t.Fatal(err)
	}
	_, findings := st.Snapshot()
	keys := make([]string, 0, len(findings))
	for _, f := range findings {
		keys = append(keys, f.Key())
	}
	sort.Strings(keys)
	return summary, keys, created
}

func TestRunnerContextPoolIsReused(t *testing.T) {
	summary, _, created := runProbeFixture(t, 1)
	if summary.PagesVisited == 0 {
		t.Fatal("fixture produced no page")
	}
	if created != 2 {
		t.Fatalf("expected exactly the two pooled contexts, created %d", created)
	}
}

func TestParallelProbesAreDeterministic(t *testing.T) {
	serialSummary, serialKeys, _ := runProbeFixture(t, 1)
	parallelSummary, parallelKeys, _ := runProbeFixture(t, 2)
	if serialSummary.ControlsProbed != parallelSummary.ControlsProbed {
		t.Fatalf("control counts differ: serial=%d parallel=%d",
			serialSummary.ControlsProbed, parallelSummary.ControlsProbed)
	}
	if len(serialKeys) != len(parallelKeys) {
		t.Fatalf("finding counts differ: serial=%v parallel=%v", serialKeys, parallelKeys)
	}
	for i := range serialKeys {
		if serialKeys[i] != parallelKeys[i] {
			t.Fatalf("finding order/content differs: serial=%v parallel=%v", serialKeys, parallelKeys)
		}
	}
}

func TestReadOnlyRunSkipsProbesAndForms(t *testing.T) {
	srv := probeFixture(t)
	defer srv.Close()
	cfg := config.Default()
	cfg.Run.BaseURL = srv.URL
	cfg.Run.Out = t.TempDir()
	cfg.Run.Depth = "smoke"
	cfg.Run.ReadOnly = true
	cfg.Run.Confirm = false
	cfg.Run.Reveal = 0
	cfg.Run.ScrollSteps = 0
	cfg.Run.ScrollCapture = false
	cfg.Run.StabilityCheck = false
	cfg.Run.Screenshot = false
	cfg.Run.A11y = false
	cfg.Run.Keyboard = false
	cfg.Run.CheckLinks = false
	cfg.Run.TimeoutSecs = 60
	cfg.Limits.MaxPages = 1
	cfg.Limits.MaxDepth = 1
	cfg.Limits.Concurrency = 1
	cfg.Limits.SettleMS = 300
	cfg.Limits.QuietMS = 50
	cfg.Limits.NetworkIdleMS = 0
	cfg.Baseline.Disabled = true
	cfg.Popups.Mode = "off"

	host, err := browser.New(cfg)
	if err != nil {
		t.Skipf("playwright unavailable: %v", err)
	}
	defer host.Close()
	st, err := store.Open(filepath.Join(t.TempDir(), "run.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	runner := New(cfg, st, "readonly", t.TempDir(), context.Background())
	summary, err := runner.Run(host, auth.Result{})
	if err != nil {
		t.Fatal(err)
	}
	if summary.PagesVisited == 0 {
		t.Fatal("read-only run visited no page")
	}
	if summary.ControlsProbed != 0 || summary.FormsProbed != 0 || summary.PayloadsSent != 0 {
		t.Fatalf("read-only run probed something: %+v", summary)
	}
	if !summary.ReadOnly {
		t.Fatal("summary does not record read-only mode")
	}
	found := false
	for _, note := range summary.NotTested {
		if strings.Contains(note, "read-only: controls not probed") {
			found = true
		}
	}
	if !found {
		t.Fatalf("read-only note missing: %v", summary.NotTested)
	}
}
