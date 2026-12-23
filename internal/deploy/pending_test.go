package deploy

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/autosync"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
)

// pendingEnv is stack "app" at nginx:1.25 (base commit old-sha) whose compose file moved on to nginx:1.27.
type pendingEnv struct {
	t           *testing.T
	d           *Deployer
	cfg         *config.Config
	runner      *recordingRunner
	reader      *fakeCommitReader
	autosync    *autosync.Controller
	clock       *testClock
	stateDir    string
	composePath string
}

func newPendingEnv(t *testing.T) *pendingEnv {
	t.Helper()
	baseDir := t.TempDir()
	composePath := filepath.Join(baseDir, "app", "docker-compose.yml")
	if err := os.MkdirAll(filepath.Dir(composePath), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, composePath, composeWithImage("nginx:1.27"))

	env := &pendingEnv{
		t:           t,
		runner:      &recordingRunner{},
		autosync:    autosync.NewController(off(), nil),
		clock:       newTestClock(),
		stateDir:    t.TempDir(),
		composePath: composePath,
		cfg:         &config.Config{StacksBaseDir: baseDir, Stacks: []config.Stack{{Name: "app"}}},
	}
	env.reader = &fakeCommitReader{
		diffs:   map[string]string{composePath: "-    image: nginx:1.25\n+    image: nginx:1.27\n"},
		commits: map[string][]events.CommitInfo{composePath: {{SHA: "c1"}}},
		files:   map[string][]byte{},
	}
	seed := newEmptyState()
	seed.LastDeployedCommit = "old-sha"
	seed.Stacks["app"] = stackFileHashes{composePath: "hash-of-v1"}
	seed.Images["app"] = serviceImageByName{"app": "nginx:1.25"}
	if err := saveDeployState(env.stateDir, seed); err != nil {
		t.Fatal(err)
	}
	env.d = env.newDeployer()
	return env
}

// newDeployer builds a deployer over the env; calling it again stands in for a restart.
func (env *pendingEnv) newDeployer() *Deployer {
	return New(Config{
		Runner:       env.runner,
		Outputter:    env.runner,
		CommitReader: env.reader,
		RepoDir:      env.cfg.StacksBaseDir,
		StateDir:     env.stateDir,
		Autosync:     env.autosync,
		Queue:        autosync.NewQueue(),
		Now:          env.clock.Now,
	})
}

func (env *pendingEnv) run() { env.d.DeployAllStacks(context.Background(), env.cfg) }

// record returns the stack's pending record and fails the test without one.
func pendingRecord(t *testing.T, d *Deployer, stack string) PendingChange {
	t.Helper()
	p, ok := d.CurrentPending()[stack]
	if !ok {
		t.Fatalf("CurrentPending() = %v, want a record for %s", d.CurrentPending(), stack)
	}
	return p
}

func assertNoPending(t *testing.T, d *Deployer, stack string) {
	t.Helper()
	if p, ok := d.CurrentPending()[stack]; ok {
		t.Errorf("CurrentPending()[%s] = %+v, want none", stack, p)
	}
}

const appDiffKey = "app/docker-compose.yml"

var appImageBump = []events.ServiceImageChange{{Service: "app", Old: "nginx:1.25", New: "nginx:1.27"}}

func TestPending_PausedStackKeepsItsChange(t *testing.T) {
	env := newPendingEnv(t)
	env.run()

	p := pendingRecord(t, env.d, "app")
	if p.Kind != PendingPaused || p.Commit != "c1" || p.Base != "old-sha" || !p.Since.Equal(env.clock.Now()) {
		t.Errorf("record = %+v, want paused, commit c1, base old-sha, since now", p)
	}
	if got := p.Diffs[appDiffKey]; !strings.Contains(got, "+    image: nginx:1.27") {
		t.Errorf("Diffs = %v, want the diff of %s", p.Diffs, appDiffKey)
	}
	if !slices.Equal(p.ImageChanges, appImageBump) {
		t.Errorf("ImageChanges = %+v, want %+v", p.ImageChanges, appImageBump)
	}
	if len(p.FileChanges) != 1 || p.FileChanges[0].Kind != events.ChangeKindCompose {
		t.Errorf("FileChanges = %+v, want the compose file", p.FileChanges)
	}
	if len(p.Commits) != 1 || p.Commits[0].SHA != "c1" {
		t.Errorf("Commits = %+v, want c1", p.Commits)
	}
}

func TestPending_BaseIsTheDeployedCommitAfterTwoPushes(t *testing.T) {
	env := newPendingEnv(t)
	writeFile(t, env.composePath, composeWithImage("nginx:1.26"))
	env.run()
	first := pendingRecord(t, env.d, "app")

	env.clock.Advance(time.Hour)
	env.run()
	if got := pendingRecord(t, env.d, "app"); !got.Since.Equal(first.Since) {
		t.Errorf("Since = %v for an unchanged change, want %v", got.Since, first.Since)
	}

	env.clock.Advance(time.Hour)
	env.reader.head = "c2"
	env.reader.commits[env.composePath] = []events.CommitInfo{{SHA: "c2"}, {SHA: "c1"}}
	writeFile(t, env.composePath, composeWithImage("nginx:1.27"))
	env.run()

	p := pendingRecord(t, env.d, "app")
	if p.Base != "old-sha" || p.Commit != "c2" || !p.Since.Equal(env.clock.Now()) {
		t.Errorf("record = %+v, want base old-sha, commit c2, since the second push's run %v", p, env.clock.Now())
	}
}

func TestPending_BlockedAndWaitingForADependency(t *testing.T) {
	stacks := []config.Stack{{Name: "signal"}, {Name: "app", DependsOn: []string{"signal"}}}
	for _, tc := range []struct {
		name, kind string
		setup      func(*heldEnv)
	}{
		{"failed dependency", PendingBlocked, func(env *heldEnv) { env.failStart = true }},
		{"queued dependency", PendingWaiting, func(env *heldEnv) {
			env.d.autosync = autosync.NewController(nil, map[string]*bool{"signal": off()})
			env.d.queue = autosync.NewQueue()
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newHeldEnv(t, stacks...)
			path := filepath.Join(env.cfg.StacksBaseDir, "app", "docker-compose.yml")
			env.reader.diffs = map[string]string{path: "+    image: app:2\n"}
			tc.setup(env)
			env.run("app")

			p := pendingRecord(t, env.d, "app")
			if p.Kind != tc.kind || p.Base != "old-sha" || p.Fingerprint == "" {
				t.Errorf("record = %+v, want kind %s, base old-sha and a fingerprint", p, tc.kind)
			}
			want := []events.ServiceImageChange{{Service: "app", New: "app:2"}}
			if !slices.Equal(p.ImageChanges, want) {
				t.Errorf("ImageChanges = %+v, want %+v", p.ImageChanges, want)
			}
			if p.Diffs[appDiffKey] == "" {
				t.Errorf("Diffs = %v, want the diff of %s", p.Diffs, appDiffKey)
			}
		})
	}
}

// countingReader records every git read, so a test can assert that a run made none.
type countingReader struct {
	*fakeCommitReader
	reads []string
}

func (r *countingReader) DiffSinceCommit(ctx context.Context, commit, path string) (string, error) {
	r.reads = append(r.reads, "diff "+commit+" "+path)
	return r.fakeCommitReader.DiffSinceCommit(ctx, commit, path)
}

func (r *countingReader) CommitsSinceCommit(ctx context.Context, commit string, paths []string) ([]events.CommitInfo, error) {
	r.reads = append(r.reads, "log "+commit+" "+strings.Join(paths, " "))
	return r.fakeCommitReader.CommitsSinceCommit(ctx, commit, paths)
}

func (r *countingReader) FileAtCommit(ctx context.Context, commit, path string) ([]byte, error) {
	r.reads = append(r.reads, "show "+commit+":"+path)
	return r.fakeCommitReader.FileAtCommit(ctx, commit, path)
}

func TestPending_HeldKeepsTheDiff(t *testing.T) {
	env := newHeldEnv(t)
	env.reader.diffs = map[string]string{env.composePath: "+    image: signal:2\n"}
	reader := &countingReader{fakeCommitReader: env.reader}
	env.d.commitReader = reader
	env.failStart = true
	env.run("signal")
	env.run("signal")

	p := pendingRecord(t, env.d, "signal")
	if p.Kind != PendingHeld || !strings.Contains(p.Diffs["signal/docker-compose.yml"], "+    image: signal:2") {
		t.Errorf("record = %+v, want held with the diff", p)
	}

	before := slices.Clone(reader.reads)
	if len(before) == 0 {
		t.Fatal("no git read recorded, the reader is not wired")
	}
	for range 3 {
		env.run("signal")
	}
	if !slices.Equal(reader.reads, before) {
		t.Errorf("git reads grew while held: %v", reader.reads[len(before):])
	}
	if got := pendingRecord(t, env.d, "signal"); !reflect.DeepEqual(got, p) {
		t.Errorf("record changed while held: %+v, was %+v", got, p)
	}
}

func TestPending_RetryingDuringBackoff(t *testing.T) {
	env := newHeldEnv(t)
	env.failPull = true
	env.run("signal")

	for attempt := 1; attempt < preStartHoldAfter; attempt++ {
		env.run("signal")
		if p := pendingRecord(t, env.d, "signal"); p.Kind != PendingRetrying {
			t.Errorf("after failure %d: kind %q, want %q", attempt, p.Kind, PendingRetrying)
		}
		env.advance(preStartBackoff(attempt))
		env.run("signal")
	}
	env.run("signal")
	if p := pendingRecord(t, env.d, "signal"); p.Kind != PendingHeld {
		t.Errorf("after failure %d: kind %q, want %q", preStartHoldAfter, p.Kind, PendingHeld)
	}
}

func TestPending_ClearedBySuccess(t *testing.T) {
	env := newPendingEnv(t)
	env.run()
	pendingRecord(t, env.d, "app")

	env.autosync = autosync.NewController(nil, nil)
	env.d.autosync = env.autosync
	env.run()

	assertCommandCalled(t, env.runner.calls, "up")
	assertNoPending(t, env.d, "app")
	assertNoPending(t, env.newDeployer(), "app")
}

func TestPending_ClearedByRevert(t *testing.T) {
	env := newPendingEnv(t)
	env.autosync = autosync.NewController(nil, nil)
	env.d.autosync = env.autosync
	env.run() // records the real hashes of 1.27
	env.autosync.SetGlobal(off())
	writeFile(t, env.composePath, composeWithImage("nginx:1.28"))
	env.run()
	pendingRecord(t, env.d, "app")

	writeFile(t, env.composePath, composeWithImage("nginx:1.27"))
	env.run()

	assertNoPending(t, env.d, "app")
}

func TestPending_ClearedWhenTheStackIsRemoved(t *testing.T) {
	for _, restart := range []bool{false, true} {
		env := newPendingEnv(t)
		env.run()
		pendingRecord(t, env.d, "app")
		if restart {
			// Never deployed and no longer queued: only the pending record still names it.
			if err := saveDeployState(env.stateDir, newEmptyState()); err != nil {
				t.Fatal(err)
			}
			env.d = env.newDeployer()
			pendingRecord(t, env.d, "app")
		}

		env.cfg.Stacks = nil
		env.run()

		assertNoPending(t, env.d, "app")
		assertNoPending(t, env.newDeployer(), "app")
	}
}

func TestPending_EnvFileShowsKeysOnly(t *testing.T) {
	env := newPendingEnv(t)
	envFile := filepath.Join(filepath.Dir(env.composePath), "stack.env")
	writeFile(t, envFile, "TOKEN=s3cr3t\n")
	env.cfg.Stacks[0].EnvFiles = []string{envFile}
	env.reader.diffs[envFile] = "@@ -1 +1 @@\n-TOKEN=0ld\n+TOKEN=s3cr3t\n"
	env.run()

	p := pendingRecord(t, env.d, "app")
	diff := p.Diffs["app/stack.env"]
	if !strings.Contains(diff, "TOKEN") || strings.Contains(diff, "s3cr3t") {
		t.Errorf("stored env diff = %q, want the key without its value", diff)
	}
	data, err := os.ReadFile(filepath.Join(env.stateDir, pendingFileName))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "TOKEN") || strings.Contains(string(data), "s3cr3t") {
		t.Errorf("%s = %s, want the key without its value", pendingFileName, data)
	}
}

func TestPending_SurvivesRestart(t *testing.T) {
	env := newPendingEnv(t)
	env.run()
	want := pendingRecord(t, env.d, "app")

	got := pendingRecord(t, env.newDeployer(), "app")
	if !got.Since.Equal(want.Since) {
		t.Errorf("Since = %v after restart, want %v", got.Since, want.Since)
	}
	got.Since = want.Since
	if !reflect.DeepEqual(got, want) {
		t.Errorf("record after restart = %+v, want %+v", got, want)
	}

	writeFile(t, filepath.Join(env.stateDir, pendingFileName), "stacks: [not a map\n")
	if got := env.newDeployer().CurrentPending(); len(got) != 0 {
		t.Errorf("broken file: CurrentPending() = %v, want empty", got)
	}
}

func TestPendingImageChanges(t *testing.T) {
	for _, tc := range []struct {
		name              string
		current, recorded serviceImageByName
		want              []events.ServiceImageChange
	}{
		{"changed", serviceImageByName{"app": "a:2"}, serviceImageByName{"app": "a:1"}, []events.ServiceImageChange{{Service: "app", Old: "a:1", New: "a:2"}}},
		{"added and removed in name order", serviceImageByName{"web": "w:1"}, serviceImageByName{"db": "d:1"}, []events.ServiceImageChange{{Service: "db", Old: "d:1"}, {Service: "web", New: "w:1"}}},
		{"unchanged", serviceImageByName{"app": "a:1"}, serviceImageByName{"app": "a:1"}, nil},
		{"nil current", nil, serviceImageByName{"app": "a:1"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := pendingImageChanges(tc.current, tc.recorded); !slices.Equal(got, tc.want) {
				t.Errorf("pendingImageChanges() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestPending_MissingOrBrokenFileWarnsOnce(t *testing.T) {
	for name, content := range map[string]string{"missing": "", "broken": "stacks: [not a map\n"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if content != "" {
				writeFile(t, filepath.Join(dir, pendingFileName), content)
			}
			log := captureLogAt(t, slog.LevelWarn, func(*testing.T) { New(Config{Runner: &recordingRunner{}, StateDir: dir}) })
			if got := strings.Count(log, "could not read pending changes"); got != 1 {
				t.Errorf("warned %d times, want once; log: %s", got, log)
			}
		})
	}
}

func TestPending_FailedWriteIsLoggedAsError(t *testing.T) {
	env := newPendingEnv(t)
	if err := os.Mkdir(filepath.Join(env.stateDir, pendingFileName), 0o755); err != nil {
		t.Fatal(err)
	}
	log := captureLogAt(t, slog.LevelError, func(*testing.T) { env.run() })

	pendingRecord(t, env.d, "app")
	if !strings.Contains(log, "could not save pending changes") {
		t.Errorf("log = %q, want the failed write", log)
	}

	if err := os.Remove(filepath.Join(env.stateDir, pendingFileName)); err != nil {
		t.Fatal(err)
	}
	env.run()
	pendingRecord(t, env.newDeployer(), "app")
}

func TestPending_UnchangedRecordsAreNotRewritten(t *testing.T) {
	env := newPendingEnv(t)
	env.run()
	path := filepath.Join(env.stateDir, pendingFileName)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	env.clock.Advance(time.Hour)
	env.run()

	pendingRecord(t, env.d, "app")
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("stat %s = %v, want it not written again", pendingFileName, err)
	}
}

// cancellingReader cancels the run during its first diff, as a shutdown would.
type cancellingReader struct {
	*countingReader
	cancel context.CancelFunc
}

func (r *cancellingReader) DiffSinceCommit(ctx context.Context, commit, path string) (string, error) {
	r.cancel()
	return r.countingReader.DiffSinceCommit(ctx, commit, path)
}

func TestPending_HeldReadCutShortByShutdownIsNotCached(t *testing.T) {
	env := newHeldEnv(t)
	env.failStart = true
	env.run("signal")
	env.d.clearPending("signal") // a held stack without a record, as after an upgrade
	ctx, cancel := context.WithCancel(context.Background())
	reader := &countingReader{fakeCommitReader: env.reader}
	env.d.commitReader = &cancellingReader{countingReader: reader, cancel: cancel}

	env.d.DeployAllStacks(ctx, env.cfg)

	if len(reader.reads) == 0 {
		t.Fatal("no git read recorded, the held branch was not reached")
	}
	assertNoPending(t, env.d, "signal")
}

func TestPending_FailingRunRecordsTheHoldAtOnce(t *testing.T) {
	for _, tc := range []struct {
		name, kind  string
		fail        func(*heldEnv)
		pausedFirst bool
	}{
		{"new version failed", PendingHeld, func(env *heldEnv) { env.failStart = true }, false},
		{"failed before start", PendingRetrying, func(env *heldEnv) { env.failPull = true }, false},
		{"paused before", PendingHeld, func(env *heldEnv) { env.failStart = true }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newHeldEnv(t)
			env.reader.diffs = map[string]string{env.composePath: "+    image: signal:2\n"}
			if tc.pausedFirst {
				env.d.autosync = autosync.NewController(off(), nil)
				env.run("signal")
				pendingRecord(t, env.d, "signal")
				env.d.autosync = autosync.NewController(nil, nil)
			}
			tc.fail(env)
			env.run("signal")

			p := pendingRecord(t, env.d, "signal")
			if p.Kind != tc.kind || p.Base != "old-sha" || p.Diffs["signal/docker-compose.yml"] == "" {
				t.Errorf("record = %+v, want %s with base old-sha and the diff", p, tc.kind)
			}
			want := []events.ServiceImageChange{{Service: "app", Old: "", New: "signal:2"}}
			if !slices.Equal(p.ImageChanges, want) {
				t.Errorf("ImageChanges = %+v, want %+v", p.ImageChanges, want)
			}
		})
	}
}

func TestPending_DeployCutShortByShutdownRecordsNoHold(t *testing.T) {
	env := newHeldEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	env.runner.failFn = func(_ string, args []string) error {
		if isDeployUp(args) {
			cancel()
			return context.Canceled
		}
		return nil
	}

	env.d.DeployAllStacks(ctx, env.cfg)

	assertCommandCalled(t, env.runner.calls, "up")
	assertNoPending(t, env.d, "signal")
}

func TestPending_HeldRecordFromAFailedReadIsReadAgain(t *testing.T) {
	for _, tc := range []struct {
		name          string
		corrupt, mend func(*flakyReader)
	}{
		{"diff", func(r *flakyReader) { r.diffErr = errors.New("git diff failed") }, func(r *flakyReader) { r.diffErr = nil }},
		{"commit log", func(r *flakyReader) { r.commitErr = errors.New("git log failed") }, func(r *flakyReader) { r.commitErr = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newHeldEnv(t)
			env.reader.diffs = map[string]string{env.composePath: "+    image: signal:2\n"}
			env.reader.commits = map[string][]events.CommitInfo{env.composePath: {{SHA: "c1"}}}
			reader := &flakyReader{fakeCommitReader: env.reader}
			env.d.commitReader = reader
			env.failStart = true
			tc.corrupt(reader)
			env.run("signal")
			env.run("signal")
			broken := pendingRecord(t, env.d, "signal")

			tc.mend(reader)
			env.run("signal")

			p := pendingRecord(t, env.d, "signal")
			if p.Kind != PendingHeld || p.Commit != "c1" || p.Diffs["signal/docker-compose.yml"] == "" {
				t.Errorf("record = %+v (was %+v), want held with commit c1 and the diff", p, broken)
			}
			reads := len(reader.reads)
			env.run("signal")
			if len(reader.reads) != reads {
				t.Errorf("git reads grew after a complete read: %v", reader.reads[reads:])
			}
		})
	}
}

// flakyReader fails diffs or commit logs on demand and records both.
type flakyReader struct {
	*fakeCommitReader
	diffErr error
	reads   []string
}

func (r *flakyReader) DiffSinceCommit(ctx context.Context, commit, path string) (string, error) {
	r.reads = append(r.reads, "diff "+path)
	if r.diffErr != nil {
		return "", r.diffErr
	}
	return r.fakeCommitReader.DiffSinceCommit(ctx, commit, path)
}

func (r *flakyReader) CommitsSinceCommit(ctx context.Context, commit string, paths []string) ([]events.CommitInfo, error) {
	r.reads = append(r.reads, "log "+strings.Join(paths, " "))
	return r.fakeCommitReader.CommitsSinceCommit(ctx, commit, paths)
}

func TestPending_DiscoveryDropsRecordsOfStacksItNoLongerDeploys(t *testing.T) {
	for name, override := range map[string]config.Stack{
		"disabled":      {Name: "wip", Disabled: true},
		"misconfigured": {Name: "wip", DeployHealthCheck: &config.HealthCheck{URL: "notaurl"}},
	} {
		t.Run(name, func(t *testing.T) {
			repoDir, cfg := discoveryRepo(t, []string{"alpha", "wip"}, nil)
			d, _, _ := discoveryDeployer(t, repoDir)
			d.autosync, d.queue = autosync.NewController(off(), nil), autosync.NewQueue()
			d.DeployAllStacks(context.Background(), cfg)
			pendingRecord(t, d, "wip")

			cfg.Stacks = []config.Stack{override}
			d.DeployAllStacks(context.Background(), cfg)

			pendingRecord(t, d, "alpha")
			assertNoPending(t, d, "wip")
		})
	}
}

func TestPending_DiscoveryOfZeroStacksDropsNothing(t *testing.T) {
	repoDir, cfg := discoveryRepo(t, []string{"alpha"}, nil)
	d, _, _ := discoveryDeployer(t, repoDir)
	d.autosync, d.queue = autosync.NewController(off(), nil), autosync.NewQueue()
	d.DeployAllStacks(context.Background(), cfg)
	pendingRecord(t, d, "alpha")

	if err := os.RemoveAll(filepath.Join(cfg.StacksBaseDir, "alpha")); err != nil {
		t.Fatal(err)
	}
	log := captureLogAt(t, slog.LevelWarn, func(*testing.T) { d.DeployAllStacks(context.Background(), cfg) })

	if !strings.Contains(log, "no stacks discovered") {
		t.Fatalf("log = %q, want the zero-stack run", log)
	}
	pendingRecord(t, d, "alpha")
}
