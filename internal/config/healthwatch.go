package config

import "fmt"

// HealthWatch configures the health watchdog (ADR-0031); it rides the shared health poll cadence.
type HealthWatch struct {
	// DebouncePolls is how many polls a new status must persist before it is accepted.
	DebouncePolls int `yaml:"debounce_polls"`

	// AttributionWindowSeconds is how long after a deploy a transition counts as deploy-correlated.
	AttributionWindowSeconds int `yaml:"attribution_window_seconds"`

	// AlertCooldownSeconds rate-limits alerts per service and direction; suppressed ones are owed and caught up. nil means 1800, 0 disables.
	AlertCooldownSeconds *int `yaml:"alert_cooldown_seconds"`

	// Targets are the alert sinks, shaped like notification targets without on:; none still logs and persists.
	Targets []NotificationTarget `yaml:"targets"`
}

const (
	defaultHealthWatchDebouncePolls            = 2
	defaultHealthWatchAttributionWindowSeconds = 300
	defaultHealthWatchAlertCooldownSeconds     = 1800
)

// applyDefaults fills the omitted fields of a present health_watch section.
func (hw *HealthWatch) applyDefaults() {
	if hw == nil {
		return
	}
	if hw.DebouncePolls == 0 {
		hw.DebouncePolls = defaultHealthWatchDebouncePolls
	}
	if hw.AttributionWindowSeconds == 0 {
		hw.AttributionWindowSeconds = defaultHealthWatchAttributionWindowSeconds
	}
	if hw.AlertCooldownSeconds == nil {
		// An explicit 0 is the cooldown's off switch.
		d := defaultHealthWatchAlertCooldownSeconds
		hw.AlertCooldownSeconds = &d
	}
	for i := range hw.Targets {
		hw.Targets[i].applyDefaults()
	}
}

// validateHealthWatch requires a positive health poll interval, since the watchdog runs headless on it (ADR-0031).
func (c *Config) validateHealthWatch() error {
	if c.HealthWatch == nil {
		return nil
	}
	if err := c.HealthWatch.validate(); err != nil {
		return fmt.Errorf("health_watch: %w", err)
	}
	if !c.healthPollEnabled() {
		return fmt.Errorf("health_watch requires runtime_health_poll_interval_seconds > 0 (it drives the watch cadence)")
	}
	return nil
}

// validate checks a present health_watch section; defaults are applied first.
func (hw *HealthWatch) validate() error {
	if hw.DebouncePolls < 1 {
		return fmt.Errorf("debounce_polls must be >= 1, got %d", hw.DebouncePolls)
	}
	if hw.AttributionWindowSeconds < 0 {
		return fmt.Errorf("attribution_window_seconds must be >= 0, got %d", hw.AttributionWindowSeconds)
	}
	if hw.AlertCooldownSeconds != nil && *hw.AlertCooldownSeconds < 0 {
		return fmt.Errorf("alert_cooldown_seconds must be >= 0, got %d", *hw.AlertCooldownSeconds)
	}
	for i, t := range hw.Targets {
		if len(t.On) > 0 {
			return fmt.Errorf("targets[%d]: on is not valid for health_watch targets", i)
		}
		if t.Digest != "" {
			return fmt.Errorf("targets[%d]: digest is not valid for health_watch targets; health alerts are always sent one by one", i)
		}
		if err := t.validate(); err != nil {
			return fmt.Errorf("targets[%d]: %w", i, err)
		}
	}
	return nil
}
