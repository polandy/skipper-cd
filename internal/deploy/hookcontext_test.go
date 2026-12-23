package deploy

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/polandy/skipper-cd/internal/config"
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
			d := New(Config{Runner: runner, CommitReader: &fakeCommitReader{head: "head-sha"}, RepoDir: baseDir, StateDir: t.TempDir()})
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
