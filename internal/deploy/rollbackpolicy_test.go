package deploy

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
)

const (
	digestA = "@sha256:aaaa"
	digestB = "@sha256:bbbb"
)

// fullUpArgs is the `up` of a deploy and of a rollback alike.
var fullUpArgs = []string{"up", "-d", "--remove-orphans"}

// composeWithImages renders a compose file with one image: service per entry.
func composeWithImages(images map[string]string) string {
	var b strings.Builder
	b.WriteString("services:\n")
	for _, name := range sortedKeysOf(images) {
		b.WriteString("  " + name + ":\n    image: " + images[name] + "\n")
	}
	return b.String()
}

func sortedKeysOf(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// upArgs returns the compose arguments from "up" on of every up call.
func upArgs(calls []runCall) [][]string {
	var ups [][]string
	for _, c := range calls {
		if i := slices.Index(c.args, "up"); i >= 0 {
			ups = append(ups, c.args[i:])
		}
	}
	return ups
}

// Only a digest or patch step restores; a larger or unclassifiable step stays failed and held, the reason in the error (ADR-0074).
func TestDeployAllStacks_RollbackPatchOnly(t *testing.T) {
	tests := []struct {
		name         string
		policy       config.RollbackPolicy
		old, new     map[string]string
		newCompose   string // overrides the compose rendered from new
		movedEnvTag  bool   // an in-repo env file moves TAG from 1.2 to 2.0
		wantRollback bool
		wantReason   string
	}{
		{
			name: "pinned digest moved", policy: config.RollbackPatchOnly,
			old: map[string]string{"app": "app:1.2.3" + digestA}, new: map[string]string{"app": "app:1.2.3" + digestB},
			wantRollback: true,
		},
		{
			name: "patch bump", policy: config.RollbackPatchOnly,
			old: map[string]string{"app": "app:1.2.3"}, new: map[string]string{"app": "app:1.2.4"},
			wantRollback: true,
		},
		{
			name: "no image changed", policy: config.RollbackPatchOnly,
			old: map[string]string{"app": "app:1.2.3"}, new: map[string]string{"app": "app:1.2.3"},
			newCompose:   "services:\n  app:\n    image: app:1.2.3\n    environment:\n      MODE: new\n",
			wantRollback: true,
		},
		{
			name: "minor bump", policy: config.RollbackPatchOnly,
			old: map[string]string{"app": "app:1.2"}, new: map[string]string{"app": "app:1.3"},
			wantReason: "rollback skipped: app 1.2 -> 1.3 is a minor update",
		},
		{
			name: "major bump", policy: config.RollbackPatchOnly,
			old: map[string]string{"postgres": "postgres:15"}, new: map[string]string{"postgres": "postgres:16"},
			wantReason: "rollback skipped: postgres 15 -> 16 is a major update",
		},
		{
			name: "non-semver tag", policy: config.RollbackPatchOnly,
			old: map[string]string{"app": "app:latest"}, new: map[string]string{"app": "app:stable"},
			wantReason: "rollback skipped: app app:latest -> app:stable is not a classifiable update",
		},
		{
			name: "added service", policy: config.RollbackPatchOnly,
			old: map[string]string{"app": "app:1.2.3"}, new: map[string]string{"app": "app:1.2.3", "cache": "redis:7"},
			wantReason: "rollback skipped: cache is a new service, so its update level is unknown",
		},
		{
			name: "removed service", policy: config.RollbackPatchOnly,
			old: map[string]string{"app": "app:1.2.3", "cache": "redis:7"}, new: map[string]string{"app": "app:1.2.3"},
			wantReason: "rollback skipped: cache was removed, so its update level is unknown",
		},
		{
			name: "build service", policy: config.RollbackPatchOnly,
			old: map[string]string{"app": "app:1.2.3"}, new: map[string]string{"app": "app:1.2.3"},
			newCompose: "services:\n  app:\n    image: app:1.2.3\n  web:\n    build: .\n",
			wantReason: "rollback skipped: web is built from a Dockerfile, so its update level is unknown",
		},
		{
			name: "tag from a variable moved in an env file", policy: config.RollbackPatchOnly,
			old: map[string]string{"app": "app:${TAG}"}, new: map[string]string{"app": "app:${TAG}"},
			movedEnvTag: true,
			wantReason:  "rollback skipped: app's image app:${TAG} uses a variable, so its update level is unknown",
		},
		{
			name: "two variable images: the first service is named", policy: config.RollbackPatchOnly,
			old:        map[string]string{"web": "web:$TAG", "db": "db:$TAG", "app": "app:1.2.3"},
			new:        map[string]string{"web": "web:$TAG", "db": "db:$TAG", "app": "app:1.2.4"},
			wantReason: "rollback skipped: db's image db:$TAG uses a variable, so its update level is unknown",
		},
		{
			name: "include", policy: config.RollbackPatchOnly,
			old: map[string]string{"app": "app:1.2.3"}, new: map[string]string{"app": "app:1.2.3"},
			newCompose: "include:\n  - db.yml\nservices:\n  app:\n    image: app:1.2.3\n",
			wantReason: "rollback skipped: the compose file uses include:, so its update level is unknown",
		},
		{
			name: "extends", policy: config.RollbackPatchOnly,
			old: map[string]string{"app": "app:1.2.3"}, new: map[string]string{"app": "app:1.2.3"},
			newCompose: "services:\n  app:\n    image: app:1.2.3\n    extends:\n      file: base.yml\n      service: app\n",
			wantReason: "rollback skipped: app uses extends:, so its update level is unknown",
		},
		{
			name: "multi-service: the largest step decides", policy: config.RollbackPatchOnly,
			old:        map[string]string{"app": "app:1.2.3", "db": "postgres:15", "web": "nginx:1.25.1"},
			new:        map[string]string{"app": "app:1.2.4", "db": "postgres:16", "web": "nginx:1.26.0"},
			wantReason: "rollback skipped: db 15 -> 16 is a major update",
		},
		{
			name: "multi-service: patch and digest steps together roll back", policy: config.RollbackPatchOnly,
			old:          map[string]string{"app": "app:1.2.3", "db": "postgres:16.1" + digestA, "web": "nginx:1.25"},
			new:          map[string]string{"app": "app:1.2.4", "db": "postgres:16.1" + digestB, "web": "nginx:1.25"},
			wantRollback: true,
		},
		{
			name: "always rolls back a major bump", policy: config.RollbackAlways,
			old: map[string]string{"postgres": "postgres:15"}, new: map[string]string{"postgres": "postgres:16"},
			wantRollback: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newPolicyEnv(t, tt.policy, tt.old, tt.new, tt.newCompose)
			if tt.movedEnvTag {
				env.moveTagInEnvFile(t)
			}

			env.d.DeployAllStacks(context.Background(), env.cfg)
			want := [][]string{fullUpArgs}
			if tt.wantRollback {
				want = append(want, fullUpArgs)
			}
			if got := upArgs(env.runner.calls); !slices.EqualFunc(got, want, slices.Equal) {
				t.Errorf("up calls = %v, want %v", got, want)
			}
			last := env.emitted[len(env.emitted)-1]
			wantStatus := events.StatusFailed
			if tt.wantRollback {
				wantStatus = events.StatusRolledBack
			}
			if last.Status != wantStatus {
				t.Errorf("event status = %s, want %s (%+v)", last.Status, wantStatus, last)
			}
			if !strings.Contains(last.Error, "new version failed") {
				t.Errorf("event error lost the cause: %q", last.Error)
			}
			if tt.wantReason != "" && !strings.Contains(last.Error, tt.wantReason) {
				t.Errorf("event error = %q, want it to say %q", last.Error, tt.wantReason)
			}
			if tt.wantRollback && strings.Contains(last.Error, "rollback skipped") {
				t.Errorf("a rolled-back deploy must not say it skipped the rollback: %q", last.Error)
			}

			// The failed version is held either way: no further deploy attempt.
			env.emitted = nil
			before := len(env.runner.calls)
			env.d.DeployAllStacks(context.Background(), env.cfg)
			if ups := upArgs(env.runner.calls[before:]); len(ups) != 0 {
				t.Errorf("second run: up calls %v, want none (held)", ups)
			}
			if len(env.emitted) != 1 || env.emitted[0].Status != events.StatusHeld {
				t.Errorf("second run: events %+v, want one held", env.emitted)
			}
		})
	}
}

// policyEnv is stack "mystack": last settled on old, compose now on new, deploy `up` failing.
type policyEnv struct {
	d       *Deployer
	cfg     *config.Config
	runner  *recordingRunner
	reader  *fakeCommitReader
	emitted []events.DeployEvent
}

// moveTagInEnvFile gives the stack an in-repo env file whose TAG was 1.2 at the base commit and is 2.0 now.
func (env *policyEnv) moveTagInEnvFile(t *testing.T) {
	t.Helper()
	path := filepath.Join(env.cfg.StacksBaseDir, "mystack", "app.env")
	writeFile(t, path, "TAG=2.0\n")
	env.reader.files["old-sha:"+path] = []byte("TAG=1.2\n")
	env.cfg.Stacks[0].EnvFiles = []string{path}
}

func newPolicyEnv(t *testing.T, policy config.RollbackPolicy, old, next map[string]string, newCompose string) *policyEnv {
	t.Helper()
	baseDir := t.TempDir()
	stackDir := filepath.Join(baseDir, "mystack")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if newCompose == "" {
		newCompose = composeWithImages(next)
	}
	composePath := filepath.Join(stackDir, "docker-compose.yml")
	writeFile(t, composePath, newCompose)
	writeFile(t, filepath.Join(stackDir, "Dockerfile"), "FROM scratch\n")

	stateDir := t.TempDir()
	seed := newEmptyState()
	seed.LastDeployedCommit = "old-sha"
	seed.Stacks["mystack"] = stackFileHashes{composePath: "hash-of-old"}
	seed.Images["mystack"] = serviceImageByName(old)
	if err := saveDeployState(stateDir, seed); err != nil {
		t.Fatal(err)
	}

	env := &policyEnv{runner: &recordingRunner{failFn: func(_ string, args []string) error {
		if isDeployUp(args) {
			return errors.New("new version failed to start")
		}
		return nil
	}}}
	env.reader = &fakeCommitReader{files: map[string][]byte{"old-sha:" + composePath: []byte(composeWithImages(old))}}
	env.d = New(Config{
		Runner:       env.runner,
		Outputter:    env.runner,
		CommitReader: env.reader,
		RepoDir:      baseDir,
		StateDir:     stateDir,
		EventSink:    func(e events.DeployEvent) { env.emitted = append(env.emitted, e) },
	})
	env.cfg = &config.Config{StacksBaseDir: baseDir, Stacks: []config.Stack{{Name: "mystack", Rollback: &policy}}}
	return env
}

// A global patch_only reaches a stack that sets no rollback of its own.
func TestDeployAllStacks_GlobalRollbackPatchOnlyApplies(t *testing.T) {
	env := newPolicyEnv(t, config.RollbackAlways, map[string]string{"db": "postgres:15"}, map[string]string{"db": "postgres:16"}, "")
	patchOnly := config.RollbackPatchOnly
	env.cfg.Rollback = &patchOnly
	env.cfg.Stacks[0].Rollback = nil

	env.d.DeployAllStacks(context.Background(), env.cfg)
	if got := upArgs(env.runner.calls); !slices.EqualFunc(got, [][]string{fullUpArgs}, slices.Equal) {
		t.Errorf("up calls = %v, want only the failed deploy up", got)
	}
	if last := env.emitted[len(env.emitted)-1]; last.Status != events.StatusFailed || !strings.Contains(last.Error, "db 15 -> 16 is a major update") {
		t.Errorf("last event = %+v, want failed naming the major update", last)
	}
}

func TestUpdateBeyondPatch_UnparsedComposeIsUnknown(t *testing.T) {
	if got := updateBeyondPatch(nil, serviceImageByName{"app": "app:1"}); !strings.Contains(got, "could not be parsed") {
		t.Errorf("updateBeyondPatch(nil) = %q, want the unparsed reason", got)
	}
}

// The override's images are not compared, so patch_only cannot classify a change to it.
func TestDeployAllStacks_RollbackPatchOnlySkipsTheRestoreOfAChangedOverride(t *testing.T) {
	images := map[string]string{"db": "postgres:15"}
	env := newPolicyEnv(t, config.RollbackPatchOnly, images, images, "")
	writeFile(t, filepath.Join(env.cfg.StacksBaseDir, "mystack", "docker-compose.override.yml"), composeWithImages(map[string]string{"db": "postgres:16"}))

	env.d.DeployAllStacks(context.Background(), env.cfg)
	if got := upArgs(env.runner.calls); !slices.EqualFunc(got, [][]string{fullUpArgs}, slices.Equal) {
		t.Errorf("up calls = %v, want only the failed deploy up", got)
	}
	last := env.emitted[len(env.emitted)-1]
	if want := "rollback skipped: docker-compose.override.yml changed, so the update level is unknown"; last.Status != events.StatusFailed || !strings.Contains(last.Error, want) {
		t.Errorf("last event = %+v, want failed saying %q", last, want)
	}
}

// An unchanged override still builds and includes images, which patch_only cannot classify either.
func TestDeployStack_RollbackPatchOnlyCountsWhatTheOverrideContributes(t *testing.T) {
	const build = "services:\n  job:\n    build: job\n"
	for _, tc := range []struct {
		name       string
		override   string
		edit       string
		wantReason string // "" is a rollback
	}{
		{"Dockerfile of its own build", build, "job/Dockerfile", "job is built from a Dockerfile, so its update level is unknown"},
		{"any change beside its own build", build, "stack.env", "job is built from a Dockerfile, so its update level is unknown"},
		{"included file", "include: [db.yml]\n", "db.yml", "db.yml changed, so the update level is unknown"},
		{"any change beside its include", "include: [db.yml]\n", "stack.env", "the compose override uses include:, so its update level is unknown"},
		{"extends", "services:\n  db:\n    extends:\n      file: db.yml\n      service: db\n", "stack.env", "db uses extends:, so its update level is unknown"},
		{"image with a variable", dbWithImage("postgres:${TAG}"), "stack.env", "db's image postgres:${TAG} uses a variable, so its update level is unknown"},
		{"unparseable", "services: [\n", "stack.env", "the compose override could not be parsed, so its update level is unknown"},
		{"literal image", dbWithImage("postgres:16"), "stack.env", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newInputEnv(t, composeWithImage("nginx:1.25"))
			patchOnly := config.RollbackPatchOnly
			env.stack.Rollback = &patchOnly
			env.stack.EnvFiles = []string{filepath.Join(env.dir, "stack.env")}
			env.d.repoDir = env.baseDir
			env.d.commitReader = &fakeCommitReader{files: map[string][]byte{
				"base:" + filepath.Join(env.dir, "docker-compose.yml"):          []byte(composeWithImage("nginx:1.25")),
				"base:" + filepath.Join(env.dir, "docker-compose.override.yml"): []byte(tc.override),
				"base:" + filepath.Join(env.dir, "stack.env"):                   []byte("# old\n"),
			}}
			for _, name := range []string{"stack.env", "db.yml", "job/Dockerfile"} {
				env.write(name, "# old\n")
			}
			env.write("docker-compose.override.yml", tc.override)
			env.run()
			env.state.LastDeployedCommit = "base"

			env.write(tc.edit, "# new\n")
			env.runner.calls = nil
			env.runner.failFn = func(_ string, args []string) error {
				if isDeployUp(args) {
					return errors.New("new version failed to start")
				}
				return nil
			}
			err := env.d.deployStackIfChanged(context.Background(), env.stack, env.baseDir, "", nil, env.state)

			wantUps, wantStatus := 1, events.StatusFailed
			if tc.wantReason == "" {
				wantUps, wantStatus = 2, events.StatusRolledBack
			}
			if got := len(upArgs(env.runner.calls)); got != wantUps {
				t.Errorf("up calls = %d, want %d", got, wantUps)
			}
			if last := env.emitted[len(env.emitted)-1]; last.Status != wantStatus {
				t.Errorf("event status = %s, want %s (%s)", last.Status, wantStatus, last.Error)
			}
			if tc.wantReason != "" && (err == nil || !strings.Contains(err.Error(), "rollback skipped: "+tc.wantReason)) {
				t.Errorf("err = %v, want it to say %q", err, tc.wantReason)
			}
			if _, held := env.state.heldFor("app"); !errors.Is(err, ErrNewVersionFailed) || !held {
				t.Errorf("err = %v, held = %v; want a held new-version failure", err, held)
			}
		})
	}
}
