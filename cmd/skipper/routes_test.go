package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/audit"
	"github.com/polandy/skipper-cd/internal/autosync"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/deploy"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/health"
	"github.com/polandy/skipper-cd/internal/logbuf"
	"github.com/polandy/skipper-cd/internal/roster"
)

func TestRegisterEventRoutes_ServesAuditOnVersionedAndLegacyPaths(t *testing.T) {
	auditLog := audit.NewLog("")
	auditLog.Record(events.DeployEvent{
		Stack:     "web",
		Status:    events.StatusSuccess,
		Timestamp: time.Date(2026, 7, 31, 12, 0, 0, 0, time.UTC),
	})

	mux := http.NewServeMux()
	snap := stateSnapshot{autosync: &autosyncDeps{stateB: events.NewStateBroadcaster()}}
	registerEventRoutes(mux, events.NewBroadcaster(), events.NewHistory(t.TempDir()), auditLog, logbuf.New(8), snap)

	bodies := make(map[string]string, 2)
	for _, path := range []string{"/api/audit", "/api/v1/audit"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path+"?stack=web", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: status = %d, want 200", path, rec.Code)
		}
		bodies[path] = rec.Body.String()
	}
	if bodies["/api/audit"] != bodies["/api/v1/audit"] {
		t.Errorf("versioned and legacy audit bodies differ:\n legacy: %s\n v1:     %s",
			bodies["/api/audit"], bodies["/api/v1/audit"])
	}
}

func TestRegisterEventRoutes_ServesVersionedDeploys(t *testing.T) {
	history := events.NewHistory(t.TempDir())
	history.Add(events.DeployEvent{ID: 7, Stack: "web", Status: events.StatusFailed})

	mux := http.NewServeMux()
	snap := stateSnapshot{autosync: &autosyncDeps{stateB: events.NewStateBroadcaster()}}
	registerEventRoutes(mux, events.NewBroadcaster(), history, audit.NewLog(""), logbuf.New(8), snap)

	for _, path := range []string{"/api/v1/deploys", "/api/v1/deploys/7"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"id":7`) {
			t.Errorf("GET %s: status = %d body = %s, want 200 with event 7", path, rec.Code, rec.Body)
		}
	}
}

func TestRegisterEventRoutes_ServesLogQuery(t *testing.T) {
	ring := logbuf.New(8)
	ring.Append(time.Now(), "ERROR", "deploy failed", map[string]string{"stack": "web"})
	ring.Append(time.Now(), "INFO", "other", nil)

	mux := http.NewServeMux()
	snap := stateSnapshot{autosync: &autosyncDeps{stateB: events.NewStateBroadcaster()}}
	registerEventRoutes(mux, events.NewBroadcaster(), events.NewHistory(t.TempDir()), audit.NewLog(""), ring, snap)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/logs?stack=web", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"msg":"deploy failed"`) || strings.Contains(rec.Body.String(), "other") {
		t.Errorf("GET /api/v1/logs: status = %d body = %s, want 200 with the web line only", rec.Code, rec.Body)
	}
}

func TestMainHandler_HostCheckGuardsOnlyTheUI(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	core := http.NewServeMux()
	core.Handle("POST /webhook", ok)
	core.Handle("GET /healthz", ok)
	app := http.NewServeMux()
	app.Handle("GET /api/v1/snapshot", ok)
	h := mainHandler(core, app, []string{"skipper.lan"})

	tests := []struct {
		method, path, host string
		want               int
	}{
		{http.MethodPost, "/webhook", "attacker.example", http.StatusOK},
		{http.MethodGet, "/healthz", "10.0.0.5:8080", http.StatusOK},
		{http.MethodGet, "/api/v1/snapshot", "attacker.example", http.StatusMisdirectedRequest},
		{http.MethodGet, "/api/v1/snapshot", "skipper.lan:8080", http.StatusOK},
	}
	for _, tt := range tests {
		req := httptest.NewRequest(tt.method, tt.path, nil)
		req.Host = tt.host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != tt.want {
			t.Errorf("%s %s (Host %s): status = %d, want %d", tt.method, tt.path, tt.host, rec.Code, tt.want)
		}
		if rec.Header().Get("Content-Security-Policy") == "" || rec.Header().Get("X-Frame-Options") != "DENY" {
			t.Errorf("%s %s (Host %s): security headers missing: %v", tt.method, tt.path, tt.host, rec.Header())
		}
	}
}

func TestMainHandler_HeadlessServesCoreOnly(t *testing.T) {
	core := http.NewServeMux()
	core.Handle("GET /healthz", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	h := mainHandler(core, nil, []string{"skipper.lan"})

	for path, want := range map[string]int{"/healthz": http.StatusOK, "/": http.StatusNotFound} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Host = "attacker.example"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("GET %s: status = %d, want %d", path, rec.Code, want)
		}
	}
}

func TestStateSnapshot_HealthEventMarksAnOutdatedReplayStale(t *testing.T) {
	snap := stateSnapshot{healthPoller: health.New(health.Config{Interval: time.Hour})}

	got := snap.healthEvent()

	data, ok := got.Data.(health.Snapshot)
	if got.Name != events.StateHealth || !ok || !data.Stale {
		t.Errorf("healthEvent() = %+v, want a health event marked stale: nothing has polled yet", got)
	}
}

func TestStateSnapshot_CarriesPolicies(t *testing.T) {
	cfg := policyConfig()
	snap := stateSnapshot{
		cfg:      cfg,
		stacks:   func() []config.Stack { return cfg.Stacks },
		deployer: deploy.New(deploy.Config{}),
		auditLog: audit.NewLog(t.TempDir()),
		autosync: &autosyncDeps{
			ctrl:  autosync.NewController(nil, nil),
			queue: autosync.NewQueue(),
			order: func() []string { return nil },
		},
	}

	for _, e := range snap.collect() {
		if e.Name == events.StateStacks {
			assertPolicies(t, e)
			return
		}
	}
	t.Fatal("collect returned no stacks event")
}

// pausedDeployer is a deployer whose state directory records a paused change for web.
func pausedDeployer(t *testing.T) *deploy.Deployer {
	t.Helper()
	dir := t.TempDir()
	const pending = `stacks:
  web:
    kind: paused
    commit: 4f2a9c1
    since: 2026-12-24T09:30:00Z
    diffs:
      web/docker-compose.yml: "+x"
    fingerprint: f1
`
	if err := os.WriteFile(filepath.Join(dir, "pending.yaml"), []byte(pending), 0o600); err != nil {
		t.Fatal(err)
	}
	return deploy.New(deploy.Config{StateDir: dir})
}

func pausedSnapshot(t *testing.T) stateSnapshot {
	t.Helper()
	return stateSnapshot{
		stacks:   func() []config.Stack { return []config.Stack{{Name: "web"}} },
		cfg:      uiConfig(true),
		deployer: pausedDeployer(t),
		auditLog: audit.NewLog(t.TempDir()),
		autosync: &autosyncDeps{
			ctrl:   autosync.NewController(nil, nil),
			queue:  autosync.NewQueue(),
			order:  func() []string { return nil },
			stateB: events.NewStateBroadcaster(),
		},
	}
}

func eventMux(t *testing.T, snap stateSnapshot) *http.ServeMux {
	t.Helper()
	mux := http.NewServeMux()
	registerEventRoutes(mux, events.NewBroadcaster(), events.NewHistory(""), audit.NewLog(""), logbuf.New(8), snap)
	return mux
}

func TestRoutes_PendingIsBehindTheHostCheck(t *testing.T) {
	h := mainHandler(http.NewServeMux(), eventMux(t, pausedSnapshot(t)), []string{"skipper.lan"})

	tests := []struct {
		path, host string
		want       int
		body       string
	}{
		{"/api/v1/stacks/web/pending", "attacker.example", http.StatusMisdirectedRequest, ""},
		{"/api/v1/deploys/1", "attacker.example", http.StatusMisdirectedRequest, ""},
		{"/api/v1/stacks/web/pending", "skipper.lan", http.StatusOK, `"diffs":{"web/docker-compose.yml":"+x"}`},
		{"/api/v1/stacks/ghost/pending", "skipper.lan", http.StatusNotFound, "no pending change"},
	}
	for _, tt := range tests {
		req := httptest.NewRequest(http.MethodGet, tt.path, nil)
		req.Host = tt.host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != tt.want || !strings.Contains(rec.Body.String(), tt.body) {
			t.Errorf("GET %s (Host %s): status = %d body = %s, want %d with %q", tt.path, tt.host, rec.Code, rec.Body, tt.want, tt.body)
		}
	}
}

func TestRoutes_PendingRefusesAWriteAsJSON(t *testing.T) {
	h := mainHandler(http.NewServeMux(), eventMux(t, pausedSnapshot(t)), []string{"skipper.lan"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/stacks/web/pending", nil)
	req.Host = "skipper.lan"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET, HEAD" {
		t.Errorf("status = %d Allow = %q, want 405 with GET, HEAD", rec.Code, rec.Header().Get("Allow"))
	}
	if got, want := rec.Body.String(), `{"error":"method not allowed"}`+"\n"; got != want {
		t.Errorf("body = %q, want %q", got, want)
	}
}

func TestSnapshot_CarriesPendingChange(t *testing.T) {
	rec := httptest.NewRecorder()
	eventMux(t, pausedSnapshot(t)).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/snapshot", nil))

	var got struct {
		Stacks roster.State `json:"stacks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode %s: %v", rec.Body, err)
	}
	assertPausedRef(t, got.Stacks)
}

func assertPausedRef(t *testing.T, state roster.State) {
	t.Helper()
	if len(state.Roster) != 1 || state.Roster[0].PendingChange == nil {
		t.Fatalf("roster = %+v, want web with a pending change", state.Roster)
	}
	ref := state.Roster[0].PendingChange
	since := time.Date(2026, 12, 24, 9, 30, 0, 0, time.UTC)
	if ref.Kind != deploy.PendingPaused || ref.Commit != "4f2a9c1" || !ref.Since.Equal(since) {
		t.Errorf("pending_change = %+v, want the paused record of 4f2a9c1", ref)
	}
}
