//go:build e2e

package e2e

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// P49 — Deviation: a container added on the host is exported and notified by the health poll, and cleared once it matches again.
func TestP49_HealthPollReportsAContainerAddedOnTheHost(t *testing.T) {
	rec, notified := newAlertRecorder(t), newAlertRecorder(t)
	psDir := t.TempDir()
	// The health watch keeps the poll running without a browser.
	extraCfg := fmt.Sprintf(`runtime_health_poll_interval_seconds: 1
health_watch:
  targets:
    - format: generic
      url: %q
notifications:
  - format: generic
    url: %q
    on: [failed]
`, rec.server.URL, notified.server.URL)
	s := newSkipper(t, map[string]string{"STUB_DOCKER_UI": "1", "STUB_DOCKER_PS_DIR": psDir}, extraCfg, []string{"web"})
	running := func(containers ...string) {
		var table strings.Builder
		for _, name := range containers {
			fmt.Fprintf(&table, "%s\t%s\tapp\t/%s\trunning\thealthy\t0\tnginx:1\n", name, filepath.Join(s.repoDir, "web"), name)
		}
		writeFile(t, filepath.Join(psDir, "health-web.tsv"), table.String())
	}
	writeFile(t, filepath.Join(psDir, "web.json"),
		`{"ID":"web-app-1","Service":"app","Name":"web-app-1","Image":"nginx:1","State":"running"}`+"\n")
	running("web-app-1")
	s.bootstrap(t)

	const series = `skipper_stack_deviation{stack="web"}`
	running("web-app-1", "web-app-2")
	s.waitFor("the deviation gauge", func() bool {
		v, ok := metricValue(s.metricsBody(), series)
		return ok && v == 1
	})
	s.waitFor("the difference message", func() bool { return len(notified.deviations()) == 1 })

	running("web-app-1")
	s.waitFor("the deviation gauge cleared", func() bool {
		_, ok := metricValue(s.metricsBody(), series)
		return !ok
	})
	s.waitFor("the all clear", func() bool { return len(notified.deviations()) == 2 })

	got := notified.deviations()
	for i, want := range []struct {
		cleared bool
		message string
	}{
		{false, "web: changed on the host\n\"app\" runs 2 containers, skipper deployed 1 container.\nNothing was corrected."},
		{true, "web: runs as deployed again\nThe running containers match what skipper deployed. skipper corrected nothing."},
	} {
		if got[i]["stack"] != "web" || got[i]["cleared"] != want.cleared || got[i]["message"] != want.message {
			t.Errorf("message %d = %v, want cleared %v and %q", i, got[i], want.cleared, want.message)
		}
	}
}

// deviations returns the recorded deviation payloads in order of arrival.
func (r *alertRecorder) deviations() []map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []map[string]any
	for _, a := range r.alerts {
		if a["type"] == "deviation" {
			out = append(out, a)
		}
	}
	return out
}
