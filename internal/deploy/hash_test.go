package deploy

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/regularfile"
)

func TestChangedFiles_NoneWhenHashesMatch(t *testing.T) {
	hashes := stackFileHashes{"docker-compose.yml": "abc123"}
	if got := changedFiles(hashes, hashes); len(got) != 0 {
		t.Errorf("expected no changed files, got %v", got)
	}
}

func TestChangedFiles_DetectsChangedFile(t *testing.T) {
	current := stackFileHashes{"docker-compose.yml": "newHash"}
	last := stackFileHashes{"docker-compose.yml": "oldHash"}
	changed := changedFiles(current, last)
	if len(changed) != 1 || changed[0] != "docker-compose.yml" {
		t.Errorf("expected [docker-compose.yml], got %v", changed)
	}
}

func TestChangedFiles_DetectsNewFile(t *testing.T) {
	current := stackFileHashes{"docker-compose.yml": "abc", "app.env": "def"}
	last := stackFileHashes{"docker-compose.yml": "abc"}
	changed := changedFiles(current, last)
	if len(changed) != 1 || changed[0] != "app.env" {
		t.Errorf("expected [app.env], got %v", changed)
	}
}

func TestChangedFiles_DetectsRemovedFile(t *testing.T) {
	current := stackFileHashes{"docker-compose.yml": "abc"}
	last := stackFileHashes{"docker-compose.yml": "abc", "conf/b.yml": "def"}
	if changed := changedFiles(current, last); !slices.Equal(changed, []string{"conf/b.yml"}) {
		t.Errorf("changedFiles = %v, want [conf/b.yml]", changed)
	}
}

func TestComputePerFileHashes_ReturnsHashForEachFile(t *testing.T) {
	workDir := makeStackDir(t)
	envFile := filepath.Join(t.TempDir(), "app.env")
	writeFile(t, envFile, "KEY=value\n")

	hashes, err := computePerFileHashes(context.Background(), workDir, []string{envFile}, nil, "", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	composePath := filepath.Join(workDir, "docker-compose.yml")
	if hashes[composePath] == "" {
		t.Errorf("expected hash for docker-compose.yml")
	}
	if hashes[envFile] == "" {
		t.Errorf("expected hash for env file")
	}
}

func TestComputePerFileHashes_IncludesVarsFile(t *testing.T) {
	workDir := makeStackDir(t)
	varsFile := filepath.Join(t.TempDir(), "vars.env")
	writeFile(t, varsFile, "DOMAIN=example.com\n")

	hashes, err := computePerFileHashes(context.Background(), workDir, nil, nil, varsFile, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if hashes[varsFile] == "" {
		t.Errorf("expected hash for vars_file")
	}
}

func TestComputePerFileHashes_IncludesExtraFiles(t *testing.T) {
	workDir := makeStackDir(t)
	dockerfilePath := filepath.Join(workDir, "Dockerfile")
	writeFile(t, dockerfilePath, "FROM nginx:1.25\n")

	hashes, err := computePerFileHashes(context.Background(), workDir, nil, nil, "", []string{dockerfilePath})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if hashes[dockerfilePath] == "" {
		t.Errorf("expected hash for Dockerfile")
	}
}

// mustParseCompose parses a docker-compose.yml or fails the test.

func TestComputePerFileHashes_RejectsDeviceInWatchDir(t *testing.T) {
	workDir := makeStackDir(t)
	watchDir := t.TempDir()
	if err := os.Symlink("/dev/zero", filepath.Join(watchDir, "zero")); err != nil {
		t.Fatal(err)
	}

	_, err := computePerFileHashes(context.Background(), workDir, nil, []string{watchDir}, "", nil)
	if !errors.Is(err, regularfile.ErrNotRegular) {
		t.Fatalf("err = %v, want ErrNotRegular", err)
	}
}

// A FIFO would block the hash and with it the deploy mutex: a hang here is the bug.
func TestComputePerFileHashes_RejectsFIFOInWatchDir(t *testing.T) {
	workDir := makeStackDir(t)
	watchDir := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(watchDir, "fifo"), 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}

	_, err := computePerFileHashes(context.Background(), workDir, nil, []string{watchDir}, "", nil)
	if !errors.Is(err, regularfile.ErrNotRegular) {
		t.Fatalf("err = %v, want ErrNotRegular", err)
	}
}

func TestComputePerFileHashes_RejectsDeviceAsDockerfile(t *testing.T) {
	workDir := makeStackDir(t)

	_, err := computePerFileHashes(context.Background(), workDir, nil, nil, "", []string{"/dev/zero"})
	if !errors.Is(err, regularfile.ErrNotRegular) {
		t.Fatalf("err = %v, want ErrNotRegular", err)
	}
}

func TestComputePerFileHashes_FollowsSymlinkToRegularFile(t *testing.T) {
	workDir := makeStackDir(t)
	secret := filepath.Join(t.TempDir(), "secret.env")
	writeFile(t, secret, "KEY=value\n")
	link := filepath.Join(t.TempDir(), "app.env")
	if err := os.Symlink(secret, link); err != nil {
		t.Fatal(err)
	}

	hashes, err := computePerFileHashes(context.Background(), workDir, []string{link}, nil, "", nil)
	if err != nil || hashes[link] == "" {
		t.Fatalf("computePerFileHashes = (%v, %v), want a hash for the linked env file", hashes, err)
	}
}

func TestComputePerFileHashes_RejectsFileOverLimit(t *testing.T) {
	workDir := makeStackDir(t)
	big := filepath.Join(t.TempDir(), "big")
	writeFile(t, big, "")
	if err := os.Truncate(big, maxHashedFileBytes+1); err != nil {
		t.Fatal(err)
	}

	_, err := computePerFileHashes(context.Background(), workDir, nil, nil, "", []string{big})
	if !errors.Is(err, regularfile.ErrTooLarge) {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
}

func TestComputePerFileHashes_StopsOnCancelledContext(t *testing.T) {
	workDir := makeStackDir(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := computePerFileHashes(ctx, workDir, nil, nil, "", nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestHashStackInputs_TracksIncludedAndExtendedComposeFiles(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "docker-compose.yml"), "include:\n  - shared.yml\nservices:\n  web:\n    image: nginx\n    extends:\n      file: base.yml\n      service: app\n")
	writeFile(t, filepath.Join(dir, "shared.yml"), "services: {}\n")
	writeFile(t, filepath.Join(dir, "base.yml"), "services: {}\n")
	d := New(Config{StateDir: t.TempDir()})
	cf, err := parseComposeFile(filepath.Join(dir, "docker-compose.yml"))
	if err != nil {
		t.Fatal(err)
	}

	before, _, _, err := d.hashStackInputs(context.Background(), config.Stack{Name: "app"}, dir, dir, "", cf)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"shared.yml", "base.yml"} {
		if _, ok := before[filepath.Join(dir, name)]; !ok {
			t.Fatalf("%s must be a hashed input: %v", name, before)
		}
	}

	writeFile(t, filepath.Join(dir, "shared.yml"), "services:\n  extra:\n    image: redis\n")
	after, _, _, err := d.hashStackInputs(context.Background(), config.Stack{Name: "app"}, dir, dir, "", cf)
	if err != nil {
		t.Fatal(err)
	}
	if got := changedFiles(after, before); len(got) != 1 || got[0] != filepath.Join(dir, "shared.yml") {
		t.Errorf("changedFiles = %v, want only the edited include", got)
	}
}

// inputEnv deploys one stack repeatedly over files a test edits between the runs.
type inputEnv struct {
	t       *testing.T
	d       *Deployer
	runner  *recordingRunner
	emitted []events.DeployEvent
	baseDir string
	dir     string
	stack   config.Stack
	state   *persistedState
}

func newInputEnv(t *testing.T, composeContent string) *inputEnv {
	t.Helper()
	env := &inputEnv{t: t, runner: &recordingRunner{}, baseDir: t.TempDir(), stack: config.Stack{Name: "app"}, state: newEmptyState()}
	env.dir = filepath.Join(env.baseDir, "app")
	if err := os.MkdirAll(env.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	env.write("docker-compose.yml", composeContent)
	env.d = New(Config{Runner: env.runner, StateDir: t.TempDir(), EventSink: func(e events.DeployEvent) { env.emitted = append(env.emitted, e) }})
	return env
}

func (e *inputEnv) write(name, content string) {
	e.t.Helper()
	path := filepath.Join(e.dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		e.t.Fatal(err)
	}
	writeFile(e.t, path, content)
}

func (e *inputEnv) remove(name string) {
	e.t.Helper()
	if err := os.Remove(filepath.Join(e.dir, name)); err != nil {
		e.t.Fatal(err)
	}
}

// run deploys the stack once and returns the run's compose subcommands and its last event's status.
func (e *inputEnv) run() (subcommands []string, status events.Status) {
	e.t.Helper()
	from := len(e.runner.calls)
	if err := e.d.deployStackIfChanged(context.Background(), e.stack, e.baseDir, "", nil, e.state); err != nil {
		e.t.Fatal(err)
	}
	for _, c := range e.runner.calls[from:] {
		for _, sub := range []string{"pull", "build", "up"} {
			if slices.Contains(c.args, sub) {
				subcommands = append(subcommands, sub)
			}
		}
	}
	return subcommands, e.emitted[len(e.emitted)-1].Status
}

func (e *inputEnv) expectRun(what string, wantStatus events.Status, want ...string) {
	e.t.Helper()
	if got, status := e.run(); !slices.Equal(got, want) || status != wantStatus {
		e.t.Fatalf("%s: compose calls %v with status %s, want %v with %s", what, got, status, want, wantStatus)
	}
}

func TestDeployStack_RedeploysWhenOnlyTheOverrideChanged(t *testing.T) {
	for _, name := range overrideFileNames {
		t.Run(name, func(t *testing.T) {
			env := newInputEnv(t, composeWithImage("nginx:1.25"))
			env.write(name, oldOverride)
			env.expectRun("first run", events.StatusSuccess, "pull", "up")
			env.expectRun("nothing changed", events.StatusSkipped)

			env.write(name, newOverride)
			env.expectRun("override changed", events.StatusSuccess, "up")
			env.expectRun("override applied", events.StatusSkipped)
		})
	}
}

func TestDeployStack_RedeploysWhenAnOverrideIsAdded(t *testing.T) {
	env := newInputEnv(t, composeWithImage("nginx:1.25"))
	env.expectRun("first run", events.StatusSuccess, "pull", "up")

	env.write("docker-compose.override.yml", oldOverride)
	env.expectRun("override added", events.StatusSuccess, "up")
}

// With a project_directory compose gets -f and loads no override.
func TestDeployStack_IgnoresTheOverrideWithAProjectDirectory(t *testing.T) {
	env := newInputEnv(t, composeWithImage("nginx:1.25"))
	env.stack.ProjectDirectory = t.TempDir()
	env.write("docker-compose.override.yml", oldOverride)
	env.expectRun("first run", events.StatusSuccess, "pull", "up")

	env.write("docker-compose.override.yml", newOverride)
	env.expectRun("override changed", events.StatusSkipped)
}

// Compose loads only the first override that exists.
func TestDeployStack_IgnoresAnOverrideComposeDoesNotLoad(t *testing.T) {
	env := newInputEnv(t, composeWithImage("nginx:1.25"))
	env.write("compose.override.yml", oldOverride)
	env.write("docker-compose.override.yml", oldOverride)
	env.expectRun("first run", events.StatusSuccess, "pull", "up")

	env.write("docker-compose.override.yml", newOverride)
	env.expectRun("shadowed override changed", events.StatusSkipped)
}

func TestDeployStack_RedeploysWhenAFileTheOverrideReferencesChanged(t *testing.T) {
	env := newInputEnv(t, composeWithImage("nginx:1.25"))
	env.write("docker-compose.override.yml", "include:\n  - extra.yml\nservices:\n  app:\n    build: ./img\n")
	env.write("extra.yml", "services: {}\n")
	env.write("img/Dockerfile", "FROM nginx:1.25\n")
	env.expectRun("first run", events.StatusSuccess, "pull", "build", "up")

	env.write("extra.yml", "services:\n  cache:\n    image: redis:7\n")
	env.expectRun("included file changed", events.StatusSuccess, "build", "up")
	env.write("img/Dockerfile", "FROM nginx:1.27\n")
	env.expectRun("Dockerfile changed", events.StatusSuccess, "build", "up")
}

// Compose merges the override into the build section, so its context stays the compose file's.
func TestDeployStack_TracksTheDockerfileAnOverrideNamesInTheComposeFilesContext(t *testing.T) {
	env := newInputEnv(t, "services:\n  app:\n    build: ./img\n")
	env.write("docker-compose.override.yml", "services:\n  app:\n    build:\n      dockerfile: Dockerfile.prod\n")
	env.write("img/Dockerfile.prod", "FROM nginx:1.25\n")
	env.expectRun("first run", events.StatusSuccess, "build", "up")

	env.write("img/Dockerfile.prod", "FROM nginx:1.27\n")
	env.expectRun("Dockerfile changed", events.StatusSuccess, "build", "up")
}

// Compose reports a broken override at up; skipper still tracks it, so the fix deploys.
func TestDeployStack_TracksAnOverrideItCannotParse(t *testing.T) {
	env := newInputEnv(t, "services:\n  app:\n    build: .\n")
	env.write("Dockerfile", "FROM nginx:1.25\n")
	env.write("docker-compose.override.yml", "services: [broken")
	env.expectRun("broken override", events.StatusSuccess, "build", "up")

	env.write("docker-compose.override.yml", oldOverride)
	env.expectRun("fixed override", events.StatusSuccess, "build", "up")
}

func TestDeployStack_RedeploysWhenAnInputIsDeleted(t *testing.T) {
	for _, tc := range []struct{ name, file string }{
		{"watched file", "conf/b.yml"},
		{"compose override", "docker-compose.override.yml"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newInputEnv(t, composeWithImage("nginx:1.25"))
			env.stack.WatchDirs = []string{filepath.Join(env.dir, "conf")}
			env.write("conf/a.yml", "a: 1\n")
			env.write(tc.file, "services: {}\n")
			env.expectRun("first run", events.StatusSuccess, "pull", "up")

			env.remove(tc.file)
			env.expectRun("input deleted", events.StatusSuccess, "up")
			if last := env.emitted[len(env.emitted)-1]; !slices.Equal(last.ChangedFiles, []string{filepath.Join(env.dir, tc.file)}) {
				t.Errorf("changed files = %v, want the deleted one", last.ChangedFiles)
			}
			env.expectRun("deletion applied", events.StatusSkipped)

			if err := saveDeployState(env.d.stateDir, env.state); err != nil {
				t.Fatal(err)
			}
			cfg := &config.Config{StacksBaseDir: env.baseDir, Stacks: []config.Stack{env.stack}}
			if ran, err := env.d.HealStack(context.Background(), cfg, "app", nil); !ran || err != nil {
				t.Errorf("heal after the deletion: ran=%v err=%v, want it to run", ran, err)
			}
		})
	}
}

// State does not say what a dropped input was, so its diff must not trust it to hold no secret.
func TestDeployStack_MasksTheDiffOfADroppedInputLikeAnEnvFile(t *testing.T) {
	const (
		diff   = "@@ -1 +0,0 @@\n-GREETING=hello\n"
		masked = "@@ -1 +0,0 @@\n-GREETING=***\n"
	)
	for _, tc := range []struct {
		name, file string
		envFile    bool
		want       string
	}{
		{"env file", "app.env", true, masked},
		{"env file in a directory still watched", "conf/app.env", true, masked},
		{"file in a directory still watched", "conf/b.conf", false, masked},
		{"compose override", "docker-compose.override.yml", false, diff},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newInputEnv(t, composeWithImage("nginx:1.25"))
			path := filepath.Join(env.dir, tc.file)
			env.stack.WatchDirs = []string{filepath.Join(env.dir, "conf")}
			env.write("conf/a.conf", "A=1\n")
			env.write(tc.file, "{}\n")
			if tc.envFile {
				env.write(tc.file, "GREETING=hello\n")
				env.stack.EnvFiles = []string{path}
			}
			env.d.commitReader = &fakeCommitReader{diffs: map[string]string{path: diff}}
			env.expectRun("first run", events.StatusSuccess, "pull", "up")
			env.state.LastDeployedCommit = "old-sha"

			env.stack.EnvFiles = nil
			env.remove(tc.file)
			env.expectRun("input dropped", events.StatusSuccess, "up")
			if got := env.emitted[len(env.emitted)-1].Diffs; len(got) != 1 || got[path] != tc.want {
				t.Errorf("diffs = %q, want %q for %s", got, tc.want, path)
			}
		})
	}
}

// The env_file of an include: entry holds KEY=VALUE secrets like an env_files entry.
func TestDeployStack_MasksTheDiffOfAnIncludedEnvFile(t *testing.T) {
	const entry = "include:\n  - path: db.yml\n    env_file: %s\n"
	base := composeWithImage("nginx:1.25")
	for _, tc := range []struct {
		name  string
		files map[string]string
	}{
		{"of the compose file", map[string]string{"docker-compose.yml": fmt.Sprintf(entry, "db.env") + base}},
		{"of the override", map[string]string{"docker-compose.override.yml": fmt.Sprintf(entry, "db.env")}},
		{"list form", map[string]string{"docker-compose.override.yml": fmt.Sprintf(entry, "[other.env, db.env]")}},
		{"of an included file", map[string]string{"docker-compose.yml": "include: [sub.yml]\n" + base, "sub.yml": fmt.Sprintf(entry, "db.env")}},
		{"of the override of an unparseable compose file", map[string]string{"docker-compose.yml": "services: [\n", "docker-compose.override.yml": fmt.Sprintf(entry, "db.env")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newInputEnv(t, base)
			env.write("db.yml", "services: {}\n")
			env.write("db.env", "GREETING=hello\n")
			for name, content := range tc.files {
				env.write(name, content)
			}
			path := filepath.Join(env.dir, "db.env")
			env.d.commitReader = &fakeCommitReader{diffs: map[string]string{path: "@@ -1 +1 @@\n-GREETING=hello\n+GREETING=hi\n"}}
			env.run()
			env.state.LastDeployedCommit = "old-sha"

			env.write("db.env", "GREETING=hi\n")
			env.run()
			want := "@@ -1 +1 @@\n-GREETING=***\n+GREETING=***\n"
			if got := env.emitted[len(env.emitted)-1].Diffs; len(got) != 1 || got[path] != want {
				t.Errorf("diffs = %q, want %q for %s", got, want, path)
			}
		})
	}
}

// A deferred stack publishes the same diff, through its own change detection.
func TestDeployStackGated_MasksTheDiffOfADroppedEnvFile(t *testing.T) {
	for _, tc := range []struct {
		outcome depOutcome
		status  events.Status
	}{
		{depBlocked, events.StatusBlocked},
		{depQueued, events.StatusQueued},
	} {
		t.Run(string(tc.status), func(t *testing.T) {
			env := newInputEnv(t, composeWithImage("nginx:1.25"))
			path := filepath.Join(env.dir, "app.env")
			env.write("app.env", "GREETING=hello\n")
			env.stack.EnvFiles = []string{path}
			env.d.commitReader = &fakeCommitReader{diffs: map[string]string{path: "@@ -1 +0,0 @@\n-GREETING=hello\n"}}
			env.expectRun("first run", events.StatusSuccess, "pull", "up")
			env.state.LastDeployedCommit = "old-sha"

			env.stack.EnvFiles = nil
			env.remove("app.env")
			got := env.d.deployStackGated(context.Background(), env.stack, env.baseDir, "", nil, env.state, gateDecision{outcome: tc.outcome, depName: "db"})
			last := env.emitted[len(env.emitted)-1]
			if got != tc.outcome || last.Status != tc.status {
				t.Fatalf("outcome %v with status %s, want %v with %s", got, last.Status, tc.outcome, tc.status)
			}
			if want := "@@ -1 +0,0 @@\n-GREETING=***\n"; len(last.Diffs) != 1 || last.Diffs[path] != want {
				t.Errorf("diffs = %q, want %q for %s", last.Diffs, want, path)
			}
		})
	}
}

// A Dockerfile that is gone must fail the build, not leave the old image running unnoticed.
func TestDeployStack_BuildsWhenTheDockerfileIsDeleted(t *testing.T) {
	env := newInputEnv(t, "services:\n  app:\n    build: .\n")
	env.write("Dockerfile", "FROM nginx:1.25\n")
	env.expectRun("first run", events.StatusSuccess, "build", "up")

	env.remove("Dockerfile")
	env.expectRun("Dockerfile deleted", events.StatusSuccess, "build", "up")
}

// unresolvedBuildOverrides name the compose file's own ./img/Dockerfile in a form skipper does not resolve.
var unresolvedBuildOverrides = map[string]string{
	"dockerfile with a variable": "dockerfile: ${DF:-Dockerfile}",
	"context with a variable":    "context: ${CTX:-./img}",
	"empty dockerfile":           `dockerfile: ""`,
	"empty context":              `context: ""`,
}

const imgBuild = "services:\n  app:\n    build: ./img\n"

func overrideOfBuild(key string) string { return "services:\n  app:\n    build:\n      " + key + "\n" }

func TestDeployStack_TracksTheComposeFilesDockerfileUnderAnUnresolvedOverride(t *testing.T) {
	for name, key := range unresolvedBuildOverrides {
		t.Run(name, func(t *testing.T) {
			env := newInputEnv(t, imgBuild)
			env.write("img/Dockerfile", "FROM alpine:3.20\n")
			env.write(overrideName, overrideOfBuild(key))
			env.expectRun("first run", events.StatusSuccess, "build", "up")
			env.expectRun("nothing changed", events.StatusSkipped)

			env.write("img/Dockerfile", "FROM alpine:3.21\n")
			env.expectRun("Dockerfile changed", events.StatusSuccess, "build", "up")
			change := env.emitted[len(env.emitted)-1].FileChanges
			if len(change) != 1 || change[0].Kind != events.ChangeKindBuild || !slices.Equal(change[0].Services, []string{"app"}) {
				t.Errorf("file changes = %+v, want one build change of app", change)
			}
		})
	}
}

// An empty dockerfile: is compose's default name, not the context directory.
func TestDeployStack_EmptyDockerfileIsTheDefault(t *testing.T) {
	env := newInputEnv(t, "services:\n  app:\n    build:\n      context: ./img\n      dockerfile: \"\"\n")
	env.write("img/Dockerfile", "FROM alpine:3.20\n")
	env.expectRun("first run", events.StatusSuccess, "build", "up")
	env.write("img/Dockerfile", "FROM alpine:3.21\n")
	env.expectRun("Dockerfile changed", events.StatusSuccess, "build", "up")
}
