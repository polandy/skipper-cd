package git

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/config"
)

type recordingRunner struct {
	calls     []runCall
	originURL string // what `git remote get-url origin` answers
}

type runCall struct {
	dir  string
	name string
	args []string
}

func (r *recordingRunner) Run(_ context.Context, dir string, _ []string, name string, args ...string) error {
	r.calls = append(r.calls, runCall{dir: dir, name: name, args: args})
	return nil
}

func (r *recordingRunner) Output(_ context.Context, _ string, _ string, args ...string) ([]byte, error) {
	if slices.Equal(args, []string{"remote", "get-url", "origin"}) {
		return []byte(r.originURL + "\n"), nil
	}
	return nil, nil
}

func TestSync_ClonesWhenRepoDirDoesNotExist(t *testing.T) {
	repoDir := filepath.Join(t.TempDir(), "repo") // does not exist yet
	runner := &recordingRunner{}
	s := newRepoSyncWithRunner(runner, "ssh://git@example.com/repo.git", repoDir, "master")

	if err := s.Sync(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(runner.calls) == 0 {
		t.Fatal("expected git clone to be called")
	}
	assertArgPresent(t, runner.calls[0].args, "clone")
}

func TestSync_PullsWhenCloneExists(t *testing.T) {
	repoDir := makeFakeClone(t) // contains a .git directory
	runner := &recordingRunner{}
	s := newRepoSyncWithRunner(runner, "ssh://git@example.com/repo.git", repoDir, "master")

	if err := s.Sync(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(runner.calls) < 3 {
		t.Fatalf("expected at least 3 git calls (set-url + fetch + reset), got %d", len(runner.calls))
	}
	assertArgPresent(t, runner.calls[1].args, "fetch")
	assertArgPresent(t, runner.calls[2].args, "reset")
	assertArgPresent(t, runner.calls[2].args, "--quiet")
	if runner.calls[1].dir != repoDir {
		t.Errorf("expected fetch in %s, got %s", repoDir, runner.calls[1].dir)
	}
}

func TestSync_PullIsLoggedAtDebugLevel(t *testing.T) {
	repoDir := makeFakeClone(t)

	sync := func(level slog.Level) string {
		var buf bytes.Buffer
		prev := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: level})))
		defer slog.SetDefault(prev)
		s := newRepoSyncWithRunner(&recordingRunner{}, "ssh://git@example.com/repo.git", repoDir, "master")
		if err := s.Sync(context.Background()); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		return buf.String()
	}

	if out := sync(slog.LevelInfo); strings.Contains(out, "pulling latest commits") {
		t.Errorf("expected no sync line at info level, got %q", out)
	}
	if out := sync(slog.LevelDebug); !strings.Contains(out, "pulling latest commits") {
		t.Errorf("expected the sync line at debug level, got %q", out)
	}
}

func TestSync_PinsRemoteURLToConfiguredURL(t *testing.T) {
	repoDir := makeFakeClone(t)
	runner := &recordingRunner{}
	s := newRepoSyncWithRunner(runner, "https://example.com/repo.git", repoDir, "master")

	if err := s.Sync(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	setURL := runner.calls[0]
	want := []string{"remote", "set-url", "origin", "https://example.com/repo.git"}
	if !slices.Equal(setURL.args, want) {
		t.Errorf("expected first call %v, got %v", want, setURL.args)
	}
	if setURL.dir != repoDir {
		t.Errorf("expected set-url in %s, got %s", repoDir, setURL.dir)
	}
}

func TestSync_SkipsSetURLWhenOriginAlreadyMatches(t *testing.T) {
	// A credential in repo_url must not land in argv on every sync tick.
	repoDir := makeFakeClone(t)
	url := "https://token@example.com/repo.git"
	runner := &recordingRunner{originURL: url}
	s := newRepoSyncWithRunner(runner, url, repoDir, "master")

	if err := s.Sync(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(runner.calls) != 2 {
		t.Fatalf("expected only fetch + reset, got %v", runner.calls)
	}
	for _, c := range runner.calls {
		if slices.Contains(c.args, "set-url") {
			t.Errorf("expected no set-url, got %v", c.args)
		}
	}
}

func TestSync_CreatesCloneDirOwnerOnly(t *testing.T) {
	repoDir := filepath.Join(t.TempDir(), "repo")
	s := newRepoSyncWithRunner(&recordingRunner{}, "https://example.com/repo.git", repoDir, "master")

	if err := s.Sync(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertMode(t, repoDir, 0o700)
}

func TestSync_RestrictsAnExistingWiderCloneDir(t *testing.T) {
	repoDir := makeFakeClone(t)
	if err := os.Chmod(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	s := newRepoSyncWithRunner(&recordingRunner{}, "https://example.com/repo.git", repoDir, "master")

	if err := s.Sync(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertMode(t, repoDir, 0o700)
}

func assertMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != want {
		t.Errorf("expected mode %o on %s, got %o", want, path, got)
	}
}

func TestSync_ReclonesWhenRepoDirIsNotAClone(t *testing.T) {
	// A failed first clone leaves an empty repoDir; Sync must retry the clone.
	repoDir := t.TempDir() // exists, but has no .git
	runner := &recordingRunner{}
	s := newRepoSyncWithRunner(runner, "ssh://git@example.com/repo.git", repoDir, "master")

	if err := s.Sync(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(runner.calls) == 0 {
		t.Fatal("expected git clone to be called")
	}
	assertArgPresent(t, runner.calls[0].args, "clone")
}

func TestSync_ResetUsesConfiguredBranch(t *testing.T) {
	repoDir := makeFakeClone(t)
	runner := &recordingRunner{}
	s := newRepoSyncWithRunner(runner, "ssh://git@example.com/repo.git", repoDir, "main")

	if err := s.Sync(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// The reset call should reference origin/main
	resetCall := runner.calls[2]
	assertArgPresent(t, resetCall.args, "origin/main")
}

func TestSync_CloneUsesConfiguredBranch(t *testing.T) {
	repoDir := filepath.Join(t.TempDir(), "repo")
	runner := &recordingRunner{}
	s := newRepoSyncWithRunner(runner, "ssh://git@example.com/repo.git", repoDir, "develop")

	if err := s.Sync(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	cloneCall := runner.calls[0]
	assertArgPresent(t, cloneCall.args, "--branch")
	assertArgPresent(t, cloneCall.args, "develop")
}

func TestSync_CloneLogRedactsCredentials(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(prev)

	repoDir := filepath.Join(t.TempDir(), "repo")
	runner := &recordingRunner{}
	s := newRepoSyncWithRunner(runner, "https://user:sekrit@example.com/repo.git", repoDir, "master")

	if err := s.Sync(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if strings.Contains(buf.String(), "sekrit") {
		t.Errorf("log leaks the credential: %s", buf.String())
	}
	if !strings.Contains(buf.String(), "xxxxx") {
		t.Errorf("expected masked password in log, got: %s", buf.String())
	}
	// The git command itself must still receive the real URL.
	assertArgPresent(t, runner.calls[0].args, "https://user:sekrit@example.com/repo.git")
}

func TestRedactURL(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"masks password", "https://user:sekrit@example.com/repo.git", "https://user:xxxxx@example.com/repo.git"},
		{"masks token as sole https userinfo", "https://ghp_sekrit@github.com/user/repo.git", "https://xxxxx@github.com/user/repo.git"},
		{"masks token as sole http userinfo", "http://ghp_sekrit@example.com/user/repo.git", "http://xxxxx@example.com/user/repo.git"},
		{"masks token under an unrecognised scheme", "git+https://ghp_sekrit@example.com/user/repo.git", "git+https://xxxxx@example.com/user/repo.git"},
		{"keeps ssh login name", "ssh://git@example.com:1022/user/repo.git", "ssh://git@example.com:1022/user/repo.git"},
		{"masks ssh password", "ssh://andy:sekrit@example.com/user/repo.git", "ssh://andy:xxxxx@example.com/user/repo.git"},
		{"keeps scp-like syntax", "git@example.com:user/repo.git", "git@example.com:user/repo.git"},
		{"keeps url without userinfo", "https://example.com/user/repo.git", "https://example.com/user/repo.git"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := RedactURL(tt.in); got != tt.want {
				t.Errorf("RedactURL(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestNewRepoSync_UsesDefaultRepoDirWhenEmpty(t *testing.T) {
	s := NewRepoSync("ssh://git@example.com/repo.git", "", "master", 0, nil)
	if s.RepoDir() != config.DefaultRepoDir {
		t.Errorf("expected default clone dir %s, got %s", config.DefaultRepoDir, s.RepoDir())
	}
}

// fakeOutputRunner records Output calls and returns canned output.
type fakeOutputRunner struct {
	calls  []runCall
	output []byte
	err    error
}

func (f *fakeOutputRunner) Output(_ context.Context, dir string, name string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, runCall{dir: dir, name: name, args: args})
	return f.output, f.err
}

func TestHeadCommitSHA_RunsRevParseAndTrimsOutput(t *testing.T) {
	runner := &fakeOutputRunner{output: []byte("abc123\n")}
	r := newRepoReaderWithRunner(runner, "/repo")

	sha, err := r.HeadCommitSHA(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sha != "abc123" {
		t.Errorf("expected trimmed SHA abc123, got %q", sha)
	}

	if len(runner.calls) != 1 {
		t.Fatalf("expected 1 git call, got %d", len(runner.calls))
	}
	call := runner.calls[0]
	if call.name != "git" {
		t.Errorf("expected git, got %s", call.name)
	}
	assertArgPresent(t, call.args, "rev-parse")
	assertArgPresent(t, call.args, "HEAD")
	assertArgPresent(t, call.args, "/repo")
}

func TestHeadCommitSHA_PropagatesRunnerError(t *testing.T) {
	runner := &fakeOutputRunner{err: context.DeadlineExceeded}
	r := newRepoReaderWithRunner(runner, "/repo")

	if _, err := r.HeadCommitSHA(context.Background()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}
}

func TestFileAtCommit_ShowsPathRelativeToRepo(t *testing.T) {
	runner := &fakeOutputRunner{output: []byte("services: {}")}
	r := newRepoReaderWithRunner(runner, "/repo")

	content, err := r.FileAtCommit(context.Background(), "abc123", "/repo/mystack/docker-compose.yml")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(content) != "services: {}" {
		t.Errorf("expected file content, got %q", content)
	}

	call := runner.calls[len(runner.calls)-1]
	assertArgPresent(t, call.args, "show")
	assertArgPresent(t, call.args, "abc123:mystack/docker-compose.yml")
}

func TestFilesAtCommit_PropagatesRunnerError(t *testing.T) {
	r := newRepoReaderWithRunner(&fakeOutputRunner{err: context.DeadlineExceeded}, "/repo")

	if _, err := r.FilesAtCommit(context.Background(), "abc123", []string{"/repo/a.yml"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}
}

func TestFilesAtCommit_NoPathsAsksGitNothing(t *testing.T) {
	runner := &fakeOutputRunner{output: []byte("other.yml\x00")}
	r := newRepoReaderWithRunner(runner, "/repo")

	got, err := r.FilesAtCommit(context.Background(), "abc123", nil)
	if err != nil || got != nil || len(runner.calls) != 0 {
		t.Fatalf("got %q, %v after %d git calls, want none", got, err, len(runner.calls))
	}
}

func TestDiffSinceCommit_ReturnsEmptyWithoutFromSHA(t *testing.T) {
	runner := &fakeOutputRunner{}
	r := newRepoReaderWithRunner(runner, "/repo")

	diff, err := r.DiffSinceCommit(context.Background(), "", "/repo/mystack/docker-compose.yml")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if diff != "" {
		t.Errorf("expected empty diff, got %q", diff)
	}
	if len(runner.calls) != 0 {
		t.Errorf("expected no git calls, got %d", len(runner.calls))
	}
}

func TestDiffSinceCommit_DiffsAgainstHead(t *testing.T) {
	runner := &fakeOutputRunner{output: []byte("+ image: nginx:1.26\n")}
	r := newRepoReaderWithRunner(runner, "/repo")

	diff, err := r.DiffSinceCommit(context.Background(), "abc123", "/repo/mystack/docker-compose.yml")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if diff != "+ image: nginx:1.26\n" {
		t.Errorf("unexpected diff: %q", diff)
	}

	call := runner.calls[0]
	assertArgPresent(t, call.args, "diff")
	assertArgPresent(t, call.args, "abc123..HEAD")
	assertArgPresent(t, call.args, "/repo/mystack/docker-compose.yml")
}

func TestCommitsSinceCommit_NilWithoutFromSHA(t *testing.T) {
	runner := &fakeOutputRunner{}
	r := newRepoReaderWithRunner(runner, "/repo")

	commits, err := r.CommitsSinceCommit(context.Background(), "", []string{"/repo/a/docker-compose.yml"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if commits != nil {
		t.Errorf("expected nil commits, got %v", commits)
	}
	if len(runner.calls) != 0 {
		t.Errorf("expected no git calls, got %d", len(runner.calls))
	}
}

func TestCommitsSinceCommit_NilWithoutFiles(t *testing.T) {
	runner := &fakeOutputRunner{}
	r := newRepoReaderWithRunner(runner, "/repo")

	commits, err := r.CommitsSinceCommit(context.Background(), "abc123", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if commits != nil {
		t.Errorf("expected nil commits, got %v", commits)
	}
	if len(runner.calls) != 0 {
		t.Errorf("expected no git calls, got %d", len(runner.calls))
	}
}

func TestCommitsSinceCommit_LogsRangeRestrictedToFiles(t *testing.T) {
	out := "def456\x1fJane Doe\x1f2026-07-15T14:19:07+02:00\x1ffeat: bump grafana\n" +
		"abc123\x1fJane Doe\x1f2026-07-15T13:58:41+02:00\x1ffix: retry send"
	runner := &fakeOutputRunner{output: []byte(out)}
	r := newRepoReaderWithRunner(runner, "/repo")

	commits, err := r.CommitsSinceCommit(context.Background(), "old-sha",
		[]string{"/repo/grafana/docker-compose.yml"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	call := runner.calls[0]
	assertArgPresent(t, call.args, "log")
	assertArgPresent(t, call.args, "old-sha..HEAD")
	assertArgPresent(t, call.args, "/repo/grafana/docker-compose.yml")
	assertArgPresent(t, call.args, "--")

	if len(commits) != 2 {
		t.Fatalf("expected 2 commits, got %d", len(commits))
	}
	// Newest first.
	if commits[0].SHA != "def456" || commits[0].Subject != "feat: bump grafana" || commits[0].Author != "Jane Doe" {
		t.Errorf("unexpected first commit: %+v", commits[0])
	}
	if commits[0].Date.IsZero() {
		t.Error("expected first commit date to parse")
	}
	if commits[1].SHA != "abc123" || commits[1].Subject != "fix: retry send" {
		t.Errorf("unexpected second commit: %+v", commits[1])
	}
}

func TestParseCommitLog_SkipsMalformedLines(t *testing.T) {
	out := "abc123\x1fJane Doe\x1f2026-07-15T13:58:41+02:00\x1ffix: retry send\n" +
		"garbage-without-separators\n" +
		"def456\x1fJane Doe\x1f2026-07-15T14:19:07+02:00\x1ffeat: bump"
	commits := parseCommitLog(out)
	if len(commits) != 2 {
		t.Fatalf("expected 2 valid commits (1 malformed skipped), got %d", len(commits))
	}
}

func TestParseCommitLog_EmptyOutput(t *testing.T) {
	if commits := parseCommitLog("   \n  "); commits != nil {
		t.Errorf("expected nil for blank output, got %v", commits)
	}
}

func TestSync_RemovesStaleIndexLock(t *testing.T) {
	const maxAge = 5 * time.Minute
	locked := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name        string
		age         time.Duration
		wantRemoved bool
	}{
		{"a lock as old as the command timeout stays", maxAge, false},
		{"an older lock is removed", maxAge + time.Second, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repoDir := makeFakeClone(t)
			lock := filepath.Join(repoDir, ".git", "index.lock")
			if err := os.WriteFile(lock, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(lock, locked, locked); err != nil {
				t.Fatal(err)
			}
			runner := &recordingRunner{}
			s := newRepoSyncWithRunner(runner, "ssh://git@example.com/repo.git", repoDir, "main")
			s.staleLockAge = maxAge
			s.now = func() time.Time { return locked.Add(tt.age) }

			if err := s.Sync(context.Background()); err != nil {
				t.Fatalf("Sync: %v", err)
			}

			if len(runner.calls) == 0 {
				t.Fatal("the sync never reached git")
			}
			if _, err := os.Stat(lock); errors.Is(err, os.ErrNotExist) != tt.wantRemoved {
				t.Errorf("lock removed = %v, want %v", errors.Is(err, os.ErrNotExist), tt.wantRemoved)
			}
		})
	}
}

func TestSync_KeepsAnOldIndexLockWithoutALockAge(t *testing.T) {
	repoDir := makeFakeClone(t)
	lock := filepath.Join(repoDir, ".git", "index.lock")
	if err := os.WriteFile(lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	if err := os.Chtimes(lock, old, old); err != nil {
		t.Fatal(err)
	}
	runner := &recordingRunner{}
	s := newRepoSyncWithRunner(runner, "ssh://git@example.com/repo.git", repoDir, "main")

	if err := s.Sync(context.Background()); err != nil {
		t.Fatalf("Sync: %v", err)
	}

	if len(runner.calls) == 0 {
		t.Fatal("the sync never reached git")
	}
	if _, err := os.Stat(lock); err != nil {
		t.Errorf("lock: %v, want it to stay", err)
	}
}

func TestSync_WarnsWhenTheStaleIndexLockCannotBeRemoved(t *testing.T) {
	repoDir := makeFakeClone(t)
	lock := filepath.Join(repoDir, ".git", "index.lock")
	// A non-empty directory makes os.Remove fail, for root too.
	if err := os.MkdirAll(filepath.Join(lock, "child"), 0o700); err != nil {
		t.Fatal(err)
	}
	locked := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	if err := os.Chtimes(lock, locked, locked); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(prev)
	runner := &recordingRunner{}
	s := newRepoSyncWithRunner(runner, "ssh://git@example.com/repo.git", repoDir, "main")
	s.staleLockAge = time.Minute
	s.now = func() time.Time { return locked.Add(time.Hour) }

	if err := s.Sync(context.Background()); err != nil {
		t.Fatalf("Sync: %v", err)
	}

	if len(runner.calls) == 0 {
		t.Fatal("the sync never reached git")
	}
	out := buf.String()
	if !strings.Contains(out, "could not remove stale git index lock") {
		t.Errorf("missing the failed-removal warning in %q", out)
	}
	if strings.Contains(out, "removed stale git index lock") {
		t.Errorf("reported a removal that failed: %q", out)
	}
	if _, err := os.Stat(lock); err != nil {
		t.Errorf("lock: %v, want it to stay", err)
	}
}

// makeFakeClone returns a temp dir containing a .git directory.
func makeFakeClone(t *testing.T) string {
	t.Helper()
	repoDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repoDir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	return repoDir
}

func assertArgPresent(t *testing.T, args []string, expected string) {
	t.Helper()
	if !slices.Contains(args, expected) {
		t.Errorf("expected argument %q to be present in %v", expected, args)
	}
}

func newRepoSyncWithRunner(r syncRunner, repoURL, repoDir, branch string) *RepoSync {
	return &RepoSync{runner: r, repoURL: repoURL, repoDir: repoDir, branch: branch, now: time.Now}
}

func newRepoReaderWithRunner(r outputRunner, repoDir string) *RepoReader {
	return &RepoReader{runner: r, repoDir: repoDir}
}
