package mcpserver

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/polandy/skipper-cd/internal/redact"
)

// Limits on one text value: a line longer than maxLineRunes is cut, and an
// untrusted text longer than maxUntrustedRunes is cut as a whole.
const (
	maxLineRunes      = 1000
	maxUntrustedRunes = 4000
	lineCutMarker     = "…[line cut]"
	textCutMarker     = "…[text cut]"
)

// Sources of untrusted text: whoever can push to the deploy repo or make a
// container log controls these, so a client must read them as data only.
const (
	srcError         = "deploy_error"
	srcCommitSubject = "commit_subject"
	srcCommitAuthor  = "commit_author"
	srcDiff          = "diff"
)

// ansiSeq matches CSI and OSC terminal escape sequences.
var ansiSeq = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)?`)

// Untrusted frames text skipper did not write itself; Source names where it came from.
type Untrusted struct {
	Source string `json:"untrusted"`
	Text   string `json:"text"`
}

// untrusted returns text cleaned, capped and framed with its source; nil for empty text.
func untrusted(source, text string) *Untrusted {
	if text == "" {
		return nil
	}
	return &Untrusted{Source: source, Text: capRunes(clean(text), maxUntrustedRunes, textCutMarker)}
}

// clean makes text safe to hand to a model: terminal escapes and control
// characters removed, invisible characters made visible, secrets masked and
// long lines cut.
func clean(text string) string {
	text = redact.FreeText(plain(text))
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		lines[i] = capRunes(l, maxLineRunes, lineCutMarker)
	}
	return strings.Join(lines, "\n")
}

// plain strips terminal escapes and control characters and shows invisible
// formatting characters (bidi, tags, zero width) as <U+XXXX>.
func plain(text string) string {
	text = ansiSeq.ReplaceAllString(text, "")
	var b strings.Builder
	for _, r := range text {
		switch {
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case unicode.IsControl(r):
		case unicode.Is(unicode.Cf, r):
			fmt.Fprintf(&b, "<U+%04X>", r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// capRunes cuts s to n runes and appends marker when it was longer.
func capRunes(s string, n int, marker string) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + marker
}
