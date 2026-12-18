package browser

import (
	"testing"

	"github.com/nyimbi/afford/internal/config"
)

func TestBlockedURLMatchesConfiguredHosts(t *testing.T) {
	if !blockedURL("http://Blocked.Test/x.png", []string{"blocked.test"}) {
		t.Fatal("configured host should match case-insensitively")
	}
	if blockedURL("http://allowed.test/x.png", []string{"blocked.test"}) {
		t.Fatal("unrelated host must not match")
	}
}

func TestBlockedHostRequestNotCollected(t *testing.T) {
	cfg := config.Default()
	cfg.Run.BaseURL = "http://app.test/"
	cfg.Run.BlockHosts = []string{"blocked.test"}
	host, err := New(cfg)
	if err != nil {
		t.Skipf("playwright unavailable: %v", err)
	}
	defer host.Close()
	ctx, err := host.NewContext("", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ctx.Close() }()
	page, collector, err := NewProbePage(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = page.Close() }()
	if err := page.SetContent(`<html><body><img src="http://blocked.test/pixel.png" alt=""></body></html>`); err != nil {
		t.Fatal(err)
	}
	page.WaitForTimeout(500)
	snapshot := collector.SnapshotCopy()
	for _, req := range snapshot.Requests {
		if blockedURL(req.URL, cfg.Run.BlockHosts) {
			t.Fatalf("blocked request leaked into the collector: %+v", req)
		}
	}
}
