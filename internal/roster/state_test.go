package roster

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/audit"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/deviation"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/updatecheck"
	"github.com/polandy/skipper-cd/internal/updatenotes"
)

func TestBuildState_CarriesRepoWebURLForCommitLinks(t *testing.T) {
	const webURL = "https://forge.example.com/owner/repo"

	state := BuildState(nil, nil, audit.NewLog(t.TempDir()), nil, RepoRef{Dir: "/var/lib/skipper/repo", WebURL: webURL}, nil, nil)

	if state.RepoWebURL != webURL {
		t.Errorf("RepoWebURL = %q, want %q", state.RepoWebURL, webURL)
	}
	body, err := json.Marshal(state)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(body), `"repo_web_url":"`+webURL+`"`) {
		t.Errorf("snapshot JSON missing repo_web_url: %s", body)
	}
}

func TestBuildState_MergesNewestAuditRecordAndTrackedPaths(t *testing.T) {
	const repoDir = "/var/lib/skipper/repo"
	ts := time.Date(2026, 7, 28, 9, 0, 0, 0, time.UTC)

	auditLog := audit.NewLog(t.TempDir())
	auditLog.Record(events.DeployEvent{Stack: "web", Status: events.StatusFailed, Timestamp: ts.Add(-time.Hour), Commits: []events.CommitInfo{{SHA: "0000000"}}})
	auditLog.Record(events.DeployEvent{Stack: "web", Status: events.StatusSuccess, Timestamp: ts, Commits: []events.CommitInfo{{SHA: "a1b2c3d"}}})

	state := BuildState(
		// "idle" has never deployed: no audit record, no tracked paths.
		[]config.Stack{{Name: "web"}, {Name: "idle"}},
		[]string{"experiments"},
		auditLog,
		map[string][]string{"web": {repoDir + "/modules/web/docker-compose.yml", repoDir + "/modules/skipper.yaml"}},
		RepoRef{Dir: repoDir},
		nil,
		nil,
	)

	byName := map[string]Entry{}
	for _, e := range state.Roster {
		byName[e.Name] = e
	}
	if len(state.Roster) != 3 {
		t.Fatalf("roster = %+v, want both enabled stacks and the disabled one", state.Roster)
	}
	if idle := byName["idle"]; idle.LastStatus != "" || idle.LastAt != nil || len(idle.Watched) != 0 {
		t.Errorf("idle entry = %+v, want no outcome and no watched paths", idle)
	}
	web := byName["web"]
	if web.LastStatus != events.StatusSuccess || web.LastCommit != "a1b2c3d" {
		t.Errorf("web entry = %+v, want the newest record (success/a1b2c3d)", web)
	}
	if !slices.Equal(web.Watched, []string{"modules/web/docker-compose.yml"}) || !web.WatchedConfig {
		t.Errorf("web watched = %v config=%t, want the repo-relative compose file and the config flag", web.Watched, web.WatchedConfig)
	}
	if !slices.Equal(state.Disabled, []string{"experiments"}) {
		t.Errorf("Disabled = %v, want [experiments]", state.Disabled)
	}
}

func TestBuildState_OmitsRepoWebURLWhenNoneDerivable(t *testing.T) {
	state := BuildState(nil, nil, audit.NewLog(t.TempDir()), nil, RepoRef{Dir: "/var/lib/skipper/repo"}, nil, nil)

	body, err := json.Marshal(state)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(body), "repo_web_url") {
		t.Errorf("snapshot JSON should omit repo_web_url, got: %s", body)
	}
}

func TestSplitTrackedPaths(t *testing.T) {
	const repoDir = "/var/lib/skipper/repo"

	tests := []struct {
		name       string
		paths      []string
		want       []string
		wantConfig bool
	}{
		{
			name:  "repo files show repo-relative",
			paths: []string{repoDir + "/modules/gitea/docker-compose.yml"},
			want:  []string{"modules/gitea/docker-compose.yml"},
		},
		{
			name:  "host paths stay absolute",
			paths: []string{"/run/secrets/rendered/skipper/compose.env", "/etc/skipper/vars.env"},
			want:  []string{"/run/secrets/rendered/skipper/compose.env", "/etc/skipper/vars.env"},
		},
		{
			name:  "a mixed list keeps its order",
			paths: []string{repoDir + "/modules/web/docker-compose.yml", "/run/secrets/compose.env"},
			want:  []string{"modules/web/docker-compose.yml", "/run/secrets/compose.env"},
		},
		{
			name:  "a sibling of the clone stays absolute",
			paths: []string{"/var/lib/skipper/state.yaml"},
			want:  []string{"/var/lib/skipper/state.yaml"},
		},
		{
			name:  "nothing recorded yields nothing",
			paths: nil,
			want:  nil,
		},
		{
			name:       "the synthetic config key is split out",
			paths:      []string{repoDir + "/modules/web/docker-compose.yml", repoDir + "/modules/skipper.yaml"},
			want:       []string{"modules/web/docker-compose.yml"},
			wantConfig: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, gotConfig := splitTrackedPaths(tc.paths, repoDir)
			if !slices.Equal(got, tc.want) {
				t.Errorf("splitTrackedPaths(%v) files = %v, want %v", tc.paths, got, tc.want)
			}
			if gotConfig != tc.wantConfig {
				t.Errorf("splitTrackedPaths(%v) config = %t, want %t", tc.paths, gotConfig, tc.wantConfig)
			}
		})
	}
}

func TestBuildState_Incidents24hFiltersWindowAndStatuses(t *testing.T) {
	now := time.Date(2026, 8, 5, 12, 0, 0, 0, time.UTC)
	auditLog := audit.NewLog(t.TempDir())
	// Inside the window: one rollback, one failure, one success (not counted).
	auditLog.Record(events.DeployEvent{Stack: "nextcloud", Status: events.StatusRolledBack, Timestamp: now.Add(-time.Hour)})
	auditLog.Record(events.DeployEvent{Stack: "web", Status: events.StatusFailed, Timestamp: now.Add(-2 * time.Hour)})
	auditLog.Record(events.DeployEvent{Stack: "nextcloud", Status: events.StatusSuccess, Timestamp: now.Add(-30 * time.Minute)})
	// Outside the window: an old failure that must not count.
	auditLog.Record(events.DeployEvent{Stack: "web", Status: events.StatusFailed, Timestamp: now.Add(-25 * time.Hour)})

	state := buildState([]config.Stack{{Name: "web"}, {Name: "nextcloud"}}, nil, auditLog, nil, RepoRef{}, nil, now)

	if len(state.Incidents24h) != 2 {
		t.Fatalf("incidents_24h = %+v, want the rollback and the fresh failure only", state.Incidents24h)
	}
	// Newest first, each naming its stack (the cross-stack list needs it).
	if state.Incidents24h[0].Stack != "nextcloud" || state.Incidents24h[0].Status != events.StatusRolledBack {
		t.Errorf("incidents_24h[0] = %+v, want the nextcloud rollback first", state.Incidents24h[0])
	}
	if state.Incidents24h[1].Stack != "web" || state.Incidents24h[1].Status != events.StatusFailed {
		t.Errorf("incidents_24h[1] = %+v, want the web failure", state.Incidents24h[1])
	}
}

func TestBuildState_CountsHealsOfTheLastSevenDays(t *testing.T) {
	now := time.Date(2026, 8, 5, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name string
		ages []time.Duration // of the healed records
		want int
	}{
		{"none", nil, 0},
		{"one", []time.Duration{time.Hour}, 1},
		{"two", []time.Duration{time.Hour, 2 * time.Hour}, 2},
		{"twelve", slices.Repeat([]time.Duration{time.Hour}, 12), 12},
		{"the window's edge counts, a second past it does not", []time.Duration{healWindow, healWindow + time.Second}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			auditLog := audit.NewLog("")
			for _, age := range tc.ages {
				auditLog.Record(events.DeployEvent{Stack: "web", Status: events.StatusHealed, Timestamp: now.Add(-age)})
			}
			auditLog.Record(events.DeployEvent{Stack: "web", Status: events.StatusSuccess, Timestamp: now})
			auditLog.Record(events.DeployEvent{Stack: "api", Status: events.StatusHealed, Timestamp: now})

			state := buildState([]config.Stack{{Name: "web"}}, []string{"api"}, auditLog, nil, RepoRef{}, nil, now)

			if got := state.Roster[0].Healed7d; got != tc.want {
				t.Errorf("web healed_7d = %d, want %d", got, tc.want)
			}
			if got := state.Roster[1].Healed7d; got != 0 {
				t.Errorf("a parked stack carries no count, got %d", got)
			}
			body, err := json.Marshal(state.Roster[0])
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			if got := strings.Contains(string(body), `"healed_7d"`); got != (tc.want > 0) {
				t.Errorf("healed_7d present = %t for a count of %d: %s", got, tc.want, body)
			}
		})
	}
}

func TestBuildState_Incidents24hOmittedWhenClean(t *testing.T) {
	now := time.Date(2026, 8, 5, 12, 0, 0, 0, time.UTC)
	auditLog := audit.NewLog(t.TempDir())
	auditLog.Record(events.DeployEvent{Stack: "web", Status: events.StatusSuccess, Timestamp: now.Add(-time.Hour)})

	state := buildState(nil, nil, auditLog, nil, RepoRef{}, nil, now)
	body, err := json.Marshal(state)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(body), "incidents_24h") {
		t.Errorf("a clean day must omit incidents_24h from the JSON: %s", body)
	}
}

func TestBuildState_Incidents24hCapped(t *testing.T) {
	now := time.Date(2026, 8, 5, 12, 0, 0, 0, time.UTC)
	auditLog := audit.NewLog(t.TempDir())
	// Distinct failures: identical ones collapse into one incident (ADR-0056).
	for i := range 60 {
		auditLog.Record(events.DeployEvent{
			Stack:     "web",
			Status:    events.StatusFailed,
			Timestamp: now.Add(-time.Duration(i) * time.Minute),
			Error:     fmt.Sprintf("service %d failed to start", i),
		})
	}
	state := buildState(nil, nil, auditLog, nil, RepoRef{}, nil, now)
	if len(state.Incidents24h) != incidentsCap {
		t.Errorf("incidents_24h = %d records, want the cap of %d", len(state.Incidents24h), incidentsCap)
	}
}

func TestBuildState_Incidents24hCountsARepeatedFailureOnce(t *testing.T) {
	now := time.Date(2026, 8, 5, 12, 0, 0, 0, time.UTC)
	auditLog := audit.NewLog(t.TempDir())
	for i := range 199 {
		auditLog.Record(events.DeployEvent{
			Stack:     "ryot",
			Status:    events.StatusFailed,
			Timestamp: now.Add(-time.Duration(199-i) * 5 * time.Minute),
			Error:     "no stack directory /repo/modules/ryot with a docker-compose.yml",
		})
	}

	state := buildState([]config.Stack{{Name: "ryot"}}, nil, auditLog, nil, RepoRef{}, nil, now)

	if len(state.Incidents24h) != 1 {
		t.Fatalf("incidents_24h = %d records, want the repeated failure counted once", len(state.Incidents24h))
	}
}

func TestBuildState_CarriesUpdateCheckSnapshot(t *testing.T) {
	updates := &updatecheck.Snapshot{
		Stacks: map[string]map[string]updatecheck.ServiceUpdate{
			"gitea": {"server": {Running: "1.22.3", Latest: "1.22.6"}},
		},
		CheckedAt: time.Date(2026, 7, 31, 12, 0, 0, 0, time.UTC),
	}

	state := BuildState(nil, nil, audit.NewLog(t.TempDir()), nil, RepoRef{}, updates, nil)

	if state.Updates != updates {
		t.Fatal("Updates not carried on the stacks state")
	}
	body, err := json.Marshal(state)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, want := range []string{`"updates"`, `"latest":"1.22.6"`, `"checked_at"`} {
		if !strings.Contains(string(body), want) {
			t.Errorf("snapshot JSON missing %s: %s", want, body)
		}
	}

	// Absent entirely while no check has run, so the UI and peers see no field.
	none := BuildState(nil, nil, audit.NewLog(t.TempDir()), nil, RepoRef{}, nil, nil)
	if body, _ := json.Marshal(none); strings.Contains(string(body), `"updates"`) {
		t.Errorf("nil updates must be omitted from the JSON: %s", body)
	}
}

// WithHeld marks exactly the held entries and leaves the input roster alone.
func TestState_WithHeldMarksHeldEntries(t *testing.T) {
	since := time.Date(2026, 9, 29, 2, 5, 0, 0, time.UTC)
	base := BuildState([]config.Stack{{Name: "signal"}, {Name: "web"}}, nil, audit.NewLog(t.TempDir()), nil, RepoRef{}, nil, nil)

	got := base.WithHeld(map[string]Held{
		"signal": {Since: since, Status: events.StatusRolledBack, Commit: "d430ece"},
		"gone":   {Since: since, Status: events.StatusRolledBack},
	})

	byName := map[string]Entry{}
	for _, e := range got.Roster {
		byName[e.Name] = e
	}
	if h := byName["signal"].Held; h == nil || h.Commit != "d430ece" || !h.Since.Equal(since) {
		t.Errorf("signal held = %+v, want the recorded hold", h)
	}
	if byName["web"].Held != nil {
		t.Errorf("web must not be marked held, got %+v", byName["web"].Held)
	}
	for _, e := range base.Roster {
		if e.Held != nil {
			t.Errorf("WithHeld must not mutate the input roster, %s got %+v", e.Name, e.Held)
		}
	}
}

// The entry names the pending change in short; a diff body would ride every state event.
func TestWithPending(t *testing.T) {
	since := time.Date(2026, 12, 24, 9, 30, 0, 0, time.UTC)
	base := BuildState([]config.Stack{{Name: "signal"}, {Name: "web"}}, nil, audit.NewLog(t.TempDir()), nil, RepoRef{}, nil, nil)

	got := base.WithPending(map[string]PendingRef{
		"web":  {Kind: "paused", Commit: "4f2a9c1", Since: since, ImageChanges: []events.ServiceImageChange{{Service: "app", New: "app:1.1"}}},
		"gone": {Kind: "held", Since: since},
	})

	if len(got.Roster) != 2 || got.Roster[0].PendingChange != nil {
		t.Fatalf("roster = %+v, want signal without a pending change", got.Roster)
	}
	data, err := json.Marshal(got.Roster[1])
	if err != nil {
		t.Fatal(err)
	}
	const want = `"pending_change":{"kind":"paused","commit":"4f2a9c1","since":"2026-12-24T09:30:00Z","image_changes":[{"service":"app","new":"app:1.1"}]}`
	if !strings.Contains(string(data), want) || strings.Contains(string(data), "diffs") {
		t.Errorf("entry JSON = %s, want %s and no diffs", data, want)
	}
	if base.Roster[1].PendingChange != nil {
		t.Errorf("WithPending must not mutate the input roster, got %+v", base.Roster[1].PendingChange)
	}
	if same := base.WithPending(nil); &same.Roster[0] != &base.Roster[0] {
		t.Error("an empty map must return the state unchanged")
	}
}

func TestWithDeviations(t *testing.T) {
	base := BuildState([]config.Stack{{Name: "signal"}, {Name: "web"}}, []string{"parked"}, audit.NewLog(t.TempDir()), nil, RepoRef{}, nil, nil)
	dev := deviation.Deviation{
		Since: time.Date(2026, 9, 29, 2, 5, 0, 0, time.UTC),
		Items: []deviation.Item{{Service: "app", Kind: deviation.KindSettings}},
	}

	got := base.WithDeviations(map[string]deviation.Deviation{"signal": dev, "parked": dev, "gone": dev})

	byName := map[string]Entry{}
	for _, e := range got.Roster {
		byName[e.Name] = e
	}
	if d := byName["signal"].Deviation; d == nil || !reflect.DeepEqual(*d, dev) {
		t.Errorf("signal deviation = %+v, want %+v", d, dev)
	}
	if byName["web"].Deviation != nil || byName["parked"].Deviation != nil {
		t.Errorf("web and parked must carry none, got %+v / %+v", byName["web"].Deviation, byName["parked"].Deviation)
	}
	for _, e := range base.Roster {
		if e.Deviation != nil {
			t.Errorf("WithDeviations mutated the receiver, %s got %+v", e.Name, e.Deviation)
		}
	}
	if same := base.WithDeviations(map[string]deviation.Deviation{}); !reflect.DeepEqual(same, base) {
		t.Errorf("empty map changed the state: %+v", same)
	}
	for name, want := range map[string]bool{"signal": true, "web": false} {
		var out []byte
		for _, e := range got.Roster {
			if e.Name == name {
				var err error
				if out, err = json.Marshal(e); err != nil {
					t.Fatal(err)
				}
			}
		}
		if has := strings.Contains(string(out), `"deviation":{"since":`); has != want {
			t.Errorf("%s JSON = %s, deviation key = %v, want %v", name, out, has, want)
		}
	}
}

func TestWithIcons_FlagsOnlyStacksReportedIconless(t *testing.T) {
	s := State{Roster: []Entry{{Name: "web"}, {Name: "db"}}}
	got := s.WithIcons(func(name string) bool { return name == "db" })
	if got.Roster[0].NoIcon || !got.Roster[1].NoIcon {
		t.Errorf("NoIcon = %v/%v, want false/true", got.Roster[0].NoIcon, got.Roster[1].NoIcon)
	}
	if s.Roster[1].NoIcon {
		t.Error("WithIcons mutated the receiver's roster")
	}
	if same := s.WithIcons(nil); same.Roster[1].NoIcon {
		t.Error("nil noIcon must leave the state unflagged")
	}
}

func TestWithPolicies_SetsRollbackAndSelfHeal(t *testing.T) {
	base := BuildState([]config.Stack{{Name: "web"}}, []string{"parked"}, audit.NewLog(t.TempDir()), nil, RepoRef{}, nil, nil)
	policies := map[string]Policy{
		"web":    {Rollback: "patch_only", SelfHeal: true},
		"parked": {Rollback: "never"},
	}

	got := base.WithPolicies(func(stack string) Policy { return policies[stack] })

	if len(got.Roster) != 2 {
		t.Fatalf("roster = %+v, want two entries", got.Roster)
	}
	for _, e := range got.Roster {
		want := policies[e.Name]
		if e.Disabled {
			want = Policy{}
		}
		if e.Rollback != want.Rollback || e.SelfHeal != want.SelfHeal {
			t.Errorf("%s = rollback %q self_heal %v, want %+v", e.Name, e.Rollback, e.SelfHeal, want)
		}
	}
	for _, e := range base.Roster {
		if e.Rollback != "" || e.SelfHeal {
			t.Errorf("WithPolicies must not mutate the input roster, %s got %q %v", e.Name, e.Rollback, e.SelfHeal)
		}
	}
}

func TestWithPolicies_NilLeavesFieldsEmpty(t *testing.T) {
	base := BuildState([]config.Stack{{Name: "web"}}, nil, audit.NewLog(t.TempDir()), nil, RepoRef{}, nil, nil)

	got := base.WithPolicies(nil)

	if len(got.Roster) != 1 || got.Roster[0].Name != "web" {
		t.Fatalf("roster = %+v, want web", got.Roster)
	}
	if got.Roster[0].Rollback != "" || got.Roster[0].SelfHeal {
		t.Errorf("web = rollback %q self_heal %v, want empty", got.Roster[0].Rollback, got.Roster[0].SelfHeal)
	}
}

func TestWithDeviationCheck(t *testing.T) {
	base := BuildState([]config.Stack{{Name: "signal"}, {Name: "web"}}, nil, audit.NewLog(t.TempDir()), nil, RepoRef{}, nil, nil)
	flags := func(s State) map[string]bool {
		out := map[string]bool{}
		for _, e := range s.Roster {
			out[e.Name] = e.DeviationCheck
		}
		return out
	}

	if got, want := flags(base.WithDeviationCheck(nil)), map[string]bool{"signal": true, "web": true}; !reflect.DeepEqual(got, want) {
		t.Errorf("WithDeviationCheck(nil) = %v, want %v", got, want)
	}
	off := base.WithDeviationCheck(func(name string) bool { return name != "web" })
	if got, want := flags(off), map[string]bool{"signal": true, "web": false}; !reflect.DeepEqual(got, want) {
		t.Errorf("WithDeviationCheck = %v, want %v", got, want)
	}
	if got := flags(base); got["signal"] || got["web"] {
		t.Errorf("WithDeviationCheck mutated the receiver: %v", got)
	}
	data, err := json.Marshal(off.Roster[1])
	if err != nil || !strings.Contains(string(data), `"deviation_check":false`) {
		t.Errorf("entry JSON = %s, %v; want deviation_check:false spelled out", data, err)
	}
}

func TestBuildState_CarriesTheUpdateNotesUnderTheirKey(t *testing.T) {
	notes := &updatenotes.Summary{Stacks: map[string]map[string]updatenotes.Line{}, Model: "gemma"}

	with := BuildState(nil, nil, audit.NewLog(t.TempDir()), nil, RepoRef{}, nil, notes)
	without := BuildState(nil, nil, audit.NewLog(t.TempDir()), nil, RepoRef{}, nil, nil)

	for want, state := range map[bool]State{true: with, false: without} {
		data, err := json.Marshal(state)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(string(data), `"update_notes":{"stacks":{},"model":"gemma"}`); got != want {
			t.Errorf("state = %s, update_notes present = %t, want %t", data, got, want)
		}
		if !want && strings.Contains(string(data), "update_notes") {
			t.Errorf("state = %s, want no update_notes key", data)
		}
	}
}

func TestState_WithFailingNamesTheStandingFailures(t *testing.T) {
	base := BuildState([]config.Stack{{Name: "web"}}, nil, audit.NewLog(t.TempDir()), nil, RepoRef{}, nil, nil)

	data, err := json.Marshal(base.WithFailing([]string{"_nixos"}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"failing":["_nixos"]`) {
		t.Errorf("state JSON = %s, want the failing list", data)
	}
	healthy, err := json.Marshal(base.WithFailing([]string{}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(healthy), `"failing"`) {
		t.Errorf("state JSON = %s, want no failing key when nothing fails", healthy)
	}
}
