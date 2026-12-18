package run

import (
	"crypto/sha1"
	"os"
	"path/filepath"
	"testing"

	"github.com/nyimbi/afford/internal/config"
)

func TestChangedRoutesFileIsScopedAndCapped(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "routes.txt")
	body := "# comment\n/one\nhttp://app.test/two\nhttp://other.test/off\n/one\n/three\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	r := testRunner(t)
	r.cfg.Run.BaseURL = "http://app.test/"
	r.cfg.Run.ChangedRoutesFile = path
	r.cfg.Run.MaxRoutesFromDiff = 2
	routes, ok := r.changedRoutes()
	if !ok || len(routes) != 2 {
		t.Fatalf("routes = %v ok=%v", routes, ok)
	}
	if routes[0] != "http://app.test/one" || routes[1] != "http://app.test/two" {
		t.Fatalf("unexpected route set: %v", routes)
	}
}

func TestShardsPartitionURLsDeterministically(t *testing.T) {
	urls := []string{
		"http://app.test/a", "http://app.test/b", "http://app.test/c", "http://app.test/d",
	}
	assigned := map[string]int{}
	for shard := 0; shard < 2; shard++ {
		r := testRunner(t)
		r.cfg.Run.BaseURL = "http://app.test/"
		r.cfg.Run.ShardIndex = shard
		r.cfg.Run.ShardTotal = 2
		var frontier []Item
		for _, u := range urls {
			r.enqueue(&frontier, u, 0, "", "test")
			for _, item := range frontier {
				assigned[item.URL] = shard
				frontier = nil
			}
		}
	}
	for _, u := range urls {
		if _, ok := assigned[u]; !ok {
			t.Fatalf("URL was not assigned to a shard: %s", u)
		}
		want := int(sha1.Sum([]byte(u))[0]) % 2
		if assigned[u] != want {
			t.Fatalf("URL %s assigned to shard %d, want %d", u, assigned[u], want)
		}
	}
	_ = config.Default()
}
