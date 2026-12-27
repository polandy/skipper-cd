// Removed stacks: a removal is a history entry; skipper never tears the stack down (ADR-0036).

package deploy

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"sort"

	"github.com/polandy/skipper-cd/internal/compose"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
)

// announceRemovedStacks emits one removed event per stack gone from the set and forgets its hashes; its project dir is kept for orphan detection (ADR-0036).
// Runs before the deploys, so a push's changes read in order.
func (d *Deployer) announceRemovedStacks(ctx context.Context, cfg *config.Config, state *persistedState) {
	known := d.knownStackNames(cfg)
	tracked := d.trackedStackNames(state)
	if cfg.StackDiscovery && len(known) == 0 {
		// Every discovered stack gone at once is a broken clone, not a deleted fleet (ADR-0036).
		if len(tracked) > 0 {
			slog.Warn("no stacks discovered: not reporting the recorded stacks as removed", "recorded", len(tracked))
		}
		return
	}
	d.prunePending(cfg.Stacks)
	// A refusal records nothing, so a never-deployed stack is not among the tracked ones.
	for name := range d.rolloutErrors.reported {
		if !known[name] {
			d.clearRolloutRefusal(name)
		}
	}

	for _, name := range tracked {
		if known[name] {
			continue
		}
		files := d.vanishedRepoFiles(d.trackedInputs(state, name), cfg.StacksBaseDir)
		// Logged before collectChange's per-file lines, like a deploy.
		slog.Info("stack removed from the deploy set, its containers are left running",
			"stack", name, "changed_files", d.repoRelativePaths(files))
		d.emit(events.StatusRemoved, name, 0, "", d.collectChange(ctx, files, state.baseCommitFor(name), nonComposeFiles(files)))
		// A stuck queue entry would hold the commit base back for every stack.
		d.clearQueued(name)
		state.forgetStack(name)
	}
}

// knownStackNames is every discovered directory (disabled and errored included) or the listed stacks; nil before discovery produced a set.
func (d *Deployer) knownStackNames(cfg *config.Config) map[string]bool {
	var names []string
	if cfg.StackDiscovery {
		repo := d.discoveredStacks.Load()
		if repo == nil {
			return nil
		}
		names = repo.Discovered
	} else {
		for _, s := range cfg.Stacks {
			names = append(names, s.Name)
		}
	}
	known := make(map[string]bool, len(names))
	for _, name := range names {
		known[name] = true
	}
	return known
}

// trackedStackNames returns, sorted, the stacks in state plus those pending (a deferred change records nothing); pseudo-stacks are left out.
func (d *Deployer) trackedStackNames(state *persistedState) []string {
	tracked := make(map[string]bool, len(state.Stacks))
	for name := range state.Stacks {
		if config.IsReservedStackName(name) {
			continue
		}
		tracked[name] = true
	}
	if d.queue != nil {
		for _, item := range d.queue.Snapshot(nil) {
			tracked[item.Stack] = true
		}
	}
	names := make([]string, 0, len(tracked))
	for name := range tracked {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// trackedInputs are the stack's recorded hash paths, or for a deferred-only stack the files its change was about.
func (d *Deployer) trackedInputs(state *persistedState, stack string) []string {
	if hashes := state.hashesFor(stack); len(hashes) > 0 {
		paths := make([]string, 0, len(hashes))
		for path := range hashes {
			paths = append(paths, path)
		}
		return paths
	}
	if d.queue == nil {
		return nil
	}
	for _, item := range d.queue.Snapshot(nil) {
		if item.Stack == stack {
			return item.ChangedFiles
		}
	}
	return nil
}

// nonComposeFiles masks every file but the compose file: which were env files is gone with the config.
func nonComposeFiles(files []string) map[string]bool {
	set := make(map[string]bool, len(files))
	for _, f := range files {
		if filepath.Base(f) != compose.FileName {
			set[f] = true
		}
	}
	return set
}

// vanishedRepoFiles returns the tracked inputs in the repo now gone from disk, skipping out-of-repo files and the synthetic config key.
func (d *Deployer) vanishedRepoFiles(paths []string, stacksBaseDir string) []string {
	configKey := filepath.Join(stacksBaseDir, config.RepoConfigFileName)
	var files []string
	for _, path := range paths {
		if path == configKey || !d.insideRepo(path) {
			continue
		}
		if _, err := os.Stat(path); err == nil {
			continue
		}
		files = append(files, path)
	}
	sort.Strings(files)
	return files
}
