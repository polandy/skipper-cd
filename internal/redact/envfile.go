package redact

import (
	"regexp"
	"strings"
)

// envFileError matches compose's env-file parse error; groups: prefix with the file, line number, detail.
var envFileError = regexp.MustCompile(`^(failed to read /.*?: )(line \d+: )?(.*)$`)

// envFileForms maps how a parser message starts to the part of it that quotes nothing from the file.
var envFileForms = []struct{ start, published string }{
	{"unexpected character", "unexpected character in variable name"},
	{"unterminated quoted value", "unterminated quoted value"},
	{"key cannot contain a space", "key cannot contain a space"},
	{"key cannot be empty", "key cannot be empty"},
	{"zero length string", "zero length string"},
	{"invalid template", "invalid template"},
	{"required variable", "required variable is missing a value"},
	{unknownEnvFileForm, unknownEnvFileForm},
}

// unknownEnvFileForm replaces a compose message not listed above.
const unknownEnvFileForm = "cannot parse env file"

// EnvFileError drops the file content from a known env-file error; ok is false for any other line.
func EnvFileError(line string) (string, bool) {
	return envFileMessage(line, false)
}

// ComposeEnvFileError is EnvFileError for compose's own output, where an unknown form is dropped too.
func ComposeEnvFileError(line string) (string, bool) {
	return envFileMessage(line, true)
}

func envFileMessage(line string, fromCompose bool) (string, bool) {
	m := envFileError.FindStringSubmatch(line)
	if m == nil {
		return line, false
	}
	detail := strings.ToLower(m[3])
	for _, form := range envFileForms {
		if strings.HasPrefix(detail, form.start) {
			return m[1] + m[2] + form.published, true
		}
	}
	if !fromCompose {
		return line, false
	}
	return m[1] + m[2] + unknownEnvFileForm, true
}

// EnvFileFilter filters one output stream; the zero value is for a program other than compose, concurrent use is not safe.
type EnvFileFilter struct {
	FromCompose bool
	withhold    bool
}

// Line returns the publishable form of line; ok is false for one following an env-file error, which may continue it.
func (f *EnvFileFilter) Line(line string) (string, bool) {
	if f.withhold {
		return "", false
	}
	line, f.withhold = envFileMessage(line, f.FromCompose)
	return line, true
}
