package run

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/nyimbi/afford/internal/config"
	"github.com/nyimbi/afford/internal/model"
	"github.com/nyimbi/afford/internal/store"
)

func testRunner(t *testing.T) *Runner {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "run.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return New(config.Default(), st, "r", t.TempDir(), context.Background())
}

func TestPartialStateBudgetAndDeadline(t *testing.T) {
	r := testRunner(t)
	partial, reason := r.partialState()
	if partial || reason != "" {
		t.Fatalf("fresh runner reported partial: %v %q", partial, reason)
	}
	r.notTested["page budget exhausted"] = 3
	partial, reason = r.partialState()
	if !partial || reason != "page budget exhausted" {
		t.Fatalf("budget not reported partial: %v %q", partial, reason)
	}
	r.deadlineReached = true
	partial, reason = r.partialState()
	if !partial || reason != "run deadline reached" {
		t.Fatalf("deadline must take priority: %v %q", partial, reason)
	}
}

func TestSummaryCarriesProfileAndPartialFlags(t *testing.T) {
	r := testRunner(t)
	r.cfg.Run.Profile = "ci-smoke"
	r.deadlineReached = true
	summary := r.summary()
	if summary.Profile != "ci-smoke" || !summary.Partial || !summary.DeadlineReached || !summary.Incomplete {
		t.Fatalf("summary missing profile/partial state: %+v", summary)
	}
}

func TestAcceptControlAccountsSkips(t *testing.T) {
	r := testRunner(t)
	r.cfg.Limits.MaxControlsPerPage = 5
	attempts := 0
	if r.acceptControl(model.Element{Tag: "button", Name: "Hidden", Visible: false}, "http://app.test/", &attempts) {
		t.Fatal("hidden control must be refused")
	}
	if r.stats.controlsSkipped != 1 {
		t.Fatalf("hidden control not counted as skipped: %d", r.stats.controlsSkipped)
	}
	if r.acceptControl(model.Element{Tag: "button", Name: "Delete account", Visible: true}, "http://app.test/", &attempts) {
		t.Fatal("ungranted destructive control must be refused")
	}
	if r.stats.controlsSkipped != 2 {
		t.Fatalf("destructive control not counted as skipped: %d", r.stats.controlsSkipped)
	}
	if !r.acceptControl(model.Element{Tag: "button", Name: "Save", Visible: true}, "http://app.test/", &attempts) {
		t.Fatal("ordinary control must be accepted")
	}
	if attempts != 1 || r.stats.controlsTotal != 3 {
		t.Fatalf("counters wrong: attempts=%d total=%d", attempts, r.stats.controlsTotal)
	}
}

func TestPopupCaptureMissedIsRecorded(t *testing.T) {
	r := testRunner(t)
	res := controlResult{
		el:  model.Element{Tag: "button", Name: "Open"},
		obs: model.Observation{PopupCaptureMissed: []string{"about:blank"}},
	}
	var revealed []model.Element
	var discovered []found
	r.handleControlResult("http://app.test/", 0, res, &revealed, &discovered)
	if r.notTested["popup_capture_missed"] != 1 {
		t.Fatalf("popup miss was not recorded: %+v", r.notTested)
	}
}
