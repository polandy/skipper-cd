// Failure cause: the stderr lines that say why a command failed, condensed into the deploy error (ADR-0063).

package deploy

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/polandy/skipper-cd/internal/command"
	"github.com/polandy/skipper-cd/internal/redact"
)

const (
	// maxCausePart caps each line the cause is built from.
	maxCausePart = 160
	// maxCauseCommand caps the command BuildKit quotes in its verdict; its start identifies it.
	maxCauseCommand = 60
	// causeSeparator joins the process's own error line to BuildKit's verdict.
	causeSeparator = " — "
)

var (
	// ansiEscape matches a CSI escape sequence (colours, cursor movement).
	ansiEscape = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	// buildkitStep matches BuildKit's plain-progress step prefix ("#6 ").
	buildkitStep = regexp.MustCompile(`^#(\d+) `)
	// elapsedPrefix matches BuildKit's per-run elapsed stamp ("4.640 "), stripped so a repeat collapses (ADR-0056).
	elapsedPrefix = regexp.MustCompile(`^\d+\.\d+ `)
	// errorLine matches a line that announces an error in the usual spellings.
	errorLine = regexp.MustCompile(`^(E:|ERROR|Error|error|fatal|FATAL|panic:|npm ERR!|failed to solve)`)
	// quotedCommand matches the command inside BuildKit's verdict.
	quotedCommand = regexp.MustCompile(`process "(.*)" did not complete`)
)

// buildkitVerdict prefixes BuildKit's verdict on a failed step: "#6 ERROR: process … exit code: 100".
const buildkitVerdict = "ERROR: "

// causeLine is one stderr line with its BuildKit step split off.
type causeLine struct {
	step string
	text string
}

// withFailureCause appends the cause from a failed command's stderr to its error; without a stderr tail it is unchanged.
func withFailureCause(err error) error {
	cause := failureCause(command.StderrTail(err))
	if cause == "" {
		return err
	}
	return fmt.Errorf("%w: %s", err, cause)
}

// failureCause condenses stderr into one stable line: a failed BuildKit step's first error plus the verdict, else the last error line, else the last line.
func failureCause(tail []string) string {
	// Returned whole: later lines may continue the quoted value, and a cut would lose the line number.
	for _, raw := range tail {
		if cause, ok := redact.EnvFileError(raw); ok {
			return cause
		}
	}
	lines := normalizeCauseLines(tail)
	for i := len(lines) - 1; i >= 0; i-- {
		l := lines[i]
		if l.step == "" || !strings.HasPrefix(l.text, buildkitVerdict) {
			continue
		}
		verdict := shortenCause(shortenQuotedCommand(strings.TrimPrefix(l.text, buildkitVerdict)))
		if first := firstStepError(lines[:i], l.step); first != "" {
			return shortenCause(first) + causeSeparator + verdict
		}
		return verdict
	}
	for i := len(lines) - 1; i >= 0; i-- {
		if errorLine.MatchString(lines[i].text) {
			return shortenCause(lines[i].text)
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return shortenCause(lines[len(lines)-1].text)
}

// normalizeCauseLines strips escapes, progress redraws, step and elapsed prefixes, and drops empty or dash-only lines.
func normalizeCauseLines(tail []string) []causeLine {
	out := make([]causeLine, 0, len(tail))
	for _, raw := range tail {
		s := ansiEscape.ReplaceAllString(raw, "")
		if i := strings.LastIndexByte(s, '\r'); i >= 0 {
			s = s[i+1:]
		}
		var step string
		if m := buildkitStep.FindStringSubmatch(s); m != nil {
			step, s = m[1], s[len(m[0]):]
		}
		s = strings.TrimSpace(elapsedPrefix.ReplaceAllString(s, ""))
		if strings.Trim(s, "-") == "" {
			continue
		}
		out = append(out, causeLine{step: step, text: s})
	}
	return out
}

// firstStepError returns the step's first error line: tools like apt state the problem first, then add context lines.
func firstStepError(lines []causeLine, step string) string {
	for _, l := range lines {
		if l.step == step && errorLine.MatchString(l.text) {
			return l.text
		}
	}
	return ""
}

// shortenQuotedCommand cuts the quoted command to maxCauseCommand runes.
func shortenQuotedCommand(s string) string {
	m := quotedCommand.FindStringSubmatchIndex(s)
	if m == nil {
		return s
	}
	return s[:m[2]] + truncateRunes(s[m[2]:m[3]], maxCauseCommand) + s[m[3]:]
}

// shortenCause cuts one cause line to maxCausePart runes.
func shortenCause(s string) string {
	return truncateRunes(s, maxCausePart)
}

// truncateRunes cuts s to at most n runes, marking a cut with an ellipsis.
func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
