package observe

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nyimbi/afford/internal/model"
	"github.com/nyimbi/afford/internal/report"
)

func runFixture(t *testing.T) (string, string) {
	t.Helper()
	out := t.TempDir()
	dir := filepath.Join(out, "runs", "20260101T000000Z-abc")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	lines := "{\"kind\":\"page\"}\n{\"kind\":\"probe\"}\n{\"kind\":\"finding\"}\n"
	if err := os.WriteFile(filepath.Join(dir, "run.jsonl"), []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	summary := model.Summary{RunID: "20260101T000000Z-abc", BaseURL: "http://x.test", PagesVisited: 1}
	blob, _ := json.Marshal(summary)
	if err := os.WriteFile(filepath.Join(dir, "summary.json"), blob, 0o644); err != nil {
		t.Fatal(err)
	}
	finding := model.NewFinding("E_DEAD_CONTROL", "http://x.test/")
	payload := report.Payload{Summary: summary, Findings: []model.Finding{finding}}
	blob, _ = json.Marshal(payload)
	if err := os.WriteFile(filepath.Join(dir, "report.json"), blob, 0o644); err != nil {
		t.Fatal(err)
	}
	return out, dir
}

func TestReadEventsOffsetsAndPartialLines(t *testing.T) {
	_, dir := runFixture(t)
	first, err := ReadEvents(dir, 0, 2)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(first.Data), "\n") != 2 || first.Next <= 0 {
		t.Fatalf("first page wrong: %q next=%d", first.Data, first.Next)
	}
	second, err := ReadEvents(dir, first.Next, 10)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(second.Data), "\n") != 1 {
		t.Fatalf("second page = %q", second.Data)
	}
	f, err := os.OpenFile(filepath.Join(dir, "run.jsonl"), os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("{\"kind\":\"partial\"}"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	third, err := ReadEvents(dir, second.Next, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(third.Data) != 0 || third.Next != second.Next {
		t.Fatalf("partial line leaked: %q next=%d", third.Data, third.Next)
	}
	f, _ = os.OpenFile(filepath.Join(dir, "run.jsonl"), os.O_APPEND|os.O_WRONLY, 0o644)
	f.WriteString("\n")
	f.Close()
	fourth, err := ReadEvents(dir, second.Next, 10)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(fourth.Data), "partial") {
		t.Fatalf("completed line not returned: %q", fourth.Data)
	}
}

func TestReadEventsAdvancesInsideALine(t *testing.T) {
	_, dir := runFixture(t)
	page, _ := ReadEvents(dir, 0, 10)
	blob, _ := os.ReadFile(filepath.Join(dir, "run.jsonl"))
	mid := int64(strings.Index(string(blob), "\"page\""))
	fromMid, err := ReadEvents(dir, mid, 10)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(fromMid.Data), "\"page\"") {
		t.Fatalf("mid-line offset returned the partial first line: %q", fromMid.Data)
	}
	if len(fromMid.Data) < 1 || len(page.Data) < len(fromMid.Data) {
		t.Fatalf("mid-line continuation wrong: %q", fromMid.Data)
	}
}

func TestResolveRefusesPathsAndFindsMCPRuns(t *testing.T) {
	out := t.TempDir()
	if _, err := (RunStore{Out: out}).Resolve("../../etc"); err == nil {
		t.Fatal("path-like run id accepted")
	}
	dir := filepath.Join(out, "mcp", "runs", "r1")
	os.MkdirAll(dir, 0o755)
	got, err := (RunStore{Out: out}).Resolve("r1")
	if err != nil || got != dir {
		t.Fatalf("mcp run not resolved: %q %v", got, err)
	}
}

func TestSafeScreenshotRejectsTraversalAndNonPNG(t *testing.T) {
	out, dir := runFixture(t)
	os.MkdirAll(filepath.Join(dir, "screenshots"), 0o755)
	if err := os.WriteFile(filepath.Join(dir, "screenshots", "a.png"), []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := SafeScreenshot(dir, "screenshots/a.png"); err != nil {
		t.Fatalf("inside png refused: %v", err)
	}
	if _, err := SafeScreenshot(dir, "../../../etc/hosts"); err == nil {
		t.Fatal("traversal accepted")
	}
	if err := os.WriteFile(filepath.Join(out, "outside.png"), []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := SafeScreenshot(dir, filepath.Join(out, "outside.png")); err == nil {
		t.Fatal("outside path accepted")
	}
	if err := os.WriteFile(filepath.Join(dir, "x.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := SafeScreenshot(dir, "x.txt"); err == nil {
		t.Fatal("non-png accepted")
	}
}

func TestReadEventsDisclosesAnOffsetPastTheFile(t *testing.T) {
	_, dir := runFixture(t)
	page, err := ReadEvents(dir, 1<<30, 10)
	if err != nil {
		t.Fatal(err)
	}
	if !page.Truncated || len(page.Data) != 0 {
		t.Fatalf("a stale offset must be disclosed, not silently empty: %+v", page)
	}
}
