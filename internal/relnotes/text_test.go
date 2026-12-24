package relnotes

import (
	"strings"
	"testing"
)

func TestText_HTMLBecomesPlainText(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"markdown stays", "## Changes\r\n\r\n- use `<div>` &amp; <name> <https://x.example>\r\n", "## Changes\n\n- use `<div>` &amp; <name> <https://x.example>"},
		{"headings, lists, entities", "<h2 class=\"a>b\">Breaking</h2>\n<ul>\n  <li>drop <code>FOO</code> &amp; bar</li>\n  <li>\n    <p>second</p>\n  </li>\n</ul>\n<p>a<br/>b</p>", "## Breaking\n\n- drop FOO & bar\n- second\n\na\nb"},
		{"script and style are dropped", "<p>keep</p><script>alert(1)</script><style>p{}</style><SCRIPT>never closed", "keep"},
		{"comments are dropped", "<!-- generated -->\nhello", "hello"},
		{"links keep their address", `<p>See <a href="https://x.example/c">the <b>log</b></a> and <a href='https://y.example'>https://y.example</a></p>`, "See [the log](https://x.example/c) and https://y.example"},
		{"code fences are not reduced", "<details>x</details>\n\n```\n<p>&lt;</p>\n```", "x\n\n```\n<p>&lt;</p>\n```"},
		{"spaces around inline code stay", "<p>Use `x` now</p>\n<p>`a` <b>bold</b> `b`</p>", "Use `x` now\n\n`a` bold `b`"},
		{"comments holding code are dropped", "a\n<!-- see `config.yml` for details -->\n<!--\n```\nsecret\n```\n-->\nb", "a\n\n\nb"},
		{"an unclosed comment with code is dropped", "a <!-- `x` tail", "a"},
		{"comment marks inside code stay", "<p>`<!--` and</p>\n\n```\n<!-- kept -->\n```", "`<!--` and\n\n```\n<!-- kept -->\n```"},
		{"a link with code in its label keeps its address", `<p><a href="https://x.example/f">fix ` + "`foo`" + `</a></p>`, "[fix `foo`](https://x.example/f)"},
		{"a NUL byte is no code placeholder", "<p>a\x000\x00 `c`</p>", "a0 `c`"},
		{"empty", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, cut, _ := noteText(tc.body); got != tc.want || cut {
				t.Errorf("noteText = %q, cut %v, want %q", got, cut, tc.want)
			}
		})
	}
}

func TestText_LinkOnlyNote(t *testing.T) {
	long := strings.Repeat("a", 40)
	for _, tc := range []struct {
		body string
		want bool
	}{
		{"https://x.example/changelog", true},
		{"See [the release notes](https://x.example/changelog).", true},
		{"<!-- Release notes generated using configuration in .github/release.yml -->\r\n**Full Changelog**: https://x.example/compare/a...b", true},
		{`<p><a href="https://x.example">Changelog</a></p>`, true},
		{long[1:] + " https://x.example", true},
		{long + " https://x.example", false},
		{"Small fixes.", false},
		{"", false},
	} {
		if _, _, got := noteText(tc.body); got != tc.want {
			t.Errorf("noteText(%q) linkOnly = %v, want %v", tc.body, got, tc.want)
		}
	}
}

func TestText_CutAtTheLimit(t *testing.T) {
	line := strings.Repeat("x", 1023) + "\n"
	for _, tc := range []struct {
		name, body, want string
		cut              bool
	}{
		{"at the limit", strings.Repeat("y", maxTextBytes), strings.Repeat("y", maxTextBytes), false},
		{"at a line break", strings.Repeat(line, 257), strings.TrimSuffix(strings.Repeat(line, 256), "\n"), true},
		{"one long line keeps whole runes", "y" + strings.Repeat("ä", maxTextBytes/2), "y" + strings.Repeat("ä", maxTextBytes/2-1), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, cut, _ := noteText(tc.body)
			if got != tc.want || cut != tc.cut {
				t.Errorf("len = %d, cut = %v, want %d, %v", len(got), cut, len(tc.want), tc.cut)
			}
		})
	}
}
