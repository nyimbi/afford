// Package run is the crawl/probe loop.
//
// A shared work queue: every page is captured once, its links feed the queue,
// and its controls are probed from fresh loads. Findings are written as they are
// produced, so a crash leaves a usable partial run.
package run

import (
	"context"
	"crypto/sha1"
	"sync"
	"time"

	"github.com/mxschmitt/playwright-go"

	"github.com/nyimbi/afford/internal/auth"
	"github.com/nyimbi/afford/internal/browser"
	"github.com/nyimbi/afford/internal/config"
	"github.com/nyimbi/afford/internal/discover"
	"github.com/nyimbi/afford/internal/model"
	"github.com/nyimbi/afford/internal/plan"
	"github.com/nyimbi/afford/internal/store"
)

type Item struct {
	URL    string
	Depth  int
	Parent string
}

// found is a URL discovered while visiting a page, with the depth it should be
// enqueued at. Carrying the depth matters: hardcoding zero made every page
// depth 0 and disarmed both the depth budget and the deep-link check.
type found struct {
	URL   string
	Depth int
}

type stats struct {
	pagesVisited    int
	pagesFailed     int
	controlsTotal   int
	controlsProbed  int
	formsTotal      int
	formsProbed     int
	inputsSwept     int
	payloadsSent    int
	authRedirects   int
	controlsSkipped int
	reprobes        int
	deduped         int
	linkChecks      int
}

type Runner struct {
	cfg     config.Config
	store   *store.Store
	runID   string
	baseDir string
	ctx     context.Context

	mu             sync.Mutex
	seen           map[string]bool
	templateCounts map[string]int
	stats          stats
	notTested      map[string]int
	skipped        map[string]int
	started        time.Time
	visitPage      func(playwright.BrowserContext, Item) []found

	host       *browser.Host
	session    auth.Result
	sessionGen int
	refreshes  int
	sessionMu  sync.Mutex
	reauthFlag map[string]bool   // page URL → a re-login was requested for it
	reauthDone map[string]bool   // page URL → it already had its one retry
	unstable   map[string]string // page URL → why two captures disagreed
	rateLimits int
	affordance map[string][]string // page URL → sorted visible control keys, primary role
	pagesSeen  []string            // URLs visited, for viewport and role passes

	deadlineReached     bool
	partialReason       string
	authRefreshes       int
	authRefreshFailures int
	scans               int
	phaseMS             map[string]int64
	auditMS             map[string]int64
	a11yTemplates       map[string]bool
	keyboardTemplates   map[string]bool
	checkedLinks        map[string]bool
	plan                *plan.State
	restricted          bool
	resumo              *Checkpoint
	resumeVisited       map[string]bool

	contexts         chan workerContext
	ownedMu          sync.Mutex
	owned            []playwright.BrowserContext
	onContextCreated func()
}

func New(cfg config.Config, st *store.Store, runID, baseDir string, ctx context.Context) *Runner {
	runner := &Runner{
		cfg: cfg, store: st, runID: runID, baseDir: baseDir, ctx: ctx,
		seen: map[string]bool{}, templateCounts: map[string]int{},
		notTested: map[string]int{}, skipped: map[string]int{},
		reauthFlag: map[string]bool{}, reauthDone: map[string]bool{},
		unstable: map[string]string{}, affordance: map[string][]string{},
		phaseMS: map[string]int64{}, a11yTemplates: map[string]bool{}, keyboardTemplates: map[string]bool{}, checkedLinks: map[string]bool{},
		plan: plan.NewState(),
	}
	runner.visitPage = runner.visit
	return runner
}

func (r *Runner) enqueue(next *[]Item, raw string, depth int, parent, how string) {
	url := discover.Normalize(raw)
	if !discover.InScope(url, r.cfg) {
		r.bump(r.notTested, "outside scope or off-origin", 1)
		return
	}
	if r.resumeVisited[url] {
		return
	}
	if r.cfg.Run.ShardTotal > 1 {
		sum := sha1.Sum([]byte(url))
		if int(sum[0])%r.cfg.Run.ShardTotal != r.cfg.Run.ShardIndex {
			return
		}
	}
	if depth > r.cfg.Limits.MaxDepth {
		r.bump(r.notTested, "beyond max depth", 1)
		return
	}
	template := discover.Template(url)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.seen[url] {
		return
	}
	if len(r.seen) >= r.cfg.Limits.MaxPages {
		r.notTested["page budget exhausted"]++
		return
	}
	if r.templateCounts[template] >= r.cfg.Limits.MaxInstancesPerTemplate {
		r.notTested["template instance cap"]++
		return
	}
	r.seen[url] = true
	r.templateCounts[template]++
	*next = append(*next, Item{URL: url, Depth: depth, Parent: parent})
}

func (r *Runner) crawl(frontier []Item) {
	var mu sync.Mutex
	cond := sync.NewCond(&mu)
	queue := append([]Item(nil), frontier...)
	active := 0
	var discovered []Item

	appendDiscovered := func(url string, depth int) {
		if r.restricted {
			return
		}
		var next []Item
		r.enqueue(&next, url, depth, "", "discovered")
		if len(next) == 0 {
			return
		}
		mu.Lock()
		queue = append(queue, next...)
		cond.Broadcast()
		mu.Unlock()
	}

	for i := 0; i < r.cfg.Limits.Concurrency; i++ {
		go func() {
			for {
				mu.Lock()
				for len(queue) == 0 && active > 0 && r.ctx.Err() == nil {
					cond.Wait()
				}
				if r.ctx.Err() != nil {
					r.markDeadline(len(queue))
					queue = nil
					cond.Broadcast()
					mu.Unlock()
					return
				}
				if len(queue) == 0 && active == 0 {
					cond.Broadcast()
					mu.Unlock()
					return
				}
				item := queue[0]
				queue = queue[1:]
				active++
				mu.Unlock()

				items := r.visitIsolated(item)

				mu.Lock()
				active--
				discovered = discovered[:0]
				for _, f := range items {
					discovered = append(discovered, Item{URL: f.URL, Depth: f.Depth})
				}
				pending := append([]Item(nil), discovered...)
				mu.Unlock()

				for _, it := range pending {
					appendDiscovered(it.URL, it.Depth)
				}

				mu.Lock()
				cond.Broadcast()
				mu.Unlock()
			}
		}()
	}

	mu.Lock()
	for active > 0 || len(queue) > 0 {
		cond.Wait()
	}
	mu.Unlock()
}

func (r *Runner) Run(host *browser.Host, authResult auth.Result) (model.Summary, error) {
	r.started = time.Now().UTC()
	r.host = host
	r.session = authResult
	phaseStart := time.Now()
	r.contexts = make(chan workerContext, r.cfg.Limits.Concurrency)
	for i := 0; i < r.cfg.Limits.Concurrency; i++ {
		wc, err := r.newWorkerContext()
		if err != nil {
			r.closeContexts()
			return model.Summary{}, err
		}
		r.contexts <- wc
	}
	defer r.closeContexts()
	var frontier []Item
	if r.resumo != nil {
		r.restricted = false
		for _, u := range r.resumo.Pending {
			r.enqueue(&frontier, u, 1, "", "resume")
		}
	} else if routes, ok := r.changedRoutes(); ok {
		r.restricted = !r.cfg.Run.Discover
		for _, route := range routes {
			r.enqueue(&frontier, route, 1, "", "changed")
		}
	} else {
		r.enqueue(&frontier, r.cfg.Run.BaseURL, 0, "", "seed")
	}
	r.crawl(frontier)
	r.addPhase("crawl", phaseStart)

	// Routes the link crawl never reached: named by a sitemap, a framework
	// manifest or the config. Each is an orphan finding, and each is then visited
	// so the page behind it is checked like any other.
	if orphans := r.orphanRoutes(); len(orphans) > 0 && r.ctx.Err() == nil {
		var extra []Item
		for _, o := range orphans {
			r.enqueue(&extra, o, 1, "", "route")
		}
		r.crawl(extra)
	}

	phaseStart = time.Now()
	r.viewportPass()
	r.addPhase("viewport_pass", phaseStart)
	phaseStart = time.Now()
	r.rolePass()
	r.addPhase("role_pass", phaseStart)
	phaseStart = time.Now()
	r.finalChecks()
	r.saveCheckpoint()
	summary, err := r.finish()
	r.addPhase("gate", phaseStart)
	if summary.PhaseMS == nil {
		summary.PhaseMS = map[string]int64{}
	}
	r.mu.Lock()
	summary.PhaseMS["gate"] = r.phaseMS["gate"]
	r.mu.Unlock()
	return summary, err
}
