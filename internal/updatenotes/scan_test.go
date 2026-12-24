package updatenotes

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestScan_ReportsEveryUpgradeWordInOrder(t *testing.T) {
	text := `After you upgrade, check it. Before updating, make a BACKUP.
Only supported from 2.0. Do this Manually. Deprecated. RENAMED. No longer used.
Run the migration. Breaking.`
	want := []string{"breaking", "migration", "backup", "removed", "renamed", "deprecated", "manual",
		"required version", "before updating", "after updating"}

	words, names := Scan(text, Facts{})

	if !slices.Equal(words, want) {
		t.Errorf("words = %q, want %q", words, want)
	}
	if names != nil {
		t.Errorf("names = %q, want none without facts", names)
	}
}

func TestHasUpgradeWord_MatchesEveryForm(t *testing.T) {
	for _, text := range []string{
		"please migrate", "migrating now", "back up first", "take a dump", "removes nothing: remove", "was removed",
		"we drop support", "drops support", "dropped support", "deprecation", "manual step",
		"upgrade to 1.2 first", "update to the latest 1.x release first", "before you upgrade", "after updating",
	} {
		if !HasUpgradeWord(text) {
			t.Errorf("HasUpgradeWord(%q) = false, want true", text)
		}
	}
	for _, text := range []string{"", "unbreaking", "migrator", "backups", "update to 2.0", "removal", "manuals"} {
		if HasUpgradeWord(text) {
			t.Errorf("HasUpgradeWord(%q) = true, want false", text)
		}
	}
}

func TestScan_PlainChangelogHasNoWord(t *testing.T) {
	text := "## 2.1.0\n- Fix a crash on start\n- Add a dark theme\n- Fix the date in the export\n- Add PAPERLESS_URL docs"

	words, names := Scan(text, Facts{EnvNames: []string{"PAPERLESS_URL"}})

	if !slices.Equal(names, []string{"PAPERLESS_URL"}) {
		t.Fatalf("names = %q, want the scan to have read the text", names)
	}
	if words != nil {
		t.Errorf("words = %q, want none", words)
	}
}

func TestScan_NamesAreWholeTokens(t *testing.T) {
	facts := Facts{EnvNames: []string{"PAPERLESS_URL"}, Volumes: []string{"/media"}}
	for _, text := range []string{"PAPERLESS_URL_PREFIX", "XPAPERLESS_URL", "PAPERLESS_URL2", "ÄPAPERLESS_URL",
		"paperless_url", "/mediathek", "/srv/x/media"} {
		if _, names := Scan(text, facts); names != nil {
			t.Errorf("Scan(%q) names = %q, want none", text, names)
		}
	}
	_, names := Scan("PAPERLESS_URL_PREFIX and `PAPERLESS_URL`, mounted at /media.", facts)
	if want := []string{"PAPERLESS_URL", "/media"}; !slices.Equal(names, want) {
		t.Errorf("names = %q, want %q", names, want)
	}
}

func TestScan_ShortNamesAreNotSearched(t *testing.T) {
	facts := Facts{EnvNames: []string{"PUID", "TZ", "UID"}, Volumes: []string{"/app", "/data"}}

	_, names := Scan("TZ UID PUID /app /data", facts)

	if want := []string{"PUID", "/data"}; !slices.Equal(names, want) {
		t.Errorf("names = %q, want %q", names, want)
	}
}

func TestScan_ShortEnvNameThatIsAlsoAnImageIsSearched(t *testing.T) {
	facts := Facts{EnvNames: []string{"UID", "app"}, Images: []string{"x/app"}}

	_, names := Scan("UID: needs app 2", facts)

	if want := []string{"app"}; !slices.Equal(names, want) {
		t.Errorf("names = %q, want %q", names, want)
	}
}

func TestScan_ImageCountsByItsRepositoryName(t *testing.T) {
	facts := Facts{Images: []string{"ghcr.io/immich-app/postgres", "redis", "valkey/valkey"}}

	_, names := Scan("Needs postgres 16; redisearch is unrelated. immich-app is the publisher.", facts)

	if want := []string{"postgres"}; !slices.Equal(names, want) {
		t.Errorf("names = %q, want %q", names, want)
	}
}

func TestParts_SplitsBeforeHeadingsAndJoinsNeighbours(t *testing.T) {
	text := "intro\n# A\naaaa\n## B\nbbbb\n##### not a heading\n#nor this\n#### C\ncc\n"
	for _, tc := range []struct {
		name string
		max  int
		want []string
	}{
		{"all fits", 100, []string{text}},
		{"neighbours joined", 45, []string{"intro\n# A\naaaa\n", "## B\nbbbb\n##### not a heading\n#nor this\n", "#### C\ncc\n"}},
		{"no limit", 0, []string{text}},
	} {
		if got := Parts(text, tc.max); !slices.Equal(got, tc.want) {
			t.Errorf("%s: Parts = %q, want %q", tc.name, got, tc.want)
		}
	}
	if got := Parts("", 10); got != nil {
		t.Errorf("Parts of nothing = %q, want none", got)
	}
}

func TestParts_CutsALongSectionAtALineBreakInItsSecondHalf(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		want       []string
	}{
		{"line break", "aaaaaa\nbbbbbbbb", []string{"aaaaaa\n", "bbbbbbbb"}},
		{"line break as last character", "aaaaaaaaa\nbb", []string{"aaaaaaaaa\n", "bb"}},
		{"line break too early", "aa\nbbbbbbbbbbbb", []string{"aa\nbbbbbbb", "bbbbb"}},
		{"characters, not bytes", strings.Repeat("ä", 12), []string{strings.Repeat("ä", 10), "ää"}},
		{"rest joins the next section", "aaaaaaaaaaaa\n# B\n", []string{"aaaaaaaaaa", "aa\n# B\n"}},
	} {
		if got := Parts(tc.text, 10); !slices.Equal(got, tc.want) {
			t.Errorf("%s: Parts = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestParts_KeepsEveryCharacter(t *testing.T) {
	const size, limit = 40000, 3000
	for name, unit := range map[string]string{
		"with headings":    "## Release\n- Fix a thing — ünïcode\n\n",
		"without headings": "- Fix a thing — ünïcode\n",
		"one line":         "word ",
	} {
		text := string([]rune(strings.Repeat(unit, size))[:size])
		parts := Parts(text, limit)
		if got := strings.Join(parts, ""); got != text {
			t.Errorf("%s: joined parts differ from the input (%d of %d bytes)", name, len(got), len(text))
		}
		for i, p := range parts {
			if n := utf8.RuneCountInString(p); n > limit {
				t.Errorf("%s: part %d has %d characters, limit %d", name, i, n, limit)
			}
		}
	}
}
