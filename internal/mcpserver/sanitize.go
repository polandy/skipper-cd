package mcpserver

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/polandy/skipper-cd/internal/redact"
)

// Rune limits on one value: a line, an untrusted text and an identifier.
const (
	maxLineRunes      = 1000
	maxUntrustedRunes = 4000
	maxIdentRunes     = 200
	lineCutMarker     = "…[line cut]"
	textCutMarker     = "…[text cut]"
	identCutMarker    = "…[cut]"
)

// Sources of untrusted text, which a client must read as data only.
const (
	srcError          = "deploy_error"
	srcCommitSubject  = "commit_subject"
	srcCommitAuthor   = "commit_author"
	srcDiff           = "diff"
	srcSkipperLog     = "skipper_log"
	srcContainerLog   = "container_log"
	srcContainerState = "container_state"
)

// ansiSeq matches CSI and OSC terminal escape sequences; an unterminated OSC ends with its line.
var ansiSeq = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07\x1b\n]*(?:\x07|\x1b\\)?`)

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

// clean masks secrets, neutralizes hidden characters and cuts long lines.
func clean(text string) string {
	lines := strings.Split(redacted(text), "\n")
	for i, l := range lines {
		lines[i] = capRunes(l, maxLineRunes, lineCutMarker)
	}
	return strings.Join(lines, "\n")
}

// proseNamePattern is the character set of a name that may stand in trusted prose: a compose project, service, unit or commit.
var proseNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@-]{0,127}$`)

// proseName returns a repo-controlled name when it fits proseNamePattern, else empty, so prose never carries free text.
func proseName(name string) string {
	if proseNamePattern.MatchString(name) {
		return name
	}
	return ""
}

// ident cleans a short repo-controlled name (file, service, image) and caps its length.
func ident(text string) string {
	return capRunes(redacted(text), maxIdentRunes, identCutMarker)
}

// identAll applies ident to every element; nil stays nil.
func identAll(in []string) []string {
	if in == nil {
		return nil
	}
	out := make([]string, len(in))
	for i, v := range in {
		out[i] = ident(v)
	}
	return out
}

// formatMarker matches a format character as plain shows it.
var formatMarker = regexp.MustCompile(`<U\+[0-9A-F]{4,}>`)

// redacted is plain text with secrets masked; a line where a format character hid a secret drops its markers.
func redacted(text string) string {
	masked := strings.Split(redact.FreeText(strip(text, false)), "\n")
	shown := strings.Split(redact.FreeText(plain(text)), "\n")
	if len(shown) != len(masked) {
		return strings.Join(masked, "\n")
	}
	for i, l := range shown {
		if formatMarker.ReplaceAllString(l, "") == masked[i] {
			masked[i] = l
		}
	}
	return strings.Join(masked, "\n")
}

// plain strips terminal escapes and control characters and shows format characters (bidi, tags, zero width) as <U+XXXX>.
func plain(text string) string {
	return strip(text, true)
}

// strip removes terminal escapes and control characters; format characters are shown or dropped.
func strip(text string, showFormat bool) string {
	text = ansiSeq.ReplaceAllString(text, "")
	var b strings.Builder
	for _, r := range text {
		switch {
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case unicode.IsControl(r):
		case unicode.Is(unicode.Cf, r):
			if showFormat {
				fmt.Fprintf(&b, "<U+%04X>", r)
			}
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
