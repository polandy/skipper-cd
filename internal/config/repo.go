package config

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/polandy/skipper-cd/internal/compose"
)

// RepoConfigFileName is the retired in-repo override file; a leftover one is rejected (ADR-0043).
const RepoConfigFileName = "skipper.yaml"

// StackError reports an entry-level failure of one discovered stack; only that stack is excluded.
type StackError struct {
	Stack string
	Err   error
}

func (e StackError) Error() string { return fmt.Sprintf("stack %q: %v", e.Stack, e.Err) }

// RepoStacks is the result of stack discovery: the deployable stacks and the disabled names.
type RepoStacks struct {
	Stacks   []Stack
	Disabled []string
	// Discovered holds every stack directory found, disabled and errored included: it answers whether a stack still exists.
	Discovered []string
}

// LoadRepoStacks discovers the stack set under stacksBaseDir and applies the host-config overrides (ADR-0034, ADR-0043, ADR-0045).
// An error is file-level and nothing may deploy; StackErrors exclude only those stacks.
func LoadRepoStacks(stacksBaseDir string, overrides []Stack, projectDirectoryBase string) (RepoStacks, []StackError, error) {
	discovered, err := discoverStackDirs(stacksBaseDir)
	if err != nil {
		return RepoStacks{}, nil, err
	}
	// A leftover override file is un-migrated config that would otherwise be silently ignored (ADR-0043).
	repoFile := filepath.Join(stacksBaseDir, RepoConfigFileName)
	if _, err := os.Stat(repoFile); err == nil {
		return RepoStacks{}, nil, fmt.Errorf("%s is no longer read (ADR-0043): move its per-stack overrides into the host config's stacks: list and delete the file", repoFile)
	}

	known := make(map[string]bool, len(discovered))
	for _, name := range discovered {
		known[name] = true
	}

	overrideByName := make(map[string]Stack, len(overrides))
	for _, s := range overrides {
		overrideByName[s.Name] = s
	}

	var stackErrs []StackError
	fail := func(name string, format string, args ...any) {
		stackErrs = append(stackErrs, StackError{Stack: name, Err: fmt.Errorf(format, args...)})
	}

	// An override for a missing stack is a rename or typo that would silently strip the stack of its config.
	for _, s := range overrides {
		if !known[s.Name] {
			fail(s.Name, "no stack directory %s/%s with a docker-compose.yml", stacksBaseDir, s.Name)
		}
	}

	var stacks []Stack
	var disabled []string
	for _, name := range discovered {
		ov := overrideByName[name]
		if ov.Disabled {
			disabled = append(disabled, name)
			continue
		}
		stack, err := discoveredStack(stacksBaseDir, name, ov, projectDirectoryBase, known)
		if err != nil {
			stackErrs = append(stackErrs, StackError{Stack: name, Err: err})
			continue
		}
		stacks = append(stacks, stack)
	}

	stacks, cycleErrs := dropDependencyCycles(stacks)
	stackErrs = append(stackErrs, cycleErrs...)

	for i := range stacks {
		stacks[i].ConfigHash = stackConfigHash(stacks[i])
	}

	sort.Slice(stackErrs, func(i, j int) bool { return stackErrs[i].Stack < stackErrs[j].Stack })
	return RepoStacks{Stacks: stacks, Disabled: disabled, Discovered: discovered}, stackErrs, nil
}

// discoveredStack builds a discovered stack from its override and validates it against its compose file and the set.
func discoveredStack(stacksBaseDir, name string, ov Stack, projectDirectoryBase string, known map[string]bool) (Stack, error) {
	envFiles, envErr := resolveRepoPaths(stacksBaseDir, ov.EnvFiles)
	watchDirs, watchErr := resolveRepoPaths(stacksBaseDir, ov.WatchDirs)
	stack := ov
	stack.Name = name
	stack.EnvFiles = envFiles
	stack.WatchDirs = watchDirs
	stack.applyDefaults(projectDirectoryBase)

	hcErr := stack.DeployHealthCheck.validate()
	hookErr := stack.Hooks.validate()
	rolloutErr := stack.Rollout.validate()
	// Parsed every sync: rollout is not hash-tracked, so a broken compose or rollout would otherwise stay latent.
	// Read leniently so a running stack stays in the set; the deploy refuses a new version.
	cf, composeErr := compose.ParseRecorded(filepath.Join(stacksBaseDir, name, compose.FileName))
	if rolloutErr == nil && composeErr == nil && stack.Rollout != nil {
		rolloutErr = ValidateRolloutServices(stack.Rollout.Services, cf)
	}
	var updateErr error
	if composeErr == nil {
		updateErr = stack.UpdateCheck.validateServices(cf)
	}
	depErr := invalidDependency(stack, known)
	switch {
	case strings.HasPrefix(name, "_"):
		return Stack{}, fmt.Errorf("stack names starting with _ are reserved")
	case envErr != nil:
		return Stack{}, fmt.Errorf("env_files: %w", envErr)
	case watchErr != nil:
		return Stack{}, fmt.Errorf("watch_dirs: %w", watchErr)
	case hcErr != nil:
		return Stack{}, fmt.Errorf("deploy_health_check: %w", hcErr)
	case hookErr != nil:
		return Stack{}, fmt.Errorf("hooks: %w", hookErr)
	case composeErr != nil:
		return Stack{}, fmt.Errorf("%s: %w", filepath.Join(name, compose.FileName), composeErr)
	case rolloutErr != nil:
		return Stack{}, fmt.Errorf("rollout: %w", rolloutErr)
	case updateErr != nil:
		return Stack{}, fmt.Errorf("update_check: %w", updateErr)
	case depErr != nil:
		return Stack{}, depErr
	}
	return stack, nil
}

// discoverStackDirs returns the subdirectories holding a docker-compose.yml, alphabetically; hidden ones are skipped.
func discoverStackDirs(stacksBaseDir string) ([]string, error) {
	entries, err := os.ReadDir(stacksBaseDir)
	if err != nil {
		return nil, fmt.Errorf("read stacks_base_dir: %w", err)
	}
	var names []string
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		if _, err := os.Stat(filepath.Join(stacksBaseDir, entry.Name(), compose.FileName)); err != nil {
			continue
		}
		names = append(names, entry.Name())
	}
	return names, nil
}

// resolveRepoPaths resolves relative paths against the clone and requires them to exist; absolute paths are the host-secret escape hatch and are not stat-ed.
// A "../" escape is rejected: a repo push could otherwise use it to traverse out of the clone.
func resolveRepoPaths(stacksBaseDir string, paths []string) ([]string, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	out := make([]string, len(paths))
	for i, p := range paths {
		if filepath.IsAbs(p) {
			out[i] = p
			continue
		}
		resolved := filepath.Join(stacksBaseDir, p)
		rel, err := filepath.Rel(stacksBaseDir, resolved)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("path %q escapes stacks_base_dir", p)
		}
		if _, err := os.Stat(resolved); err != nil {
			return nil, fmt.Errorf("path %q does not exist in the repo", p)
		}
		out[i] = resolved
	}
	return out, nil
}

// invalidDependency reports a stack's first self-referencing or unknown depends_on edge; a disabled dependency counts as satisfied.
func invalidDependency(stack Stack, known map[string]bool) error {
	for _, dep := range stack.DependsOn {
		if dep == stack.Name {
			return fmt.Errorf("depends_on must not reference the stack itself")
		}
		if !known[dep] {
			return fmt.Errorf("depends_on references unknown stack %q", dep)
		}
	}
	return nil
}

// dropDependencyCycles removes depends_on cycle members as StackErrors; edges outside the set count as satisfied.
func dropDependencyCycles(stacks []Stack) ([]Stack, []StackError) {
	stuck := cyclicStacks(stacks)
	if len(stuck) == 0 {
		return stacks, nil
	}

	cyclic := make(map[string]bool, len(stuck))
	for _, name := range stuck {
		cyclic[name] = true
	}

	var kept []Stack
	var errs []StackError
	for _, s := range stacks {
		if !cyclic[s.Name] {
			kept = append(kept, s)
			continue
		}
		errs = append(errs, StackError{Stack: s.Name, Err: cycleError(stuck)})
	}
	return kept, errs
}

// stackDeployInputs are the deploy-shaping fields hashed into ConfigHash; icon, self_heal, rollback, depends_on, hooks and rollout must never redeploy.
type stackDeployInputs struct {
	ProjectDirectory   string       `yaml:"project_directory"`
	EnvFiles           []string     `yaml:"env_files"`
	WatchDirs          []string     `yaml:"watch_dirs"`
	OnDemandContainers []string     `yaml:"on_demand_containers"`
	DeployHealthCheck  *HealthCheck `yaml:"deploy_health_check"`
}

// stackConfigHash returns the SHA-256 of the stack's canonically marshaled deploy-shaping config.
func stackConfigHash(s Stack) string {
	data, err := yaml.Marshal(stackDeployInputs{
		ProjectDirectory:   s.ProjectDirectory,
		EnvFiles:           s.EnvFiles,
		WatchDirs:          s.WatchDirs,
		OnDemandContainers: s.OnDemandContainers,
		DeployHealthCheck:  hashedHealthCheck(s.DeployHealthCheck),
	})
	if err != nil {
		// Marshaling a plain struct cannot fail; guard anyway.
		return fmt.Sprintf("marshal-error:%v", err)
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

// hashedHealthCheck hashes an omitted timeout_seconds as the legacy 60, so upgrading redeploys nothing.
func hashedHealthCheck(hc *HealthCheck) *HealthCheck {
	if hc == nil || hc.TimeoutSeconds != 0 || hc.IsDisabled() {
		return hc
	}
	hashed := *hc
	hashed.TimeoutSeconds = legacyDefaultHealthCheckTimeoutSeconds
	return &hashed
}
