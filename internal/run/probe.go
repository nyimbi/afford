package run

import (
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/mxschmitt/playwright-go"

	"github.com/nyimbi/afford/internal/browser"
	"github.com/nyimbi/afford/internal/discover"
	"github.com/nyimbi/afford/internal/model"
	"github.com/nyimbi/afford/internal/oracles"
	"github.com/nyimbi/afford/internal/pass"
	"github.com/nyimbi/afford/internal/payloads"
	"github.com/nyimbi/afford/internal/plan"
	"github.com/nyimbi/afford/internal/probe"
)

func (r *Runner) probeControls(
	bctx playwright.BrowserContext,
	page playwright.Page,
	collector *browser.Collector,
	url string,
	depth int,
	scanResult model.ScanResult,
	discovered *[]found,
) {
	// Controls that match the destructive vocabulary and are permitted go last:
	// a logout or delete can end the session or remove the page's own subject,
	// and every probe after it would measure the wreckage.
	ordered := make([]model.Element, 0, len(scanResult.Controls))
	var guarded []model.Element
	for _, el := range scanResult.Controls {
		if payloads.DestructiveKind(el, r.cfg.Safety.ExtraDestructive) != "" {
			guarded = append(guarded, el)
		} else {
			ordered = append(ordered, el)
		}
	}
	ordered = r.planControls(ordered, url)
	ordered = append(ordered, guarded...)

	if r.cfg.Limits.ProbeConcurrency <= 1 || len(ordered) <= 1 {
		r.probeControlsSerial(bctx, page, collector, url, depth, scanResult, ordered, discovered)
		return
	}
	r.probeControlsParallel(url, depth, scanResult, ordered, discovered)
}

// planControls replaces repeated equivalent links with an HTTP check. A check
// that fails promotes the link back to a click probe, so a defect is still
// attributed to this page instead of being silently skipped.
func (r *Runner) planControls(controls []model.Element, pageURL string) []model.Element {
	if !r.cfg.Run.DedupeLinks {
		return controls
	}
	out := make([]model.Element, 0, len(controls))
	for _, el := range controls {
		if el.Tag != "a" || !el.Visible || el.Disabled || el.Href == "" {
			out = append(out, el)
			continue
		}
		if payloads.DestructiveKind(el, r.cfg.Safety.ExtraDestructive) != "" {
			out = append(out, el)
			continue
		}
		target := discover.Absolute(pageURL, el.Href)
		if target == "" || !discover.InScope(target, r.cfg) {
			out = append(out, el)
			continue
		}
		owner, first := r.plan.Claim(plan.LinkKey(el.Fingerprint, target), pageURL)
		if first {
			out = append(out, el)
			continue
		}
		r.mu.Lock()
		budgetLeft := r.stats.linkChecks < r.cfg.Limits.MaxLinkChecks
		r.mu.Unlock()
		if !budgetLeft {
			out = append(out, el)
			continue
		}
		status, err := r.httpCheck(target)
		r.mu.Lock()
		r.stats.linkChecks++
		r.mu.Unlock()
		if err != nil || status >= 400 {
			r.bump(r.notTested, "equivalent link promoted to probe", 1)
			out = append(out, el)
			continue
		}
		r.mu.Lock()
		r.stats.deduped++
		r.mu.Unlock()
		r.bump(r.notTested, "equivalent link verified: "+target+" (probed on "+owner+")", 1)
	}
	return out
}

func (r *Runner) httpCheck(target string) (int, error) {
	client := &http.Client{Timeout: 5 * time.Second}
	req, err := http.NewRequest(http.MethodGet, target, nil)
	if err != nil {
		return 0, err
	}
	for k, v := range r.session.Headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	_ = resp.Body.Close()
	if resp.StatusCode == http.StatusMethodNotAllowed || resp.StatusCode == http.StatusNotImplemented {
		head, herr := http.NewRequest(http.MethodHead, target, nil)
		if herr != nil {
			return resp.StatusCode, nil
		}
		for k, v := range r.session.Headers {
			head.Header.Set(k, v)
		}
		if hresp, herr := client.Do(head); herr == nil {
			_ = hresp.Body.Close()
			return hresp.StatusCode, nil
		}
	}
	return resp.StatusCode, nil
}

type controlResult struct {
	el       model.Element
	obs      model.Observation
	findings []model.Finding
	reprobed bool
	err      error
}

func (r *Runner) probeControlsSerial(
	bctx playwright.BrowserContext,
	page playwright.Page,
	collector *browser.Collector,
	url string,
	depth int,
	pre model.ScanResult,
	ordered []model.Element,
	discovered *[]found,
) {
	attempts := 0
	for i := 0; i < len(ordered); i++ {
		if r.stop() {
			r.markDeadline(len(ordered) - i)
			break
		}
		el := ordered[i]
		if attempts >= r.cfg.Limits.MaxControlsPerPage {
			r.bump(r.notTested, "control budget per page", 1)
			break
		}
		if !r.acceptControl(el, url, &attempts) {
			continue
		}
		r.mu.Lock()
		r.stats.controlsProbed++
		r.mu.Unlock()
		obs, findings, reprobed := pass.Control(r.ctx, bctx, page, collector, r.cfg, url, el, pre, filepath.Join(r.baseDir, "popups"))
		res := controlResult{el: el, obs: obs, findings: findings, reprobed: reprobed}
		var next []model.Element
		r.handleControlResult(url, depth, res, &next, discovered)
		ordered = append(ordered, next...)
	}
}

func (r *Runner) probeControlsParallel(url string, depth int, pre model.ScanResult, ordered []model.Element, discovered *[]found) {
	attempts := 0
	var todo []model.Element
	for _, el := range ordered {
		if attempts >= r.cfg.Limits.MaxControlsPerPage {
			r.bump(r.notTested, "control budget per page", 1)
			break
		}
		if r.acceptControl(el, url, &attempts) {
			todo = append(todo, el)
		}
	}
	concurrency := r.cfg.Limits.ProbeConcurrency
	if concurrency < 1 {
		concurrency = 1
	}
	for len(todo) > 0 {
		if r.stop() {
			r.markDeadline(len(todo))
			break
		}
		n := concurrency
		if n > len(todo) {
			n = len(todo)
		}
		batch := todo[:n]
		todo = todo[n:]
		results := make([]controlResult, len(batch))
		var wg sync.WaitGroup
		for i, el := range batch {
			r.mu.Lock()
			r.stats.controlsProbed++
			r.mu.Unlock()
			wg.Add(1)
			go func(i int, el model.Element) {
				defer wg.Done()
				if r.stop() {
					results[i] = controlResult{el: el, err: r.ctx.Err()}
					return
				}
				ctx, _, err := r.newContext()
				if err != nil {
					results[i] = controlResult{el: el, err: err}
					return
				}
				defer func() { _ = r.host.CloseContext(ctx) }()
				probePage, collector, err := browser.NewProbePage(ctx, r.cfg)
				if err != nil {
					results[i] = controlResult{el: el, err: err}
					return
				}
				defer func() { _ = probePage.Close() }()
				obs, findings, reprobed := pass.Control(r.ctx, ctx, probePage, collector, r.cfg, url, el, pre, filepath.Join(r.baseDir, "popups"))
				results[i] = controlResult{el: el, obs: obs, findings: findings, reprobed: reprobed}
			}(i, el)
		}
		wg.Wait()
		if r.stop() {
			r.markDeadline(len(todo) + len(results))
			break
		}
		for _, res := range results {
			if res.err != nil {
				r.bump(r.notTested, "probe context failed: "+res.err.Error(), 1)
				continue
			}
			var revealed []model.Element
			r.handleControlResult(url, depth, res, &revealed, discovered)
			for _, el := range revealed {
				if attempts >= r.cfg.Limits.MaxControlsPerPage {
					r.bump(r.notTested, "control budget per page", 1)
					break
				}
				attempts++
				r.mu.Lock()
				r.stats.controlsTotal++
				r.mu.Unlock()
				todo = append(todo, el)
			}
		}
	}
}

// acceptControl applies the per-control budget and skip rules. It returns true
// only when the control should be acted on.
func (r *Runner) acceptControl(el model.Element, url string, attempts *int) bool {
	if *attempts >= r.cfg.Limits.MaxControlsPerPage {
		r.bump(r.notTested, "control budget per page", 1)
		return false
	}
	r.mu.Lock()
	r.stats.controlsTotal++
	r.mu.Unlock()
	if !el.Visible || el.Disabled {
		r.mu.Lock()
		r.stats.controlsSkipped++
		r.mu.Unlock()
		r.bump(r.notTested, "disabled or hidden control", 1)
		return false
	}
	if el.IsSubmit() {
		r.bump(r.notTested, "submit control handled by form probe", 1)
		return false
	}
	if el.Src == "input" && payloads.IsTextLike(el) {
		r.bump(r.notTested, "text-like input handled by validation sweep", 1)
		return false
	}
	if el.Tag == "a" && strings.TrimSpace(el.Href) == "" {
		r.mu.Lock()
		r.stats.controlsSkipped++
		r.mu.Unlock()
		return false
	}
	if el.Tag == "a" {
		if target := discover.Absolute(url, el.Href); target != "" && !discover.InScope(target, r.cfg) {
			r.mu.Lock()
			r.stats.controlsSkipped++
			r.mu.Unlock()
			r.bump(r.skipped, "off-scope link", 1)
			return false
		}
	}
	if kind := payloads.DestructiveKind(el, r.cfg.Safety.ExtraDestructive); kind != "" &&
		!r.cfg.Safety.Permits(kind) {
		f := model.NewFinding("E_DESTRUCTIVE_SKIPPED", url)
		f.Element = fmt.Sprintf("%s “%s”", el.Tag, el.Name)
		f.Detail["kind"] = kind
		f.Detail["required_flag"] = payloads.OptInFlag(kind)
		r.store.AddFinding(f)
		r.mu.Lock()
		r.stats.controlsSkipped++
		r.mu.Unlock()
		r.bump(r.skipped, kind+" control", 1)
		return false
	}
	*attempts = *attempts + 1
	return true
}

// handleControlResult records what one probe found and returns newly revealed
// controls for the caller to queue.
func (r *Runner) handleControlResult(url string, depth int, res controlResult, revealed *[]model.Element, discovered *[]found) {
	if res.reprobed {
		r.mu.Lock()
		r.stats.reprobes++
		r.mu.Unlock()
	}
	r.store.AddProbe(url)
	if r.debugOn() {
		r.debug(url, "action", res.obs, &res.el)
	}
	for _, f := range res.findings {
		r.store.AddFinding(f)
	}
	for range res.obs.PopupCaptureMissed {
		r.bump(r.notTested, "popup_capture_missed", 1)
	}
	if res.obs.Popups > 0 {
		f := model.NewFinding("E_NEW_TAB", url)
		f.Element = fmt.Sprintf("%s “%s”", res.el.Tag, res.el.Name)
		f.Detail["popups"] = res.obs.PopupURLs
		r.store.AddFinding(f)
	}
	r.popupFindings(url, res.obs)
	if got := pass.RevealedOf(res.obs); len(got) > 0 {
		*revealed = append(*revealed, got...)
		r.bump(r.notTested, "controls revealed by a click (probed at depth 1)", len(got))
	}
	if res.obs.Navigated && res.obs.URLAfter != "" {
		landed := discover.Normalize(res.obs.URLAfter)
		target := discover.Absolute(url, res.el.Href)
		if discover.InScope(landed, r.cfg) && (target == "" || landed != discover.Normalize(target)) {
			*discovered = append(*discovered, found{URL: landed, Depth: depth + 1})
		}
	}
}

func (r *Runner) sweep(page playwright.Page, collector *browser.Collector, url string, controls []model.Element) {
	if r.stop() {
		r.markDeadline(1)
		return
	}
	result := probe.SweepInputs(r.ctx, page, collector, r.cfg, url, controls)
	r.mu.Lock()
	r.stats.inputsSwept += result.Inputs
	r.stats.payloadsSent += result.Payloads
	r.mu.Unlock()
	for _, anomaly := range result.Anomalies {
		el := anomaly.Element
		payload := fmt.Sprintf("%s ← %s", el.Name, anomaly.Label)
		value := anomaly.Obs.PayloadValue
		r.emit(url, "validate", fmt.Sprintf("%s=%q", anomaly.Label, value), anomaly.Obs, "validate", &el)
		_ = payload
	}
}

func (r *Runner) probeForms(page playwright.Page, collector *browser.Collector, url string, scanResult model.ScanResult) {
	controls := map[int]model.Element{}
	for _, c := range scanResult.Controls {
		controls[c.Idx] = c
	}
	limit := len(scanResult.Forms)
	if limit > r.cfg.Limits.MaxFormsPerPage {
		limit = r.cfg.Limits.MaxFormsPerPage
	}
	for _, form := range scanResult.Forms[:limit] {
		if r.stop() {
			r.markDeadline(1)
			break
		}
		r.mu.Lock()
		r.stats.formsTotal++
		r.mu.Unlock()
		if len(form.SubmitIdx) == 0 {
			f := model.NewFinding("E_FORM_NO_SUBMIT", url)
			f.Detail["form"] = form.Name
			r.store.AddFinding(f)
			continue
		}
		if !r.cfg.Safety.SubmitForms {
			r.bump(r.notTested, "forms skipped by safety", 1)
			r.bump(r.skipped, "form submission disabled", 1)
			continue
		}
		if submitEl, ok := controls[form.SubmitIdx[0]]; ok {
			if kind := payloads.DestructiveKind(submitEl, r.cfg.Safety.ExtraDestructive); kind != "" &&
				!r.cfg.Safety.Permits(kind) {
				f := model.NewFinding("E_DESTRUCTIVE_SKIPPED", url)
				f.Element = fmt.Sprintf("%s “%s”", submitEl.Tag, submitEl.Name)
				f.Detail["kind"] = kind
				f.Detail["required_flag"] = payloads.OptInFlag(kind)
				r.store.AddFinding(f)
				r.bump(r.skipped, kind+" submit control", 1)
				continue
			}
		}
		requiredPresent := false
		for _, idx := range form.ControlIdx {
			if el, ok := controls[idx]; ok && payloads.EmptyRequired(el) {
				requiredPresent = true
			}
		}
		r.mu.Lock()
		r.stats.formsProbed++
		r.mu.Unlock()
		modes := []string{"valid"}
		if requiredPresent {
			modes = []string{"invalid", "valid"}
		}
		for _, mode := range modes {
			if r.stop() {
				r.markDeadline(1)
				break
			}
			obs, meta := probe.ProbeForm(r.ctx, page, collector, r.cfg, url, form, controls, mode)
			r.emit(url, "form", "submit="+mode, obs, "form", nil)
			for _, f := range probe.FormFindings(obs, meta, url) {
				if len(f.Evidence) == 0 {
					f.Evidence = oracles.FallbackEvidence(obs)
				}
				f.Payload = "submit=" + mode
				r.store.AddFinding(f)
			}
		}
	}
}

// popupFindings attributes what a popup renders to the control that opened it.
func (r *Runner) popupFindings(opener string, obs model.Observation) {
	for _, popup := range obs.PopupResults {
		if !discover.InScope(popup.URL, r.cfg) {
			f := model.NewFinding("E_OUT_OF_SCOPE", opener)
			f.Element = "popup"
			f.Detail["popup_url"] = popup.URL
			f.Detail["reason"] = "popup opened off-origin"
			r.store.AddFinding(f)
			continue
		}
		capture := popup.Observation
		status := capture.Status
		capture.Status = 0 // the popup's own dead-link finding carries the status
		for _, f := range oracles.Evaluate(capture, opener, "capture", nil) {
			if f.Detail == nil {
				f.Detail = map[string]any{}
			}
			f.Detail["popup_url"] = popup.URL
			if popup.Screenshot != "" {
				f.Detail["screenshot"] = popup.Screenshot
			}
			f.Evidence = append(f.Evidence, "popup opened: "+popup.URL)
			r.store.AddFinding(f)
		}
		if status >= 400 {
			f := model.NewFinding("E_DEAD_LINK", opener)
			f.Element = "popup"
			f.Detail["popup_url"] = popup.URL
			f.Detail["status"] = popup.Status
			if popup.Screenshot != "" {
				f.Detail["screenshot"] = popup.Screenshot
			}
			r.store.AddFinding(f)
		}
	}
}
