package run

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/nyimbi/afford/internal/config"
	"github.com/nyimbi/afford/internal/store"
)

func TestCheckpointRoundTripAndResume(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "run.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	cfg := config.Default()
	cfg.Run.BaseURL = "http://app.test/"
	r := New(cfg, st, "run-1", dir, context.Background())
	r.pagesSeen = []string{"http://app.test/a", "http://app.test/b"}
	r.seen["http://app.test/a"] = true
	r.seen["http://app.test/b"] = true
	r.seen["http://app.test/c"] = true
	r.stats.pagesVisited = 2
	r.stats.controlsProbed = 7
	r.notTested["page budget exhausted"] = 1
	r.saveCheckpoint()

	cp, err := LoadCheckpoint(filepath.Join(dir, "checkpoint.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cp.Visited) != 2 || len(cp.Pending) != 1 || cp.Pending[0] != "http://app.test/c" {
		t.Fatalf("checkpoint did not capture the frontier: %+v", cp)
	}
	resumed := New(cfg, st, "run-1", dir, context.Background())
	resumed.ResumeFrom(cp)
	if resumed.stats.pagesVisited != 2 || resumed.stats.controlsProbed != 7 {
		t.Fatalf("resume did not restore counters: %+v", resumed.stats)
	}
	if !resumed.resumeVisited["http://app.test/a"] {
		t.Fatal("resume did not mark visited pages")
	}
}
