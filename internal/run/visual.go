package run

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/mxschmitt/playwright-go"

	"github.com/nyimbi/afford/internal/browser"
	"github.com/nyimbi/afford/internal/discover"
	"github.com/nyimbi/afford/internal/visual"
)

func (r *Runner) shoot(page playwright.Page, url string) (string, error) {
	if !r.cfg.Run.Screenshot {
		return "", nil
	}
	sum := sha1.Sum([]byte(url))
	relative := "screenshots/" + hex.EncodeToString(sum[:])[:12] + ".png"
	path := filepath.Join(r.baseDir, relative)
	masks := r.cfg.ScreenshotMasks()
	if r.cfg.Visual.Enabled {
		masks = append(masks, r.cfg.Visual.Mask...)
	}
	if _, err := browser.Screenshot(page, path, masks); err != nil {
		return "", err
	}
	if r.cfg.Visual.Enabled && r.cfg.Run.StabilityCheck {
		// Two captures of an idle page must agree. If they do not, the page has
		// an animation or live data nobody masked, and a diff against it is noise.
		page.WaitForTimeout(400)
		second := filepath.Join(r.baseDir, "screenshots", ".stability.png")
		if _, err := browser.Screenshot(page, second, masks); err == nil {
			a, _ := os.ReadFile(path)
			b, _ := os.ReadFile(second)
			_ = os.Remove(second)
			if d, err := visual.Compare(a, b, r.cfg.Visual.Tolerance); err == nil && d.Pct > r.cfg.Visual.ThresholdPct {
				r.mu.Lock()
				r.unstable[url] = fmt.Sprintf("%.2f%% of pixels changed between two captures 400ms apart", d.Pct)
				r.mu.Unlock()
			}
		}
	}
	return relative, nil
}

// compareVisual runs the baseline comparison for one page and records what it
// decided. Artifacts are written under the run directory so the report can show
// the three images side by side.
func (r *Runner) compareVisual(rawURL, template, shotRel string, viewport []int) {
	if !r.cfg.Visual.Enabled || shotRel == "" || r.visualIgnored(rawURL) {
		return
	}
	r.mu.Lock()
	why, unstable := r.unstable[rawURL]
	r.mu.Unlock()
	if unstable {
		r.bump(r.notTested, "visual: "+template+" not compared, unstable: "+why+" (mask the moving region)", 1)
		return
	}
	current, err := os.ReadFile(filepath.Join(r.baseDir, shotRel))
	if err != nil {
		r.bump(r.notTested, "visual: screenshot unreadable", 1)
		return
	}
	key := visual.KeyFor(template, viewport, r.cfg.Run.Browser)
	store := visual.Store{Dir: r.cfg.Visual.Dir}
	vcfg := r.cfg.Visual
	if vcfg.UpdateBaseline && len(vcfg.UpdatePages) > 0 && !matchAny(vcfg.UpdatePages, rawURL) {
		vcfg.UpdateBaseline = false
	}
	if vcfg.MaxAgeDays > 0 {
		if info, err := os.Stat(store.Path(key)); err == nil && !vcfg.UpdateBaseline &&
			time.Since(info.ModTime()) > time.Duration(vcfg.MaxAgeDays)*24*time.Hour {
			r.bump(r.notTested, fmt.Sprintf("visual: baseline for %s is older than %d days", template, vcfg.MaxAgeDays), 1)
		}
	}
	started := time.Now()
	outcome := visual.Consider(store, vcfg, key, current, filepath.Join(r.baseDir, "visual"))
	r.addAudit(map[string]int64{"visual": time.Since(started).Milliseconds()})
	if f, ok := visual.Finding(outcome, rawURL, viewport); ok {
		if v, _ := f.Detail["baseline"].(string); v != "" {
			f.Detail["baseline"] = relPath(r.baseDir, v)
		}
		if v, _ := f.Detail["current"].(string); v != "" {
			f.Detail["current"] = relPath(r.baseDir, v)
		}
		if v, _ := f.Detail["diff"].(string); v != "" {
			f.Detail["diff"] = relPath(r.baseDir, v)
		}
		r.store.AddFinding(f)
	}
	if outcome.Action == "error" {
		r.bump(r.notTested, "visual: compare failed", 1)
	}
}

func (r *Runner) visualIgnored(rawURL string) bool {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	for _, pattern := range r.cfg.Visual.Ignore {
		if discover.MatchPath(pattern, parsed.Path) {
			return true
		}
	}
	return false
}

func relPath(base, path string) string {
	if path == "" {
		return ""
	}
	rel, err := filepath.Rel(base, path)
	if err != nil {
		return path
	}
	return filepath.ToSlash(rel)
}
