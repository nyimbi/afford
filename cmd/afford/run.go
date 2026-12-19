package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nyimbi/afford/internal/auth"
	"github.com/nyimbi/afford/internal/browser"
	"github.com/nyimbi/afford/internal/config"
	"github.com/nyimbi/afford/internal/fixtures"
	"github.com/nyimbi/afford/internal/gate"
	"github.com/nyimbi/afford/internal/history"
	"github.com/nyimbi/afford/internal/model"
	"github.com/nyimbi/afford/internal/report"
	"github.com/nyimbi/afford/internal/run"
	"github.com/nyimbi/afford/internal/store"
)

func cmdRun(args []string) int {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)

	var (
		baseURL, configPath, out, profile, depth, authMode, loginURL, storageState, username string
		failOn, format, waitForURL, changedRoutesFile, consoleFormat, attachCDP              string
		quiet, printSummaryJSON, githubAnnotations, debugTimings                             bool
	)
	var (
		maxPages, maxDepth, concurrency, timeoutSecs, waitTimeoutSecs, waitIntervalMS, maxRoutesFromDiff int
		shardIndex, shardTotal                                                                           int
	)
	var (
		allowDestructive, allowDelete, allowSideEffects, noSubmit, headful, embedImages, noPrompt bool
		visualEnabled, updateBaseline, accept, noBaseline, failOnIncomplete, noScreenshot         bool
		discover, readOnlyRun, noDedupeLinks                                                      bool
	)
	var baselinePath, suppressPath string

	fs.StringVar(&baseURL, "base-url", "", "target application")
	fs.StringVar(&baseURL, "u", "", "alias for --base-url")
	fs.StringVar(&configPath, "config", "", "TOML configuration file")
	fs.StringVar(&configPath, "c", "", "alias for --config")
	fs.StringVar(&profile, "profile", "", "thorough | ci-standard | ci-smoke")
	fs.StringVar(&out, "out", "", "artifact directory")
	fs.StringVar(&out, "o", "", "alias for --out")
	fs.StringVar(&depth, "depth", "", "smoke | standard | deep")
	fs.IntVar(&maxPages, "max-pages", -1, "page budget")
	fs.IntVar(&maxDepth, "max-depth", -1, "link depth")
	fs.IntVar(&concurrency, "concurrency", -1, "parallel contexts")
	fs.StringVar(&authMode, "auth", "", "none | form | basic | bearer | storage")
	fs.StringVar(&loginURL, "login-url", "", "login page path")
	fs.StringVar(&storageState, "storage-state", "", "reuse a saved session")
	fs.StringVar(&username, "username", "", "username (or AFFORD_USERNAME)")
	fs.BoolVar(&allowDestructive, "allow-destructive", false, "click destructive controls (both grants below)")
	fs.BoolVar(&allowDelete, "allow-delete", false, "click controls that delete or erase data")
	fs.BoolVar(&allowSideEffects, "allow-side-effects", false, "click pay/send/publish/logout/approve controls")
	fs.BoolVar(&noSubmit, "no-submit", false, "never submit a form")
	fs.BoolVar(&headful, "headful", false, "show the browser")
	fs.BoolVar(&visualEnabled, "visual", false, "compare screenshots against the baseline store")
	fs.BoolVar(&updateBaseline, "update-baseline", false, "write current screenshots as the new baseline")
	fs.BoolVar(&accept, "accept", false, "write the current findings as the findings baseline")
	fs.BoolVar(&noBaseline, "no-baseline", false, "ignore the findings baseline and suppression file")
	fs.StringVar(&baselinePath, "baseline", "", "findings baseline file")
	fs.StringVar(&suppressPath, "suppress", "", "suppression file")
	fs.BoolVar(&embedImages, "embed-images", false, "inline screenshots")
	fs.BoolVar(&noPrompt, "no-prompt", false, "never prompt for credentials")
	fs.IntVar(&timeoutSecs, "timeout", -1, "hard wall in seconds")
	fs.StringVar(&waitForURL, "wait-for-url", "", "app URL polled before the browser starts")
	fs.IntVar(&waitTimeoutSecs, "wait-timeout", -1, "seconds to wait for the app (0 disables)")
	fs.IntVar(&waitIntervalMS, "wait-interval-ms", -1, "poll interval for --wait-timeout")
	fs.StringVar(&failOn, "fail-on", "critical", "blocker|critical|major|minor|info|never")
	fs.BoolVar(&failOnIncomplete, "fail-on-incomplete", false, "exit 3 when the run is partial")
	fs.BoolVar(&noScreenshot, "no-screenshot", false, "skip page screenshots")
	fs.BoolVar(&readOnlyRun, "read-only", false, "capture and crawl without probing controls or forms")
	fs.BoolVar(&noDedupeLinks, "no-dedupe-links", false, "probe every link instance instead of verifying repeats over HTTP")
	fs.StringVar(&attachCDP, "attach-cdp", "", "attach to a running Chrome DevTools endpoint (implies --read-only)")
	fs.BoolVar(&printSummaryJSON, "print-summary-json", false, "print one machine-readable result object")
	fs.StringVar(&format, "format", "text", "console summary format: text | json")
	fs.StringVar(&consoleFormat, "console-format", "", "alias for --format")
	fs.BoolVar(&githubAnnotations, "github-annotations", false, "write github-annotations.txt")
	fs.BoolVar(&debugTimings, "debug-timings", false, "print phase timings to stderr")
	fs.StringVar(&changedRoutesFile, "changed-routes-file", "", "newline-delimited routes to scan")
	fs.IntVar(&maxRoutesFromDiff, "max-routes-from-diff", -1, "cap routes read from --changed-routes-file")
	fs.BoolVar(&discover, "discover", false, "crawl links beyond a changed-routes list")
	fs.IntVar(&shardIndex, "shard-index", -1, "zero-based shard index")
	fs.IntVar(&shardTotal, "shard-total", -1, "number of shards")
	fs.BoolVar(&quiet, "quiet", false, "no console summary")

	if err := fs.Parse(args); err != nil {
		return 2
	}
	seen := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { seen[f.Name] = true })

	cfg, err := config.Load(configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "afford: %v\n", err)
		return 2
	}
	if profile != "" {
		cfg.Run.Profile = profile
	}
	if err := cfg.ApplyProfile(cfg.Run.Profile); err != nil {
		fmt.Fprintf(os.Stderr, "afford: %v\n", err)
		return 2
	}
	if baseURL != "" {
		cfg.Run.BaseURL = baseURL
	}
	if out != "" {
		cfg.Run.Out = out
	}
	if depth != "" {
		cfg.Run.Depth = depth
	}
	if maxPages >= 0 {
		cfg.Limits.MaxPages = maxPages
	}
	if maxDepth >= 0 {
		cfg.Limits.MaxDepth = maxDepth
	}
	if concurrency > 0 {
		cfg.Limits.Concurrency = concurrency
	}
	if authMode != "" {
		cfg.Auth.Mode = authMode
	}
	if loginURL != "" {
		cfg.Auth.LoginURL = loginURL
	}
	if storageState != "" {
		cfg.Auth.StorageState = storageState
	}
	if allowDestructive {
		cfg.Safety.AllowDestructive = true
	}
	if allowDelete {
		cfg.Safety.AllowDelete = true
	}
	if allowSideEffects {
		cfg.Safety.AllowSideEffects = true
	}
	if noSubmit {
		cfg.Safety.SubmitForms = false
	}
	if headful {
		cfg.Run.Headful = true
	}
	if embedImages {
		cfg.Run.EmbedImages = true
	}
	if visualEnabled || updateBaseline {
		cfg.Visual.Enabled = true
	}
	if updateBaseline {
		cfg.Visual.UpdateBaseline = true
	}
	if timeoutSecs >= 0 {
		cfg.Run.TimeoutSecs = timeoutSecs
	}
	if waitForURL != "" {
		cfg.Run.WaitForURL = waitForURL
	}
	if waitTimeoutSecs >= 0 {
		cfg.Run.WaitTimeoutSecs = waitTimeoutSecs
	}
	if waitIntervalMS > 0 {
		cfg.Run.WaitIntervalMS = waitIntervalMS
	}
	if seen["fail-on-incomplete"] {
		cfg.Run.FailOnIncomplete = failOnIncomplete
	}
	if seen["no-screenshot"] {
		cfg.Run.Screenshot = !noScreenshot
	}
	if attachCDP != "" {
		cfg.Run.AttachCDP = attachCDP
		cfg.Run.ReadOnly = true
		cfg.Auth.Mode = "none"
		cfg.Limits.Concurrency = 1
		cfg.Run.Viewports = nil
		cfg.Auth.Profiles = nil
	}
	if seen["read-only"] {
		cfg.Run.ReadOnly = readOnlyRun
	}
	if seen["no-dedupe-links"] {
		cfg.Run.DedupeLinks = !noDedupeLinks
	}
	if changedRoutesFile != "" {
		cfg.Run.ChangedRoutesFile = changedRoutesFile
	}
	if maxRoutesFromDiff >= 0 {
		cfg.Run.MaxRoutesFromDiff = maxRoutesFromDiff
	}
	if seen["discover"] {
		cfg.Run.Discover = discover
	}
	if shardIndex >= 0 {
		cfg.Run.ShardIndex = shardIndex
	}
	if shardTotal > 0 {
		cfg.Run.ShardTotal = shardTotal
	}
	if baselinePath != "" {
		cfg.Baseline.File = baselinePath
	}
	if suppressPath != "" {
		cfg.Baseline.SuppressFile = suppressPath
	}
	if noBaseline {
		cfg.Baseline.Disabled = true
		cfg.Baseline.SuppressFile = ""
	}
	if accept {
		if cfg.Baseline.Disabled {
			fmt.Fprintln(os.Stderr, "afford: --accept and --no-baseline contradict each other")
			return 2
		}
		cfg.Baseline.Accept = true
	}
	if username != "" {
		_ = os.Setenv("AFFORD_USERNAME", username)
	}
	if err := cfg.Validate(); err != nil {
		fmt.Fprintf(os.Stderr, "afford: %v\n", err)
		return 2
	}
	if !validFailOn(failOn) {
		fmt.Fprintf(os.Stderr, "afford: --fail-on must be one of blocker, critical, major, minor, info, never\n")
		return 2
	}
	if consoleFormat != "" {
		format = consoleFormat
	}
	if format != "text" && format != "json" {
		fmt.Fprintf(os.Stderr, "afford: --format must be text or json\n")
		return 2
	}
	if format == "json" {
		quiet = true
	}
	if err := cfg.CheckMutationGuard(); err != nil {
		fmt.Fprintf(os.Stderr, "afford: %v\n", err)
		return 2
	}

	// A malformed suppression file is a configuration error, found before a
	// browser starts rather than after the crawl.
	if _, err := gate.LoadRules(cfg.Baseline.SuppressFile, time.Now().UTC()); err != nil {
		fmt.Fprintf(os.Stderr, "afford: %v\n", err)
		return 2
	}
	if _, err := gate.Load(cfg.Baseline.File); err != nil && !cfg.Baseline.Disabled {
		fmt.Fprintf(os.Stderr, "afford: %v\n", err)
		return 2
	}

	runID := time.Now().UTC().Format("20060102T150405Z") + "-" + randomHex(3)
	baseDir := filepath.Join(cfg.Run.Out, "runs", runID)
	if err := os.MkdirAll(baseDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "afford: %v\n", err)
		return 3
	}
	if err := config.Save(filepath.Join(baseDir, "run.toml"), cfg); err != nil {
		fmt.Fprintf(os.Stderr, "afford: save effective config: %v\n", err)
		return 3
	}
	st, err := store.Open(filepath.Join(baseDir, "run.jsonl"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "afford: %v\n", err)
		return 3
	}
	defer st.Close()

	ctx := context.Background()
	cancel := func() {}
	if cfg.Run.TimeoutSecs > 0 {
		ctx, cancel = context.WithTimeout(ctx, time.Duration(cfg.Run.TimeoutSecs)*time.Second)
	}
	defer cancel()

	if !quiet {
		fmt.Printf("afford → %s\n", cfg.Run.BaseURL)
		fmt.Printf("        profile %s · pages≤%d · depth≤%d · %s payloads · concurrency %d\n",
			cfg.Run.Profile, cfg.Limits.MaxPages, cfg.Limits.MaxDepth, cfg.Run.Depth, cfg.Limits.Concurrency)
	}
	waitResult, err := run.WaitForReady(ctx, cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "afford: %v\n", err)
		return 3
	}

	host, err := browser.New(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "afford: %v\n", err)
		return 3
	}
	defer host.Close()

	hooks := fixtures.New(cfg.Fixtures, runID, cfg.Run.BaseURL)
	if err := hooks.Setup(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "afford: fixtures setup: %v\n", err)
		_ = hooks.Teardown()
		return 3
	}
	defer func() {
		if err := hooks.Teardown(); err != nil {
			fmt.Fprintf(os.Stderr, "afford: fixtures teardown: %v\n", err)
		}
	}()

	authStart := time.Now()
	authResult, err := auth.Authenticate(host, cfg, !noPrompt)
	if err != nil {
		fmt.Fprintf(os.Stderr, "afford: authentication: %v\n", err)
		return 3
	}
	authMS := time.Since(authStart).Milliseconds()

	runner := run.New(cfg, st, runID, baseDir, ctx)
	summary, err := runner.Run(host, authResult)
	if err != nil {
		fmt.Fprintf(os.Stderr, "afford: run: %v\n", err)
		return 3
	}
	summary.WaitedMS = waitResult.ElapsedMS
	if summary.PhaseMS == nil {
		summary.PhaseMS = map[string]int64{}
	}
	summary.PhaseMS["wait"] = waitResult.ElapsedMS
	summary.PhaseMS["auth"] = authMS
	if debugTimings {
		for name, ms := range summary.PhaseMS {
			fmt.Fprintf(os.Stderr, "[timing] %-14s %dms\n", name, ms)
		}
	}

	reportPath, err := report.Write(st, runID, baseDir, summary, cfg.Run.EmbedImages)
	if err != nil {
		fmt.Fprintf(os.Stderr, "afford: write report: %v\n", err)
		return 3
	}

	histPath := filepath.Join(cfg.Run.Out, "history.jsonl")
	pagesNow, _ := st.Snapshot()
	entry := history.Build(summary, pagesNow)
	prior, _ := history.Load(histPath)
	if err := history.Append(histPath, entry); err != nil {
		fmt.Fprintf(os.Stderr, "afford: history: %v\n", err)
	}
	if githubAnnotations {
		if path, err := report.WriteGitHubAnnotations(st, baseDir); err != nil {
			fmt.Fprintf(os.Stderr, "afford: github annotations: %v\n", err)
		} else if !quiet {
			fmt.Printf("annotations %s\n", path)
		}
	}

	if !quiet {
		fmt.Println()
		for _, level := range levels {
			fmt.Printf("%-9s %d\n", level, summary.Counts[level])
		}
		if line := baselineLine(summary); line != "" {
			fmt.Println(line)
		}
		fmt.Printf("\npages %d · controls %d/%d · forms %d/%d · payloads %d\n",
			summary.PagesVisited, summary.ControlsProbed, summary.ControlsTotal,
			summary.FormsProbed, summary.FormsTotal, summary.PayloadsSent)
		if len(summary.NotTested) > 0 {
			fmt.Printf("not tested: %s\n", strings.Join(summary.NotTested, "; "))
		}
		fmt.Println("history: " + history.Delta(entry, history.Previous(prior, entry.BaseURL, entry.RunID)))
		fmt.Printf("report %s\n", reportPath)
	}

	exitCode := 0
	switch {
	case summary.PagesVisited == 0:
		fmt.Fprintln(os.Stderr, "afford: no page could be captured; treating the run as failed")
		exitCode = 3
	case cfg.Baseline.Accept:
		fmt.Printf("baseline written to %s\n", cfg.Baseline.File)
		exitCode = 0
	case summary.DeadlineReached || (cfg.Run.FailOnIncomplete && summary.Incomplete):
		if !quiet {
			fmt.Fprintf(os.Stderr, "afford: run incomplete: %s\n", summary.PartialReason)
		}
		exitCode = 3
	default:
		if tripped := trippedLevels(summary.Counts, failOn); len(tripped) > 0 {
			if !quiet {
				fmt.Printf("failing on %v\n", tripped)
			}
			exitCode = 1
		}
	}
	if printSummaryJSON || format == "json" || consoleFormat == "json" {
		blob, _ := json.Marshal(map[string]any{
			"exit_code": exitCode,
			"run_dir":   filepath.ToSlash(baseDir),
			"run_id":    runID,
			"summary":   summary,
		})
		fmt.Println(string(blob))
	}
	if !quiet {
		fmt.Printf("summary %s\n", filepath.Join(baseDir, "summary.json"))
		fmt.Printf("run %s\n", baseDir)
	}
	return exitCode
}

func baselineLine(s model.Summary) string {
	var parts []string
	if b := s.Baseline; b != nil && !b.Accepted {
		parts = append(parts, fmt.Sprintf("baseline: %d new · %d known · %d fixed", b.New, b.Known, len(b.Fixed)))
	}
	if s.Suppressed > 0 {
		parts = append(parts, fmt.Sprintf("%d suppressed", s.Suppressed))
	}
	if s.Unconfirmed > 0 {
		parts = append(parts, fmt.Sprintf("%d unconfirmed (reported, not gating)", s.Unconfirmed))
	}
	return strings.Join(parts, " · ")
}

func validFailOn(level string) bool {
	if level == "never" {
		return true
	}
	for _, l := range levels {
		if string(l) == level {
			return true
		}
	}
	return false
}

// trippedLevels returns the severities at or above the threshold that fired.
func trippedLevels(counts map[model.Severity]int, threshold string) []string {
	if threshold == "never" {
		return nil
	}
	var out []string
	for _, level := range levels {
		if counts[level] > 0 {
			out = append(out, string(level))
		}
		if string(level) == threshold {
			break
		}
	}
	return out
}

func randomHex(n int) string {
	blob := make([]byte, n)
	if _, err := rand.Read(blob); err != nil {
		return fmt.Sprintf("%06d", time.Now().UnixNano()%1_000_000)
	}
	return hex.EncodeToString(blob)
}
