package probe

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mxschmitt/playwright-go"

	"github.com/nyimbi/afford/internal/browser"
	"github.com/nyimbi/afford/internal/config"
	"github.com/nyimbi/afford/internal/discover"
	"github.com/nyimbi/afford/internal/model"
)

func TestLocateFastDoesNotScan(t *testing.T) {
	cfg := config.Default()
	host, err := browser.New(cfg)
	if err != nil {
		t.Skipf("playwright unavailable: %v", err)
	}
	defer host.Close()
	ctx, err := host.NewContext("", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ctx.Close() }()
	page, err := ctx.NewPage()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = page.Close() }()
	if err := page.SetContent(`<html><body><button id="save">Save</button></body></html>`); err != nil {
		t.Fatal(err)
	}
	scanned, err := discover.Scan(page)
	if err != nil || len(scanned.Controls) == 0 {
		t.Fatalf("initial scan: %v %+v", err, scanned.Controls)
	}
	el := scanned.Controls[0]
	original := scanPage
	scans := 0
	scanPage = func(page playwright.Page) (model.ScanResult, error) {
		scans++
		return original(page)
	}
	defer func() { scanPage = original }()
	if _, ok := locateFast(page, el); !ok {
		t.Fatal("fast locator did not find #save")
	}
	if scans != 0 {
		t.Fatalf("fast locate scanned the DOM %d time(s)", scans)
	}
	el.ID = ""
	if _, _, ok := Locate(page, el); !ok {
		t.Fatal("fallback scan did not find the element")
	}
	if scans != 1 {
		t.Fatalf("fallback scan count = %d, want 1", scans)
	}
}

func TestSweepInputsScansOnce(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<html><head><title>sweep</title></head><body>
			<form><input id="a" name="a" type="text"><input id="b" name="b" type="text"></form>
		</body></html>`)
	}))
	defer srv.Close()
	cfg := config.Default()
	cfg.Run.Depth = "smoke"
	cfg.Run.ScrollCapture = false
	cfg.Limits.SettleMS = 200
	cfg.Limits.QuietMS = 50
	cfg.Limits.NetworkIdleMS = 0
	cfg.Limits.ProbeTimeoutMS = 2000
	host, err := browser.New(cfg)
	if err != nil {
		t.Skipf("playwright unavailable: %v", err)
	}
	defer host.Close()
	ctx, err := host.NewContext("", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ctx.Close() }()
	page, collector, err := browser.NewProbePage(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = page.Close() }()
	if load := Reset(page, cfg, srv.URL); !load.OK {
		t.Fatal(load.Err)
	}
	scanResult, err := discover.Scan(page)
	if err != nil {
		t.Fatal(err)
	}
	original := scanPage
	scans := 0
	scanPage = func(p playwright.Page) (model.ScanResult, error) {
		scans++
		return original(p)
	}
	defer func() { scanPage = original }()
	result := SweepInputs(context.Background(), page, collector, cfg, srv.URL, scanResult.Controls)
	if result.Inputs != 2 {
		t.Fatalf("swept %d inputs, want 2", result.Inputs)
	}
	if scans != 1 {
		t.Fatalf("sweep scan count = %d, want 1", scans)
	}
}
