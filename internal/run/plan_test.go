package run

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nyimbi/afford/internal/model"
)

func linkFixture(t *testing.T, status int) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		fmt.Fprint(w, "<html><body>ok</body></html>")
	}))
}

func linkElement(name, href string) model.Element {
	return model.Element{
		Tag: "a", Name: name, Href: href, Visible: true,
		Fingerprint: "a|link|" + name,
	}
}

func TestPlanControlsDedupesAVerifiedRepeat(t *testing.T) {
	srv := linkFixture(t, http.StatusOK)
	defer srv.Close()
	r := testRunner(t)
	r.cfg.Run.BaseURL = srv.URL
	r.cfg.Run.DedupeLinks = true
	r.cfg.Limits.MaxLinkChecks = 10
	el := linkElement("home", srv.URL+"/")

	first := r.planControls([]model.Element{el}, srv.URL+"/page-a")
	if len(first) != 1 {
		t.Fatalf("first instance must be probed: %v", first)
	}
	second := r.planControls([]model.Element{el}, srv.URL+"/page-b")
	if len(second) != 0 {
		t.Fatalf("verified repeat must be skipped: %v", second)
	}
	if r.stats.linkChecks != 1 || r.stats.deduped != 1 {
		t.Fatalf("counters: checks=%d deduped=%d", r.stats.linkChecks, r.stats.deduped)
	}
	found := false
	for reason := range r.notTested {
		if strings.Contains(reason, "equivalent link verified") {
			found = true
		}
	}
	if !found {
		t.Fatalf("skip reason missing: %v", r.notTested)
	}
}

func TestPlanControlsPromotesAFailingRepeat(t *testing.T) {
	srv := linkFixture(t, http.StatusNotFound)
	defer srv.Close()
	r := testRunner(t)
	r.cfg.Run.BaseURL = srv.URL
	r.cfg.Run.DedupeLinks = true
	r.cfg.Limits.MaxLinkChecks = 10
	el := linkElement("missing", srv.URL+"/missing")

	r.planControls([]model.Element{el}, srv.URL+"/page-a")
	second := r.planControls([]model.Element{el}, srv.URL+"/page-b")
	if len(second) != 1 {
		t.Fatalf("a failing repeat must be probed, not skipped: %v", second)
	}
	if r.stats.deduped != 0 {
		t.Fatalf("a failing repeat was counted as deduped: %d", r.stats.deduped)
	}
	if r.notTested["equivalent link promoted to probe"] != 1 {
		t.Fatalf("promotion not recorded: %v", r.notTested)
	}
}

func TestPlanControlsToggleOffProbesEverything(t *testing.T) {
	srv := linkFixture(t, http.StatusOK)
	defer srv.Close()
	r := testRunner(t)
	r.cfg.Run.BaseURL = srv.URL
	r.cfg.Run.DedupeLinks = false
	el := linkElement("home", srv.URL+"/")
	r.planControls([]model.Element{el}, srv.URL+"/page-a")
	second := r.planControls([]model.Element{el}, srv.URL+"/page-b")
	if len(second) != 1 || r.stats.linkChecks != 0 {
		t.Fatalf("dedupe off still planned: kept=%v checks=%d", second, r.stats.linkChecks)
	}
}
