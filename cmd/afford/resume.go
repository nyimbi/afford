package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/nyimbi/afford/internal/auth"
	"github.com/nyimbi/afford/internal/browser"
	"github.com/nyimbi/afford/internal/config"
	"github.com/nyimbi/afford/internal/fixtures"
	"github.com/nyimbi/afford/internal/history"
	"github.com/nyimbi/afford/internal/report"
	"github.com/nyimbi/afford/internal/run"
	"github.com/nyimbi/afford/internal/store"
)

func cmdResume(args []string) int {
	fs := flag.NewFlagSet("resume", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	var runDir, failOn string
	fs.StringVar(&runDir, "run", "", "run directory to resume")
	fs.StringVar(&failOn, "fail-on", "critical", "blocker|critical|major|minor|info|never")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if runDir == "" {
		fmt.Fprintln(os.Stderr, "afford: resume needs --run <run-directory>")
		return 2
	}
	cfg, err := config.Load(filepath.Join(runDir, "run.toml"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "afford: resume config: %v\n", err)
		return 2
	}
	if err := cfg.Validate(); err != nil {
		fmt.Fprintf(os.Stderr, "afford: resume config: %v\n", err)
		return 2
	}
	cp, err := run.LoadCheckpoint(filepath.Join(runDir, "checkpoint.json"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "afford: resume checkpoint: %v\n", err)
		return 2
	}
	runID := filepath.Base(filepath.Clean(runDir))
	ctx := context.Background()
	cancel := func() {}
	if cfg.Run.TimeoutSecs > 0 {
		ctx, cancel = context.WithTimeout(ctx, time.Duration(cfg.Run.TimeoutSecs)*time.Second)
	}
	defer cancel()
	st, err := store.Open(filepath.Join(runDir, "run.jsonl"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "afford: resume store: %v\n", err)
		return 3
	}
	defer st.Close()
	hooks := fixtures.New(cfg.Fixtures, runID, cfg.Run.BaseURL)
	if err := hooks.Setup(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "afford: fixtures setup: %v\n", err)
		return 3
	}
	defer func() {
		if err := hooks.Teardown(); err != nil {
			fmt.Fprintf(os.Stderr, "afford: fixtures teardown: %v\n", err)
		}
	}()
	host, err := browser.New(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "afford: %v\n", err)
		return 3
	}
	defer host.Close()
	session, err := auth.Authenticate(host, cfg, false)
	if err != nil {
		fmt.Fprintf(os.Stderr, "afford: authentication: %v\n", err)
		return 3
	}
	runner := run.New(cfg, st, runID, runDir, ctx)
	runner.ResumeFrom(cp)
	summary, err := runner.Run(host, session)
	if err != nil {
		fmt.Fprintf(os.Stderr, "afford: resume: %v\n", err)
		return 3
	}
	if _, err := report.Write(st, runID, runDir, summary, cfg.Run.EmbedImages); err != nil {
		fmt.Fprintf(os.Stderr, "afford: write report: %v\n", err)
		return 3
	}
	pages, _ := st.Snapshot()
	_ = history.Append(filepath.Join(cfg.Run.Out, "history.jsonl"), history.Build(summary, pages))
	exitCode := 0
	if summary.DeadlineReached || (cfg.Run.FailOnIncomplete && summary.Incomplete) {
		exitCode = 3
	} else if tripped := trippedLevels(summary.Counts, failOn); len(tripped) > 0 {
		exitCode = 1
	}
	findingCount := 0
	for _, n := range summary.Counts {
		findingCount += n
	}
	fmt.Printf("resumed %s: %d page(s), %d finding(s), exit %d\n",
		runID, summary.PagesVisited, findingCount, exitCode)
	return exitCode
}
