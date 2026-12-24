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
)

const (
	oldOverride = "services:\n  sidecar:\n    image: sidecar:1\n"
	newOverride = "services:\n  sidecar:\n    image: sidecar:2\n"
)

// overrideFixture is a rollbackEnvFixture that records the contents of the -f files of the restoring up.
type overrideFixture struct {
	*rollbackEnvFixture
	stackDir string
	restored []string
	files    []string
	argv     []string
}

func newOverrideFixture(t *testing.T) *overrideFixture {
	t.Helper()
	f := &overrideFixture{rollbackEnvFixture: newRollbackEnvFixture(t)}
	f.stackDir = filepath.Join(f.baseDir, "mystack")
	failFirstUp := f.runner.failFn
	f.runner.failFn = func(dir string, args []string) error {
		if err := failFirstUp(dir, args); err != nil {
			return err
		}
		if !slices.Contains(args, "up") {
			return nil
		}
		f.argv = args
		for i, arg := range args {
			if arg == "-f" {
				content, err := os.ReadFile(args[i+1])
				if err != nil {
					return err
				}
				f.files = append(f.files, args[i+1])
				f.restored = append(f.restored, string(content))
			}
		}
		return nil
	}
	return f
}

// commit puts name into the tree of sha.
func (f *overrideFixture) commit(sha, name, content string) {
	f.cr.files[sha+":"+filepath.Join(f.stackDir, name)] = []byte(content)
}

// checkedOut puts name into the clone's working tree and its HEAD.
func (f *overrideFixture) checkedOut(t *testing.T, name, content string) {
	t.Helper()
	f.commit("HEAD", name, content)
	writeFile(t, filepath.Join(f.stackDir, name), content)
}

func (f *overrideFixture) rollBack(t *testing.T) {
	t.Helper()
	if _, err := f.deploy(t, ""); !errors.Is(err, ErrRolledBack) {
		t.Fatalf("err = %v, want ErrRolledBack", err)
	}
}

func TestRollback_RestoresTheAutoLoadedOverrideFromBaseCommit(t *testing.T) {
	for _, name := range []string{"compose.override.yml", "compose.override.yaml", "docker-compose.override.yml", "docker-compose.override.yaml"} {
		t.Run(name, func(t *testing.T) {
			f := newOverrideFixture(t)
			f.commit("old-sha", name, oldOverride)
			f.checkedOut(t, name, newOverride)

			f.rollBack(t)

			if want := []string{composeWithImage("nginx:1.25"), oldOverride}; !slices.Equal(f.restored, want) {
				t.Fatalf("restored files = %q, want %q", f.restored, want)
			}
			want := []string{"compose", "-f", f.files[0], "-f", f.files[1], "--project-directory", f.stackDir, "up", "-d", "--remove-orphans"}
			if !slices.Equal(f.argv, want) {
				t.Errorf("rollback argv = %q, want %q", f.argv, want)
			}
			for _, path := range f.files {
				if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("%s must be removed after the rollback; stat err = %v", path, err)
				}
			}
		})
	}
}

func TestRollback_RestoresAnOverrideTheFailedVersionDeleted(t *testing.T) {
	f := newOverrideFixture(t)
	f.commit("old-sha", "docker-compose.override.yml", oldOverride)

	f.rollBack(t)

	if want := []string{composeWithImage("nginx:1.25"), oldOverride}; !slices.Equal(f.restored, want) {
		t.Errorf("restored files = %q, want %q", f.restored, want)
	}
}

func TestRollback_OverrideAbsentAtTheBaseCommitIsNotPassed(t *testing.T) {
	f := newOverrideFixture(t)
	f.checkedOut(t, "docker-compose.override.yml", newOverride)

	f.rollBack(t)

	if want := []string{composeWithImage("nginx:1.25")}; !slices.Equal(f.restored, want) {
		t.Errorf("restored files = %q, want %q", f.restored, want)
	}
}

// Git does not know the file, so a deploy of the old version loaded it just the same.
func TestRollback_UntrackedOverrideIsUsedAsIs(t *testing.T) {
	f := newOverrideFixture(t)
	path := filepath.Join(f.stackDir, "docker-compose.override.yml")
	writeFile(t, path, newOverride)

	f.rollBack(t)

	if len(f.files) != 2 || f.files[1] != path {
		t.Fatalf("-f files = %q, want the restored compose file and %s", f.files, path)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("a file skipper did not write must stay: %v", err)
	}
}

// Compose loads one override only: the first name of its list.
func TestRollback_PassesOnlyTheOverrideComposePrefers(t *testing.T) {
	f := newOverrideFixture(t)
	f.commit("old-sha", "compose.override.yaml", oldOverride)
	f.commit("old-sha", "docker-compose.override.yml", newOverride)

	f.rollBack(t)

	if want := []string{composeWithImage("nginx:1.25"), oldOverride}; !slices.Equal(f.restored, want) {
		t.Errorf("restored files = %q, want %q", f.restored, want)
	}
}

func TestRollback_ProjectDirectoryPassesNoOverride(t *testing.T) {
	f := newOverrideFixture(t)
	f.stack.ProjectDirectory = t.TempDir()
	f.commit("old-sha", "docker-compose.override.yml", oldOverride)
	f.checkedOut(t, "docker-compose.override.yml", newOverride)

	f.rollBack(t)

	if len(f.files) != 1 {
		t.Fatalf("-f files = %q, want the restored compose file only", f.files)
	}
	want := []string{"compose", "-f", f.files[0], "--project-directory", f.stack.ProjectDirectory, "up", "-d", "--remove-orphans"}
	if !slices.Equal(f.argv, want) {
		t.Errorf("rollback argv = %q, want %q", f.argv, want)
	}
}

// "Unknown" must not read as "absent": --remove-orphans would delete the override's services.
func TestRollback_UnreadableOverrideListFailsTheRollback(t *testing.T) {
	f := newOverrideFixture(t)
	f.cr.listErr = errors.New("git is broken")

	_, err := f.deploy(t, "")

	if errors.Is(err, ErrRolledBack) || !errors.Is(err, f.cr.listErr) || !strings.Contains(err.Error(), "rollback also failed") {
		t.Fatalf("err = %v, want a failed rollback caused by the git error", err)
	}
	if f.argv != nil {
		t.Errorf("no restoring up may run, got %q", f.argv)
	}
}

func TestOverrideAtCommit_OutsideTheCloneIsUsedAsIs(t *testing.T) {
	stackDir := t.TempDir()
	d := New(Config{Runner: &recordingRunner{}, CommitReader: &fakeCommitReader{}, RepoDir: t.TempDir(), StateDir: t.TempDir()})
	run := stackRun{composePath: filepath.Join(stackDir, "docker-compose.yml")}

	path, _, err := d.overrideAtCommit(context.Background(), run, "old-sha")
	if err != nil || path != "" {
		t.Fatalf("no override: got %q, %v, want none", path, err)
	}

	want := filepath.Join(stackDir, "docker-compose.override.yml")
	writeFile(t, want, newOverride)
	path, cleanup, err := d.overrideAtCommit(context.Background(), run, "old-sha")
	if err != nil {
		t.Fatal(err)
	}
	cleanup()
	if path != want {
		t.Errorf("override = %q, want %q", path, want)
	}
	if _, err := os.Stat(want); err != nil {
		t.Errorf("a host file must survive the cleanup: %v", err)
	}
}

// Self-heal ups with --remove-orphans too, so it must not drop the override's services.
func TestHealStack_RestoresTheOverrideWithTheComposeFile(t *testing.T) {
	r := &recordingRunner{}
	cfg := healConfig(t, "web")
	stackDir := filepath.Join(cfg.StacksBaseDir, "web")
	composePath := filepath.Join(stackDir, "docker-compose.yml")
	overridePath := filepath.Join(stackDir, "docker-compose.override.yml")
	cr := &fakeCommitReader{files: map[string][]byte{
		"v1:" + composePath:  []byte(composeWithImage("nginx:1.25")),
		"v1:" + overridePath: []byte(oldOverride),
	}}
	d := New(Config{Runner: r, CommitReader: cr, RepoDir: cfg.StacksBaseDir, StateDir: t.TempDir()})
	recordDeployed(t, d, cfg, "web", "v1")
	writeFile(t, composePath, composeWithImage("nginx:1.27"))

	var applied []string
	r.failFn = func(_ string, args []string) error {
		for i, arg := range args {
			if arg == "-f" {
				content, err := os.ReadFile(args[i+1])
				if err != nil {
					return err
				}
				applied = append(applied, string(content))
			}
		}
		return nil
	}
	if ran, err := d.HealStack(context.Background(), &config.Config{StacksBaseDir: cfg.StacksBaseDir, Stacks: cfg.Stacks}, "web", nil); !ran || err != nil {
		t.Fatalf("ran = %v, err = %v, want a heal", ran, err)
	}
	if want := []string{composeWithImage("nginx:1.25"), oldOverride}; !slices.Equal(applied, want) {
		t.Errorf("heal applied %q, want %q", applied, want)
	}
}
