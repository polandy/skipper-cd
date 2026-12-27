package redact

import (
	"regexp"
	"slices"
	"strings"
)

var (
	// keyValue matches key=value, key: value and "key": "value"; groups: key, separator, value.
	keyValue = regexp.MustCompile(`([A-Za-z][A-Za-z0-9_.-]*)("?\s*[:=]\s*)("[^"]*"|'[^']*'|[^\s"',;&]+)`)
	// authHeader matches the credential of a Bearer or Basic authorization value.
	authHeader = regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]{8,}`)
	// schemeEnd matches a value ending in the scheme word of a credential that may follow; group 1 is the text before it.
	schemeEnd = regexp.MustCompile(`(?i)^(.*)\b(?:bearer|basic)$`)
	// maskedScheme matches a scheme word kept only until authHeader has run.
	maskedScheme = regexp.MustCompile(`(?i)` + schemeSep + `(bearer|basic)`)
	// openBrackets matches what may stand before a scheme word without being part of a secret.
	openBrackets = regexp.MustCompile(`^[\[({<]*$`)
	// tokenPrefix matches well-known token formats (GitHub, GitLab, Slack, AWS key ids).
	tokenPrefix = regexp.MustCompile(`\b(gh[opusr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|glpat-[A-Za-z0-9_-]{20,}|xox[abpr]-[A-Za-z0-9-]{10,}|AKIA[0-9A-Z]{16})\b`)
	// pemPrivate matches a private-key PEM body up to its END line or the end of a cut text.
	pemPrivate = regexp.MustCompile(`(-----BEGIN [A-Z ]*PRIVATE KEY-----\n)[\s\S]*?(\n-----END [A-Z ]*PRIVATE KEY-----|\z)`)
	// keyWordSep splits a free-text key into words; logs use more separators than env files.
	keyWordSep = regexp.MustCompile(`[_.-]`)
)

// schemeSep parts a mask from the scheme word that belongs to the masked value.
const schemeSep = "\x00"

// FreeText masks URL credentials, secret key=value pairs, auth headers, token formats and PEM keys (ADR-0075).
func FreeText(text string) string {
	text = maskURLUserinfo(text)
	text = pemPrivate.ReplaceAllString(text, "${1}"+Mask+"${2}")
	text = tokenPrefix.ReplaceAllString(text, Mask)
	// Line by line first, or a pair spanning lines could take the key of the next line's secret.
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		lines[i] = maskKeyValues(l)
	}
	text = maskKeyValues(strings.Join(lines, "\n"))
	// After the pairs, or "Basic" before a secret pair would take its key for the credential.
	text = authHeader.ReplaceAllString(text, "${1} "+Mask)
	return maskedScheme.ReplaceAllString(text, "")
}

// maskKeyValues masks secret pairs, rescanning a non-secret pair's value for an inner one.
func maskKeyValues(text string) string {
	var b strings.Builder
	pos := 0
	for pos < len(text) {
		m := keyValue.FindStringSubmatchIndex(text[pos:])
		if m == nil {
			break
		}
		key, sep, value := text[pos+m[2]:pos+m[3]], text[pos+m[4]:pos+m[5]], text[pos+m[6]:pos+m[7]]
		quote := ""
		if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') {
			quote, value = value[:1], value[1:len(value)-1]
		}
		if !isSecretFreeKey(strings.Trim(key, `"`), value) {
			b.WriteString(text[pos : pos+m[6]])
			pos += m[6]
			continue
		}
		b.WriteString(text[pos : pos+m[2]])
		masked := Mask
		if quote == "" {
			masked = maskValue(value)
		}
		b.WriteString(key + sep + quote + masked + quote)
		pos += m[1]
	}
	b.WriteString(text[pos:])
	return b.String()
}

// maskValue masks an unquoted secret value but leaves a scheme word at its end for authHeader.
func maskValue(value string) string {
	m := schemeEnd.FindStringSubmatch(value)
	switch {
	case m == nil:
		return Mask
	case openBrackets.MatchString(m[1]):
		return value
	default:
		return Mask + schemeSep + value[len(m[1]):]
	}
}

// isSecretFreeKey is isSecret with "." and "-" also separating the key's words.
func isSecretFreeKey(k, v string) bool {
	if len(v) < minSecretLen || plainValue.MatchString(v) || v == Mask {
		return false
	}
	return slices.ContainsFunc(keyWordSep.Split(k, -1), secretWord.MatchString)
}
