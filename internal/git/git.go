// Package git manages the local clone of the deploy repository.
package git

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/polandy/skipper-cd/internal/command"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
)

// RepoSync keeps a local clone of a remote Git repository up to date.
type RepoSync struct {
	runner  syncRunner
	repoURL string
	repoDir string
	branch  string

	staleLockAge time.Duration // an index.lock older than this has no living owner; 0 never removes one
	now          func() time.Time
}

// NewRepoSync returns a RepoSync; a non-nil sink also receives git's output.
func NewRepoSync(repoURL, repoDir, branch string, commandTimeout time.Duration, sink command.LineSink) *RepoSync {
	if repoDir == "" {
		repoDir = config.DefaultRepoDir
	}
	return &RepoSync{runner: command.NewShellRunnerWithSink(commandTimeout, sink), repoURL: repoURL, repoDir: repoDir, branch: branch,
		staleLockAge: commandTimeout, now: time.Now}
}

// syncRunner runs git for RepoSync; command.ShellRunner satisfies it.
type syncRunner interface {
	command.Runner
	outputRunner
}

// repoDirMode keeps the clone owner-only: its .git/config can hold a credential-bearing repo_url.
const repoDirMode os.FileMode = 0o700

// Sync clones or fetches and resets; it checks for .git since a failed clone leaves an empty repoDir.
func (s *RepoSync) Sync(ctx context.Context) error {
	if _, err := os.Stat(filepath.Join(s.repoDir, ".git")); os.IsNotExist(err) {
		return s.cloneRepository(ctx)
	}
	return s.pullLatestCommits(ctx)
}

// RepoDir returns the effective local repository directory.
func (s *RepoSync) RepoDir() string {
	return s.repoDir
}

func (s *RepoSync) cloneRepository(ctx context.Context) error {
	slog.Info("cloning repository", "url", RedactURL(s.repoURL), "dir", s.repoDir, "branch", s.branch)
	if err := os.MkdirAll(s.repoDir, repoDirMode); err != nil {
		return fmt.Errorf("create repo dir: %w", err)
	}
	s.restrictRepoDir()
	return s.runner.Run(ctx, "", nil, "git", "clone", "--branch", s.branch, s.repoURL, s.repoDir)
}

func (s *RepoSync) pullLatestCommits(ctx context.Context) error {
	// Debug: every reconcile tick syncs, so info would only report the poll cadence.
	slog.Debug("pulling latest commits", "dir", s.repoDir, "branch", s.branch)
	s.restrictRepoDir()
	s.removeStaleIndexLock()
	if err := s.pinOriginURL(ctx); err != nil {
		return err
	}
	if err := s.runner.Run(ctx, s.repoDir, nil, "git", "fetch", "origin"); err != nil {
		return err
	}
	// --quiet: the reset prints "HEAD is now at" on every sync, changed or not.
	return s.runner.Run(ctx, s.repoDir, nil, "git", "reset", "--hard", "--quiet", "origin/"+s.branch)
}

// removeStaleIndexLock clears the lock a killed git reset left behind; a younger one is left for git to report (ADR-0058).
func (s *RepoSync) removeStaleIndexLock() {
	if s.staleLockAge <= 0 {
		return
	}
	lock := filepath.Join(s.repoDir, ".git", "index.lock")
	info, err := os.Lstat(lock)
	if err != nil {
		return
	}
	age := s.now().Sub(info.ModTime())
	if age <= s.staleLockAge {
		return
	}
	if err := os.Remove(lock); err != nil {
		slog.Warn("could not remove stale git index lock", "path", lock, "err", err)
		return
	}
	slog.Warn("removed stale git index lock", "path", lock, "age", age.Round(time.Second))
}

// pinOriginURL follows a repo_url change, running set-url only on a difference to keep credentials off the cmdline.
func (s *RepoSync) pinOriginURL(ctx context.Context) error {
	if current, err := s.runner.Output(ctx, s.repoDir, "git", "remote", "get-url", "origin"); err == nil &&
		strings.TrimSpace(string(current)) == s.repoURL {
		return nil
	}
	return s.runner.Run(ctx, s.repoDir, nil, "git", "remote", "set-url", "origin", s.repoURL)
}

// restrictRepoDir tightens an older clone's mode; failure is logged, not returned.
func (s *RepoSync) restrictRepoDir() {
	info, err := os.Stat(s.repoDir)
	if err != nil || info.Mode().Perm()&^repoDirMode == 0 {
		return
	}
	if err := os.Chmod(s.repoDir, repoDirMode); err != nil {
		slog.Warn("cannot restrict repo dir to owner-only access", "dir", s.repoDir, "error", err)
	}
}

// redactedPlaceholder matches net/url's Redacted so a masked username reads the same.
const redactedPlaceholder = "xxxxx"

// sshScheme's userinfo is a login name, not a credential; it is the only exemption, so unknown schemes stay masked.
const sshScheme = "ssh"

// RedactURL masks userinfo credentials, a lone username too (usually a token) except on ssh://; unparseable URLs pass unchanged.
func RedactURL(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	if u.User != nil && u.Scheme != sshScheme {
		if _, hasPassword := u.User.Password(); !hasPassword {
			u.User = url.User(redactedPlaceholder)
		}
	}
	return u.Redacted()
}

// outputRunner runs a command and captures its stdout.
type outputRunner interface {
	Output(ctx context.Context, dir string, name string, args ...string) ([]byte, error)
}

// RepoReader reads commit information from a local clone; it implements deploy.CommitReader.
type RepoReader struct {
	runner  outputRunner
	repoDir string
}

// NewRepoReader returns a RepoReader; a non-nil sink also receives git's stderr.
func NewRepoReader(repoDir string, commandTimeout time.Duration, sink command.LineSink) *RepoReader {
	return &RepoReader{runner: command.NewShellRunnerWithSink(commandTimeout, sink), repoDir: repoDir}
}

// HeadCommitSHA returns the SHA of the current HEAD commit.
func (r *RepoReader) HeadCommitSHA(ctx context.Context) (string, error) {
	output, err := r.runner.Output(ctx, "", "git", "-C", r.repoDir, "rev-parse", "HEAD")
	if err != nil {
		return "", fmt.Errorf("git rev-parse HEAD: %w", err)
	}
	return strings.TrimSpace(string(output)), nil
}

// FileAtCommit returns the contents of a file at a specific git commit, following symlinks; a link to a file Git does not hold is an *UnheldLinkError.
func (r *RepoReader) FileAtCommit(ctx context.Context, commitSHA, filePath string) ([]byte, error) {
	relPath, err := filepath.Rel(r.repoDir, filePath)
	if err != nil {
		return nil, fmt.Errorf("make relative path: %w", err)
	}
	if relPath, err = r.followLinks(ctx, commitSHA, relPath); err != nil {
		return nil, err
	}
	return r.show(ctx, commitSHA, relPath)
}

func (r *RepoReader) show(ctx context.Context, commitSHA, relPath string) ([]byte, error) {
	output, err := r.runner.Output(ctx, "", "git", "-C", r.repoDir, "show", commitSHA+":"+relPath)
	if err != nil {
		return nil, fmt.Errorf("git show %s:%s: %w", commitSHA, relPath, err)
	}
	return output, nil
}

// DirAtCommit returns where the commit holds the directory dir, with its links followed as in FilesAtCommit.
func (r *RepoReader) DirAtCommit(ctx context.Context, commitSHA, dir string) (string, error) {
	relPath, err := filepath.Rel(r.repoDir, dir)
	if err != nil {
		return "", fmt.Errorf("make relative path: %w", err)
	}
	resolved, err := r.resolveLinks(ctx, commitSHA, relPath)
	if err != nil {
		return "", err
	}
	return filepath.Join(r.repoDir, resolved), nil
}

// FilesAtCommit returns those of filePaths that exist at the commit, in the given order, following linked directories; an unknown commit is an error.
// A directory linked to one Git does not hold is an *UnheldLinkError.
func (r *RepoReader) FilesAtCommit(ctx context.Context, commitSHA string, filePaths []string) ([]string, error) {
	if len(filePaths) == 0 {
		return nil, nil
	}
	args := []string{"-C", r.repoDir, "ls-tree", "-z", "--name-only", commitSHA, "--"}
	relPaths := make([]string, len(filePaths))
	dirs := map[string]string{} // a directory -> where the commit holds it
	for i, filePath := range filePaths {
		relPath, err := filepath.Rel(r.repoDir, filePath)
		if err != nil {
			return nil, fmt.Errorf("make relative path: %w", err)
		}
		dir := filepath.Dir(relPath)
		resolved, ok := dirs[dir]
		if !ok {
			if resolved, err = r.resolveLinks(ctx, commitSHA, dir); err != nil {
				return nil, err
			}
			dirs[dir] = resolved
		}
		relPaths[i] = filepath.Join(resolved, filepath.Base(relPath))
	}
	output, err := r.runner.Output(ctx, "", "git", append(args, relPaths...)...)
	if err != nil {
		return nil, fmt.Errorf("git ls-tree %s: %w", commitSHA, err)
	}
	listed := strings.Split(string(output), "\x00")
	var existing []string
	for i, filePath := range filePaths {
		if slices.Contains(listed, relPaths[i]) {
			existing = append(existing, filePath)
		}
	}
	return existing, nil
}

// maxCommitsPerEvent keeps the on-demand payload small across a long history.
const maxCommitsPerEvent = 50

// commitLogFormat separates SHA, author, date and subject with 0x1f, which cannot appear in them.
const commitLogFormat = "--pretty=format:%H%x1f%an%x1f%aI%x1f%s"

// CommitsSinceCommit returns fromSHA..HEAD commits touching files, newest first; nil without fromSHA or files.
func (r *RepoReader) CommitsSinceCommit(ctx context.Context, fromSHA string, filePaths []string) ([]events.CommitInfo, error) {
	if fromSHA == "" || len(filePaths) == 0 {
		return nil, nil
	}
	args := []string{"-C", r.repoDir, "log", "--no-merges",
		fmt.Sprintf("--max-count=%d", maxCommitsPerEvent), commitLogFormat,
		fromSHA + "..HEAD", "--"}
	args = append(args, filePaths...)
	output, err := r.runner.Output(ctx, "", "git", args...)
	if err != nil {
		return nil, fmt.Errorf("git log %s..HEAD: %w", fromSHA, err)
	}
	return parseCommitLog(string(output)), nil
}

// parseCommitLog skips malformed lines rather than failing the deploy.
func parseCommitLog(output string) []events.CommitInfo {
	output = strings.TrimSpace(output)
	if output == "" {
		return nil
	}
	var commits []events.CommitInfo
	for line := range strings.SplitSeq(output, "\n") {
		fields := strings.SplitN(line, "\x1f", 4)
		if len(fields) != 4 {
			continue
		}
		date, _ := time.Parse(time.RFC3339, fields[2])
		commits = append(commits, events.CommitInfo{
			SHA:     fields[0],
			Author:  fields[1],
			Date:    date,
			Subject: fields[3],
		})
	}
	return commits
}

// DiffSinceCommit returns a file's diff from fromSHA to HEAD; "" when fromSHA is empty.
func (r *RepoReader) DiffSinceCommit(ctx context.Context, fromSHA, filePath string) (string, error) {
	if fromSHA == "" {
		return "", nil
	}
	output, err := r.runner.Output(ctx, "", "git", "-C", r.repoDir, "diff", fromSHA+"..HEAD", "--", filePath)
	if err != nil {
		return "", fmt.Errorf("git diff: %w", err)
	}
	return string(output), nil
}
