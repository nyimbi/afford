package pass

import (
	"errors"
	"testing"
)

func TestAxeFailureProducesNotTestedNote(t *testing.T) {
	if axeFailureNotes(nil) != nil {
		t.Fatal("a successful axe run must not produce a note")
	}
	notes := axeFailureNotes(errors.New("boom"))
	if len(notes) != 1 || notes[0] != "axe audit failed: boom" {
		t.Fatalf("axe failure note = %v", notes)
	}
}
