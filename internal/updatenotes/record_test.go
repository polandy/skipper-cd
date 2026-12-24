package updatenotes

import (
	"encoding/json"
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

func TestStep_JSONFieldNamesAndOmission(t *testing.T) {
	cases := []struct {
		name string
		step Step
		want string
	}{
		{
			"all set",
			Step{
				ID: "i", When: WhenFirst, Text: "t", Why: "w", Origin: OriginNotes, Quote: "q",
				Version: "v", URL: "u", Touches: "o", Backup: true,
			},
			`{"id":"i","when":"first","text":"t","why":"w","origin":"notes","quote":"q",` +
				`"version":"v","url":"u","touches":"o","backup":true}`,
		},
		{"empty", Step{}, `{"id":"","when":"","text":"","origin":""}`},
	}
	for _, c := range cases {
		got, err := json.Marshal(c.step)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if string(got) != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}
