package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nyimbi/afford/internal/model"
	"github.com/nyimbi/afford/internal/report"
	"github.com/nyimbi/afford/internal/store"
)

func cmdMerge(args []string) int {
	fs := flag.NewFlagSet("merge", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	var runs, out string
	fs.StringVar(&runs, "runs", "", "comma-separated run directories or report.json paths")
	fs.StringVar(&out, "out", ".afford", "artifact root for the merged run")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(runs) == "" {
		fmt.Fprintln(os.Stderr, "afford: merge needs --runs a,b,c")
		return 2
	}
	var payloads []report.Payload
	for _, item := range strings.Split(runs, ",") {
		path := strings.TrimSpace(item)
		if path == "" {
			continue
		}
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			path = filepath.Join(path, "report.json")
		}
		blob, err := os.ReadFile(path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "afford: read %s: %v\n", path, err)
			return 2
		}
		var p report.Payload
		if err := json.Unmarshal(blob, &p); err != nil {
			fmt.Fprintf(os.Stderr, "afford: parse %s: %v\n", path, err)
			return 2
		}
		payloads = append(payloads, p)
	}
	if len(payloads) == 0 {
		fmt.Fprintln(os.Stderr, "afford: no run payloads to merge")
		return 2
	}
	runID := "merged-" + time.Now().UTC().Format("20060102T150405Z")
	baseDir := filepath.Join(out, "runs", runID)
	if err := os.MkdirAll(baseDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "afford: %v\n", err)
		return 3
	}
	st, err := store.Open(filepath.Join(baseDir, "run.jsonl"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "afford: %v\n", err)
		return 3
	}
	defer st.Close()
	seenPages := map[string]bool{}
	summary := payloads[0].Summary
	summary.RunID = runID
	summary.StartedAt = time.Now().UTC()
	for _, p := range payloads {
		for _, page := range p.Pages {
			if seenPages[page.URL] {
				continue
			}
			seenPages[page.URL] = true
			st.AddPage(page)
		}
		for _, f := range p.Findings {
			st.AddFinding(f)
		}
		for _, link := range p.Links {
			st.AddLink(link)
		}
		for k, v := range p.Summary.PhaseMS {
			if summary.PhaseMS == nil {
				summary.PhaseMS = map[string]int64{}
			}
			summary.PhaseMS["merged_"+k] += v
		}
	}
	summary.PagesVisited = len(seenPages)
	summary.PagesDiscovered = len(seenPages)
	summary.FinishedAt = time.Now().UTC()
	summary.Counts = map[model.Severity]int{}
	summary.Totals = map[model.Severity]int{}
	_, findings := st.Snapshot()
	for _, f := range findings {
		summary.Totals[f.Severity]++
		if f.Gates() {
			summary.Counts[f.Severity]++
		}
	}
	if _, err := report.Write(st, runID, baseDir, summary, false); err != nil {
		fmt.Fprintf(os.Stderr, "afford: write merged report: %v\n", err)
		return 3
	}
	fmt.Printf("merged %d run(s) into %s\n", len(payloads), baseDir)
	return 0
}
