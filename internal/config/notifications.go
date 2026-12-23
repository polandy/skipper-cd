package config

import (
	"fmt"
	"net/url"

	"github.com/polandy/skipper-cd/internal/events"
)

// NotificationTarget is one outbound sink: URL, provider shape and trigger statuses (ADR-0020).
type NotificationTarget struct {
	// Format is "signal", "ntfy" or "generic" (default).
	Format string `yaml:"format"`

	// URL is the POST endpoint; for "signal" the formatter appends /v2/send.
	URL string `yaml:"url"`

	// On lists the triggering statuses; empty means every deploy outcome, without the opt-in NotifyOnRemoved.
	On []string `yaml:"on"`

	// Prefix labels "signal" and "ntfy" messages as "[<prefix>] "; ignored by "generic".
	Prefix string `yaml:"prefix"`

	// Headers are static request headers ("generic" and "ntfy" only).
	Headers map[string]string `yaml:"headers"`

	// Number is the Signal sender number ("signal" format only, required).
	Number string `yaml:"number"`

	// Recipients are the Signal numbers ("signal" only, non-empty).
	Recipients []string `yaml:"recipients"`

	// Digest is "per_run" (default) or "off"; see docs/dev/notification-digest-spec.md.
	Digest string `yaml:"digest"`
}

// Notification format values for NotificationTarget.Format.
const (
	NotifyFormatSignal  = "signal"
	NotifyFormatGeneric = "generic"
	NotifyFormatNtfy    = "ntfy"
)

// Digest modes for NotificationTarget.Digest.
const (
	NotifyDigestPerRun = "per_run"
	NotifyDigestOff    = "off"
)

// Terminal deploy statuses accepted in NotificationTarget.On.
const (
	NotifyOnFailed              = string(events.StatusFailed)
	NotifyOnSuccess             = string(events.StatusSuccess)
	NotifyOnRolledBack          = string(events.StatusRolledBack)
	NotifyOnRolledBackUnhealthy = string(events.StatusRolledBackUnhealthy)
	// NotifyOnHealExhausted fires when self-heal gave up on a stack (ADR-0029); part of the default set.
	NotifyOnHealExhausted = string(events.StatusHealExhausted)
	// NotifyOnRemoved fires when a stack left the deploy set (ADR-0036); opt-in, never part of the default set.
	NotifyOnRemoved = string(events.StatusRemoved)
)

// applyNotificationsDefaults fills every target's omitted format and on.
func (c *Config) applyNotificationsDefaults() {
	for i := range c.Notifications {
		t := &c.Notifications[i]
		t.applyDefaults()
		if len(t.On) == 0 {
			t.On = []string{NotifyOnFailed, NotifyOnSuccess, NotifyOnRolledBack, NotifyOnRolledBackUnhealthy, NotifyOnHealExhausted}
		}
		if t.Digest == "" {
			t.Digest = NotifyDigestPerRun
		}
	}
}

// validateNotifications checks every deploy notification target.
func (c *Config) validateNotifications() error {
	for i, t := range c.Notifications {
		if err := t.validate(); err != nil {
			return fmt.Errorf("notifications[%d]: %w", i, err)
		}
	}
	return nil
}

// applyDefaults fills the omitted format; shared by deploy and health targets.
func (t *NotificationTarget) applyDefaults() {
	if t.Format == "" {
		t.Format = NotifyFormatGeneric
	}
}

// validate checks a single notification target; defaults are applied first.
func (t NotificationTarget) validate() error {
	switch t.Format {
	case NotifyFormatSignal, NotifyFormatGeneric, NotifyFormatNtfy:
	default:
		return fmt.Errorf("unknown format %q, must be %q, %q or %q", t.Format, NotifyFormatSignal, NotifyFormatNtfy, NotifyFormatGeneric)
	}

	if t.URL == "" {
		return fmt.Errorf("url is required (the endpoint the notification is POSTed to)")
	}
	if u, err := url.ParseRequestURI(t.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("url %q must be a valid http(s) URL", t.URL)
	}

	for _, s := range t.On {
		switch s {
		case NotifyOnFailed, NotifyOnSuccess, NotifyOnRolledBack, NotifyOnRolledBackUnhealthy, NotifyOnHealExhausted, NotifyOnRemoved:
		default:
			return fmt.Errorf("unknown on value %q, must be one of %q, %q, %q, %q, %q, %q",
				s, NotifyOnFailed, NotifyOnSuccess, NotifyOnRolledBack, NotifyOnRolledBackUnhealthy, NotifyOnHealExhausted, NotifyOnRemoved)
		}
	}

	switch t.Digest {
	case "", NotifyDigestPerRun, NotifyDigestOff:
	default:
		return fmt.Errorf("unknown digest value %q, must be %q or %q", t.Digest, NotifyDigestPerRun, NotifyDigestOff)
	}

	// Signal identity fields are required for and exclusive to the signal format.
	if t.Format == NotifyFormatSignal {
		if t.Number == "" {
			return fmt.Errorf("signal format requires number")
		}
		if len(t.Recipients) == 0 {
			return fmt.Errorf("signal format requires at least one recipient")
		}
	} else if t.Number != "" || len(t.Recipients) > 0 {
		return fmt.Errorf("number/recipients are only valid for the signal format")
	}

	return nil
}
