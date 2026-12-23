package config

// DeviationCheck switches the comparison of running containers with the recorded baseline (ADR-0079).
type DeviationCheck struct {
	Enabled *bool `yaml:"enabled"`
	Notify  *bool `yaml:"notify"`
}

// applyDefaults switches both on when omitted.
func (d *DeviationCheck) applyDefaults() {
	on := true
	if d.Enabled == nil {
		d.Enabled = &on
	}
	if d.Notify == nil {
		d.Notify = &on
	}
}

// DeviationCheckEnabled reports whether the check runs at all; unset means on.
func (c *Config) DeviationCheckEnabled() bool {
	return c.DeviationCheck.Enabled == nil || *c.DeviationCheck.Enabled
}

// DeviationNotify reports whether a deviation may be notified; unset means on.
func (c *Config) DeviationNotify() bool {
	return c.DeviationCheck.Notify == nil || *c.DeviationCheck.Notify
}
