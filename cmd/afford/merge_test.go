package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nyimbi/afford/internal/model"
	"github.com/nyimbi/afford/internal/report"
)

func writeRunReport(t *testing.T, dir, pageURL, code string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f := model.NewFinding(code, pageURL)
	payload := report.Payload{
		Summary:  model.Summary{RunID: filepath.Base(dir), BaseURL: "http://app.test", StartedAt: time.Now(), Counts: map[model.Severity]int{model.Major: 1}},
		Pages:    []model.Page{{URL: pageURL, Template: pageURL}},
		Findings: []model.Finding{f},
	}
	blob, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "report.json"), blob, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestMergeCombinesRuns(t *testing.T) {
	root := t.TempDir()
	a := filepath.Join(root, "a")
	b := filepath.Join(root, "b")
	writeRunReport(t, a, "http://app.test/a", "E_DEAD_CONTROL")
	writeRunReport(t, b, "http://app.test/b", "E_EMPTY_HREF")
	out := filepath.Join(root, "merged")
	if code := cmdMerge([]string{"--runs", a + "," + b, "--out", out}); code != 0 {
		t.Fatalf("cmdMerge exit = %d", code)
	}
	matches, err := filepath.Glob(filepath.Join(out, "runs", "*", "report.json"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("merged report not found: %v %v", matches, err)
	}
	blob, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	var payload report.Payload
	if err := json.Unmarshal(blob, &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Pages) != 2 || len(payload.Findings) != 2 {
		t.Fatalf("merged payload wrong: pages=%d findings=%d", len(payload.Pages), len(payload.Findings))
	}
}
