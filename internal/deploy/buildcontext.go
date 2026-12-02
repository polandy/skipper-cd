// Build contexts: pin what compose builds to the clone that change detection hashes, not the project directory (ADR-0057).

package deploy

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// buildContextOverrideFile holds only each pinned service's build context, so compose merges it and keeps dockerfile, args and target.
type buildContextOverrideFile struct {
	Services map[string]buildContextOverrideService `yaml:"services"`
}

type buildContextOverrideService struct {
	Build buildContextOverrideBuild `yaml:"build"`
}

type buildContextOverrideBuild struct {
	Context string `yaml:"context"`
}

// buildContextOverride pins every relative build context to its absolute path under repoDir; nil when none is relative.
func buildContextOverride(cf *composeFile, repoDir string) ([]byte, error) {
	services := make(map[string]buildContextOverrideService)
	for name, spec := range cf.buildSpecs() {
		if filepath.IsAbs(spec.context) || isRemoteOrInterpolatedContext(spec.context) {
			continue
		}
		context := filepath.Clean(filepath.Join(repoDir, spec.context))
		services[name] = buildContextOverrideService{Build: buildContextOverrideBuild{Context: context}}
	}
	if len(services) == 0 {
		return nil, nil
	}
	return yaml.Marshal(buildContextOverrideFile{Services: services})
}

// isRemoteOrInterpolatedContext reports a git/http URL, an scp-style git remote or a ${VAR} context: none is a path in the clone, and compose resolves each itself.
func isRemoteOrInterpolatedContext(context string) bool {
	if strings.Contains(context, "://") || strings.Contains(context, "$") {
		return true
	}
	at := strings.Index(context, "@")
	colon := strings.Index(context, ":")
	return at >= 0 && colon > at && !strings.Contains(context[:colon], "/")
}

// withClonedBuildContexts layers the override on every compose call of the apply and returns its cleanup; a no-op without anything to pin or a project directory.
func (r stackRun) withClonedBuildContexts(cf *composeFile) (stackRun, func(), error) {
	noCleanup := func() {}
	if cf == nil || r.projectDir == "" {
		return r, noCleanup, nil
	}
	override, err := buildContextOverride(cf, filepath.Dir(r.composePath))
	if err != nil || override == nil {
		return r, noCleanup, err
	}

	f, err := os.CreateTemp("", "skipper-build-context-*.yml")
	if err != nil {
		return r, noCleanup, fmt.Errorf("create build context override: %w", err)
	}
	cleanup := func() {
		if err := os.Remove(f.Name()); err != nil {
			slog.Warn("could not remove build context override", "stack", r.stack.Name, "path", f.Name(), "err", err)
		}
	}
	if _, err := f.Write(override); err != nil {
		f.Close()
		cleanup()
		return r, noCleanup, fmt.Errorf("write build context override: %w", err)
	}
	if err := f.Close(); err != nil {
		cleanup()
		return r, noCleanup, fmt.Errorf("write build context override: %w", err)
	}

	r.extraComposeFiles = append(slices.Clone(r.extraComposeFiles), f.Name())
	return r, cleanup, nil
}
