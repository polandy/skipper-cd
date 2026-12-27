package deploy

import (
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"

	"github.com/polandy/skipper-cd/internal/compose"
	"github.com/polandy/skipper-cd/internal/events"
)

// serviceImageByName maps each compose service name to its image reference.
type serviceImageByName map[string]string

// composeFile wraps the shared compose parse with the deploy helpers; parsed once per stack deploy.
type composeFile struct {
	compose.File

	// inheritedImages are the images built services take from extends:.
	inheritedImages []string
	// unresolvedExtends marks an extends: with a variable, which may inherit a build:.
	unresolvedExtends bool

	// own is the file before withOverride merged builds into it, nil when unmerged; its Dockerfiles stay inputs, since a merged path may be unresolvable.
	own *composeFile
}

// parseComposeFile reads and parses a docker-compose.yml, with the build: sections services inherit through extends:.
func parseComposeFile(path string) (*composeFile, error) {
	cf, err := parseDeclaredComposeFile(path)
	if err != nil {
		return nil, err
	}
	cf.inheritBuilds(path)
	return cf, nil
}

// parseDeclaredComposeFile parses a docker-compose.yml as written, without following extends:.
func parseDeclaredComposeFile(path string) (*composeFile, error) {
	f, err := compose.Parse(path)
	if err != nil {
		return nil, err
	}
	return &composeFile{File: *f}, nil
}

// images returns service name → image reference; services without image: are omitted.
func (cf *composeFile) images() serviceImageByName {
	images := make(serviceImageByName)
	for name, svc := range cf.Services {
		if svc.Image != "" {
			images[name] = svc.Image
		}
	}
	return images
}

// hasHealthcheck reports whether any service declares a healthcheck, which infers the deploy gate (ADR-0046).
func (cf *composeFile) hasHealthcheck() bool {
	for _, svc := range cf.Services {
		if svc.HasHealthcheck() {
			return true
		}
	}
	return false
}

// hasBuild reports whether any service has, or may inherit, a build: section; false without a parse.
func (cf *composeFile) hasBuild() bool {
	if cf == nil {
		return false
	}
	if cf.unresolvedExtends {
		return true
	}
	for _, svc := range cf.Services {
		if svc.Build != nil {
			return true
		}
	}
	return false
}

// servicesExcept returns the sorted services not in the set: those a rollout deploys in place.
func (cf *composeFile) servicesExcept(exclude map[string]bool) []string {
	var names []string
	for name := range cf.Services {
		if !exclude[name] {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// pullableServices returns the services to pull: no build: services, and none whose image a build: service produces locally.
func (cf *composeFile) pullableServices() []string {
	// Collect image names produced by build: services.
	localImages := make(map[string]struct{})
	for _, image := range cf.inheritedImages {
		localImages[image] = struct{}{}
	}
	for _, svc := range cf.Services {
		if svc.Build != nil && svc.Image != "" {
			localImages[svc.Image] = struct{}{}
		}
	}

	var pullable []string
	for name, svc := range cf.Services {
		if svc.Image == "" || svc.Build != nil {
			continue
		}
		if _, isLocal := localImages[svc.Image]; isLocal {
			slog.Debug("skipping pull for service using locally-built image", "service", name, "image", svc.Image)
			continue
		}
		pullable = append(pullable, name)
	}
	return pullable
}

// buildSpec is one service's build: context and Dockerfile as written, possibly relative.
type buildSpec struct {
	context    string
	dockerfile string
}

// buildSpecs returns every service's build: section, string or map form, normalized with compose's defaults.
func (cf *composeFile) buildSpecs() map[string]buildSpec {
	specs := make(map[string]buildSpec)
	for name, svc := range cf.Services {
		if svc.Build == nil {
			continue
		}
		spec := buildSpec{context: ".", dockerfile: compose.DefaultDockerfile}
		switch v := svc.Build.(type) {
		case string:
			spec.context = v
		case map[string]any:
			if c, ok := v["context"].(string); ok && c != "" {
				spec.context = c
			}
			if df, ok := v["dockerfile"].(string); ok && df != "" {
				spec.dockerfile = df
			}
		default:
			slog.Warn("unrecognized build field type, skipping", "service", name)
			continue
		}
		specs[name] = spec
	}
	return specs
}

// withOverride returns the file with the override's build: sections merged in, as compose does; its images stay unmerged.
func (cf *composeFile) withOverride(overridePath string) *composeFile {
	if overridePath == "" {
		return cf
	}
	override, err := parseComposeFile(overridePath)
	if err != nil {
		slog.Debug("compose override does not parse, its builds are not tracked", "path", overridePath, "err", err)
		return cf
	}
	merged := &composeFile{
		File:              cf.File,
		own:               cf,
		inheritedImages:   cf.inheritedImages,
		unresolvedExtends: cf.unresolvedExtends || override.unresolvedExtends,
	}
	merged.Services = make(map[string]compose.Service, len(cf.Services))
	maps.Copy(merged.Services, cf.Services)
	for name, svc := range override.Services {
		base, declared := merged.Services[name]
		switch {
		case svc.ReplacesBuild && (declared || svc.Build != nil):
			base.Build = svc.Build // nil for !reset
		case svc.Build != nil:
			base.Build = mergeBuild(base.Build, svc.Build)
		default:
			continue
		}
		merged.Services[name] = base
	}
	return merged
}

// mergeBuild lays the keys of over on base; the string form is a context.
func mergeBuild(base, over any) map[string]any {
	merged := make(map[string]any)
	for _, build := range []any{base, over} {
		switch b := build.(type) {
		case string:
			merged["context"] = b
		case map[string]any:
			maps.Copy(merged, b)
		}
	}
	return merged
}

// dockerfilePath resolves a Dockerfile against workDir, the stack dir in the clone; an absolute context or dockerfile: is taken as is.
func dockerfilePath(workDir string, spec buildSpec) string {
	if filepath.IsAbs(spec.dockerfile) {
		return filepath.Clean(spec.dockerfile)
	}
	if filepath.IsAbs(spec.context) {
		return filepath.Join(spec.context, spec.dockerfile)
	}
	return filepath.Join(workDir, spec.context, spec.dockerfile)
}

// dockerfileServices maps each Dockerfile to the services building from it; pure, it never stats, since only hashed paths are looked up.
func (cf *composeFile) dockerfileServices(workDir string) map[string][]string {
	services := make(map[string][]string)
	for name, spec := range cf.buildSpecs() {
		path := dockerfilePath(workDir, spec)
		services[path] = append(services[path], name)
	}
	if cf.own != nil {
		for path, names := range cf.own.dockerfileServices(workDir) {
			services[path] = slices.Compact(slices.Sorted(slices.Values(append(services[path], names...))))
		}
	}
	for _, names := range services {
		sort.Strings(names)
	}
	return services
}

// dockerfilePaths returns the absolute Dockerfile paths of build: services, those the override replaces included; a missing one is skipped, with a warning unless replaced.
func (cf *composeFile) dockerfilePaths(workDir string) []string {
	seen := make(map[string]struct{})
	var paths []string

	for name, spec := range cf.buildSpecs() {
		dfPath := dockerfilePath(workDir, spec)

		if _, err := os.Stat(dfPath); err != nil {
			slog.Warn("dockerfile not found, its changes are not tracked", "service", name, "path", dfPath)
			continue
		}

		if _, exists := seen[dfPath]; !exists {
			seen[dfPath] = struct{}{}
			paths = append(paths, dfPath)
		}
	}

	if cf.own != nil {
		for _, spec := range cf.own.buildSpecs() {
			path := dockerfilePath(workDir, spec)
			if _, err := os.Stat(path); err == nil && !slices.Contains(paths, path) {
				paths = append(paths, path)
			}
		}
	}
	return paths
}

// warnUnmatchedOnDemandContainers warns about on_demand_containers entries matching no container_name; generated names drift, container_name pins them.
func (cf *composeFile) warnUnmatchedOnDemandContainers(stackName string, containers []string) {
	declared := make(map[string]bool, len(cf.Services))
	for _, svc := range cf.Services {
		if svc.ContainerName != "" {
			declared[svc.ContainerName] = true
		}
	}
	for _, name := range containers {
		if !declared[name] {
			slog.Warn("on_demand_containers entry does not match any service's container_name in docker-compose.yml — declare container_name on the corresponding service so docker stop targets it reliably",
				"stack", stackName, "container", name)
		}
	}
}

// imageChanges returns per-service image changes sorted by service; empty Old means new, empty New means removed.
func imageChanges(current, previous serviceImageByName) []events.ServiceImageChange {
	names := make(map[string]struct{}, len(current)+len(previous))
	for name := range current {
		names[name] = struct{}{}
	}
	for name := range previous {
		names[name] = struct{}{}
	}
	var changes []events.ServiceImageChange
	for name := range names {
		oldImg, newImg := previous[name], current[name]
		if oldImg == newImg {
			continue
		}
		changes = append(changes, events.ServiceImageChange{Service: name, Old: oldImg, New: newImg})
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Service < changes[j].Service })
	return changes
}

// hasAnyImageChanged compares full references, so a name, tag or digest change counts.
func hasAnyImageChanged(current, previous serviceImageByName) bool {
	if len(current) != len(previous) {
		return true
	}
	for name, img := range current {
		if previous[name] != img {
			return true
		}
	}
	return false
}
