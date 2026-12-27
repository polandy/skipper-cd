package deploy

import (
	"context"
	"errors"
	"fmt"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/nixos"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/fsatomic"
	"github.com/polandy/skipper-cd/internal/metrics"
	dto "github.com/prometheus/client_model/go"
	"gopkg.in/yaml.v3"
)

func TestSaveDeployState_RoundTripsAndLeavesNoTempFiles(t *testing.T) {
	dir := t.TempDir()
	state := newEmptyState()
	state.Stacks["mystack"] = stackFileHashes{"file": "hash"}

	if err := saveDeployState(dir, state); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != stateFileName {
		t.Errorf("expected only %s in state dir, got %v", stateFileName, entries)
	}

	info, err := os.Stat(filepath.Join(dir, stateFileName))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != fsatomic.PrivateFileMode {
		t.Errorf("perm = %v, want %v", info.Mode().Perm(), fsatomic.PrivateFileMode)
	}

	loaded, err := loadPersistedDeployState(dir, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if loaded.Stacks["mystack"]["file"] != "hash" {
		t.Errorf("expected round-tripped state, got %+v", loaded)
	}
}

func TestSaveDeployState_RoundTripsProjectDirs(t *testing.T) {
	dir := t.TempDir()
	state := newEmptyState()
	state.recordProjectDir("web", "/repo/stacks/web")

	if err := saveDeployState(dir, state); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	loaded, err := loadPersistedDeployState(dir, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := loaded.ProjectDirs["web"]; got != "/repo/stacks/web" {
		t.Errorf("expected round-tripped project dir, got %q", got)
	}
	// projectDirs() returns a defensive copy.
	copyOut := loaded.projectDirs()
	copyOut["web"] = "mutated"
	if loaded.ProjectDirs["web"] == "mutated" {
		t.Error("projectDirs() must return a copy, not the backing map")
	}
}

// A stack failing this run is pinned to its prior global base; settled stacks move to HEAD; reserved keys get none.
func TestAdvanceCommitBases_PinsUnsettledAndAdvancesSettled(t *testing.T) {
	state := newEmptyState()
	state.LastDeployedCommit = "old-sha"
	state.Stacks["ok"] = stackFileHashes{"f": "h"}
	state.Stacks["broken"] = stackFileHashes{"f": "h"}
	state.Stacks[NixosStateKey] = stackFileHashes{"f": "h"}
	state.StackCommits = map[string]string{"earlier": "older-sha"}
	state.markSettled("ok")

	state.advanceCommitBases("head-sha")
	state.LastDeployedCommit = "head-sha" // what finishRun does next

	want := map[string]string{"ok": "head-sha", "broken": "old-sha", "earlier": "older-sha"}
	for stack, sha := range want {
		if got := state.baseCommitFor(stack); got != sha {
			t.Errorf("base for %s = %q, want %q", stack, got, sha)
		}
	}
	if _, ok := state.StackCommits[NixosStateKey]; ok {
		t.Errorf("reserved key %s must not get a stack base", NixosStateKey)
	}
	if len(state.settled) != 0 {
		t.Errorf("settled must be reset after advancing, got %v", state.settled)
	}
}

// A stack with no base of its own falls back to the global base.
func TestBaseCommitFor_FallsBackToGlobal(t *testing.T) {
	state := newEmptyState()
	state.LastDeployedCommit = "global-sha"
	if got := state.baseCommitFor("new"); got != "global-sha" {
		t.Errorf("baseCommitFor = %q, want the global fallback", got)
	}
}

func TestStackCommits_RoundTripAndForget(t *testing.T) {
	dir := t.TempDir()
	state := newEmptyState()
	state.Stacks["web"] = stackFileHashes{"f": "h"}
	state.markSettled("web")
	state.advanceCommitBases("head-sha")
	if err := saveDeployState(dir, state); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadPersistedDeployState(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := loaded.baseCommitFor("web"); got != "head-sha" {
		t.Fatalf("round-tripped base = %q, want head-sha", got)
	}
	loaded.forgetStack("web")
	if _, ok := loaded.StackCommits["web"]; ok {
		t.Error("forgetStack must drop the stack's commit base")
	}
}

func TestForgetStack_DropsUnrestored(t *testing.T) {
	state := newEmptyState()
	state.recordRestoreOutcome("web", true)
	state.recordRestoreOutcome("db", true)

	state.forgetStack("web")

	if want := map[string]bool{"db": true}; !maps.Equal(state.Unrestored, want) {
		t.Errorf("unrestored = %v, want only the remaining stack %v", state.Unrestored, want)
	}
}

// A run that dies after one stack must not redeploy it: its hashes and base are on disk before the next stack runs.
func TestDeployAllStacks_SavesStateAfterEachStack(t *testing.T) {
	baseDir := t.TempDir()
	stateDir := t.TempDir()
	makeStacks(t, baseDir, "alpha", "beta")
	seeded := newEmptyState()
	seeded.LastDeployedCommit = "old-sha" // not a bootstrap run
	if err := saveDeployState(stateDir, seeded); err != nil {
		t.Fatal(err)
	}

	var onDisk *persistedState
	runner := &recordingRunner{failFn: func(dir string, args []string) error {
		if onDisk == nil && filepath.Base(dir) == "beta" && slices.Contains(args, "up") {
			loaded, err := loadPersistedDeployState(stateDir, "")
			if err != nil {
				t.Fatal(err)
			}
			onDisk = loaded
		}
		return nil
	}}
	d := New(Config{Runner: runner, CommitReader: &fakeCommitReader{head: "head-sha"}, StateDir: stateDir})
	cfg := &config.Config{
		StacksBaseDir: baseDir,
		Stacks:        []config.Stack{{Name: "alpha"}, {Name: "beta"}},
	}

	d.DeployAllStacks(context.Background(), cfg)

	if onDisk == nil {
		t.Fatal("beta's up never ran, so the mid-run state was never read")
	}
	if len(onDisk.hashesFor("alpha")) == 0 {
		t.Error("alpha's hashes must be on disk before beta deploys")
	}
	if got := onDisk.baseCommitFor("alpha"); got != "head-sha" {
		t.Errorf("alpha's base on disk = %q, want head-sha", got)
	}
	if len(onDisk.hashesFor("beta")) != 0 {
		t.Error("beta must not be recorded before it deployed")
	}
}

// An unchanged tick does not rewrite state.yaml once per stack.
func TestStateCheckpoint_WritesOnlyOnChange(t *testing.T) {
	dir := t.TempDir()
	state := newEmptyState()
	state.Stacks["web"] = stackFileHashes{"f": "h"}
	cp := newStateCheckpoint(dir, state)

	if err := cp.save(state); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, stateFileName)); !os.IsNotExist(err) {
		t.Fatalf("an unchanged state must not be written, stat err = %v", err)
	}

	state.Stacks["api"] = stackFileHashes{"f": "h2"}
	if err := cp.save(state); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadPersistedDeployState(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.hashesFor("api")) == 0 {
		t.Error("a changed state must be written")
	}
}

// A bootstrap run kill must leave state empty, so the resumed run pulls nothing either (ADR-0051).
func TestDeployAllStacks_BootstrapRunSavesOnlyAtTheEnd(t *testing.T) {
	baseDir := t.TempDir()
	stateDir := t.TempDir()
	makeStacks(t, baseDir, "alpha", "beta")

	betaReached := false
	runner := &recordingRunner{failFn: func(dir string, args []string) error {
		if !betaReached && filepath.Base(dir) == "beta" && slices.Contains(args, "up") {
			betaReached = true
			if _, err := os.Stat(filepath.Join(stateDir, stateFileName)); !os.IsNotExist(err) {
				t.Errorf("a bootstrap run must not save before it ends, stat err = %v", err)
			}
		}
		return nil
	}}
	d := New(Config{Runner: runner, CommitReader: &fakeCommitReader{head: "head-sha"}, StateDir: stateDir})
	cfg := &config.Config{
		StacksBaseDir: baseDir,
		Stacks:        []config.Stack{{Name: "alpha"}, {Name: "beta"}},
	}

	d.DeployAllStacks(context.Background(), cfg)

	if !betaReached {
		t.Fatal("beta's up never ran, so the mid-run check never happened")
	}
	if _, err := os.Stat(filepath.Join(stateDir, stateFileName)); err != nil {
		t.Errorf("the bootstrap run must still save at its end: %v", err)
	}
}

func stateSaveErrors(t *testing.T) float64 {
	t.Helper()
	var m dto.Metric
	if err := metrics.StateSaveErrors.Write(&m); err != nil {
		t.Fatalf("read counter: %v", err)
	}
	return m.GetCounter().GetValue()
}

func TestSaveDeployState_CountsAFailedWrite(t *testing.T) {
	// A file where the state dir should be makes every write fail.
	stateDir := filepath.Join(t.TempDir(), "state")
	if err := os.WriteFile(stateDir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	before := stateSaveErrors(t)

	if err := saveDeployState(stateDir, newEmptyState()); !errors.Is(err, syscall.ENOTDIR) {
		t.Fatalf("err = %v, want syscall.ENOTDIR", err)
	}
	state := newEmptyState()
	cp := newStateCheckpoint(stateDir, state)
	state.Stacks["web"] = stackFileHashes{"f": "h"}
	if err := cp.save(state); !errors.Is(err, syscall.ENOTDIR) {
		t.Fatalf("err = %v, want syscall.ENOTDIR", err)
	}

	if got := stateSaveErrors(t) - before; got != 2 {
		t.Errorf("state save errors counted = %v, want 2", got)
	}
}

func TestSaveDeployState_DoesNotCountASuccessfulWrite(t *testing.T) {
	before := stateSaveErrors(t)
	if err := saveDeployState(t.TempDir(), newEmptyState()); err != nil {
		t.Fatal(err)
	}
	if got := stateSaveErrors(t) - before; got != 0 {
		t.Errorf("state save errors counted = %v, want 0", got)
	}
}

func writeRawState(t *testing.T, dir, body string) string {
	t.Helper()
	path := filepath.Join(dir, stateFileName)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadState_RefusesANewerVersion(t *testing.T) {
	dir := t.TempDir()
	writeRawState(t, dir, "version: 99\nlast_deployed_commit: abc\n")

	_, err := loadPersistedDeployState(dir, "/repo")
	if !errors.Is(err, ErrStateIncompatible) {
		t.Fatalf("err = %v, want ErrStateIncompatible", err)
	}
	if !strings.Contains(err.Error(), "version 99") {
		t.Errorf("error should name the file's version, got %v", err)
	}
}

func TestLoadState_RefusesUnknownFieldsInsteadOfDroppingThem(t *testing.T) {
	dir := t.TempDir()
	writeRawState(t, dir, "version: 1\nfuture_field: x\nstacks: {}\n")

	_, err := loadPersistedDeployState(dir, "/repo")
	if !errors.Is(err, ErrStateIncompatible) {
		t.Fatalf("err = %v, want ErrStateIncompatible", err)
	}
	if !strings.Contains(err.Error(), "future_field") {
		t.Errorf("error should name the unknown key, got %v", err)
	}
}

func TestLoadState_UnparseableFileReadsAsEmpty(t *testing.T) {
	dir := t.TempDir()
	writeRawState(t, dir, "stacks: [unclosed\n\t{{{")

	state, err := loadPersistedDeployState(dir, "/repo")
	if err != nil {
		t.Fatalf("a corrupt file is the redeploy-everything fallback, got %v", err)
	}
	if !state.isEmpty() {
		t.Errorf("state = %+v, want empty", state)
	}
}

func TestLoadState_MigratesVersionZeroWithoutAFleetRedeploy(t *testing.T) {
	dir := t.TempDir()
	writeRawState(t, dir, `last_deployed_commit: abc
stacks:
  web:
    /repo/stacks/web/docker-compose.yml: h1
    /run/secrets/web.env: h2
`)

	state, err := loadPersistedDeployState(dir, "/repo")
	if err != nil {
		t.Fatal(err)
	}
	want := stackFileHashes{"/repo/stacks/web/docker-compose.yml": "h1", "/run/secrets/web.env": "h2"}
	if got := state.hashesFor("web"); !maps.Equal(got, want) {
		t.Errorf("hashes = %v, want %v", got, want)
	}
	if state.Version != stateVersion {
		t.Errorf("version = %d, want %d", state.Version, stateVersion)
	}
}

func TestSaveState_StoresRepoRelativeKeysAndVersion(t *testing.T) {
	dir := t.TempDir()
	state := emptyStateFor("/repo")
	state.Stacks["web"] = stackFileHashes{
		"/repo/stacks/web/docker-compose.yml": "h1",
		"/run/secrets/web.env":                "h2",
	}
	state.Stacks[NixosStateKey] = stackFileHashes{"/repo/flake.nix": "h3", nixos.SystemDrvKey: "drv"}
	if err := saveDeployState(dir, state); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(filepath.Join(dir, stateFileName))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"version: 6", "stacks/web/docker-compose.yml: h1", "/run/secrets/web.env: h2", "flake.nix: h3", "'" + nixos.SystemDrvKey + "': drv"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("state file lacks %q:\n%s", want, raw)
		}
	}
	if strings.Contains(string(raw), "/repo/") {
		t.Errorf("repo-internal keys must be stored relative:\n%s", raw)
	}
	if !maps.Equal(state.Stacks["web"], stackFileHashes{"/repo/stacks/web/docker-compose.yml": "h1", "/run/secrets/web.env": "h2"}) {
		t.Error("saving must not rewrite the in-memory keys")
	}
}

func TestLoadState_MovedRepoDirKeepsEveryStackUnchanged(t *testing.T) {
	dir := t.TempDir()
	old := emptyStateFor("/old/repo")
	old.LastDeployedCommit = "abc"
	old.Stacks["web"] = stackFileHashes{"/old/repo/stacks/web/docker-compose.yml": "h1", "/run/secrets/web.env": "h2"}
	old.Stacks[NixosStateKey] = stackFileHashes{"/old/repo/flake.nix": "h3", nixos.SystemDrvKey: "drv"}
	if err := saveDeployState(dir, old); err != nil {
		t.Fatal(err)
	}

	moved, err := loadPersistedDeployState(dir, "/new/repo")
	if err != nil {
		t.Fatal(err)
	}
	current := stackFileHashes{"/new/repo/stacks/web/docker-compose.yml": "h1", "/run/secrets/web.env": "h2"}
	if changed := changedFiles(current, moved.hashesFor("web")); len(changed) != 0 {
		t.Errorf("a moved repo_dir marked %v changed", changed)
	}
	nix := moved.hashesFor(NixosStateKey)
	if nix["/new/repo/flake.nix"] != "h3" || nix[nixos.SystemDrvKey] != "drv" {
		t.Errorf("nixos hashes = %v, want flake.nix re-anchored and the derivation key untouched", nix)
	}
}

func TestDeployAllStacks_NewerStateVersionDeploysNothingAndKeepsTheFile(t *testing.T) {
	baseDir := t.TempDir()
	stateDir := t.TempDir()
	makeStacks(t, baseDir, "alpha")
	body := "version: 99\nlast_deployed_commit: abc\n"
	path := writeRawState(t, stateDir, body)

	runner := &recordingRunner{}
	var evts []events.DeployEvent
	d := New(Config{Runner: runner, CommitReader: &fakeCommitReader{head: "head-sha"}, StateDir: stateDir, EventSink: func(e events.DeployEvent) { evts = append(evts, e) }})
	cfg := &config.Config{StacksBaseDir: baseDir, Stacks: []config.Stack{{Name: "alpha"}}}
	d.DeployAllStacks(context.Background(), cfg)
	d.DeployAllStacks(context.Background(), cfg)

	var refusals int
	for _, e := range evts {
		if e.Stack == ConfigStateKey && e.Status == events.StatusFailed && strings.Contains(e.Error, "version 99") {
			refusals++
		}
	}
	if refusals != 1 {
		t.Errorf("refusal reported %d times over two runs, want once as a _config failure: %+v", refusals, evts)
	}
	if len(runner.calls) != 0 {
		t.Errorf("a refused state must deploy nothing, ran %v", runner.calls)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != body {
		t.Errorf("the newer state file was overwritten:\n%s", after)
	}
}

// unreadableStates put something at path that os.ReadFile fails on for every uid, root included.
var unreadableStates = map[string]struct {
	create  func(path string) error
	mode    os.FileMode
	wantErr error
}{
	"a directory":      {func(path string) error { return os.Mkdir(path, 0o750) }, os.ModeDir, syscall.EISDIR},
	"a link to itself": {func(path string) error { return os.Symlink(stateFileName, path) }, os.ModeSymlink, syscall.ELOOP},
}

func TestDeployAllStacks_UnreadableStateDeploysNothingAndKeepsTheFile(t *testing.T) {
	for name, tc := range unreadableStates {
		t.Run(name, func(t *testing.T) {
			baseDir, stateDir := t.TempDir(), t.TempDir()
			makeStacks(t, baseDir, "alpha")
			path := filepath.Join(stateDir, stateFileName)
			if err := tc.create(path); err != nil {
				t.Fatal(err)
			}

			runner := &recordingRunner{}
			var failures []string
			d := New(Config{Runner: runner, CommitReader: &fakeCommitReader{head: "c1"}, StateDir: stateDir, EventSink: func(e events.DeployEvent) {
				if e.Stack == ConfigStateKey && e.Status == events.StatusFailed {
					failures = append(failures, e.Error)
				}
			}})
			cfg := &config.Config{StacksBaseDir: baseDir, Stacks: []config.Stack{{Name: "alpha"}}}
			d.DeployAllStacks(context.Background(), cfg)
			d.DeployAllStacks(context.Background(), cfg)

			if len(runner.calls) != 0 {
				t.Errorf("an unreadable state must deploy nothing, ran %v", runner.calls)
			}
			if len(failures) != 1 || !strings.Contains(failures[0], path) || !strings.Contains(failures[0], tc.wantErr.Error()) {
				t.Errorf("_config failures over two runs = %q, want one naming %s and %q", failures, path, tc.wantErr)
			}
			assertLastRun(t, d, RunResult{Head: "c1", AbortedBy: ConfigStateKey})
			info, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Type() != tc.mode {
				t.Errorf("the run replaced the unreadable state: type = %v, want %v", info.Mode().Type(), tc.mode)
			}

			// Readable again: the next run deploys and the failure ends.
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			d.DeployAllStacks(context.Background(), cfg)
			if len(runner.calls) == 0 {
				t.Error("nothing deployed once the state could be read")
			}
			if got := d.StandingFailures(); len(got) != 0 {
				t.Errorf("standing failures = %v, want none once the state could be read", got)
			}
		})
	}
}

func TestLoadState_RefusesReadableYAMLOfTheWrongShape(t *testing.T) {
	for name, body := range map[string]string{
		"version is a string": "version: abc\nstacks: {}\n",
		"top-level scalar":    "just a string\n",
		"top-level list":      "- a\n- b\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeRawState(t, dir, body)

			_, err := loadPersistedDeployState(dir, "/repo")
			if !errors.Is(err, ErrStateIncompatible) {
				t.Fatalf("err = %v, want ErrStateIncompatible", err)
			}
		})
	}
}

// A hold older than version 2 cannot say whether its restore was skipped; only a failed one after start is read as skipped.
func TestLoadState_MigratesOlderFailedHoldsToUnrestored(t *testing.T) {
	const holds = `held:
  left: {fingerprint: a, since: 2026-12-01T00:00:00Z, status: failed}
  before-start: {fingerprint: b, since: 2026-12-01T00:00:00Z, status: failed, attempts: 3}
  rolled-back: {fingerprint: c, since: 2026-12-01T00:00:00Z, status: rolled_back}
stacks: {}
`
	for name, versionLine := range map[string]string{"no version field": "", "version 1": "version: 1\n"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeRawState(t, dir, versionLine+holds)

			state, err := loadPersistedDeployState(dir, "")
			if err != nil {
				t.Fatal(err)
			}
			if want := map[string]bool{"left": true}; !maps.Equal(state.Unrestored, want) {
				t.Errorf("unrestored = %v, want %v", state.Unrestored, want)
			}
		})
	}
}

func TestLoadState_MigratesTheVersionAHoldLeftRunning(t *testing.T) {
	dir := t.TempDir()
	writeRawState(t, dir, `version: 2
last_deployed_commit: base
stacks:
  kept: {a: h}
  failed: {a: h}
  unhealthy: {a: h}
  rolled: {a: h}
  prestart: {a: h}
  unknown: {a: h}
held:
  kept: {fingerprint: f, status: failed, commit: new}
  failed: {fingerprint: f, status: failed, commit: new}
  unhealthy: {fingerprint: f, status: rolled_back_unhealthy, commit: new}
  rolled: {fingerprint: f, status: rolled_back, commit: new}
  prestart: {fingerprint: f, status: failed, commit: new, attempts: 1}
  unknown: {fingerprint: f, status: failed}
unrestored: {kept: true}
`)

	state, err := loadPersistedDeployState(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{"kept": {"new"}, "failed": {"base", "new"}, "unhealthy": {"base", "new"}}
	if !reflect.DeepEqual(state.PossiblyRunning, want) {
		t.Errorf("possibly_running = %v, want %v", state.PossiblyRunning, want)
	}
}

func TestForgetStack_DropsPossiblyRunning(t *testing.T) {
	state := newEmptyState()
	state.upSucceeded("web", "a")
	state.upSucceeded("db", "b")

	state.forgetStack("web")

	if want := map[string][]string{"db": {"b"}}; !reflect.DeepEqual(state.PossiblyRunning, want) {
		t.Errorf("possibly_running = %v, want only the remaining stack %v", state.PossiblyRunning, want)
	}
}

// Version 4 and 5 files hold older forms of fingerprint; each must survive, and the unchanged stack stays untouched.
func TestDeployAllStacks_MigratesAnOlderFileWithoutADeployOrALostHold(t *testing.T) {
	retryAt := time.Date(2026, 10, 7, 4, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name    string
		version int
		mark    string
		hold    heldChange
	}{
		{"version 4, unmarked hold", 4, "", rolledBackHold()},
		{"version 4, backoff", 4, "", heldChange{Status: events.StatusFailed, Attempts: 2, RetryAt: retryAt}},
		{"version 5, hold not converted yet", 5, "", rolledBackHold()},
		{"version 5, hold over first documents", 5, "inputs2:", rolledBackHold()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			held := newHeldEnv(t, config.Stack{Name: "signal"}, config.Stack{Name: "db"})
			env := &upgradeEnv{heldEnv: held, dir: filepath.Dir(held.composePath)}
			signalHash, err := hashFile(context.Background(), env.composePath)
			if err != nil {
				t.Fatal(err)
			}
			dbHash, err := hashFile(context.Background(), filepath.Join(env.cfg.StacksBaseDir, "db", "docker-compose.yml"))
			if err != nil {
				t.Fatal(err)
			}
			want := tc.hold
			want.Fingerprint = holdInputsMark + stackFileHashes{env.composePath: signalHash}.fingerprint()
			want.Since = env.clock

			stored := want
			stored.Fingerprint = tc.mark + strings.TrimPrefix(want.Fingerprint, holdInputsMark)
			holdYAML, err := yaml.Marshal(map[string]map[string]heldChange{"held": {"signal": stored}})
			if err != nil {
				t.Fatal(err)
			}
			path := writeRawState(t, env.stateDir, fmt.Sprintf("version: %d\n", tc.version)+`last_deployed_commit: old-sha
stacks:
  signal: {signal/docker-compose.yml: hash-of-v1}
  db: {db/docker-compose.yml: `+dbHash+`}
`+string(holdYAML))
			env.restart()

			env.expect("first run on the older file", true)

			if !slices.ContainsFunc(env.emitted, func(e events.DeployEvent) bool {
				return e.Stack == "db" && e.Status == events.StatusSkipped
			}) {
				t.Errorf("events = %+v, want the unchanged stack skipped", env.emitted)
			}
			if i := slices.IndexFunc(env.runner.calls, func(c runCall) bool { return isDeployUp(c.args) }); i >= 0 {
				t.Errorf("the migration deployed: %v", env.runner.calls[i])
			}
			if got := env.state().Held; !reflect.DeepEqual(got, map[string]heldChange{"signal": want}) {
				t.Errorf("held = %+v, want signal: %+v", got, want)
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(string(raw), "version: 6\n") {
				t.Errorf("state file does not start with version 6, which an older skipper refuses:\n%s", raw)
			}
		})
	}
}
