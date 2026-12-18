// Package plan decides which affordances a run still needs to probe. It holds
// no browser and makes no severity decisions: it owns equivalence keys and who
// probed a key first.
package plan

import "sync"

// State is shared by every page worker in one run.
type State struct {
	mu    sync.Mutex
	owner map[string]string
}

func NewState() *State { return &State{owner: map[string]string{}} }

// Claim reserves key for page. The first caller becomes the owner; later
// callers get that owner and first=false.
func (s *State) Claim(key, page string) (owner string, first bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, ok := s.owner[key]; ok {
		return existing, false
	}
	s.owner[key] = page
	return page, true
}

// LinkKey is the equivalence key for one link. The element fingerprint and the
// resolved target must both match. The source route template is deliberately
// absent: shared chrome lives on many templates, and the target plus element
// identity is what a click's behavior depends on. A target that is unhealthy is
// promoted back to a click probe rather than skipped.
func LinkKey(fingerprint, target string) string {
	return fingerprint + "|" + target
}
