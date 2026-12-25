// Symlinks at a commit: git stores a link as a blob holding its target, so a read has to follow it.

package git

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
)

const (
	symlinkMode = "120000"
	treeMode    = "040000"
	// maxLinkHops matches the kernel's limit and ends a link loop.
	maxLinkHops = 40
)

// UnheldLinkError reports a symlink that leads to a file Git does not hold, outside the clone or untracked in it.
type UnheldLinkError struct{ Path, Target string }

func (e *UnheldLinkError) Error() string {
	return fmt.Sprintf("%s links to %s, which git does not hold", e.Path, e.Target)
}

// UnheldTarget is the file on disk the link leads to.
func (e *UnheldLinkError) UnheldTarget() string { return e.Target }

// followLinks returns the path the commit holds the content of relPath at, following linked files and directories.
func (r *RepoReader) followLinks(ctx context.Context, commitSHA, relPath string) (string, error) {
	mode, err := r.modeAtCommit(ctx, commitSHA, relPath)
	if err != nil || (mode != "" && mode != symlinkMode) {
		return relPath, err // git has no entries below a link, so no part of this path is one
	}

	resolved, rest, hops := "", strings.Split(relPath, "/"), 0
	for len(rest) > 0 {
		part := rest[0]
		rest = rest[1:]
		if part == ".." && resolved == "" {
			return "", r.unheld(relPath, filepath.Join(append([]string{r.repoDir, part}, rest...)...))
		}
		next := filepath.Join(resolved, part)
		if part == ".." || part == "." || part == "" {
			if next == "." {
				next = ""
			}
			resolved = next
			continue
		}
		if mode, err = r.modeAtCommit(ctx, commitSHA, next); err != nil {
			return "", err
		}
		switch mode {
		case "":
			missing := filepath.Join(append([]string{next}, rest...)...)
			return r.notAtCommit(ctx, relPath, missing, hops > 0)
		case symlinkMode:
			if hops++; hops > maxLinkHops {
				return "", fmt.Errorf("%s at %s: too many levels of symbolic links", relPath, commitSHA)
			}
			target, err := r.show(ctx, commitSHA, next)
			if err != nil {
				return "", err
			}
			link := string(target)
			if filepath.IsAbs(link) {
				inside, err := filepath.Rel(r.repoDir, link)
				if err != nil || !filepath.IsLocal(inside) {
					return "", r.unheld(relPath, filepath.Join(append([]string{link}, rest...)...))
				}
				resolved, link = "", inside
			}
			rest = append(strings.Split(link, "/"), rest...)
		default:
			resolved = next
		}
	}
	if mode, err = r.modeAtCommit(ctx, commitSHA, resolved); err != nil {
		return "", err
	}
	if mode == treeMode || resolved == "" {
		return "", fmt.Errorf("%s at %s links to %q, which is a directory", relPath, commitSHA, resolved)
	}
	return resolved, nil
}

// notAtCommit decides about a path the commit lacks: a linked file HEAD lacks too is untracked, anything else is left to git show's error.
func (r *RepoReader) notAtCommit(ctx context.Context, path, missing string, linked bool) (string, error) {
	if !linked {
		return missing, nil
	}
	mode, err := r.modeAtCommit(ctx, "HEAD", missing)
	if err != nil {
		return "", err
	}
	if mode != "" {
		return missing, nil
	}
	return "", r.unheld(path, filepath.Join(r.repoDir, missing))
}

func (r *RepoReader) unheld(relPath, target string) error {
	return &UnheldLinkError{Path: filepath.Join(r.repoDir, relPath), Target: target}
}

// modeAtCommit returns the tree entry's mode, "" when the commit has no entry at relPath.
func (r *RepoReader) modeAtCommit(ctx context.Context, commitSHA, relPath string) (string, error) {
	if relPath == "" || !filepath.IsLocal(relPath) {
		return "", nil
	}
	output, err := r.runner.Output(ctx, "", "git", "-C", r.repoDir, "ls-tree", "-z", commitSHA, "--", relPath)
	if err != nil {
		return "", fmt.Errorf("git ls-tree %s -- %s: %w", commitSHA, relPath, err)
	}
	mode, _, _ := strings.Cut(string(output), " ")
	return mode, nil
}
