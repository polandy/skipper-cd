package deploy

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/events"
)

const heldOverride = "services:\n  signal:\n    environment:\n      A: \"1\"\n"

// upgradeEnv is a heldEnv whose state.yaml holds a change under the inputs an older skipper tracked.
type upgradeEnv struct {
	*heldEnv
	dir string
}

func (e *upgradeEnv) write(name, content string) {
	e.t.Helper()
	path := filepath.Join(e.dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		e.t.Fatal(err)
	}
	writeFile(e.t, path, content)
}

// newUpgradeEnv writes the files, stores h over their hashes without the untracked ones, and restarts skipper an hour later.
func newUpgradeEnv(t *testing.T, files map[string]string, h heldChange, untracked ...string) *upgradeEnv {
	t.Helper()
	held := newHeldEnv(t)
	env := &upgradeEnv{heldEnv: held, dir: filepath.Dir(held.composePath)}
	for name, content := range files {
		env.write(name, content)
	}
	cf, err := parseComposeFile(env.composePath)
	if err != nil {
		t.Fatal(err)
	}
	hashes, _, err := env.d.hashStackInputs(context.Background(), env.cfg.Stacks[0], env.cfg.StacksBaseDir, env.dir, "", cf)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range untracked {
		if !filepath.IsAbs(path) {
			path = filepath.Join(env.dir, path)
		}
		if _, tracked := hashes[path]; !tracked {
			t.Fatalf("%s is no input, so the case tests nothing", path)
		}
		delete(hashes, path)
	}
	h.Fingerprint, h.Since = hashes.fingerprint(), env.clock
	state, err := loadPersistedDeployState(env.stateDir, env.cfg.StacksBaseDir)
	if err != nil {
		t.Fatal(err)
	}
	state.hold("signal", h)
	if err := saveDeployState(env.stateDir, state); err != nil {
		t.Fatal(err)
	}
	env.restart()
	env.d.notePending("signal", heldKind(h), h.Fingerprint, "old-sha", changeSet{}, nil)
	env.advance(time.Hour)
	return env
}

func (e *upgradeEnv) restart() { e.d = e.newDeployer(e.reader.files, e.cfg.StacksBaseDir) }

// expect performs a full run and checks that the change is held without an up, or deployed with one.
func (e *upgradeEnv) expect(what string, wantHeld bool) {
	e.t.Helper()
	wantUps, wantStatuses := 1, []events.Status{events.StatusDeploying, events.StatusSuccess}
	if wantHeld {
		wantUps, wantStatuses = 0, []events.Status{events.StatusHeld}
	}
	statuses, ups := e.run("signal")
	if ups != wantUps || !slices.Equal(statuses, wantStatuses) {
		e.t.Fatalf("%s: statuses %v with %d up calls, want %v with %d", what, statuses, ups, wantStatuses, wantUps)
	}
}

func rolledBackHold() heldChange { return heldChange{Status: events.StatusRolledBack} }

func TestDeployAllStacks_HoldOfAnOlderSkipperSurvivesTheUpgrade(t *testing.T) {
	absContext := t.TempDir()
	absDockerfile := filepath.Join(absContext, "Dockerfile")
	writeFile(t, absDockerfile, "FROM signal:2\n")

	for _, tc := range []struct {
		name      string
		files     map[string]string
		untracked []string
	}{
		{"no new input", nil, nil},
		{"override", map[string]string{"docker-compose.override.yml": heldOverride}, []string{"docker-compose.override.yml"}},
		{
			"file the override includes",
			map[string]string{"docker-compose.override.yml": "include: [db.yml]\n", "db.yml": "services: {}\n"},
			[]string{"docker-compose.override.yml", "db.yml"},
		},
		{"Dockerfile in an absolute context", map[string]string{"docker-compose.yml": "services:\n  signal:\n    build: " + absContext + "\n"}, []string{absDockerfile}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newUpgradeEnv(t, tc.files, rolledBackHold(), tc.untracked...)
			since := env.d.CurrentPending()["signal"].Since
			env.expect("first run after the upgrade", true)
			if p := env.d.CurrentPending()["signal"]; !p.Since.Equal(since) || (len(tc.untracked) > 0 && len(p.FileChanges) != 1+len(tc.untracked)) {
				t.Errorf("pending = %+v, want every changed file, waiting since %s", p, since)
			}
			if h := env.state().Held["signal"]; !h.Since.Equal(since) || h.Status != events.StatusRolledBack {
				t.Errorf("hold = %+v, want it since %s", h, since)
			}
			env.restart()
			env.expect("after a restart", true)

			env.write("docker-compose.yml", composeWithImage("signal:3"))
			env.expect("new push", false)
		})
	}
}

// An override can move a service to another Dockerfile; the older skipper hashed the compose file's.
func TestDeployAllStacks_HoldSurvivesTheUpgradeWhenTheOverrideReplacesTheDockerfile(t *testing.T) {
	env := newUpgradeEnv(t, map[string]string{"docker-compose.yml": "services:\n  signal:\n    build: .\n", "Dockerfile": "FROM signal:2\n"}, rolledBackHold())
	env.write("Dockerfile.prod", "FROM signal:2\n")
	env.write("docker-compose.override.yml", "services:\n  signal:\n    build:\n      dockerfile: Dockerfile.prod\n")
	env.expect("first run after the upgrade", true)
}

func TestDeployAllStacks_BackoffOfAnOlderSkipperKeepsItsAttempts(t *testing.T) {
	retryAt := time.Date(2026, 10, 7, 4, 0, 0, 0, time.UTC)
	env := newUpgradeEnv(t, map[string]string{"docker-compose.override.yml": heldOverride},
		heldChange{Status: events.StatusFailed, Attempts: 2, RetryAt: retryAt}, "docker-compose.override.yml")
	env.expect("before the next attempt is due", true)
	if h := env.state().Held["signal"]; h.Attempts != 2 || !h.RetryAt.Equal(retryAt) {
		t.Errorf("hold = %+v, want 2 attempts and the next at %s", h, retryAt)
	}

	env.failPull = true
	env.advance(2 * time.Hour)
	env.run("signal")
	if h := env.state().Held["signal"]; h.Attempts != 3 || h.backingOff() {
		t.Errorf("hold = %+v, want it held after the third attempt", h)
	}
}

// Once upgraded, the hold covers the new inputs too.
func TestDeployAllStacks_OverrideChangeReleasesAnUpgradedHold(t *testing.T) {
	env := newUpgradeEnv(t, map[string]string{"docker-compose.override.yml": heldOverride}, rolledBackHold(), "docker-compose.override.yml")
	env.expect("first run after the upgrade", true)

	env.write("docker-compose.override.yml", "services: {}\n")
	env.expect("override changed", false)
}

func TestDeployAllStacks_ChangedInputReleasesAHoldOfAnOlderSkipper(t *testing.T) {
	env := newUpgradeEnv(t, map[string]string{"docker-compose.override.yml": heldOverride}, rolledBackHold(), "docker-compose.override.yml")
	env.write("docker-compose.yml", composeWithImage("signal:3"))
	env.expect("new push at the upgrade", false)
}

func TestDeployAllStacks_RetryDeploysAHoldOfAnOlderSkipper(t *testing.T) {
	env := newUpgradeEnv(t, map[string]string{"docker-compose.override.yml": heldOverride}, rolledBackHold(), "docker-compose.override.yml")
	if err := env.d.RequestRetry("signal"); err != nil {
		t.Fatal(err)
	}
	env.expect("retry", false)
}

// A hold made with the current inputs must not match the older ones, or an override pushed as the fix would stay held.
func TestDeployAllStacks_AddedOverrideReleasesACurrentHold(t *testing.T) {
	held := newHeldEnv(t)
	env := &upgradeEnv{heldEnv: held, dir: filepath.Dir(held.composePath)}
	env.failStart = true
	env.run("signal")
	env.failStart = false
	env.expect("unchanged", true)

	env.write("docker-compose.override.yml", heldOverride)
	env.expect("override added as the fix", false)
}

func TestDeployAllStacks_HoldOfAnOlderSkipperSurvivesUnreadableInputs(t *testing.T) {
	env := newUpgradeEnv(t, map[string]string{"docker-compose.override.yml": heldOverride}, rolledBackHold(), "docker-compose.override.yml")
	before := env.state().Held["signal"]
	env.cfg.Stacks[0].WatchDirs = []string{filepath.Join(env.dir, "missing")}
	if statuses, ups := env.run("signal"); ups != 0 || !slices.Equal(statuses, []events.Status{events.StatusFailed}) {
		t.Fatalf("unreadable inputs: statuses %v with %d up calls, want failed without one", statuses, ups)
	}
	if after := env.state().Held["signal"]; after != before {
		t.Errorf("hold = %+v, want it unchanged: %+v", after, before)
	}

	env.cfg.Stacks[0].WatchDirs = nil
	env.expect("readable again", true)
}
