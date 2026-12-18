package report

import (
	"encoding/json"
	"encoding/xml"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/nyimbi/afford/internal/model"
	"github.com/nyimbi/afford/internal/store"
)

func finding(code, page string, severity model.Severity) model.Finding {
	f := model.NewFinding(code, page)
	f.Severity = severity
	return f
}

func TestJUnitCountsTestsNotFindings(t *testing.T) {
	payload := Payload{
		Summary: model.Summary{StartedAt: time.Now()},
		Pages: []model.Page{
			{URL: "http://x.test/a"},
			{URL: "http://x.test/b"},
		},
		Findings: []model.Finding{
			finding("E_DEAD_LINK", "http://x.test/a", model.Major),
			finding("E_DEAD_CONTROL", "http://x.test/a", model.Major),
			finding("E_CONSOLE_ERROR", "http://x.test/b", model.Minor),
			finding("E_AUTH_WALL", "http://x.test/seed", model.Blocker),
		},
	}
	out := junit(payload)
	for _, want := range []string{`tests="3"`, `failures="2"`, `afford.run`, `E_DEAD_LINK, E_DEAD_CONTROL`} {
		if !strings.Contains(out, want) {
			t.Errorf("junit output missing %q:\n%s", want, out)
		}
	}
	// A page's hard findings are aggregated into one failure, not overwritten.
	if strings.Count(out, "<failure") != 2 {
		t.Errorf("expected 2 failures, got %d", strings.Count(out, "<failure"))
	}
}

func TestJUnitMergedFindingAppearsOnEveryPage(t *testing.T) {
	shared := finding("E_OUT_OF_SCOPE", "http://x.test/a", model.Major)
	shared.AlsoOn = []string{"http://x.test/b"}
	payload := Payload{
		Summary:  model.Summary{StartedAt: time.Now()},
		Pages:    []model.Page{{URL: "http://x.test/a"}, {URL: "http://x.test/b"}},
		Findings: []model.Finding{shared},
	}
	out := junit(payload)
	if strings.Count(out, "<failure") != 2 {
		t.Errorf("shared finding should fail both pages:\n%s", out)
	}
}

func TestFormatDetailIsReadable(t *testing.T) {
	got := formatDetail(map[string]any{"b": 2, "a": []string{"x", "y"}})
	if got != "a: [x y]\nb: 2" {
		t.Errorf("formatDetail = %q", got)
	}
}

func TestVisualLabelSaysOff(t *testing.T) {
	if visualLabel(false, 0) != "off" {
		t.Error("disabled visual mode must not read as zero diffs")
	}
	if visualLabel(true, 0) != "0" {
		t.Error("enabled visual mode should show the count")
	}
}

func TestWriteSummaryAndLatestPointer(t *testing.T) {
	dir := t.TempDir()
	runDir := dir + "/runs/20260101T000000Z-abc"
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(runDir + "/run.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	st.AddPage(model.Page{URL: "http://x.test/", Title: "home"})
	summary := model.Summary{
		RunID: "20260101T000000Z-abc", BaseURL: "http://x.test", Profile: "ci-smoke",
		Partial: true, Incomplete: true, PartialReason: "run deadline reached",
		PhaseMS: map[string]int64{"crawl": 1200, "gate": 20},
		AuditMS: map[string]int64{"axe": 30, "keyboard": 40},
	}
	if _, err := Write(st, summary.RunID, runDir, summary, false); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"summary.json", "report.json", "junit.xml", "results.sarif", "summary.md", "report.html"} {
		if _, err := os.Stat(runDir + "/" + name); err != nil {
			t.Errorf("missing %s: %v", name, err)
		}
	}
	blob, err := os.ReadFile(dir + "/latest.json")
	if err != nil {
		t.Fatal(err)
	}
	var pointer map[string]string
	if err := json.Unmarshal(blob, &pointer); err != nil {
		t.Fatal(err)
	}
	if pointer["run_id"] != summary.RunID || !strings.Contains(pointer["summary_json"], "summary.json") {
		t.Fatalf("bad latest pointer: %+v", pointer)
	}
	var got model.Summary
	blob, _ = os.ReadFile(runDir + "/summary.json")
	if err := json.Unmarshal(blob, &got); err != nil {
		t.Fatal(err)
	}
	if got.Profile != "ci-smoke" {
		t.Fatalf("summary profile = %q", got.Profile)
	}
	if got.PhaseMS["crawl"] != 1200 || got.AuditMS["axe"] != 30 {
		t.Fatalf("phase/audit timings missing from summary: %+v", got)
	}
	blob, _ = os.ReadFile(runDir + "/junit.xml")
	var suite junitSuite
	if err := xml.Unmarshal(blob, &suite); err != nil {
		t.Fatal(err)
	}
	props := map[string]string{}
	for _, prop := range suite.Properties.Properties {
		props[prop.Name] = prop.Value
	}
	if props["profile"] != "ci-smoke" || props["partial"] != "true" || props["incomplete"] != "true" {
		t.Fatalf("junit properties wrong: %+v", props)
	}
}

func TestGitHubAnnotationsIncludeOnlyHardFindings(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir + "/run.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	st.AddFinding(model.NewFinding("E_DEAD_CONTROL", "http://x.test/a"))
	st.AddFinding(model.NewFinding("E_CONSOLE_ERROR", "http://x.test/b"))
	path, err := WriteGitHubAnnotations(st, dir)
	if err != nil {
		t.Fatal(err)
	}
	blob, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(blob)
	if !strings.Contains(text, "::error file=http://x.test/a,line=1,title=E_DEAD_CONTROL") {
		t.Fatalf("major finding missing from annotations:\n%s", text)
	}
	if strings.Contains(text, "E_CONSOLE_ERROR") {
		t.Fatalf("minor finding must not be an annotation error:\n%s", text)
	}
}

func TestLatestSymlinkFailureDoesNotFailTheRun(t *testing.T) {
	dir := t.TempDir()
	runDir := dir + "/runs/20260101T000000Z-symlink"
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir+"/latest", 0o755); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(runDir + "/run.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	summary := model.Summary{RunID: "20260101T000000Z-symlink", BaseURL: "http://x.test"}
	if _, err := Write(st, summary.RunID, runDir, summary, false); err != nil {
		t.Fatalf("a blocked symlink must not fail report writing: %v", err)
	}
	blob, err := os.ReadFile(runDir + "/summary.json")
	if err != nil {
		t.Fatal(err)
	}
	var got model.Summary
	if err := json.Unmarshal(blob, &got); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, warning := range append(got.CoverageWarnings, got.NotTested...) {
		if strings.Contains(warning, "latest symlink unavailable") {
			found = true
		}
	}
	if !found {
		t.Fatalf("symlink warning missing from summary: %+v", got)
	}
}

func TestAgentCardIsReadOnlyAndPasteReady(t *testing.T) {
	dir := t.TempDir()
	runDir := dir + "/runs/agent-card"
	os.MkdirAll(runDir, 0o755)
	st, err := store.Open(runDir + "/run.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	summary := model.Summary{RunID: "agent-card", BaseURL: "http://app.test", Counts: map[model.Severity]int{model.Major: 1}}
	if _, err := Write(st, summary.RunID, runDir, summary, false); err != nil {
		t.Fatal(err)
	}
	blob, err := os.ReadFile(runDir + "/agent.md")
	if err != nil {
		t.Fatal(err)
	}
	text := string(blob)
	for _, needle := range []string{"# afford run agent-card", "read-only", "afford serve", "afford mcp"} {
		if !strings.Contains(text, needle) {
			t.Fatalf("agent card missing %q:\n%s", needle, text)
		}
	}
}
