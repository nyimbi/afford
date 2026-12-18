package run

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/nyimbi/afford/internal/auth"
	"github.com/nyimbi/afford/internal/browser"
	"github.com/nyimbi/afford/internal/config"
	"github.com/nyimbi/afford/internal/store"
)

func TestConfiguredFieldsAndUploadAreSubmitted(t *testing.T) {
	type submitted struct {
		email, note, file string
	}
	var mu sync.Mutex
	var last submitted
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			_ = r.ParseMultipartForm(4 << 20)
			s := submitted{
				email: r.FormValue("email"),
				note:  r.FormValue("note"),
			}
			if _, header, err := r.FormFile("avatar"); err == nil && header != nil {
				s.file = header.Filename
			}
			mu.Lock()
			last = s
			mu.Unlock()
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<html><head><title>saved</title></head><body><h1>saved</h1></body></html>`)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<!doctype html><html><head><title>form</title></head><body>
			<h1>form</h1>
			<form method="post" action="/submit" enctype="multipart/form-data">
				<label for="email">Email</label>
				<input id="email" name="email" type="email" required>
				<label for="note">Note</label>
				<input id="note" name="note" type="text">
				<label for="avatar">Avatar</label>
				<input id="avatar" name="avatar" type="file" accept="text/plain">
				<button type="submit">Save</button>
			</form>
		</body></html>`)
	}))
	defer srv.Close()

	upload := filepath.Join(t.TempDir(), "avatar.txt")
	if err := os.WriteFile(upload, []byte("configured upload\n"), 0o644); err != nil {
		t.Fatal(err)
	}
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
	cfg.Limits.MaxFormsPerPage = 2
	cfg.Limits.Concurrency = 1
	cfg.Limits.ProbeConcurrency = 1
	cfg.Limits.SettleMS = 300
	cfg.Limits.QuietMS = 50
	cfg.Limits.NetworkIdleMS = 0
	cfg.Baseline.Disabled = true
	cfg.Popups.Mode = "off"
	cfg.Fields.ByName = map[string]string{"email": "by-name@example.com"}
	cfg.Fields.BySelector = map[string]string{"#note": "selector value"}
	cfg.Uploads.BySelector = map[string]string{"#avatar": upload}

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
	runner := New(cfg, st, "fields-upload", t.TempDir(), context.Background())
	summary, err := runner.Run(host, auth.Result{})
	if err != nil {
		t.Fatal(err)
	}
	if summary.FormsProbed == 0 {
		t.Fatal("the form was not submitted")
	}
	mu.Lock()
	got := last
	mu.Unlock()
	if got.email != "by-name@example.com" {
		t.Fatalf("fields.by_name value not submitted: %+v", got)
	}
	if got.note != "selector value" {
		t.Fatalf("fields.by_selector value not submitted: %+v", got)
	}
	if got.file != "avatar.txt" {
		t.Fatalf("uploads.by_selector fixture not attached: %+v", got)
	}
}
