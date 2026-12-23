package git

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// CommitsWithPrefix returns the full SHAs of HEAD and its ancestors that start with prefix, newest first; nil when none does.
func (r *RepoReader) CommitsWithPrefix(ctx context.Context, prefix string) ([]string, error) {
	output, err := r.runner.Output(ctx, "", "git", "-C", r.repoDir, "rev-list", "HEAD")
	if err != nil {
		return nil, fmt.Errorf("git rev-list HEAD: %w", err)
	}
	var out []string
	for sha := range strings.Lines(string(output)) {
		if strings.HasPrefix(sha, prefix) {
			out = append(out, strings.TrimSpace(sha))
		}
	}
	return out, nil
}

// FilesChangedBy returns the absolute paths a commit added, changed or deleted, both names of a rename; a merge counts against its first parent.
func (r *RepoReader) FilesChangedBy(ctx context.Context, sha string) ([]string, error) {
	output, err := r.runner.Output(ctx, "", "git", "-C", r.repoDir, "show",
		"--diff-merges=first-parent", "--no-renames", "--name-only", "--format=", "-z", sha, "--")
	if err != nil {
		return nil, fmt.Errorf("git show %s: %w", sha, err)
	}
	var files []string
	for name := range strings.SplitSeq(string(output), "\x00") {
		if name != "" {
			files = append(files, filepath.Join(r.repoDir, name))
		}
	}
	return files, nil
}

// notAncestorExit is what `git merge-base --is-ancestor` exits with for "no"; anything else is a failure.
const notAncestorExit = 1

// IsAncestor reports whether sha is of or one of its ancestors.
func (r *RepoReader) IsAncestor(ctx context.Context, sha, of string) (bool, error) {
	if sha == of {
		return true, nil
	}
	_, err := r.runner.Output(ctx, "", "git", "-C", r.repoDir, "merge-base", "--is-ancestor", sha, of)
	var exit *exec.ExitError
	switch {
	case err == nil:
		return true, nil
	case errors.As(err, &exit) && exit.ExitCode() == notAncestorExit:
		return false, nil
	}
	return false, fmt.Errorf("git merge-base --is-ancestor %s %s: %w", sha, of, err)
}
