// afford crawls a running web app, exercises every affordance, and reports what
// breaks. Exit codes: 0 clean, 1 findings at or above --fail-on, 2 usage or
// configuration, 3 the run could not complete.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mxschmitt/playwright-go"

	"github.com/nyimbi/afford/internal/config"
	"github.com/nyimbi/afford/internal/history"
	"github.com/nyimbi/afford/internal/model"
)

// version is overridden at release time: -ldflags "-X main.version=X.Y.Z".
var version = "0.1.0"

var levels = []model.Severity{model.Blocker, model.Critical, model.Major, model.Minor, model.Info}

func main() {
	os.Exit(dispatch(os.Args[1:]))
}

func dispatch(args []string) int {
	if len(args) == 0 {
		usage()
		return 2
	}
	switch args[0] {
	case "run":
		return cmdRun(args[1:])
	case "mcp":
		return cmdMCP(args[1:])
	case "init":
		return cmdInit(args[1:])
	case "install":
		return cmdInstall()
	case "history":
		return cmdHistory(os.Args[2:])
	case "checks":
		return cmdChecks(args[1:])
	case "validate":
		return cmdValidate(args[1:])
	case "doctor":
		return cmdDoctor(args[1:])
	case "merge":
		return cmdMerge(args[1:])
	case "resume":
		return cmdResume(args[1:])
	case "serve":
		return cmdServe(args[1:])
	case "version", "--version", "-v":
		fmt.Println("afford " + version)
		return 0
	case "help", "--help", "-h", "usage":
		usage()
		return 0
	}
	fmt.Fprintf(os.Stderr, "afford: unknown command %q\n\n", args[0])
	usage()
	return 2
}

func usage() {
	fmt.Fprint(os.Stderr, `afford — crawl a web app, exercise every affordance, report what breaks.

  afford run --base-url http://localhost:3000 [options]
  afford mcp --config afford.toml     # MCP server on stdio, for agents
  afford init [--base-url URL] [--path afford.toml]
  afford install          # download the Playwright browser once
  afford checks [--json]  # every check afford performs, worst first
  afford validate [--config afford.toml]  # check config before a run
  afford doctor [--config afford.toml]    # browser, app and output checks
  afford merge --runs a,b,c --out DIR     # combine sharded run reports
  afford resume --run DIR                 # continue an interrupted run
  afford serve [--out DIR] [--listen ADDR | --socket PATH]  # read-only HTTP view
  afford history [--out DIR]  recent runs and how each moved
  afford version

Run options:
  --config PATH          TOML configuration (defaults to none)
  --profile NAME         thorough | ci-standard | ci-smoke
  --out DIR              artifacts root (default .afford)
  --depth MODE           smoke | standard | deep
  --max-pages N          page budget (default 200)
  --max-depth N          link depth (default 4)
  --concurrency N        parallel browser contexts (default 3)
  --auth MODE            none | form | basic | bearer | storage | script
  --login-url PATH       login page path (default /login)
  --storage-state PATH   reuse a saved session
  --username NAME        username (or AFFORD_USERNAME)
  --allow-delete         click controls that delete or erase data
  --allow-side-effects   click pay/send/publish/logout/approve controls
  --allow-destructive    both of the above (umbrella)
  --no-submit            never submit a form
  --no-prompt            fail instead of asking for credentials
  --headful              show the browser
  --embed-images         inline screenshots in the HTML report
  --visual               compare screenshots against the baseline store
  --update-baseline      write current screenshots as the new baseline
  --accept               write the current findings as the findings baseline (exit 0)
  --baseline PATH        findings baseline file (default .afford/findings-baseline.json)
  --no-baseline          ignore the findings baseline and suppression file
  --suppress PATH        suppression file (default afford.suppress.toml)
  --timeout SECONDS      hard wall for the whole run (0 disables)
  --read-only            capture and crawl without probing controls or forms
  --no-dedupe-links      probe every link instance instead of verifying repeats
  --changed-routes-file PATH  scan only the routes listed in PATH
  --max-routes-from-diff N    cap routes read from that file (default 50)
  --discover             with a changed-routes file, crawl links beyond it
  --shard-index N        zero-based shard index
  --shard-total N        number of shards
  --wait-for-url URL     app URL polled before the browser starts
  --wait-timeout SECONDS how long to wait for the app (0 disables)
  --wait-interval-ms N   poll interval for --wait-timeout (default 1000)
  --fail-on LEVEL        blocker | critical | major | minor | info | never
  --fail-on-incomplete   exit 3 when budgets or the deadline leave work untested
  --no-screenshot        skip page screenshots
  --print-summary-json   print one machine-readable result object to stdout
  --format text|json     console summary format (default text)
  --github-annotations   write github-annotations.txt for CI
  --debug-timings        print phase timings to stderr
  --quiet                no console summary; artifacts only

MCP options:
  --config PATH          same configuration as run
  --base-url URL         the origin the server is allowed to open
  --allow-delete         allow the agent to delete or erase data
  --allow-side-effects   allow pay/send/publish/logout controls
  --allow-destructive    both of the above (umbrella)
  --allow-any-host       drop the SSRF host allowlist (dangerous)
  Credentials are read from AFFORD_USERNAME / AFFORD_PASSWORD; the server
  never prompts.

Exit codes: 0 clean, 1 findings at or above --fail-on, 2 usage/config, 3 run failed.
`)
}

func cmdInstall() int {
	if err := playwright.Install(); err != nil {
		fmt.Fprintf(os.Stderr, "afford: install browsers: %v\n", err)
		return 3
	}
	fmt.Println("browsers installed")
	return 0
}

func cmdChecks(args []string) int {
	fs := flag.NewFlagSet("checks", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	var asJSON bool
	fs.BoolVar(&asJSON, "json", false, "print the catalogue as JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	specs := model.Specs()
	if asJSON {
		blob, err := json.MarshalIndent(specs, "", "  ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "afford: %v\n", err)
			return 3
		}
		fmt.Println(string(blob))
		return 0
	}
	for _, spec := range specs {
		fmt.Printf("%-8s %-30s %s\n", spec.Severity, spec.Code, spec.Title)
	}
	fmt.Printf("\n%d checks\n", len(specs))
	return 0
}

func cmdInit(args []string) int {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	var path, baseURL string
	var force bool
	fs.StringVar(&path, "path", "afford.toml", "where to write the config")
	fs.StringVar(&path, "p", "afford.toml", "alias for --path")
	fs.StringVar(&baseURL, "base-url", "http://localhost:3000", "target application")
	fs.StringVar(&baseURL, "u", "http://localhost:3000", "alias for --base-url")
	fs.BoolVar(&force, "force", false, "overwrite an existing file")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if _, err := os.Stat(path); err == nil && !force {
		fmt.Fprintf(os.Stderr, "afford: %s exists; pass --force to overwrite\n", path)
		return 1
	}
	body := strings.Replace(config.Example, "http://localhost:3000", baseURL, 1)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "afford: %v\n", err)
		return 2
	}
	fmt.Println("wrote " + path)
	return 0
}

func cmdHistory(args []string) int {
	fs := flag.NewFlagSet("history", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	out := fs.String("out", ".afford", "output directory the runs were written to")
	n := fs.Int("n", 10, "how many recent runs to show")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	entries, err := history.Load(filepath.Join(*out, "history.jsonl"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "afford: %v\n", err)
		return 3
	}
	if len(entries) == 0 {
		fmt.Println("no runs recorded in " + *out)
		return 0
	}
	if len(entries) > *n {
		entries = entries[len(entries)-*n:]
	}
	for i, e := range entries {
		var prev *history.Entry
		if i > 0 {
			prev = &entries[i-1]
		}
		fmt.Printf("%s  %s  pages %d  blocker %d critical %d major %d  load p95 %dms\n    %s\n",
			e.At.Format("2006-01-02 15:04"), e.RunID, e.Pages,
			e.Counts["blocker"], e.Counts["critical"], e.Counts["major"], e.LoadP95MS,
			history.Delta(e, prev))
	}
	return 0
}
