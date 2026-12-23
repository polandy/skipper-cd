package deploy

import (
	"maps"
	"path/filepath"
	"slices"

	"github.com/polandy/skipper-cd/internal/config"
)

// ConfigStateKey is the reserved event key for repo stack-config failures (ADR-0034).
const ConfigStateKey = config.ReservedConfigStackName

// CurrentStacks returns the last discovered stack set, nil before it and when stacks are listed explicitly; concurrent-safe.
func (d *Deployer) CurrentStacks() []config.Stack {
	if p := d.discoveredStacks.Load(); p != nil {
		return p.Stacks
	}
	return nil
}

// CurrentDisabledStacks returns the stacks parked via disabled: true in the last discovered set; concurrent-safe.
func (d *Deployer) CurrentDisabledStacks() []string {
	if p := d.discoveredStacks.Load(); p != nil {
		return p.Disabled
	}
	return nil
}

// CurrentDiscoveredStacks returns every stack directory of the last discovered set, disabled and entry-errored included; concurrent-safe.
func (d *Deployer) CurrentDiscoveredStacks() []string {
	if p := d.discoveredStacks.Load(); p != nil {
		return slices.Clone(p.Discovered)
	}
	return nil
}

// CurrentProjectDirs returns a copy of the recorded stack→project-dir map, for orphan detection (ADR-0036); concurrent-safe.
func (d *Deployer) CurrentProjectDirs() map[string]string {
	if p := d.projectDirs.Load(); p != nil {
		return maps.Clone(*p)
	}
	return map[string]string{}
}

// CurrentTrackedFiles returns a copy of the recorded stack→hashed-path map (absolute paths); concurrent-safe.
func (d *Deployer) CurrentTrackedFiles() map[string][]string {
	p := d.trackedFiles.Load()
	if p == nil {
		return map[string][]string{}
	}
	out := make(map[string][]string, len(*p))
	for stack, files := range *p {
		out[stack] = slices.Clone(files)
	}
	return out
}

// CurrentRunningImages returns a copy of the recorded stack→service→running-image map (ADR-0053), for the update check; concurrent-safe.
func (d *Deployer) CurrentRunningImages() map[string]map[string]string {
	p := d.runningImagesNow.Load()
	if p == nil {
		return map[string]map[string]string{}
	}
	out := make(map[string]map[string]string, len(*p))
	for stack, images := range *p {
		out[stack] = maps.Clone(images)
	}
	return out
}

// CurrentBaselines returns a copy of what each stack ran when it was last applied; concurrent-safe.
func (d *Deployer) CurrentBaselines() map[string]Baseline {
	p := d.baselinesNow.Load()
	if p == nil {
		return map[string]Baseline{}
	}
	out := make(map[string]Baseline, len(*p))
	for stack, b := range *p {
		b.Services = cloneServices(b.Services)
		out[stack] = b
	}
	return out
}

// effectiveStack resolves a stack by name from the discovered set, else the host config's list.
func (d *Deployer) effectiveStack(cfg *config.Config, name string) (config.Stack, bool) {
	if !cfg.StackDiscovery {
		return cfg.StackByName(name)
	}
	for _, s := range d.CurrentStacks() {
		if s.Name == name {
			return s, true
		}
	}
	return config.Stack{}, false
}

// addStackConfigHash records the stack's config hash under a synthetic key so a config edit redeploys it; the key is a label, not a file.
func (d *Deployer) addStackConfigHash(hashes stackFileHashes, stack config.Stack, stacksBaseDir string) {
	if stack.ConfigHash == "" {
		return
	}
	hashes[filepath.Join(stacksBaseDir, config.RepoConfigFileName)] = stack.ConfigHash
}
