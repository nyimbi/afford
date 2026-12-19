package run

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/mxschmitt/playwright-go"

	"github.com/nyimbi/afford/internal/browser"
	"github.com/nyimbi/afford/internal/discover"
	"github.com/nyimbi/afford/internal/model"
	"github.com/nyimbi/afford/internal/oracles"
	"github.com/nyimbi/afford/internal/pass"
	"github.com/nyimbi/afford/internal/probe"
	"github.com/nyimbi/afford/internal/sanitize"
)

// visitIsolated runs one page visit in its own context, and retries once with a
// fresh session when the visit found itself logged out.
func (r *Runner) visitIsolated(item Item) []found {
	for attempt := 0; attempt < 2; attempt++ {
		if r.stop() {
			r.markDeadline(1)
			return nil
		}
		wc, err := r.acquireContext()
		if err != nil {
			r.bump(r.notTested, "could not acquire browser context", 1)
			return nil
		}
		r.sessionMu.Lock()
		currentGen := r.sessionGen
		r.sessionMu.Unlock()
		if wc.gen != currentGen {
			replacement, rerr := r.replaceContext(wc)
			if rerr != nil {
				r.bump(r.notTested, "could not replace stale browser context", 1)
				return nil
			}
			wc = replacement
		}
		urls := r.visitSafely(wc.ctx, item)
		if r.takeReauth(item.URL) {
			r.bump(r.notTested, "session lost mid-run (re-authenticated)", 1)
			if r.refreshSession(wc.gen) {
				replacement, rerr := r.replaceContext(wc)
				if rerr != nil {
					r.bump(r.notTested, "could not replace browser context after re-login", 1)
					return nil
				}
				r.releaseContext(replacement)
				continue
			}
		}
		r.releaseContext(wc)
		return urls
	}
	return nil
}

// visit captures one page and returns the URLs it discovered, at the depth they
// should be crawled from.
func (r *Runner) visit(bctx playwright.BrowserContext, item Item) []found {
	page, collector, err := browser.NewProbePage(bctx, r.cfg)
	if err != nil {
		r.bump(r.notTested, "could not open page", 1)
		return nil
	}
	defer func() { _ = page.Close() }()

	if r.stop() {
		r.markDeadline(1)
		return nil
	}
	url := item.URL
	load := probe.Reset(page, r.cfg, url)
	pass.RunBeforeActions(page, r.cfg, url, func(note string) { r.bump(r.notTested, note, 1) })
	final := page.URL()
	authRedirect := discover.IsLoginURL(final, r.cfg.Auth.LoginPathPatterns) &&
		!discover.IsLoginURL(url, r.cfg.Auth.LoginPathPatterns)
	if authRedirect && r.wantReauth(item.URL) {
		return nil
	}
	if load.OK && !authRedirect && r.refreshableStatus(load.Status) && r.wantReauth(item.URL) {
		return nil
	}
	if authRedirect {
		r.mu.Lock()
		r.stats.authRedirects++
		r.mu.Unlock()
	}

	scanResult, err := discover.Scan(page)
	if err != nil {
		r.bump(r.notTested, "DOM scan failed", 1)
		return nil
	}
	if !authRedirect && load.OK {
		r.mu.Lock()
		r.pagesSeen = append(r.pagesSeen, url)
		r.affordance[url] = controlKeys(scanResult.Controls)
		r.mu.Unlock()
	}
	if load.ScrollTruncated {
		r.bump(r.notTested, "scroll-to-load stopped at its step bound; the page may have more content", 1)
	}
	for _, skipped := range scanResult.SkippedFrames {
		r.bump(r.skipped, "cross-origin frame: "+discover.Template(skipped), 1)
	}
	var screenshotRel string
	var shotErr error
	if r.cfg.Run.Screenshot {
		screenshotRel, shotErr = r.shoot(page, url)
	}
	status := 0
	if load.OK {
		status = load.Status
	} else {
		r.mu.Lock()
		r.stats.pagesFailed++
		r.mu.Unlock()
	}

	r.auditLinks(scanResult.Controls, final)
	if r.cfg.Run.CheckLinks {
		r.activeLinks(scanResult.Controls, final)
	}
	visible := make([]model.Element, 0, len(scanResult.Controls))
	for _, c := range scanResult.Controls {
		if c.Visible {
			visible = append(visible, c)
		}
	}
	r.store.AddPage(model.Page{
		URL: url, Template: discover.Template(url), Depth: item.Depth,
		Parent: item.Parent, Status: status, Title: scanResult.Title,
		LoadMS: load.LoadMS, SettledMS: load.SettledMS, Controls: len(visible),
		Screenshot: screenshotRel, AuthRedirect: authRedirect,
	})
	r.mu.Lock()
	r.stats.pagesVisited++
	checkpoint := r.stats.pagesVisited%10 == 0
	r.mu.Unlock()
	if checkpoint {
		r.saveCheckpoint()
	}
	r.compareVisual(url, discover.Template(url), screenshotRel, r.cfg.Run.Viewport)

	audits := r.auditOptions(url)
	obs, captureFindings, auditMS, auditNotes := pass.Capture(page, collector, r.cfg, url, final, authRedirect, load, scanResult, audits)
	r.addAudit(auditMS)
	for _, note := range auditNotes {
		r.bump(r.notTested, note, 1)
	}
	_ = obs
	r.store.AddProbe(url)
	for _, f := range captureFindings {
		r.store.AddFinding(f)
	}
	if shotErr != nil {
		f := model.NewFinding("E_SCREENSHOT_FAILED", url)
		f.Detail["error"] = shotErr.Error()
		r.store.AddFinding(f)
	}

	if authRedirect {
		if f, ok := pass.AuthRedirectFinding(url, final, url, status, r.cfg.Auth.LoginPathPatterns); ok {
			r.store.AddFinding(f)
		}
		return nil
	}
	// A discovered link that lands on a different route is not the page it
	// promised. The seed is exempt: a root that redirects to a dashboard is a
	// routing decision, not a broken link.
	if item.Depth > 0 {
		if f, ok := pass.DeeplinkFinding(url, final, url); ok {
			r.store.AddFinding(f)
		}
	}

	var discovered []found
	for _, el := range scanResult.Controls {
		if el.Tag != "a" || !el.Visible {
			continue
		}
		if target := discover.Absolute(final, el.Href); target != "" {
			discovered = append(discovered, found{URL: target, Depth: item.Depth + 1})
		}
	}

	if r.cfg.Run.ReadOnly {
		r.bump(r.notTested, "read-only: controls not probed", 1)
		return discovered
	}
	r.probeControls(bctx, page, collector, url, item.Depth, scanResult, &discovered)
	r.sweep(page, collector, url, scanResult.Controls)
	r.probeForms(page, collector, url, scanResult)
	return discovered
}

// activeLinks checks in-scope links the crawler may not click in this pass.
// It is opt-in because it makes network requests outside a page load.
func (r *Runner) activeLinks(controls []model.Element, base string) {
	client := &http.Client{Timeout: 5 * time.Second}
	checked := 0
	for _, el := range controls {
		if el.Tag != "a" || !el.Visible {
			continue
		}
		target, disposition, _ := discover.LinkDisposition(base, el.Href, r.cfg)
		if disposition != "followed" {
			continue
		}
		r.mu.Lock()
		if r.checkedLinks[target] {
			r.mu.Unlock()
			continue
		}
		if checked >= r.cfg.Limits.MaxLinkChecks {
			r.mu.Unlock()
			r.bump(r.notTested, "link check budget exhausted", 1)
			break
		}
		r.checkedLinks[target] = true
		checked++
		r.mu.Unlock()
		req, err := http.NewRequest(http.MethodHead, target, nil)
		if err != nil {
			continue
		}
		for k, v := range r.session.Headers {
			req.Header.Set(k, v)
		}
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		status := resp.StatusCode
		_ = resp.Body.Close()
		method := "HEAD"
		if status == http.StatusMethodNotAllowed || status == http.StatusNotImplemented {
			req, _ = http.NewRequest(http.MethodGet, target, nil)
			for k, v := range r.session.Headers {
				req.Header.Set(k, v)
			}
			if getResp, gerr := client.Do(req); gerr == nil {
				status = getResp.StatusCode
				_ = getResp.Body.Close()
				method = "GET"
			}
		}
		if status >= 400 {
			f := model.NewFinding("E_DEAD_LINK", base)
			f.Element = fmt.Sprintf("a “%s”", el.Name)
			f.Detail["url"] = target
			f.Detail["status"] = status
			f.Detail["checked"] = "http"
			f.Detail["method"] = method
			f.Evidence = []string{fmt.Sprintf("%s %s returned %d", method, target, status)}
			r.store.AddFinding(f)
		}
	}
}

// auditLinks records every link the crawler will not follow, with the reason.
// The findings are emitted once per (href, disposition) and merged across pages
// by the store; the inventory keeps the per-page provenance.
func (r *Runner) auditLinks(controls []model.Element, base string) {
	seen := map[string]bool{}
	for _, el := range controls {
		if el.Tag != "a" || !el.Visible {
			continue
		}
		resolved, disposition, reason := discover.LinkDisposition(base, el.Href, r.cfg)
		if disposition == "followed" {
			continue
		}
		key := strings.TrimSpace(el.Href) + "|" + disposition
		if seen[key] {
			continue
		}
		seen[key] = true
		r.store.AddLink(model.LinkRecord{
			Source: base, Href: el.Href, Resolved: sanitize.URL(resolved),
			Disposition: disposition, Reason: reason,
		})
		if disposition == "excluded" || disposition == "off_origin" {
			f := model.NewFinding("E_OUT_OF_SCOPE", base)
			f.Element = fmt.Sprintf("a “%s”", el.Name)
			f.Detail["href"] = el.Href
			f.Detail["resolved"] = resolved
			f.Detail["disposition"] = disposition
			f.Detail["reason"] = reason
			r.store.AddFinding(f)
		}
	}
}

func (r *Runner) debugOn() bool { return os.Getenv("AFFORD_DEBUG") != "" }

func (r *Runner) debug(pageURL, contextKind string, obs model.Observation, el *model.Element) {
	element := ""
	if el != nil {
		element = el.Tag + " " + el.Name
	}
	fmt.Fprintf(os.Stderr, "[debug] %-9s %-30s dur=%5dms effect=%-9s err=%q pageerrors=%d requests=%d %s\n",
		contextKind, pageURL, obs.DurationMS, obs.Effect, obs.ActionError, len(obs.PageErrors), len(obs.Requests), element)
}

func (r *Runner) emit(pageURL, kind, payload string, obs model.Observation, contextKind string, el *model.Element) {
	if r.debugOn() {
		r.debug(pageURL, contextKind, obs, el)
	}
	r.store.AddProbe(pageURL)
	for _, f := range oracles.Evaluate(obs, pageURL, contextKind, el) {
		if len(f.Evidence) == 0 {
			f.Evidence = oracles.FallbackEvidence(obs)
		}
		if f.Payload == "" {
			f.Payload = payload
		}
		r.store.AddFinding(f)
	}
}

// visitSafely contains a panic to one page. A panic in the probe path is a bug
// in the tool, not in the application, so it is recorded as a harness finding and
// the crawl continues.
func (r *Runner) visitSafely(ctx playwright.BrowserContext, item Item) (urls []found) {
	defer func() {
		if rec := recover(); rec != nil {
			f := model.NewFinding("E_HARNESS_TIMEOUT", item.URL)
			f.Detail["error"] = fmt.Sprint(rec)
			f.Evidence = []string{"panic during page visit: " + fmt.Sprint(rec)}
			r.store.AddFinding(f)
		}
	}()
	return r.visitPage(ctx, item)
}

// newContext opens a context from the current session.
func (r *Runner) newContext() (playwright.BrowserContext, int, error) {
	r.sessionMu.Lock()
	defer r.sessionMu.Unlock()
	headers := map[string]string{}
	for k, v := range r.session.Headers {
		headers[k] = v
	}
	headers["X-Afford-Run"] = r.runID
	ctx, err := r.host.NewContext(r.session.StatePath, r.session.Creds, headers)
	if err == nil {
		r.ownedMu.Lock()
		r.owned = append(r.owned, ctx)
		r.ownedMu.Unlock()
		if r.onContextCreated != nil {
			r.onContextCreated()
		}
	}
	return ctx, r.sessionGen, err
}

func (r *Runner) newWorkerContext() (workerContext, error) {
	ctx, gen, err := r.newContext()
	return workerContext{ctx: ctx, gen: gen}, err
}

func (r *Runner) acquireContext() (workerContext, error) {
	select {
	case wc := <-r.contexts:
		return wc, nil
	case <-r.ctx.Done():
		return workerContext{}, r.ctx.Err()
	}
}

func (r *Runner) releaseContext(wc workerContext) { r.contexts <- wc }

func (r *Runner) closeContexts() {
	if r.contexts == nil {
		return
	}
	close(r.contexts)
	for wc := range r.contexts {
		if wc.ctx != nil {
			_ = r.host.CloseContext(wc.ctx)
		}
	}
	r.ownedMu.Lock()
	for _, ctx := range r.owned {
		if ctx != nil {
			_ = r.host.CloseContext(ctx)
		}
	}
	r.owned = nil
	r.ownedMu.Unlock()
	r.contexts = nil
}

// replaceContext closes a context whose session generation is stale and opens
// a replacement from the refreshed session.
func (r *Runner) replaceContext(old workerContext) (workerContext, error) {
	if r.host.Attached() {
		return old, nil
	}
	if old.ctx != nil {
		_ = old.ctx.Close()
	}
	ctx, gen, err := r.newContext()
	return workerContext{ctx: ctx, gen: gen}, err
}

// refreshSession logs in again unless another worker already did since gen.
func (r *Runner) refreshSession(gen int) bool {
	r.sessionMu.Lock()
	defer r.sessionMu.Unlock()
	if gen != r.sessionGen {
		return true
	}
	// A bounded number of re-logins: an app that keeps ending the session, or a
	// role that cannot reach half the routes, must not turn into a login storm.
	limit := r.cfg.Auth.RefreshLimit
	if limit <= 0 {
		limit = 3
	}
	if r.cfg.Limits.Concurrency > 1 {
		limit *= r.cfg.Limits.Concurrency
	}
	if r.session.Refresh == nil || r.refreshes >= limit {
		return false
	}
	r.refreshes++
	fresh, err := r.session.Refresh()
	if err != nil {
		r.mu.Lock()
		r.authRefreshFailures++
		r.mu.Unlock()
		return false
	}
	r.mu.Lock()
	r.authRefreshes++
	r.mu.Unlock()
	fresh.Refresh = r.session.Refresh
	r.session = fresh
	r.sessionGen++
	return true
}

// wantReauth reports whether a login redirect on this page should trigger one
// re-login and one retry. After the retry the redirect is a finding.
func (r *Runner) refreshableStatus(status int) bool {
	for _, code := range r.cfg.Auth.RefreshOnStatuses {
		if status == code {
			return true
		}
	}
	return false
}

func (r *Runner) wantReauth(url string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	// Only a session that worked earlier in the run can have been lost; a first
	// redirect is the auth wall, and it is reported as such.
	if r.session.Refresh == nil || r.reauthDone[url] || r.stats.pagesVisited <= r.stats.authRedirects {
		return false
	}
	r.reauthDone[url] = true
	r.reauthFlag[url] = true
	return true
}

func (r *Runner) takeReauth(url string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	flagged := r.reauthFlag[url]
	delete(r.reauthFlag, url)
	return flagged
}

// auditOptions samples the expensive audits by route template: the first N
// templates get the pass, later instances of the same template do not.
func (r *Runner) auditOptions(url string) pass.AuditOptions {
	template := discover.Template(url)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.a11yTemplates == nil {
		r.a11yTemplates = map[string]bool{}
	}
	if r.keyboardTemplates == nil {
		r.keyboardTemplates = map[string]bool{}
	}
	a11y := r.cfg.Run.A11y && sampleAllowed(r.a11yTemplates, template, r.cfg.Run.A11ySample)
	keyboard := r.cfg.Run.Keyboard && sampleAllowed(r.keyboardTemplates, template, r.cfg.Run.KeyboardSample)
	return pass.AuditOptions{A11y: a11y, Keyboard: keyboard}
}

func sampleAllowed(sampled map[string]bool, template string, limit int) bool {
	if limit <= 0 {
		return true
	}
	if allowed, ok := sampled[template]; ok {
		return allowed
	}
	allowed := len(sampled) < limit
	sampled[template] = allowed
	return allowed
}

type workerContext struct {
	ctx playwright.BrowserContext
	gen int
}

// changedRoutes reads --changed-routes-file. A file with no usable in-scope
// routes is a configuration error, not an empty successful crawl.
func (r *Runner) changedRoutes() ([]string, bool) {
	path := r.cfg.Run.ChangedRoutesFile
	if path == "" {
		return nil, false
	}
	blob, err := os.ReadFile(path)
	if err != nil {
		r.bump(r.notTested, "changed-routes file unreadable: "+err.Error(), 1)
		return nil, false
	}
	limit := r.cfg.Run.MaxRoutesFromDiff
	if limit <= 0 {
		limit = 50
	}
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(string(blob), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		raw := line
		if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
			raw = discover.Absolute(r.cfg.Run.BaseURL, line)
		}
		u := discover.Normalize(raw)
		if u == "" || seen[u] || !discover.InScope(u, r.cfg) {
			continue
		}
		seen[u] = true
		out = append(out, u)
		if len(out) >= limit {
			break
		}
	}
	return out, true
}
