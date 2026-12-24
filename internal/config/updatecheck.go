package config

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/polandy/skipper-cd/internal/compose"
	"github.com/polandy/skipper-cd/internal/imageref"
)

// UpdateCheck configures the read-only registry update check (ADR-0054); applying an update stays a git commit.
type UpdateCheck struct {
	// IntervalSeconds defaults to 21600; an explicit 0 disables the check and its registry requests.
	IntervalSeconds *int `yaml:"interval_seconds"`

	// Notify messages the notification targets when an update first appears; off by default.
	Notify *bool `yaml:"notify"`
}

const defaultUpdateCheckIntervalSeconds = 21600

// UpdateCheckInterval returns the effective cadence; 0 means disabled.
func (c *Config) UpdateCheckInterval() time.Duration {
	if c.UpdateCheck != nil && c.UpdateCheck.IntervalSeconds != nil {
		return time.Duration(*c.UpdateCheck.IntervalSeconds) * time.Second
	}
	return defaultUpdateCheckIntervalSeconds * time.Second
}

// UpdateCheckNotify reports whether a new update is sent to the notification targets.
func (c *Config) UpdateCheckNotify() bool {
	if c.UpdateCheck != nil && c.UpdateCheck.Notify != nil {
		return *c.UpdateCheck.Notify
	}
	return false
}

// EffectiveUpdateCheck reports whether the named stack takes part in the update check; never hashed.
func (c *Config) EffectiveUpdateCheck(stacks []Stack, name string) bool {
	return stackFlag(stacks, name, func(s Stack) *bool { return s.UpdateCheck.enabled() }, true)
}

// UpdateCandidates drops the tags the named stack's update_check rules out for service.
func (c *Config) UpdateCandidates(stacks []Stack, name, service string, tags []string) []string {
	for _, s := range stacks {
		if s.Name == name {
			return s.UpdateCheck.candidates(service, tags)
		}
	}
	return tags
}

// Rule names reported for a tag the update_check of a stack removes.
const (
	UpdateCheckRuleIgnore = "ignore"
	UpdateCheckRuleMax    = "max"
)

// UpdateHiddenBy names the update_check rule of the named stack that removes tag for service, and the rule's value if it has one; an empty rule when none does.
func (c *Config) UpdateHiddenBy(stacks []Stack, name, service, tag string) (rule, limit string) {
	for _, s := range stacks {
		if s.Name == name {
			return s.UpdateCheck.hiddenBy(service, tag)
		}
	}
	return "", ""
}

// StackUpdateCheck is a stack's update_check: a boolean switches the check, a mapping narrows it and leaves it on.
type StackUpdateCheck struct {
	// Enabled is the boolean form; nil for a mapping.
	Enabled *bool
	// Ignore lists, per service, tags never offered as an update.
	Ignore map[string][]string
	// Max holds, per service, the version every offered tag stays below.
	Max map[string]imageref.Ceiling
}

// UnmarshalYAML accepts a boolean or a mapping with ignore and max; an unknown key is an error because KnownFields does not reach a node decode.
func (uc *StackUpdateCheck) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind != yaml.MappingNode {
		var on bool
		if value.Decode(&on) != nil { // also takes yes/no/on/off, which a tag check would reject
			got := strconv.Quote(value.Value)
			if value.Kind == yaml.SequenceNode {
				got = "a list"
			}
			return fmt.Errorf("line %d: update_check must be true, false or a mapping with ignore or max, got %s", value.Line, got)
		}
		uc.Enabled = &on
		return nil
	}
	for i := 0; i < len(value.Content); i += 2 {
		if key := value.Content[i]; key.Value != "ignore" && key.Value != "max" {
			return fmt.Errorf("line %d: update_check: unknown key %q; use ignore or max", key.Line, key.Value)
		}
	}
	var raw struct {
		Ignore map[string][]string `yaml:"ignore"`
		Max    map[string]string   `yaml:"max"`
	}
	if err := value.Decode(&raw); err != nil {
		return err
	}
	uc.Ignore = raw.Ignore
	uc.Max = make(map[string]imageref.Ceiling, len(raw.Max))
	for _, service := range slices.Sorted(maps.Keys(raw.Max)) {
		ceiling, err := imageref.ParseCeiling(raw.Max[service])
		if err != nil {
			return fmt.Errorf("line %d: update_check.max.%s: %w", value.Line, service, err)
		}
		uc.Max[service] = ceiling
	}
	return nil
}

// enabled returns the boolean form's value; nil means inherit.
func (uc *StackUpdateCheck) enabled() *bool {
	if uc == nil {
		return nil
	}
	return uc.Enabled
}

// validateServices checks the services named under ignore and max; include: hides services, so such a file is not checked.
func (uc *StackUpdateCheck) validateServices(cf *compose.File) error {
	if uc == nil || len(cf.Include) > 0 {
		return nil
	}
	for _, service := range slices.Sorted(maps.Keys(uc.Ignore)) {
		if _, ok := cf.Services[service]; !ok {
			return fmt.Errorf("ignore: service %q is not defined in %s", service, compose.FileName)
		}
	}
	for _, service := range slices.Sorted(maps.Keys(uc.Max)) {
		if _, ok := cf.Services[service]; !ok {
			return fmt.Errorf("max: service %q is not defined in %s", service, compose.FileName)
		}
	}
	return nil
}

// hiddenBy names the rule that removes tag for service; ignore wins over max.
func (uc *StackUpdateCheck) hiddenBy(service, tag string) (rule, limit string) {
	if uc == nil {
		return "", ""
	}
	if slices.Contains(uc.Ignore[service], tag) {
		return UpdateCheckRuleIgnore, ""
	}
	if ceiling, capped := uc.Max[service]; capped && !ceiling.Allows(tag) {
		return UpdateCheckRuleMax, ceiling.String()
	}
	return "", ""
}

// candidates returns tags without those ruled out for service.
func (uc *StackUpdateCheck) candidates(service string, tags []string) []string {
	if uc == nil {
		return tags
	}
	ignored := uc.Ignore[service]
	ceiling, capped := uc.Max[service]
	var kept []string
	for _, t := range tags {
		if !slices.Contains(ignored, t) && (!capped || ceiling.Allows(t)) {
			kept = append(kept, t)
		}
	}
	return kept
}

// validateUpdateCheck checks the optional update_check section.
func (c *Config) validateUpdateCheck() error {
	if err := c.UpdateCheck.validate(); err != nil {
		return fmt.Errorf("update_check: %w", err)
	}
	return nil
}

// validate checks a present update_check section.
func (uc *UpdateCheck) validate() error {
	if uc == nil {
		return nil
	}
	if uc.IntervalSeconds != nil && *uc.IntervalSeconds < 0 {
		return fmt.Errorf("interval_seconds must be >= 0 (0 disables the update check), got %d", *uc.IntervalSeconds)
	}
	return nil
}
