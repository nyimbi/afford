package observe

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nyimbi/afford/internal/history"
	"github.com/nyimbi/afford/internal/model"
)

type Config struct {
	Out     string
	Token   string
	Version string
	Now     func() time.Time
}

type activity struct {
	Time  time.Time `json:"time"`
	Path  string    `json:"path"`
	Scope string    `json:"scope"`
}

type server struct {
	cfg      Config
	store    RunStore
	mu       sync.Mutex
	activity []activity
	failures []time.Time
	locked   time.Time
}

func NewHandler(cfg Config) http.Handler {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	s := &server{cfg: cfg, store: RunStore{Out: cfg.Out}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.root)
	mux.HandleFunc("GET /{token}/", s.guide)
	mux.HandleFunc("GET /{token}/status", s.status)
	mux.HandleFunc("GET /{token}/runs", s.runs)
	mux.HandleFunc("GET /{token}/runs/{id}", s.run)
	mux.HandleFunc("GET /{token}/runs/{id}/summary", s.summary)
	mux.HandleFunc("GET /{token}/runs/{id}/events", s.events)
	mux.HandleFunc("GET /{token}/runs/{id}/wait", s.wait)
	mux.HandleFunc("GET /{token}/runs/{id}/screenshot", s.screenshot)
	mux.HandleFunc("GET /{token}/activity", s.activityJSON)
	return mux
}

func (s *server) root(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	io.WriteString(w, "afford observation server\n\nThis server is read-only. Use the tokenized guide URL printed by `afford serve`.\n")
}

func (s *server) authorize(w http.ResponseWriter, r *http.Request) bool {
	now := s.cfg.Now()
	s.mu.Lock()
	if now.Before(s.locked) {
		until := s.locked
		s.mu.Unlock()
		http.Error(w, "too many wrong tokens; locked until "+until.Format(time.RFC3339), http.StatusTooManyRequests)
		return false
	}
	s.mu.Unlock()
	given := r.PathValue("token")
	if subtle.ConstantTimeCompare([]byte(given), []byte(s.cfg.Token)) == 1 {
		return true
	}
	s.mu.Lock()
	recent := s.failures[:0]
	for _, t := range s.failures {
		if now.Sub(t) < 10*time.Minute {
			recent = append(recent, t)
		}
	}
	s.failures = append(recent, now)
	if len(s.failures) >= 10 {
		s.locked = now.Add(10 * time.Minute)
		s.failures = nil
	}
	s.mu.Unlock()
	http.Error(w, "unknown token", http.StatusForbidden)
	return false
}

func (s *server) log(r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/"+r.PathValue("token"))
	if path == "" {
		path = "/"
	}
	now := s.cfg.Now()
	s.mu.Lock()
	s.activity = append(s.activity, activity{Time: now, Path: path, Scope: "read-only"})
	if len(s.activity) > 200 {
		s.activity = s.activity[len(s.activity)-200:]
	}
	s.mu.Unlock()
}

func (s *server) guide(w http.ResponseWriter, r *http.Request) {
	if !s.authorize(w, r) {
		return
	}
	s.log(r)
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	fmt.Fprint(w, guideMarkdown())
}

func (s *server) status(w http.ResponseWriter, r *http.Request) {
	if !s.authorize(w, r) {
		return
	}
	s.log(r)
	writeJSON(w, map[string]any{
		"service":   "afford",
		"version":   s.cfg.Version,
		"out":       s.cfg.Out,
		"read_only": true,
		"runs":      s.runCount(),
	})
}

func (s *server) runCount() int {
	n := 0
	for _, root := range []string{filepath.Join(s.cfg.Out, "runs"), filepath.Join(s.cfg.Out, "mcp", "runs")} {
		ents, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range ents {
			if e.IsDir() && runIDPattern.MatchString(e.Name()) {
				n++
			}
		}
	}
	return n
}

func (s *server) runs(w http.ResponseWriter, r *http.Request) {
	if !s.authorize(w, r) {
		return
	}
	s.log(r)
	entries, err := history.Load(filepath.Join(s.cfg.Out, "history.jsonl"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if len(entries) == 0 {
		entries = s.artifactRuns()
	}
	limit := intParam(r.URL.Query().Get("limit"), 20)
	if len(entries) > limit {
		entries = entries[len(entries)-limit:]
	}
	if entries == nil {
		entries = []history.Entry{}
	}
	// Newest first for a reader.
	for i, j := 0, len(entries)-1; i < j; i, j = i+1, j-1 {
		entries[i], entries[j] = entries[j], entries[i]
	}
	writeJSON(w, map[string]any{"runs": entries})
}

func (s *server) artifactRuns() []history.Entry {
	var entries []history.Entry
	for _, root := range []string{filepath.Join(s.cfg.Out, "runs"), filepath.Join(s.cfg.Out, "mcp", "runs")} {
		dirs, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range dirs {
			if !e.IsDir() || !runIDPattern.MatchString(e.Name()) {
				continue
			}
			dir := filepath.Join(root, e.Name())
			summary, err := RunSummary(dir)
			if err != nil {
				continue
			}
			var pages []model.Page
			if payload, _, err := RunPayload(dir, 1); err == nil {
				pages = payload.Pages
			}
			entries = append(entries, history.Build(summary, pages))
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].At.After(entries[j].At) })
	return entries
}

func (s *server) run(w http.ResponseWriter, r *http.Request) {
	if !s.authorize(w, r) {
		return
	}
	s.log(r)
	dir, err := s.store.Resolve(r.PathValue("id"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	payload, omitted, err := RunPayload(dir, intParam(r.URL.Query().Get("limit"), 25))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{
		"summary": payload.Summary, "findings": payload.Findings,
		"pages": payload.Pages, "links": payload.Links, "omitted": omitted,
		"finished": RunFinished(dir),
	})
}

func (s *server) summary(w http.ResponseWriter, r *http.Request) {
	if !s.authorize(w, r) {
		return
	}
	s.log(r)
	dir, err := s.store.Resolve(r.PathValue("id"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	summary, err := RunSummary(dir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	writeJSON(w, summary)
}

func (s *server) events(w http.ResponseWriter, r *http.Request) {
	if !s.authorize(w, r) {
		return
	}
	s.log(r)
	dir, err := s.store.Resolve(r.PathValue("id"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	since := int64Param(r.URL.Query().Get("since"), 0)
	page, err := ReadEvents(dir, since, intParam(r.URL.Query().Get("limit"), 200))
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.Header().Set("X-Offset", strconv.FormatInt(page.Next, 10))
	if page.Truncated {
		w.Header().Set("X-Truncated", "1")
	}
	w.Write(page.Data)
}

func (s *server) wait(w http.ResponseWriter, r *http.Request) {
	if !s.authorize(w, r) {
		return
	}
	s.log(r)
	dir, err := s.store.Resolve(r.PathValue("id"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	since := int64Param(r.URL.Query().Get("since"), 0)
	timeout := durationParam(r.URL.Query().Get("timeout"), 30*time.Second, 10*time.Minute)
	idle := durationParam(r.URL.Query().Get("idle"), 0, 10*time.Minute)
	pattern := r.URL.Query().Get("pattern")
	var re *regexp.Regexp
	if pattern != "" {
		re, err = regexp.Compile(pattern)
		if err != nil {
			http.Error(w, "bad pattern: "+err.Error(), http.StatusBadRequest)
			return
		}
	}
	deadline := time.Now().Add(timeout)
	lastChange := time.Now()
	var data []byte
	var next int64
	for {
		page, rerr := ReadEvents(dir, since, 500)
		if rerr == nil {
			data, next = page.Data, page.Next
			if len(data) > 0 {
				if re != nil {
					for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
						if re.MatchString(line) {
							fmt.Fprintf(w, "[matched: %s]\n", strings.TrimSpace(line))
							w.Write(data)
							fmt.Fprintf(w, "[offset %d]\n", next)
							return
						}
					}
				}
				w.Header().Set("Content-Type", "text/plain; charset=utf-8")
				w.Header().Set("X-Offset", strconv.FormatInt(next, 10))
				fmt.Fprintln(w, "[events]")
				w.Write(data)
				fmt.Fprintf(w, "[offset %d]\n", next)
				return
			}
		}
		if len(data) > 0 {
			lastChange = time.Now()
		}
		if idle > 0 && time.Since(lastChange) >= idle {
			w.Header().Set("X-Offset", strconv.FormatInt(next, 10))
			fmt.Fprintf(w, "[idle %s]\n", idle)
			fmt.Fprintf(w, "[offset %d]\n", next)
			return
		}
		if RunFinished(dir) {
			w.Header().Set("X-Offset", strconv.FormatInt(next, 10))
			fmt.Fprintln(w, "[finished]")
			fmt.Fprintf(w, "[offset %d]\n", next)
			return
		}
		if time.Now().After(deadline) {
			w.Header().Set("X-Offset", strconv.FormatInt(next, 10))
			fmt.Fprintf(w, "[timeout after %s]\n", timeout)
			fmt.Fprintf(w, "[offset %d]\n", next)
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func (s *server) screenshot(w http.ResponseWriter, r *http.Request) {
	if !s.authorize(w, r) {
		return
	}
	s.log(r)
	dir, err := s.store.Resolve(r.PathValue("id"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	path, err := SafeScreenshot(dir, r.URL.Query().Get("path"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	blob, err := os.ReadFile(path)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Write(blob)
}

func (s *server) activityJSON(w http.ResponseWriter, r *http.Request) {
	if !s.authorize(w, r) {
		return
	}
	s.log(r)
	limit := intParam(r.URL.Query().Get("limit"), 50)
	s.mu.Lock()
	out := append([]activity(nil), s.activity...)
	s.mu.Unlock()
	if len(out) > limit {
		out = out[len(out)-limit:]
	}
	if out == nil {
		out = []activity{}
	}
	writeJSON(w, map[string]any{"activity": out})
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.Encode(value)
}

func intParam(v string, def int) int {
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		return n
	}
	return def
}

func int64Param(v string, def int64) int64 {
	if n, err := strconv.ParseInt(v, 10, 64); err == nil && n >= 0 {
		return n
	}
	return def
}

func durationParam(v string, def, limit time.Duration) time.Duration {
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		f, ferr := strconv.ParseFloat(v, 64)
		if ferr != nil {
			return def
		}
		d = time.Duration(f * float64(time.Second))
	}
	if d <= 0 {
		return def
	}
	if d > limit {
		return limit
	}
	return d
}
