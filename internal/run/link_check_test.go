package run

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/nyimbi/afford/internal/config"
	"github.com/nyimbi/afford/internal/model"
	"github.com/nyimbi/afford/internal/store"
)

func TestActiveLinksReportsOnlyDeadInScopeLinks(t *testing.T) {
	var okHits, missingHits, offHits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			atomic.AddInt32(&okHits, 1)
			w.WriteHeader(http.StatusOK)
		case "/missing":
			atomic.AddInt32(&missingHits, 1)
			w.WriteHeader(http.StatusNotFound)
		case "/off":
			atomic.AddInt32(&offHits, 1)
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	st, err := store.Open(filepath.Join(t.TempDir(), "run.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	cfg := config.Default()
	cfg.Run.BaseURL = srv.URL
	cfg.Run.CheckLinks = true
	r := New(cfg, st, "r", t.TempDir(), context.Background())
	controls := []model.Element{
		{Tag: "a", Name: "ok", Href: "/ok", Visible: true},
		{Tag: "a", Name: "missing", Href: "/missing", Visible: true},
		{Tag: "a", Name: "off", Href: "http://off.test/off", Visible: true},
	}
	r.activeLinks(controls, srv.URL)
	_, findings := st.Snapshot()
	var dead []model.Finding
	for _, f := range findings {
		if f.Code == "E_DEAD_LINK" {
			dead = append(dead, f)
		}
	}
	if len(dead) != 1 {
		t.Fatalf("expected one dead link, got %d: %+v", len(dead), dead)
	}
	if dead[0].Detail["url"] != srv.URL+"/missing" {
		t.Fatalf("dead link points at %v", dead[0].Detail["url"])
	}
	if atomic.LoadInt32(&okHits) == 0 || atomic.LoadInt32(&missingHits) == 0 {
		t.Fatalf("in-scope links were not checked: ok=%d missing=%d", okHits, missingHits)
	}
	if atomic.LoadInt32(&offHits) != 0 {
		t.Fatal("an off-origin link was requested")
	}
}
