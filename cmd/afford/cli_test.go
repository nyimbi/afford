package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateCommandPaths(t *testing.T) {
	if code := cmdValidate([]string{"--base-url", "http://localhost:3000", "--profile", "ci-smoke"}); code != 0 {
		t.Fatalf("valid config exit = %d", code)
	}
	if code := cmdValidate([]string{"--base-url", "ftp://not-http"}); code != 2 {
		t.Fatalf("invalid config exit = %d", code)
	}
}

func TestDoctorReportsUnreadableConfig(t *testing.T) {
	if code := cmdDoctor([]string{"--config", "/definitely/not/a/config.toml"}); code != 3 {
		t.Fatalf("doctor unreadable config exit = %d", code)
	}
}

func TestCLIOverridesProfile(t *testing.T) {
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	done := make(chan string, 1)
	go func() {
		blob, _ := io.ReadAll(r)
		done <- string(blob)
	}()
	code := cmdRun([]string{
		"--base-url", "http://127.0.0.1:1",
		"--profile", "ci-smoke",
		"--max-pages", "7",
		"--timeout", "1",
		"--no-prompt",
		"--out", t.TempDir(),
	})
	_ = w.Close()
	os.Stdout = old
	out := <-done
	if code != 3 {
		t.Fatalf("unreachable app should exit 3, got %d", code)
	}
	if !strings.Contains(out, "profile ci-smoke") || !strings.Contains(out, "pages≤7") {
		t.Fatalf("profile/CLI precedence not reflected in output:\n%s", out)
	}
}

func TestNoScreenshotCLIFlagSuppressesScreenshots(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<!doctype html><html><head><title>no screenshot</title></head><body><h1>ok</h1></body></html>`)
	}))
	defer srv.Close()
	out := t.TempDir()
	code := cmdRun([]string{
		"--base-url", srv.URL,
		"--profile", "ci-smoke",
		"--no-screenshot",
		"--max-pages", "1",
		"--no-baseline",
		"--no-prompt",
		"--quiet",
		"--fail-on", "never",
		"--fail-on-incomplete=false",
		"--timeout", "30",
		"--out", out,
	})
	if code != 0 {
		t.Fatalf("run exit = %d", code)
	}
	matches, err := filepath.Glob(filepath.Join(out, "runs", "*", "report.json"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("report not found: %v %v", matches, err)
	}
	blob, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Pages []struct {
			Screenshot string `json:"screenshot"`
		} `json:"pages"`
	}
	if err := json.Unmarshal(blob, &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Pages) == 0 {
		t.Fatal("run captured no page")
	}
	for _, page := range payload.Pages {
		if page.Screenshot != "" {
			t.Fatalf("screenshot was written despite --no-screenshot: %q", page.Screenshot)
		}
	}
}

func captureRun(t *testing.T, args []string) (int, string) {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	done := make(chan string, 1)
	go func() {
		blob, _ := io.ReadAll(r)
		done <- string(blob)
	}()
	code := cmdRun(args)
	_ = w.Close()
	os.Stdout = old
	return code, <-done
}

func TestQuietSuppressesConsoleSummary(t *testing.T) {
	base := []string{
		"--base-url", "http://127.0.0.1:1",
		"--profile", "ci-smoke",
		"--max-pages", "1",
		"--timeout", "1",
		"--no-prompt",
		"--no-baseline",
		"--fail-on", "never",
		"--fail-on-incomplete=false",
	}
	loudCode, loud := captureRun(t, append(append([]string{}, base...), "--out", t.TempDir()))
	if loudCode != 3 {
		t.Fatalf("unreachable app should exit 3, got %d", loudCode)
	}
	if !strings.Contains(loud, "summary ") || !strings.Contains(loud, "run ") {
		t.Fatalf("non-quiet run must print summary/run paths:\n%s", loud)
	}
	quietCode, quiet := captureRun(t, append(append([]string{}, base...), "--quiet", "--out", t.TempDir()))
	if quietCode != 3 {
		t.Fatalf("quiet unreachable app should exit 3, got %d", quietCode)
	}
	if strings.TrimSpace(quiet) != "" {
		t.Fatalf("--quiet still wrote stdout:\n%s", quiet)
	}
}

func TestPrintSummaryJSONIsMachineReadable(t *testing.T) {
	out := t.TempDir()
	code, stdout := captureRun(t, []string{
		"--base-url", "http://127.0.0.1:1",
		"--profile", "ci-smoke",
		"--max-pages", "1",
		"--timeout", "1",
		"--no-prompt",
		"--no-baseline",
		"--fail-on", "never",
		"--fail-on-incomplete=false",
		"--print-summary-json",
		"--quiet",
		"--out", out,
	})
	if code != 3 {
		t.Fatalf("exit = %d", code)
	}
	line := strings.TrimSpace(stdout)
	var result struct {
		ExitCode int    `json:"exit_code"`
		RunID    string `json:"run_id"`
		Summary  struct {
			BaseURL string `json:"base_url"`
		} `json:"summary"`
	}
	if err := json.Unmarshal([]byte(line), &result); err != nil {
		t.Fatalf("stdout is not one JSON object: %v\n%s", err, line)
	}
	if result.ExitCode != 3 || result.RunID == "" || result.Summary.BaseURL != "http://127.0.0.1:1" {
		t.Fatalf("unexpected summary payload: %+v", result)
	}
}

func TestDoctorPassesReachableFixture(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "afford.toml")
	body := "[run]\nbase_url = \"" + srv.URL + "\"\nout = \"" + filepath.Join(dir, "out") + "\"\n"
	if err := os.WriteFile(cfgPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := cmdDoctor([]string{"--config", cfgPath}); code != 0 {
		t.Fatalf("doctor against a healthy app exit = %d", code)
	}
}

func TestFailOnIncompleteExitsThreeAfterArtifacts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<html><head><title>budget</title></head><body>
			<a href="/a">a</a><a href="/b">b</a></body></html>`)
	}))
	defer srv.Close()
	out := t.TempDir()
	code := cmdRun([]string{
		"--base-url", srv.URL,
		"--profile", "ci-smoke",
		"--max-pages", "1",
		"--max-depth", "2",
		"--no-baseline",
		"--no-prompt",
		"--quiet",
		"--fail-on", "never",
		"--fail-on-incomplete",
		"--timeout", "30",
		"--out", out,
	})
	if code != 3 {
		t.Fatalf("incomplete run exit = %d, want 3", code)
	}
	matches, err := filepath.Glob(filepath.Join(out, "runs", "*", "report.json"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("artifacts were not written for the incomplete run: %v %v", matches, err)
	}
}
