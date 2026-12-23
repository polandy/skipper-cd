//go:build e2e

package e2e

import (
	"fmt"
	"net/http"
	"os"
	"testing"
)

func (r *alertRecorder) countStatus(status string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, a := range r.alerts {
		if a["status"] == status {
			n++
		}
	}
	return n
}

func (r *alertRecorder) lastStatus(status string) map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := len(r.alerts) - 1; i >= 0; i-- {
		if r.alerts[i]["status"] == status {
			return r.alerts[i]
		}
	}
	return nil
}

// startNotified starts "web" with the recorder as target, awaits the startup success, pushes a bump.
func startNotified(t *testing.T, stubEnv map[string]string, stackCfg string) (*skipper, *alertRecorder) {
	t.Helper()
	rec := newAlertRecorder(t)
	extraCfg := fmt.Sprintf("notifications:\n  - format: generic\n    url: %q\n", rec.server.URL)
	s := newSkipper(t, stubEnv, extraCfg, []string{"web"})
	if stackCfg != "" {
		s.stackCfg = map[string]string{"web": stackCfg}
	}
	s.bootstrap(t)
	s.waitFor("startup success notification", func() bool { return rec.countStatus("success") == 1 })

	s.setStackImage("web", "1.26")
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202", code)
	}
	return s, rec
}

// P27 — A successful deploy is POSTed to the generic target (ADR-0020).
func TestE2E_NotifiesSuccessToGenericTarget(t *testing.T) {
	s, rec := startNotified(t, nil, "")
	s.waitFor("success notification for the pushed change", func() bool { return rec.countStatus("success") == 2 })

	if a := rec.lastStatus("success"); a["stack"] != "web" {
		t.Errorf("unexpected success payload: %v", a)
	}
}

// P28 — A failed deploy with `rollback: false` is POSTed as `failed` with its error.
func TestE2E_NotifiesFailureToGenericTarget(t *testing.T) {
	s, rec := startNotified(t, map[string]string{"STUB_DOCKER_FAIL_NTH_UP": "2"}, "    rollback: false\n")
	s.waitFor("failed notification", func() bool { return rec.countStatus("failed") == 1 })

	a := rec.lastStatus("failed")
	if a["stack"] != "web" || a["error"] == nil || a["error"] == "" {
		t.Errorf("unexpected failed payload: %v", a)
	}
	if n := rec.countStatus("rolled_back"); n != 0 {
		t.Errorf("rollback: false must not notify rolled_back, got %d", n)
	}
}

// P29 — A rolled-back deploy is POSTed as `rolled_back`, never as `failed`.
func TestE2E_NotifiesRollbackToGenericTarget(t *testing.T) {
	s, rec := startNotified(t, map[string]string{"STUB_DOCKER_FAIL_NTH_UP": "2"}, "")
	s.waitFor("rolled_back notification", func() bool { return rec.countStatus("rolled_back") == 1 })

	if a := rec.lastStatus("rolled_back"); a["stack"] != "web" {
		t.Errorf("unexpected rolled_back payload: %v", a)
	}
	if n := rec.countStatus("failed"); n != 0 {
		t.Errorf("a rollback must not also notify failed, got %d", n)
	}
	if n := rec.countStatus("success"); n != 1 {
		t.Errorf("success notifications = %d, want only the startup one", n)
	}
}

func (r *alertRecorder) countKind(kind string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, a := range r.alerts {
		if a["kind"] == kind {
			n++
		}
	}
	return n
}

// P34 — A run's successes arrive as one digest payload (docs/dev/notification-digest-spec.md).
func TestE2E_NotifiesRunSuccessesAsOneDigest(t *testing.T) {
	rec := newAlertRecorder(t)
	extraCfg := fmt.Sprintf("notifications:\n  - format: generic\n    url: %q\n", rec.server.URL)
	s := newSkipper(t, nil, extraCfg, []string{"api", "web"})
	s.bootstrap(t)
	s.waitFor("run digest notification", func() bool { return rec.countKind("run_digest") == 1 })

	// The digest flushes after the run's events, so a per-stack success would already be here.
	if n := rec.countStatus("success"); n != 0 {
		t.Errorf("a digested run must not also POST single successes, got %d", n)
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	for _, a := range rec.alerts {
		if a["kind"] != "run_digest" {
			continue
		}
		if got := fmt.Sprint(a["stacks"]); got != "[api web]" {
			t.Errorf("digest stacks = %s, want [api web]", got)
		}
		if evs, _ := a["events"].([]any); len(evs) != 2 {
			t.Errorf("digest events = %d, want 2", len(evs))
		}
	}
}

// syncAlerts returns the "type": "sync" payloads in arrival order.
func (r *alertRecorder) syncAlerts() []map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []map[string]any
	for _, a := range r.alerts {
		if a["type"] == "sync" {
			out = append(out, a)
		}
	}
	return out
}

// P47 — A lasting sync outage is POSTed once, and its end once (ADR-0020).
func TestE2E_NotifiesSyncOutageAndRecovery(t *testing.T) {
	rec := newAlertRecorder(t)
	extraCfg := fmt.Sprintf("notifications:\n  - format: generic\n    url: %q\n", rec.server.URL)
	s := startSkipperOpts(t, nil, extraCfg, "web")

	away := s.origin + ".away"
	if err := os.Rename(s.origin, away); err != nil {
		t.Fatalf("move origin away: %v", err)
	}
	for run := 1; run <= 3; run++ {
		if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
			t.Fatalf("webhook status = %d, want 202", code)
		}
		s.waitFor(fmt.Sprintf("failed sync run %d", run), func() bool {
			v, ok := metricValue(s.metricsBody(), "skipper_git_sync_failures_total")
			return ok && v == float64(run)
		})
	}
	s.waitFor("sync outage notification", func() bool { return len(rec.syncAlerts()) == 1 })

	if err := os.Rename(away, s.origin); err != nil {
		t.Fatalf("restore origin: %v", err)
	}
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202", code)
	}
	s.waitFor("sync recovery notification", func() bool { return len(rec.syncAlerts()) >= 2 })

	// One goroutine delivers in order, so a repeated outage message would already be here.
	alerts := rec.syncAlerts()
	if len(alerts) != 2 {
		t.Fatalf("sync notifications = %d, want 2: %v", len(alerts), alerts)
	}
	if a := alerts[0]; a["failed"] != true || a["failures"] != float64(3) || a["error"] == "" {
		t.Errorf("unexpected outage payload: %v", a)
	}
	if a := alerts[1]; a["failed"] != false || a["failures"] != float64(3) || a["error"] != "" {
		t.Errorf("unexpected recovery payload: %v", a)
	}
}
