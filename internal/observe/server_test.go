package observe

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nyimbi/afford/internal/model"
)

const testToken = "secret123"

func testServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	out := t.TempDir()
	dir := filepath.Join(out, "runs", "run-1")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "run.jsonl"), []byte("{\"kind\":\"page\"}\n{\"kind\":\"probe\"}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	summary := model.Summary{RunID: "run-1", BaseURL: "http://app.test/", PagesVisited: 1}
	blob, _ := json.Marshal(summary)
	if err := os.WriteFile(filepath.Join(dir, "summary.json"), blob, 0o644); err != nil {
		t.Fatal(err)
	}
	payload := struct {
		Summary model.Summary `json:"summary"`
	}{Summary: summary}
	blob, _ = json.Marshal(payload)
	if err := os.WriteFile(filepath.Join(dir, "report.json"), blob, 0o644); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(dir, "screenshots"), 0o755)
	os.WriteFile(filepath.Join(dir, "screenshots", "a.png"), []byte("png"), 0o644)
	srv := httptest.NewServer(NewHandler(Config{Out: out, Token: testToken, Version: "test"}))
	t.Cleanup(srv.Close)
	return srv, out
}

func get(t *testing.T, url string) (int, string, http.Header) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	blob, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(blob), resp.Header
}

func TestRootHasNoTokenGuideRequiresToken(t *testing.T) {
	srv, _ := testServer(t)
	code, body, _ := get(t, srv.URL+"/")
	if code != 200 || strings.Contains(body, testToken) {
		t.Fatalf("root leaked token or failed: %d %q", code, body)
	}
	code, body, _ = get(t, srv.URL+"/"+testToken+"/")
	if code != 200 || !strings.Contains(body, "afford observation guide") {
		t.Fatalf("guide failed: %d %q", code, body)
	}
	code, _, _ = get(t, srv.URL+"/wrong/status")
	if code != 403 {
		t.Fatalf("bad token status = %d", code)
	}
}

func TestStatusRunsSummaryAndEvents(t *testing.T) {
	srv, _ := testServer(t)
	code, body, _ := get(t, srv.URL+"/"+testToken+"/status")
	if code != 200 || !strings.Contains(body, `"read_only": true`) {
		t.Fatalf("status = %d %q", code, body)
	}
	code, body, _ = get(t, srv.URL+"/"+testToken+"/runs")
	if code != 200 || !strings.Contains(body, `"run_id": "run-1"`) {
		t.Fatalf("runs fallback = %d %q", code, body)
	}
	code, body, _ = get(t, srv.URL+"/"+testToken+"/runs/run-1/summary")
	if code != 200 || !strings.Contains(body, `"run_id": "run-1"`) {
		t.Fatalf("summary = %d %q", code, body)
	}
	code, body, hdr := get(t, srv.URL+"/"+testToken+"/runs/run-1/events?limit=1")
	if code != 200 || strings.Count(body, "\n") != 1 || hdr.Get("X-Offset") == "" {
		t.Fatalf("first event page = %d %q offset=%q", code, body, hdr.Get("X-Offset"))
	}
	code, body, _ = get(t, srv.URL+"/"+testToken+"/runs/run-1/events?since="+hdr.Get("X-Offset"))
	if code != 200 || !strings.Contains(body, "probe") {
		t.Fatalf("second event page = %d %q", code, body)
	}
}

func TestWaitReasons(t *testing.T) {
	srv, out := testServer(t)
	// Finished: at end of the existing log with summary.json present.
	dir := filepath.Join(out, "runs", "run-1")
	info, _ := os.Stat(filepath.Join(dir, "run.jsonl"))
	code, body, _ := get(t, fmt.Sprintf("%s/%s/runs/run-1/wait?since=%d&timeout=1", srv.URL, testToken, info.Size()))
	if code != 200 || !strings.Contains(body, "[finished]") {
		t.Fatalf("finished wait = %d %q", code, body)
	}
	// Active run: no summary, no events yet.
	active := filepath.Join(out, "runs", "active")
	os.MkdirAll(active, 0o755)
	os.WriteFile(filepath.Join(active, "run.jsonl"), nil, 0o644)
	code, body, _ = get(t, fmt.Sprintf("%s/%s/runs/active/wait?since=0&timeout=0.2", srv.URL, testToken))
	if code != 200 || !strings.Contains(body, "[timeout after 200ms]") {
		t.Fatalf("timeout wait = %d %q", code, body)
	}
	code, body, _ = get(t, fmt.Sprintf("%s/%s/runs/active/wait?since=0&timeout=2&idle=0.2", srv.URL, testToken))
	if code != 200 || !strings.Contains(body, "[idle 200ms]") {
		t.Fatalf("idle wait = %d %q", code, body)
	}
	// Events and match: append after the request starts.
	go func() {
		time.Sleep(150 * time.Millisecond)
		f, _ := os.OpenFile(filepath.Join(active, "run.jsonl"), os.O_APPEND|os.O_WRONLY, 0o644)
		if f != nil {
			f.WriteString("{\"kind\":\"finding\",\"code\":\"E_DEAD_CONTROL\"}\n")
			f.Close()
		}
	}()
	code, body, _ = get(t, fmt.Sprintf("%s/%s/runs/active/wait?since=0&timeout=2", srv.URL, testToken))
	if code != 200 || !strings.Contains(body, "[events]") || !strings.Contains(body, "E_DEAD_CONTROL") {
		t.Fatalf("events wait = %d %q", code, body)
	}
	code, body, _ = get(t, fmt.Sprintf("%s/%s/runs/active/wait?since=0&timeout=2&pattern=DEAD_CONTROL", srv.URL, testToken))
	if code != 200 || !strings.Contains(body, "[matched:") {
		t.Fatalf("matched wait = %d %q", code, body)
	}
}

func TestWrongTokenLockout(t *testing.T) {
	srv, _ := testServer(t)
	for i := 0; i < 10; i++ {
		code, _, _ := get(t, srv.URL+"/wrong/status")
		if code != 403 {
			t.Fatalf("attempt %d = %d", i+1, code)
		}
	}
	code, _, _ := get(t, srv.URL+"/wrong/status")
	if code != 429 {
		t.Fatalf("lockout = %d, want 429", code)
	}
}

func TestScreenshotAndActivityRedaction(t *testing.T) {
	srv, _ := testServer(t)
	code, _, _ := get(t, srv.URL+"/"+testToken+"/")
	if code != 200 {
		t.Fatal(code)
	}
	code, body, _ := get(t, srv.URL+"/"+testToken+"/activity")
	if code != 200 || strings.Contains(body, testToken) {
		t.Fatalf("activity leaked token: %d %q", code, body)
	}
	code, _, hdr := get(t, srv.URL+"/"+testToken+"/runs/run-1/screenshot?path=screenshots/a.png")
	if code != 200 || hdr.Get("Content-Type") != "image/png" {
		t.Fatalf("screenshot = %d %q", code, hdr.Get("Content-Type"))
	}
	code, _, _ = get(t, srv.URL+"/"+testToken+"/runs/run-1/screenshot?path=../../../etc/hosts")
	if code != 404 {
		t.Fatalf("traversal = %d", code)
	}
}

func TestHandlerOverUnixSocket(t *testing.T) {
	_, out := testServer(t)
	sock := filepath.Join(t.TempDir(), "afford.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: NewHandler(Config{Out: out, Token: testToken, Version: "test"})}
	go srv.Serve(ln)
	defer srv.Close()
	client := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", sock)
		},
	}}
	resp, err := client.Get("http://unix/" + testToken + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || !strings.Contains(string(body), "afford observation guide") {
		t.Fatalf("unix socket guide = %d %q", resp.StatusCode, body)
	}
}

func TestEventsHeaderDisclosesTruncation(t *testing.T) {
	srv, _ := testServer(t)
	code, _, hdr := get(t, srv.URL+"/"+testToken+"/runs/run-1/events?since=999999")
	if code != 200 || hdr.Get("X-Truncated") != "1" {
		t.Fatalf("truncation not disclosed: %d %q", code, hdr.Get("X-Truncated"))
	}
}
