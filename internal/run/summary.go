package run

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/nyimbi/afford/internal/audit"
	"github.com/nyimbi/afford/internal/gate"
	"github.com/nyimbi/afford/internal/model"
)

// finish gates the findings (policy, suppression, baseline) and builds the
// summary from the gated view, so the exit code and the report agree.
func (r *Runner) finish() (model.Summary, error) {
	pages, findings, _ := r.store.View()
	res, err := gate.Apply(findings, gate.Options{
		Cfg: r.cfg, Pages: pages, Now: time.Now().UTC(),
		Partial: r.notTested["run deadline reached"] > 0,
	})
	if err != nil {
		return model.Summary{}, err
	}
	r.store.SetFindingsInPlace(res.Findings)
	summary := r.summary()
	summary.Counts, summary.Totals = res.Counts, res.Totals
	summary.Baseline, summary.Unconfirmed, summary.Suppressed = res.Baseline, res.Unconfirmed, res.Suppressed
	return summary, nil
}

func (r *Runner) finalChecks() {
	if r.cfg.Auth.Mode == "none" || r.stats.authRedirects == 0 {
		return
	}
	if r.stats.pagesVisited <= 1 || r.stats.authRedirects >= r.stats.pagesVisited {
		f := model.NewFinding("E_AUTH_WALL", r.cfg.Run.BaseURL)
		f.Detail["pages_visited"] = r.stats.pagesVisited
		f.Detail["auth_redirects"] = r.stats.authRedirects
		f.Evidence = []string{
			"every navigation landed on a login path; the application was never seen",
		}
		r.store.AddFinding(f)
	}
}

func (r *Runner) summary() model.Summary {
	_, findings := r.store.Snapshot()
	counts := map[model.Severity]int{}
	totals := map[model.Severity]int{}
	confirmed := 0
	for _, f := range findings {
		totals[f.Severity]++
		if f.Gates() {
			counts[f.Severity]++
		}
		if f.Confidence == "confirmed" {
			confirmed++
		}
	}
	notTested := make([]string, 0, len(r.notTested)+len(r.skipped))
	for reason, n := range r.notTested {
		notTested = append(notTested, fmt.Sprintf("%s (%d)", reason, n))
	}
	for reason, n := range r.skipped {
		notTested = append(notTested, fmt.Sprintf("%s (%d)", reason, n))
	}
	sort.Strings(notTested)
	partial, reason := r.partialState()
	r.mu.Lock()
	phase := map[string]int64{}
	for k, v := range r.phaseMS {
		phase[k] = v
	}
	deadline := r.deadlineReached
	authRefresh, authFail := r.authRefreshes, r.authRefreshFailures
	r.mu.Unlock()
	return model.Summary{
		RunID: r.runID, BaseURL: r.cfg.Run.BaseURL, Profile: r.cfg.Run.Profile,
		StartedAt: r.started, FinishedAt: time.Now().UTC(),
		PagesDiscovered: len(r.seen), PagesVisited: r.stats.pagesVisited,
		PagesFailed:   r.stats.pagesFailed,
		ControlsTotal: r.stats.controlsTotal, ControlsProbed: r.stats.controlsProbed,
		ControlsSkipped: r.stats.controlsSkipped, Reprobes: r.stats.reprobes,
		ProbesDeduped: r.stats.deduped, LinkChecks: r.stats.linkChecks,
		FormsTotal: r.stats.formsTotal, FormsProbed: r.stats.formsProbed,
		InputsSwept: r.stats.inputsSwept, PayloadsSent: r.stats.payloadsSent,
		Counts: counts, Totals: totals, NotTested: notTested, VisualEnabled: r.cfg.Visual.Enabled,
		ReadOnly: r.cfg.Run.ReadOnly,
		Partial:  partial, PartialReason: reason, Incomplete: partial, DeadlineReached: deadline,
		AuthRefreshes: authRefresh, AuthRefreshFailures: authFail, PhaseMS: phase,
		AuditMS: r.auditMS, Confirmed: confirmed, AxeVersion: audit.AxeVersion,
	}
}

func (r *Runner) partialState() (bool, string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.deadlineReached {
		return true, "run deadline reached"
	}
	for reason := range r.notTested {
		lower := strings.ToLower(reason)
		if strings.Contains(lower, "budget") || strings.Contains(lower, "max depth") ||
			strings.Contains(lower, "stopped after deadline") {
			return true, reason
		}
	}
	return false, ""
}

func (r *Runner) markDeadline(remaining int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.deadlineReached {
		r.deadlineReached = true
		r.partialReason = "run deadline reached"
	}
	if remaining > 0 {
		r.notTested["run deadline reached"] += remaining
	}
}

func (r *Runner) bump(bucket map[string]int, reason string, n int) {
	r.mu.Lock()
	bucket[reason] += n
	r.mu.Unlock()
}

// ResumeFrom loads a checkpoint into this runner. The caller opens the same
// run.jsonl so prior pages and findings remain in the report.
func (r *Runner) ResumeFrom(cp Checkpoint) {
	r.resumo = &cp
	r.stats.pagesVisited = len(cp.Visited)
	r.stats.pagesFailed = cp.PagesFailed
	r.stats.controlsTotal = cp.ControlsTotal
	r.stats.controlsProbed = cp.ControlsProbed
	r.stats.controlsSkipped = cp.ControlsSkipped
	r.stats.formsTotal = cp.FormsTotal
	r.stats.formsProbed = cp.FormsProbed
	r.stats.inputsSwept = cp.InputsSwept
	r.stats.payloadsSent = cp.PayloadsSent
	r.stats.authRedirects = cp.AuthRedirects
	for k, v := range cp.NotTested {
		r.notTested[k] = v
	}
	for k, v := range cp.Skipped {
		r.skipped[k] = v
	}
	r.resumeVisited = map[string]bool{}
	for _, u := range cp.Visited {
		r.pagesSeen = append(r.pagesSeen, u)
		r.resumeVisited[u] = true
	}
	for _, u := range cp.Seen {
		r.seen[u] = true
	}
}

func LoadCheckpoint(path string) (Checkpoint, error) {
	var cp Checkpoint
	blob, err := os.ReadFile(path)
	if err != nil {
		return cp, err
	}
	err = json.Unmarshal(blob, &cp)
	return cp, err
}

func (r *Runner) saveCheckpoint() {
	r.mu.Lock()
	cp := Checkpoint{
		RunID: r.runID, Visited: append([]string(nil), r.pagesSeen...),
		PagesFailed: r.stats.pagesFailed, ControlsTotal: r.stats.controlsTotal,
		ControlsProbed: r.stats.controlsProbed, ControlsSkipped: r.stats.controlsSkipped,
		FormsTotal: r.stats.formsTotal, FormsProbed: r.stats.formsProbed,
		InputsSwept: r.stats.inputsSwept, PayloadsSent: r.stats.payloadsSent,
		AuthRedirects: r.stats.authRedirects,
		NotTested:     map[string]int{}, Skipped: map[string]int{},
	}
	for u := range r.seen {
		cp.Seen = append(cp.Seen, u)
	}
	visited := map[string]bool{}
	for _, u := range cp.Visited {
		visited[u] = true
	}
	for _, u := range cp.Seen {
		if !visited[u] {
			cp.Pending = append(cp.Pending, u)
		}
	}
	for k, v := range r.notTested {
		cp.NotTested[k] = v
	}
	for k, v := range r.skipped {
		cp.Skipped[k] = v
	}
	sort.Strings(cp.Visited)
	sort.Strings(cp.Seen)
	sort.Strings(cp.Pending)
	r.mu.Unlock()
	blob, err := json.MarshalIndent(cp, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(r.baseDir, "checkpoint.json"), blob, 0o644)
}

func (r *Runner) stop() bool { return r.ctx.Err() != nil }

func (r *Runner) addAudit(values map[string]int64) {
	if len(values) == 0 {
		return
	}
	r.mu.Lock()
	for k, v := range values {
		if r.auditMS == nil {
			r.auditMS = map[string]int64{}
		}
		r.auditMS[k] += v
	}
	r.mu.Unlock()
}

func (r *Runner) addPhase(name string, start time.Time) {
	r.mu.Lock()
	r.phaseMS[name] += time.Since(start).Milliseconds()
	r.mu.Unlock()
}

// Checkpoint is the resumable state of a run. It is deliberately small: the
// append-only run.jsonl already owns pages and findings.
type Checkpoint struct {
	RunID           string         `json:"run_id"`
	Visited         []string       `json:"visited"`
	Seen            []string       `json:"seen"`
	Pending         []string       `json:"pending"`
	PagesFailed     int            `json:"pages_failed"`
	ControlsTotal   int            `json:"controls_total"`
	ControlsProbed  int            `json:"controls_probed"`
	ControlsSkipped int            `json:"controls_skipped"`
	FormsTotal      int            `json:"forms_total"`
	FormsProbed     int            `json:"forms_probed"`
	InputsSwept     int            `json:"inputs_swept"`
	PayloadsSent    int            `json:"payloads_sent"`
	AuthRedirects   int            `json:"auth_redirects"`
	NotTested       map[string]int `json:"not_tested,omitempty"`
	Skipped         map[string]int `json:"skipped,omitempty"`
}
