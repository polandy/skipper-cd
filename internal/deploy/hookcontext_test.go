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

// hookContextOf returns the deploy-context variables of a hook call, in the order skipper appends them.
func hookContextOf(env []string) []string {
	var out []string
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		switch name {
		case hookEnvCommit, hookEnvChangeKinds, hookEnvImageChanges, hookEnvUpdateLevel:
			out = append(out, kv)
		}
	}
	return out
}

func TestDeployStack_HooksLearnWhatIsDeployed(t *testing.T) {
	const twoServices = "services:\n  app:\n    image: %app\n  db:\n    image: %db\n"
	two := func(app, db string) string {
		return strings.NewReplacer("%app", app, "%db", db).Replace(twoServices)
	}
	built := "services:\n  app:\n    build: .\n"

	for _, tc := range []struct {
		name       string
		oldCompose string // "" is a first deploy
		newCompose string
		envChange  bool
		kinds      string
		images     string
		level      string
	}{
		{"patch bump", composeWithImage("nginx:1.25.1"), composeWithImage("nginx:1.25.2"), false, "compose", "app=nginx:1.25.1->nginx:1.25.2", "patch"},
		{"major bump", composeWithImage("postgres:16"), composeWithImage("postgres:17"), false, "compose", "app=postgres:16->postgres:17", "major"},
		{"two services, highest level wins", two("nginx:1.25.1", "postgres:16.4"), two("nginx:1.25.2", "postgres:16.6"), false, "compose", "app=nginx:1.25.1->nginx:1.25.2\ndb=postgres:16.4->postgres:16.6", "minor"},
		{"removed service", two("nginx:1.25", "postgres:16"), composeWithImage("nginx:1.25"), false, "compose", "db=postgres:16->", "unclassifiable"},
		{"env file only", composeWithImage("nginx:1.25"), composeWithImage("nginx:1.25"), true, "env", "", ""},
		{"env file with an interpolated image", composeWithImage("nginx:${TAG}"), composeWithImage("nginx:${TAG}"), true, "env", "", "unclassifiable"},
		{"built service", built, built, true, "env", "", "unclassifiable"},
		{"compose and env file", composeWithImage("nginx:1.25.1"), composeWithImage("nginx:1.25.2"), true, "compose,env", "app=nginx:1.25.1->nginx:1.25.2", "patch"},
		{"first deploy", "", composeWithImage("nginx:1.25"), false, "compose,env", "app=->nginx:1.25", "unclassifiable"},
		{"compose file does not parse", composeWithImage("nginx:1.25"), "services: [\n", false, "compose", "", "unclassifiable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			baseDir, stackDir := hookStackDir(t, "web")
			composePath := filepath.Join(stackDir, "docker-compose.yml")
			envFile := filepath.Join(stackDir, "stack.env")
			writeFile(t, filepath.Join(stackDir, "Dockerfile"), "FROM scratch\n")
			writeFile(t, envFile, "TAG=1\n")
			stack := config.Stack{Name: "web", EnvFiles: []string{envFile}, Hooks: config.Hooks{PreDeploy: []string{"before"}, PostDeploy: []string{"after"}}}
			runner := &recordingRunner{}
			commits := &fakeCommitReader{head: "head-sha", files: map[string][]byte{"base:" + composePath: []byte(tc.oldCompose)}}
			d := New(Config{Runner: runner, CommitReader: commits, RepoDir: baseDir, StateDir: t.TempDir()})
			state := newEmptyState()
			deploy := func() {
				t.Helper()
				if err := d.deployStackIfChanged(context.Background(), stack, baseDir, "", nil, state); err != nil {
					t.Fatal(err)
				}
			}
			if tc.oldCompose != "" {
				writeFile(t, composePath, tc.oldCompose)
				deploy()
				state.LastDeployedCommit = "base"
				runner.calls = nil
			}
			writeFile(t, composePath, tc.newCompose)
			if tc.envChange {
				writeFile(t, envFile, "TAG=2\n")
			}
			deploy()

			want := []string{
				"SKIPPER_COMMIT=head-sha",
				"SKIPPER_CHANGE_KINDS=" + tc.kinds,
				"SKIPPER_IMAGE_CHANGES=" + tc.images,
				"SKIPPER_UPDATE_LEVEL=" + tc.level,
			}
			for _, hook := range []string{"before", "after"} {
				i := indexOfShellCommand(runner.calls, hook)
				if i < 0 {
					t.Fatalf("hook %q did not run", hook)
				}
				if got := hookContextOf(runner.calls[i].env); !slices.Equal(got, want) {
					t.Errorf("hook %q env = %q, want %q", hook, got, want)
				}
			}
			i := indexOfCompose(runner.calls, "up")
			if i < 0 {
				t.Fatal("compose up did not run")
			}
			if got := hookContextOf(runner.calls[i].env); len(got) != 0 {
				t.Errorf("compose calls must not get the hook variables, got %q", got)
			}
		})
	}
}

// An image in an included or extended file is not in the parsed compose file, so it must not read as "no image change".
func TestDeployStack_HookUpdateLevelUnclassifiableForOtherFiles(t *testing.T) {
	const app = "services:\n  app:\n    image: nginx:1.25\n"
	for _, tc := range []struct {
		name     string
		compose  string
		other    [2]string // content of db.yml before and after
		env      [2]string
		wantKind string
	}{
		{"included file changes", "include: [db.yml]\n" + app, [2]string{dbWithImage("postgres:16"), dbWithImage("postgres:17")}, [2]string{"TAG=1\n", "TAG=1\n"}, "watch"},
		{"env file moves an image in an included file", "include: [db.yml]\n" + app, [2]string{dbWithImage("postgres:${TAG}"), dbWithImage("postgres:${TAG}")}, [2]string{"TAG=16\n", "TAG=17\n"}, "env"},
		{"env file moves an image in an extended file", app + "  db:\n    extends:\n      file: db.yml\n      service: db\n", [2]string{dbWithImage("postgres:${TAG}"), dbWithImage("postgres:${TAG}")}, [2]string{"TAG=16\n", "TAG=17\n"}, "env"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			baseDir, stackDir := hookStackDir(t, "web")
			included := filepath.Join(stackDir, "db.yml")
			envFile := filepath.Join(stackDir, "stack.env")
			writeFile(t, filepath.Join(stackDir, "docker-compose.yml"), tc.compose)
			stack := config.Stack{Name: "web", EnvFiles: []string{envFile}, Hooks: config.Hooks{PreDeploy: []string{"before"}}}
			runner := &recordingRunner{}
			d := newDeployerWithRunner(runner)
			state := newEmptyState()
			for i := range tc.other {
				writeFile(t, included, tc.other[i])
				writeFile(t, envFile, tc.env[i])
				runner.calls = nil
				if err := d.deployStackIfChanged(context.Background(), stack, baseDir, "", nil, state); err != nil {
					t.Fatal(err)
				}
			}

			i := indexOfShellCommand(runner.calls, "before")
			if i < 0 {
				t.Fatal("hook did not run")
			}
			want := []string{"SKIPPER_COMMIT=", "SKIPPER_CHANGE_KINDS=" + tc.wantKind, "SKIPPER_IMAGE_CHANGES=", "SKIPPER_UPDATE_LEVEL=unclassifiable"}
			if got := hookContextOf(runner.calls[i].env); !slices.Equal(got, want) {
				t.Errorf("hook env = %q, want %q", got, want)
			}
		})
	}
}

func dbWithImage(image string) string {
	return "services:\n  db:\n    image: " + image + "\n"
}

// lastHookEnv returns the value each variable has for the shell: the last assignment wins.
func lastHookEnv(env []string) map[string]string {
	out := map[string]string{}
	for _, kv := range env {
		name, value, _ := strings.Cut(kv, "=")
		out[name] = value
	}
	return out
}

func TestDeployStack_HookUpdateLevelNeverEmptyWhenAnImageCanMove(t *testing.T) {
	const (
		app      = "services:\n  app:\n    image: nginx:1.25\n"
		labelled = app + "    labels: [a=b]\n"
		tagged   = "services:\n  app:\n    image: nginx:${TAG}\n"
		extended = app + "  db:\n    extends:\n      file: db.yml\n      service: pg16\n"
	)
	sidecar := func(appImage, dbImage string) string {
		return composeWithImage(appImage) + "  db:\n    image: " + dbImage + "\n"
	}

	for _, tc := range []struct {
		name    string
		compose [2]string // before and after
		watched [2]string // content of a watched .env
		vars    [2]string // content of the vars file
		dropEnv bool      // the second env file leaves the stack
		unread  bool      // the previously deployed compose file cannot be read
		kinds   string
		level   string
	}{
		{name: "label only", compose: [2]string{app, labelled}, kinds: "compose"},
		{name: "previous compose file unreadable", compose: [2]string{app, labelled}, unread: true, kinds: "compose", level: "unclassifiable"},
		{name: "extended service switched", compose: [2]string{extended, strings.Replace(extended, "pg16", "pg17", 1)}, kinds: "compose", level: "unclassifiable"},
		{name: "extends dropped", compose: [2]string{extended, app}, kinds: "compose,watch", level: "unclassifiable"},
		{name: "include dropped", compose: [2]string{"include: [db.yml]\n" + app, app}, kinds: "compose,watch", level: "unclassifiable"},
		{name: "built service dropped", compose: [2]string{app + "  job:\n    build: .\n", app}, kinds: "compose,watch", level: "unclassifiable"},
		{name: "watched .env with an interpolated image", compose: [2]string{tagged, tagged}, watched: [2]string{"TAG=16\n", "TAG=17\n"}, kinds: "watch", level: "unclassifiable"},
		{name: "vars file with an interpolated image", compose: [2]string{tagged, tagged}, vars: [2]string{"TAG=16\n", "TAG=17\n"}, kinds: "vars", level: "unclassifiable"},
		{name: "vars file with a literal image", compose: [2]string{app, app}, vars: [2]string{"A=1\n", "A=2\n"}, kinds: "vars"},
		{name: "env file removed with an interpolated image", compose: [2]string{tagged, tagged + "    labels: [a=b]\n"}, dropEnv: true, kinds: "compose,watch", level: "unclassifiable"},
		{name: "floating sidecar is pulled along", compose: [2]string{sidecar("nginx:1.25.1", "mariadb:latest"), sidecar("nginx:1.25.2", "mariadb:latest")}, kinds: "compose", level: "unclassifiable"},
		{name: "digest-pinned sidecar cannot move", compose: [2]string{sidecar("nginx:1.25.1", "mariadb:latest@sha256:abc"), sidecar("nginx:1.25.2", "mariadb:latest@sha256:abc")}, kinds: "compose", level: "patch"},
		{name: "floating tag without a pull", compose: [2]string{sidecar("nginx:1.25", "mariadb:latest"), sidecar("nginx:1.25", "mariadb:latest") + "    labels: [a=b]\n"}, kinds: "compose"},
		{name: "another digest algorithm", compose: [2]string{composeWithImage("app:1.2.3@sha512:aaa"), composeWithImage("app:1.2.3@sha512:bbb")}, kinds: "compose", level: "unclassifiable"},
		{name: "another digest algorithm beside a patch bump", compose: [2]string{sidecar("nginx:1.25.1", "app:1.2.3@sha512:aaa"), sidecar("nginx:1.25.2", "app:1.2.3@sha512:bbb")}, kinds: "compose", level: "unclassifiable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			baseDir, stackDir := hookStackDir(t, "web")
			composePath := filepath.Join(stackDir, "docker-compose.yml")
			envFiles := []string{filepath.Join(stackDir, "a.env"), filepath.Join(stackDir, "b.env")}
			varsFile := filepath.Join(t.TempDir(), "vars.env")
			watchDir := filepath.Join(stackDir, "watched")
			if err := os.Mkdir(watchDir, 0o755); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"Dockerfile", "db.yml"} {
				writeFile(t, filepath.Join(stackDir, name), dbWithImage("postgres:16"))
			}
			for _, f := range envFiles {
				writeFile(t, f, "A=1\n")
			}
			stack := config.Stack{Name: "web", EnvFiles: envFiles, WatchDirs: []string{watchDir}, Hooks: config.Hooks{PreDeploy: []string{"before"}}}
			runner := &recordingRunner{}
			commits := &fakeCommitReader{files: map[string][]byte{"base:" + composePath: []byte(tc.compose[0])}}
			if tc.unread {
				commits.fileErr = errors.New("no such commit")
			}
			d := New(Config{Runner: runner, CommitReader: commits, RepoDir: baseDir, StateDir: t.TempDir()})
			state := newEmptyState()
			for i := range tc.compose {
				writeFile(t, composePath, tc.compose[i])
				writeFile(t, filepath.Join(watchDir, ".env"), tc.watched[i])
				writeFile(t, varsFile, tc.vars[i])
				if i == 1 && tc.dropEnv {
					stack.EnvFiles = envFiles[:1]
				}
				runner.calls = nil
				if err := d.deployStackIfChanged(context.Background(), stack, baseDir, varsFile, nil, state); err != nil {
					t.Fatal(err)
				}
				state.LastDeployedCommit = "base"
			}

			i := indexOfShellCommand(runner.calls, "before")
			if i < 0 {
				t.Fatal("hook did not run")
			}
			got := lastHookEnv(runner.calls[i].env)
			if got[hookEnvChangeKinds] != tc.kinds || got[hookEnvUpdateLevel] != tc.level {
				t.Errorf("kinds, level = %q, %q; want %q, %q", got[hookEnvChangeKinds], got[hookEnvUpdateLevel], tc.kinds, tc.level)
			}
		})
	}
}

func TestDeployStack_HookVariablesOverrideEnvFiles(t *testing.T) {
	baseDir, stackDir := hookStackDir(t, "web")
	envFile := filepath.Join(stackDir, "stack.env")
	writeFile(t, envFile, "SKIPPER_COMMIT=forged\nSKIPPER_CHANGE_KINDS=forged\nSKIPPER_IMAGE_CHANGES=forged\nSKIPPER_UPDATE_LEVEL=forged\n")
	stack := config.Stack{Name: "web", EnvFiles: []string{envFile}, Hooks: config.Hooks{PreDeploy: []string{"before"}}}
	runner := &recordingRunner{}
	d := New(Config{Runner: runner, CommitReader: &fakeCommitReader{head: "head-sha"}, RepoDir: baseDir, StateDir: t.TempDir()})

	if err := d.deployStackIfChanged(context.Background(), stack, baseDir, "", nil, newEmptyState()); err != nil {
		t.Fatal(err)
	}

	i := indexOfShellCommand(runner.calls, "before")
	if i < 0 {
		t.Fatal("hook did not run")
	}
	got := lastHookEnv(runner.calls[i].env)
	want := map[string]string{
		hookEnvCommit:       "head-sha",
		hookEnvChangeKinds:  "compose,env",
		hookEnvImageChanges: "app=->nginx:1.25",
		hookEnvUpdateLevel:  "unclassifiable",
	}
	for name, value := range want {
		if got[name] != value {
			t.Errorf("%s = %q, want %q", name, got[name], value)
		}
	}
}

// The image lines compare with the recorded version, which a failed deploy may not have left running.
func TestDeployStack_HookUpdateLevelAfterADeployThatMayStillRun(t *testing.T) {
	never := config.RollbackNever
	failOn := func(word string) func(string, []string) error {
		return func(_ string, args []string) error {
			if slices.Contains(args, word) {
				return errors.New("simulated failure of " + word)
			}
			return nil
		}
	}
	for _, tc := range []struct {
		name      string
		rollback  *config.RollbackPolicy
		postHook  []string
		failFn    func(string, []string) error
		health    string // of the first deploy; the next one is healthy
		wantErr   error  // of the first deploy
		nextImage string
		level     string
	}{
		{name: "rollback disabled", rollback: &never, postHook: []string{"smoke"}, failFn: failOn("smoke"), health: "healthy", wantErr: ErrNewVersionFailed, nextImage: "nginx:1.25", level: "unclassifiable"},
		{name: "failed rollback", failFn: failOn("up"), health: "healthy", wantErr: ErrRollbackUnhealthy, nextImage: "nginx:1.25", level: "unclassifiable"},
		{name: "still starting", health: "starting", wantErr: errStillStarting, nextImage: "nginx:1.25", level: "unclassifiable"},
		{name: "successful deploy", health: "healthy", nextImage: "nginx:1.26"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newReadinessEnv(t)
			env.state.Images["mystack"] = serviceImageByName{"app": "nginx:1.25"}
			stack := config.Stack{Name: "mystack", Rollback: tc.rollback, Hooks: config.Hooks{PreDeploy: []string{"before"}, PostDeploy: tc.postHook}}
			env.runner.failFn = tc.failFn
			env.health(func(int) containerLine { return appContainer("running", tc.health, 0) })
			if err := env.deploy(t, stack); !errors.Is(err, tc.wantErr) {
				t.Fatalf("setup: err = %v, want %v", err, tc.wantErr)
			}

			env.runner.calls, env.runner.failFn = nil, nil
			env.health(func(int) containerLine { return appContainer("running", "healthy", 0) })
			writeFile(t, filepath.Join(env.baseDir, "mystack", "docker-compose.yml"), composeWithHealthcheck(tc.nextImage)+"    labels: [a=b]\n")
			if err := env.deploy(t, stack); err != nil {
				t.Fatal(err)
			}

			i := indexOfShellCommand(env.runner.calls, "before")
			if i < 0 {
				t.Fatal("hook did not run")
			}
			got := lastHookEnv(env.runner.calls[i].env)
			if got[hookEnvImageChanges] != "" || got[hookEnvUpdateLevel] != tc.level {
				t.Errorf("images, level = %q, %q; want \"\", %q", got[hookEnvImageChanges], got[hookEnvUpdateLevel], tc.level)
			}
		})
	}
}

// The override's images are in no image line, so any change to it may move one.
func TestDeployStack_HookUpdateLevelUnclassifiableForAChangedOverride(t *testing.T) {
	env := newInputEnv(t, composeWithImage("postgres:16"))
	env.stack.Hooks = config.Hooks{PreDeploy: []string{"before"}}
	commits := &fakeCommitReader{files: map[string][]byte{"base:" + filepath.Join(env.dir, "docker-compose.yml"): []byte(composeWithImage("postgres:16"))}}
	env.d.commitReader = commits
	env.expectRun("first run", events.StatusSuccess, "pull", "up")
	env.state.LastDeployedCommit = "base"

	for _, step := range []struct {
		name string
		edit func()
	}{
		{"added", func() { env.write("docker-compose.override.yml", composeWithImage("postgres:17")) }},
		{"changed", func() { env.write("docker-compose.override.yml", composeWithImage("postgres:18")) }},
		{"deleted", func() { env.remove("docker-compose.override.yml") }},
	} {
		step.edit()
		env.runner.calls = nil
		env.expectRun(step.name, events.StatusSuccess, "up")
		i := indexOfShellCommand(env.runner.calls, "before")
		if i < 0 {
			t.Fatalf("%s: hook did not run", step.name)
		}
		if got := lastHookEnv(env.runner.calls[i].env)[hookEnvUpdateLevel]; got != "unclassifiable" {
			t.Errorf("%s: update level = %q, want unclassifiable", step.name, got)
		}
	}
}

// The unchanged override contributes images too, so what moves them must not read as "no image change".
func TestDeployStack_HookUpdateLevelCountsWhatTheOverrideContributes(t *testing.T) {
	const literal = "services:\n  db:\n    image: postgres:16.1\n"
	for _, tc := range []struct {
		name     string
		override string
		edit     [2]string // file and its new content
		kinds    string
		level    string
	}{
		{"included file", "include: [db.yml]\n", [2]string{"db.yml", dbWithImage("postgres:17")}, "watch", "unclassifiable"},
		{"extended file", "services:\n  db:\n    extends:\n      file: db.yml\n      service: db\n", [2]string{"db.yml", dbWithImage("postgres:17")}, "watch", "unclassifiable"},
		{"Dockerfile of its own build", "services:\n  job:\n    build: job\n", [2]string{"job/Dockerfile", "FROM alpine:3.21\n"}, "build", "unclassifiable"},
		{"interpolated image", dbWithImage("postgres:${TAG}"), [2]string{"stack.env", "TAG=17\n"}, "env", "unclassifiable"},
		{"unparseable", "services: [\n", [2]string{"stack.env", "TAG=17\n"}, "env", "unclassifiable"},
		{"floating tag pulled along", composeWithImage("nginx:latest"), [2]string{"docker-compose.yml", composeWithImage("nginx:1.25.2")}, "compose", "unclassifiable"},
		{"literal image, env file changes", literal, [2]string{"stack.env", "TAG=17\n"}, "env", ""},
		{"literal image, patch bump beside it", literal, [2]string{"docker-compose.yml", composeWithImage("nginx:1.25.2")}, "compose", "patch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := composeWithImage("nginx:1.25.1")
			env := newInputEnv(t, base)
			env.d.commitReader = &fakeCommitReader{files: map[string][]byte{"base:" + filepath.Join(env.dir, "docker-compose.yml"): []byte(base)}}
			env.stack.Hooks = config.Hooks{PreDeploy: []string{"before"}}
			env.stack.EnvFiles = []string{filepath.Join(env.dir, "stack.env")}
			env.write("stack.env", "TAG=16\n")
			env.write("db.yml", dbWithImage("postgres:16"))
			env.write("job/Dockerfile", "FROM alpine:3.20\n")
			env.write("docker-compose.override.yml", tc.override)
			env.run()
			env.state.LastDeployedCommit = "base"

			env.write(tc.edit[0], tc.edit[1])
			env.runner.calls = nil
			env.run()
			i := indexOfShellCommand(env.runner.calls, "before")
			if i < 0 {
				t.Fatal("hook did not run")
			}
			got := lastHookEnv(env.runner.calls[i].env)
			if got[hookEnvChangeKinds] != tc.kinds || got[hookEnvUpdateLevel] != tc.level {
				t.Errorf("kinds, level = %q, %q; want %q, %q", got[hookEnvChangeKinds], got[hookEnvUpdateLevel], tc.kinds, tc.level)
			}
		})
	}
}
