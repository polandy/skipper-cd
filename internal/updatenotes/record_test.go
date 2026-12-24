package updatenotes

import (
	"regexp"
	"testing"
)

func TestStepID_StableAndDistinct(t *testing.T) {
	id := StepID(OriginRule, "database major/1")
	if !regexp.MustCompile(`^[0-9a-f]{12}$`).MatchString(id) {
		t.Fatalf("StepID = %q, want 12 lower-case hex characters", id)
	}
	if want := "1a8932cbfd43"; id != want {
		t.Errorf("StepID = %q, want %q", id, want)
	}
	if again := StepID(OriginRule, "database major/1"); again != id {
		t.Errorf("StepID of equal input = %q, want %q", again, id)
	}
	if other := StepID(OriginNotes, "database major/1"); other == id {
		t.Errorf("StepID of another origin = %q, want it to differ", other)
	}
	if other := StepID(OriginRule, "database major/2"); other == id {
		t.Errorf("StepID of another key = %q, want it to differ", other)
	}
}
