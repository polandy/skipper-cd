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
	"github.com/polandy/skipper-cd/internal/redact"
)

// rollbackEnvFixture is a stack in a clone whose compose file is unchanged since old-sha and whose first up fails.
type rollbackEnvFixture struct {
	baseDir string
	stack   config.Stack
	cr      *fakeCommitReader
	runner  *recordingRunner
	secrets *redact.Secrets
	d       *Deployer
	state   *persistedState
}

func newRollbackEnvFixture(t *testing.T) *rollbackEnvFixture {
	t.Helper()
	baseDir := t.TempDir()
	stackDir := filepath.Join(baseDir, "mystack")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	composePath := filepath.Join(stackDir, "docker-compose.yml")
	writeFile(t, composePath, composeWithImage("nginx:1.25"))

	f := &rollbackEnvFixture{
		baseDir: baseDir,
		stack:   config.Stack{Name: "mystack"},
		cr: &fakeCommitReader{unheld: map[string]error{}, files: map[string][]byte{
			"old-sha:" + composePath: []byte(composeWithImage("nginx:1.25")),
		}},
		secrets: redact.New(),
		state: &persistedState{
			Stacks:             map[string]stackFileHashes{"mystack": {"old": "oldhash"}},
			Images:             map[string]serviceImageByName{},
			LastDeployedCommit: "old-sha",
		},
	}
	ups := 0
	f.runner = &recordingRunner{failFn: func(_ string, args []string) error {
		if slices.Contains(args, "up") {
			ups++
			if ups == 1 {
				return errors.New("new env broke the service")
			}
		}
		return nil
	}}
	f.d = New(Config{Runner: f.runner, CommitReader: f.cr, RepoDir: baseDir, StateDir: t.TempDir(), Secrets: f.secrets})
	return f
}

// deploy runs the stack with varsFile and returns the error and the env of every up, in order.
func (f *rollbackEnvFixture) deploy(t *testing.T, varsFile string) ([][]string, error) {
	t.Helper()
	baseEnv, err := BaseEnv(varsFile)
	if err != nil {
		t.Fatal(err)
	}
	err = f.d.deployStackIfChanged(context.Background(), f.stack, f.baseDir, varsFile, baseEnv, f.state)
	var upEnvs [][]string
	for _, c := range f.runner.calls {
		if slices.Contains(c.args, "up") {
			upEnvs = append(upEnvs, c.env)
		}
	}
	return upEnvs, err
}

func TestRollback_RestoresEnvFileFromBaseCommit(t *testing.T) {
	f := newRollbackEnvFixture(t)
	envPath := filepath.Join(f.baseDir, "mystack", "app.env")
	writeFile(t, envPath, "DB_PASSWORD=new-broken-secret\n")
	f.stack.EnvFiles = []string{envPath}
	f.cr.files["old-sha:"+envPath] = []byte("DB_PASSWORD=old-good-secret\n")

	ups, err := f.deploy(t, "")

	if !errors.Is(err, ErrRolledBack) {
		t.Fatalf("want an error wrapping ErrRolledBack, got %v", err)
	}
	if len(ups) != 2 {
		t.Fatalf("want the failed up and the rollback up, got %d ups", len(ups))
	}
	if !slices.Contains(ups[0], "DB_PASSWORD=new-broken-secret") {
		t.Errorf("the deploy up must use the clone's env file, env = %v", ups[0])
	}
	rollbackEnv := ups[1]
	if !slices.Contains(rollbackEnv, "DB_PASSWORD=old-good-secret") || slices.Contains(rollbackEnv, "DB_PASSWORD=new-broken-secret") {
		t.Errorf("the rollback up must use the base commit's env file only, env = %v", rollbackEnv)
	}
	if got, _ := os.ReadFile(envPath); string(got) != "DB_PASSWORD=new-broken-secret\n" {
		t.Errorf("the clone's env file must stay at HEAD, got %q", got)
	}
	if masked := f.secrets.Text("old-good-secret"); strings.Contains(masked, "old-good-secret") {
		t.Errorf("the restored secret value must be registered for masking, Text = %q", masked)
	}
}

func TestRollback_RestoresVarsFileFromBaseCommit(t *testing.T) {
	f := newRollbackEnvFixture(t)
	varsPath := filepath.Join(f.baseDir, "vars.env")
	writeFile(t, varsPath, "DOMAIN=broken.example\n")
	f.cr.files["old-sha:"+varsPath] = []byte("DOMAIN=good.example\n")

	ups, err := f.deploy(t, varsPath)

	if !errors.Is(err, ErrRolledBack) {
		t.Fatalf("want an error wrapping ErrRolledBack, got %v", err)
	}
	if len(ups) != 2 {
		t.Fatalf("want the failed up and the rollback up, got %d ups", len(ups))
	}
	if !slices.Contains(ups[0], "DOMAIN=broken.example") {
		t.Errorf("the deploy up must use the clone's vars_file, env = %v", ups[0])
	}
	if !slices.Contains(ups[1], "DOMAIN=good.example") || slices.Contains(ups[1], "DOMAIN=broken.example") {
		t.Errorf("the rollback up must use the base commit's vars_file only, env = %v", ups[1])
	}
}

func TestRollback_UnchangedEnvFileStaysUntouched(t *testing.T) {
	f := newRollbackEnvFixture(t)
	envPath := filepath.Join(f.baseDir, "mystack", "app.env")
	writeFile(t, envPath, "TOKEN=same\n")
	f.stack.EnvFiles = []string{envPath}
	f.cr.files["old-sha:"+envPath] = []byte("TOKEN=same\n")
	before, err := os.Stat(envPath)
	if err != nil {
		t.Fatal(err)
	}

	ups, err := f.deploy(t, "")

	if !errors.Is(err, ErrRolledBack) {
		t.Fatalf("want an error wrapping ErrRolledBack, got %v", err)
	}
	if len(ups) != 2 || !slices.Contains(ups[1], "TOKEN=same") {
		t.Fatalf("the rollback up must carry the unchanged env, ups = %v", ups)
	}
	after, err := os.Stat(envPath)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(envPath); string(got) != "TOKEN=same\n" || !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("the clone's env file must not be rewritten, content %q, mtime %v -> %v", got, before.ModTime(), after.ModTime())
	}
}

func TestRollback_EnvFileOutsideCloneIsUsedAsIs(t *testing.T) {
	f := newRollbackEnvFixture(t)
	hostEnv := filepath.Join(t.TempDir(), "host.env")
	writeFile(t, hostEnv, "API_KEY=host-value\n")
	f.stack.EnvFiles = []string{hostEnv}

	// No old-sha entry for hostEnv: reading it from Git would fail the rollback.
	ups, err := f.deploy(t, "")

	if !errors.Is(err, ErrRolledBack) {
		t.Fatalf("want an error wrapping ErrRolledBack, got %v", err)
	}
	if len(ups) != 2 || !slices.Contains(ups[1], "API_KEY=host-value") {
		t.Fatalf("the rollback up must use the host env file as is, ups = %v", ups)
	}
}

func TestRollback_EnvFileMissingAtBaseCommitFailsTheRollback(t *testing.T) {
	f := newRollbackEnvFixture(t)
	envPath := filepath.Join(f.baseDir, "mystack", "app.env")
	writeFile(t, envPath, "NEW=1\n")
	f.stack.EnvFiles = []string{envPath}

	ups, err := f.deploy(t, "")

	if errors.Is(err, ErrRolledBack) || !errors.Is(err, ErrNewVersionFailed) {
		t.Fatalf("want a failed rollback that holds the change, got %v", err)
	}
	if !strings.Contains(err.Error(), "rollback also failed") || !strings.Contains(err.Error(), "mystack/app.env") {
		t.Errorf("the error must name the env file the restore could not read, got %v", err)
	}
	if len(ups) != 1 {
		t.Errorf("no rollback up may run with a half-restored env, got %d ups", len(ups))
	}
}

func TestEnvAtCommit_CleanupRemovesRestoredFiles(t *testing.T) {
	f := newRollbackEnvFixture(t)
	envPath := filepath.Join(f.baseDir, "mystack", "app.env")
	writeFile(t, envPath, "A=new\n")
	f.stack.EnvFiles = []string{envPath}
	f.cr.files["old-sha:"+envPath] = []byte("A=old\n")
	run := newStackRun(f.stack, f.baseDir, nil)

	restored, cleanup, err := f.d.envAtCommit(context.Background(), run, "old-sha")
	if err != nil {
		t.Fatal(err)
	}
	tmp := restored.stack.EnvFiles[0]
	if tmp == envPath || run.stack.EnvFiles[0] != envPath {
		t.Fatalf("restore must point the copy at a temp file and leave the run alone, got %q / %q", tmp, run.stack.EnvFiles[0])
	}
	info, err := os.Stat(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("a restored env file holds secrets and must be 0600, got %o", perm)
	}
	cleanup()
	if _, err := os.Stat(tmp); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("cleanup must remove the restored file, stat err = %v", err)
	}
}
