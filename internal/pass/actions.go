package pass

import (
	"strings"

	"github.com/mxschmitt/playwright-go"

	"github.com/nyimbi/afford/internal/config"
	"github.com/nyimbi/afford/internal/discover"
)

// RunBeforeActions executes the fixed pre-scan script configured for a route.
func RunBeforeActions(page playwright.Page, cfg config.Config, rawURL string, note func(string)) {
	if len(cfg.Actions.Before) == 0 {
		return
	}
	path := rawURL
	if i := strings.Index(path, "://"); i >= 0 {
		path = path[i+3:]
		if j := strings.Index(path, "/"); j >= 0 {
			path = path[j:]
		} else {
			path = "/"
		}
	}
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	for _, act := range cfg.Actions.Before {
		if !discover.MatchPath(act.Route, path) {
			continue
		}
		timeout := act.TimeoutMS
		if timeout <= 0 {
			timeout = 5000
		}
		wait := float64(timeout)
		if act.WaitFor != "" {
			if err := page.Locator(act.WaitFor).First().WaitFor(playwright.LocatorWaitForOptions{
				State: playwright.WaitForSelectorStateVisible, Timeout: playwright.Float(wait),
			}); err != nil {
				note("pre-probe action failed: wait_for " + act.WaitFor + ": " + err.Error())
				continue
			}
		}
		if act.Click != "" {
			if err := page.Locator(act.Click).First().Click(playwright.LocatorClickOptions{
				Timeout: playwright.Float(wait),
			}); err != nil {
				note("pre-probe action failed: click " + act.Click + ": " + err.Error())
				continue
			}
			page.WaitForTimeout(100)
		}
		if act.Fill != "" {
			selector, value, ok := strings.Cut(act.Fill, "=")
			if !ok || strings.TrimSpace(selector) == "" {
				note("pre-probe action failed: fill needs selector=value")
				continue
			}
			if err := page.Locator(strings.TrimSpace(selector)).First().Fill(strings.TrimSpace(value),
				playwright.LocatorFillOptions{Timeout: playwright.Float(wait)}); err != nil {
				note("pre-probe action failed: fill " + selector + ": " + err.Error())
			}
		}
	}
}
