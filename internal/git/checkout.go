// Checkout is not skipper's: someone edits it, so nothing here merges, rebases or resets (ADR-0060).

package git

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/polandy/skipper-cd/internal/command"
)

// Reasons a fast-forward did not happen.
var (
	// ErrDirtyWorktree means tracked files are modified; untracked files do not count.
	ErrDirtyWorktree = errors.New("the checkout has uncommitted changes to tracked files")
	// ErrNotFastForward means the branch has commits its upstream lacks.
	ErrNotFastForward = errors.New("the checkout has diverged from its upstream branch")
	// ErrNoUpstream means the checked-out branch tracks nothing.
	ErrNoUpstream = errors.New("the checkout's branch has no upstream")
)

// Checkout is a working copy skipper reads but does not own; it can only be fast-forwarded.
type Checkout struct {
	runner outputRunner
	dir    string
}

// NewCheckout returns a Checkout on dir; a non-nil sink also receives git's stderr.
func NewCheckout(dir string, commandTimeout time.Duration, sink command.LineSink) *Checkout {
	return &Checkout{runner: command.NewShellRunnerWithSink(commandTimeout, sink), dir: dir}
}

// Dir returns the checkout directory.
func (c *Checkout) Dir() string { return c.dir }

// FastForward advances to upstream, returning from and to (equal when current); refuses a dirty tree, no upstream or divergence, and merges the exact commit the ancestry check passed.
func (c *Checkout) FastForward(ctx context.Context) (from, to string, err error) {
	from, err = c.git(ctx, "rev-parse", "HEAD")
	if err != nil {
		return "", "", fmt.Errorf("read HEAD of %s (is it a git checkout?): %w", c.dir, err)
	}
	dirty, err := c.git(ctx, "status", "--porcelain", "--untracked-files=no")
	if err != nil {
		return "", "", fmt.Errorf("read the status of %s: %w", c.dir, err)
	}
	if dirty != "" {
		// Paths stay out of the message: it keys the report-once dedup (ADR-0055).
		return "", "", fmt.Errorf("%w in %s — commit or stash them so the next run can fast-forward it", ErrDirtyWorktree, c.dir)
	}
	if _, err := c.git(ctx, "fetch"); err != nil {
		return "", "", fmt.Errorf("fetch the upstream of %s: %w", c.dir, err)
	}
	to, err = c.git(ctx, "rev-parse", "@{u}")
	if err != nil {
		return "", "", fmt.Errorf("%w (%s) — set one with \"git branch --set-upstream-to=origin/<branch>\" in that checkout: %w", ErrNoUpstream, c.dir, err)
	}
	if to == from {
		return from, to, nil
	}
	base, err := c.git(ctx, "merge-base", from, to)
	if err != nil {
		return "", "", fmt.Errorf("compare %s with its upstream: %w", c.dir, err)
	}
	if base != from {
		return "", "", fmt.Errorf("%w (%s) — it has local commits the upstream does not; reconcile it by hand, skipper only fast-forwards", ErrNotFastForward, c.dir)
	}
	if _, err := c.git(ctx, "merge", "--ff-only", "--no-overwrite-ignore", "--quiet", to); err != nil {
		err = fmt.Errorf("fast-forward %s: %w", c.dir, err)
		// Git's own words name the local file in the way.
		if tail := command.StderrTail(err); len(tail) > 0 {
			err = fmt.Errorf("%w: %s", err, strings.Join(strings.Fields(strings.Join(tail, " ")), " "))
		}
		return "", "", err
	}
	return from, to, nil
}

// git runs one git command via -C so the argv names the repository; returns trimmed stdout.
func (c *Checkout) git(ctx context.Context, args ...string) (string, error) {
	out, err := c.runner.Output(ctx, "", "git", append([]string{"-C", c.dir}, args...)...)
	return strings.TrimSpace(string(out)), err
}
