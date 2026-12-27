// Networks: a changed definition makes compose replace the network but restart the same containers, which lose their service names on it (ADR-0078).

package deploy

import (
	"context"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strings"

	"github.com/polandy/skipper-cd/internal/compose"
	"github.com/polandy/skipper-cd/internal/regularfile"
)

// defaultNetwork is the network compose creates for a stack even when no file declares it.
const defaultNetwork = "default"

// networkDefinitions maps each network the stack owns to its definitions with variables substituted.
type networkDefinitions map[string][]any

// possiblyRunningCommits returns the commits whose version the containers may run; the stack's base unless an up recorded otherwise.
func (s *persistedState) possiblyRunningCommits(stack string) []string {
	if commits := s.PossiblyRunning[stack]; len(commits) > 0 {
		return commits
	}
	if base := s.baseCommitFor(stack); base != "" && len(s.hashesFor(stack)) > 0 {
		return []string{base}
	}
	return nil
}

// upStarting adds commit to what may run: an up that fails or is cut short leaves either version.
// The entry is made even without a new commit: a file outside the clone may have changed.
func (s *persistedState) upStarting(stack, commit string) {
	commits := slices.Clone(s.possiblyRunningCommits(stack))
	if commit != "" && !slices.Contains(commits, commit) {
		commits = append(commits, commit)
	}
	s.setPossiblyRunning(stack, commits)
}

// upSucceeded leaves commit as the only version that may run.
func (s *persistedState) upSucceeded(stack, commit string) {
	if commit != "" {
		s.setPossiblyRunning(stack, []string{commit})
	}
}

func (s *persistedState) setPossiblyRunning(stack string, commits []string) {
	if s.PossiblyRunning == nil {
		s.PossiblyRunning = map[string][]string{}
	}
	s.PossiblyRunning[stack] = commits
}

// upUndone puts back the entry from before an up that left every container as it was.
func (s *persistedState) upUndone(stack string, before []string) {
	if len(before) == 0 {
		s.runsRecordedVersion(stack)
		return
	}
	s.setPossiblyRunning(stack, before)
}

// runsRecordedVersion ends the entry: the containers run the recorded version, which the base commit names.
func (s *persistedState) runsRecordedVersion(stack string) {
	delete(s.PossiblyRunning, stack)
}

// upStack ups the whole stack and records which version may run afterwards.
func (d *Deployer) upStack(ctx context.Context, run stackRun, state *persistedState, flags ...string) error {
	state.upStarting(run.stack.Name, run.commit)
	if err := d.runWholeUp(ctx, run, run.upArgs(flags...)); err != nil {
		return err
	}
	state.upSucceeded(run.stack.Name, run.commit)
	return nil
}

// networksChanged reports whether the clone defines a network of the stack differently than one of the commits.
func (d *Deployer) networksChanged(ctx context.Context, run stackRun, commits []string) bool {
	return d.networksDifferBetween(ctx, run, "", commits)
}

// networksDifferBetween compares the networks at target ("" is the clone) with those at each commit; an unreadable revision counts as unchanged, so nothing healthy is restarted on a guess.
func (d *Deployer) networksDifferBetween(ctx context.Context, run stackRun, target string, commits []string) bool {
	commits = slices.DeleteFunc(slices.Clone(commits), func(c string) bool { return c == target })
	if d.commitReader == nil || len(commits) == 0 {
		return false
	}
	want, refused, err := d.networksAt(ctx, run, target, false)
	if err != nil {
		logNetworksUnknown(run.stack.Name, target, err)
		return false
	}
	for _, commit := range commits {
		have, haveRefused, err := d.networksAt(ctx, run, commit, false)
		if err != nil {
			logNetworksUnknown(run.stack.Name, commit, err)
			continue
		}
		compared := want
		if refused || haveRefused { // both sides must read alike (ADR-0078)
			if compared, _, err = d.networksAt(ctx, run, target, true); err == nil {
				have, _, err = d.networksAt(ctx, run, commit, true)
			}
			if err != nil {
				logNetworksUnknown(run.stack.Name, commit, err)
				continue
			}
		}
		if name := compared.changedFrom(have); name != "" {
			slog.Info("a network of the stack changed, recreating its containers", "stack", run.stack.Name, "network", name)
			return true
		}
	}
	return false
}

func logNetworksUnknown(stack, commit string, err error) {
	slog.Warn("could not compare the stack's networks, containers are not recreated for a network change", "stack", stack, "commit", commit, "err", err)
}

// networksAt reads the stack's own networks as of commit ("" is the clone); files outside the clone have no history and are read as they are.
func (d *Deployer) networksAt(ctx context.Context, run stackRun, commit string, firstOnly bool) (networkDefinitions, bool, error) {
	raw, refused, err := compose.OwnedNetworks(run.composePath, func(path string) ([]byte, error) {
		if commit == "" || !d.inClone(path) {
			return regularfile.ReadFile(path, compose.MaxFileBytes, regularfile.FollowLinks)
		}
		content, asIs, err := d.atCommit(ctx, commit, path)
		if asIs != "" {
			return regularfile.ReadFile(asIs, compose.MaxFileBytes, regularfile.FollowLinks)
		}
		return content, err
	}, firstOnly)
	if err != nil {
		return nil, refused, err
	}
	env := map[string]string{}
	if usesVariables(raw) {
		if env, err = d.envMapAt(ctx, run, commit); err != nil {
			return nil, refused, err
		}
	}
	out := make(networkDefinitions, len(raw))
	for name, definitions := range raw {
		for _, definition := range definitions {
			if m, isMap := definition.(map[string]any); definition == nil || isMap && len(m) == 0 {
				continue // compose's defaults, the same as not declared
			}
			out[name] = append(out[name], substitute(definition, env))
		}
		if len(out[name]) == 0 {
			out[name] = nil
		}
	}
	return out, refused, nil
}

// changedFrom names a network defined differently in old, or "". One present on one side only needs no help: compose recreates the services attached to it.
func (n networkDefinitions) changedFrom(old networkDefinitions) string {
	names := []string{defaultNetwork}
	for name := range n {
		if _, inOld := old[name]; inOld {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	for _, name := range names {
		if !reflect.DeepEqual(n[name], old[name]) {
			return name
		}
	}
	return ""
}

// envMapAt returns the stack's env as of commit ("" is the clone); an env file that cannot be read there keeps today's content.
func (d *Deployer) envMapAt(ctx context.Context, run stackRun, commit string) (map[string]string, error) {
	if commit != "" {
		rs := &envRestore{d: d, commit: commit, keepUnreadable: true}
		defer rs.cleanup()
		restored, err := rs.apply(ctx, run)
		if err != nil {
			return nil, err
		}
		run = restored
	}
	entries, err := d.resolveEnv(run)
	if err != nil {
		return nil, err
	}
	env := make(map[string]string, len(entries))
	for _, entry := range entries {
		if key, value, found := strings.Cut(entry, "="); found {
			env[key] = value
		}
	}
	return env, nil
}

// usesVariables reports whether any definition contains a compose variable reference.
func usesVariables(networks map[string][]any) bool {
	for _, definitions := range networks {
		if strings.Contains(fmt.Sprint(definitions), "$") {
			return true
		}
	}
	return false
}

// substitute returns the YAML value with every scalar as a string and its variables replaced as compose does.
func substitute(value any, env map[string]string) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			out[key] = substitute(item, env)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = substitute(item, env)
		}
		return out
	case nil:
		return nil
	}
	return expandVariables(fmt.Sprint(value), env)
}
