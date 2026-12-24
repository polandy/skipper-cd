package imageref

import "testing"

func TestCeiling_Allows(t *testing.T) {
	tests := []struct {
		ceiling, tag string
		want         bool
	}{
		{"<17", "16.6", true},
		{"<17", "17", false},
		{"<17", "17.0", false},
		{"<17", "17.2", false},
		{"<17", "v16.9.1", true},
		{"<17", "16.6-alpine", true},
		{"<2.5", "2.4.9", true},
		{"<2.5", "2.5.0", false},
		{"<2.5", "2.10", false},
		{"<17", "latest", true},
	}
	for _, tt := range tests {
		c, err := ParseCeiling(tt.ceiling)
		if err != nil {
			t.Fatalf("ParseCeiling(%q): %v", tt.ceiling, err)
		}
		if got := c.Allows(tt.tag); got != tt.want {
			t.Errorf("%s allows %q = %v, want %v", tt.ceiling, tt.tag, got, tt.want)
		}
	}
}

func TestParseCeiling_RejectsOtherForms(t *testing.T) {
	for _, text := range []string{"", "17", "<", "<=17", "< 17", "<v17", "<17.", "<17-alpine", "<-1", "<99999999999"} {
		if _, err := ParseCeiling(text); err == nil || err.Error() != ceilingError(text).Error() {
			t.Errorf("ParseCeiling(%q) err = %v, want %v", text, err, ceilingError(text))
		}
	}
}

func TestCeiling_String(t *testing.T) {
	for text, want := range map[string]string{"<17": "<17", "<2.5": "<2.5", "<017": "<17"} {
		c, err := ParseCeiling(text)
		if err != nil {
			t.Fatal(err)
		}
		if got := c.String(); got != want {
			t.Errorf("ParseCeiling(%q).String() = %q, want %q", text, got, want)
		}
	}
}
