// Package roster builds the Stacks-view inventory: every declared stack with its last outcome (docs/dev/stack-roster-spec.md).
package roster

import (
	"slices"
	"sort"
	"time"

	"github.com/polandy/skipper-cd/internal/audit"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/deviation"
	"github.com/polandy/skipper-cd/internal/events"
)

// recentCap bounds the records per entry for the outcome strip (≤ 10 dots, UI_SPEC.md).
const recentCap = 10

// incidentStatuses are the bad terminal outcomes the last-incident line and incident badge count.
var incidentStatuses = map[events.Status]bool{
	events.StatusFailed:              true,
	events.StatusRolledBack:          true,
	events.StatusRolledBackUnhealthy: true,
	events.StatusHealExhausted:       true,
}

// OutcomeRef is a compact terminal audit record; Stack is set only on the incident list, Commit only on the strip.
type OutcomeRef struct {
	Stack  string        `json:"stack,omitempty"`
	Status events.Status `json:"status"`
	At     time.Time     `json:"at"`
	Commit string        `json:"commit,omitempty"`
}

// Entry is one stack's inventory row; the UI resolves the icon from Name.
type Entry struct {
	Name string `json:"name"`
	// Disabled marks a stack parked with disabled: true; it carries no live outcome.
	Disabled bool `json:"disabled"`
	// LastStatus is the newest terminal status; empty means never deployed.
	LastStatus events.Status `json:"last_status,omitempty"`
	LastAt     *time.Time    `json:"last_at,omitempty"`
	LastCommit string        `json:"last_commit,omitempty"`
	// Recent lists the newest terminal records, newest first, at most recentCap.
	Recent []OutcomeRef `json:"recent,omitempty"`
	// LastIncident is the newest bad record once later successes took LastStatus; nil when none or the newest is bad.
	LastIncident *OutcomeRef `json:"last_incident,omitempty"`
	// Healed7d counts the self-heals of the last healWindow; 0 is omitted.
	Healed7d int `json:"healed_7d,omitempty"`
	// Hooks carries the deploy-hook command lines (ADR-0038); nil when none.
	Hooks *Hooks `json:"hooks,omitempty"`
	// Rollout carries the zero-downtime rollout services (ADR-0040); nil when none.
	Rollout *Rollout `json:"rollout,omitempty"`
	// Watched lists the input files whose hashes decide a redeploy, as of the last successful deploy.
	Watched []string `json:"watched,omitempty"`
	// WatchedConfig reports the deploy-shaping config is hashed too; not in Watched since its key is no real file.
	WatchedConfig bool `json:"watched_config,omitempty"`
	// NoIcon marks a stack known to have no icon, so the UI skips the request and shows the monogram.
	NoIcon bool `json:"no_icon,omitempty"`
	// Held is set while the pending change is held (ADR-0062) or backing off (ADR-0064); nil otherwise.
	Held *Held `json:"held,omitempty"`
	// PendingChange names the change that is in Git and not applied (ADR-0080); nil otherwise.
	PendingChange *PendingRef `json:"pending_change,omitempty"`
	// Rollback is the effective rollback policy: "always", "never" or "patch_only" (ADR-0074); empty when the builder was given none.
	Rollback string `json:"rollback,omitempty"`
	// SelfHeal says self-heal corrects this stack (ADR-0029).
	SelfHeal bool `json:"self_heal,omitempty"`
	// DependsOn lists the stacks that deploy before this one (ADR-0032).
	DependsOn []string `json:"depends_on,omitempty"`
	// DeviationCheck says the configuration has the deviation check on for this stack (ADR-0079).
	DeviationCheck bool `json:"deviation_check"`
	// Deviation says the running containers are not the ones last applied (ADR-0079); nil otherwise.
	Deviation *deviation.Deviation `json:"deviation,omitempty"`
}

// Held describes a held change; for a pre-start failure Attempts counts failures and RetryAt is the backoff (ADR-0064).
type Held struct {
	Since    time.Time     `json:"since"`
	Status   events.Status `json:"status"`
	Commit   string        `json:"commit,omitempty"`
	Attempts int           `json:"attempts,omitempty"`
	RetryAt  time.Time     `json:"retry_at,omitzero"`
}

// PendingRef is the short form of a pending change (ADR-0080); it carries no diff.
type PendingRef struct {
	Kind         string                      `json:"kind"`
	Commit       string                      `json:"commit,omitempty"`
	Since        time.Time                   `json:"since"`
	ImageChanges []events.ServiceImageChange `json:"image_changes,omitempty"`
}

// Hooks is the roster view of a stack's deploy hooks: command lines only.
type Hooks struct {
	PreDeploy  []string `json:"pre_deploy,omitempty"`
	PostDeploy []string `json:"post_deploy,omitempty"`
}

// Rollout is the roster view of a stack's rollout: services only.
type Rollout struct {
	Services []string `json:"services,omitempty"`
}

// Build merges the deploy set and the disabled names with per-stack outcomes, enabled stacks first, each alphabetical.
func Build(stacks []config.Stack, disabled []string, history func(name string) []audit.Record, watched func(name string) (files []string, config bool)) []Entry {
	entries := make([]Entry, 0, len(stacks)+len(disabled))

	for _, s := range stacks {
		e := Entry{Name: s.Name, DependsOn: slices.Clone(s.DependsOn)}
		if recs := history(s.Name); len(recs) > 0 {
			ts := recs[0].Timestamp
			e.LastStatus = recs[0].Status
			e.LastAt = &ts
			e.LastCommit = recs[0].CommitSHA
			e.Recent = recentOutcomes(recs)
			e.LastIncident = lastIncident(recs)
		}
		if len(s.Hooks.PreDeploy) > 0 || len(s.Hooks.PostDeploy) > 0 {
			e.Hooks = &Hooks{PreDeploy: s.Hooks.PreDeploy, PostDeploy: s.Hooks.PostDeploy}
		}
		if s.Rollout != nil && len(s.Rollout.Services) > 0 {
			e.Rollout = &Rollout{Services: s.Rollout.Services}
		}
		if watched != nil {
			e.Watched, e.WatchedConfig = watched(s.Name)
		}
		entries = append(entries, e)
	}
	for _, name := range disabled {
		// Skipper deploys and watches nothing of a parked stack, whatever its history says.
		entries = append(entries, Entry{Name: name, Disabled: true})
	}

	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].Disabled != entries[j].Disabled {
			return !entries[i].Disabled // enabled before disabled
		}
		return entries[i].Name < entries[j].Name
	})
	return entries
}

// recentOutcomes projects the newest records onto strip refs, capped at recentCap.
func recentOutcomes(recs []audit.Record) []OutcomeRef {
	count := min(len(recs), recentCap)
	out := make([]OutcomeRef, 0, count)
	for _, r := range recs[:count] {
		out = append(out, OutcomeRef{Status: r.Status, At: r.Timestamp, Commit: r.CommitSHA})
	}
	return out
}

// lastIncident scans all retained history, not just the strip window, so visibility never depends on later traffic.
func lastIncident(recs []audit.Record) *OutcomeRef {
	for i, r := range recs {
		if !incidentStatuses[r.Status] {
			continue
		}
		if i == 0 {
			return nil
		}
		return &OutcomeRef{Status: r.Status, At: r.Timestamp}
	}
	return nil
}
