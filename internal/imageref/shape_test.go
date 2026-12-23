package imageref

import (
	"reflect"
	"testing"
)

func TestNewerTag_SameShapeOnly(t *testing.T) {
	tests := []struct {
		name    string
		running string
		tags    []string
		want    string
	}{
		{
			name:    "plain semver bump",
			running: "1.22.3",
			tags:    []string{"1.21.0", "1.22.3", "1.22.6", "latest"},
			want:    "1.22.6",
		},
		{
			name:    "v-prefixed semver bump keeps the prefix",
			running: "v1.135.3",
			tags:    []string{"v1.135.3", "v1.137.1", "1.140.0", "latest"},
			want:    "v1.137.1",
		},
		{
			name:    "already newest",
			running: "1.22.6",
			tags:    []string{"1.21.0", "1.22.3", "1.22.6"},
			want:    "",
		},
		{
			name:    "component count must match: 1.22 never suggests 1.23.1",
			running: "1.22",
			tags:    []string{"1.22", "1.23.1", "2"},
			want:    "",
		},
		{
			name:    "fewer components than running never suggested",
			running: "1.22.3",
			tags:    []string{"1.23"},
			want:    "",
		},
		{
			name:    "suffix must match: alpine only compares against alpine",
			running: "6.2-alpine",
			tags:    []string{"7.4", "7.2-alpine", "6.2-alpine", "7.2-bookworm"},
			want:    "7.2-alpine",
		},
		{
			name:    "prefix must match: v-tag ignores bare tags",
			running: "v3.1",
			tags:    []string{"3.2", "v3.1"},
			want:    "",
		},
		{
			name:    "bare tag ignores v-tags",
			running: "3.1",
			tags:    []string{"v3.2", "3.1"},
			want:    "",
		},
		{
			name:    "single-component major bump",
			running: "29",
			tags:    []string{"29", "30", "30.0.1", "latest"},
			want:    "30",
		},
		{
			name:    "numeric compare, not lexicographic",
			running: "1.9.0",
			tags:    []string{"1.9.0", "1.10.0"},
			want:    "1.10.0",
		},
		{
			name:    "non-version running tag never gets a tag suggestion",
			running: "latest",
			tags:    []string{"1.0.0", "2.0.0", "latest"},
			want:    "",
		},
		{
			name:    "word-prefixed running tag is not version-shaped",
			running: "pg14",
			tags:    []string{"pg14", "pg16"},
			want:    "",
		},
		{
			name:    "highest same-shape tag wins across several",
			running: "1.0.0",
			tags:    []string{"1.2.0", "1.10.3", "1.9.9"},
			want:    "1.10.3",
		},
		{
			name:    "no tags",
			running: "1.0.0",
			tags:    nil,
			want:    "",
		},
		{
			name:    "date-style tag with same shape still compares numerically",
			running: "2026.07.1",
			tags:    []string{"2026.07.1", "2026.07.2"},
			want:    "2026.07.2",
		},
		{
			name:    "suffix with its own digits must match exactly",
			running: "34-ghostscript",
			tags:    []string{"35-ghostscript", "35-apache", "35"},
			want:    "35-ghostscript",
		},
		{
			name:    "number date is not a version",
			running: "3",
			tags:    []string{"3", "20240807"},
			want:    "",
		},
		{
			name:    "dotted date is not a version",
			running: "4.0.1",
			tags:    []string{"4.0.1", "2021.12.1"},
			want:    "",
		},
		{
			name:    "build number is not a version",
			running: "2",
			tags:    []string{"9481273"},
			want:    "",
		},
		{
			name:    "date tag does not hide the real update",
			running: "4.0.1",
			tags:    []string{"4.0.2", "2021.12.1"},
			want:    "4.0.2",
		},
		{
			name:    "year does not suggest a date",
			running: "2024",
			tags:    []string{"2025", "20240807"},
			want:    "2025",
		},
		{
			name:    "calendar versions still compare",
			running: "2024.11.1",
			tags:    []string{"2024.12.0"},
			want:    "2024.12.0",
		},
		{
			name:    "dates still compare",
			running: "20240807",
			tags:    []string{"20240901"},
			want:    "20240901",
		},
		{
			name:    "below 1000 the digit count is free",
			running: "99",
			tags:    []string{"999"},
			want:    "999",
		},
		{
			name:    "1000 is read as a date or build number",
			running: "999",
			tags:    []string{"1000"},
			want:    "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := NewerTag(tt.running, tt.tags); got != tt.want {
				t.Errorf("NewerTag(%q, %v) = %q, want %q", tt.running, tt.tags, got, tt.want)
			}
		})
	}
}

func TestParseTagShape(t *testing.T) {
	tests := []struct {
		tag  string
		want Shape
		ok   bool
	}{
		{"1.2.3", Shape{nums: []int{1, 2, 3}}, true},
		{"v1.2", Shape{prefix: "v", nums: []int{1, 2}}, true},
		{"6.2-alpine", Shape{nums: []int{6, 2}, suffix: "-alpine"}, true},
		{"29", Shape{nums: []int{29}}, true},
		// A non-numeric component after a numeric one is the suffix, dot included.
		{"1.2.alpine", Shape{nums: []int{1, 2}, suffix: ".alpine"}, true},
		{"latest", Shape{}, false},
		{"pg14", Shape{}, false},
		{"", Shape{}, false},
		// A component that overflows int is not version-shaped.
		{"99999999999999999999", Shape{}, false},
		{"1.99999999999999999999", Shape{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.tag, func(t *testing.T) {
			got, ok := ParseShape(tt.tag)
			if ok != tt.ok || !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ParseShape(%q) = (%+v, %v), want (%+v, %v)", tt.tag, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestNewerTagInMajor(t *testing.T) {
	tests := []struct {
		name, running string
		tags          []string
		want          string
	}{
		{"a minor beside a major", "16.4", []string{"16.6", "17.2"}, "16.6"},
		{"0.x keeps its line", "0.9.0", []string{"0.10.0", "0.11.2", "1.0.0"}, "0.11.2"},
		{"only a major", "16.4", []string{"17.2"}, ""},
		{"non-version running tag", "latest", []string{"1.0.0"}, ""},
		{"v prefix", "v3.1", []string{"v3.2", "v4.0"}, "v3.2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := NewerTagInMajor(tt.running, tt.tags); got != tt.want {
				t.Errorf("NewerTagInMajor(%q, %v) = %q, want %q", tt.running, tt.tags, got, tt.want)
			}
		})
	}
}
