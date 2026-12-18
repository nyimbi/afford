package run

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/mxschmitt/playwright-go"

	"github.com/nyimbi/afford/internal/config"
	"github.com/nyimbi/afford/internal/store"
)

func TestCrawlPullsDiscoveredURLsFromTheQueue(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "run.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	cfg := config.Default()
	cfg.Run.BaseURL = "http://app.test/"
	cfg.Limits.Concurrency = 1
	runner := New(cfg, st, "r", t.TempDir(), context.Background())
	runner.contexts = make(chan workerContext, 1)
	runner.contexts <- workerContext{gen: 0}

	visited := map[string]int{}
	runner.visitPage = func(_ playwright.BrowserContext, item Item) []found {
		visited[item.URL]++
		if item.URL == "http://app.test/" {
			return []found{{URL: "http://app.test/next", Depth: 1}}
		}
		return nil
	}
	var frontier []Item
	runner.enqueue(&frontier, "http://app.test/", 0, "", "seed")
	runner.crawl(frontier)
	if visited["http://app.test/"] != 1 || visited["http://app.test/next"] != 1 {
		t.Fatalf("queue did not visit the seed and its discovery: %+v", visited)
	}
}

func TestCrawlDeadlineStopsTheQueue(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "run.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cfg := config.Default()
	cfg.Run.BaseURL = "http://app.test/"
	cfg.Limits.Concurrency = 1
	runner := New(cfg, st, "r", t.TempDir(), ctx)
	runner.contexts = make(chan workerContext, 1)

	runner.visitPage = func(playwright.BrowserContext, Item) []found {
		t.Fatal("a canceled crawl must not visit a page")
		return nil
	}
	runner.crawl([]Item{{URL: "http://app.test/", Depth: 0}})
	if !runner.deadlineReached {
		t.Fatal("deadline was not recorded")
	}
	if runner.notTested["run deadline reached"] == 0 {
		t.Fatalf("remaining frontier was not recorded: %+v", runner.notTested)
	}
}
