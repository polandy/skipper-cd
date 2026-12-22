package deploy

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/polandy/skipper-cd/internal/redact"
)

// maskedValue replaces a masked value, or a whole line that belongs to one.
const maskedValue = "***"

var (
	// keyedLine splits a KEY=value, KEY: value or "KEY": value line, also as a list item or commented out, into prefix, entry quote, key, separator and value.
	keyedLine = regexp.MustCompile(`^(\s*(?:#\s*)?(?:-\s+)?(?:export\s+)?)(["']?)([A-Za-z_][A-Za-z0-9_.-]*)(["']?\s*=\s*|["']?\s*:\s+|["']\s*:|:$)(.*)$`)
	// blockScalar matches a YAML value that starts an indented multi-line block.
	blockScalar = regexp.MustCompile(`^[|>][0-9+-]*\s*(#.*)?$`)
	// readableValue matches a value that is no secret whatever its key: a switch or a plain variable reference.
	readableValue = regexp.MustCompile(`(?i)^(true|false|yes|no|on|off|enabled|disabled|\$[a-z_][a-z0-9_]*|\$\{[a-z_][a-z0-9_]*\})?$`)
	// nodeProperties matches the YAML anchors and tags before a value, or one of them standing alone.
	nodeProperties = regexp.MustCompile(`^(?:[&!]\S*\s+)+|^(?:&|!!)\S+$`)
	// mappingLine matches a "key:" line, which is structure rather than the value of the key above it.
	mappingLine = regexp.MustCompile(`^\s*(?:-\s+)?(?:"(?:[^"\\]|\\.)*"|'[^']*'|[A-Za-z_<][A-Za-z0-9_.<-]*)\s*:(\s|$)`)
	// paddedTail matches the last line of a base64 block, which reads like a KEY= entry.
	paddedTail = regexp.MustCompile(`^\s*[A-Za-z0-9+/]+={1,2}\s*$`)
	// hunkStart captures the first old and new line number of a hunk header.
	hunkStart = regexp.MustCompile(`^@@ -(\d+)(?:,\d+)? \+(\d+)`)
)

// openValue is a masked value that continues on the next lines of one side of a diff.
type openValue struct {
	quote      string // the closing quote still to come, "" when none
	block      bool   // every line deeper than indent belongs to the value
	pending    bool   // the value may start on a later line
	indentless bool   // a pending value may be a list at the key's own indent
	indent     int    // indent of the key that opened the value
	unknown    bool   // the lines above could not be read, so every line is masked
}

// diffSources holds the diffed file before and after the change; nil when unreadable.
type diffSources struct{ before, after []byte }

// maskDiff hides secret values in a git diff, keeping keys; envFile masks every value, otherwise only those of keys that name a secret (ADR-0070).
func maskDiff(diff string, envFile bool, src diffSources) string {
	lines := strings.Split(diff, "\n")
	inHunk := false
	var before, after openValue
	for i, line := range lines {
		switch {
		case strings.HasPrefix(line, "diff --git "):
			inHunk = false
		case strings.HasPrefix(line, "@@"):
			inHunk = true
			before, after = openValuesAt(line, envFile, src)
			lines[i] = maskHunkHeader(line, envFile)
		case line == "" || line[0] == '\\' || (!inHunk && isFileHeader(line)):
		case line[0] == '-':
			lines[i] = "-" + before.mask(line[1:], envFile)
		case line[0] == '+':
			lines[i] = "+" + after.mask(line[1:], envFile)
		default:
			old, cur := before.mask(line[1:], envFile), after.mask(line[1:], envFile)
			if old != line[1:] {
				cur = old
			}
			lines[i] = line[:1] + cur
		}
	}
	return strings.Join(lines, "\n")
}

// openValuesAt returns the state each side of a hunk inherits from the file lines above it.
func openValuesAt(header string, envFile bool, src diffSources) (before, after openValue) {
	m := hunkStart.FindStringSubmatch(header)
	if m == nil {
		return openValue{unknown: true}, openValue{unknown: true}
	}
	return openValueAt(src.before, m[1], envFile), openValueAt(src.after, m[2], envFile)
}

// openValueAt replays content up to the line numbered start; it fails closed when it cannot.
func openValueAt(content []byte, start string, envFile bool) openValue {
	var o openValue
	n, err := strconv.Atoi(start)
	if err == nil && n <= 1 {
		return o
	}
	lines := strings.Split(string(content), "\n")
	if err != nil || content == nil || n > len(lines) {
		return openValue{unknown: true}
	}
	for _, line := range lines[:n-1] {
		o.mask(line, envFile)
	}
	return o
}

// maskHunkHeader masks the source line git appends after the ranges; an env file's is dropped.
func maskHunkHeader(line string, envFile bool) string {
	end := strings.Index(line[2:], "@@")
	if end < 0 {
		return line
	}
	ranges, context := line[:end+4], line[end+4:]
	if envFile {
		return ranges
	}
	return ranges + new(openValue).mask(context, false)
}

// mask returns the line without its secret value and tracks a value that continues on the next line.
func (o *openValue) mask(line string, envFile bool) string {
	indent := len(line) - len(strings.TrimLeft(line, " \t"))
	trimmed := strings.TrimSpace(line)
	hidden := line[:indent] + maskedValue
	switch {
	case o.quote != "":
		if strings.Contains(line, o.quote) {
			o.quote = ""
		}
		return hidden
	case (o.unknown || o.block || o.pending) && trimmed == "":
		return line
	case o.unknown || o.block && indent > o.indent:
		return hidden
	case o.pending && strings.HasPrefix(trimmed, "#"):
		return new(openValue).mask(line, envFile)
	case o.pending && (indent > o.indent || o.indentless && indent == o.indent && strings.HasPrefix(trimmed, "- ")):
		if !mappingLine.MatchString(line) {
			o.openScalar(strings.TrimPrefix(trimmed, "- "))
			return hidden
		}
	}
	o.block, o.pending = false, false

	if envFile && paddedTail.MatchString(line) {
		return hidden
	}
	m := keyedLine.FindStringSubmatch(line)
	if m == nil {
		if envFile {
			return maskUnkeyed(line)
		}
		return line
	}
	prefix, entryQuote, key, sep, value := m[1], m[2], m[3], m[4], m[5]
	if strings.HasPrefix(sep, entryQuote) {
		entryQuote = "" // the quotes close around the key
	}
	if !envFile && !redact.IsSecretKey(key) {
		return line
	}
	masked := prefix + m[2] + key + sep + maskedValue
	mapped := !envFile && strings.Contains(sep, ":")
	if mapped {
		value = nodeProperties.ReplaceAllString(value, "")
	}
	quote, rest := openingQuote(entryQuote, value, envFile)
	open := quote != "" && !strings.Contains(rest, quote)
	// A mapping's siblings start in the key's column, also behind a list dash.
	o.indent = indent
	if mapped {
		o.indent = len(prefix)
	}
	switch {
	case envFile && !open:
		return masked
	case mapped && blockScalar.MatchString(value):
		o.block = true
		return line
	case open:
		o.quote, o.block = quote, !envFile
		return masked
	case strings.TrimSpace(value) == "" || mapped && strings.HasPrefix(value, "#"):
		o.pending, o.indentless = true, mapped
		if value == "" {
			return line
		}
		return masked
	}
	o.block = true
	if readableValue.MatchString(strings.Trim(strings.TrimSpace(value), `"',`)) {
		return line
	}
	return masked
}

// openingQuote returns the quote the value still has to close and what follows its opening.
func openingQuote(entryQuote, value string, envFile bool) (quote, rest string) {
	if entryQuote != "" || value == "" || value[0] != '"' && value[0] != '\'' {
		return entryQuote, value
	}
	n := 1
	if !envFile {
		n = quoteLen(value)
	}
	return value[:n], value[n:]
}

// openScalar tracks a value found on a line below its key: a block header or an unclosed quote.
func (o *openValue) openScalar(value string) {
	value = nodeProperties.ReplaceAllString(value, "")
	switch {
	case blockScalar.MatchString(value):
		o.block = true
	case value != "" && (value[0] == '"' || value[0] == '\''):
		if n := quoteLen(value); !strings.Contains(value[n:], value[:n]) {
			o.quote = value[:n]
		}
	}
}

// quoteLen is the length of the quote that opens value: 3 for a TOML triple quote, else 1.
func quoteLen(value string) int {
	if strings.HasPrefix(value, `"""`) || strings.HasPrefix(value, "'''") {
		return 3
	}
	return 1
}

// maskUnkeyed masks an env-file line that is no KEY=VALUE entry; a comment stays readable up to its first "=".
func maskUnkeyed(line string) string {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return line
	}
	if !strings.HasPrefix(trimmed, "#") {
		return maskedValue
	}
	if eq := strings.IndexByte(line, '='); eq >= 0 {
		return line[:eq+1] + maskedValue
	}
	return line
}

// isFileHeader reports a line of the header git writes before the first hunk.
func isFileHeader(line string) bool {
	for _, prefix := range []string{"--- ", "+++ ", "index ", "new file mode ", "deleted file mode "} {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}
