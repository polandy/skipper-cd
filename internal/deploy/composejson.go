package deploy

import (
	"bufio"
	"bytes"
	"encoding/json"
	"slices"
	"strings"
)

// composeJSONLineCap bounds one line of a `--format json` read; compose emits one object per line.
const composeJSONLineCap = 1024 * 1024

// containerLine is the subset of `docker compose ps --format json` that rollout and the running-image read use.
type containerLine struct {
	ID      string `json:"ID"`
	Name    string `json:"Name"`
	Service string `json:"Service"`
	State   string `json:"State"`
	Health  string `json:"Health"`
	Image   string `json:"Image"`
	// ExitCode tells a finished one-shot (0) from a crashed container.
	ExitCode int `json:"ExitCode"`
	// Labels is "k=v,k=v" or an object, depending on the compose version.
	Labels json.RawMessage `json:"Labels,omitempty"`
}

// oneOffLabel is "True" on a container created by `docker compose run`, "False" on every other.
const (
	oneOffLabel = "com.docker.compose.oneoff"
	oneOffTrue  = "True"
	oneOffFalse = "False"
)

// isOneOff reports whether `docker compose run` created the container, so it is no replica of its service.
func (c containerLine) isOneOff() bool {
	var joined string
	if json.Unmarshal(c.Labels, &joined) == nil {
		pairs := strings.Split(joined, ",")
		// Compose marks every replica "False", so a "True" inside another label's value does not count.
		return slices.Contains(pairs, oneOffLabel+"="+oneOffTrue) && !slices.Contains(pairs, oneOffLabel+"="+oneOffFalse)
	}
	var labels map[string]string
	return json.Unmarshal(c.Labels, &labels) == nil && labels[oneOffLabel] == oneOffTrue
}

// parseComposeJSON parses `--format json` output, a JSON array or newline-delimited objects depending on the compose version.
func parseComposeJSON[T any](out []byte) ([]T, error) {
	trimmed := bytes.TrimSpace(out)
	if len(trimmed) == 0 {
		return nil, nil
	}
	if trimmed[0] == '[' {
		var lines []T
		if err := json.Unmarshal(trimmed, &lines); err != nil {
			return nil, err
		}
		return lines, nil
	}

	var lines []T
	sc := bufio.NewScanner(bytes.NewReader(trimmed))
	sc.Buffer(make([]byte, 0, 64*1024), composeJSONLineCap)
	for sc.Scan() {
		b := bytes.TrimSpace(sc.Bytes())
		if len(b) == 0 {
			continue
		}
		var line T
		if err := json.Unmarshal(b, &line); err != nil {
			return nil, err
		}
		lines = append(lines, line)
	}
	return lines, sc.Err()
}
