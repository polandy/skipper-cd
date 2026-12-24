package updatenotes

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// upgradeWords is in the order Scan reports them.
var upgradeWords = []struct {
	name    string
	pattern *regexp.Regexp
}{
	{"breaking", word(`\bbreaking\b`)},
	{"migration", word(`\bmigrat(e|ion|ing)\b`)},
	{"backup", word(`\bback ?up\b|\bdump\b`)},
	{"removed", word(`\bremoved?\b|\bno longer\b|\bdrop(s|ped)? support\b`)},
	{"renamed", word(`\brenamed?\b`)},
	{"deprecated", word(`\bdeprecat`)},
	{"manual", word(`\bmanual(ly)?\b`)},
	{"required version", word(`only supported from|\b(upgrade|update) to .{0,40}\bfirst\b`)},
	{"before updating", word(`\bbefore (you )?(upgrad|updat)`)},
	{"after updating", word(`\bafter (you )?(upgrad|updat)`)},
}

func word(pattern string) *regexp.Regexp { return regexp.MustCompile(`(?i)` + pattern) }

// Shorter names are common words or path pieces.
const (
	minEnvSearched    = 4
	minVolumeSearched = 5
)

// Scan returns the upgrade words and the stack names found in text.
func Scan(text string, facts Facts) (words, names []string) {
	for _, w := range upgradeWords {
		if w.pattern.MatchString(text) {
			words = append(words, w.name)
		}
	}
	images := facts.imageNames()
	for _, name := range facts.Names() {
		isShortEnv := slices.Contains(facts.EnvNames, name) && len(name) < minEnvSearched
		tooShort := isShortEnv && !slices.Contains(images, name) ||
			slices.Contains(facts.Volumes, name) && utf8.RuneCountInString(name) < minVolumeSearched
		if !tooShort && containsToken(text, name) {
			names = append(names, name)
		}
	}
	return words, names
}

// HasUpgradeWord reports whether text contains any upgrade word.
func HasUpgradeWord(text string) bool {
	words, _ := Scan(text, Facts{})
	return len(words) > 0
}

// containsToken reports whether token occurs with no letter, digit or underscore directly around it.
func containsToken(text, token string) bool {
	for from := 0; ; {
		i := strings.Index(text[from:], token)
		if i < 0 {
			return false
		}
		start := from + i
		before, _ := utf8.DecodeLastRuneInString(text[:start])
		after, _ := utf8.DecodeRuneInString(text[start+len(token):])
		if !isTokenRune(before) && !isTokenRune(after) {
			return true
		}
		from = start + 1
	}
}

func isTokenRune(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

var heading = regexp.MustCompile(`(?m)^#{1,4} `)

// Parts cuts text at Markdown headings into parts of at most limit characters; limit below 1 means no limit.
func Parts(text string, limit int) []string {
	if text == "" {
		return nil
	}
	if limit < 1 {
		return []string{text}
	}
	var parts []string
	part := ""
	for _, section := range sections(text) {
		if utf8.RuneCountInString(part)+utf8.RuneCountInString(section) <= limit {
			part += section
			continue
		}
		if part != "" {
			parts = append(parts, part)
		}
		for utf8.RuneCountInString(section) > limit {
			n := cutAt(section, limit)
			parts = append(parts, section[:n])
			section = section[n:]
		}
		part = section
	}
	return append(parts, part)
}

// sections splits text before every heading line.
func sections(text string) []string {
	var out []string
	start := 0
	for _, loc := range heading.FindAllStringIndex(text, -1) {
		if loc[0] > start {
			out = append(out, text[start:loc[0]])
			start = loc[0]
		}
	}
	return append(out, text[start:])
}

// cutAt is the byte length of the first part of a section longer than limit characters.
func cutAt(section string, limit int) int {
	end, half, chars := 0, 0, 0
	for i := range section {
		if chars == limit/2 {
			half = i
		}
		if chars == limit {
			end = i
			break
		}
		chars++
	}
	if newline := strings.LastIndexByte(section[:end], '\n'); newline >= half {
		return newline + 1
	}
	return end
}
