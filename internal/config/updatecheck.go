package config

import (
	"fmt"
	"time"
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
	return stackFlag(stacks, name, func(s Stack) *bool { return s.UpdateCheck }, true)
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
