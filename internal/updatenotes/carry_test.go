package updatenotes

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/relnotes"
)

// asking is a release whose note asks for one step.
func asking(tag string) relnotes.Release {
	r := releases(tag)[0]
	r.Text = "Breaking: " + passage(tag) + "."
	return r
}

func passage(tag string) string { return "run the task of " + tag + " now" }

func step(t *testing.T, kind, tag string) string {
	t.Helper()
	return says(t, [4]string{kind, "Do " + tag + ".", passage(tag), ""})
}

// read lets a model read the record of web/app, one answer per release, and stores the result.
func (r *rig) read(t *testing.T, answered ...string) Record {
	t.Helper()
	var notes []Note
	for _, release := range r.notes.releases {
		notes = append(notes, Note{Tag: release.Tag, URL: release.URL, Text: release.Text})
	}
	m := &namedChatter{fakeChatter: *answers(answered...)}
	got, err := Read(t.Context(), m, r.record(t, "web"), Facts{}, notes, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.put(t, got)
	return r.record(t, "web")
}

func (r *rig) put(t *testing.T, rec Record) {
	t.Helper()
	if err := r.store.Put(rec); err != nil {
		t.Fatal(err)
	}
}

// readAndTicked is a rig whose record of 1.0.0 to 1.2.0 has a reading with every step ticked.
func readAndTicked(t *testing.T) (*rig, Record) {
	t.Helper()
	r := newRig(t, true, asking("1.1.0"), asking("1.2.0"))
	r.build(t, app("1.0.0", "1.2.0"))
	rec := r.read(t, step(t, "intermediate", "1.1.0"),
		says(t, [4]string{"before", "Do 1.2.0.", passage("1.2.0"), ""}, [4]string{"after", "Invented.", "never written in the notes", ""}))
	if len(rec.Steps) != 2 || len(rec.Dropped) != 1 || rec.Model != "gemma" || rec.ReadAt.IsZero() {
		t.Fatalf("reading = %+v, want two steps, one dropped", rec)
	}
	rec.Done = []string{rec.Steps[0].ID, rec.Steps[1].ID}
	r.put(t, rec)
	r.now = buildTime.Add(25 * time.Hour)
	return r, r.record(t, "web")
}

// wantReading compares everything a reading and the operator added.
func wantReading(t *testing.T, got, want Record) {
	t.Helper()
	got.BuiltAt, got.FetchOwed, got.TriedAt = want.BuiltAt, want.FetchOwed, want.TriedAt
	if !got.ReadAt.Equal(want.ReadAt) {
		t.Errorf("read at %v, want %v", got.ReadAt, want.ReadAt)
	}
	got.ReadAt = want.ReadAt
	if !reflect.DeepEqual(got, want) {
		t.Errorf("record = %+v\nwant     %+v", got, want)
	}
}

func TestBuild_RebuildKeepsTheReadingAndItsTicks(t *testing.T) {
	r, want := readAndTicked(t)
	r.build(t, app("1.0.0", "1.2.0"))
	got := r.record(t, "web")
	if !got.BuiltAt.Equal(r.now) || len(r.notes.calls) != 2 {
		t.Fatalf("built at %v after %d fetches, want a rebuild", got.BuiltAt, len(r.notes.calls))
	}
	wantReading(t, got, want)
}

func TestBuild_RebuildKeepsAVerdictWithoutSteps(t *testing.T) {
	cases := []struct {
		name  string
		quote string
		state State
	}{
		{"nothing to do", "", StateNothing},
		{"unclear", "never written in the notes", StateUnclear},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, true, asking("1.1.0"))
			r.build(t, app("1.0.0", "1.1.0"))
			answer := noItems
			if c.quote != "" {
				answer = says(t, [4]string{"after", "Invented.", c.quote, ""})
			}
			want := r.read(t, answer)
			if want.State != c.state {
				t.Fatalf("reading = %+v, want %s", want, c.state)
			}
			r.now = buildTime.Add(25 * time.Hour)
			r.build(t, app("1.0.0", "1.1.0"))
			wantReading(t, r.record(t, "web"), want)
		})
	}
}

func TestBuild_RunWithoutReleasesKeepsTheReading(t *testing.T) {
	cases := []struct {
		name string
		err  error
		owed bool
	}{
		{"failed fetch", errors.New("boom"), true},
		{"list not found", relnotes.ErrNotFound, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, want := readAndTicked(t)
			r.notes.err = c.err
			r.build(t, app("1.0.0", "1.2.0"))
			got := r.record(t, "web")
			if !got.BuiltAt.Equal(r.now) || got.FetchOwed != c.owed {
				t.Fatalf("record = %+v, want a rebuild with owed %v", got, c.owed)
			}
			wantReading(t, got, want)
		})
	}
}

func TestBuild_NewTargetKeepsTheStepsOfListedReleases(t *testing.T) {
	r, read := readAndTicked(t)
	r.notes.releases = append(r.notes.releases, asking("1.3.0"))
	r.build(t, app("1.0.0", "1.3.0"))
	got := r.record(t, "web")
	wantEqual(t, "steps", got.Steps, read.Steps)
	wantEqual(t, "ticks", got.Done, read.Done)
	wantEqual(t, "read", readTags(got), []string{"1.1.0", "1.2.0"})
	wantEqual(t, "dropped", got.Dropped, read.Dropped)
	wantState(t, got, StateTodo, "")
	if got.Model != "gemma" || got.Stop != "1.1.0" || len(got.Releases) != 3 {
		t.Errorf("record = %+v", got)
	}
}

func TestBuild_NewTargetKeepsARequiredStop(t *testing.T) {
	r := newRig(t, true, asking("1.1.0"), asking("1.2.0"))
	r.build(t, app("1.0.0", "1.2.0"))
	if read := r.read(t, step(t, "intermediate", "1.1.0")); read.Stop != "1.1.0" {
		t.Fatalf("reading = %+v, want a stop at 1.1.0", read)
	}
	r.notes.releases = append(r.notes.releases, asking("1.3.0"))
	r.build(t, app("1.0.0", "1.3.0"))
	if got := r.record(t, "web"); got.Stop != "1.1.0" {
		t.Errorf("stop = %q, want 1.1.0", got.Stop)
	}
}

func TestBuild_NewTargetWithoutAStepDropsTheVerdict(t *testing.T) {
	r := newRig(t, true, asking("1.1.0"))
	r.build(t, app("1.0.0", "1.1.0"))
	r.read(t, noItems)
	r.notes.releases = append(r.notes.releases, asking("1.2.0"))
	r.build(t, app("1.0.0", "1.2.0"))
	got := r.record(t, "web")
	wantState(t, got, StateNotRead, "")
	if got.Model != "" || !got.ReadAt.IsZero() || len(readTags(got)) != 0 || len(got.Releases) != 2 {
		t.Errorf("record = %+v, want it unread", got)
	}
}

func TestBuild_NewTargetWithoutReleasesKeepsWhatLiesBelowIt(t *testing.T) {
	cases := []struct {
		name, target string
		releases     []string
		steps        int
	}{
		{"higher", "1.3.0", []string{"1.1.0", "1.2.0"}, 2},
		{"lower", "1.1.0", []string{"1.1.0"}, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, read := readAndTicked(t)
			r.notes.err = errors.New("boom")
			r.build(t, app("1.0.0", c.target))
			got := r.record(t, "web")
			var tags []string
			for _, release := range got.Releases {
				tags = append(tags, release.Tag)
			}
			wantEqual(t, "releases", tags, c.releases)
			wantEqual(t, "steps", got.Steps, read.Steps[:c.steps])
			wantEqual(t, "ticks", got.Done, read.Done[:c.steps])
			wantState(t, got, StateTodo, "")
		})
	}
}

func TestBuild_AnotherUpgradeDropsTheReading(t *testing.T) {
	moved := app("1.0.0", "1.2.0")
	moved.Image = "ghcr.io/o/other"
	rebuild := app("1.0.0", "1.0.0")
	cases := []struct {
		name string
		next Target
	}{
		{"new running version", app("1.0.1", "1.2.0")},
		{"another image", moved},
		{"a rebuild", rebuild},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, _ := readAndTicked(t)
			r.build(t, c.next)
			got := r.record(t, "web")
			if got.Model != "" || !got.ReadAt.IsZero() || len(got.Steps) != 0 || len(got.Done) != 0 || len(got.Dropped) != 0 {
				t.Errorf("record = %+v, want no reading", got)
			}
		})
	}
}

func TestBuild_ReleaseOfAnotherSourceDropsItsSteps(t *testing.T) {
	r, read := readAndTicked(t)
	r.notes.releases[0].URL = "https://github.com/conf/repo/releases/tag/1.1.0"
	r.build(t, app("1.0.0", "1.2.0"))
	got := r.record(t, "web")
	wantEqual(t, "steps", got.Steps, read.Steps[1:])
	wantEqual(t, "ticks", got.Done, read.Done[1:])
	wantEqual(t, "read", readTags(got), []string{"1.2.0"})
}

func TestBuild_KeepsWhatIsStoredDuringTheFetch(t *testing.T) {
	r, want := readAndTicked(t)
	unticked := want
	unticked.Done = []string{want.Steps[0].ID}
	r.notes.onCall = func() { r.put(t, unticked) }
	r.build(t, app("1.0.0", "1.2.0"))
	got := r.record(t, "web")
	if !slices.Equal(got.Done, unticked.Done) || len(got.Steps) != 2 {
		t.Errorf("done = %v of %d steps, want %v of 2", got.Done, len(got.Steps), unticked.Done)
	}
}

func TestCarry_RequiredStop(t *testing.T) {
	first := func(tag string) Step {
		return Step{ID: tag, When: WhenFirst, Origin: OriginNotes, Quote: "upgrade to " + tag + " first", Version: tag, URL: tag}
	}
	old := Record{
		Running: "1.0", Target: "2.0", ReadAt: buildTime, Stop: "1.10",
		Steps:    []Step{first("1.10"), first("1.2")},
		Releases: []ReleaseRef{{Tag: "1.2", URL: "1.2", Read: true}, {Tag: "1.10", URL: "1.10", Read: true}},
	}
	cases := []struct {
		name, rule, stop, want string
	}{
		{"highest by number", "", "", "1.10"},
		{"the rule's stays", ruleOneMajor, "1", "1"},
	}
	for _, c := range cases {
		r := Record{Running: "1.0", Target: "2.0", Rule: c.rule, Stop: c.stop}
		carry(old, &r)
		if r.Stop != c.want || len(r.Steps) != 2 {
			t.Errorf("%s: stop %q with %d steps, want %q with 2", c.name, r.Stop, len(r.Steps), c.want)
		}
	}
}

func TestBuild_UnseenReleaseDropsAVerdictOfTheSameTarget(t *testing.T) {
	r := newRig(t, true, asking("1.1.0"), asking("1.2.0"))
	r.build(t, app("1.0.0", "1.2.0"))
	r.read(t, noItems, noItems)
	r.notes.releases = slices.Insert(r.notes.releases, 1, asking("1.1.5"))
	r.now = buildTime.Add(25 * time.Hour)
	r.build(t, app("1.0.0", "1.2.0"))
	got := r.record(t, "web")
	wantState(t, got, StateNotRead, "")
	if got.Model != "" || !got.ReadAt.IsZero() || len(got.Releases) != 3 {
		t.Errorf("record = %+v, want it unread", got)
	}
}

func TestBuild_ReleaseStaysUnseenAfterARebuild(t *testing.T) {
	r := newRig(t, true, asking("1.1.0"), asking("1.2.0"))
	r.build(t, app("1.0.0", "1.2.0"))
	r.read(t, step(t, "after", "1.1.0"), noItems)
	r.notes.releases = slices.Insert(r.notes.releases, 1, asking("1.1.5"))
	r.now = buildTime.Add(25 * time.Hour)
	r.build(t, app("1.0.0", "1.2.0"))
	r.notes.releases = r.notes.releases[1:]
	r.now = r.now.Add(25 * time.Hour)
	r.build(t, app("1.0.0", "1.2.0"))
	got := r.record(t, "web")
	wantState(t, got, StateNotRead, "")
	if got.Model != "" || len(got.Releases) != 2 {
		t.Errorf("record = %+v, want it unread", got)
	}
}

func TestBuild_DelistedReleaseDropsAVerdictWithDroppedStatements(t *testing.T) {
	r := newRig(t, true, asking("1.1.0"), asking("1.2.0"))
	r.build(t, app("1.0.0", "1.2.0"))
	read := r.read(t, says(t, [4]string{"after", "Invented.", "never written in the notes", ""}), noItems)
	if read.State != StateUnclear || len(read.Dropped) != 1 {
		t.Fatalf("reading = %+v, want unclear with one dropped", read)
	}
	r.notes.releases = r.notes.releases[1:]
	r.now = buildTime.Add(25 * time.Hour)
	r.build(t, app("1.0.0", "1.2.0"))
	got := r.record(t, "web")
	wantState(t, got, StateNotRead, "")
	if got.Model != "" || len(got.Dropped) != 0 {
		t.Errorf("record = %+v, want it unread", got)
	}
}

func TestBuild_RebuildKnowsAReleaseWithAMaskedURL(t *testing.T) {
	release := asking("1.1.0")
	release.URL += "?token=abcdefghij0123456789"
	r := newRig(t, true, release)
	r.build(t, app("1.0.0", "1.1.0"))
	want := r.read(t, step(t, "after", "1.1.0"))
	if want.Releases[0].URL == release.URL || len(want.Steps) != 1 {
		t.Fatalf("reading = %+v, want one step and a masked URL", want)
	}
	r.now = buildTime.Add(25 * time.Hour)
	r.build(t, app("1.0.0", "1.1.0"))
	wantReading(t, r.record(t, "web"), want)
}

func TestRead_NewReadingClearsTheUnseenMark(t *testing.T) {
	r := newRig(t, true, asking("1.1.0"), asking("1.2.0"))
	r.build(t, app("1.0.0", "1.2.0"))
	r.read(t, step(t, "after", "1.1.0"), noItems)
	r.notes.releases = slices.Insert(r.notes.releases, 1, asking("1.1.5"))
	r.now = buildTime.Add(25 * time.Hour)
	r.build(t, app("1.0.0", "1.2.0"))
	if got := r.record(t, "web"); !got.Releases[1].Unseen {
		t.Fatalf("releases = %+v, want 1.1.5 unseen", got.Releases)
	}
	want := r.read(t, noItems, noItems, noItems)
	if want.State != StateNothing || slices.ContainsFunc(want.Releases, func(ref ReleaseRef) bool { return ref.Unseen }) {
		t.Fatalf("reading = %+v, want nothing to do and no unseen release", want)
	}
	r.now = r.now.Add(25 * time.Hour)
	r.build(t, app("1.0.0", "1.2.0"))
	got := r.record(t, "web")
	wantState(t, got, StateNothing, "")
	if !got.BuiltAt.Equal(r.now) || !got.ReadAt.Equal(want.ReadAt) || got.Model != "gemma" {
		t.Errorf("record = %+v, want a rebuild that keeps the new reading", got)
	}
}

func TestBuild_DelistedReleaseKeepsAVerdictWithoutDroppedStatements(t *testing.T) {
	r := newRig(t, true, asking("1.1.0"), asking("1.2.0"))
	r.build(t, app("1.0.0", "1.2.0"))
	r.read(t, noItems, noItems)
	r.notes.releases = r.notes.releases[1:]
	r.now = buildTime.Add(25 * time.Hour)
	r.build(t, app("1.0.0", "1.2.0"))
	got := r.record(t, "web")
	wantState(t, got, StateNothing, "")
	if got.Model != "gemma" || len(got.Releases) != 1 {
		t.Errorf("record = %+v, want the reading of the listed release", got)
	}
}
