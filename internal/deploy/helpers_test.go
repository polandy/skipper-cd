package deploy

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/events"
)

// recordingRunner is a fake Runner that records every command instead of executing it.
type recordingRunner struct {
	calls        []runCall
	errOnCommand string
	failFn       func(dir string, args []string) error // optional per-call failure hook, e.g. to fail one stack's up

	// onRunStart is called on entry of every Run: a seam to know the deploy goroutine holds the lock; it may block to hold the command in flight.
	onRunStart func(args []string)

	// outputFn drives Output with the zero-based call index, so a test can serve a changing snapshot; nil returns empty output.
	outputFn    func(call int, args []string) ([]byte, error)
	outputCalls []runCall

	// composeConfig answers the rolled-build check's compose config reads, kept out of outputCalls; nil: nothing rolled builds behind a profile.
	composeConfig func(args []string) ([]byte, error)
	configCalls   []runCall
}

// isRolledBuildRead tells the check's two reads from every other compose read.
func isRolledBuildRead(args []string) bool {
	at := slices.Index(args, "config")
	return at >= 0 && (slices.Contains(args[at:], "--services") || slices.Contains(args[at:], "--"))
}

type runCall struct {
	dir  string
	name string
	args []string
	env  []string
}

func (r *recordingRunner) Run(_ context.Context, dir string, env []string, name string, args ...string) error {
	if r.onRunStart != nil {
		r.onRunStart(args)
	}
	r.calls = append(r.calls, runCall{dir: dir, name: name, args: args, env: env})
	if r.errOnCommand != "" && slices.Contains(args, r.errOnCommand) {
		return fmt.Errorf("simulated error for command: %s", r.errOnCommand)
	}
	if r.failFn != nil {
		if err := r.failFn(dir, args); err != nil {
			return err
		}
	}
	if name == "systemd-run" {
		return writeRebuildResult(args, "success exited 0 fake")
	}
	return nil
}

// writeRebuildResult models the rebuild unit's ExecStopPost record.
func writeRebuildResult(args []string, result string) error {
	for _, a := range args {
		if path, ok := strings.CutPrefix(a, "--setenv=SKIPPER_REBUILD_RESULT="); ok {
			return os.WriteFile(path, []byte(result+"\n"), 0o600)
		}
	}
	return nil
}

// Output is OutputEnv with the inherited environment.
func (r *recordingRunner) Output(ctx context.Context, dir string, name string, args ...string) ([]byte, error) {
	return r.OutputEnv(ctx, dir, nil, name, args...)
}

// OutputEnv records the call with its env and returns canned stdout via outputFn.
func (r *recordingRunner) OutputEnv(_ context.Context, dir string, env []string, name string, args ...string) ([]byte, error) {
	// Model the polled rebuild unit (internal/nixos.Rebuild) as finished successfully; a failure is errOnCommand:"switch".
	if name == "systemctl" && slices.Contains(args, "ActiveState") {
		return []byte("ActiveState=inactive\nResult=success\n"), nil
	}
	if isRolledBuildRead(args) {
		r.configCalls = append(r.configCalls, runCall{dir: dir, name: name, args: args, env: env})
		switch {
		case r.composeConfig != nil:
			return r.composeConfig(args)
		case slices.Contains(args, "--services"):
			return nil, nil
		}
		return []byte(`{"services":{}}`), nil
	}
	call := len(r.outputCalls)
	r.outputCalls = append(r.outputCalls, runCall{dir: dir, name: name, args: args, env: env})
	if r.outputFn != nil {
		return r.outputFn(call, args)
	}
	return nil, nil
}

// requireComposeVar fails a compose read whose env lacks name, as compose does for a `${name:?}` reference; other calls go to next.
func requireComposeVar(r *recordingRunner, name string, next func(int, []string) ([]byte, error)) func(int, []string) ([]byte, error) {
	return func(call int, args []string) ([]byte, error) {
		if !slices.ContainsFunc(r.outputCalls[call].env, func(kv string) bool { return strings.HasPrefix(kv, name+"=") }) {
			return nil, fmt.Errorf("required variable %s is missing a value", name)
		}
		if next == nil {
			return nil, nil
		}
		return next(call, args)
	}
}

// writeEnvFile writes a KEY=VALUE env file into a temp dir and returns its path.
func writeEnvFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "stack.env")
	writeFile(t, path, content)
	return path
}

// fakeRepoSyncer implements RepoSyncer for tests.
type fakeRepoSyncer struct {
	called atomic.Int32
	err    error  // returned from every Sync call
	onSync func() // called inside every Sync, i.e. while the run holds the lock
}

func (f *fakeRepoSyncer) Sync(_ context.Context) error {
	f.called.Add(1)
	if f.onSync != nil {
		f.onSync()
	}
	return f.err
}

type fakeCommitReader struct {
	head       string // HEAD SHA; "" reads as "abc123"
	diffs      map[string]string
	commits    map[string][]events.CommitInfo // filePath -> commits touching it
	commitErr  error                          // error to return from CommitsSinceCommit
	files      map[string][]byte              // commitSHA:filePath -> content
	fileErr    error                          // error to return from FileAtCommit
	listErr    error                          // error to return from FilesAtCommit
	unheld     map[string]error               // commitSHA:filePath -> FileAtCommit's error for a link out of Git
	listUnheld map[string]error               // commitSHA -> the error for a linked directory out of Git
	linkedDirs map[string]string              // commitSHA:dir -> the directory a link in Git leads to
}

func (f *fakeCommitReader) HeadCommitSHA(_ context.Context) (string, error) {
	if f.head != "" {
		return f.head, nil
	}
	return "abc123", nil
}

func (f *fakeCommitReader) DiffSinceCommit(_ context.Context, _, filePath string) (string, error) {
	if d, ok := f.diffs[filePath]; ok {
		return d, nil
	}
	return "", nil
}

// CommitsSinceCommit returns the canned commits for the files, de-duplicated by SHA like one git log over several pathspecs.
func (f *fakeCommitReader) CommitsSinceCommit(_ context.Context, _ string, filePaths []string) ([]events.CommitInfo, error) {
	if f.commitErr != nil {
		return nil, f.commitErr
	}
	var out []events.CommitInfo
	seen := map[string]bool{}
	for _, p := range filePaths {
		for _, c := range f.commits[p] {
			if seen[c.SHA] {
				continue
			}
			seen[c.SHA] = true
			out = append(out, c)
		}
	}
	return out, nil
}

func (f *fakeCommitReader) FileAtCommit(_ context.Context, commitSHA, filePath string) ([]byte, error) {
	if f.fileErr != nil {
		return nil, f.fileErr
	}
	key := commitSHA + ":" + filePath
	if err, ok := f.unheld[key]; ok {
		return nil, err
	}
	if content, ok := f.files[key]; ok {
		return content, nil
	}
	return nil, fmt.Errorf("file not found at %s:%s", commitSHA, filePath)
}

// DirAtCommit answers with the canned link, else the directory itself.
func (f *fakeCommitReader) DirAtCommit(_ context.Context, commitSHA, dir string) (string, error) {
	if err, ok := f.listUnheld[commitSHA]; ok {
		return "", err
	}
	if target, ok := f.linkedDirs[commitSHA+":"+dir]; ok {
		return target, nil
	}
	return dir, nil
}

// FilesAtCommit lists the paths that have canned content at the commit.
func (f *fakeCommitReader) FilesAtCommit(_ context.Context, commitSHA string, filePaths []string) ([]string, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return slices.DeleteFunc(slices.Clone(filePaths), func(p string) bool {
		_, ok := f.files[commitSHA+":"+p]
		return !ok
	}), nil
}

// --- helpers ---

// newDeployerWithRunner builds a Deployer with only a runner wired; other tests call New directly.
func newDeployerWithRunner(r Runner) *Deployer {
	return New(Config{Runner: r})
}

func makeStackDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "docker-compose.yml"), composeWithImage("nginx:1.25"))
	return dir
}

func composeWithImage(image string) string {
	return fmt.Sprintf("services:\n  app:\n    image: %s\n", image)
}

// composeWithHealthcheck is composeWithImage plus a Docker healthcheck on the service.
func composeWithHealthcheck(image string) string {
	return fmt.Sprintf("services:\n  app:\n    image: %s\n    healthcheck:\n      test: [\"CMD\", \"true\"]\n", image)
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("failed to write file %s: %v", path, err)
	}
}

// isDeployUp reports the `up` of a deploy, as opposed to one of a restored compose file (rollback, heal).
func isDeployUp(args []string) bool {
	return slices.Contains(args, "up") &&
		!slices.ContainsFunc(args, func(a string) bool { return strings.Contains(a, "skipper-restored-") })
}

func assertCommandCalled(t *testing.T, calls []runCall, subcommand string) {
	t.Helper()
	for _, c := range calls {
		if slices.Contains(c.args, subcommand) {
			return
		}
	}
	t.Errorf("expected command %q to be called, but it was not", subcommand)
}

func assertCommandNotCalled(t *testing.T, calls []runCall, subcommand string) {
	t.Helper()
	for _, c := range calls {
		if slices.Contains(c.args, subcommand) {
			t.Errorf("expected command %q NOT to be called, but it was", subcommand)
			return
		}
	}
}

// boolPtr returns a pointer to b, for optional *bool config fields in tests.
func boolPtr(b bool) *bool { return &b }

// captureLogAt runs fn with the default logger writing to a buffer at level and returns the output; level and attrs are behaviour here.
func captureLogAt(t *testing.T, level slog.Level, fn func(*testing.T)) string {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: level})))
	defer slog.SetDefault(prev)
	fn(t)
	return buf.String()
}

// testSyncRetryDelay keeps the sync retry backoff off the wall clock.
const testSyncRetryDelay = time.Nanosecond

// flakyRepoSyncer fails its first failCount Sync calls and succeeds after.
type flakyRepoSyncer struct {
	called    atomic.Int32
	failCount int32
	err       error
}

func (f *flakyRepoSyncer) Sync(_ context.Context) error {
	if f.called.Add(1) <= f.failCount {
		return f.err
	}
	return nil
}

// testClock is a settable Config.Now.
type testClock struct{ t time.Time }

func newTestClock() *testClock { return &testClock{t: time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)} }

func (c *testClock) Now() time.Time { return c.t }

func (c *testClock) Advance(d time.Duration) { c.t = c.t.Add(d) }
