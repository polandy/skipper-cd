package relnotes

import (
	"html"
	"regexp"
	"strconv"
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

const (
	// A fence, or code between backticks.
	codePattern = "(?ms:^[ \t]*```.*?(?:^[ \t]*```[ \t]*$|\\z))|(?ms:^[ \t]*~~~.*?(?:^[ \t]*~~~[ \t]*$|\\z))|`[^`\n]+`"
	// An HTML comment, a script or a style element.
	droppedPattern = `(?is:<!--.*?(?:-->|\z)|<script\b[^>]*>.*?(?:</script\s*>|\z)|<style\b[^>]*>.*?(?:</style\s*>|\z))`
)

var (
	// One pattern for both, so whichever starts first holds the other.
	tokenRe = regexp.MustCompile(codePattern + "|" + droppedPattern)
	blockRe = regexp.MustCompile(`(?i)</?(?:h[1-6]|p|div|ul|ol|li|br|hr|table|tr|details|summary|pre|blockquote|script|style)\b`)

	placeholderRe = regexp.MustCompile("\x00([0-9]+)\x00")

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
	// NUL marks the placeholders, so the body must hold none.
	text = strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\x00", "")
	text, code := maskCode(text)
	if blockRe.MatchString(text) {
		text = reduceHTML(text)
	}
	text = strings.TrimSpace(unmaskCode(text, code))
	if len(text) > maxTextBytes {
		text, cut = cutText(text), true
	}
	return text, cut, isLinkOnly(text)
}

// maskCode drops comments, scripts and styles, and puts a placeholder where Markdown code stands.
func maskCode(s string) (masked string, code []string) {
	masked = tokenRe.ReplaceAllStringFunc(s, func(token string) string {
		if strings.HasPrefix(token, "<") {
			return ""
		}
		code = append(code, token)
		return "\x00" + strconv.Itoa(len(code)-1) + "\x00"
	})
	return masked, code
}

// unmaskCode puts the code back.
func unmaskCode(s string, code []string) string {
	return placeholderRe.ReplaceAllStringFunc(s, func(p string) string {
		i, err := strconv.Atoi(strings.Trim(p, "\x00"))
		if err != nil || i >= len(code) {
			return p
		}
		return code[i]
	})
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
