//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// alertRecorder is a local generic notification target capturing every POSTed payload.
type alertRecorder struct {
	mu     sync.Mutex
	alerts []map[string]any
	server *httptest.Server
}

func newAlertRecorder(t *testing.T) *alertRecorder {
	t.Helper()
	r := &alertRecorder{}
	r.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var m map[string]any
		if err := json.NewDecoder(req.Body).Decode(&m); err == nil {
			r.mu.Lock()
			r.alerts = append(r.alerts, m)
			r.mu.Unlock()
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(r.server.Close)
	return r
}

func (r *alertRecorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.alerts)
}

func (r *alertRecorder) firstTo(status string) map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, a := range r.alerts {
		if a["to"] == status {
			return a
		}
	}
	return nil
}

// webAppHealth is the stub's container table (STUB_DOCKER_HEALTH_FILE) for web/app.
func webAppHealth(s *skipper, health string) string {
	return fmt.Sprintf("web-app\t%s\tapp\t/web-app-1\trunning\t%s\t0\t\n", filepath.Join(s.repoDir, "web"), health)
}

// startWithHealthFile starts "web" healthy via a health file the test then rewrites.
func startWithHealthFile(t *testing.T, extraCfg string) (*skipper, string) {
	t.Helper()
	healthFile := filepath.Join(t.TempDir(), "health.tsv")
	s := newSkipper(t, map[string]string{"STUB_DOCKER_HEALTH_FILE": healthFile}, extraCfg, []string{"web"})
	writeFile(t, healthFile, webAppHealth(s, "healthy"))
	s.bootstrap(t)
	return s, healthFile
}

// P10 — Health watch journey: unhealthy then recovery each POST an alert (the first
// deploy-correlated), history persists in healthwatch.yaml, the baseline never alerts.
func TestP10_HealthWatchAlertsOnUnhealthyAndRecovery(t *testing.T) {
	rec := newAlertRecorder(t)

	// The watchdog rides the shared health poller (ADR-0031); 1s cadence, headless without SSE.
	extraCfg := fmt.Sprintf(`runtime_health_poll_interval_seconds: 1
health_watch:
  debounce_polls: 1
  targets:
    - format: generic
      url: %q
`, rec.server.URL)

	s, healthFile := startWithHealthFile(t, extraCfg)

	statePath := filepath.Join(s.stateDir, "healthwatch.yaml")
	s.waitFor("healthwatch baseline persisted", func() bool {
		data, err := os.ReadFile(statePath)
		return err == nil && strings.Contains(string(data), "status: healthy")
	})
	if n := rec.count(); n != 0 {
		t.Fatalf("the baseline observation must not alert, got %d alerts", n)
	}

	writeFile(t, healthFile, webAppHealth(s, "unhealthy"))
	s.waitFor("unhealthy health alert", func() bool { return rec.firstTo("unhealthy") != nil })
	a := rec.firstTo("unhealthy")
	if a["type"] != "health" || a["stack"] != "web" || a["service"] != "app" || a["from"] != "healthy" {
		t.Errorf("unexpected alert payload: %v", a)
	}
	if a["deploy_correlated"] != true {
		t.Errorf("expected the transition correlated with the startup deploy, got %v", a)
	}

	writeFile(t, healthFile, webAppHealth(s, "healthy"))
	s.waitFor("recovery health alert", func() bool { return rec.firstTo("healthy") != nil })
	if a := rec.firstTo("healthy"); a["from"] != "unhealthy" {
		t.Errorf("unexpected recovery payload: %v", a)
	}

	data, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatalf("read healthwatch state: %v", err)
	}
	if !strings.Contains(string(data), "status: unhealthy") {
		t.Errorf("expected the unhealthy phase persisted, got:\n%s", data)
	}
}

// P11 — With alert_cooldown_seconds, a repeat failure inside the cooldown is persisted as
// suppressed but not POSTed (ADR-0031 amendment).
func TestP11_HealthWatchCooldownSuppressesRepeatFlap(t *testing.T) {
	rec := newAlertRecorder(t)

	extraCfg := fmt.Sprintf(`runtime_health_poll_interval_seconds: 1
health_watch:
  debounce_polls: 1
  alert_cooldown_seconds: 3600
  targets:
    - format: generic
      url: %q
`, rec.server.URL)

	s, healthFile := startWithHealthFile(t, extraCfg)

	statePath := filepath.Join(s.stateDir, "healthwatch.yaml")
	s.waitFor("healthwatch baseline persisted", func() bool {
		data, err := os.ReadFile(statePath)
		return err == nil && strings.Contains(string(data), "status: healthy")
	})

	// The first fail + recovery pair is delivered despite the cooldown.
	writeFile(t, healthFile, webAppHealth(s, "unhealthy"))
	s.waitFor("unhealthy health alert", func() bool { return rec.firstTo("unhealthy") != nil })
	writeFile(t, healthFile, webAppHealth(s, "healthy"))
	s.waitFor("recovery health alert", func() bool { return rec.firstTo("healthy") != nil })

	writeFile(t, healthFile, webAppHealth(s, "unhealthy"))
	s.waitFor("suppression persisted", func() bool {
		data, err := os.ReadFile(statePath)
		return err == nil && strings.Contains(string(data), "suppressed: true")
	})
	if n := rec.count(); n != 2 {
		t.Fatalf("the repeat failure must be suppressed by the cooldown, got %d alerts", n)
	}
}
