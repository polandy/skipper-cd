// Change attribution: which services a deploy's changed files reach; display only, never a deploy input (ADR-0059).

package deploy

import (
	"context"
	"log/slog"
	"path/filepath"
	"slices"
	"sort"

	"github.com/polandy/skipper-cd/internal/compose"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/regularfile"
	"gopkg.in/yaml.v3"
)

// attribution carries what resolving a stack's changed files to services needs.
type attribution struct {
	composePath   string
	compose       *composeFile // the override merged in; nil when the compose file failed to parse
	stack         config.Stack
	varsFile      string
	stacksBaseDir string
	dropped       []string // changed files that are no input anymore
}

// envFiles is the set of the stack's KEY=VALUE inputs (env_files, vars_file, env_file of an include: entry), whose diffs are masked; a dropped input may have been one.
func (a attribution) envFiles() map[string]bool {
	set := make(map[string]bool, len(a.stack.EnvFiles)+1)
	for _, f := range slices.Concat(a.stack.EnvFiles, a.includedEnvFiles()) {
		set[f] = true
	}
	if a.varsFile != "" {
		set[a.varsFile] = true
	}
	overrides := overridePaths(filepath.Dir(a.composePath))
	for _, f := range a.dropped {
		if !slices.Contains(overrides, f) {
			set[f] = true
		}
	}
	return set
}

// includedEnvFiles returns the env files the compose file and every override name in include: entries.
func (a attribution) includedEnvFiles() []string {
	files := compose.IncludedEnvFiles(a.composePath)
	for _, override := range overridePaths(filepath.Dir(a.composePath)) {
		files = append(files, compose.IncludedEnvFiles(override)...)
	}
	return files
}

// attributeChanges maps each changed file to its kind and the services it reaches; nil for an empty change set.
func (d *Deployer) attributeChanges(ctx context.Context, a attribution, changed []string, lastDeployedCommit string) []events.FileChange {
	if len(changed) == 0 {
		return nil
	}
	var dockerfileServices map[string][]string
	if a.compose != nil {
		dockerfileServices = a.compose.dockerfileServices(filepath.Dir(a.composePath))
	}
	envFiles := make(map[string]bool, len(a.stack.EnvFiles))
	for _, f := range a.stack.EnvFiles {
		envFiles[f] = true
	}
	configKey := filepath.Join(a.stacksBaseDir, config.RepoConfigFileName)

	out := make([]events.FileChange, 0, len(changed))
	for _, path := range changed {
		// Everything but the compose file and a Dockerfile is project-wide, so it reaches every service.
		fc := events.FileChange{File: d.repoRelative(path), Kind: events.ChangeKindWatch, Wide: true}
		switch {
		case path == a.composePath:
			fc.Kind = events.ChangeKindCompose
			fc.Services, fc.Wide = d.changedComposeServices(ctx, a.composePath, lastDeployedCommit)
		case len(dockerfileServices[path]) > 0:
			fc.Kind, fc.Wide = events.ChangeKindBuild, false
			fc.Services = dockerfileServices[path]
		case envFiles[path]:
			fc.Kind = events.ChangeKindEnv
		case a.varsFile != "" && path == a.varsFile:
			fc.Kind = events.ChangeKindVars
		case path == configKey:
			fc.Kind = events.ChangeKindConfig
		}
		out = append(out, fc)
	}
	// changedFiles walks a map; sort so an identical change serializes identically into the history.
	sort.Slice(out, func(i, j int) bool { return out[i].File < out[j].File })
	return out
}

// changedComposeServices names the services whose block differs from the last deployed revision; wide means unresolvable, i.e. every service.
func (d *Deployer) changedComposeServices(ctx context.Context, composePath, lastDeployedCommit string) (services []string, wide bool) {
	if d.commitReader == nil || lastDeployedCommit == "" {
		return nil, true
	}
	oldContent, err := d.commitReader.FileAtCommit(ctx, lastDeployedCommit, composePath)
	if err != nil {
		slog.Debug("could not read the previously deployed compose file, reporting the change stack-wide", "file", composePath, "err", err)
		return nil, true
	}
	newContent, err := regularfile.ReadFile(composePath, compose.MaxFileBytes, regularfile.FollowLinks)
	if err != nil {
		slog.Debug("could not read the compose file for change attribution", "file", composePath, "err", err)
		return nil, true
	}
	names, ok := diffComposeServices(oldContent, newContent)
	if !ok {
		return nil, true
	}
	return names, false
}

// composeRevision splits a compose revision into service blocks and the rest, so a change outside them (an aliased anchor) reports stack-wide.
type composeRevision struct {
	Services map[string]yaml.Node `yaml:"services"`
	Rest     map[string]yaml.Node `yaml:",inline"`
}

// parseRevision reads a compose revision, all its YAML documents merged.
func parseRevision(content []byte) (composeRevision, error) {
	var revision composeRevision
	flat, err := compose.Flatten(content)
	if err != nil {
		return revision, err
	}
	return revision, yaml.Unmarshal(flat, &revision)
}

// diffComposeServices returns the services whose definition differs; ok is false on a parse error or a change outside the service blocks.
func diffComposeServices(oldContent, newContent []byte) (names []string, ok bool) {
	oldRev, err := parseRevision(oldContent)
	if err != nil {
		slog.Debug("could not parse the previously deployed compose file, reporting the change stack-wide", "err", err)
		return nil, false
	}
	newRev, err := parseRevision(newContent)
	if err != nil {
		slog.Debug("could not parse the compose file for change attribution, reporting the change stack-wide", "err", err)
		return nil, false
	}
	if !sameNodeMaps(oldRev.Rest, newRev.Rest) {
		return nil, false
	}
	seen := make(map[string]struct{}, len(oldRev.Services)+len(newRev.Services))
	for name := range oldRev.Services {
		seen[name] = struct{}{}
	}
	for name := range newRev.Services {
		seen[name] = struct{}{}
	}
	for name := range seen {
		oldNode, inOld := oldRev.Services[name]
		newNode, inNew := newRev.Services[name]
		// An added or removed service counts as changed.
		if inOld != inNew || !sameNode(oldNode, newNode) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names, true
}

// sameNodeMaps reports whether two YAML sub-document maps are equivalent.
func sameNodeMaps(a, b map[string]yaml.Node) bool {
	if len(a) != len(b) {
		return false
	}
	for key, node := range a {
		other, present := b[key]
		if !present || !sameNode(node, other) {
			return false
		}
	}
	return true
}

// sameNode compares YAML sub-documents by re-encoding; an alias compares as itself, so a changed anchor surfaces outside the services.
func sameNode(a, b yaml.Node) bool {
	encA, errA := yaml.Marshal(&a)
	encB, errB := yaml.Marshal(&b)
	if errA != nil || errB != nil {
		return false
	}
	return string(encA) == string(encB)
}
