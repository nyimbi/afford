package audit

import "testing"

func TestKeyboardBudgetCapsAtMaxTabs(t *testing.T) {
	if got := keyboardBudget(4, 5); got != 5 {
		t.Fatalf("budget = %d, want cap 5", got)
	}
	if got := keyboardBudget(4, 0); got != 12 {
		t.Fatalf("default budget = %d, want 12", got)
	}
	if got := keyboardBudget(200, 0); got != 120 {
		t.Fatalf("hard cap = %d, want 120", got)
	}
}

func TestShouldReportTrapHonoursOpaqueFrames(t *testing.T) {
	order := []focusState{{Key: "a", Name: "A"}}
	counts := map[string]int{"a": 3}
	if !shouldReportTrap("A", order, 10, false, counts) {
		t.Fatal("a repeated trap should be reported")
	}
	if shouldReportTrap("A", order, 10, true, counts) {
		t.Fatal("an opaque frame must suppress the trap finding")
	}
}
