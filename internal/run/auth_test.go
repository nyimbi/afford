package run

import (
	"testing"

	"github.com/nyimbi/afford/internal/auth"
)

func TestRefreshSessionRespectsLimit(t *testing.T) {
	r := testRunner(t)
	r.cfg.Auth.RefreshLimit = 2
	r.cfg.Limits.Concurrency = 1
	count := 0
	var refresh func() (auth.Result, error)
	refresh = func() (auth.Result, error) {
		count++
		return auth.Result{StatePath: "state.json", Refresh: refresh}, nil
	}
	r.session = auth.Result{Refresh: refresh}
	if !r.refreshSession(0) || !r.refreshSession(1) {
		t.Fatal("first refreshes should succeed")
	}
	if r.refreshSession(2) {
		t.Fatal("refresh beyond refresh_limit must be refused")
	}
	if count != 2 || r.refreshes != 2 || r.authRefreshes != 2 {
		t.Fatalf("refresh counters wrong: count=%d refreshes=%d authRefreshes=%d", count, r.refreshes, r.authRefreshes)
	}
}

func TestRefreshableStatusUsesAuthConfig(t *testing.T) {
	r := testRunner(t)
	r.cfg.Auth.RefreshOnStatuses = []int{401, 403}
	if !r.refreshableStatus(401) || !r.refreshableStatus(403) {
		t.Fatal("configured auth-loss statuses must trigger refresh")
	}
	if r.refreshableStatus(404) {
		t.Fatal("404 must not trigger re-login")
	}
}
