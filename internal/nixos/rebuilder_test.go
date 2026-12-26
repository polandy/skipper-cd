package nixos

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/regularfile"
)

// fakeUnitRunner scripts the unit lifecycle: active for activePolls state reads, then ended failed or inactive.
type fakeUnitRunner struct {
	calls       []runCall
	failStart   bool // make the systemd-run start fail
	activePolls int  // how many state reads report "active" before the unit ends
	unitFailed  bool // the unit ends failed instead of inactive
	activeSeen  int
	onCall      func(name string, args []string)
	endState    string // overrides the ended unit's state read, e.g. a different Result
	stateErr    error  // fails every state read

	unitShow    string // `systemctl show` stdout for the ended unit
	journal     string // `journalctl` stdout for the unit's invocation
	outputErr   error  // fails every output read
	outputCalls []runCall

	record string // what the unit's ExecStopPost writes on start; empty means "ran to its end", "-" writes nothing
}

type runCall struct {
	dir  string
	name string
	args []string
}

func (r *fakeUnitRunner) Run(_ context.Context, dir string, _ []string, name string, args ...string) error {
	r.calls = append(r.calls, runCall{dir: dir, name: name, args: args})
	if r.onCall != nil {
		r.onCall(name, args)
	}
	if name == "systemd-run" && r.failStart {
		return errors.New("simulated systemd-run start failure")
	}
	for _, a := range args {
		if path, ok := strings.CutPrefix(a, "--setenv=SKIPPER_REBUILD_RESULT="); ok && r.record != "-" {
			record := r.record
			if record == "" {
				record = "success exited 0 id"
			}
			return os.WriteFile(path, []byte(record+"\n"), 0o600)
		}
	}
	return nil // reset-failed and anything else succeed silently
}

// Output serves a failed unit's properties and journal.
func (r *fakeUnitRunner) Output(_ context.Context, dir string, name string, args ...string) ([]byte, error) {
	if slices.Contains(args, "ActiveState") {
		return r.readState(name, args)
	}
	r.outputCalls = append(r.outputCalls, runCall{dir: dir, name: name, args: args})
	if r.outputErr != nil {
		return nil, r.outputErr
	}
	switch name {
	case "systemctl":
		return []byte(r.unitShow), nil
	case "journalctl":
		return []byte(r.journal), nil
	}
	return nil, errors.New("unexpected output command " + name)
}

// readState serves the unit-state poll and records it as a call.
func (r *fakeUnitRunner) readState(name string, args []string) ([]byte, error) {
	r.calls = append(r.calls, runCall{name: name, args: args})
	if r.onCall != nil {
		r.onCall(name, args)
	}
	if r.stateErr != nil {
		return nil, r.stateErr
	}
	r.activeSeen++
	switch {
	case r.activeSeen <= r.activePolls:
		return []byte("ActiveState=active\nResult=success\n"), nil
	case r.endState != "":
		return []byte(r.endState), nil
	case r.unitFailed:
		return []byte("ActiveState=failed\nResult=exit-code\n"), nil
	}
	return []byte("ActiveState=inactive\nResult=success\n"), nil
}

// callNames returns the command names in call order, for asserting sequence.
func (r *fakeUnitRunner) hasCall(name string, argMatch string) bool {
	return slices.ContainsFunc(r.calls, func(c runCall) bool {
		return c.name == name && (argMatch == "" || slices.Contains(c.args, argMatch))
	})
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("failed to write file %s: %v", path, err)
	}
}

// --- HashFiles tests ---

func TestHashFiles_FindsNixAndFlakeLock(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "flake.nix"), "{ }")
	writeFile(t, filepath.Join(dir, "flake.lock"), "{}")
	if err := os.MkdirAll(filepath.Join(dir, "modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "modules", "service.nix"), "{ }")

	hashes, err := HashFiles(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(hashes) != 3 {
		t.Fatalf("expected 3 hashed files, got %d: %v", len(hashes), hashes)
	}
	for _, name := range []string{"flake.nix", "flake.lock", "modules/service.nix"} {
		if hashes[filepath.Join(dir, name)] == "" {
			t.Errorf("expected hash for %s", name)
		}
	}
}

func TestHashFiles_IgnoresNonNixFiles(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "README.md"), "# readme")
	writeFile(t, filepath.Join(dir, "docker-compose.yml"), "services: {}")
	writeFile(t, filepath.Join(dir, "flake.nix"), "{ }")

	hashes, err := HashFiles(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(hashes) != 1 {
		t.Errorf("expected 1 hashed file (flake.nix only), got %d: %v", len(hashes), hashes)
	}
}

func TestHashFiles_FailsOnANixFileThatIsNotRegular(t *testing.T) {
	dir := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(dir, "trap.nix"), 0o644); err != nil {
		t.Skipf("no FIFO support: %v", err)
	}

	_, err := HashFiles(dir)

	if !errors.Is(err, regularfile.ErrNotRegular) {
		t.Fatalf("expected ErrNotRegular instead of a hang or a hash, got %v", err)
	}
}

func TestHashFiles_SkipsGitDirectory(t *testing.T) {
	dir := t.TempDir()
	gitDir := filepath.Join(dir, ".git")
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(gitDir, "config.nix"), "{ }")
	writeFile(t, filepath.Join(dir, "flake.nix"), "{ }")

	hashes, err := HashFiles(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(hashes) != 1 {
		t.Errorf("expected 1 hashed file, got %d: %v", len(hashes), hashes)
	}
	if hashes[filepath.Join(gitDir, "config.nix")] != "" {
		t.Error("expected .git/config.nix to be skipped")
	}
}

// --- Rebuild tests ---

// findCall returns the first recorded call for a command name.
func findCall(t *testing.T, r *fakeUnitRunner, name string) runCall {
	t.Helper()
	for _, c := range r.calls {
		if c.name == name {
			return c
		}
	}
	t.Fatalf("no %s call recorded; calls=%v", name, r.calls)
	return runCall{}
}

func TestRebuild_StartsFireAndForgetTransientUnitThenReportsSuccess(t *testing.T) {
	dir := t.TempDir()
	runner := &fakeUnitRunner{activePolls: 2} // active for two probes, then success
	r := New(runner, runner)
	r.pollInterval = 0 // no real sleeping in tests

	if err := r.Rebuild(context.Background(), dir, ".#host-a", time.Hour, resultPath(t)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// A stale failed unit is cleared before starting so the fixed name is reusable.
	if !runner.hasCall("systemctl", "reset-failed") {
		t.Errorf("expected a systemctl reset-failed call, got calls=%v", runner.calls)
	}

	c := findCall(t, runner, "systemd-run")
	// --wait/--pipe would deadlock the self-restart; --collect would hide a failed unit (ADR-0014).
	for _, forbidden := range []string{"--wait", "--pipe", "--collect"} {
		if slices.Contains(c.args, forbidden) {
			t.Errorf("did not expect %q in fire-and-forget args, got %v", forbidden, c.args)
		}
	}
	for _, want := range []string{"--unit=skipper-nixos-rebuild", "--same-dir"} {
		if !slices.Contains(c.args, want) {
			t.Errorf("expected %q in args, got %v", want, c.args)
		}
	}
	if !slices.ContainsFunc(c.args, func(a string) bool { return strings.HasPrefix(a, "--setenv=PATH=") }) {
		t.Errorf("expected PATH to be propagated, got args=%v", c.args)
	}
	wantTail := []string{"nixos-rebuild", "switch", "--flake", ".#host-a"}
	if len(c.args) < len(wantTail) || !slices.Equal(c.args[len(c.args)-len(wantTail):], wantTail) {
		t.Errorf("expected args to end with %v, got %v", wantTail, c.args)
	}
	if c.dir != dir {
		t.Errorf("expected dir %s, got %s", dir, c.dir)
	}
	// It actually polled the unit before returning success.
	if !runner.hasCall("systemctl", "ActiveState") {
		t.Errorf("expected unit state polling, got calls=%v", runner.calls)
	}
}

func TestRebuild_ReturnsErrorWhenUnitFails(t *testing.T) {
	runner := &fakeUnitRunner{activePolls: 1, unitFailed: true}
	r := New(runner, runner)
	r.pollInterval = 0

	err := r.Rebuild(context.Background(), t.TempDir(), ".#host-a", time.Hour, resultPath(t))
	if err == nil || !strings.Contains(err.Error(), "nixos-rebuild switch failed") {
		t.Fatalf("err = %v, want it to contain %q", err, "nixos-rebuild switch failed")
	}
	if !runner.hasCall("systemctl", "ActiveState") {
		t.Errorf("expected a unit state read, got calls=%v", runner.calls)
	}
}

func TestRebuild_ReturnsErrorWhenStartFails(t *testing.T) {
	runner := &fakeUnitRunner{failStart: true}
	r := New(runner, runner)
	r.pollInterval = 0

	err := r.Rebuild(context.Background(), t.TempDir(), ".#host-a", time.Hour, resultPath(t))

	if !errors.Is(err, ErrNotStarted) {
		t.Fatalf("err = %v, want ErrNotStarted", err)
	}
	if !strings.Contains(err.Error(), "simulated systemd-run start failure") {
		t.Errorf("error %q should name the cause", err)
	}
}

// systemd enforces the timeout, so it holds while skipper restarts during the switch.
func TestRebuild_BoundsTheUnitRuntime(t *testing.T) {
	runner := &fakeUnitRunner{}
	r := New(runner, runner)
	r.pollInterval = 0

	if err := r.Rebuild(context.Background(), t.TempDir(), ".#host-a", 90*time.Minute, resultPath(t)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	c := findCall(t, runner, "systemd-run")
	if !slices.Contains(c.args, "--property=RuntimeMaxSec=5400") {
		t.Errorf("expected --property=RuntimeMaxSec=5400 in args, got %v", c.args)
	}
	if i := slices.Index(c.args, "nixos-rebuild"); i < slices.Index(c.args, "--property=RuntimeMaxSec=5400") {
		t.Errorf("the property must precede the command, got %v", c.args)
	}
}

func TestRebuild_FailureNamesTheTimeoutKey(t *testing.T) {
	runner := &fakeUnitRunner{activePolls: 1, unitFailed: true}
	r := New(runner, runner)
	r.pollInterval = 0

	err := r.Rebuild(context.Background(), t.TempDir(), ".#host-a", time.Hour, resultPath(t))
	if err == nil {
		t.Fatal("expected error when the rebuild unit ends failed")
	}
	for _, want := range []string{"journalctl -u skipper-nixos-rebuild.service", "nixos_rebuild.timeout_seconds", "3600"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q should name %s", err, want)
		}
	}
}

// switchJournal is the tail of a switch that activated with failed units (exit 4).
const switchJournal = `restarting the following units: nginx.service
warning: the following units failed: docker-compose-nextcloud.service, nextcloud-oidc-provider.service
× nextcloud-oidc-provider.service - OIDC provider
switching to system configuration /nix/store/abc-nixos-system failed (status 4)
`

func TestRebuild_ExitStatusFourReportsTheFailedUnits(t *testing.T) {
	runner := &fakeUnitRunner{
		activePolls: 1, unitFailed: true,
		unitShow: "ExecMainCode=1\nExecMainStatus=4\nInvocationID=0f3e\n",
		journal:  switchJournal,
	}
	r := New(runner, runner)
	r.pollInterval = 0

	err := r.Rebuild(context.Background(), t.TempDir(), ".#host-a", time.Hour, resultPath(t))

	var unitsFailed *UnitsFailedError
	if !errors.As(err, &unitsFailed) || !errors.Is(err, ErrActivatedUnitsFailed) {
		t.Fatalf("expected ErrActivatedUnitsFailed, got %v", err)
	}
	wantUnits := []string{"docker-compose-nextcloud.service", "nextcloud-oidc-provider.service"}
	if !slices.Equal(unitsFailed.Units, wantUnits) {
		t.Errorf("units = %v, want %v", unitsFailed.Units, wantUnits)
	}
	for _, want := range append(wantUnits, "activated", "journalctl -u skipper-nixos-rebuild.service") {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q should name %s", err, want)
		}
	}
	// The journal read is scoped to this run's invocation, not older runs of the reused unit name.
	if !slices.ContainsFunc(runner.outputCalls, func(c runCall) bool {
		return c.name == "journalctl" && slices.Contains(c.args, "_SYSTEMD_INVOCATION_ID=0f3e")
	}) {
		t.Errorf("expected a journalctl read of invocation 0f3e, got %v", runner.outputCalls)
	}
}

func TestRebuild_ExitStatusFourWithoutAUnitListStillMeansActivated(t *testing.T) {
	runner := &fakeUnitRunner{activePolls: 1, unitFailed: true, unitShow: "ExecMainCode=1\nExecMainStatus=4\nInvocationID=\n"}
	r := New(runner, runner)
	r.pollInterval = 0

	err := r.Rebuild(context.Background(), t.TempDir(), ".#host-a", time.Hour, resultPath(t))

	if !errors.Is(err, ErrActivatedUnitsFailed) {
		t.Fatalf("expected ErrActivatedUnitsFailed, got %v", err)
	}
	if !strings.Contains(err.Error(), "some units failed") {
		t.Errorf("error %q should say that some units failed", err)
	}
}

func TestRebuild_OtherExitStatusesStayARebuildFailure(t *testing.T) {
	for name, show := range map[string]string{
		"activation script failed": "ExecMainStatus=2\nInvocationID=0f3e\n",
		"build failed":             "ExecMainStatus=1\nInvocationID=0f3e\n",
		"killed by the timeout":    "ExecMainStatus=15\nInvocationID=0f3e\n",
		"status unreadable":        "",
		"killed by SIGILL":         "ExecMainCode=2\nExecMainStatus=4\nInvocationID=0f3e\n",
		"dumped on SIGILL":         "ExecMainCode=3\nExecMainStatus=4\nInvocationID=0f3e\n",
	} {
		t.Run(name, func(t *testing.T) {
			runner := &fakeUnitRunner{activePolls: 1, unitFailed: true, unitShow: show, journal: switchJournal}
			r := New(runner, runner)
			r.pollInterval = 0

			err := r.Rebuild(context.Background(), t.TempDir(), ".#host-a", time.Hour, resultPath(t))

			if err == nil || !strings.Contains(err.Error(), "nixos-rebuild switch failed") || errors.Is(err, ErrActivatedUnitsFailed) {
				t.Fatalf("expected a plain rebuild failure, got %v", err)
			}
			// Positive signal: the status was read before it was ruled out.
			if !slices.ContainsFunc(runner.outputCalls, func(c runCall) bool { return c.name == "systemctl" && slices.Contains(c.args, "show") }) {
				t.Errorf("expected a systemctl show read, got %v", runner.outputCalls)
			}
		})
	}
}

func TestRebuild_UnreadableUnitStatusStaysARebuildFailure(t *testing.T) {
	runner := &fakeUnitRunner{activePolls: 1, unitFailed: true, unitShow: "ExecMainCode=1\nExecMainStatus=4\n", outputErr: errors.New("systemctl show failed")}
	r := New(runner, runner)
	r.pollInterval = 0

	err := r.Rebuild(context.Background(), t.TempDir(), ".#host-a", time.Hour, resultPath(t))

	if err == nil || !strings.Contains(err.Error(), "nixos-rebuild switch failed") || errors.Is(err, ErrActivatedUnitsFailed) {
		t.Fatalf("expected a plain rebuild failure, got %v", err)
	}
	if len(runner.outputCalls) != 1 {
		t.Errorf("expected exactly the status read, got %v", runner.outputCalls)
	}
}

func TestRebuild_WithoutAnOutputterTheUnitStateCannotBeRead(t *testing.T) {
	runner := &fakeUnitRunner{}
	r := New(runner, nil)
	r.pollInterval = 0

	err := r.Rebuild(context.Background(), t.TempDir(), ".#host-a", time.Hour, resultPath(t))

	if err == nil || !strings.Contains(err.Error(), "no output-capturing runner") {
		t.Fatalf("expected the missing outputter named, got %v", err)
	}
}

func TestRebuild_UnitStateReadsDecideTheOutcome(t *testing.T) {
	for name, tc := range map[string]struct {
		endState string
		wantErr  string
	}{
		"inactive with success":            {endState: "ActiveState=inactive\nResult=success\n"},
		"inactive after a timeout":         {endState: "ActiveState=inactive\nResult=timeout\n", wantErr: "nixos-rebuild switch failed"},
		"inactive after a signal":          {endState: "ActiveState=inactive\nResult=signal\n", wantErr: "nixos-rebuild switch failed"},
		"failed":                           {endState: "ActiveState=failed\nResult=exit-code\n", wantErr: "nixos-rebuild switch failed"},
		"failed without a result":          {endState: "ActiveState=failed\n", wantErr: "nixos-rebuild switch failed"},
		"inactive without a result (gc'd)": {endState: "ActiveState=inactive\n"},
	} {
		t.Run(name, func(t *testing.T) {
			runner := &fakeUnitRunner{activePolls: 1, endState: tc.endState}
			r := New(runner, runner)
			r.pollInterval = 0

			err := r.Rebuild(context.Background(), t.TempDir(), ".#host-a", time.Hour, resultPath(t))

			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.wantErr)
			}
		})
	}
}

func TestRebuild_KeepsWaitingWhileTheUnitIsActivatingOrStopping(t *testing.T) {
	states := []string{"activating", "active", "reloading", "deactivating"}
	runner := &fakeUnitRunner{}
	reads := 0
	out := &stateSequence{fakeUnitRunner: runner, states: states, reads: &reads}
	r := New(out, out)
	r.pollInterval = 0

	if err := r.Rebuild(context.Background(), t.TempDir(), ".#host-a", time.Hour, resultPath(t)); err != nil {
		t.Fatalf("expected success once the unit ended inactive, got %v", err)
	}
	if reads != len(states)+1 {
		t.Errorf("state reads = %d, want %d (every transitional state waited out)", reads, len(states)+1)
	}
}

// stateSequence serves the listed ActiveStates in order, then the unit ended inactive.
type stateSequence struct {
	*fakeUnitRunner
	states []string
	reads  *int
}

func (s *stateSequence) Output(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	if !slices.Contains(args, "ActiveState") {
		return s.fakeUnitRunner.Output(ctx, dir, name, args...)
	}
	i := *s.reads
	*s.reads++
	if i < len(s.states) {
		return []byte("ActiveState=" + s.states[i] + "\nResult=success\n"), nil
	}
	return []byte("ActiveState=inactive\nResult=success\n"), nil
}

func TestRebuild_AToleratedBlipInTheStateReadDoesNotFailTheRebuild(t *testing.T) {
	runner := &fakeUnitRunner{}
	flaky := &flakyState{fakeUnitRunner: runner, failures: maxUnreadablePolls - 1}
	r := New(flaky, flaky)
	r.pollInterval = 0

	if err := r.Rebuild(context.Background(), t.TempDir(), ".#host-a", time.Hour, resultPath(t)); err != nil {
		t.Fatalf("expected success after a few unreadable polls, got %v", err)
	}
}

type flakyState struct {
	*fakeUnitRunner
	failures int
}

func (f *flakyState) Output(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	if slices.Contains(args, "ActiveState") && f.failures > 0 {
		f.failures--
		return nil, errors.New("systemctl show failed")
	}
	return f.fakeUnitRunner.Output(ctx, dir, name, args...)
}

func TestRebuild_PersistentlyUnreadableUnitStateFailsInsteadOfLookingFinished(t *testing.T) {
	runner := &fakeUnitRunner{stateErr: errors.New("systemctl show failed")}
	r := New(runner, runner)
	r.pollInterval = 0

	err := r.Rebuild(context.Background(), t.TempDir(), ".#host-a", time.Hour, resultPath(t))

	if err == nil || !strings.Contains(err.Error(), "systemctl show failed") {
		t.Fatalf("expected the read failure surfaced, got %v", err)
	}
	if runner.activeSeen != 0 || len(runner.calls) < maxUnreadablePolls {
		t.Errorf("expected %d state read attempts, got calls=%v", maxUnreadablePolls, runner.calls)
	}
}

func TestRebuild_AnAnswerWithoutActiveStateIsNotFinished(t *testing.T) {
	runner := &fakeUnitRunner{endState: "\n"}
	runner.activePolls = 0
	r := New(runner, runner)
	r.pollInterval = 0

	err := r.Rebuild(context.Background(), t.TempDir(), ".#host-a", time.Hour, resultPath(t))

	if err == nil || !strings.Contains(err.Error(), "no ActiveState") {
		t.Fatalf("expected an unreadable state error, got %v", err)
	}
}

// The unit stays active forever, so only cancellation can end the wait.
func TestRebuild_AbandonsWaitOnContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	runner := &fakeUnitRunner{activePolls: 1 << 30} // never goes inactive on its own
	runner.onCall = func(name string, args []string) {
		if slices.Contains(args, "ActiveState") {
			cancel() // simulate shutdown arriving during the rebuild
		}
	}
	r := New(runner, runner)
	r.pollInterval = 0

	err := r.Rebuild(ctx, t.TempDir(), ".#host-a", time.Hour, resultPath(t))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled (abandoned wait), got %v", err)
	}
}

// --- DiffHashes tests ---

func TestDiffHashes_NoneWhenEqual(t *testing.T) {
	hashes := map[string]string{"/repo/flake.nix": "abc"}
	if changed := DiffHashes(hashes, hashes); changed != nil {
		t.Errorf("expected no changed files, got %v", changed)
	}
}

func TestDiffHashes_DetectsChangedAndNewFiles(t *testing.T) {
	current := map[string]string{
		"/repo/flake.nix":  "new-hash",
		"/repo/flake.lock": "lock-hash",
	}
	prev := map[string]string{"/repo/flake.nix": "stale-hash"}

	changed := DiffHashes(current, prev)
	if len(changed) != 2 {
		t.Fatalf("expected 2 changed files (modified + new), got %d: %v", len(changed), changed)
	}
}

func TestDiffHashes_DetectsDeletedFiles(t *testing.T) {
	current := map[string]string{"/repo/flake.nix": "abc"}
	prev := map[string]string{"/repo/flake.nix": "abc", "/repo/hosts/old.nix": "gone", SystemDrvKey: "/nix/store/old.drv"}

	changed := DiffHashes(current, prev)

	if !reflect.DeepEqual(changed, []string{"/repo/hosts/old.nix"}) {
		t.Errorf("a deleted nix file must read as changed (and the drv key never), got %v", changed)
	}
}

func TestDiffHashes_IgnoresReservedDrvKey(t *testing.T) {
	current := map[string]string{"/repo/flake.nix": "abc", SystemDrvKey: "/nix/store/new.drv"}
	prev := map[string]string{"/repo/flake.nix": "abc", SystemDrvKey: "/nix/store/old.drv"}
	if changed := DiffHashes(current, prev); changed != nil {
		t.Errorf("the reserved derivation key must never read as a changed file, got %v", changed)
	}
}

func TestParseUnitsFailed_ReadsBackTheError(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  UnitsFailedError
	}{
		{"named", UnitsFailedError{Unit: "skipper-nixos-rebuild-1.service", Units: []string{"nginx.service", "acme-x.service"}}},
		{"unnamed", UnitsFailedError{Unit: "skipper-nixos-rebuild-1.service"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			units, ok := ParseUnitsFailed("nixos-rebuild: " + tc.err.Error())
			if !ok || !reflect.DeepEqual(units, tc.err.Units) {
				t.Fatalf("ParseUnitsFailed = %v, %v; want %v, true", units, ok, tc.err.Units)
			}
		})
	}
	if _, ok := ParseUnitsFailed("nixos-rebuild switch failed: exit status 1"); ok {
		t.Error("ParseUnitsFailed on a plain failure = true")
	}
}

func resultPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "nixos-rebuild.result")
}

func TestRebuild_JudgesAFailedUnitByResultAndExit(t *testing.T) {
	const exit4 = "ExecMainCode=1\nExecMainStatus=4\nInvocationID=0f3e\n"
	const exit143 = "ExecMainCode=1\nExecMainStatus=143\nInvocationID=0f3e\n"
	for name, tc := range map[string]struct {
		result, show string
		cutOff       bool
	}{
		"limit, exit 4":   {result: "timeout", show: exit4},
		"limit, wrapper":  {result: "timeout", show: exit143},
		"stopped by hand": {result: "exit-code", show: exit143, cutOff: true},
	} {
		t.Run(name, func(t *testing.T) {
			runner := &fakeUnitRunner{endState: "ActiveState=failed\nResult=" + tc.result + "\n", unitShow: tc.show, journal: switchJournal}
			r := New(runner, runner)
			r.pollInterval = 0

			err := r.Rebuild(context.Background(), t.TempDir(), ".#host-a", time.Hour, resultPath(t))

			if errors.Is(err, ErrActivatedUnitsFailed) {
				t.Fatalf("err = %v, must not read as applied", err)
			}
			if errors.Is(err, ErrInterrupted) != tc.cutOff {
				t.Fatalf("err = %v, want cut off = %v", err, tc.cutOff)
			}
			if !tc.cutOff && (err == nil || !strings.Contains(err.Error(), "nixos-rebuild switch failed")) {
				t.Fatalf("err = %v, want a rebuild failure", err)
			}
		})
	}
}
