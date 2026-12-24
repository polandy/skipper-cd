package config

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/polandy/skipper-cd/internal/compose"
)

// Stack represents a single Docker Compose project to be deployed.
type Stack struct {
	// Name is the unique stack name; the compose file is read from stacks_base_dir/<name>.
	Name string `yaml:"name"`

	// ProjectDirectory is the absolute --project-directory: compose project identity and .env loading only, never the compose source (invariant 1).
	ProjectDirectory string `yaml:"project_directory"`

	// EnvFiles are KEY=VALUE files for ${VAR} substitution; relative entries resolve against stacks_base_dir under discovery, else must be absolute.
	EnvFiles []string `yaml:"env_files"`

	// WatchDirs are extra directories hashed recursively alongside the compose file; same path rule as EnvFiles.
	WatchDirs []string `yaml:"watch_dirs"`

	// OnDemandContainers are stopped after a successful deploy; an on-demand scheduler starts them again.
	OnDemandContainers []string `yaml:"on_demand_containers,omitempty"`

	// Icon overrides the icon-set slug; a repo icon.svg/icon.png wins over both. Never hashed.
	Icon string `yaml:"icon,omitempty"`

	// Autosync overrides the global autosync; nil inherits.
	Autosync *bool `yaml:"autosync"`

	// DeployHealthCheck gates the deploy on a post-deploy health check (ADR-0022).
	DeployHealthCheck *HealthCheck `yaml:"deploy_health_check,omitempty"`

	// SelfHeal overrides the global self_heal; nil inherits (ADR-0029).
	SelfHeal *bool `yaml:"self_heal"`

	// Rollback overrides the global rollback; nil inherits (ADR-0050, ADR-0074). Never hashed.
	Rollback *RollbackPolicy `yaml:"rollback"`

	// UpdateCheck opts the stack out of the registry update check or narrows it per service (ADR-0054). Never hashed.
	UpdateCheck *StackUpdateCheck `yaml:"update_check"`

	// ReleaseNotes names where a service's release notes are found. Never hashed.
	ReleaseNotes map[string]string `yaml:"release_notes,omitempty"`

	// DeviationCheck false opts the stack out of the deviation check; nil inherits (ADR-0079). Never hashed.
	DeviationCheck *bool `yaml:"deviation_check"`

	// DependsOn lists stacks that must deploy first (ADR-0032).
	DependsOn []string `yaml:"depends_on,omitempty"`

	// Hooks run shell commands around the deploy (ADR-0038). Never hashed.
	Hooks Hooks `yaml:"hooks,omitempty"`

	// Rollout deploys named services with a zero-downtime cutover (ADR-0040). Never hashed.
	Rollout *Rollout `yaml:"rollout,omitempty"`

	// Disabled excludes a discovered stack without tearing it down; ignored with stack_discovery: false.
	Disabled bool `yaml:"disabled,omitempty"`

	// ConfigHash hashes the deploy-shaping config under discovery (ADR-0034); empty otherwise, never read from YAML.
	ConfigHash string `yaml:"-"`
}

// Hooks are `sh -c` command lines run in order around a stack's deploy (ADR-0038).
type Hooks struct {
	// PreDeploy runs while the previous version still runs; a failure aborts before pull/up, with no rollback.
	PreDeploy []string `yaml:"pre_deploy"`

	// PostDeploy runs after up and the health gate; a failure rolls back like a failed health check, gate configured or not (ADR-0038).
	PostDeploy []string `yaml:"post_deploy"`

	// TimeoutSeconds bounds each hook; command_timeout_seconds is the hard ceiling, so a larger value only warns.
	TimeoutSeconds int `yaml:"timeout_seconds"`
}

// Rollout lists services cut over with zero downtime behind a reverse proxy (ADR-0040); the rest recreate in place.
type Rollout struct {
	// Services is the allowlist of compose service names to roll (required, non-empty).
	Services []string `yaml:"services"`

	// HealthTimeoutSeconds is the canary health deadline; 0 uses the deploy_health_check timeout, else 60.
	HealthTimeoutSeconds int `yaml:"health_timeout_seconds"`

	// DrainSeconds keeps the old container this long so the proxy can switch over first; 0 drains at once.
	DrainSeconds int `yaml:"drain_seconds"`
}

// validateStackDependencies rejects depends_on edges to unknown, self or _nixos names and cycles (ADR-0032).
func validateStackDependencies(stacks []Stack) error {
	names := make(map[string]struct{}, len(stacks))
	for _, s := range stacks {
		names[s.Name] = struct{}{}
	}
	for _, s := range stacks {
		for _, dep := range s.DependsOn {
			if dep == s.Name {
				return fmt.Errorf("stack %q: depends_on must not reference the stack itself", s.Name)
			}
			if _, ok := names[dep]; !ok {
				return fmt.Errorf("stack %q: depends_on references unknown stack %q", s.Name, dep)
			}
		}
	}

	if stuck := cyclicStacks(stacks); len(stuck) > 0 {
		return cycleError(stuck)
	}
	return nil
}

// cyclicStacks returns the stacks depends_on cannot order (Kahn's peel); dependencies outside the set are ignored so a rejected stack does not taint its dependents.
func cyclicStacks(stacks []Stack) []string {
	inSet := make(map[string]bool, len(stacks))
	for _, s := range stacks {
		inSet[s.Name] = true
	}

	resolved := make(map[string]bool, len(stacks))
	for remaining := len(stacks); remaining > 0; {
		progressed := false
		for _, s := range stacks {
			if resolved[s.Name] {
				continue
			}
			allResolved := true
			for _, dep := range s.DependsOn {
				if inSet[dep] && !resolved[dep] {
					allResolved = false
					break
				}
			}
			if allResolved {
				resolved[s.Name] = true
				remaining--
				progressed = true
			}
		}
		if !progressed {
			break
		}
	}

	var stuck []string
	for _, s := range stacks {
		if !resolved[s.Name] {
			stuck = append(stuck, s.Name)
		}
	}
	return stuck
}

// cycleError is the depends_on cycle message both modes report.
func cycleError(stuck []string) error {
	return fmt.Errorf("depends_on cycle involving stacks: %s", strings.Join(stuck, ", "))
}

// applyDefaults fills an omitted project_directory from project_directory_base.
func (s *Stack) applyDefaults(projectDirectoryBase string) {
	if s.ProjectDirectory == "" && projectDirectoryBase != "" {
		s.ProjectDirectory = filepath.Join(projectDirectoryBase, s.Name)
	}
}

// applyStacksDefaults fills each host-config stack entry's omitted fields.
func (c *Config) applyStacksDefaults() {
	for i := range c.Stacks {
		c.Stacks[i].applyDefaults(c.ProjectDirectoryBase)
	}
}

// validateStacks checks the host config's stacks: list.
func (c *Config) validateStacks() error {
	seen := make(map[string]struct{}, len(c.Stacks))
	for i, s := range c.Stacks {
		if s.Name == "" {
			return fmt.Errorf("stacks[%d] has no name — add a name: field to this entry", i)
		}
		if IsReservedStackName(s.Name) {
			return fmt.Errorf("stack name %q is reserved for skipper's internal use (%s) — rename this stack", s.Name, strings.Join(ReservedStackNames(), ", "))
		}
		if _, dup := seen[s.Name]; dup {
			return fmt.Errorf("duplicate stack name %q — stack names must be unique, rename one of the two entries", s.Name)
		}
		seen[s.Name] = struct{}{}
		if err := s.validate(c.StackDiscovery); err != nil {
			return err
		}
	}
	// Under discovery c.Stacks is only the override subset; LoadRepoStacks validates depends_on against the full set.
	if c.StackDiscovery {
		return nil
	}
	return validateStackDependencies(c.Stacks)
}

// validate checks one stack entry; without discovery relative env_files/watch_dirs have no base, so they must be absolute.
func (s Stack) validate(discovery bool) error {
	// A relative project_directory would resolve against skipper's cwd: a silently wrong --project-directory.
	if s.ProjectDirectory != "" && !filepath.IsAbs(s.ProjectDirectory) {
		return fmt.Errorf("stack %q: project_directory %q must be an absolute path (start it with \"/\")", s.Name, s.ProjectDirectory)
	}
	if !discovery {
		for j, f := range s.EnvFiles {
			if !filepath.IsAbs(f) {
				return fmt.Errorf("stack %q: env_files[%d] %q must be an absolute path (start it with \"/\")", s.Name, j, f)
			}
		}
		for j, d := range s.WatchDirs {
			if !filepath.IsAbs(d) {
				return fmt.Errorf("stack %q: watch_dirs[%d] %q must be an absolute path (start it with \"/\")", s.Name, j, d)
			}
		}
	}
	if err := s.DeployHealthCheck.validate(); err != nil {
		return fmt.Errorf("stack %q: deploy_health_check: %w", s.Name, err)
	}
	if err := s.Hooks.validate(); err != nil {
		return fmt.Errorf("stack %q: hooks: %w", s.Name, err)
	}
	if err := s.Rollout.validate(); err != nil {
		return fmt.Errorf("stack %q: rollout: %w", s.Name, err)
	}
	if err := validateReleaseNotes(s.ReleaseNotes); err != nil {
		return fmt.Errorf("stack %q: %w", s.Name, err)
	}
	return nil
}

// validate rejects blank hook commands and a negative timeout.
func (h Hooks) validate() error {
	if h.TimeoutSeconds < 0 {
		return fmt.Errorf("timeout_seconds must not be negative, got %d", h.TimeoutSeconds)
	}
	for _, phase := range []struct {
		name string
		cmds []string
	}{{"pre_deploy", h.PreDeploy}, {"post_deploy", h.PostDeploy}} {
		for i, cmd := range phase.cmds {
			if strings.TrimSpace(cmd) == "" {
				return fmt.Errorf("%s[%d] is empty", phase.name, i)
			}
		}
	}
	return nil
}

// ValidateRolloutServices is the single source of the rollout eligibility rules (ADR-0040), run at discovery and deploy time.
func ValidateRolloutServices(services []string, cf *compose.File) error {
	for _, name := range services {
		svc, ok := cf.Services[name]
		if !ok {
			return fmt.Errorf("service %q is not defined in %s", name, compose.FileName)
		}
		if svc.PublishesPorts() {
			return fmt.Errorf("service %q publishes host ports; cannot run two replicas — route it via the proxy instead", name)
		}
		if svc.HasContainerName() {
			return fmt.Errorf("service %q sets container_name; compose cannot scale a named container — remove container_name to roll it", name)
		}
		if !svc.HasHealthcheck() {
			return fmt.Errorf("service %q has no healthcheck; rollout needs a readiness signal", name)
		}
	}
	return nil
}

// validate checks what the config alone decides; compose-dependent checks run in ValidateRolloutServices.
func (r *Rollout) validate() error {
	if r == nil {
		return nil
	}
	if len(r.Services) == 0 {
		return fmt.Errorf("services must list at least one service")
	}
	for i, svc := range r.Services {
		if strings.TrimSpace(svc) == "" {
			return fmt.Errorf("services[%d] is empty", i)
		}
	}
	if r.HealthTimeoutSeconds < 0 {
		return fmt.Errorf("health_timeout_seconds must not be negative, got %d", r.HealthTimeoutSeconds)
	}
	if r.DrainSeconds < 0 {
		return fmt.Errorf("drain_seconds must not be negative, got %d", r.DrainSeconds)
	}
	return nil
}
