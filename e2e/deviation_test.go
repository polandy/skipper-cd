//go:build e2e

package e2e

import (
	"fmt"
	"path/filepath"
	"testing"
)

// P49 — Deviation: an image changed on the host is exported by the health poll, and cleared once it matches again.
func TestP49_HealthPollReportsAnImageChangedOnTheHost(t *testing.T) {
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
	running := func(image string) {
		writeFile(t, filepath.Join(psDir, "health-web.tsv"), fmt.Sprintf(
			"web-app\t%s\tapp\t/web-app-1\trunning\thealthy\t0\t%s\n", filepath.Join(s.repoDir, "web"), image))
	}
	writeFile(t, filepath.Join(psDir, "web.json"),
		`{"ID":"web-app","Service":"app","Name":"web-app-1","Image":"nginx:1","State":"running"}`+"\n")
	running("nginx:1")
	s.bootstrap(t)

	const series = `skipper_stack_deviation{stack="web"}`
	running("nginx:2")
	s.waitFor("the deviation gauge", func() bool {
		v, ok := metricValue(s.metricsBody(), series)
		return ok && v == 1
	})

	running("nginx:1")
	s.waitFor("the deviation gauge cleared", func() bool {
		_, ok := metricValue(s.metricsBody(), series)
		return !ok
	})
}
