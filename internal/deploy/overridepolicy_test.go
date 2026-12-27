package deploy

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/polandy/skipper-cd/internal/compose"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
)

const (
	overrideName     = "docker-compose.override.yml"
	imageOverride    = "services:\n  app:\n    image: app:2.0.0\n"
	harmlessOverride = "services:\n  app:\n    environment:\n      MODE: debug\n    ports: !override [\"80:80\"]\n"
)

// An override compose auto-loads can move an image the compose file does not show (ADR-0074).
func TestDeployAllStacks_RollbackPatchOnlyReadsTheOverride(t *testing.T) {
	tests := []struct {
		name       string
		atBase     map[string]string // override files in the base commit
		onDisk     map[string]string // override files checked out now
		projectDir bool
		listErr    error
		wantReason string // "" expects a rollback
		refused    bool   // the stack fails before any up
	}{
		{name: "sets an image", onDisk: map[string]string{overrideName: imageOverride},
			wantReason: "a compose override sets app's image"},
		{name: "set an image before the failed change deleted it", atBase: map[string]string{overrideName: imageOverride},
			wantReason: "a compose override sets app's image"},
		{name: "builds a service", onDisk: map[string]string{"compose.override.yml": "services:\n  app:\n    build: .\n"},
			wantReason: "a compose override builds app"},
		{name: "extends a service", onDisk: map[string]string{overrideName: "services:\n  app:\n    extends:\n      file: base.yml\n      service: app\n"},
			wantReason: "a compose override uses extends: for app"},
		{name: "includes a file", onDisk: map[string]string{overrideName: "include:\n  - db.yml\n"},
			wantReason: "a compose override uses include:"},
		{name: "merges an image in", onDisk: map[string]string{overrideName: "x-pin: &pin\n  image: app:2.0.0\nservices:\n  app:\n    <<: *pin\n"},
			wantReason: "a compose override sets app's image"},
		{name: "replaces a service", onDisk: map[string]string{overrideName: "services:\n  app: !override\n    environment: {}\n"},
			wantReason: "a compose override uses !override on app"},
		{name: "resets all services", onDisk: map[string]string{overrideName: "services: !reset {}\n"},
			wantReason: "a compose override uses !reset on services"},
		{name: "does not parse", onDisk: map[string]string{overrideName: "services: [\n"},
			wantReason: "a compose override could not be read"},
		{name: "sets an image in its second document", onDisk: map[string]string{overrideName: harmlessOverride + "---\n" + imageOverride},
			wantReason: "a compose override sets app's image"},
		{name: "does not parse in its second document", onDisk: map[string]string{overrideName: harmlessOverride + "---\nservices: [\n"},
			refused: true},
		{name: "names no image in any document", onDisk: map[string]string{overrideName: "---\n" + harmlessOverride + "---\n" + harmlessOverride + "---\n"}},
		{name: "cannot be looked up at the base commit", listErr: errors.New("git is broken"),
			wantReason: "a compose override could not be read"},
		{name: "names no image", atBase: map[string]string{overrideName: harmlessOverride}, onDisk: map[string]string{overrideName: harmlessOverride}},
		{name: "is empty", onDisk: map[string]string{overrideName: ""}},
		{name: "compose loads only the first name", onDisk: map[string]string{"compose.override.yml": harmlessOverride, overrideName: imageOverride}},
		{name: "not loaded with a project_directory", projectDir: true, atBase: map[string]string{overrideName: imageOverride}, onDisk: map[string]string{overrideName: imageOverride}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newPolicyEnv(t, config.RollbackPatchOnly, map[string]string{"app": "app:1.2.3"}, map[string]string{"app": "app:1.2.4"}, "")
			stackDir := filepath.Join(env.cfg.StacksBaseDir, "mystack")
			for name, content := range tt.atBase {
				env.reader.files["old-sha:"+filepath.Join(stackDir, name)] = []byte(content)
			}
			for name, content := range tt.onDisk {
				env.reader.files["HEAD:"+filepath.Join(stackDir, name)] = []byte(content)
				writeFile(t, filepath.Join(stackDir, name), content)
			}
			if tt.projectDir {
				env.cfg.Stacks[0].ProjectDirectory = t.TempDir()
			}
			env.reader.listErr = tt.listErr

			env.d.DeployAllStacks(context.Background(), env.cfg)

			wantUps, wantStatus := 1, events.StatusFailed
			if tt.wantReason == "" {
				wantUps, wantStatus = 2, events.StatusRolledBack
			}
			if tt.refused {
				wantUps, wantStatus = 0, events.StatusFailed
			}
			if ups := upArgs(env.runner.calls); len(ups) != wantUps {
				t.Errorf("up calls = %v, want %d", ups, wantUps)
			}
			last := env.emitted[len(env.emitted)-1]
			if last.Status != wantStatus {
				t.Errorf("event status = %s, want %s (%+v)", last.Status, wantStatus, last)
			}
			want := "rollback skipped: " + tt.wantReason + ", so its update level is unknown"
			if tt.wantReason != "" && !strings.Contains(last.Error, want) {
				t.Errorf("event error = %q, want it to say %q", last.Error, want)
			}
			if tt.refused && !strings.Contains(last.Error, compose.ErrLaterDocument.Error()) {
				t.Errorf("event error = %q, want it to name the unreadable later document", last.Error)
			}
		})
	}
}

// A shutdown fails the base-commit lookup, which says nothing about the override.
func TestDeployAllStacks_ShutdownCutOverrideLookupIsNoSkippedRollback(t *testing.T) {
	env := newPolicyEnv(t, config.RollbackPatchOnly, map[string]string{"app": "app:1.2.3"}, map[string]string{"app": "app:1.2.4"}, "")
	ctx, shutDown := context.WithCancel(context.Background())
	env.runner.failFn = func(_ string, args []string) error {
		if !isDeployUp(args) {
			return nil
		}
		shutDown()
		env.reader.listErr = context.Canceled
		return context.Canceled
	}

	env.d.DeployAllStacks(ctx, env.cfg)

	if len(env.emitted) == 0 {
		t.Fatal("no event emitted")
	}
	last := env.emitted[len(env.emitted)-1]
	if want := "rollback also failed"; !strings.Contains(last.Error, want) || strings.Contains(last.Error, "rollback skipped") {
		t.Errorf("event error = %q, want it to say %q and skip nothing", last.Error, want)
	}
}

// A backup hook skips on an empty level, so an override that can move an image must not read as empty (ADR-0038).
func TestDeployStack_HookUpdateLevelReadsTheOverride(t *testing.T) {
	const app = "services:\n  app:\n    image: nginx:1.25\n"
	for _, tc := range []struct {
		name   string
		atBase string
		onDisk string
		level  string
	}{
		{name: "sets an image", onDisk: imageOverride, level: "unclassifiable"},
		{name: "set an image before this change deleted it", atBase: imageOverride, level: "unclassifiable"},
		{name: "names no image", atBase: harmlessOverride, onDisk: harmlessOverride},
	} {
		t.Run(tc.name, func(t *testing.T) {
			baseDir, stackDir := hookStackDir(t, "web")
			composePath := filepath.Join(stackDir, "docker-compose.yml")
			overridePath := filepath.Join(stackDir, overrideName)
			stack := config.Stack{Name: "web", Hooks: config.Hooks{PreDeploy: []string{"before"}}}
			runner := &recordingRunner{}
			commits := &fakeCommitReader{head: "head-sha", files: map[string][]byte{"base:" + composePath: []byte(app)}}
			d := New(Config{Runner: runner, CommitReader: commits, RepoDir: baseDir, StateDir: t.TempDir()})
			state := newEmptyState()
			deploy := func(compose string) {
				t.Helper()
				writeFile(t, composePath, compose)
				runner.calls = nil
				if err := d.deployStackIfChanged(context.Background(), stack, baseDir, "", nil, state); err != nil {
					t.Fatal(err)
				}
			}
			deploy(app)
			state.LastDeployedCommit = "base"
			if tc.atBase != "" {
				commits.files["base:"+overridePath] = []byte(tc.atBase)
			}
			if tc.onDisk != "" {
				commits.files["HEAD:"+overridePath] = []byte(tc.onDisk)
				writeFile(t, overridePath, tc.onDisk)
			}
			deploy(app + "    labels: [a=b]\n")

			i := indexOfShellCommand(runner.calls, "before")
			if i < 0 {
				t.Fatal("hook did not run")
			}
			if got, want := hookContextOf(runner.calls[i].env), "SKIPPER_UPDATE_LEVEL="+tc.level; !slices.Contains(got, want) {
				t.Errorf("hook env = %q, want it to contain %q", got, want)
			}
		})
	}
}
