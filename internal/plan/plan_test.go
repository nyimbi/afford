package plan

import (
	"sync"
	"testing"
)

func TestClaimOwnsAKeyOnce(t *testing.T) {
	s := NewState()
	owner, first := s.Claim("k", "http://app/a")
	if !first || owner != "http://app/a" {
		t.Fatalf("first claim = %q %v", owner, first)
	}
	owner, first = s.Claim("k", "http://app/b")
	if first || owner != "http://app/a" {
		t.Fatalf("second claim = %q %v", owner, first)
	}
}

func TestLinkKeyRequiresEveryPart(t *testing.T) {
	base := LinkKey("a|link|view", "http://app/orders/1")
	for _, other := range []string{
		LinkKey("a|link|edit", "http://app/orders/1"),
		LinkKey("a|link|view", "http://app/orders/2"),
	} {
		if base == other {
			t.Fatalf("keys collided: %q", base)
		}
	}
}

func TestClaimIsSafeUnderConcurrency(t *testing.T) {
	s := NewState()
	var wg sync.WaitGroup
	winners := make(chan bool, 50)
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, first := s.Claim("shared", "page")
			winners <- first
		}(i)
	}
	wg.Wait()
	close(winners)
	n := 0
	for first := range winners {
		if first {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d goroutines claimed one key", n)
	}
}
