package updatenotes

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/relnotes"
)

var buildTime = time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)

// fakeNotes records every call and answers with fixed releases.
type fakeNotes struct {
	calls    []string
	releases []relnotes.Release
	err      error
	errOf    func(src relnotes.Source) error // overrides err
	deadline bool                            // every call had a deadline within 15 s
	onCall   func()
}

func (f *fakeNotes) record(ctx context.Context, call string) {
	until, ok := ctx.Deadline()
	f.deadline = ok && time.Until(until) <= 15*time.Second
	f.calls = append(f.calls, call)
	if f.onCall != nil {
		f.onCall()
	}
}

func (f *fakeNotes) Releases(ctx context.Context, src relnotes.Source) ([]relnotes.Release, error) {
	f.record(ctx, "releases "+src.Host+"/"+src.Owner+"/"+src.Repo)
	if f.errOf != nil {
		return f.releases, f.errOf(src)
	}
	return f.releases, f.err
}

func (f *fakeNotes) Page(ctx context.Context, src relnotes.Source, version string) (relnotes.Release, error) {
	f.record(ctx, "page "+src.Host+" "+version)
	return relnotes.Release{Tag: version, URL: "https://" + src.Host + "/" + version, Text: "Breaking: run a backup."}, f.err
}

type rig struct {
	notes *fakeNotes
	store *Store
	now   time.Time
	b     *Builder
}

func newRig(t *testing.T, sources bool, releases ...relnotes.Release) *rig {
	t.Helper()
	r := &rig{notes: &fakeNotes{releases: releases}, now: buildTime}
	r.store = OpenStore(filepath.Join(t.TempDir(), "update-notes.yaml"))
	r.b = NewBuilder(r.notes, r.store, sources, func() time.Time { return r.now })
	return r
}

func (r *rig) build(t *testing.T, targets ...Target) {
	t.Helper()
	if err := r.b.Build(context.Background(), targets); err != nil {
		t.Fatal(err)
	}
}

func (r *rig) record(t *testing.T, stack string) Record {
	t.Helper()
	rec, ok := r.store.Get(stack, "app")
	if !ok {
		t.Fatalf("no record of %s/app", stack)
	}
	return rec
}

func target(stack, image, running, tag string) Target {
	return Target{Update: Update{Stack: stack, Service: "app", Image: image, Running: running, Target: tag}}
}

func app(running, tag string) Target { return target("web", "ghcr.io/o/r", running, tag) }

func releases(tags ...string) []relnotes.Release {
	var out []relnotes.Release
	for _, tag := range tags {
		out = append(out, relnotes.Release{Tag: tag, URL: "https://github.com/o/r/releases/tag/" + tag, Text: "Fixes."})
	}
	return out
}

func TestBuild_RuleVerdictsNeedNoFetch(t *testing.T) {
	cases := []struct {
		running, tag string
		state        State
		rule         string
	}{
		{"1.2.0", "1.2.0", StateNoNotes, ruleRebuilt},
		{"2.0.0", "1.0.0", StateUnclear, ruleDowngrade},
	}
	for _, c := range cases {
		r := newRig(t, true)
		r.build(t, app(c.running, c.tag))
		got := r.record(t, "web")
		if got.State != c.state || got.Rule != c.rule || got.Why != got.Line || got.Why == "" || !got.BuiltAt.Equal(buildTime) {
			t.Errorf("%s: record = %+v, want state %s with the rule's line as why", c.rule, got, c.state)
		}
		if len(r.notes.calls) != 0 {
			t.Errorf("%s: calls = %v, want none", c.rule, r.notes.calls)
		}
	}
}

func TestBuild_SourceIsTakenFromConfigThenLabelThenImage(t *testing.T) {
	cases := []struct {
		name          string
		config, label string
		want          string
	}{
		{"config", "https://github.com/conf/repo", "https://github.com/label/repo", "releases github.com/conf/repo"},
		{"label", "not a source", "https://github.com/label/repo", "releases github.com/label/repo"},
		{"image", "", "https://example.org/x/y", "releases github.com/o/r"},
	}
	for _, c := range cases {
		r := newRig(t, true, releases("1.1.0")...)
		tg := app("1.0.0", "1.1.0")
		tg.ConfigSource, tg.SourceLabel = c.config, c.label
		r.build(t, tg)
		if want := []string{c.want}; !slices.Equal(r.notes.calls, want) {
			t.Errorf("%s: calls = %v, want %v", c.name, r.notes.calls, want)
		}
		if !r.notes.deadline {
			t.Errorf("%s: the call had no deadline of 15 s or less", c.name)
		}
	}
}

func TestBuild_NoSourceIsNoNotes(t *testing.T) {
	r := newRig(t, true)
	major := target("db", "postgres", "16.4", "17.0")
	r.build(t, target("web", "nginx", "1.0.0", "1.1.0"), major, target("patch", "postgres", "16.4", "16.5"))
	const why = "No release notes found for this image. skipper tried the image's source label and its list " +
		"of known images. Name a source with release_notes in the stack's entry in Git."
	for _, stack := range []string{"web", "patch"} {
		if got := r.record(t, stack); got.State != StateNoNotes || got.Why != why || len(got.Releases) != 0 || got.FetchOwed {
			t.Errorf("%s: record = %+v, want no_notes", stack, got)
		}
	}
	if got := r.record(t, "db"); got.State != StateTodo || got.Why != "" || len(got.Steps) == 0 {
		t.Errorf("db: record = %+v, want todo with the rule steps", got)
	}
	if len(r.notes.calls) != 0 {
		t.Errorf("calls = %v, want none", r.notes.calls)
	}
}

func TestBuild_FetchErrorsSayWhy(t *testing.T) {
	cases := []struct {
		name   string
		config string
		err    error
		why    string
		owed   bool
	}{
		{"not found", "", fmt.Errorf("x: %w", relnotes.ErrNotFound), "The release list of github.com/o/r was not found.", false},
		{"page not found", "https://docs.example.org/{version}", relnotes.ErrNotFound,
			"The release list of docs.example.org was not found.", false},
		{"rate limited", "", relnotes.RateLimitedError{Host: "api.github.com", Until: buildTime.Add(90 * time.Minute)},
			"api.github.com asks to wait until 11:30. skipper asks again after that.", true},
		{"rate limited without a time", "", relnotes.RateLimitedError{Host: "api.github.com"},
			"api.github.com asks to wait. skipper tries again with a later update check.", true},
		{"other", "", errors.New("boom"), "The release notes could not be fetched: boom.", true},
	}
	for _, c := range cases {
		r := newRig(t, true)
		r.notes.err = c.err
		tg := app("1.0.0", "1.1.0")
		tg.ConfigSource = c.config
		r.build(t, tg)
		if got := r.record(t, "web"); got.State != StateNoNotes || got.Why != c.why || got.FetchOwed != c.owed || len(got.Releases) != 0 {
			t.Errorf("%s: record = %+v\nwant why %q, owed %v", c.name, got, c.why, c.owed)
		}
	}

	// Rule steps stay in the record; only a list that is not there leaves the state to them.
	for _, c := range cases {
		r := newRig(t, true)
		r.notes.err = c.err
		tg := target("db", "postgres", "16.4", "17.0")
		tg.ConfigSource = "https://github.com/o/r"
		r.build(t, tg)
		state := StateNoNotes
		if !c.owed {
			state = StateTodo
		}
		got := r.record(t, "db")
		if got.State != state || got.FetchOwed != c.owed || (got.Why == "") == c.owed || len(got.Steps) == 0 {
			t.Errorf("%s with rule steps: record = %+v, want %s, owed %v", c.name, got, state, c.owed)
		}
	}

	// A cancelled run stores nothing about the fetch it cut off.
	r := newRig(t, true)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r.notes.err = context.Canceled
	if err := r.b.Build(ctx, []Target{app("1.0.0", "1.1.0")}); !errors.Is(err, context.Canceled) {
		t.Errorf("Build = %v, want context.Canceled", err)
	}
	if got := r.store.All(); len(got) != 0 {
		t.Errorf("records = %+v, want none", got)
	}
}

func TestBuild_ReleasesCarryWordsAndNames(t *testing.T) {
	list := releases("2.0.0", "1.0.0", "1.5.0")
	list[0].Text, list[0].Cut = "Breaking: DATA_DIR was renamed.", true
	list[2].LinkOnly = true
	r := newRig(t, true, list...)
	tg := app("1.0.0", "2.0.0")
	tg.Facts = Facts{EnvNames: []string{"DATA_DIR"}}
	r.build(t, tg)
	want := []ReleaseRef{
		{Tag: "1.5.0", URL: list[2].URL, LinkOnly: true},
		{Tag: "2.0.0", URL: list[0].URL, Words: []string{"breaking", "renamed"}, Names: []string{"DATA_DIR"}, Cut: true},
	}
	if got := r.record(t, "web").Releases; !reflect.DeepEqual(got, want) {
		t.Errorf("releases = %+v\nwant %+v", got, want)
	}
}

func TestBuild_StateWithoutAModel(t *testing.T) {
	cases := []struct {
		name  string
		tg    Target
		list  []relnotes.Release
		state State
		why   string
	}{
		{"rule steps", target("web", "nextcloud", "28.0.0", "30.0.0"), releases("30.0.0"), StateTodo, ""},
		{"database patch", target("web", "postgres", "16.4", "16.5"), releases("16.5"), StateNothing, ""},
		{"listed", app("1.0.0", "1.1.0"), releases("1.1.0"), StateNotRead, ""},
		{"target missing", app("1.0.0", "1.3.0"), releases("1.1.0", "1.2.0"), StateUnclear,
			"1.3.0 has no release entry at github.com/o/r. 2 older releases are listed."},
		{"one older", app("1.0.0", "1.3.0"), releases("1.1.0"), StateUnclear,
			"1.3.0 has no release entry at github.com/o/r. 1 older release is listed."},
		{"empty list", app("1.0.0", "1.3.0"), nil, StateUnclear,
			"1.3.0 has no release entry at github.com/o/r. 0 older releases are listed."},
	}
	for _, c := range cases {
		r := newRig(t, true, c.list...)
		c.tg.ConfigSource = "https://github.com/o/r"
		r.build(t, c.tg)
		if got := r.record(t, "web"); got.State != c.state || got.Why != c.why || got.Level == "" {
			t.Errorf("%s: state %s why %q, want %s %q", c.name, got.State, got.Why, c.state, c.why)
		}
	}
}

func TestBuild_PageSourceReadsOnlyTheTargetPage(t *testing.T) {
	cases := map[string]string{"1.1.0": "1.1.0", "v1.1.0-alpine": "v1.1.0", "version-1.1.0": "version-1.1.0"}
	for tag, version := range cases {
		r := newRig(t, true)
		tg := app("1.0.0", tag)
		tg.ConfigSource = "https://docs.example.org/{version}"
		r.build(t, tg)
		if want := []string{"page docs.example.org " + version}; !slices.Equal(r.notes.calls, want) {
			t.Errorf("%s: calls = %v, want %v", tag, r.notes.calls, want)
		}
		got := r.record(t, "web")
		if got.State != StateNotRead || len(got.Releases) != 1 || got.Releases[0].Tag != version ||
			!slices.Equal(got.Releases[0].Words, []string{"breaking", "backup"}) {
			t.Errorf("%s: record = %+v, want the one page", tag, got)
		}
	}
}

func TestBuild_UnchangedUpdateIsNotFetchedAgain(t *testing.T) {
	r := newRig(t, true, releases("1.1.0")...)
	r.build(t, app("1.0.0", "1.1.0"))
	first := r.record(t, "web")
	r.notes.calls = nil
	r.now = buildTime.Add(24*time.Hour - time.Second)
	moved := app("1.0.0", "1.1.0")
	moved.ConfigSource = "https://github.com/other/repo"
	r.build(t, moved)
	if got := r.record(t, "web"); !reflect.DeepEqual(got, first) {
		t.Errorf("record = %+v, want it kept as %+v", got, first)
	}
	if len(r.notes.calls) != 0 {
		t.Errorf("calls = %v, want none", r.notes.calls)
	}
}

func TestBuild_StaleOrFailedRecordIsFetchedAgain(t *testing.T) {
	cases := []struct {
		name  string
		err   error
		after time.Duration
		next  Target
	}{
		{"a day old", nil, 24 * time.Hour, app("1.0.0", "1.1.0")},
		{"failed fetch", errors.New("boom"), time.Minute, app("1.0.0", "1.1.0")},
		{"new running version", nil, time.Minute, app("1.0.1", "1.1.0")},
		{"new target", nil, time.Minute, app("1.0.0", "1.2.0")},
	}
	for _, c := range cases {
		r := newRig(t, true, releases("1.1.0", "1.2.0")...)
		r.notes.err = c.err
		r.build(t, app("1.0.0", "1.1.0"))
		r.notes.err, r.now = nil, buildTime.Add(c.after)
		r.build(t, c.next)
		got := r.record(t, "web")
		if len(r.notes.calls) != 2 || got.State != StateNotRead || !got.BuiltAt.Equal(r.now) || got.Target != c.next.Target {
			t.Errorf("%s: calls %v, record %+v, want a second fetch", c.name, r.notes.calls, got)
		}
	}
}

func TestBuild_NewTargetKeepsOnlyTicksThatStillExist(t *testing.T) {
	r := newRig(t, true)
	r.build(t, target("web", "postgres", "16.4", "17.0"))
	old := r.record(t, "web")
	old.Done = []string{old.Steps[0].ID, "gone"}
	if err := r.store.Put(old); err != nil {
		t.Fatal(err)
	}
	r.build(t, target("web", "postgres", "16.4", "17.1"))
	got := r.record(t, "web")
	if got.Target != "17.1" || !slices.Equal(got.Done, []string{old.Steps[0].ID}) {
		t.Errorf("done = %v of target %s, want only %s", got.Done, got.Target, old.Steps[0].ID)
	}
}

func TestBuild_NewRunningVersionDropsTicks(t *testing.T) {
	r := newRig(t, true)
	r.build(t, target("web", "postgres", "16.4", "17.0"))
	old := r.record(t, "web")
	old.Done = []string{old.Steps[0].ID}
	if err := r.store.Put(old); err != nil {
		t.Fatal(err)
	}
	r.build(t, target("web", "postgres", "17.0", "18.0"))
	got := r.record(t, "web")
	if got.Running != "17.0" || got.Steps[0].ID != old.Steps[0].ID || len(got.Done) != 0 {
		t.Errorf("record = %+v, want the same step unticked", got)
	}
}

func TestBuild_ReturnsFailedWritesAlsoWhenCancelled(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	notes := &fakeNotes{}
	store := OpenStore(filepath.Join(file, "update-notes.yaml"))
	b := NewBuilder(notes, store, true, func() time.Time { return buildTime })
	rebuilt := target("first", "nginx", "1.0.0", "1.0.0")

	err := b.Build(context.Background(), []Target{rebuilt})
	if !errors.Is(err, syscall.ENOTDIR) {
		t.Errorf("Build = %v, want ENOTDIR", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	notes.onCall = cancel
	rebuilt.Running, rebuilt.Target = "2.0.0", "2.0.0"
	err = b.Build(ctx, []Target{rebuilt, app("1.0.0", "1.1.0")})
	if !errors.Is(err, syscall.ENOTDIR) || !errors.Is(err, context.Canceled) {
		t.Errorf("Build = %v, want ENOTDIR and context.Canceled", err)
	}
}

func TestBuild_GoneUpdateIsRemoved(t *testing.T) {
	r := newRig(t, true, releases("1.1.0")...)
	other := app("1.0.0", "1.1.0")
	other.Stack = "other"
	r.build(t, app("1.0.0", "1.1.0"), other)
	r.build(t, other)
	if got := r.store.All(); len(got) != 1 || got[0].Stack != "other" {
		t.Errorf("records = %+v, want only other", got)
	}
	r.build(t)
	if got := r.store.All(); len(got) != 0 {
		t.Errorf("records = %+v, want none", got)
	}
}

func TestBuild_AtMostFortyForgeRequestsPerRun(t *testing.T) {
	r := newRig(t, true, releases("1.1.0", "1.2.0")...)
	var targets []Target
	for i := range 45 {
		tg := app("1.0.0", "1.1.0")
		tg.Stack = fmt.Sprintf("s%02d", i)
		targets = append(targets, tg)
	}
	r.build(t, targets...)
	if len(r.notes.calls) != 40 || len(r.store.All()) != 45 {
		t.Fatalf("%d calls, %d records, want 40 and 45", len(r.notes.calls), len(r.store.All()))
	}
	if got := r.record(t, "s44"); got.State != StateNotRead || len(got.Releases) != 0 || !got.FetchOwed {
		t.Errorf("record beyond the limit = %+v, want not_read, owed", got)
	}

	// The next run fetches exactly the five that are owed.
	r.notes.calls = nil
	r.build(t, targets...)
	if got := r.record(t, "s44"); len(r.notes.calls) != 5 || len(got.Releases) != 1 || got.FetchOwed {
		t.Errorf("%d calls, record %+v, want the 5 owed fetched", len(r.notes.calls), got)
	}

	// A day later all are stale: beyond the limit an unchanged update keeps its record, a changed one does not.
	r.notes.calls, r.now = nil, buildTime.Add(25*time.Hour)
	targets[44].Target = "1.2.0"
	r.build(t, targets...)
	if got := r.record(t, "s43"); len(got.Releases) != 1 || !got.BuiltAt.Equal(buildTime) {
		t.Errorf("unchanged record beyond the limit = %+v, want the old one", got)
	}
	if got := r.record(t, "s44"); got.Target != "1.2.0" || len(got.Releases) != 0 || !got.FetchOwed {
		t.Errorf("changed record beyond the limit = %+v, want a new not_read one", got)
	}
}

func TestBuild_SourcesOffFetchesNothing(t *testing.T) {
	r := newRig(t, false)
	major := target("db", "postgres", "16.4", "17.0")
	r.build(t, app("1.0.0", "1.1.0"), major, target("patch", "postgres", "16.4", "16.5"))
	want := map[string]State{"web": StateNotRead, "db": StateTodo, "patch": StateNothing}
	for stack, state := range want {
		if got := r.record(t, stack); got.State != state || got.Why != "" || got.FetchOwed {
			t.Errorf("%s: record = %+v, want state %s", stack, got, state)
		}
	}
	if len(r.notes.calls) != 0 {
		t.Errorf("calls = %v, want none", r.notes.calls)
	}
}

// fleet returns n targets s00, s01, …, each with its own repository o/r00, o/r01, ….
func fleet(n int) []Target {
	var targets []Target
	for i := range n {
		targets = append(targets, target(fmt.Sprintf("s%02d", i), fmt.Sprintf("ghcr.io/o/r%02d", i), "1.0.0", "1.1.0"))
	}
	return targets
}

func githubLimited(until time.Time) func(relnotes.Source) error {
	return func(src relnotes.Source) error {
		if src.Kind != relnotes.KindGitHub {
			return nil
		}
		return relnotes.RateLimitedError{Host: "api.github.com", Until: until}
	}
}

func TestBuild_RateLimitedHostIsNotAskedAgainInTheRun(t *testing.T) {
	cases := []struct {
		name  string
		until time.Time
		why   string
	}{
		{"with a time", buildTime.Add(time.Hour), "api.github.com asks to wait until 11:00. skipper asks again after that."},
		{"without a time", time.Time{}, "api.github.com asks to wait. skipper tries again with a later update check."},
		{"with a time already over", buildTime, "api.github.com asks to wait until 10:00. skipper asks again after that."},
	}
	for _, c := range cases {
		r := newRig(t, true, releases("1.1.0")...)
		r.notes.errOf = githubLimited(c.until)
		other := app("1.0.0", "1.1.0")
		other.Stack, other.ConfigSource = "z", "https://codeberg.org/o/r"
		// More targets of the limited host than the run has requests: skipped ones use none.
		r.build(t, append(fleet(45), other)...)
		if want := []string{"releases github.com/o/r00", "releases codeberg.org/o/r"}; !slices.Equal(r.notes.calls, want) {
			t.Fatalf("%s: calls = %v, want %v", c.name, r.notes.calls, want)
		}
		for _, stack := range []string{"s00", "s44"} {
			if got := r.record(t, stack); got.State != StateNoNotes || got.Why != c.why || !got.FetchOwed {
				t.Errorf("%s: %s = %+v, want owed with why %q", c.name, stack, got, c.why)
			}
		}
		if got := r.record(t, "z"); len(got.Releases) != 1 || got.FetchOwed {
			t.Errorf("%s: other host = %+v, want fetched", c.name, got)
		}
	}
}

func TestBuild_RateLimitedHostIsSkippedUntilItsTime(t *testing.T) {
	cases := []struct {
		name  string
		until time.Time
		after time.Duration
		calls int
	}{
		{"before the time", buildTime.Add(time.Hour), 59 * time.Minute, 0},
		{"at the time", buildTime.Add(time.Hour), time.Hour, 2},
		{"no time named", time.Time{}, time.Minute, 2},
	}
	for _, c := range cases {
		r := newRig(t, true, releases("1.1.0")...)
		r.notes.errOf = githubLimited(c.until)
		r.build(t, fleet(2)...)
		r.notes.calls, r.notes.errOf, r.now = nil, nil, buildTime.Add(c.after)
		r.build(t, fleet(2)...)
		if len(r.notes.calls) != c.calls {
			t.Errorf("%s: calls = %v, want %d", c.name, r.notes.calls, c.calls)
		}
		if got := r.record(t, "s01"); got.FetchOwed != (c.calls == 0) {
			t.Errorf("%s: record = %+v", c.name, got)
		}
	}
}

func TestBuild_SkippedHostKeepsTheOldRecordOfTheSameUpdate(t *testing.T) {
	r := newRig(t, true, releases("1.1.0")...)
	r.build(t, fleet(2)...)
	r.notes.calls, r.now = nil, buildTime.Add(25*time.Hour)
	r.notes.errOf = githubLimited(r.now.Add(time.Hour))
	r.build(t, fleet(2)...)
	if len(r.notes.calls) != 1 {
		t.Fatalf("calls = %v, want one", r.notes.calls)
	}
	if got := r.record(t, "s01"); len(got.Releases) != 1 || got.FetchOwed || !got.BuiltAt.Equal(buildTime) {
		t.Errorf("record = %+v, want the old one", got)
	}
}

func TestBuild_FailingTargetsDoNotStarveLaterOnes(t *testing.T) {
	cases := []struct {
		name string
		tag  func(run int) string
	}{
		{"same update", func(int) string { return "1.1.0" }},
		{"a new version each run", func(run int) string { return fmt.Sprintf("1.%d.0", run+1) }},
	}
	for _, c := range cases {
		r := newRig(t, true)
		r.notes.err = errors.New("boom")
		asked := map[string]bool{}
		targets := fleet(90)
		for run := range 3 {
			for i := range targets {
				targets[i].Target = c.tag(run)
			}
			// A restart between runs: the order is in the state file.
			r.store = OpenStore(r.store.path)
			r.b = NewBuilder(r.notes, r.store, true, func() time.Time { return r.now })
			r.notes.calls, r.now = nil, buildTime.Add(time.Duration(run)*time.Hour)
			r.build(t, targets...)
			if len(r.notes.calls) != 40 {
				t.Fatalf("%s: run %d made %d calls, want 40", c.name, run, len(r.notes.calls))
			}
			for _, call := range r.notes.calls {
				asked[call] = true
			}
		}
		if len(asked) != 90 {
			t.Errorf("%s: %d of 90 targets were asked in three runs", c.name, len(asked))
		}
	}
}
