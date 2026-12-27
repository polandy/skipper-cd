package whatsnew

import (
	"reflect"
	"strings"
	"testing"
)

// fileWith builds a file, newest first; "-" after a version marks nothing visible.
func fileWith(versions ...string) string {
	b := strings.Builder{}
	b.WriteString(header)
	for _, v := range versions {
		if name, ok := strings.CutSuffix(v, "-"); ok {
			b.WriteString("## " + name + "\nnothing visible: internals\n")
			continue
		}
		b.WriteString("## " + v + "\n### en\n- **New in " + v + ".** Text. `everywhere`\n")
	}
	return b.String()
}

func versionsOf(releases []Release) []string {
	var out []string
	for _, r := range releases {
		out = append(out, r.Version)
	}
	return out
}

func TestShow(t *testing.T) {
	five := fileWith("0.51.0", "0.50.0", "0.49.0", "0.48.0", "0.47.0")
	for name, tc := range map[string]struct {
		text, running, seen string
		notice              []string
		store               string
	}{
		"first use stores the running version":     {five, "0.49.0", "", nil, "0.49.0"},
		"unreadable seen value counts as unset":    {five, "0.49.0", "latest", nil, "0.49.0"},
		"update shows what came since":             {five, "0.49.0", "0.47.0", []string{"0.49.0", "0.48.0"}, "0.49.0"},
		"skipped versions show at most three":      {five, "0.51.0", "0.46.0", []string{"0.51.0", "0.50.0", "0.49.0"}, "0.51.0"},
		"same version":                             {five, "0.49.0", "0.49.0", nil, "0.49.0"},
		"rollback keeps the seen value":            {five, "0.48.0", "0.50.0", nil, "0.50.0"},
		"update after a rollback shows nothing":    {five, "0.50.0", "0.50.0", nil, "0.50.0"},
		"sections above the running one":           {five, "0.48.0", "0.47.0", []string{"0.48.0"}, "0.48.0"},
		"running version without a section":        {fileWith("0.47.0"), "0.47.1", "0.47.0", nil, "0.47.1"},
		"nothing visible moves the seen value":     {fileWith("0.48.0-", "0.47.0"), "0.48.0", "0.47.0", nil, "0.48.0"},
		"skipped news before a fix release":        {fileWith("0.47.0"), "0.47.1", "0.46.0", []string{"0.47.0"}, "0.47.1"},
		"skipped news before a silent release":     {fileWith("0.48.0-", "0.47.0"), "0.48.0", "0.46.0", []string{"0.47.0"}, "0.48.0"},
		"numbers, not strings":                     {fileWith("0.100.0", "0.99.0"), "0.100.0", "0.99.0", []string{"0.100.0"}, "0.100.0"},
		"v prefix on the running version":          {five, "v0.48.0", "0.47.0", []string{"0.48.0"}, "0.48.0"},
		"local build stores nothing":               {five, "dev", "", nil, ""},
		"branch build keeps the seen value":        {five, "feat/x", "0.47.0", nil, "0.47.0"},
		"no sections":                              {header, "0.48.0", "0.47.0", nil, "0.48.0"},
		"unreadable file keeps the news for later": {"garbage", "0.48.0", "0.47.0", nil, "0.47.0"},
		"unreadable file on first use":             {"garbage", "0.48.0", "", nil, "0.48.0"},
	} {
		got := Show(tc.text, tc.running, tc.seen)
		if !reflect.DeepEqual(versionsOf(got.Releases), tc.notice) || got.Seen != tc.store {
			t.Errorf("%s: Show = %v, store %q; want %v, store %q", name, versionsOf(got.Releases), got.Seen, tc.notice, tc.store)
		}
	}
}

func TestShow_CutsAReleaseToThreePointsAndHistoryKeepsAll(t *testing.T) {
	text := header + "## 0.47.0\n### en\n"
	for _, n := range []string{"1", "2", "3", "4", "5"} {
		text += "- **P" + n + ".** Text. `everywhere`\n"
	}
	notice := Show(text, "0.47.0", "0.46.0").Releases
	if len(notice) != 1 || len(notice[0].Points) != 3 || notice[0].Points[2].Title != "P3." {
		t.Errorf("notice = %+v, want the first three points", notice)
	}
	all := History(text, "0.47.0")
	if len(all) != 1 || len(all[0].Points) != 5 {
		t.Errorf("history = %+v, want all five points", all)
	}
}

func TestHistory_HoldsEveryReleaseWithPointsUpToTheRunningOne(t *testing.T) {
	text := fileWith("0.52.0", "0.51.0", "0.50.0-", "0.49.0", "0.48.0", "0.47.0")
	want := []string{"0.51.0", "0.49.0", "0.48.0", "0.47.0"}
	if got := versionsOf(History(text, "0.51.0")); !reflect.DeepEqual(got, want) {
		t.Errorf("History = %v, want %v", got, want)
	}
	for name, args := range map[string][2]string{"local build": {text, "dev"}, "unreadable file": {"garbage", "0.51.0"}} {
		if got := History(args[0], args[1]); got != nil {
			t.Errorf("%s: History = %v, want nothing", name, got)
		}
	}
}

func TestText_IsTheEmbeddedFile(t *testing.T) {
	doc, err := Parse(Text)
	if err != nil || len(doc.Languages) != 1 || doc.Languages[0] != "en" {
		t.Errorf("Parse(Text) = %+v, %v", doc, err)
	}
}
