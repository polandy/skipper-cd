//go:build e2e

package e2e

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// actionRecorder keeps the Actions header of every ntfy request.
type actionRecorder struct {
	mu      sync.Mutex
	actions []string
	server  *httptest.Server
}

func newActionRecorder(t *testing.T) *actionRecorder {
	t.Helper()
	r := &actionRecorder{}
	r.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		r.actions = append(r.actions, req.Header.Get("Actions"))
		r.mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(r.server.Close)
	return r
}

func (r *actionRecorder) all() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.actions)
}

// P51 — With ui_url set, the deploy message and the health alert open the stack in the UI.
func TestE2E_NotificationsLinkToTheStack(t *testing.T) {
	deploys, alerts := newActionRecorder(t), newActionRecorder(t)
	extraCfg := fmt.Sprintf(`ui_url: https://skipper.example.org/
notifications:
  - format: ntfy
    url: %q
runtime_health_poll_interval_seconds: 1
health_watch:
  debounce_polls: 1
  targets:
    - format: ntfy
      url: %q
`, deploys.server.URL, alerts.server.URL)
	const open = "view, Open in skipper, https://skipper.example.org/#stacks/web, clear=false"

	s, healthFile := startWithHealthFile(t, extraCfg)

	// The startup run has one success, so its digest is the stack's ordinary message.
	s.waitFor("startup success notification", func() bool { return len(deploys.all()) == 1 })
	if got := deploys.all()[0]; got != open {
		t.Errorf("deploy Actions = %q, want %q", got, open)
	}

	statePath := filepath.Join(s.stateDir, "healthwatch.yaml")
	s.waitFor("healthwatch baseline persisted", func() bool {
		data, err := os.ReadFile(statePath)
		return err == nil && strings.Contains(string(data), "status: healthy")
	})
	writeFile(t, healthFile, webAppHealth(s, "unhealthy"))
	s.waitFor("unhealthy health alert", func() bool { return len(alerts.all()) == 1 })
	if got := alerts.all()[0]; got != open {
		t.Errorf("health Actions = %q, want %q", got, open)
	}
}
