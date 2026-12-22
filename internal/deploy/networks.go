// Networks: a changed definition makes compose replace the network but restart the same containers, which lose their service names on it (ADR-0078).

package deploy

import (
	"context"
	"fmt"
	"log/slog"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/polandy/skipper-cd/internal/compose"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/regularfile"
)

// defaultNetwork is the network compose creates for a stack even when no file declares it.
const defaultNetwork = "default"

// networkDefinitions maps each network the stack owns to its definitions with variables substituted.
type networkDefinitions map[string][]any

// possiblyRunningCommits returns the commits whose version the containers may run: the stack's base, plus a held change's that was not cleanly rolled back.
// A retry (fingerprint is the held change's) of a version left running names only that version: it may be healthy by now and must not be recreated.
func (s *persistedState) possiblyRunningCommits(stack, fingerprint string) []string {
	h, held := s.heldFor(stack)
	leftRunning := held && h.Attempts == 0 && (h.Status == events.StatusFailed || h.Status == events.StatusRolledBackUnhealthy)
	if leftRunning && s.Unrestored[stack] && h.Fingerprint == fingerprint {
		return slices.DeleteFunc([]string{h.Commit}, func(c string) bool { return c == "" })
	}
	var commits []string
	if base := s.baseCommitFor(stack); base != "" && len(s.hashesFor(stack)) > 0 {
		commits = append(commits, base)
	}
	if leftRunning && h.Commit != "" && !slices.Contains(commits, h.Commit) {
		commits = append(commits, h.Commit)
	}
	return commits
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
	want, err := d.networksAt(ctx, run, target)
	if err != nil {
		logNetworksUnknown(run.stack.Name, target, err)
		return false
	}
	for _, commit := range commits {
		have, err := d.networksAt(ctx, run, commit)
		if err != nil {
			logNetworksUnknown(run.stack.Name, commit, err)
			continue
		}
		if name := want.changedFrom(have); name != "" {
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
func (d *Deployer) networksAt(ctx context.Context, run stackRun, commit string) (networkDefinitions, error) {
	raw, err := compose.OwnedNetworks(run.composePath, func(path string) ([]byte, error) {
		if commit == "" || !d.inClone(path) {
			return regularfile.ReadFile(path, compose.MaxFileBytes, regularfile.FollowLinks)
		}
		return d.commitReader.FileAtCommit(ctx, commit, path)
	})
	if err != nil {
		return nil, err
	}
	env := map[string]string{}
	if usesVariables(raw) {
		if env, err = d.envMapAt(ctx, run, commit); err != nil {
			return nil, err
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
	return out, nil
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

// envMapAt returns the stack's env as of commit ("" is the clone), or today's when an env file cannot be read there.
func (d *Deployer) envMapAt(ctx context.Context, run stackRun, commit string) (map[string]string, error) {
	if commit != "" {
		restored, cleanup, err := d.envAtCommit(ctx, run, commit)
		if err != nil {
			slog.Debug("comparing networks with the current env", "stack", run.stack.Name, "commit", commit, "err", err)
		} else {
			defer cleanup()
			run = restored
		}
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

// variablePattern matches `$$`, `$NAME`, `${NAME}` and `${NAME<op>word}`.
var variablePattern = regexp.MustCompile(`\$\$|\$([A-Za-z_][A-Za-z0-9_]*)|\$\{([A-Za-z_][A-Za-z0-9_]*)(?:(:?[-+?])([^}]*))?\}`)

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
	return variablePattern.ReplaceAllStringFunc(fmt.Sprint(value), func(ref string) string {
		if ref == "$$" {
			return "$"
		}
		m := variablePattern.FindStringSubmatch(ref)
		current, set := env[m[1]+m[2]]
		op, word := m[3], m[4]
		if strings.HasPrefix(op, ":") {
			set = current != ""
		}
		switch {
		case strings.HasSuffix(op, "-") && !set:
			return word
		case strings.HasSuffix(op, "+"):
			if set {
				return word
			}
			return ""
		}
		return current
	})
}
