package roster

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/polandy/skipper-cd/internal/audit"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/deviation"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/updatecheck"
	"github.com/polandy/skipper-cd/internal/updatenotes"
)

// State is the `stacks` SSE snapshot: the parked names (discovery mode) and the full roster.
type State struct {
	Disabled []string `json:"disabled"`
	Roster   []Entry  `json:"roster"`
	// RepoWebURL links commit SHAs; it rides this state so the fan-in carries each peer's own forge (ADR-0048).
	RepoWebURL string `json:"repo_web_url,omitempty"`
	// Updates is the latest update check (ADR-0054); nil until one has run.
	Updates *updatecheck.Snapshot `json:"updates,omitempty"`
	// UpdateNotes is one line per update; nil without the update check.
	UpdateNotes *updatenotes.Summary `json:"update_notes,omitempty"`
	// Incidents24h lists bad records of the last 24 h; the client re-filters on its own clock so the count ages out.
	Incidents24h []OutcomeRef `json:"incidents_24h,omitempty"`
	// Failing names the system phases and excluded stacks that fail now.
	Failing []string `json:"failing,omitempty"`
}

// RepoRef identifies the deploy repo for the UI: clone dir and forge browse URL.
type RepoRef struct {
	Dir    string
	WebURL string
}

const (
	incidentWindow = 24 * time.Hour
	incidentsCap   = 50
	// healWindow is the span Entry.Healed7d covers.
	healWindow = 7 * 24 * time.Hour
)

// BuildState assembles the `stacks` snapshot; updates is nil while no check has run, notes without records or model.
func BuildState(stacks []config.Stack, disabled []string, auditLog *audit.Log, tracked map[string][]string, repo RepoRef, updates *updatecheck.Snapshot, notes *updatenotes.Summary) State {
	s := buildState(stacks, disabled, auditLog, tracked, repo, updates, time.Now())
	s.UpdateNotes = notes
	return s
}

// buildState is BuildState with an injected clock for the incident and heal windows.
func buildState(stacks []config.Stack, disabled []string, auditLog *audit.Log, tracked map[string][]string, repo RepoRef, updates *updatecheck.Snapshot, now time.Time) State {
	history := func(name string) []audit.Record { return auditLog.Stack(name, 0) }
	watched := func(name string) ([]string, bool) { return splitTrackedPaths(tracked[name], repo.Dir) }
	entries := Build(stacks, disabled, history, watched)
	for i := range entries {
		if !entries[i].Disabled {
			entries[i].Healed7d = healsSince(history(entries[i].Name), now.Add(-healWindow))
		}
	}
	return State{
		Disabled:     disabled,
		Roster:       entries,
		RepoWebURL:   repo.WebURL,
		Updates:      updates,
		Incidents24h: recentIncidents(auditLog, now),
	}
}

// WithIcons flags each roster entry noIcon reports as icon-less; a nil noIcon leaves the state as is.
func (s State) WithIcons(noIcon func(name string) bool) State {
	if noIcon == nil {
		return s
	}
	roster := make([]Entry, len(s.Roster))
	copy(roster, s.Roster)
	for i := range roster {
		roster[i].NoIcon = noIcon(roster[i].Name)
	}
	s.Roster = roster
	return s
}

// WithHeld marks each roster entry named in held as held (ADR-0062).
func (s State) WithHeld(held map[string]Held) State {
	if len(held) == 0 {
		return s
	}
	roster := make([]Entry, len(s.Roster))
	copy(roster, s.Roster)
	for i := range roster {
		if h, ok := held[roster[i].Name]; ok {
			roster[i].Held = &h
		}
	}
	s.Roster = roster
	return s
}

// WithPending names the pending change of each roster entry named in m.
func (s State) WithPending(m map[string]PendingRef) State {
	if len(m) == 0 {
		return s
	}
	roster := make([]Entry, len(s.Roster))
	copy(roster, s.Roster)
	for i := range roster {
		if p, ok := m[roster[i].Name]; ok {
			roster[i].PendingChange = &p
		}
	}
	s.Roster = roster
	return s
}

// WithDeviations marks each deployable entry named in m with its deviation (ADR-0079).
func (s State) WithDeviations(m map[string]deviation.Deviation) State {
	if len(m) == 0 {
		return s
	}
	roster := make([]Entry, len(s.Roster))
	copy(roster, s.Roster)
	for i := range roster {
		if d, ok := m[roster[i].Name]; ok && !roster[i].Disabled {
			roster[i].Deviation = &d
		}
	}
	s.Roster = roster
	return s
}

// WithDeviationCheck flags each entry on reports as compared with its baseline; a nil on flags all.
func (s State) WithDeviationCheck(on func(name string) bool) State {
	roster := make([]Entry, len(s.Roster))
	copy(roster, s.Roster)
	for i := range roster {
		roster[i].DeviationCheck = on == nil || on(roster[i].Name)
	}
	s.Roster = roster
	return s
}

// Policy is what skipper does for a stack beyond deploying it.
type Policy struct {
	Rollback string
	SelfHeal bool
}

// WithPolicies sets each deployable entry's rollback policy and self-heal flag; a nil func leaves them empty.
func (s State) WithPolicies(policy func(stack string) Policy) State {
	if policy == nil {
		return s
	}
	roster := make([]Entry, len(s.Roster))
	copy(roster, s.Roster)
	for i := range roster {
		if roster[i].Disabled {
			continue
		}
		p := policy(roster[i].Name)
		roster[i].Rollback, roster[i].SelfHeal = p.Rollback, p.SelfHeal
	}
	s.Roster = roster
	return s
}

// recentIncidents collects the window's bad records across stacks, newest first, capped.
func recentIncidents(auditLog *audit.Log, now time.Time) []OutcomeRef {
	cutoff := now.Add(-incidentWindow)
	var out []OutcomeRef
	for _, r := range auditLog.Recent(0) { // newest first
		if r.Timestamp.Before(cutoff) {
			continue
		}
		if !incidentStatuses[r.Status] {
			continue
		}
		out = append(out, OutcomeRef{Stack: r.Stack, Status: r.Status, At: r.Timestamp})
		if len(out) == incidentsCap {
			break
		}
	}
	return out
}

// healsSince counts the healed records at or after cutoff.
func healsSince(recs []audit.Record, cutoff time.Time) int {
	n := 0
	for _, r := range recs {
		if r.Status == events.StatusHealed && !r.Timestamp.Before(cutoff) {
			n++
		}
	}
	return n
}

// splitTrackedPaths shows clone paths repo-relative, host paths absolute, and splits out the synthetic config key, which is no real file.
func splitTrackedPaths(paths []string, repoDir string) (files []string, configHashed bool) {
	for _, p := range paths {
		if filepath.Base(p) == config.RepoConfigFileName {
			configHashed = true
			continue
		}
		if rel, err := filepath.Rel(repoDir, p); err == nil && !strings.HasPrefix(rel, "..") {
			files = append(files, rel)
			continue
		}
		files = append(files, p)
	}
	return files, configHashed
}

// WithFailing names what fails now without a roster entry of its own.
func (s State) WithFailing(names []string) State {
	s.Failing = names
	return s
}
