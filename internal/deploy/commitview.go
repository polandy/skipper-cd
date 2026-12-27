package deploy

import (
	"context"
	"maps"
	"path/filepath"
	"slices"

	"github.com/polandy/skipper-cd/internal/compose"
	"github.com/polandy/skipper-cd/internal/config"
)

// AbortedByVarsFile is RunResult.AbortedBy for a run that could not load vars_file.
const AbortedByVarsFile = "vars_file"

// RunResult is the last run that came to an end in this process.
type RunResult struct {
	// Head is the clone's HEAD the run worked on.
	Head string
	// AbortedBy is empty when every stack was looked at, else what stopped the run: NixosStateKey, ConfigStateKey or AbortedByVarsFile.
	AbortedBy string
}

// LastRun returns the last ended run, false before the first one; concurrent-safe.
func (d *Deployer) LastRun() (RunResult, bool) {
	if r := d.lastRun.Load(); r != nil {
		return *r, true
	}
	return RunResult{}, false
}

// CurrentCommitBases returns a copy of the stack→commit map of the last version that worked (ADR-0061, which lists where the running one differs); a stack that never deployed has no entry. Concurrent-safe.
func (d *Deployer) CurrentCommitBases() map[string]string {
	if p := d.commitBasesNow.Load(); p != nil {
		return maps.Clone(*p)
	}
	return map[string]string{}
}

// recordRunEnd publishes how a run ended; a cancelled run did not look at every stack, so it is not published.
func (d *Deployer) recordRunEnd(ctx context.Context, head, abortedBy string) {
	if head == "" || ctx.Err() != nil {
		return
	}
	d.lastRun.Store(&RunResult{Head: head, AbortedBy: abortedBy})
}

// recordAbort is recordRunEnd for a run stopped before its stacks; a cancelled one must not ask git for HEAD.
func (d *Deployer) recordAbort(ctx context.Context, abortedBy string) {
	if ctx.Err() == nil {
		d.recordRunEnd(ctx, d.headCommit(ctx), abortedBy)
	}
}

// publishDeployed publishes what the stacks run: their commit bases and running images.
func (d *Deployer) publishDeployed(state *persistedState) {
	bases := state.commitBasesView()
	d.commitBasesNow.Store(&bases)
	running := state.runningImagesView()
	d.runningImagesNow.Store(&running)
}

// commitBasesView returns each deployed stack's base. The global fallback applies only to a recorded stack: a new stack whose first deploy failed runs no commit.
func (s *persistedState) commitBasesView() map[string]string {
	out := make(map[string]string, len(s.Stacks))
	for name := range s.Stacks {
		if base := s.baseCommitFor(name); base != "" && !config.IsReservedStackName(name) {
			out[name] = base
		}
	}
	return out
}

// ComposeInputs returns the override, Dockerfiles and included files a deploy of the stack in dir uses, recorded by a deploy or not.
func ComposeInputs(stack config.Stack, dir string) []string {
	path := filepath.Join(dir, compose.FileName)
	override, err := loadedOverride(stack, dir)
	if err != nil {
		override = "" // the deploy reports it
	}
	out, _ := referencedComposeFiles(path, override) // the deploy reports the error
	cf, err := parseComposeFile(path)
	if err != nil {
		return out // the deploy reports an unreadable compose file
	}
	return slices.AppendSeq(out, maps.Keys(cf.withOverride(override).dockerfileServices(dir)))
}
