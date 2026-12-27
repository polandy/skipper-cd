//go:build e2e

package e2e

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// TestE2E_WebhookTriggersDeploy is the smoke test: a signed webhook drives a new `up` after the startup deploy.
func TestE2E_WebhookTriggersDeploy(t *testing.T) {
	s := startSkipper(t, "web")

	if got := s.dockerUps("web"); got != 1 {
		t.Fatalf("expected 1 startup deploy of web, got %d", got)
	}

	s.setStackImage("web", "1.26")
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202", code)
	}

	s.waitFor("webhook-triggered deploy of web", func() bool {
		return s.dockerUps("web") >= 2
	})

	if !s.stateHasStack("web") {
		t.Fatalf("state.yaml does not record stack web")
	}
}

// TestE2E_UnchangedStackSkipped (P2): a webhook with no new commit skips the stack and emits `skipped`.
func TestE2E_UnchangedStackSkipped(t *testing.T) {
	s := startSkipper(t, "web")

	es := s.openEvents()
	es.awaitStreamReady("web") // startup success replayed → live subscription active

	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202", code)
	}
	es.waitEvent("web", "skipped")

	if got := s.dockerUps("web"); got != 1 {
		t.Fatalf("unchanged stack must not redeploy; ups = %d, want 1", got)
	}
}

// TestE2E_StartupSyncDeploys (P3): a change present at boot deploys with no webhook.
func TestE2E_StartupSyncDeploys(t *testing.T) {
	s := startSkipper(t, "web")

	if got := s.dockerUps("web"); got != 1 {
		t.Fatalf("startup sync should deploy once without a webhook; ups = %d", got)
	}
	if !s.stateHasStack("web") {
		t.Fatalf("state.yaml does not record stack web after startup")
	}
}

// TestE2E_InvalidSignatureRejected (P4): a wrongly signed webhook gets 401 and no deploy,
// even with a real change waiting in the repo; the next valid push deploys it exactly once.
func TestE2E_InvalidSignatureRejected(t *testing.T) {
	s := startSkipper(t, "web")
	es := s.openEvents()
	es.awaitStreamReady("web")

	s.setStackImage("web", "1.26")
	const received = "skipper_webhooks_received_total"
	before, ok := metricValue(s.metricsBody(), received)
	if !ok {
		t.Fatalf("%s is not exposed", received)
	}
	if code := s.sendWebhookRaw("refs/heads/main", "deadbeef"); code != http.StatusUnauthorized {
		t.Fatalf("webhook status = %d, want 401", code)
	}
	if after, ok := metricValue(s.metricsBody(), received); !ok || after != before {
		t.Fatalf("%s rose from %v to %v: the forged webhook was processed", received, before, after)
	}
	if v, ok := metricValue(s.metricsBody(), `skipper_webhooks_rejected_total{reason="signature"}`); !ok || v != 1 {
		t.Fatalf("skipper_webhooks_rejected_total{signature} = %v (ok=%v), want 1", v, ok)
	}

	// The valid push is the first run that sees the change: a second success, one more up.
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202", code)
	}
	es.waitEventCount("web", "success", 2)
	if got := s.dockerUps("web"); got != 2 {
		t.Fatalf("ups = %d, want 2 (startup + the valid push only)", got)
	}
}

// TestE2E_WrongBranchIgnored (P5): a push for another branch gets 200 and no deploy,
// even with a real change waiting in the repo; the next push for the branch deploys it exactly once.
func TestE2E_WrongBranchIgnored(t *testing.T) {
	s := startSkipper(t, "web")
	es := s.openEvents()
	es.awaitStreamReady("web")

	s.setStackImage("web", "1.26")
	if code := s.sendWebhook("refs/heads/other"); code != http.StatusOK {
		t.Fatalf("webhook status = %d, want 200", code)
	}
	if v, ok := metricValue(s.metricsBody(), "skipper_webhooks_received_total"); !ok || v != 1 {
		t.Fatalf("skipper_webhooks_received_total = %v (ok=%v), want 1: the handler must have reached its branch decision", v, ok)
	}

	// Had the ignored push deployed, this run would find nothing changed and emit skipped, never a second success.
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202", code)
	}
	es.waitEventCount("web", "success", 2)
	if got := s.dockerUps("web"); got != 2 {
		t.Fatalf("ups = %d, want 2 (startup + the main push only)", got)
	}
}

// TestE2E_HealthzReflectsSync (P6): /healthz is 200 until a sync fails, then 503.
func TestE2E_HealthzReflectsSync(t *testing.T) {
	s := startSkipper(t, "web")

	if code := s.healthStatus(); code != http.StatusOK {
		t.Fatalf("healthz = %d, want 200 on healthy start", code)
	}

	s.breakOrigin()
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202", code)
	}
	s.waitFor("healthz 503 after failing sync", func() bool {
		return s.healthStatus() == http.StatusServiceUnavailable
	})
}

// TestE2E_MetricsExposeCounters (P7): /metrics exposes the webhook and per-stack deploy counters.
func TestE2E_MetricsExposeCounters(t *testing.T) {
	s := startSkipper(t, "web")

	s.setStackImage("web", "1.26")
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202", code)
	}
	s.waitFor("webhook-triggered deploy", func() bool { return s.dockerUps("web") >= 2 })

	body := s.metricsBody()
	if v, ok := metricValue(body, "skipper_webhooks_received_total"); !ok || v < 1 {
		t.Errorf("skipper_webhooks_received_total = %v (ok=%v), want >= 1", v, ok)
	}
	if v, ok := metricValue(body, `skipper_deploys_triggered_total{stack="web"}`); !ok || v < 1 {
		t.Errorf("skipper_deploys_triggered_total{web} = %v (ok=%v), want >= 1", v, ok)
	}
}

// TestE2E_RollbackOnFailedUp (P8): a failed `up` rolls back and emits `rolled_back`.
// The stub fails up #2; startup (#1) and rollback (#3) succeed.
func TestE2E_RollbackOnFailedUp(t *testing.T) {
	s := startSkipperEnv(t, map[string]string{"STUB_DOCKER_FAIL_NTH_UP": "2"}, "web")

	es := s.openEvents()
	es.awaitStreamReady("web")

	s.setStackImage("web", "1.26")
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202", code)
	}
	es.waitEvent("web", "rolled_back")

	if got := s.dockerUps("web"); got < 3 {
		t.Fatalf("expected initial + rollback up (>= 3 total), got %d", got)
	}
}

// TestE2E_RollbackDisabledLeavesFailureHeld (P19): `rollback: false` reports `failed`, never
// `rolled_back`, runs no further `up` or `down`, and holds the change (ADR-0050).
func TestE2E_RollbackDisabledLeavesFailureHeld(t *testing.T) {
	s := newSkipper(t, map[string]string{"STUB_DOCKER_FAIL_NTH_UP": "2"}, "", []string{"web"})
	s.stackCfg = map[string]string{"web": "    rollback: false\n"}
	s.bootstrap(t)

	es := s.openEvents()
	es.awaitStreamReady("web")

	s.setStackImage("web", "1.26")
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202", code)
	}
	es.waitEvent("web", "failed")
	s.waitFor("the change to be held", func() bool {
		v, ok := metricValue(s.metricsBody(), `skipper_stack_held{stack="web"}`)
		return ok && v == 1
	})

	if got := s.dockerUps("web"); got != 2 {
		t.Errorf("ups = %d, want startup + failed deploy = 2 (no rollback up)", got)
	}
	if got := s.dockerCalls("web", "down"); got != 0 {
		t.Errorf("down calls = %d, want 0: the failed containers stay running", got)
	}
	if es.has("web", "rolled_back") {
		t.Error("rollback: false must not report rolled_back")
	}
}

// TestE2E_RollbackPatchOnlyGatesByUpdateLevel (P35): `rollback: patch_only` restores a failed patch
// bump but holds a failed minor one, naming the step in the error (ADR-0074).
func TestE2E_RollbackPatchOnlyGatesByUpdateLevel(t *testing.T) {
	tests := []struct {
		name, from, to string
		wantStatus     string
		wantUps        int
		wantReason     string
	}{
		{name: "patch bump rolls back", from: "1.25.1", to: "1.25.2", wantStatus: "rolled_back", wantUps: 3},
		{name: "minor bump stays held", from: "1.25", to: "1.26", wantStatus: "failed", wantUps: 2,
			wantReason: "rollback skipped: app 1.25 -> 1.26 is a minor update"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newSkipper(t, map[string]string{"STUB_DOCKER_FAIL_NTH_UP": "2"}, "", []string{"web"})
			s.stackCfg = map[string]string{"web": "    rollback: patch_only\n"}
			s.seedFiles = map[string]string{"web/docker-compose.yml": "services:\n  app:\n    image: nginx:" + tt.from + "\n"}
			s.bootstrap(t)

			es := s.openEvents()
			es.awaitStreamReady("web")

			s.setStackImage("web", tt.to)
			if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
				t.Fatalf("webhook status = %d, want 202", code)
			}
			es.waitEvent("web", tt.wantStatus)

			if got := s.dockerUps("web"); got != tt.wantUps {
				t.Errorf("ups = %d, want %d", got, tt.wantUps)
			}
			if tt.wantReason == "" {
				return
			}
			s.waitFor("the change to be held", func() bool {
				v, ok := metricValue(s.metricsBody(), `skipper_stack_held{stack="web"}`)
				return ok && v == 1
			})
			if errs := es.errors("web", "failed"); len(errs) != 1 || !strings.Contains(errs[0], tt.wantReason) {
				t.Errorf("failed event errors = %q, want one naming %q", errs, tt.wantReason)
			}
		})
	}
}

// TestE2E_HealthProbeFailureRollsBackUnhealthy (P16): a failing deploy_health_check URL rolls back,
// the rollback gate and the one roll-forward fail too -> `rolled_back_unhealthy` (ADR-0072).
func TestE2E_HealthProbeFailureRollsBackUnhealthy(t *testing.T) {
	var healthy atomic.Bool
	healthy.Store(true)
	probe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !healthy.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	t.Cleanup(probe.Close)

	s := newSkipper(t, nil, "", []string{"web"})
	s.stackCfg = map[string]string{
		"web": fmt.Sprintf("    deploy_health_check:\n      timeout_seconds: 1\n      url: %q\n", probe.URL),
	}
	s.bootstrap(t)

	es := s.openEvents()
	es.awaitStreamReady("web")

	healthy.Store(false)
	s.setStackImage("web", "1.26")
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202", code)
	}
	es.waitEvent("web", "rolled_back_unhealthy")

	if got := s.dockerUps("web"); got != 4 {
		t.Fatalf("ups = %d, want startup + deploy + rollback + roll-forward = 4", got)
	}
	if es.has("web", "rolled_back") {
		t.Fatal("a rollback that is still unhealthy must not also report rolled_back")
	}
}

// TestE2E_InferredHealthGateWaitsForReadiness (P17): a compose `healthcheck:` gates the deploy via
// the containers' state after `up` (ADR-0046, ADR-0072); a sibling without one is not gated.
func TestE2E_InferredHealthGateWaitsForReadiness(t *testing.T) {
	s := startSkipper(t, "web", "api")

	es := s.openEvents()
	es.awaitStreamReady("web")

	healthy := "services:\n  app:\n    image: nginx:1.26\n    healthcheck:\n      test: [\"CMD\", \"true\"]\n"
	writeFile(t, filepath.Join(s.origin, "web", "docker-compose.yml"), healthy)
	git(t, s.origin, "commit", "-am", "web gains a healthcheck")
	s.setStackImage("api", "1.26")
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202", code)
	}
	es.waitEventCount("web", "success", 2)
	es.waitEventCount("api", "success", 2)

	if got := s.readinessReads("web"); got != 1 {
		t.Errorf("web readiness reads = %d, want 1 (the deploy, not the startup)", got)
	}
	if got := s.readinessReads("api"); got != 0 {
		t.Errorf("api has no healthcheck; readiness reads = %d, want 0", got)
	}
	if got := s.dockerCalls("web", "--wait"); got != 0 {
		t.Errorf("compose --wait calls = %d, want 0: skipper owns the wait", got)
	}
}

// TestE2E_DisabledHealthGateSkipsWait (P18): `deploy_health_check: false` keeps the deploy ungated
// despite a `healthcheck:` (ADR-0049); P17 is the counter-check.
func TestE2E_DisabledHealthGateSkipsWait(t *testing.T) {
	s := newSkipper(t, nil, "", []string{"web"})
	s.stackCfg = map[string]string{"web": "    deploy_health_check: false\n"}
	s.bootstrap(t)

	es := s.openEvents()
	es.awaitStreamReady("web")

	healthy := "services:\n  app:\n    image: nginx:1.26\n    healthcheck:\n      test: [\"CMD\", \"true\"]\n"
	writeFile(t, filepath.Join(s.origin, "web", "docker-compose.yml"), healthy)
	git(t, s.origin, "commit", "-am", "web gains a healthcheck")
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202", code)
	}
	s.waitFor("web redeployed", func() bool { return s.dockerUps("web") >= 2 })

	if got := s.dockerUps("web"); got != 2 {
		t.Fatalf("ups = %d, want startup + deploy = 2", got)
	}
	if got := s.readinessReads("web"); got != 0 {
		t.Errorf("readiness reads = %d, want 0 with deploy_health_check: false", got)
	}
}

// TestE2E_StillStartingHoldsWithoutRollback (P26): a gated container still starting at timeout is
// `failed` and held, never rolled back; a retry deploys once healthy (ADR-0072).
// STUB_DOCKER_READINESS_FILE is written after the startup run so that run reads ready.
func TestE2E_StillStartingHoldsWithoutRollback(t *testing.T) {
	readiness := filepath.Join(t.TempDir(), "readiness.json")
	s := newSkipper(t, map[string]string{"STUB_DOCKER_READINESS_FILE": readiness}, "", []string{"web"})
	s.stackCfg = map[string]string{"web": "    deploy_health_check:\n      timeout_seconds: 1\n"}
	s.bootstrap(t)

	es := s.openEvents()
	es.awaitStreamReady("web")

	container := func(health string) {
		writeFile(t, readiness,
			`{"ID":"c1","Name":"web-app-1","Service":"app","State":"running","Health":"`+health+`"}`+"\n")
	}
	container("starting")
	s.setStackImage("web", "1.26")
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202", code)
	}
	es.waitEvent("web", "failed")

	if got := s.dockerUps("web"); got != 2 {
		t.Fatalf("ups = %d, want startup + deploy = 2 (no rollback, no roll-forward)", got)
	}
	if es.has("web", "rolled_back") || es.has("web", "rolled_back_unhealthy") {
		t.Fatal("an undecided wait must never roll back")
	}
	msg := strings.Join(es.errors("web", "failed"), "\n")
	for _, want := range []string{"still starting", "not rolled back", "POST /api/stacks/web/retry"} {
		if !strings.Contains(msg, want) {
			t.Errorf("failed event error %q lacks %q", msg, want)
		}
	}
	s.waitFor("the change to be held", func() bool {
		v, ok := metricValue(s.metricsBody(), `skipper_stack_held{stack="web"}`)
		return ok && v == 1
	})

	container("healthy")
	successes := es.count("web", "success") // the startup deploy's
	if code := s.postRetry("web"); code != http.StatusAccepted {
		t.Fatalf("retry status = %d, want 202", code)
	}
	es.waitEventCount("web", "success", successes+1)
}

// TestE2E_CrashLoopWithHealthcheckIsNoSuccess (P42): compose lists a restarting container as running without
// a health value for a moment; with a healthcheck of its own that is `failed` and held, not `success` (ADR-0072).
func TestE2E_CrashLoopWithHealthcheckIsNoSuccess(t *testing.T) {
	readiness := filepath.Join(t.TempDir(), "readiness.json")
	s := newSkipper(t, map[string]string{
		"STUB_DOCKER_READINESS_FILE": readiness,
		"STUB_DOCKER_HEALTHCHECK":    `{"Test":["CMD","true"]}`,
	}, "", []string{"web"})
	s.stackCfg = map[string]string{"web": "    deploy_health_check:\n      timeout_seconds: 1\n"}
	s.bootstrap(t)

	es := s.openEvents()
	es.awaitStreamReady("web")
	successes := es.count("web", "success") // the startup deploy's

	writeFile(t, readiness, `{"ID":"c1","Name":"web-app-1","Service":"app","State":"running","Health":""}`+"\n")
	s.setStackImage("web", "1.26")
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202", code)
	}
	es.waitEvent("web", "failed")

	if msg := strings.Join(es.errors("web", "failed"), "\n"); !strings.Contains(msg, "still starting") || !strings.Contains(msg, "web-app-1") {
		t.Errorf("failed event error %q, want it still starting and naming web-app-1", msg)
	}
	if got := es.count("web", "success"); got != successes {
		t.Errorf("success events = %d, want %d: the service never became healthy", got, successes)
	}
	s.waitFor("the change to be held", func() bool {
		v, ok := metricValue(s.metricsBody(), `skipper_stack_held{stack="web"}`)
		return ok && v == 1
	})
}

// TestE2E_ChangedNetworkRecreatesContainers (P41): a new subnet of the stack's own network deploys with
// `--force-recreate`; the image bump after it does not (ADR-0078).
func TestE2E_ChangedNetworkRecreatesContainers(t *testing.T) {
	compose := func(tag, subnet string) string {
		return "services:\n  app:\n    image: nginx:" + tag + "\nnetworks:\n  default:\n    ipam:\n      config:\n        - subnet: " + subnet + "\n"
	}
	s := newSkipper(t, nil, "", []string{"web"})
	s.seedFiles = map[string]string{"web/docker-compose.yml": compose("1.25", "10.1.0.0/24")}
	s.bootstrap(t)

	es := s.openEvents()
	es.awaitStreamReady("web")

	push := func(content, message string) {
		t.Helper()
		successes := es.count("web", "success")
		writeFile(t, filepath.Join(s.origin, "web", "docker-compose.yml"), content)
		git(t, s.origin, "commit", "-am", message)
		if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
			t.Fatalf("webhook status = %d, want 202", code)
		}
		es.waitEventCount("web", "success", successes+1)
	}

	push(compose("1.25", "10.2.0.0/24"), "move the network")
	if ups, forced := s.dockerUps("web"), s.dockerCalls("web", "--force-recreate"); ups != 2 || forced != 1 {
		t.Fatalf("ups = %d (%d with --force-recreate), want startup + recreate = 2 (1)", ups, forced)
	}

	push(compose("1.26", "10.2.0.0/24"), "bump the image")
	if ups, forced := s.dockerUps("web"), s.dockerCalls("web", "--force-recreate"); ups != 3 || forced != 1 {
		t.Errorf("ups = %d (%d with --force-recreate), want 3 (1): the network did not change", ups, forced)
	}
}

// TestE2E_BootstrapRunSkipsPull (P20): the first run on empty state skips `pull` and `build --pull`;
// the next real change pulls again (ADR-0051).
func TestE2E_BootstrapRunSkipsPull(t *testing.T) {
	s := newSkipper(t, nil, "", []string{"web", "app"})
	s.seedFiles = map[string]string{
		"app/docker-compose.yml": "services:\n  app:\n    build: .\n    image: app:local\n",
		"app/Dockerfile":         "FROM nginx:1.27\n",
	}
	s.bootstrap(t)

	if got := s.dockerCalls("web", "pull") + s.dockerCalls("app", "pull"); got != 0 {
		t.Errorf("bootstrap run pulled %d times, want 0", got)
	}
	if got := s.dockerBuilds("app"); got != 1 {
		t.Fatalf("bootstrap builds of app = %d, want 1", got)
	}
	if got := s.dockerCalls("app", "--pull"); got != 0 {
		t.Errorf("bootstrap build carried --pull %d times, want 0", got)
	}

	es := s.openEvents()
	es.awaitStreamReady("web")
	s.setStackImage("web", "1.26")
	writeFile(t, filepath.Join(s.origin, "app", "Dockerfile"), "FROM nginx:1.28\n")
	git(t, s.origin, "commit", "-am", "app base image bump")
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202", code)
	}
	s.waitFor("both stacks redeployed", func() bool {
		return s.dockerUps("web") >= 2 && s.dockerUps("app") >= 2
	})

	if got := s.dockerCalls("web", "pull"); got != 1 {
		t.Errorf("web pulls after a real change = %d, want 1", got)
	}
	if got := s.dockerCalls("app", "--pull"); got != 1 {
		t.Errorf("app build --pull after a real change = %d, want 1", got)
	}
}

// TestE2E_RefusedStateFileDeploysNothing (P38): a state.yaml written by a newer skipper is
// refused as a `_config` failure; nothing deploys and the file stays byte-identical.
func TestE2E_RefusedStateFileDeploysNothing(t *testing.T) {
	s := startSkipper(t, "web")
	statePath := filepath.Join(s.stateDir, "state.yaml")
	recorded, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatalf("read state: %v", err)
	}
	newer := []byte(strings.Replace(string(recorded), "version: 5", "version: 99", 1))
	if string(newer) == string(recorded) {
		t.Fatalf("state.yaml carries no `version: 5` line:\n%s", recorded)
	}
	if err := os.WriteFile(statePath, newer, 0o644); err != nil {
		t.Fatalf("write state: %v", err)
	}
	ups := s.dockerUps("web")

	s.restart(nil)
	es := s.openEvents()
	es.waitEvent("_config", "failed")

	if errs := es.errors("_config", "failed"); !strings.Contains(errs[0], "version 99") {
		t.Errorf("_config error = %q, want it to name version 99", errs[0])
	}
	if got := s.dockerUps("web"); got != ups {
		t.Errorf("refused state still deployed: ups = %d, want %d", got, ups)
	}
	after, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatalf("re-read state: %v", err)
	}
	if string(after) != string(newer) {
		t.Errorf("refused state.yaml was rewritten:\n%s", after)
	}
}

// TestE2E_MovedRepoDirDoesNotRedeploy (P39): moving repo_dir (state_dir set explicitly) keeps
// the repo-relative hashes valid, so the restart deploys nothing.
func TestE2E_MovedRepoDirDoesNotRedeploy(t *testing.T) {
	s := startSkipper(t, "web")
	ups := s.dockerUps("web")
	moved := filepath.Join(s.base, "elsewhere", "repo")

	s.restart(func(cfg string) string {
		cfg = strings.Replace(cfg, fmt.Sprintf("repo_dir: %q", s.repoDir), fmt.Sprintf("repo_dir: %q", moved), 1)
		return cfg + fmt.Sprintf("state_dir: %q\n", s.stateDir)
	})
	s.waitFor("the startup run to skip web", func() bool {
		return strings.Contains(s.stderr.String(), "run complete  1 skipped")
	})

	if _, err := os.Stat(filepath.Join(moved, "web", "docker-compose.yml")); err != nil {
		t.Fatalf("skipper did not clone into the moved repo_dir: %v", err)
	}
	if got := s.dockerUps("web"); got != ups {
		t.Errorf("moved repo_dir redeployed web: ups = %d, want %d", got, ups)
	}
}

// readinessReads counts `compose ps --all` reads (the gate's readiness wait, not the
// `ps --format json --all` running-image read).
func (s *skipper) readinessReads(stack string) int {
	n := 0
	for _, line := range s.dockerLogLines() {
		cwd, args, ok := strings.Cut(line, "\t")
		if ok && filepath.Base(cwd) == stack && strings.Contains(" "+args+" ", " ps --all ") {
			n++
		}
	}
	return n
}

// TestE2E_HeldChangeWaitsForRetry (P13): a change that failed after starting is held (ADR-0062).
// Stub ups: startup #1, failing deploy #2, rollback #3, retry #4. The same commit again reports
// `held` without touching containers; a retry deploys it and releases the hold.
func TestE2E_HeldChangeWaitsForRetry(t *testing.T) {
	s := startSkipperEnv(t, map[string]string{"STUB_DOCKER_FAIL_NTH_UP": "2"}, "web")

	es := s.openEvents()
	es.awaitStreamReady("web")

	s.setStackImage("web", "1.26")
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202", code)
	}
	es.waitEvent("web", "rolled_back")
	upsAfterRollback := s.dockerUps("web")

	// Runs serialize, so by the time this run reports the hold, the rollback's run has published it.
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("second webhook status = %d, want 202", code)
	}
	es.waitEvent("web", "held")
	if got := s.dockerUps("web"); got != upsAfterRollback {
		t.Fatalf("a held change must not deploy; web ups = %d, want %d", got, upsAfterRollback)
	}
	if v, ok := metricValue(s.metricsBody(), `skipper_stack_held{stack="web"}`); !ok || v != 1 {
		t.Errorf("skipper_stack_held{web} = %v (ok=%v), want 1", v, ok)
	}

	// While paused a retry is refused, and resuming leaves the change held.
	if code := s.postAutosync("web", false); code != http.StatusOK {
		t.Fatalf("pause status = %d, want 200", code)
	}
	if code := s.postRetry("web"); code != http.StatusConflict {
		t.Errorf("retry of a paused stack = %d, want 409", code)
	}
	helds := es.count("web", "held")
	if code := s.postAutosync("web", true); code != http.StatusOK {
		t.Fatalf("resume status = %d, want 200", code)
	}
	es.waitEventCount("web", "held", helds+1)
	if got := s.dockerUps("web"); got != upsAfterRollback {
		t.Fatalf("resuming must not deploy a held change; web ups = %d, want %d", got, upsAfterRollback)
	}

	successes := es.count("web", "success") // the startup deploy's
	if code := s.postRetry("web"); code != http.StatusAccepted {
		t.Fatalf("retry status = %d, want 202", code)
	}
	es.waitEventCount("web", "success", successes+1)
	if got := s.dockerUps("web"); got <= upsAfterRollback {
		t.Fatalf("the retry must deploy; web ups = %d, want > %d", got, upsAfterRollback)
	}
	s.waitFor("the hold to be released", func() bool {
		_, held := metricValue(s.metricsBody(), `skipper_stack_held{stack="web"}`)
		return !held
	})
	if code := s.postRetry("web"); code != http.StatusConflict {
		t.Errorf("retry of a released stack = %d, want 409", code)
	}
}

// TestE2E_RevertReleasesHeldChange (P21): reverting a held change converges the containers with one
// plain `up` and releases the hold (ADR-0068). Stub ups: startup #1, failing deploy #2, rollback #3, converge #4.
func TestE2E_RevertReleasesHeldChange(t *testing.T) {
	s := startSkipperEnv(t, map[string]string{"STUB_DOCKER_FAIL_NTH_UP": "2"}, "web")

	es := s.openEvents()
	es.awaitStreamReady("web")

	s.setStackImage("web", "1.26")
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202", code)
	}
	es.waitEvent("web", "rolled_back")
	s.waitFor("the hold to be raised", func() bool {
		v, ok := metricValue(s.metricsBody(), `skipper_stack_held{stack="web"}`)
		return ok && v == 1
	})
	upsAfterRollback := s.dockerUps("web")

	s.revertLastCommit()
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("revert webhook status = %d, want 202", code)
	}
	s.waitFor("the hold to be released", func() bool {
		_, held := metricValue(s.metricsBody(), `skipper_stack_held{stack="web"}`)
		return !held
	})
	if got := s.dockerUps("web"); got != upsAfterRollback+1 {
		t.Errorf("a revert converges with exactly one up; web ups = %d, want %d", got, upsAfterRollback+1)
	}
}

// TestE2E_RevertKeepsHoldWhenConvergeFails (P22): a failing converge up (#4) reports `failed` and
// keeps the hold for the next tick (ADR-0068).
func TestE2E_RevertKeepsHoldWhenConvergeFails(t *testing.T) {
	s := startSkipperEnv(t, map[string]string{"STUB_DOCKER_FAIL_NTH_UP": "2,4"}, "web")

	es := s.openEvents()
	es.awaitStreamReady("web")

	s.setStackImage("web", "1.26")
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202", code)
	}
	es.waitEvent("web", "rolled_back")
	s.waitFor("the hold to be raised", func() bool {
		v, ok := metricValue(s.metricsBody(), `skipper_stack_held{stack="web"}`)
		return ok && v == 1
	})
	upsAfterRollback := s.dockerUps("web")

	s.revertLastCommit()
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("revert webhook status = %d, want 202", code)
	}
	es.waitEvent("web", "failed")
	if got := s.dockerUps("web"); got != upsAfterRollback+1 {
		t.Errorf("web ups = %d, want %d (the failed converge)", got, upsAfterRollback+1)
	}
	if v, ok := metricValue(s.metricsBody(), `skipper_stack_held{stack="web"}`); !ok || v != 1 {
		t.Errorf("skipper_stack_held{web} = %v (ok=%v), want 1: a failed converge keeps the hold", v, ok)
	}
}

// TestE2E_FailedPostDeployHookHoldsChange (P23): a failing `post_deploy` hook rolls back and holds
// though every `up` succeeds (ADR-0062). The hook passes until the flag file exists; hooks skip rollbacks.
// Stub ups: startup #1, deploy #2, rollback #3.
func TestE2E_FailedPostDeployHookHoldsChange(t *testing.T) {
	s := newSkipper(t, nil, "", []string{"web"})
	flag := filepath.Join(s.base, "hook-fails")
	s.stackCfg = map[string]string{
		"web": fmt.Sprintf("    hooks:\n      post_deploy:\n        - %q\n", "test ! -e "+flag),
	}
	s.bootstrap(t)

	es := s.openEvents()
	es.awaitStreamReady("web")

	writeFile(t, flag, "")
	s.setStackImage("web", "1.26")
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202", code)
	}
	es.waitEvent("web", "rolled_back")
	s.waitFor("the change to be held", func() bool {
		v, ok := metricValue(s.metricsBody(), `skipper_stack_held{stack="web"}`)
		return ok && v == 1
	})
	if got := s.dockerUps("web"); got != 3 {
		t.Fatalf("ups = %d, want startup + deploy + rollback = 3", got)
	}

	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("second webhook status = %d, want 202", code)
	}
	es.waitEvent("web", "held")
	if got := s.dockerUps("web"); got != 3 {
		t.Errorf("ups after the held run = %d, want 3: a held change touches no container", got)
	}
}

// TestE2E_FailedBuildNamesItsCause (P14): a failed build's event carries BuildKit's stderr cause (ADR-0063).
// The stub's elapsed stamp differs per call; both failures must read the same to collapse (ADR-0056).
func TestE2E_FailedBuildNamesItsCause(t *testing.T) {
	s := startSkipperEnv(t, map[string]string{"STUB_DOCKER_FAIL_BUILDS": "2"}, "web")

	es := s.openEvents()
	es.awaitStreamReady("web")

	s.setStackBuild("web", "FROM nginx:1.27\nRUN apt-get install -y ghostscript=0.0-missing\n")
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202", code)
	}
	es.waitEventCount("web", "failed", 1)
	if code := s.postRetry("web"); code != http.StatusAccepted {
		t.Fatalf("retry status = %d, want 202", code)
	}
	es.waitEventCount("web", "failed", 2)

	const want = "docker compose build: exit status 1: " +
		"E: Unable to correct problems, you have held broken packages. — " +
		`process "/bin/sh -c apt-get install -y ghostscript=0.0-missing" did not complete successfully: exit code: 100`
	for i, got := range es.errors("web", "failed") {
		if got != want {
			t.Errorf("failed event %d error =\n  %q\nwant\n  %q", i+1, got, want)
		}
	}
}

// TestE2E_FailedBuildBacksOffThenHolds (P15): a pre-start failure is retried after a backoff and held
// after the third (ADR-0064). Each retry stands in for the backoff expiring, so nothing waits on the clock.
func TestE2E_FailedBuildBacksOffThenHolds(t *testing.T) {
	s := startSkipperEnv(t, map[string]string{"STUB_DOCKER_FAIL_BUILDS": "3"}, "web")

	es := s.openEvents()
	es.awaitStreamReady("web")

	s.setStackBuild("web", "FROM nginx:1.27\nRUN apt-get install -y ghostscript=0.0-missing\n")
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202", code)
	}
	es.waitEventCount("web", "failed", 1)

	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("second webhook status = %d, want 202", code)
	}
	es.waitEventCount("web", "held", 1)
	if got := s.dockerBuilds("web"); got != 1 {
		t.Fatalf("a backing-off change must not build again; web builds = %d, want 1", got)
	}
	if _, raised := metricValue(s.metricsBody(), `skipper_stack_held{stack="web"}`); raised {
		t.Error("skipper_stack_held must not be raised during a backoff")
	}

	for attempt := 2; attempt <= 3; attempt++ {
		if code := s.postRetry("web"); code != http.StatusAccepted {
			t.Fatalf("retry %d status = %d, want 202", attempt, code)
		}
		es.waitEventCount("web", "failed", attempt)
	}
	s.waitFor("the change to be held", func() bool {
		v, ok := metricValue(s.metricsBody(), `skipper_stack_held{stack="web"}`)
		return ok && v == 1
	})
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202", code)
	}
	es.waitEventCount("web", "held", 2)
	if got := s.dockerBuilds("web"); got != 3 {
		t.Fatalf("a held change must not build again; web builds = %d, want 3", got)
	}

	s.setStackBuild("web", "FROM nginx:1.27\n")
	successes := es.count("web", "success")
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202", code)
	}
	es.waitEventCount("web", "success", successes+1)
	s.waitFor("the hold to be released", func() bool {
		_, held := metricValue(s.metricsBody(), `skipper_stack_held{stack="web"}`)
		return !held
	})
}

// TestE2E_DependencyOrdering (P12): `app` depends_on `db`; db deploys first and when its `up` fails,
// app is blocked and queued (ADR-0032). Stub ups: startup db #1, app #2; webhook db #3 fails, rollback #4.
func TestE2E_DependencyOrdering(t *testing.T) {
	s := startSkipperOrdered(t, map[string][]string{"app": {"db"}}, map[string]string{"STUB_DOCKER_FAIL_NTH_UP": "3"}, "db", "app")

	es := s.openEvents()
	es.awaitStreamReady("db")

	appUpsBefore := s.dockerUps("app")

	s.setStackImage("db", "1.26")
	s.setStackImage("app", "1.26")
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202", code)
	}

	es.waitEvent("app", "blocked")

	if got := s.dockerUps("app"); got != appUpsBefore {
		t.Fatalf("blocked stack must not deploy; app ups = %d, want %d", got, appUpsBefore)
	}
	if q := s.queueBody(); !strings.Contains(q, "app") {
		t.Fatalf("pending queue does not list the blocked stack app: %s", q)
	}
	if v, ok := metricValue(s.metricsBody(), `skipper_deploys_blocked_total{stack="app"}`); !ok || v < 1 {
		t.Errorf("skipper_deploys_blocked_total{app} = %v (ok=%v), want >= 1", v, ok)
	}
}

// TestE2E_PausedStackQueued (P9): the events of a push share `run` and `head`; paused, a change emits `queued`, runs no `up`, lists in /api/queue and keeps one history place.
func TestE2E_PausedStackQueued(t *testing.T) {
	s := startSkipper(t, "web", "api")
	es := s.openEvents()
	es.awaitStreamReady("web")
	es.awaitStreamReady("api")

	head := s.pushImages("1.26", "web", "api")
	es.waitEventCount("web", "success", 2)
	es.waitEventCount("api", "success", 2)
	assertSameRun(t, es.last("web", "success"), es.last("api", "success"), head)

	if code := s.postAutosync("", false); code != http.StatusOK {
		t.Fatalf("pause autosync status = %d, want 200", code)
	}
	head = s.pushImages("1.27", "web", "api")
	es.waitEvent("web", "queued")
	es.waitEvent("api", "queued")
	first := map[string]deployEvt{"web": es.last("web", "queued"), "api": es.last("api", "queued")}
	assertSameRun(t, first["web"], first["api"], head)

	if got := s.dockerUps("web"); got != 2 {
		t.Fatalf("paused stack must not deploy; ups = %d, want 2", got)
	}
	if q := s.queueBody(); !strings.Contains(q, "web") {
		t.Fatalf("queue does not list web: %s", q)
	}
	assertPausedPending(t, s, "web", "nginx:1.26", "nginx:1.27")

	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202", code)
	}
	es.waitEventCount("web", "queued", 2)
	es.waitEventCount("api", "queued", 2)

	for stack, before := range first {
		var queued []deployEvt
		s.getJSON("/api/v1/deploys?status=queued&stack="+stack, &queued)
		if len(queued) != 1 {
			t.Fatalf("queued events of %s = %+v, want one", stack, queued)
		}
		if got := queued[0]; got.SupersedesID != before.ID || got.Run != before.Run || got.Head != before.Head {
			t.Errorf("repeated queued of %s = %+v, want it to supersede %d and keep run %d, head %s", stack, got, before.ID, before.Run, before.Head)
		}
	}
}

// pushImages commits the nginx tag to every stack at once, sends the webhook and returns the pushed commit.
func (s *skipper) pushImages(tag string, stacks ...string) string {
	s.t.Helper()
	for _, stack := range stacks {
		writeFile(s.t, filepath.Join(s.origin, stack, "docker-compose.yml"), fmt.Sprintf("services:\n  app:\n    image: nginx:%s\n", tag))
	}
	git(s.t, s.origin, "commit", "-am", "bump to "+tag)
	out, err := exec.CommandContext(context.Background(), "git", "-C", s.origin, "rev-parse", "HEAD").Output()
	if err != nil {
		s.t.Fatalf("rev-parse HEAD: %v", err)
	}
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		s.t.Fatalf("webhook status = %d, want 202", code)
	}
	return strings.TrimSpace(string(out))
}

func assertSameRun(t *testing.T, a, b deployEvt, head string) {
	t.Helper()
	if a.Run == 0 || a.Run != b.Run || a.Head != head || b.Head != head {
		t.Errorf("events of one push: %+v and %+v, want one run and head %s", a, b, head)
	}
}

func (s *skipper) getJSON(path string, into any) {
	s.t.Helper()
	resp, err := http.Get(s.baseURL + path)
	if err != nil {
		s.t.Fatalf("get %s: %v", path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		s.t.Fatalf("GET %s status = %d, want 200", path, resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(into); err != nil {
		s.t.Fatalf("decode %s: %v", path, err)
	}
}

// assertPausedPending checks that the endpoint and the snapshot name the image bump a paused stack waits for.
func assertPausedPending(t *testing.T, s *skipper, stack, oldImage, newImage string) {
	t.Helper()
	type pendingRef struct {
		Kind         string              `json:"kind"`
		Commit       string              `json:"commit"`
		ImageChanges []map[string]string `json:"image_changes"`
		Diffs        map[string]string   `json:"diffs"`
	}
	var record pendingRef
	s.getJSON("/api/v1/stacks/"+stack+"/pending", &record)
	wantImages := []map[string]string{{"service": "app", "old": oldImage, "new": newImage}}
	if record.Kind != "paused" || record.Commit == "" || !reflect.DeepEqual(record.ImageChanges, wantImages) {
		t.Errorf("pending record = %+v, want paused with %v", record, wantImages)
	}
	if diff := record.Diffs[stack+"/docker-compose.yml"]; !strings.Contains(diff, "+    image: "+newImage) {
		t.Errorf("pending diffs = %v, want the bump to %s", record.Diffs, newImage)
	}

	var snapshot struct {
		Stacks struct {
			Roster []struct {
				Name          string      `json:"name"`
				PendingChange *pendingRef `json:"pending_change"`
			} `json:"roster"`
		} `json:"stacks"`
	}
	s.getJSON("/api/v1/snapshot", &snapshot)
	want := pendingRef{Kind: record.Kind, Commit: record.Commit, ImageChanges: record.ImageChanges}
	for _, entry := range snapshot.Stacks.Roster {
		if entry.Name != stack {
			continue
		}
		if entry.PendingChange == nil || !reflect.DeepEqual(*entry.PendingChange, want) {
			t.Errorf("pending_change = %+v, want %+v without diffs", entry.PendingChange, want)
		}
		return
	}
	t.Errorf("snapshot roster has no %s: %+v", stack, snapshot.Stacks.Roster)
}

// TestE2E_RolloutCutoverDrainsOldAfterCanary (P24): a rollout stack starts the canary beside the old
// container and stops it only once the canary is healthy (ADR-0040). Traefik labels, no host port;
// STUB_DOCKER_ROLLOUT_FILE stands in for Traefik's backends.
func TestE2E_RolloutCutoverDrainsOldAfterCanary(t *testing.T) {
	s := newSkipper(t, nil, "", []string{"web"})
	s.stubEnv = map[string]string{"STUB_DOCKER_ROLLOUT_FILE": filepath.Join(s.base, "containers.jsonl")}
	s.stackCfg = map[string]string{"web": "    rollout:\n      services: [app]\n"}
	s.seedFiles = map[string]string{"web/docker-compose.yml": traefikCompose("1.25")}
	s.bootstrap(t)

	es := s.openEvents()
	es.awaitStreamReady("web")
	startupCalls := len(s.dockerLogLines())

	successes := es.count("web", "success")
	writeFile(t, filepath.Join(s.origin, "web", "docker-compose.yml"), traefikCompose("1.26"))
	git(t, s.origin, "commit", "-am", "bump web to 1.26")
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202", code)
	}
	es.waitEventCount("web", "success", successes+1)

	var cutover []string
	for _, line := range s.dockerLogLines()[startupCalls:] {
		_, args, _ := strings.Cut(line, "\t")
		if _, up, ok := strings.Cut(args, " up "); ok {
			cutover = append(cutover, "up "+up)
		} else if strings.HasPrefix(args, "stop ") || strings.HasPrefix(args, "rm ") {
			cutover = append(cutover, args)
		}
	}
	want := []string{
		"up -d --remove-orphans --no-deps --no-recreate --scale app=2 -- app",
		"stop -- old",
		"rm -- old",
	}
	if !slices.Equal(cutover, want) {
		t.Errorf("cutover calls =\n  %q\nwant\n  %q", cutover, want)
	}
	if es.has("web", "rolled_back") {
		t.Error("a healthy canary must not report rolled_back")
	}
}

// TestE2E_RolloutUnhealthyCanaryKeepsOldContainer (P25): an unhealthy canary is removed, the old one
// never stopped, `rolled_back` without the git-restore's second `up` (ADR-0040).
func TestE2E_RolloutUnhealthyCanaryKeepsOldContainer(t *testing.T) {
	s := newSkipper(t, nil, "", []string{"web"})
	table := filepath.Join(s.base, "containers.jsonl")
	s.stubEnv = map[string]string{"STUB_DOCKER_ROLLOUT_FILE": table, "STUB_DOCKER_CANARY_HEALTH": "unhealthy"}
	s.stackCfg = map[string]string{"web": "    rollout:\n      services: [app]\n      health_timeout_seconds: 1\n"}
	s.seedFiles = map[string]string{"web/docker-compose.yml": traefikCompose("1.25")}
	s.bootstrap(t)

	es := s.openEvents()
	es.awaitStreamReady("web")
	startupCalls := len(s.dockerLogLines())

	writeFile(t, filepath.Join(s.origin, "web", "docker-compose.yml"), traefikCompose("1.26"))
	git(t, s.origin, "commit", "-am", "bump web to 1.26")
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202", code)
	}
	es.waitEvent("web", "rolled_back")

	var calls []string
	for _, line := range s.dockerLogLines()[startupCalls:] {
		_, args, _ := strings.Cut(line, "\t")
		if _, up, ok := strings.Cut(args, " up "); ok {
			calls = append(calls, "up "+up)
		} else if strings.HasPrefix(args, "stop ") || strings.HasPrefix(args, "rm ") {
			calls = append(calls, args)
		}
	}
	want := []string{
		"up -d --remove-orphans --no-deps --no-recreate --scale app=2 -- app",
		"stop -- canary",
		"rm -- canary",
	}
	if !slices.Equal(calls, want) {
		t.Errorf("calls =\n  %q\nwant\n  %q (old never stopped, no git-restore up)", calls, want)
	}
	if b, err := os.ReadFile(table); err != nil || !strings.Contains(string(b), `"ID":"old"`) || strings.Contains(string(b), `"ID":"canary"`) {
		t.Errorf("container table = %q (err=%v), want only the old container", b, err)
	}
}

// TestE2E_RolloutUnhealthyCanaryRestoresTheOtherServices (P52): the worker beside the rolled app was
// upped to the new version before the canary failed, so it alone is restored from the base commit (ADR-0040).
func TestE2E_RolloutUnhealthyCanaryRestoresTheOtherServices(t *testing.T) {
	compose := func(tag string) string {
		return traefikCompose(tag) + "  worker:\n    image: worker:" + tag + "\n"
	}
	s := newSkipper(t, nil, "", []string{"web"})
	table := filepath.Join(s.base, "containers.jsonl")
	s.stubEnv = map[string]string{"STUB_DOCKER_ROLLOUT_FILE": table, "STUB_DOCKER_CANARY_HEALTH": "unhealthy"}
	s.stackCfg = map[string]string{"web": "    rollout:\n      services: [app]\n"}
	s.seedFiles = map[string]string{"web/docker-compose.yml": compose("1.25")}
	s.bootstrap(t)

	es := s.openEvents()
	es.awaitStreamReady("web")
	startupCalls := len(s.dockerLogLines())

	writeFile(t, filepath.Join(s.origin, "web", "docker-compose.yml"), compose("1.26"))
	git(t, s.origin, "commit", "-am", "bump web to 1.26")
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202", code)
	}
	es.waitEvent("web", "rolled_back")

	var ups []string
	for _, line := range s.dockerLogLines()[startupCalls:] {
		if before, up, ok := strings.Cut(line, " up "); ok {
			restored := strings.Contains(before, "skipper-restored-")
			ups = append(ups, fmt.Sprintf("%s restored=%v", up, restored))
		}
	}
	want := []string{
		"-d --remove-orphans -- worker restored=false",
		"-d --remove-orphans --no-deps --no-recreate --scale app=2 -- app restored=false",
		"-d --remove-orphans --no-deps -- worker restored=true",
	}
	if !slices.Equal(ups, want) {
		t.Errorf("ups =\n  %q\nwant\n  %q", ups, want)
	}
	if b, err := os.ReadFile(table); err != nil || !strings.Contains(string(b), `"ID":"old"`) || strings.Contains(string(b), `"ID":"canary"`) {
		t.Errorf("container table = %q (err=%v), want the old app container and no canary", b, err)
	}
}

// TestE2E_RollbackPassesTheOverrideFile (P53): a rollback passes the override file compose had
// auto-loaded, read from the base commit, so --remove-orphans keeps its services (ADR-0004).
func TestE2E_RollbackPassesTheOverrideFile(t *testing.T) {
	s := newSkipper(t, nil, "", []string{"web"})
	s.stubEnv = map[string]string{"STUB_DOCKER_FAIL_NTH_UP": "2"}
	s.seedFiles = map[string]string{"web/docker-compose.override.yml": "services:\n  sidecar:\n    image: sidecar:1\n"}
	s.bootstrap(t)

	es := s.openEvents()
	es.awaitStreamReady("web")
	startupCalls := len(s.dockerLogLines())

	git(t, s.origin, "rm", "-q", "web/docker-compose.override.yml")
	s.setStackImage("web", "1.26")
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202", code)
	}
	es.waitEvent("web", "rolled_back")

	var files []int
	for _, line := range s.dockerLogLines()[startupCalls:] {
		if before, _, ok := strings.Cut(line, " up "); ok {
			files = append(files, strings.Count(before, " -f "))
			if len(files) == 2 && !strings.Contains(before, "skipper-restored-override-") {
				t.Errorf("rollback argv = %q, want the restored override", line)
			}
		}
	}
	if want := []int{0, 2}; !slices.Equal(files, want) {
		t.Errorf("-f files per up = %v, want %v (the deploy, then the rollback)", files, want)
	}
}

// TestE2E_DeploysOverrideDeletionAndRemoteBuild (P55): a push that only changes the override, deletes a
// watched file or moves a remote build is deployed (ADR-0002).
func TestE2E_DeploysOverrideDeletionAndRemoteBuild(t *testing.T) {
	override := func(ref string) string {
		return "services:\n  sidecar:\n    build: https://git.example.com/app.git#" + ref + "\n"
	}
	s := newSkipper(t, nil, "", []string{"web"})
	s.stackCfg = map[string]string{"web": "    watch_dirs: [web/conf]\n"}
	if err := os.MkdirAll(filepath.Join(s.origin, "web", "conf"), 0o755); err != nil {
		t.Fatal(err)
	}
	s.seedFiles = map[string]string{"web/conf/a.yml": "a: 1\n", "web/conf/b.yml": "b: 1\n"}
	s.bootstrap(t)
	es := s.openEvents()
	es.awaitStreamReady("web")

	for i, step := range []struct {
		name       string
		edit       func()
		wantBuilds int
	}{
		{"override added", func() {
			writeFile(t, filepath.Join(s.origin, "web", "docker-compose.override.yml"), override("v1"))
			git(t, s.origin, "add", ".")
		}, 1},
		{"remote build in the override moved", func() {
			writeFile(t, filepath.Join(s.origin, "web", "docker-compose.override.yml"), override("v2"))
			git(t, s.origin, "add", ".")
		}, 2},
		{"override deleted", func() { git(t, s.origin, "rm", "-q", "web/docker-compose.override.yml") }, 2},
		{"watched file deleted", func() { git(t, s.origin, "rm", "-q", "web/conf/b.yml") }, 2},
	} {
		step.edit()
		git(t, s.origin, "commit", "-m", step.name)
		if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
			t.Fatalf("%s: webhook status = %d, want 202", step.name, code)
		}
		es.waitEventCount("web", "success", i+2)
		if ups, builds := s.dockerUps("web"), s.dockerBuilds("web"); ups != i+2 || builds != step.wantBuilds {
			t.Fatalf("%s: %d ups and %d builds, want %d and %d", step.name, ups, builds, i+2, step.wantBuilds)
		}
	}
}

// TestE2E_RolloutStillStartingCanaryIsKeptAndHeld (P36): a canary still starting at
// health_timeout_seconds is kept, the old one keeps serving, and the deploy is `failed` and held (ADR-0072).
func TestE2E_RolloutStillStartingCanaryIsKeptAndHeld(t *testing.T) {
	s := newSkipper(t, nil, "", []string{"web"})
	table := filepath.Join(s.base, "containers.jsonl")
	s.stubEnv = map[string]string{"STUB_DOCKER_ROLLOUT_FILE": table, "STUB_DOCKER_CANARY_HEALTH": "starting"}
	s.stackCfg = map[string]string{"web": "    rollout:\n      services: [app]\n      health_timeout_seconds: 1\n"}
	s.seedFiles = map[string]string{"web/docker-compose.yml": traefikCompose("1.25")}
	s.bootstrap(t)

	es := s.openEvents()
	es.awaitStreamReady("web")
	startupCalls := len(s.dockerLogLines())

	writeFile(t, filepath.Join(s.origin, "web", "docker-compose.yml"), traefikCompose("1.26"))
	git(t, s.origin, "commit", "-am", "bump web to 1.26")
	if code := s.sendWebhook("refs/heads/main"); code != http.StatusAccepted {
		t.Fatalf("webhook status = %d, want 202", code)
	}
	es.waitEvent("web", "failed")

	if es.has("web", "rolled_back") || es.has("web", "rolled_back_unhealthy") {
		t.Fatal("an undecided canary must never report a rollback")
	}
	msg := strings.Join(es.errors("web", "failed"), "\n")
	for _, want := range []string{
		"still starting", "the canary keeps running beside the old version", "not rolled back",
		"POST /api/stacks/web/retry", "rollout.health_timeout_seconds: 1 is below the compose healthcheck budget",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("failed event error %q lacks %q", msg, want)
		}
	}
	for _, line := range s.dockerLogLines()[startupCalls:] {
		_, args, _ := strings.Cut(line, "\t")
		if strings.HasPrefix(args, "stop ") || strings.HasPrefix(args, "rm ") {
			t.Errorf("no container may be stopped or removed, got %q", args)
		}
	}
	if b, err := os.ReadFile(table); err != nil || !strings.Contains(string(b), `"ID":"old"`) || !strings.Contains(string(b), `"ID":"canary"`) {
		t.Errorf("container table = %q (err=%v), want old and canary both kept", b, err)
	}
	s.waitFor("the change to be held", func() bool {
		v, ok := metricValue(s.metricsBody(), `skipper_stack_held{stack="web"}`)
		return ok && v == 1
	})
}

// traefikCompose is a rollout-eligible compose file: Traefik labels, no host port or container_name, a healthcheck.
func traefikCompose(tag string) string {
	return "services:\n  app:\n    image: nginx:" + tag + "\n" +
		"    labels:\n" +
		"      traefik.enable: \"true\"\n" +
		"      traefik.http.routers.web.rule: Host(`web.test`)\n" +
		"      traefik.http.services.web.loadbalancer.server.port: \"80\"\n" +
		"    healthcheck:\n      test: [\"CMD\", \"true\"]\n"
}

// TestE2E_ShutdownDrainsReconcileDeploy (P40): SIGINT during a reconcile-started `up` lets it finish (ADR-0014).
func TestE2E_ShutdownDrainsReconcileDeploy(t *testing.T) {
	gate := filepath.Join(t.TempDir(), "release-up")
	writeFile(t, gate, "") // open for the startup deploy
	s := newSkipper(t, map[string]string{"STUB_DOCKER_HOLD_UP": gate}, "reconcile_interval_seconds: 1\n", []string{"web"})
	s.bootstrap(t)
	release := func() { writeFile(t, gate, "") }
	t.Cleanup(release) // runs before stop, so a failed test leaves no held stub behind

	if err := os.Remove(gate); err != nil {
		t.Fatalf("close gate: %v", err)
	}
	s.setStackImage("web", "1.26") // no webhook: only reconcile can deploy it
	s.waitFor("reconcile-started up of web", func() bool { return s.dockerUps("web") == 2 })

	if err := s.proc.Process.Signal(os.Interrupt); err != nil {
		t.Fatalf("signal skipper: %v", err)
	}
	s.waitFor("shutdown to reach the drain", func() bool {
		return strings.Contains(s.stderr.String(), "waiting for in-flight deploy to finish")
	})
	release()
	s.awaitExit()

	compose, err := os.ReadFile(filepath.Join(s.origin, "web", "docker-compose.yml"))
	if err != nil {
		t.Fatalf("read compose: %v", err)
	}
	state, err := os.ReadFile(filepath.Join(s.stateDir, "state.yaml"))
	if err != nil {
		t.Fatalf("read state: %v", err)
	}
	sum := sha256.Sum256(compose)
	if !strings.Contains(string(state), hex.EncodeToString(sum[:])) {
		t.Errorf("state.yaml does not record the drained deploy:\n%s\nskipper output:\n%s", state, s.stderr.String())
	}
}

// TestE2E_ShutdownDrainsSelfHeal (P43): SIGINT during a self-heal `up` lets it finish and starts no other (ADR-0029).
func TestE2E_ShutdownDrainsSelfHeal(t *testing.T) {
	dir := t.TempDir()
	gate, healthFile := filepath.Join(dir, "release-up"), filepath.Join(dir, "health.tsv")
	writeFile(t, gate, "") // open for the startup deploy
	s := newSkipper(t, map[string]string{"STUB_DOCKER_HOLD_UP": gate, "STUB_DOCKER_HEALTH_FILE": healthFile},
		"runtime_health_poll_interval_seconds: 1\nself_heal: true\nself_heal_min_unhealthy_polls: 1\n", []string{"api", "web"})
	table := func(health string) string {
		var b strings.Builder
		for _, stack := range []string{"api", "web"} {
			fmt.Fprintf(&b, "%s-app\t%s\tapp\t/%s-app-1\trunning\t%s\t0\t\n", stack, filepath.Join(s.repoDir, stack), stack, health)
		}
		return b.String()
	}
	writeFile(t, healthFile, table("healthy")) // an empty table reads as stopped, which would heal at once
	s.bootstrap(t)
	release := func() { writeFile(t, gate, "") }
	t.Cleanup(release) // runs before stop, so a failed test leaves no held stub behind
	ups := func() int { return s.dockerUps("api") + s.dockerUps("web") }
	started := ups()

	if err := os.Remove(gate); err != nil {
		t.Fatalf("close gate: %v", err)
	}
	writeFile(t, healthFile, table("unhealthy"))
	s.waitFor("self-heal up", func() bool { return ups() == started+1 })

	if err := s.proc.Process.Signal(os.Interrupt); err != nil {
		t.Fatalf("signal skipper: %v", err)
	}
	s.waitFor("shutdown to reach the drain", func() bool {
		return strings.Contains(s.stderr.String(), "waiting for in-flight deploy to finish")
	})
	release()
	s.awaitExit()

	if got := ups(); got != started+1 {
		t.Errorf("ups = %d, want %d: no further heal after the signal", got, started+1)
	}
	if out := s.stderr.String(); strings.Contains(out, "corrective redeploy errored") || strings.Contains(out, "cancelled by shutdown") {
		t.Errorf("the heal in progress did not finish:\n%s", out)
	}
}

// TestE2E_ShutdownKillsLogStreamGroup (P45): SIGINT with an open log stream leaves no process of its group behind.
func TestE2E_ShutdownKillsLogStreamGroup(t *testing.T) {
	fifo := filepath.Join(t.TempDir(), "plugin-alive")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatalf("mkfifo: %v", err)
	}
	s := startSkipperEnv(t, map[string]string{"STUB_DOCKER_LOGS_PLUGIN_FIFO": fifo}, "web")

	// EOF arrives only once every process holding the write end is gone.
	gone := make(chan error, 1)
	go func() {
		f, err := os.Open(fifo)
		if err == nil {
			defer f.Close()
			_, err = io.Copy(io.Discard, f)
		}
		gone <- err
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second) // hang guard only
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.baseURL+"/api/container-logs/web", nil)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("open log stream: %v", err)
	}
	defer resp.Body.Close()
	plugin := 0
	for lines := bufio.NewScanner(resp.Body); plugin == 0 && lines.Scan(); {
		if pid, ok := strings.CutPrefix(lines.Text(), "data: plugin "); ok {
			plugin, _ = strconv.Atoi(pid)
		}
	}
	if plugin <= 1 {
		t.Fatalf("the stream never reported the plugin's pid (status %d)", resp.StatusCode)
	}

	if err := s.proc.Process.Signal(os.Interrupt); err != nil {
		t.Fatalf("signal skipper: %v", err)
	}
	s.awaitExit()

	select {
	case err := <-gone:
		if err != nil {
			t.Fatalf("read fifo: %v", err)
		}
	case <-time.After(10 * time.Second): // hang guard only
		_ = syscall.Kill(plugin, syscall.SIGKILL)
		t.Fatal("the log stream's plugin process outlived skipper")
	}
}

// TestE2E_ServerFailureExits (P44): a taken webhook port ends skipper with status 1 instead of hanging in the drain.
func TestE2E_ServerFailureExits(t *testing.T) {
	s := newSkipper(t, nil, "", []string{"web"})
	requireGit(t)
	if err := os.MkdirAll(s.stateDir, 0o755); err != nil {
		t.Fatalf("mkdir state dir: %v", err)
	}
	s.initOrigin()
	stubDir := s.writeStubDocker()
	cfgPath := s.writeConfig(s.base)
	_, port, err := net.SplitHostPort(strings.TrimPrefix(s.baseURL, "http://"))
	if err != nil {
		t.Fatalf("split base URL: %v", err)
	}
	taken, err := net.Listen("tcp", ":"+port)
	if err != nil {
		t.Fatalf("take webhook port: %v", err)
	}
	t.Cleanup(func() { _ = taken.Close() })
	s.launch(cfgPath, stubDir)

	var exit *exec.ExitError
	if err := s.wait(); !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("skipper exit = %v, want status 1:\n%s", err, s.stderr.String())
	}
}

// awaitExit waits for a signalled skipper to end; the timeout only guards against a hang.
func (s *skipper) awaitExit() {
	s.t.Helper()
	if err := s.wait(); err != nil {
		s.t.Fatalf("skipper exit: %v", err)
	}
}

// wait returns how skipper ended; the timeout only guards against a hang.
func (s *skipper) wait() error {
	s.t.Helper()
	done := make(chan error, 1)
	go func() { done <- s.proc.Wait() }()
	select {
	case err := <-done:
		return err
	case <-time.After(20 * time.Second):
		s.t.Fatalf("skipper did not exit:\n%s", s.stderr.String())
		return nil
	}
}
