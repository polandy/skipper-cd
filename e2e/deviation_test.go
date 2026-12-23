//go:build e2e

package e2e

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// P49 — Deviation: a container added on the host is exported by the health poll, and cleared once it matches again.
func TestP49_HealthPollReportsAContainerAddedOnTheHost(t *testing.T) {
	rec := newAlertRecorder(t)
	psDir := t.TempDir()
	// The health watch keeps the poll running without a browser.
	extraCfg := fmt.Sprintf(`runtime_health_poll_interval_seconds: 1
health_watch:
  targets:
    - format: generic
      url: %q
`, rec.server.URL)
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

	running("web-app-1")
	s.waitFor("the deviation gauge cleared", func() bool {
		_, ok := metricValue(s.metricsBody(), series)
		return !ok
	})
}
