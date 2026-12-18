package visual

import (
	"fmt"

	"github.com/nyimbi/afford/internal/model"
)

// Finding turns one comparison outcome into the finding both entry points emit.
func Finding(out Outcome, pageURL string, viewport []int) (model.Finding, bool) {
	switch out.Action {
	case "seeded", "updated":
		f := model.NewFinding("E_VISUAL_BASELINE_WRITTEN", pageURL)
		f.Detail["action"] = out.Action
		f.Detail["key"] = out.Key
		f.Detail["baseline"] = out.Baseline
		return f, true
	case "diff":
		f := model.NewFinding("E_VISUAL_DIFF", pageURL)
		f.Detail["key"] = out.Key
		f.Detail["pct"] = out.Pct
		f.Detail["changed_pixels"] = out.Changed
		f.Detail["total_pixels"] = out.Total
		f.Detail["size_changed"] = out.SizeChanged
		f.Detail["viewport"] = fmt.Sprintf("%dx%d", viewport[0], viewport[1])
		f.Detail["baseline"] = out.Baseline
		f.Detail["current"] = out.Current
		f.Detail["diff"] = out.Diff
		return f, true
	}
	return model.Finding{}, false
}
