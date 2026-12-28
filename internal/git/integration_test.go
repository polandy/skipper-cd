package git

// Real-git tests catch argv mistakes the fakes cannot; they skip without git.

import (
	"context"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/command"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/deploy"
	"github.com/polandy/skipper-cd/internal/nixos"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func requireGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skipf("git not available: %v", err)
	}
}

// runGit runs git in dir with a fixed test identity.
func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	fullArgs := append([]string{"-C", dir, "-c", "user.name=test", "-c", "user.email=test@example.com"}, args...)
	out, err := exec.Command("git", fullArgs...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// makeOriginRepo creates a repo with one committed docker-compose.yml on main.
func makeOriginRepo(t *testing.T) string {
	t.Helper()
	origin := t.TempDir()
	runGit(t, origin, "init", "-b", "main")
	writeFile(t, filepath.Join(origin, "docker-compose.yml"), "services:\n  app:\n    image: nginx:1.25\n")
	runGit(t, origin, "add", ".")
	runGit(t, origin, "commit", "-m", "initial")
	return origin
}

func TestIntegration_SyncClonesAndPulls(t *testing.T) {
	requireGit(t)
	origin := makeOriginRepo(t)
	repoDir := filepath.Join(t.TempDir(), "repo")

	s := NewRepoSync(origin, repoDir, "main", time.Minute, nil)

	// First sync clones.
	if err := s.Sync(context.Background()); err != nil {
		t.Fatalf("initial sync: %v", err)
	}
	if got := runGit(t, repoDir, "show", "HEAD:docker-compose.yml"); !strings.Contains(got, "nginx:1.25") {
		t.Errorf("expected cloned compose file, got %q", got)
	}

	// A new commit in origin arrives on the next sync.
	writeFile(t, filepath.Join(origin, "docker-compose.yml"), "services:\n  app:\n    image: nginx:1.26\n")
	runGit(t, origin, "commit", "-am", "bump image")

	if err := s.Sync(context.Background()); err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if got := runGit(t, repoDir, "show", "HEAD:docker-compose.yml"); !strings.Contains(got, "nginx:1.26") {
		t.Errorf("expected updated compose file, got %q", got)
	}
}

// Release 0.47.0 left such files in the clone, its rebuild unit's working directory.
func TestIntegration_AStrayRebuildRecordNeitherTriggersNorBlocks(t *testing.T) {
	requireGit(t)
	origin := makeOriginRepo(t)
	writeFile(t, filepath.Join(origin, "flake.nix"), "{ }")
	runGit(t, origin, "add", ".")
	runGit(t, origin, "commit", "-m", "flake")
	repoDir := filepath.Join(t.TempDir(), "repo")
	s := NewRepoSync(origin, repoDir, "main", time.Minute, nil)
	if err := s.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	before, err := nixos.HashFiles(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	stray := filepath.Join(repoDir, "4711SKIPPER_REBUILD_RESULT")
	writeFile(t, stray, "4711SERVICE_RESULT 4711EXIT_CODE\n")

	after, err := nixos.HashFiles(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(before) != 1 || !maps.Equal(before, after) {
		t.Errorf("nix hashes = %v, want the flake alone as before: %v", after, before)
	}

	writeFile(t, filepath.Join(origin, "docker-compose.yml"), "services:\n  app:\n    image: nginx:1.26\n")
	runGit(t, origin, "commit", "-am", "bump image")
	if err := s.Sync(context.Background()); err != nil {
		t.Fatalf("sync next to the stray file: %v", err)
	}
	if got, want := runGit(t, repoDir, "rev-parse", "HEAD"), runGit(t, origin, "rev-parse", "HEAD"); got != want {
		t.Errorf("HEAD = %s, want %s", got, want)
	}
	if _, err := os.Stat(stray); err != nil {
		t.Errorf("setup: the stray file must still be there: %v", err)
	}
}

func TestIntegration_SyncFollowsChangedRemoteURL(t *testing.T) {
	requireGit(t)
	originA := makeOriginRepo(t)
	repoDir := filepath.Join(t.TempDir(), "repo")

	if err := NewRepoSync(originA, repoDir, "main", time.Minute, nil).Sync(context.Background()); err != nil {
		t.Fatalf("initial sync: %v", err)
	}

	originB := t.TempDir()
	runGit(t, originB, "init", "-b", "main")
	writeFile(t, filepath.Join(originB, "docker-compose.yml"), "services:\n  app:\n    image: nginx:2.0\n")
	runGit(t, originB, "add", ".")
	runGit(t, originB, "commit", "-m", "initial on new remote")

	if err := NewRepoSync(originB, repoDir, "main", time.Minute, nil).Sync(context.Background()); err != nil {
		t.Fatalf("sync after remote change: %v", err)
	}

	if got := runGit(t, repoDir, "remote", "get-url", "origin"); got != originB {
		t.Errorf("expected origin %q, got %q", originB, got)
	}
	if got := runGit(t, repoDir, "show", "HEAD:docker-compose.yml"); !strings.Contains(got, "nginx:2.0") {
		t.Errorf("expected content from new remote, got %q", got)
	}
}

func TestIntegration_RepoReaderReadsCommits(t *testing.T) {
	requireGit(t)
	origin := makeOriginRepo(t)
	repoDir := filepath.Join(t.TempDir(), "repo")

	s := NewRepoSync(origin, repoDir, "main", time.Minute, nil)
	if err := s.Sync(context.Background()); err != nil {
		t.Fatalf("sync: %v", err)
	}
	firstSHA := runGit(t, repoDir, "rev-parse", "HEAD")

	// Advance origin by one commit and sync.
	writeFile(t, filepath.Join(origin, "docker-compose.yml"), "services:\n  app:\n    image: nginx:1.26\n")
	runGit(t, origin, "commit", "-am", "bump image")
	if err := s.Sync(context.Background()); err != nil {
		t.Fatalf("second sync: %v", err)
	}

	r := NewRepoReader(repoDir, time.Minute, nil)
	composePath := filepath.Join(repoDir, "docker-compose.yml")

	sha, err := r.HeadCommitSHA(context.Background())
	if err != nil {
		t.Fatalf("HeadCommitSHA: %v", err)
	}
	if sha == firstSHA || len(sha) != 40 {
		t.Errorf("expected new 40-char HEAD SHA, got %q (first was %q)", sha, firstSHA)
	}

	old, err := r.FileAtCommit(context.Background(), firstSHA, composePath)
	if err != nil {
		t.Fatalf("FileAtCommit: %v", err)
	}
	if !strings.Contains(string(old), "nginx:1.25") {
		t.Errorf("expected old compose content, got %q", old)
	}

	diff, err := r.DiffSinceCommit(context.Background(), firstSHA, composePath)
	if err != nil {
		t.Fatalf("DiffSinceCommit: %v", err)
	}
	if !strings.Contains(diff, "+    image: nginx:1.26") {
		t.Errorf("expected diff with new image line, got %q", diff)
	}
}

func TestIntegration_FilesAtCommitTellsAbsentFromBroken(t *testing.T) {
	requireGit(t)
	origin := makeOriginRepo(t)
	firstSHA := runGit(t, origin, "rev-parse", "HEAD")
	if err := os.Mkdir(filepath.Join(origin, "büro stack"), 0o755); err != nil {
		t.Fatal(err)
	}
	added := filepath.Join(origin, "büro stack", "docker-compose.override.yml")
	writeFile(t, added, "services: {}\n")
	runGit(t, origin, "add", ".")
	runGit(t, origin, "commit", "-m", "add an override")
	untracked := filepath.Join(origin, "compose.override.yml")
	writeFile(t, untracked, "services: {}\n")
	composePath := filepath.Join(origin, "docker-compose.yml")

	r := NewRepoReader(origin, time.Minute, nil)
	for _, tc := range []struct {
		commit string
		want   []string
	}{
		{commit: firstSHA, want: []string{composePath}},
		{commit: "HEAD", want: []string{composePath, added}},
	} {
		got, err := r.FilesAtCommit(context.Background(), tc.commit, []string{composePath, untracked, added})
		if err != nil {
			t.Fatalf("FilesAtCommit(%s): %v", tc.commit, err)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("FilesAtCommit(%s) = %q, want %q", tc.commit, got, tc.want)
		}
	}

	if _, err := r.FilesAtCommit(context.Background(), strings.Repeat("0", 40), []string{composePath}); err == nil || !strings.Contains(err.Error(), "git ls-tree") {
		t.Errorf("err = %v, want git's failure on an unknown commit, not an empty list", err)
	}
}

func TestIntegration_CommitsSinceCommitRestrictedToFiles(t *testing.T) {
	requireGit(t)
	origin := makeOriginRepo(t)
	repoDir := filepath.Join(t.TempDir(), "repo")

	s := NewRepoSync(origin, repoDir, "main", time.Minute, nil)
	if err := s.Sync(context.Background()); err != nil {
		t.Fatalf("sync: %v", err)
	}
	baseSHA := runGit(t, repoDir, "rev-parse", "HEAD")

	writeFile(t, filepath.Join(origin, "docker-compose.yml"), "services:\n  app:\n    image: nginx:1.26\n")
	runGit(t, origin, "commit", "-am", "bump image to 1.26")
	writeFile(t, filepath.Join(origin, "README.md"), "docs\n")
	runGit(t, origin, "add", ".")
	runGit(t, origin, "commit", "-m", "add readme")
	if err := s.Sync(context.Background()); err != nil {
		t.Fatalf("second sync: %v", err)
	}

	r := NewRepoReader(repoDir, time.Minute, nil)
	composePath := filepath.Join(repoDir, "docker-compose.yml")

	commits, err := r.CommitsSinceCommit(context.Background(), baseSHA, []string{composePath})
	if err != nil {
		t.Fatalf("CommitsSinceCommit: %v", err)
	}
	if len(commits) != 1 {
		t.Fatalf("expected exactly the compose commit, got %d: %+v", len(commits), commits)
	}
	if commits[0].Subject != "bump image to 1.26" {
		t.Errorf("unexpected subject: %q", commits[0].Subject)
	}
	if commits[0].Author != "test" {
		t.Errorf("expected author 'test', got %q", commits[0].Author)
	}
	if len(commits[0].SHA) != 40 {
		t.Errorf("expected full 40-char SHA, got %q", commits[0].SHA)
	}
	if commits[0].Date.IsZero() {
		t.Error("expected a parsed commit date")
	}
}

// makeTrackingClone clones origin with an upstream configured.
func makeTrackingClone(t *testing.T, origin string) string {
	t.Helper()
	clone := filepath.Join(t.TempDir(), "work")
	out, err := exec.Command("git", "clone", "--branch", "main", origin, clone).CombinedOutput()
	if err != nil {
		t.Fatalf("clone: %v\n%s", err, out)
	}
	return clone
}

func TestIntegration_FastForwardAdvancesTheCheckout(t *testing.T) {
	requireGit(t)
	origin := makeOriginRepo(t)
	clone := makeTrackingClone(t, origin)

	writeFile(t, filepath.Join(origin, "dashboards.json"), "{\"v\":2}\n")
	runGit(t, origin, "add", ".")
	runGit(t, origin, "commit", "-m", "new dashboard")
	want := runGit(t, origin, "rev-parse", "HEAD")

	from, to, err := NewCheckout(clone, time.Minute, nil).FastForward(context.Background())
	if err != nil {
		t.Fatalf("FastForward: %v", err)
	}
	if to != want {
		t.Fatalf("expected the checkout at %s, got %s", want, to)
	}
	if from == to {
		t.Fatal("expected the checkout to have moved")
	}
	if head := runGit(t, clone, "rev-parse", "HEAD"); head != want {
		t.Fatalf("the working copy is at %s, not the reported %s", head, want)
	}
	// The point of the phase: the mounted file is the new one.
	content, err := os.ReadFile(filepath.Join(clone, "dashboards.json"))
	if err != nil || strings.TrimSpace(string(content)) != "{\"v\":2}" {
		t.Fatalf("expected the fast-forwarded content on disk, got %q (%v)", content, err)
	}
}

func TestIntegration_FastForwardIsANoOpWhenAlreadyCurrent(t *testing.T) {
	requireGit(t)
	clone := makeTrackingClone(t, makeOriginRepo(t))

	from, to, err := NewCheckout(clone, time.Minute, nil).FastForward(context.Background())
	if err != nil {
		t.Fatalf("FastForward: %v", err)
	}
	if from != to {
		t.Fatalf("expected no move on an already-current checkout, got %s -> %s", from, to)
	}
}

func TestIntegration_FastForwardKeepsUncommittedWork(t *testing.T) {
	requireGit(t)
	origin := makeOriginRepo(t)
	clone := makeTrackingClone(t, origin)
	head := runGit(t, clone, "rev-parse", "HEAD")

	// The operator is mid-edit on a tracked file, and the upstream has moved on.
	writeFile(t, filepath.Join(clone, "docker-compose.yml"), "services:\n  app:\n    image: nginx:9.9-edit\n")
	writeFile(t, filepath.Join(origin, "dashboards.json"), "{\"v\":2}\n")
	runGit(t, origin, "add", ".")
	runGit(t, origin, "commit", "-m", "new dashboard")

	if _, _, err := NewCheckout(clone, time.Minute, nil).FastForward(context.Background()); !errors.Is(err, ErrDirtyWorktree) {
		t.Fatalf("expected ErrDirtyWorktree, got %v", err)
	}
	if now := runGit(t, clone, "rev-parse", "HEAD"); now != head {
		t.Fatalf("the refusal moved the checkout from %s to %s", head, now)
	}
	edit, err := os.ReadFile(filepath.Join(clone, "docker-compose.yml"))
	if err != nil || !strings.Contains(string(edit), "9.9-edit") {
		t.Fatalf("the refusal lost the operator's edit: %q (%v)", edit, err)
	}
}

func TestIntegration_FastForwardIgnoresUntrackedFiles(t *testing.T) {
	requireGit(t)
	origin := makeOriginRepo(t)
	clone := makeTrackingClone(t, origin)
	writeFile(t, filepath.Join(clone, "scratch.txt"), "notes\n")
	writeFile(t, filepath.Join(origin, "dashboards.json"), "{\"v\":2}\n")
	runGit(t, origin, "add", ".")
	runGit(t, origin, "commit", "-m", "new dashboard")
	want := runGit(t, origin, "rev-parse", "HEAD")

	if _, _, err := NewCheckout(clone, time.Minute, nil).FastForward(context.Background()); err != nil {
		t.Fatalf("an untracked file must not stop the fast-forward, got %v", err)
	}
	if head := runGit(t, clone, "rev-parse", "HEAD"); head != want {
		t.Fatalf("expected the checkout at %s, got %s", want, head)
	}
}

func TestIntegration_FastForwardKeepsAnIgnoredFileTheUpstreamStartsToTrack(t *testing.T) {
	requireGit(t)
	origin := makeOriginRepo(t)
	writeFile(t, filepath.Join(origin, ".gitignore"), "host.env\n")
	runGit(t, origin, "add", ".")
	runGit(t, origin, "commit", "-m", "ignore host.env")
	clone := makeTrackingClone(t, origin)
	head := runGit(t, clone, "rev-parse", "HEAD")

	local := filepath.Join(clone, "host.env")
	writeFile(t, local, "MINE\n")
	writeFile(t, filepath.Join(origin, "host.env"), "THEIRS\n")
	runGit(t, origin, "add", "--force", "host.env")
	runGit(t, origin, "commit", "-m", "track host.env")

	_, _, err := NewCheckout(clone, time.Minute, nil).FastForward(context.Background())
	if err == nil || !strings.Contains(err.Error(), "fast-forward "+clone) || !strings.Contains(err.Error(), "host.env") {
		t.Errorf("expected a failed fast-forward of %s that names host.env, got %v", clone, err)
	}
	content, err := os.ReadFile(local)
	if err != nil || string(content) != "MINE\n" {
		t.Errorf("the fast-forward replaced the ignored local file: %q (%v)", content, err)
	}
	if now := runGit(t, clone, "rev-parse", "HEAD"); now != head {
		t.Errorf("the refusal moved the checkout from %s to %s", head, now)
	}
}

func TestIntegration_FastForwardRefusesADivergedCheckout(t *testing.T) {
	requireGit(t)
	origin := makeOriginRepo(t)
	clone := makeTrackingClone(t, origin)

	// Both sides commit: the checkout now carries a commit the upstream does not.
	writeFile(t, filepath.Join(clone, "local.txt"), "local\n")
	runGit(t, clone, "add", ".")
	runGit(t, clone, "commit", "-m", "local work")
	local := runGit(t, clone, "rev-parse", "HEAD")
	writeFile(t, filepath.Join(origin, "dashboards.json"), "{\"v\":2}\n")
	runGit(t, origin, "add", ".")
	runGit(t, origin, "commit", "-m", "new dashboard")

	if _, _, err := NewCheckout(clone, time.Minute, nil).FastForward(context.Background()); !errors.Is(err, ErrNotFastForward) {
		t.Fatalf("expected ErrNotFastForward, got %v", err)
	}
	if head := runGit(t, clone, "rev-parse", "HEAD"); head != local {
		t.Fatalf("the refusal rewrote the checkout: %s -> %s", local, head)
	}
}

func TestIntegration_FastForwardRefusesABranchWithNoUpstream(t *testing.T) {
	requireGit(t)
	clone := makeTrackingClone(t, makeOriginRepo(t))
	runGit(t, clone, "checkout", "-b", "detour")

	if _, _, err := NewCheckout(clone, time.Minute, nil).FastForward(context.Background()); !errors.Is(err, ErrNoUpstream) {
		t.Fatalf("expected ErrNoUpstream, got %v", err)
	}
}

func TestIntegration_SyncRecoversFromAStaleIndexLock(t *testing.T) {
	requireGit(t)
	repoDir := filepath.Join(t.TempDir(), "repo")
	s := NewRepoSync(makeOriginRepo(t), repoDir, "main", time.Minute, nil)
	if err := s.Sync(context.Background()); err != nil {
		t.Fatalf("initial sync: %v", err)
	}
	lock := filepath.Join(repoDir, ".git", "index.lock")
	writeFile(t, lock, "")

	err := s.Sync(context.Background())
	if tail := strings.Join(command.StderrTail(err), "\n"); err == nil || !strings.Contains(tail, "index.lock") {
		t.Fatalf("sync with a fresh lock: err = %v, stderr %q; want git's own index.lock error", err, tail)
	}

	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(lock, old, old); err != nil {
		t.Fatal(err)
	}
	if err := s.Sync(context.Background()); err != nil {
		t.Fatalf("sync with a stale lock: %v", err)
	}
}

// symlinkRepo commits regular targets and the links that lead to them, and returns the repo and that commit.
func symlinkRepo(t *testing.T, hostFile string) (string, string) {
	t.Helper()
	repo := makeOriginRepo(t)
	for _, dir := range []string{"stack", "shared"} {
		if err := os.Mkdir(filepath.Join(repo, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(repo, "shared", "override.yml"), "old: content\n")
	writeFile(t, filepath.Join(repo, "shared", "untracked.yml"), "untracked\n")
	for link, target := range map[string]string{
		"stack/relative.yml":  "../shared/override.yml",
		"stack/chain.yml":     "relative.yml",
		"stack/dir":           "../shared",
		"stack/viadir.yml":    "dir/override.yml",
		"stack/absolute.yml":  filepath.Join(repo, "shared", "override.yml"),
		"stack/host.yml":      hostFile,
		"stack/above.yml":     "../../host.yml",
		"stack/untracked.yml": "../shared/untracked.yml",
		"stack/later.yml":     "../shared/later.yml",
		"stack/loop.yml":      "loop.yml",
		"stack/todir.yml":     "../shared",
	} {
		if err := os.Symlink(target, filepath.Join(repo, link)); err != nil {
			t.Fatal(err)
		}
	}
	runGit(t, repo, "add", "stack", "shared/override.yml")
	runGit(t, repo, "commit", "-m", "add links")
	base := runGit(t, repo, "rev-parse", "HEAD")

	writeFile(t, filepath.Join(repo, "shared", "override.yml"), "new: content\n")
	writeFile(t, filepath.Join(repo, "shared", "later.yml"), "later\n")
	runGit(t, repo, "add", "shared/override.yml", "shared/later.yml")
	runGit(t, repo, "commit", "-m", "change the target")
	return repo, base
}

func TestIntegration_FileAtCommitFollowsSymlinks(t *testing.T) {
	requireGit(t)
	repo, base := symlinkRepo(t, "/etc/skipper/host.yml")
	r := NewRepoReader(repo, time.Minute, nil)

	for _, name := range []string{"stack/relative.yml", "stack/chain.yml", "stack/viadir.yml", "stack/dir/override.yml", "stack/absolute.yml"} {
		content, err := r.FileAtCommit(context.Background(), base, filepath.Join(repo, name))
		if err != nil || string(content) != "old: content\n" {
			t.Errorf("%s: content = %q, err = %v, want the target's content at the commit", name, content, err)
		}
	}
}

func TestIntegration_FileAtCommitReportsALinkToAFileGitDoesNotHold(t *testing.T) {
	requireGit(t)
	host := filepath.Join(t.TempDir(), "host.yml")
	repo, base := symlinkRepo(t, host)
	r := NewRepoReader(repo, time.Minute, nil)

	for name, want := range map[string]string{
		"stack/host.yml":      host,
		"stack/above.yml":     filepath.Join(filepath.Dir(repo), "host.yml"),
		"stack/untracked.yml": filepath.Join(repo, "shared", "untracked.yml"),
	} {
		content, err := r.FileAtCommit(context.Background(), base, filepath.Join(repo, name))
		var unheld interface{ UnheldTarget() string }
		if !errors.As(err, &unheld) {
			t.Errorf("%s: content = %q, err = %v, want an unheld target", name, content, err)
			continue
		}
		if got := unheld.UnheldTarget(); got != want {
			t.Errorf("%s: target = %q, want %q", name, got, want)
		}
	}
}

func TestIntegration_FileAtCommitFailsOnALinkWithoutContent(t *testing.T) {
	requireGit(t)
	repo, base := symlinkRepo(t, "/etc/skipper/host.yml")
	r := NewRepoReader(repo, time.Minute, nil)

	for name, want := range map[string]string{
		"stack/absent.yml": "git show " + base + ":stack/absent.yml",
		"stack/later.yml":  "git show " + base + ":shared/later.yml",
		"stack/loop.yml":   "too many levels of symbolic links",
		"stack/todir.yml":  "is a directory",
	} {
		content, err := r.FileAtCommit(context.Background(), base, filepath.Join(repo, name))
		var unheld interface{ UnheldTarget() string }
		if err == nil || errors.As(err, &unheld) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: content = %q, err = %v, want an error containing %q", name, content, err, want)
		}
	}
}

func TestIntegration_FileAtCommitReportsAnUnknownCommit(t *testing.T) {
	requireGit(t)
	repo := makeOriginRepo(t)
	r := NewRepoReader(repo, time.Minute, nil)

	_, err := r.FileAtCommit(context.Background(), strings.Repeat("0", 40), filepath.Join(repo, "docker-compose.yml"))

	if err == nil || !strings.Contains(err.Error(), "git ls-tree") {
		t.Errorf("err = %v, want git's failure to list an unknown commit", err)
	}
}

// upRecorder stands in for docker: it records what every up applies and fails the one numbered failUp.
type upRecorder struct {
	ups     [][]string // per up, the contents of its -f files
	failUp  int
	failure error
}

func (u *upRecorder) Run(_ context.Context, _ string, _ []string, _ string, args ...string) error {
	if !slices.Contains(args, "up") {
		return nil
	}
	var applied []string
	for i, arg := range args {
		if arg == "-f" {
			content, err := os.ReadFile(args[i+1])
			if err != nil {
				return err
			}
			applied = append(applied, string(content))
		}
	}
	u.ups = append(u.ups, applied)
	if len(u.ups) == u.failUp {
		return u.failure
	}
	return nil
}

func TestIntegration_RollbackBehindALinkedStackDirectoryAppliesTheBaseOverride(t *testing.T) {
	requireGit(t)
	const (
		oldCompose  = "services:\n  app:\n    image: nginx:1.25\n"
		newCompose  = "services:\n  app:\n    image: nginx:1.26\n"
		oldOverride = "services:\n  app:\n    labels: [v=1]\n"
		newOverride = "services:\n  app:\n    labels: [v=2]\n"
	)
	for name, tc := range map[string]struct {
		base string // the override at the base commit, "" for none
		want []string
	}{
		"changed by the failed version": {base: oldOverride, want: []string{oldCompose, oldOverride}},
		"added by the failed version":   {want: []string{oldCompose}},
	} {
		t.Run(name, func(t *testing.T) {
			repo := makeOriginRepo(t)
			shared := filepath.Join(repo, "shared", "app")
			stacks := filepath.Join(repo, "stacks")
			for _, dir := range []string{shared, stacks} {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink("../shared/app", filepath.Join(stacks, "app")); err != nil {
				t.Fatal(err)
			}
			commit := func(compose, override string) {
				writeFile(t, filepath.Join(shared, "docker-compose.yml"), compose)
				if override != "" {
					writeFile(t, filepath.Join(shared, "docker-compose.override.yml"), override)
				}
				runGit(t, repo, "add", ".")
				runGit(t, repo, "commit", "-m", "change")
			}
			docker := &upRecorder{failUp: 2, failure: errors.New("new version broke")}
			d := deploy.New(deploy.Config{Runner: docker, CommitReader: NewRepoReader(repo, time.Minute, nil), RepoDir: repo, StateDir: t.TempDir()})
			cfg := &config.Config{StacksBaseDir: stacks, Stacks: []config.Stack{{Name: "app"}}}

			commit(oldCompose, tc.base)
			d.DeployAllStacks(context.Background(), cfg)
			commit(newCompose, newOverride)
			d.DeployAllStacks(context.Background(), cfg)

			if len(docker.ups) != 3 {
				t.Fatalf("ups = %q, want the first deploy, the failed one and the restoring one", docker.ups)
			}
			if got := docker.ups[2]; !slices.Equal(got, tc.want) {
				t.Errorf("rollback applied %q, want %q", got, tc.want)
			}
		})
	}
}

func TestIntegration_FilesAtCommitFollowsLinkedDirectories(t *testing.T) {
	requireGit(t)
	host := t.TempDir()
	repo, base := symlinkRepo(t, "/etc/skipper/host.yml")
	for link, target := range map[string]string{"stack/hostdir": host, "stack/dirloop": "dirloop"} {
		if err := os.Symlink(target, filepath.Join(repo, link)); err != nil {
			t.Fatal(err)
		}
	}
	runGit(t, repo, "add", "stack")
	runGit(t, repo, "commit", "-m", "link directories")
	r := NewRepoReader(repo, time.Minute, nil)

	through := []string{filepath.Join(repo, "stack/dir/override.yml"), filepath.Join(repo, "stack/dir/later.yml")}
	got, err := r.FilesAtCommit(context.Background(), base, through)
	if err != nil || !slices.Equal(got, through[:1]) {
		t.Errorf("at the base commit = %q, %v, want %q", got, err, through[:1])
	}
	got, err = r.FilesAtCommit(context.Background(), "HEAD", through)
	if err != nil || !slices.Equal(got, through) {
		t.Errorf("at HEAD = %q, %v, want %q", got, err, through)
	}

	for dir, want := range map[string]string{"stack": "stack", "stack/dir": "shared", "stack/absent": "stack/absent"} {
		held, err := r.DirAtCommit(context.Background(), "HEAD", filepath.Join(repo, dir))
		if err != nil || held != filepath.Join(repo, want) {
			t.Errorf("DirAtCommit(%s) = %q, %v, want %s", dir, held, err, want)
		}
	}
	var out interface{ UnheldTarget() string }
	_, err = r.DirAtCommit(context.Background(), "HEAD", filepath.Join(repo, "stack/hostdir"))
	if !errors.As(err, &out) || out.UnheldTarget() != host {
		t.Errorf("DirAtCommit(stack/hostdir) err = %v, want the unheld directory %s", err, host)
	}

	_, err = r.FilesAtCommit(context.Background(), "HEAD", []string{filepath.Join(repo, "stack/hostdir/override.yml")})
	var unheld interface{ UnheldTarget() string }
	if !errors.As(err, &unheld) || unheld.UnheldTarget() != host {
		t.Errorf("err = %v, want the unheld directory %s", err, host)
	}
	_, err = r.FilesAtCommit(context.Background(), "HEAD", []string{filepath.Join(repo, "stack/dirloop/override.yml")})
	if err == nil || !strings.Contains(err.Error(), "too many levels of symbolic links") {
		t.Errorf("err = %v, want the link loop", err)
	}
}

func TestIntegration_RollbackLeavesOutAnOverrideBehindALinkOutOfGitThatTheChangeAdded(t *testing.T) {
	requireGit(t)
	const (
		oldCompose = "services:\n  app:\n    image: nginx:1.25\n"
		newCompose = "services:\n  app:\n    image: nginx:1.26\n"
	)
	repo := makeOriginRepo(t)
	stacks := filepath.Join(repo, "stacks")
	app := filepath.Join(stacks, "app")
	host := t.TempDir()
	writeFile(t, filepath.Join(host, "docker-compose.yml"), newCompose)
	writeFile(t, filepath.Join(host, "docker-compose.override.yml"), "services:\n  app:\n    labels: [host]\n")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	commit := func() {
		runGit(t, repo, "add", "-A")
		runGit(t, repo, "commit", "-m", "change")
	}
	docker := &upRecorder{failUp: 2, failure: errors.New("new version broke")}
	d := deploy.New(deploy.Config{Runner: docker, CommitReader: NewRepoReader(repo, time.Minute, nil), RepoDir: repo, StateDir: t.TempDir()})
	cfg := &config.Config{StacksBaseDir: stacks, Stacks: []config.Stack{{Name: "app"}}}

	writeFile(t, filepath.Join(app, "docker-compose.yml"), oldCompose)
	commit()
	d.DeployAllStacks(context.Background(), cfg)
	if err := os.RemoveAll(app); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(host, app); err != nil {
		t.Fatal(err)
	}
	commit()
	d.DeployAllStacks(context.Background(), cfg)

	if len(docker.ups) != 3 {
		t.Fatalf("ups = %q, want the first deploy, the failed one and the restoring one", docker.ups)
	}
	if got, want := docker.ups[2], []string{oldCompose}; !slices.Equal(got, want) {
		t.Errorf("rollback applied %q, want %q", got, want)
	}
}
