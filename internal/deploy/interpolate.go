package deploy

import (
	"regexp"
	"strings"
)

var (
	variableName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*`)
	// bracedVariable splits the inside of `${…}` into name, operator and word.
	bracedVariable = regexp.MustCompile(`(?s)^([A-Za-z_][A-Za-z0-9_]*)(?:(:?[-+?])(.*))?$`)
)

// expandVariables replaces compose's variable references in s, `$$` with `$`; what is not a valid reference stays as written.
func expandVariables(s string, env map[string]string) string {
	var out strings.Builder
	for {
		i := strings.IndexByte(s, '$')
		if i < 0 {
			out.WriteString(s)
			return out.String()
		}
		out.WriteString(s[:i])
		s = s[i:]
		value, length := expandReference(s, env)
		out.WriteString(value)
		s = s[length:]
	}
}

// expandReference expands the reference s starts with and returns how much of s it covers.
func expandReference(s string, env map[string]string) (value string, length int) {
	if strings.HasPrefix(s, "$$") {
		return "$", 2
	}
	if name := variableName.FindString(s[1:]); name != "" {
		return env[name], 1 + len(name)
	}
	if end := closingBrace(s); end > 0 {
		if m := bracedVariable.FindStringSubmatch(s[2:end]); m != nil {
			return expandBraced(m[1], m[2], m[3], env), end + 1
		}
	}
	return "$", 1
}

// closingBrace returns the index of the brace that closes the `${` s starts with, or -1.
func closingBrace(s string) int {
	if !strings.HasPrefix(s, "${") {
		return -1
	}
	depth := 1
	for i := 2; i < len(s); i++ {
		switch {
		case strings.HasPrefix(s[i:], "$$"):
			i++
		case strings.HasPrefix(s[i:], "${"):
			depth++
			i++
		case s[i] == '}':
			if depth--; depth == 0 {
				return i
			}
		}
	}
	return -1
}

// expandBraced applies compose's `-`, `+` and `?` operators; a leading colon treats an empty value as unset.
func expandBraced(name, op, word string, env map[string]string) string {
	current, set := env[name]
	if strings.HasPrefix(op, ":") {
		set = current != ""
	}
	switch {
	case strings.HasSuffix(op, "-") && !set, strings.HasSuffix(op, "+") && set:
		return expandVariables(word, env)
	case strings.HasSuffix(op, "+"):
		return ""
	}
	return current
}
