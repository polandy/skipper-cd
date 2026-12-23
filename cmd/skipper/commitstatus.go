package main

import (
	"context"
	"path/filepath"
	"slices"

	"github.com/polandy/skipper-cd/internal/audit"
	"github.com/polandy/skipper-cd/internal/autosync"
	"github.com/polandy/skipper-cd/internal/commitstatus"
	"github.com/polandy/skipper-cd/internal/compose"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/deploy"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/health"
	"github.com/polandy/skipper-cd/internal/ui"
)

// commitGraph reads the clone's history; *git.RepoReader implements it.
type commitGraph interface {
	HeadCommitSHA(ctx context.Context) (string, error)
	CommitsWithPrefix(ctx context.Context, prefix string) ([]string, error)
	FilesChangedBy(ctx context.Context, sha string) ([]string, error)
	IsAncestor(ctx context.Context, sha, of string) (bool, error)
}

// deployedView is what the commit status reads from the deployer.
type deployedView interface {
	LastRun() (deploy.RunResult, bool)
	CurrentCommitBases() map[string]string
	CurrentTrackedFiles() map[string][]string
	CurrentRunningImages() map[string]map[string]string
	CurrentDiscoveredStacks() []string
	CurrentDisabledStacks() []string
	HeldStacks() map[string]deploy.HeldStack
}

// commitStatusReader joins the clone's history with the published run state for GET /api/v1/commits/{sha}.
type commitStatusReader struct {
	cfg      *config.Config
	stacks   func() []config.Stack
	graph    commitGraph
	deployer deployedView
	queue    *autosync.Queue
	auditLog *audit.Log
	history  *events.History
	health   func() health.Snapshot
}

func (r commitStatusReader) lookup(ctx context.Context, prefix string) (commitstatus.Status, error) {
	head, err := r.graph.HeadCommitSHA(ctx)
	if err != nil {
		return commitstatus.Status{}, err
	}
	matches, err := r.graph.CommitsWithPrefix(ctx, prefix)
	switch {
	case err != nil:
		return commitstatus.Status{}, err
	case len(matches) == 0:
		return commitstatus.Status{Commit: prefix, State: commitstatus.Unknown, Head: head, Stacks: []commitstatus.Stack{}}, nil
	case len(matches) > 1:
		return commitstatus.Status{}, &ui.AmbiguousCommitError{Prefix: prefix, Matches: matches}
	}
	sha := matches[0]
	changed, err := r.graph.FilesChangedBy(ctx, sha)
	if err != nil {
		return commitstatus.Status{}, err
	}
	// The run before the bases: a run ending in between then reads as applied, never as a false failure.
	run, err := r.run(ctx, sha)
	if err != nil {
		return commitstatus.Status{}, err
	}
	touched, err := r.touched(ctx, sha, changed, run)
	if err != nil {
		return commitstatus.Status{}, err
	}
	return commitstatus.Evaluate(sha, head, run, touched), nil
}

// run says whether the last ended run saw sha, and what aborted it.
func (r commitStatusReader) run(ctx context.Context, sha string) (commitstatus.Run, error) {
	last, ok := r.deployer.LastRun()
	if !ok {
		return commitstatus.Run{}, nil
	}
	covers, err := r.graph.IsAncestor(ctx, sha, last.Head)
	if err != nil || !covers {
		return commitstatus.Run{}, err
	}
	out := commitstatus.Run{Covers: true, AbortedBy: last.AbortedBy}
	if last.AbortedBy != "" {
		_, out.Error = r.lastFailure(last.AbortedBy)
	}
	return out, nil
}

// touched gathers the facts of every stack with an input among the changed files, in name order.
func (r commitStatusReader) touched(ctx context.Context, sha string, changed []string, run commitstatus.Run) ([]commitstatus.Facts, error) {
	bases, images, held, polled := r.deployer.CurrentCommitBases(), r.deployer.CurrentRunningImages(), r.deployer.HeldStacks(), r.health()
	queued := map[string]string{}
	for _, item := range r.queue.Snapshot(nil) {
		queued[item.Stack] = item.Reason
	}
	inputs := r.inputs()
	names := make([]string, 0, len(inputs))
	for name, in := range inputs {
		if in.Touches(changed) {
			names = append(names, name)
		}
	}
	slices.Sort(names)

	out := make([]commitstatus.Facts, 0, len(names))
	for _, name := range names {
		f := commitstatus.Facts{Stack: name, Deploying: r.deploying(name), Images: images[name], Health: polled.Stacks[name].Status, RetryAt: held[name].RetryAt}
		f.Reason, f.Queued = queued[name]
		f.Blocked = f.Queued && deploy.IsBlockedReason(f.Reason)
		f.Status, f.Error = r.lastFailure(name)
		if name == deploy.NixosStateKey {
			// The host phase has no base of its own: a run that got past it applied it.
			f.Applied = run.Covers && run.AbortedBy == "" && !f.Queued
		} else if base := bases[name]; base != "" {
			var err error
			if f.Applied, err = r.graph.IsAncestor(ctx, sha, base); err != nil {
				return nil, err
			}
		}
		out = append(out, f)
	}
	return out, nil
}

// inputs maps every stack to the paths that redeploy it: configured now, named by its compose file, or recorded at its last deploy.
func (r commitStatusReader) inputs() map[string]commitstatus.Inputs {
	tracked := r.deployer.CurrentTrackedFiles()
	out := map[string]commitstatus.Inputs{}
	add := func(name string, dirs []string, files ...string) {
		composePath := filepath.Join(r.cfg.StacksBaseDir, name, compose.FileName)
		files = append(append(files, composePath), deploy.ComposeInputs(composePath)...)
		out[name] = commitstatus.Inputs{Files: append(files, tracked[name]...), Dirs: dirs}
	}
	disabled := r.deployer.CurrentDisabledStacks()
	// A discovered stack with a config error is missing from the stack set, but its commit has failed all the same.
	for _, name := range r.deployer.CurrentDiscoveredStacks() {
		if !slices.Contains(disabled, name) {
			add(name, nil)
		}
	}
	for _, s := range r.stacks() {
		add(s.Name, s.WatchDirs, append(slices.Clone(s.EnvFiles), r.cfg.VarsFile)...)
	}
	if r.cfg.NixOSRebuild.IsEnabled() {
		out[deploy.NixosStateKey] = commitstatus.Inputs{Files: tracked[deploy.NixosStateKey]}
	}
	return out
}

// deploying reports whether the stack's newest event is a deploy that has not ended.
func (r commitStatusReader) deploying(stack string) bool {
	for _, e := range slices.Backward(r.history.Events()) {
		if e.Stack == stack {
			return e.Status == events.StatusDeploying
		}
	}
	return false
}

// lastFailure returns the stack's newest failed outcome; a later heal does not hide it.
func (r commitStatusReader) lastFailure(stack string) (events.Status, string) {
	for _, rec := range r.auditLog.Stack(stack, 0) {
		switch rec.Status {
		case events.StatusFailed, events.StatusRolledBack, events.StatusRolledBackUnhealthy:
			return rec.Status, rec.Error
		}
	}
	return "", ""
}
