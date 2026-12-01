package config

import (
	"fmt"
	"net/url"

	"gopkg.in/yaml.v3"
)

// HealthCheck is a stack's post-deploy gate (ADR-0022, ADR-0072); a boolean scalar disables or enables it (ADR-0049).
type HealthCheck struct {
	// Enabled is the explicit switch (ADR-0049); nil is unset, false suppresses the automatic gate, and the tag carries it into ConfigHash.
	Enabled *bool `yaml:"enabled,omitempty"`

	// TimeoutSeconds bounds the readiness wait and the probe; 0 derives it from the compose healthchecks (ADR-0072).
	TimeoutSeconds int `yaml:"timeout_seconds"`

	// URL is probed until it answers 2xx; anything else within TimeoutSeconds rolls the deploy back.
	URL string `yaml:"url"`
}

// UnmarshalYAML accepts a boolean scalar (explicit off/on, ADR-0049) or a mapping.
func (hc *HealthCheck) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == yaml.ScalarNode {
		var enabled bool
		if err := value.Decode(&enabled); err != nil {
			return fmt.Errorf("deploy_health_check must be a mapping or a boolean (true/false), got %q", value.Value)
		}
		hc.Enabled = &enabled
		return nil
	}
	// Decode the mapping without recursing back into this method.
	type rawHealthCheck HealthCheck
	var raw rawHealthCheck
	if err := value.Decode(&raw); err != nil {
		return err
	}
	*hc = HealthCheck(raw)
	return nil
}

// IsDisabled reports an explicit deploy_health_check: false; nil is absent, not disabled, so the automatic gate may apply.
func (hc *HealthCheck) IsDisabled() bool {
	return hc != nil && hc.Enabled != nil && !*hc.Enabled
}

// MinHealthCheckTimeoutSeconds floors a derived gate timeout and is the timeout when nothing can be derived (ADR-0072).
const MinHealthCheckTimeoutSeconds = 60

// legacyDefaultHealthCheckTimeoutSeconds is the old filled-in default; ConfigHash keeps hashing it so nothing redeploys.
const legacyDefaultHealthCheckTimeoutSeconds = 60

// validate checks a stack's optional deploy_health_check section.
func (hc *HealthCheck) validate() error {
	if hc == nil {
		return nil
	}
	if hc.TimeoutSeconds < 0 {
		return fmt.Errorf("timeout_seconds must not be negative, got %d", hc.TimeoutSeconds)
	}
	if hc.URL != "" {
		if u, err := url.ParseRequestURI(hc.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return fmt.Errorf("url %q must be a valid http(s) URL", hc.URL)
		}
	}
	return nil
}
