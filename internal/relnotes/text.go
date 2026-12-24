package relnotes

import (
	"html"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// maxTextBytes is the longest note kept.
	maxTextBytes = 256 << 10
	// linkOnlyLetters is the fewest letters beside its addresses that make a note more than a pointer.
	linkOnlyLetters = 40
)

const attributes = `(?:\s+[^\s"'<>/=]+(?:\s*=\s*(?:"[^"]*"|'[^']*'|[^\s"'<>]+))?)*\s*/?>`

var (
	codeRe    = regexp.MustCompile("(?ms)^[ \t]*```.*?(?:^[ \t]*```[ \t]*$|\\z)|^[ \t]*~~~.*?(?:^[ \t]*~~~[ \t]*$|\\z)|`[^`\n]+`")
	blockRe   = regexp.MustCompile(`(?i)</?(?:h[1-6]|p|div|ul|ol|li|br|hr|table|tr|details|summary|pre|blockquote|script|style)\b`)
	droppedRe = regexp.MustCompile(`(?is)<!--.*?(?:-->|\z)|<script\b[^>]*>.*?(?:</script\s*>|\z)|<style\b[^>]*>.*?(?:</style\s*>|\z)`)

	indentRe  = regexp.MustCompile(`(?m)^[ \t]+<`)
	anchorRe  = regexp.MustCompile(`(?is)<a\s[^>]*?href\s*=\s*["'](https?://[^"']*)["'][^>]*>(.*?)</a\s*>`)
	headingRe = regexp.MustCompile(`(?i)<h[1-6]` + attributes + `\s*`)
	itemRe    = regexp.MustCompile(`(?i)\s*<li` + attributes + `\s*(?:<p` + attributes + `\s*)?`)
	paraRe    = regexp.MustCompile(`(?i)</?(?:p|h[1-6])` + attributes)
	lineRe    = regexp.MustCompile(`(?i)</?(?:br|hr|div|ul|ol|table|tr|details|summary|pre|blockquote)` + attributes)
	cellRe    = regexp.MustCompile(`(?i)</(?:td|th)\s*>`)
	// Only known names are removed, so "<hostname>" in a note survives.
	inlineRe = regexp.MustCompile(`(?i)</?(?:a|abbr|b|code|del|em|i|img|ins|kbd|li|s|samp|span|strong|sub|sup|tbody|td|tfoot|th|thead|tt|u)` + attributes)

	blankRe    = regexp.MustCompile(`[ \t]*\n(?:[ \t]*\n)+`)
	trailingRe = regexp.MustCompile(`(?m)[ \t]+$`)
	addressRe  = regexp.MustCompile(`https?://[^\s<>()\[\]"']+`)
)

// noteText turns a release body into the kept text.
func noteText(body string) (text string, cut, linkOnly bool) {
	text = strings.ReplaceAll(body, "\r\n", "\n")
	isHTML := blockRe.MatchString(codeRe.ReplaceAllString(text, ""))
	text = outsideCode(text, func(s string) string {
		s = droppedRe.ReplaceAllString(s, "")
		if isHTML {
			s = reduceHTML(s)
		}
		return s
	})
	text = strings.TrimSpace(text)
	if len(text) > maxTextBytes {
		text, cut = cutText(text), true
	}
	return text, cut, isLinkOnly(text)
}

// outsideCode applies f to the parts of s that are no Markdown code.
func outsideCode(s string, f func(string) string) string {
	var b strings.Builder
	done := 0
	for _, code := range codeRe.FindAllStringIndex(s, -1) {
		b.WriteString(f(s[done:code[0]]))
		b.WriteString(s[code[0]:code[1]])
		done = code[1]
	}
	b.WriteString(f(s[done:]))
	return b.String()
}

func reduceHTML(s string) string {
	s = indentRe.ReplaceAllString(s, "<")
	s = anchorRe.ReplaceAllStringFunc(s, func(a string) string {
		m := anchorRe.FindStringSubmatch(a)
		address, label := m[1], inlineRe.ReplaceAllString(m[2], "")
		if label == "" || label == address {
			return address
		}
		return "[" + label + "](" + address + ")"
	})
	s = headingRe.ReplaceAllString(s, "\n\n## ")
	s = itemRe.ReplaceAllString(s, "\n- ")
	s = paraRe.ReplaceAllString(s, "\n\n")
	s = lineRe.ReplaceAllString(s, "\n")
	s = cellRe.ReplaceAllString(s, " ")
	s = html.UnescapeString(inlineRe.ReplaceAllString(s, ""))
	s = trailingRe.ReplaceAllString(s, "")
	return blankRe.ReplaceAllString(s, "\n\n")
}

// cutText cuts at the last line break within the limit, else after the last whole rune.
func cutText(s string) string {
	if i := strings.LastIndexByte(s[:maxTextBytes+1], '\n'); i > 0 {
		return s[:i]
	}
	end := maxTextBytes
	for !utf8.RuneStart(s[end]) {
		end--
	}
	return s[:end]
}

// isLinkOnly reports whether a note with an address says next to nothing else.
func isLinkOnly(text string) bool {
	if !addressRe.MatchString(text) {
		return false
	}
	letters := 0
	for _, r := range addressRe.ReplaceAllString(text, "") {
		if unicode.IsLetter(r) {
			letters++
		}
	}
	return letters < linkOnlyLetters
}
