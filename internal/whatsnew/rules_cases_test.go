package whatsnew

import (
	"fmt"
	"strings"
	"testing"
)

const testChangelog = `# Changelog

## [0.47.1](url) (2026-12-28)

### Bug Fixes

* a fix

## [0.47.0](url) (2026-12-27)

### Features

* a feature

### [0.46.1](url) (2026-12-26)

### Bug Fixes

* a fix

## 0.46.0 (2026-12-25)

### Features

* from before since
`

func manifestOf(v string) string { return `{".": "` + v + `"}` }

func points(n int) string {
	out := "### en\n"
	for i := range n {
		out += fmt.Sprintf("- **P%d.** Text. `everywhere`\n", i)
	}
	return out
}

func sectionOf(v string) string { return "## " + v + "\n" + points(1) }

func expect(t *testing.T, name string, got []string, want ...string) {
	t.Helper()
	if len(want) == 0 {
		if len(got) != 0 {
			t.Errorf("%s: want no problem, got %q", name, got)
		}
		return
	}
	if len(got) != 1 {
		t.Errorf("%s: want one problem, got %q", name, got)
		return
	}
	for _, w := range append(want, "/whatsnew") {
		if !strings.Contains(got[0], w) {
			t.Errorf("%s: %q does not name %q", name, got[0], w)
		}
	}
}

func checkHead(body, manifest string) []string {
	return check(tree{text: header + body, changelog: testChangelog, manifest: manifestOf(manifest)}, nil)
}

func TestRuleR1_GrammarLanguagesCountsAndLengths(t *testing.T) {
	long := func(n int) string {
		return "## 0.47.0\n### en\n- **A.** " + strings.Repeat("ü", n-len("A. ")) + " `everywhere`\n"
	}
	expect(t, "160 characters", checkHead(long(160), "0.47.0"))
	expect(t, "161 characters", checkHead(long(161), "0.47.0"), "0.47.0", "161", "160")
	expect(t, "five points", checkHead("## 0.47.0\n"+points(5), "0.47.0"))
	expect(t, "six points", checkHead("## 0.47.0\n"+points(6), "0.47.0"), "0.47.0", "6 points")
	expect(t, "no points", checkHead("## 0.47.0\n### en\n", "0.47.0"), "0.47.0", "0 points")
	expect(t, "empty section", checkHead("## 0.47.0\n", "0.47.0"), "0.47.0", "### en")
	expect(t, "grammar", checkHead("## 0.47.0\nhello\n", "0.47.0"), "0.47.0")

	two := "# What's new\nlanguages: de, en\nsince: 0.47.0\n## 0.47.0\n"
	one := "- **A.** B. `C`\n"
	run := func(body string) []string {
		return check(tree{text: two + body, changelog: testChangelog, manifest: manifestOf("0.47.0")}, nil)
	}
	expect(t, "both languages", run("### de\n"+one+"### en\n"+one))
	expect(t, "a language missing", run("### de\n"+one), "0.47.0", "### en")
	expect(t, "counts differ", run("### de\n"+one+one+"### en\n"+one), "0.47.0", "same number")

	var many strings.Builder
	for i := 30; i > 9; i-- {
		fmt.Fprintf(&many, "## 0.%d.0\nnothing visible: x\n", i)
	}
	expect(t, "21 sections", check(tree{
		text: header + many.String(), manifest: manifestOf("0.30.0"),
		changelog: changelogOf(10, 30),
	}, nil), "0.10.0", "20")
}

func changelogOf(from, to int) string {
	out := ""
	for i := to; i >= from; i-- {
		out += fmt.Sprintf("## [0.%d.0](url)\n\n", i)
	}
	return out
}

func TestRuleR2_DescendingAndOnePendingSection(t *testing.T) {
	expect(t, "one pending", checkHead(sectionOf("0.48.0")+sectionOf("0.47.0"), "0.47.1"))
	expect(t, "ascending", checkHead(sectionOf("0.47.0")+sectionOf("0.47.1"), "0.47.1"), "0.47.1", "newest first")
	expect(t, "twice", checkHead(sectionOf("0.47.0")+sectionOf("0.47.0"), "0.47.0"), "0.47.0", "newest first")
	expect(t, "two pending", checkHead(sectionOf("0.49.0")+sectionOf("0.48.0")+sectionOf("0.47.0"), "0.47.0"), "0.48.0", "0.49.0")
}

func TestRuleR3_ReleasedSectionsAreInTheChangelog(t *testing.T) {
	expect(t, "patch heading in three hashes", checkHead(sectionOf("0.47.0")+sectionOf("0.46.1"), "0.47.1"))
	expect(t, "never released", checkHead(sectionOf("0.47.0")+sectionOf("0.46.5"), "0.47.0"), "0.46.5", "CHANGELOG.md")
}

func TestRuleR4_AReleaseWithFeaturesHasASection(t *testing.T) {
	expect(t, "missing", checkHead("", "0.47.0"), "0.47.0", "Features")
	expect(t, "points", checkHead(sectionOf("0.47.0"), "0.47.0"))
	expect(t, "nothing visible", checkHead("## 0.47.0\nnothing visible: internals\n", "0.47.0"))
	expect(t, "only fixes", checkHead("", "0.47.1"))
	expect(t, "before since", checkHead("", "0.46.0"))
	expect(t, "version unknown to the changelog", checkHead("", "0.48.0"), "0.48.0", "CHANGELOG.md")
	expect(t, "wrong pending heading", check(tree{
		text: header + sectionOf("0.46.2"), manifest: manifestOf("0.47.1"), changelog: testChangelog,
	}, nil), "0.46.2")
}

func TestCheck_UnreadableInputsFail(t *testing.T) {
	for name, m := range map[string]string{"not JSON": "x", "no root package": `{"a": "1.0.0"}`, "bad version": manifestOf("next")} {
		got := check(tree{text: header, changelog: testChangelog, manifest: m}, nil)
		expect(t, name, got, ".release-please-manifest.json")
	}
	expect(t, "bad header", check(tree{text: "x", changelog: testChangelog, manifest: manifestOf("0.47.1")}, nil), "line 1")
}

func TestRuleR5_ReleasedSectionsAreFrozen(t *testing.T) {
	released := sectionOf("0.47.0") + sectionOf("0.46.1")
	base := &tree{text: header + released, changelog: testChangelog, manifest: manifestOf("0.47.1")}
	run := func(body string) []string {
		return check(tree{text: header + body, changelog: testChangelog, manifest: manifestOf("0.47.1")}, base)
	}
	expect(t, "untouched", run(released))
	expect(t, "a new pending section", run(sectionOf("0.48.0")+released))
	expect(t, "changed", run(strings.Replace(released, "Text.", "Other.", 1)), "0.47.0", "frozen")
	expect(t, "newest deleted", run(sectionOf("0.46.1")), "0.47.0", "frozen")
	expect(t, "oldest deleted while fewer than 20 are left", run(sectionOf("0.47.0")), "0.46.1", "frozen")
	expect(t, "since raised", check(tree{
		text:      strings.Replace(header, "0.47.0", "9.0.0", 1) + released,
		changelog: testChangelog, manifest: manifestOf("0.47.1"),
	}, base), "since", "9.0.0")

	pending := &tree{text: header + sectionOf("0.48.0"), changelog: testChangelog, manifest: manifestOf("0.47.1")}
	expect(t, "a pending point leaves with its revert", check(tree{
		text: header, changelog: testChangelog, manifest: manifestOf("0.47.1"),
	}, pending))
}

func TestRuleR5_TheOldestMayGoOnceTwentyAreLeft(t *testing.T) {
	build := func(from, to int) string {
		out := header
		for i := to; i >= from; i-- {
			out += fmt.Sprintf("## 0.%d.0\nnothing visible: x\n", i)
		}
		return out
	}
	log := changelogOf(10, 30)
	base := &tree{text: build(10, 29), changelog: log, manifest: manifestOf("0.29.0")}
	head := tree{text: build(11, 30), changelog: log, manifest: manifestOf("0.30.0")}
	expect(t, "oldest rotated out", check(head, base))

	gap := strings.Replace(build(10, 30), "## 0.20.0\nnothing visible: x\n", "", 1)
	expect(t, "a middle one removed from a full file",
		check(tree{text: gap, changelog: log, manifest: manifestOf("0.30.0")}, base),
		"section 0.19.0 is kept but a newer one is gone")
}

func TestRuleR5_AllowsTheRepairOfARedMain(t *testing.T) {
	missing := &tree{text: header, changelog: testChangelog, manifest: manifestOf("0.47.0")}
	added := tree{text: header + sectionOf("0.47.0"), changelog: testChangelog, manifest: manifestOf("0.47.0")}
	expect(t, "the section R4 asks for", check(added, missing))

	fixes := &tree{text: header, changelog: testChangelog, manifest: manifestOf("0.47.1")}
	late := tree{text: header + sectionOf("0.47.1"), changelog: testChangelog, manifest: manifestOf("0.47.1")}
	expect(t, "a text for a released fix release", check(late, fixes), "0.47.1", "already released")

	wrong := &tree{text: header + sectionOf("0.46.5"), changelog: testChangelog, manifest: manifestOf("0.47.0")}
	expect(t, "a heading that was never released may be renamed", check(added, wrong))
}

func TestRuleR5_BaseWithoutTheFileOrUnreadable(t *testing.T) {
	head := tree{text: header, changelog: testChangelog, manifest: manifestOf("0.47.1")}
	expect(t, "the file is new", check(head, &tree{changelog: testChangelog, manifest: manifestOf("0.47.1")}))
	expect(t, "unreadable base", check(head, &tree{text: "x", changelog: testChangelog, manifest: manifestOf("0.47.1")}), "base")
}

func TestCheck_AReleaseWithOnlyFixesPassesEveryRule(t *testing.T) {
	released := header + sectionOf("0.47.0")
	base := &tree{text: released, changelog: testChangelog, manifest: manifestOf("0.47.0")}
	expect(t, "fix release", check(tree{text: released, changelog: testChangelog, manifest: manifestOf("0.47.1")}, base))
}
